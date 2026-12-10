package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"publishermcp/internal/domain"
)

// MemberRole returns the account's role in the project (RoleNone without membership).
func (d *DB) MemberRole(ctx context.Context, projectID, accountID int64) (domain.Role, error) {
	var r string
	err := d.reader.QueryRowContext(ctx, "SELECT role FROM project_member WHERE account_id = ? AND project_id = ?",
		accountID, projectID).Scan(&r)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RoleNone, nil
	}
	return domain.Role(r), err
}

// Members returns a project's members and unexpired pending invitations, maintainers first.
func (d *DB) Members(ctx context.Context, projectID int64, now time.Time) ([]domain.Member, error) {
	var out []domain.Member
	err := scanRows(ctx, d.reader, func(r rowScanner) error {
		m, err := scanMember(r)
		out = append(out, m)
		return err
	}, memberSelect+` WHERE m.project_id = ? AND (m.expires_at IS NULL OR m.expires_at > ?)
		ORDER BY m.role = 'viewer', coalesce(a.email, m.email)`, projectID, ms(now))
	return out, err
}

const memberSelect = `SELECT m.id, m.project_id, coalesce(m.account_id, 0), coalesce(a.email, m.email), coalesce(a.name, ''),
		m.role, a.disabled_at IS NOT NULL, m.added_by, m.added_at, m.expires_at
	FROM project_member m LEFT JOIN account a ON a.id = m.account_id`

func scanMember(r rowScanner) (domain.Member, error) {
	var (
		m        domain.Member
		role     string
		disabled int
		added    int64
		exp      sql.NullInt64
	)
	err := r.Scan(&m.ID, &m.ProjectID, &m.AccountID, &m.Email, &m.Name, &role, &disabled, &m.AddedBy, &added, &exp)
	m.Role, m.Disabled, m.AddedAt, m.ExpiresAt = domain.Role(role), disabled == 1, fromMS(added), fromNullMS(exp)
	return m, err
}

// AddMember adds the account with that email to the project, or a pending invitation that binds on
// the person's first sign-in (FR-106).
func (d *DB) AddMember(ctx context.Context, projectID int64, email string, role domain.Role, now time.Time, audit domain.AuditEntry) (domain.Member, error) {
	var m domain.Member
	err := d.WithTx(ctx, func(tx Tx) error {
		var accountID int64
		err := tx.QueryRowContext(ctx, "SELECT id FROM account WHERE email = ? ORDER BY last_login_at DESC LIMIT 1", email).Scan(&accountID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var id int64
		if accountID != 0 {
			err = tx.QueryRowContext(ctx, `INSERT INTO project_member (project_id, account_id, role, added_by, added_at)
				VALUES (?, ?, ?, ?, ?) RETURNING id`, projectID, accountID, role, audit.Actor, ms(now)).Scan(&id)
		} else {
			err = tx.QueryRowContext(ctx, `INSERT INTO project_member (project_id, email, role, added_by, added_at, expires_at)
				VALUES (?, ?, ?, ?, ?, ?) RETURNING id`, projectID, email, role, audit.Actor, ms(now), ms(now.Add(domain.PendingMemberTTL))).Scan(&id)
		}
		if isUniqueViolation(err) {
			return domain.Conflict(domain.ProblemConflict, email+" is already a member of this project; change their role instead.")
		}
		if err != nil {
			return err
		}
		m, err = scanMember(tx.QueryRowContext(ctx, memberSelect+" WHERE m.id = ?", id))
		if err != nil {
			return err
		}
		audit.ProjectID = projectID
		audit.Details = map[string]any{"email": email, "role": string(role), "pending": m.Pending()}
		return AppendAudit(ctx, tx, audit)
	})
	return m, err
}

// UpdateMemberRole changes a member's role; the last active maintainer cannot be demoted.
func (d *DB) UpdateMemberRole(ctx context.Context, projectID, memberID int64, role domain.Role, audit domain.AuditEntry) (domain.Member, error) {
	var m domain.Member
	err := d.WithTx(ctx, func(tx Tx) error {
		cur, err := memberInTx(ctx, tx, projectID, memberID)
		if err != nil {
			return err
		}
		if role != domain.RoleMaintainer {
			if err := keepMaintainer(ctx, tx, cur); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE project_member SET role = ? WHERE id = ?", role, memberID); err != nil {
			return err
		}
		m, err = scanMember(tx.QueryRowContext(ctx, memberSelect+" WHERE m.id = ?", memberID))
		if err != nil {
			return err
		}
		audit.ProjectID = projectID
		audit.Details = map[string]any{"email": m.Email, "role": string(role)}
		return AppendAudit(ctx, tx, audit)
	})
	return m, err
}

// RemoveMember removes a member or pending invitation; not the last active maintainer.
func (d *DB) RemoveMember(ctx context.Context, projectID, memberID int64, audit domain.AuditEntry) error {
	return d.WithTx(ctx, func(tx Tx) error {
		cur, err := memberInTx(ctx, tx, projectID, memberID)
		if err != nil {
			return err
		}
		if err := keepMaintainer(ctx, tx, cur); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM project_member WHERE id = ?", memberID); err != nil {
			return err
		}
		audit.ProjectID = projectID
		audit.Details = map[string]any{"email": cur.Email, "role": string(cur.Role)}
		return AppendAudit(ctx, tx, audit)
	})
}

func memberInTx(ctx context.Context, tx Tx, projectID, memberID int64) (domain.Member, error) {
	m, err := scanMember(tx.QueryRowContext(ctx, memberSelect+" WHERE m.id = ? AND m.project_id = ?", memberID, projectID))
	if errors.Is(err, sql.ErrNoRows) {
		return m, domain.NotFound("There is no member " + strconv.FormatInt(memberID, 10) + " in this project.")
	}
	return m, err
}

// keepMaintainer refuses to take away the last active maintainer m.
func keepMaintainer(ctx context.Context, tx Tx, m domain.Member) error {
	if m.Role != domain.RoleMaintainer || m.Pending() || m.Disabled {
		return nil
	}
	var others int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM project_member pm JOIN account a ON a.id = pm.account_id
		WHERE pm.project_id = ? AND pm.role = 'maintainer' AND a.disabled_at IS NULL AND pm.id <> ?`, m.ProjectID, m.ID).Scan(&others); err != nil {
		return err
	}
	if others == 0 {
		return domain.Conflict(domain.ProblemConflict, "This is the project's last active maintainer; make someone else a maintainer first.")
	}
	return nil
}

// insertMaintainer adds accountID as maintainer inside tx (project creation).
func insertMaintainer(ctx context.Context, tx Tx, projectID, accountID int64, addedBy string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO project_member (project_id, account_id, role, added_by, added_at)
		VALUES (?, ?, 'maintainer', ?, ?) ON CONFLICT DO NOTHING`, projectID, accountID, addedBy, ms(now))
	return err
}

// SetProjectVisibility changes who may read a project (FR-105) with its audit entry.
func (d *DB) SetProjectVisibility(ctx context.Context, projectID int64, v domain.Visibility, now time.Time, audit domain.AuditEntry) error {
	return d.WithTx(ctx, func(tx Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE project SET visibility = ?, updated_at = ? WHERE id = ?", v, ms(now), projectID); err != nil {
			return err
		}
		audit.ProjectID = projectID
		audit.Details = map[string]any{"visibility": string(v)}
		return AppendAudit(ctx, tx, audit)
	})
}

// AccountRoles returns the account's memberships (for /me).
func (d *DB) AccountRoles(ctx context.Context, accountID int64) (map[string]domain.Role, error) {
	out := map[string]domain.Role{}
	err := scanRows(ctx, d.reader, func(r rowScanner) error {
		var name, role string
		err := r.Scan(&name, &role)
		out[name] = domain.Role(role)
		return err
	}, `SELECT p.name, m.role FROM project_member m JOIN project p ON p.id = m.project_id
		WHERE m.account_id = ? AND p.state = 'active'`, accountID)
	return out, err
}

// AdoptSingleUserData finishes the switch from the single-user version (T172) while migration 0008
// left its marker: every project without members gets email as maintainer (pending until that
// person first signs in, or bound at once to an existing account), one audit entry records the
// counts, and the marker is removed. adopted is -1 when there was nothing to do.
func (d *DB) AdoptSingleUserData(ctx context.Context, email string, now time.Time) (adopted int, err error) {
	adopted = -1
	err = d.WithTx(ctx, func(tx Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM setting WHERE scope = 'system' AND key = 'accounts_migration'")
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		var accountID sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM account WHERE email = ? ORDER BY last_login_at DESC LIMIT 1", email).
			Scan(&accountID); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var pending, expires any = email, ms(now.Add(domain.PendingMemberTTL))
		if accountID.Valid {
			pending, expires = nil, nil
		}
		res, err = tx.ExecContext(ctx, `INSERT INTO project_member (project_id, account_id, email, role, added_by, added_at, expires_at)
			SELECT p.id, ?, ?, 'maintainer', ?, ?, ? FROM project p
			WHERE NOT EXISTS (SELECT 1 FROM project_member m WHERE m.project_id = p.id)`,
			accountID, pending, domain.ActorSystem, ms(now), expires)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		adopted = int(n)
		var tokens, grants int
		if err := tx.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM deploy_token WHERE created_by IS NULL),
			(SELECT count(*) FROM oauth_grant WHERE account_id IS NULL)`).Scan(&tokens, &grants); err != nil {
			return err
		}
		return AppendAudit(ctx, tx, domain.AuditEntry{At: now, Actor: domain.ActorSystem, Action: "accounts.migrate", Target: "service",
			Details: map[string]any{"projects": adopted, "maintainer": email, "deploy_migrated": tokens, "grants_revoked": grants}})
	})
	return adopted, err
}
