package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"slipway/internal/domain"
)

// CreateOAuthClient stores a registered client.
func (d *DB) CreateOAuthClient(ctx context.Context, c domain.OAuthClient) error {
	uris, err := json.Marshal(c.RedirectURIs)
	if err != nil {
		return err
	}
	return d.WithTx(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO oauth_client (id, name, redirect_uris, created_at, last_used_at) VALUES (?, ?, ?, ?, ?)",
			c.ID, c.Name, string(uris), ms(c.CreatedAt), ms(c.CreatedAt))
		return err
	})
}

// OAuthClient returns a registered client.
func (d *DB) OAuthClient(ctx context.Context, id string) (domain.OAuthClient, bool, error) {
	var (
		c    domain.OAuthClient
		uris string
		at   int64
	)
	err := d.reader.QueryRowContext(ctx, "SELECT id, name, redirect_uris, created_at FROM oauth_client WHERE id = ?", id).
		Scan(&c.ID, &c.Name, &uris, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	c.CreatedAt = fromMS(at)
	return c, true, json.Unmarshal([]byte(uris), &c.RedirectURIs)
}

// CreateOAuthCode stores an authorization code and drops expired ones.
func (d *DB) CreateOAuthCode(ctx context.Context, c domain.OAuthCode, now time.Time) error {
	return d.WithTx(ctx, func(tx Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM oauth_code WHERE expires_at <= ?", ms(now)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO oauth_code (hash, client_id, redirect_uri, challenge, resource, scope, expires_at, account_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, c.Hash[:], c.ClientID, c.RedirectURI, c.Challenge, c.Resource, c.Scope, ms(c.ExpiresAt), c.AccountID)
		return err
	})
}

// ConsumeOAuthCode deletes and returns an unexpired code; a code works once.
func (d *DB) ConsumeOAuthCode(ctx context.Context, hash [32]byte, now time.Time) (domain.OAuthCode, bool, error) {
	c := domain.OAuthCode{Hash: hash}
	var exp int64
	err := d.WithTx(ctx, func(tx Tx) error {
		if err := tx.QueryRowContext(ctx, `DELETE FROM oauth_code WHERE hash = ? RETURNING client_id, redirect_uri, challenge,
			resource, scope, expires_at, account_id`, hash[:]).Scan(&c.ClientID, &c.RedirectURI, &c.Challenge, &c.Resource, &c.Scope, &exp, &c.AccountID); err != nil {
			return err
		}
		var email string
		if err := tx.QueryRowContext(ctx, "SELECT email FROM account WHERE id = ?", c.AccountID).Scan(&email); err != nil {
			return err
		}
		c.ApprovedBy = domain.PersonActor(email)
		return nil
	})
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	c.ExpiresAt = fromMS(exp)
	return c, c.ExpiresAt.After(now), nil
}

// CreateOAuthGrant stores an approved agent with its first tokens and the audit entry.
func (d *DB) CreateOAuthGrant(ctx context.Context, g domain.OAuthGrant, t domain.OAuthTokens, audit domain.AuditEntry) (int64, error) {
	var id int64
	err := d.WithTx(ctx, func(tx Tx) error {
		err := tx.QueryRowContext(ctx, `INSERT INTO oauth_grant (client_id, resource, scope, created_at, last_used_at,
			access_hash, access_expires_at, refresh_hash, refresh_expires_at, account_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			g.ClientID, g.Resource, g.Scope, ms(g.CreatedAt), ms(g.CreatedAt),
			t.Access[:], ms(t.AccessExpires), t.Refresh[:], ms(t.RefreshExpires), g.AccountID).Scan(&id)
		if err != nil {
			return err
		}
		audit.Target = "agent:" + strconv.FormatInt(id, 10)
		return AppendAudit(ctx, tx, audit)
	})
	return id, err
}

// RotateOAuthGrant replaces the tokens of the active grant holding refresh. Presenting the refresh
// token that was rotated away last revokes that grant and returns ErrRefreshReused.
func (d *DB) RotateOAuthGrant(ctx context.Context, refresh [32]byte, now time.Time, t domain.OAuthTokens) (domain.OAuthGrant, bool, error) {
	var (
		g     domain.OAuthGrant
		found bool
	)
	reused := false
	err := d.WithTx(ctx, func(tx Tx) error {
		var exp int64
		err := tx.QueryRowContext(ctx, `SELECT g.id, g.client_id, c.name, g.resource, g.scope, g.refresh_expires_at FROM oauth_grant g
			JOIN oauth_client c ON c.id = g.client_id WHERE g.refresh_hash = ? AND g.revoked_at IS NULL`, refresh[:]).Scan(&g.ID, &g.ClientID, &g.ClientName, &g.Resource, &g.Scope, &exp)
		if errors.Is(err, sql.ErrNoRows) {
			res, err := tx.ExecContext(ctx, "UPDATE oauth_grant SET revoked_at = ? WHERE prev_refresh_hash = ? AND revoked_at IS NULL",
				ms(now), refresh[:])
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				reused = true
			}
			return nil
		}
		if err != nil {
			return err
		}
		if !fromMS(exp).After(now) {
			return nil
		}
		found = true
		g.AccessExpiresAt = t.AccessExpires
		_, err = tx.ExecContext(ctx, `UPDATE oauth_grant SET access_hash = ?, access_expires_at = ?, refresh_hash = ?, refresh_expires_at = ?,
			prev_refresh_hash = ?, last_used_at = ? WHERE id = ?`,
			t.Access[:], ms(t.AccessExpires), t.Refresh[:], ms(t.RefreshExpires), refresh[:], ms(now), g.ID)
		return err
	})
	if err == nil && reused {
		err = domain.ErrRefreshReused
	}
	return g, found, err
}

// OAuthGrantByAccess returns the active grant of an unexpired access token with its owner; grants
// of disabled people are not returned.
func (d *DB) OAuthGrantByAccess(ctx context.Context, access [32]byte, now time.Time) (domain.OAuthGrant, bool, error) {
	var (
		g        domain.OAuthGrant
		exp, use int64
		admin    int
	)
	err := d.reader.QueryRowContext(ctx, `SELECT g.id, g.client_id, c.name, g.resource, g.scope, g.access_expires_at, g.last_used_at,
			g.account_id, a.email, a.admin
		FROM oauth_grant g JOIN account a ON a.id = g.account_id JOIN oauth_client c ON c.id = g.client_id
		WHERE g.access_hash = ? AND g.revoked_at IS NULL AND a.disabled_at IS NULL`, access[:]).
		Scan(&g.ID, &g.ClientID, &g.ClientName, &g.Resource, &g.Scope, &exp, &use, &g.AccountID, &g.Owner, &admin)
	g.OwnerAdmin = admin == 1
	if errors.Is(err, sql.ErrNoRows) {
		return g, false, nil
	}
	if err != nil {
		return g, false, err
	}
	g.AccessExpiresAt, g.LastUsedAt = fromMS(exp), fromMS(use)
	return g, g.AccessExpiresAt.After(now), nil
}

// TouchOAuthGrant records the last use of a grant.
func (d *DB) TouchOAuthGrant(ctx context.Context, id int64, now time.Time) error {
	return d.WithTx(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE oauth_grant SET last_used_at = ? WHERE id = ?", ms(now), id)
		return err
	})
}

// ListOAuthGrants returns the active grants of one person (owner > 0) or of everyone (owner 0),
// newest first.
func (d *DB) ListOAuthGrants(ctx context.Context, owner int64) ([]domain.OAuthGrant, error) {
	var out []domain.OAuthGrant
	err := scanRows(ctx, d.reader, func(r rowScanner) error {
		var (
			g             domain.OAuthGrant
			created, used int64
		)
		err := r.Scan(&g.ID, &g.ClientID, &g.ClientName, &g.Scope, &created, &used, &g.AccountID, &g.Owner)
		g.ApprovedBy = domain.PersonActor(g.Owner)
		g.CreatedAt, g.LastUsedAt = fromMS(created), fromMS(used)
		out = append(out, g)
		return err
	}, `SELECT g.id, g.client_id, c.name, g.scope, g.created_at, g.last_used_at, g.account_id, a.email
		FROM oauth_grant g JOIN account a ON a.id = g.account_id JOIN oauth_client c ON c.id = g.client_id
		WHERE g.revoked_at IS NULL AND (? = 0 OR g.account_id = ?) ORDER BY g.id DESC`, owner, owner)
	return out, err
}

// RevokeOAuthGrant revokes an active grant with its audit entry; false when there is none.
// owner > 0 limits revocation to that person's grants.
func (d *DB) RevokeOAuthGrant(ctx context.Context, id, owner int64, now time.Time, audit domain.AuditEntry) (bool, error) {
	found := false
	err := d.WithTx(ctx, func(tx Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE oauth_grant SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL AND (? = 0 OR account_id = ?)",
			ms(now), id, owner, owner)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		found = true
		return AppendAudit(ctx, tx, audit)
	})
	return found, err
}
