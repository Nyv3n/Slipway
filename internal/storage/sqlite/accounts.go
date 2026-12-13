package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"slipway/internal/domain"
)

// The kit's account table keeps issuer and subject apart; Slipway's identity is "issuer sub".
const accountCols = "id, issuer || ' ' || subject, email, name, admin, created_at, coalesce(last_login_at, created_at), disabled_at"

// splitSubject splits Slipway's "issuer sub" identity into the kit's columns.
func splitSubject(s string) (issuer, sub string) {
	issuer, sub, _ = strings.Cut(s, " ")
	return issuer, sub
}

func scanAccount(r rowScanner) (domain.Account, error) {
	var (
		a              domain.Account
		created, login int64
		disabled       sql.NullInt64
		admin          int
	)
	err := r.Scan(&a.ID, &a.Subject, &a.Email, &a.Name, &admin, &created, &login, &disabled)
	a.Admin = admin == 1
	a.CreatedAt, a.LastLoginAt, a.DisabledAt = fromMS(created), fromMS(login), fromNullMS(disabled)
	return a, err
}

// SignIn creates the account on first sign-in or updates its email and name, grants the admin
// role when makeAdmin is set (configured admins; never revoked here) and binds pending
// invitations for its email. created reports a first sign-in.
func (d *DB) SignIn(ctx context.Context, in domain.Account, makeAdmin bool, now time.Time) (a domain.Account, created bool, err error) {
	iss, sub := splitSubject(in.Subject)
	err = d.WithTx(ctx, func(tx Tx) error {
		// Only allow-listed people sign in; a configured admin email is put on the list at its first
		// sign-in (source bootstrap).
		var listed int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM allowlist_entry WHERE email = ?", in.Email).Scan(&listed); err != nil {
			return err
		}
		switch {
		case listed == 0 && !makeAdmin:
			return domain.ErrNotAllowListed
		case listed == 0:
			if _, err := tx.ExecContext(ctx, `INSERT INTO allowlist_entry (email, source, added_by, added_at) VALUES (?, 'bootstrap', 'system', ?)`,
				in.Email, ms(now)); err != nil {
				return err
			}
		}
		cur, err := scanAccount(tx.QueryRowContext(ctx, "SELECT "+accountCols+" FROM account WHERE issuer = ? AND subject = ?", iss, sub))
		switch {
		case errors.Is(err, sql.ErrNoRows):
			created = true
			a, err = scanAccount(tx.QueryRowContext(ctx, `INSERT INTO account (issuer, subject, email, name, admin, created_at, last_login_at)
				VALUES (?, ?, ?, ?, ?, ?, ?) RETURNING `+accountCols, iss, sub, in.Email, in.Name, boolInt(makeAdmin), ms(now), ms(now)))
			if err != nil {
				return err
			}
			if err := AppendAudit(ctx, tx, domain.AuditEntry{At: now, Actor: domain.PersonActor(a.Email), Action: "account.create",
				Target: "account:" + strconv.FormatInt(a.ID, 10), Details: map[string]any{"admin": a.Admin}}); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			a, err = scanAccount(tx.QueryRowContext(ctx, `UPDATE account SET email = ?, name = ?, last_login_at = ?, admin = max(admin, ?)
				WHERE id = ? RETURNING `+accountCols, in.Email, in.Name, ms(now), boolInt(makeAdmin), cur.ID))
			if err != nil {
				return err
			}
		}
		if a.Disabled() {
			return nil
		}
		// Bind pending invitations, unless the account is already a member of that project.
		if _, err := tx.ExecContext(ctx, `UPDATE project_member SET account_id = ?, email = NULL, expires_at = NULL
			WHERE email = ? AND expires_at > ? AND NOT EXISTS (
				SELECT 1 FROM project_member m WHERE m.account_id = ? AND m.project_id = project_member.project_id)`,
			a.ID, a.Email, ms(now), a.ID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM project_member WHERE email = ?", a.Email)
		return err
	})
	return a, created, err
}

// Account returns an account by id.
func (d *DB) Account(ctx context.Context, id int64) (domain.Account, bool, error) {
	a, err := scanAccount(d.reader.QueryRowContext(ctx, "SELECT "+accountCols+" FROM account WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	return a, err == nil, err
}

// ListAccounts returns all accounts, admins first, then by email.
func (d *DB) ListAccounts(ctx context.Context) ([]domain.Account, error) {
	var out []domain.Account
	err := scanRows(ctx, d.reader, func(r rowScanner) error {
		a, err := scanAccount(r)
		out = append(out, a)
		return err
	}, "SELECT "+accountCols+" FROM account ORDER BY admin DESC, email")
	return out, err
}

// UpdateAccount changes the admin flag and/or disables or enables an account. The last active
// admin can be neither demoted nor disabled. Disabling ends the account's sessions and revokes its
// agents and the deploy tokens it created in the same transaction.
func (d *DB) UpdateAccount(ctx context.Context, id int64, admin, disabled *bool, now time.Time, audit domain.AuditEntry) (domain.Account, error) {
	var a domain.Account
	err := d.WithTx(ctx, func(tx Tx) error {
		cur, err := scanAccount(tx.QueryRowContext(ctx, "SELECT "+accountCols+" FROM account WHERE id = ?", id))
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotFound("There is no account " + strconv.FormatInt(id, 10) + ".")
		}
		if err != nil {
			return err
		}
		losesAdmin := cur.Admin && !cur.Disabled() && (admin != nil && !*admin || disabled != nil && *disabled)
		if losesAdmin {
			var others int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM account WHERE admin = 1 AND disabled_at IS NULL AND id <> ?", id).Scan(&others); err != nil {
				return err
			}
			if others == 0 {
				return domain.Conflict(domain.ProblemConflict, "This is the last active admin; make someone else an admin first.")
			}
		}
		if admin != nil {
			if _, err := tx.ExecContext(ctx, "UPDATE account SET admin = ? WHERE id = ?", boolInt(*admin), id); err != nil {
				return err
			}
		}
		if disabled != nil && *disabled != cur.Disabled() {
			if *disabled {
				if err := disableAccount(ctx, tx, id, now); err != nil {
					return err
				}
			} else if _, err := tx.ExecContext(ctx, "UPDATE account SET disabled_at = NULL WHERE id = ?", id); err != nil {
				return err
			}
		}
		a, err = scanAccount(tx.QueryRowContext(ctx, "SELECT "+accountCols+" FROM account WHERE id = ?", id))
		if err != nil {
			return err
		}
		audit.Target = "account:" + strconv.FormatInt(id, 10)
		return AppendAudit(ctx, tx, audit)
	})
	return a, err
}

func disableAccount(ctx context.Context, tx Tx, id int64, now time.Time) error {
	for _, q := range []string{
		"UPDATE account SET disabled_at = ? WHERE id = ?",
		"UPDATE oauth_grant SET revoked_at = ? WHERE account_id = ? AND revoked_at IS NULL",
		"UPDATE deploy_token SET revoked_at = ? WHERE created_by = ? AND revoked_at IS NULL",
	} {
		if _, err := tx.ExecContext(ctx, q, ms(now), id); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM session WHERE account_id = ?", id)
	return err
}

// OrphanedProjects returns active projects without an active maintainer.
func (d *DB) OrphanedProjects(ctx context.Context) ([]domain.ProjectRef, error) {
	var out []domain.ProjectRef
	err := scanRows(ctx, d.reader, func(r rowScanner) error {
		var p domain.ProjectRef
		err := r.Scan(&p.ID, &p.Name, &p.DisplayName)
		out = append(out, p)
		return err
	}, `SELECT id, name, display_name FROM project p WHERE state = 'active' AND NOT EXISTS (
			SELECT 1 FROM project_member m JOIN account a ON a.id = m.account_id
			WHERE m.project_id = p.id AND m.role = 'maintainer' AND a.disabled_at IS NULL)
		ORDER BY name`)
	return out, err
}

// CreateSession stores a new session.
func (d *DB) CreateSession(ctx context.Context, s domain.Session) error {
	return d.WithTx(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO session (hash, account_id, created_at, last_seen_at, expires_at) VALUES (?, ?, ?, ?, ?)",
			s.Hash[:], s.AccountID, ms(s.CreatedAt), ms(s.LastSeenAt), ms(s.ExpiresAt))
		return err
	})
}

// SessionAccount returns an unexpired session of an active account with the account.
func (d *DB) SessionAccount(ctx context.Context, hash [32]byte, now time.Time) (domain.Session, domain.Account, bool, error) {
	s := domain.Session{Hash: hash}
	var created, seen, exp int64
	row := d.reader.QueryRowContext(ctx, `SELECT s.created_at, s.last_seen_at, s.expires_at, a.id, a.issuer || ' ' || a.subject, a.email, a.name, a.admin,
			a.created_at, coalesce(a.last_login_at, a.created_at), a.disabled_at
		FROM session s JOIN account a ON a.id = s.account_id
		WHERE s.hash = ? AND s.expires_at > ? AND a.disabled_at IS NULL`, hash[:], ms(now))
	var (
		a               domain.Account
		aCreated, login int64
		disabled        sql.NullInt64
		admin           int
	)
	err := row.Scan(&created, &seen, &exp, &a.ID, &a.Subject, &a.Email, &a.Name, &admin, &aCreated, &login, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return s, a, false, nil
	}
	if err != nil {
		return s, a, false, err
	}
	a.Admin = admin == 1
	a.CreatedAt, a.LastLoginAt, a.DisabledAt = fromMS(aCreated), fromMS(login), fromNullMS(disabled)
	s.AccountID, s.CreatedAt, s.LastSeenAt, s.ExpiresAt = a.ID, fromMS(created), fromMS(seen), fromMS(exp)
	return s, a, true, nil
}

// TouchSession records activity and the new expiry.
func (d *DB) TouchSession(ctx context.Context, hash [32]byte, seen, expires time.Time) error {
	return d.WithTx(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE session SET last_seen_at = ?, expires_at = ? WHERE hash = ?", ms(seen), ms(expires), hash[:])
		return err
	})
}

// DeleteSession ends a session.
func (d *DB) DeleteSession(ctx context.Context, hash [32]byte) error {
	return d.WithTx(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM session WHERE hash = ?", hash[:])
		return err
	})
}

// DeleteExpiredAccess removes expired sessions and pending invitations (sweeper).
func (d *DB) DeleteExpiredAccess(ctx context.Context, now time.Time) (int64, error) {
	var n int64
	err := d.WithTx(ctx, func(tx Tx) error {
		for _, q := range []string{
			"DELETE FROM session WHERE expires_at <= ?",
			"DELETE FROM project_member WHERE expires_at IS NOT NULL AND expires_at <= ?",
		} {
			res, err := tx.ExecContext(ctx, q, ms(now))
			if err != nil {
				return err
			}
			c, _ := res.RowsAffected()
			n += c
		}
		return nil
	})
	return n, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
