package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"slipway/internal/domain"
)

// CreateDeployToken stores a deploy token (by hash) with its audit entry.
func (d *DB) CreateDeployToken(ctx context.Context, t domain.DeployToken, hash [32]byte, audit domain.AuditEntry) (domain.DeployToken, error) {
	err := d.WithTx(ctx, func(tx Tx) error {
		var err error
		t, err = insertDeployToken(ctx, tx, t, hash, audit)
		return err
	})
	return t, err
}

// CreateDeployTokenIn creates a deploy token inside tx, a transaction of the same database (the kit's
// device grant issues the token in the transaction that marks the request as used).
func (d *DB) CreateDeployTokenIn(ctx context.Context, tx *sql.Tx, t domain.DeployToken, hash [32]byte, audit domain.AuditEntry) (domain.DeployToken, error) {
	return insertDeployToken(ctx, tx, t, hash, audit)
}

func insertDeployToken(ctx context.Context, tx Tx, t domain.DeployToken, hash [32]byte, audit domain.AuditEntry) (domain.DeployToken, error) {
	err := tx.QueryRowContext(ctx, `INSERT INTO deploy_token (project_id, name, hash, hint, scope, created_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`, t.ProjectID, t.Name, hash[:], t.Hint, t.Scope, t.CreatedBy,
		ms(t.CreatedAt), ms(t.ExpiresAt)).Scan(&t.ID)
	if err != nil {
		return t, err
	}
	details := map[string]any{"kind": "deploy", "name": t.Name, "scope": t.Scope, "expires_at": t.ExpiresAt}
	for k, v := range audit.Details {
		details[k] = v
	}
	audit.ProjectID = t.ProjectID
	audit.Target = "deploy-token:" + strconv.FormatInt(t.ID, 10)
	audit.Details = details
	return t, AppendAudit(ctx, tx, audit)
}

//nolint:gosec // G101 false positive: a column list, no credential (tokens are stored as hashes)
const deployTokenSelect = `SELECT t.id, t.project_id, p.name, t.name, t.hint, t.scope, t.created_by, a.email,
		t.created_at, t.expires_at, t.last_used_at, t.revoked_at
	FROM deploy_token t JOIN project p ON p.id = t.project_id JOIN account a ON a.id = t.created_by`

func scanDeployToken(r rowScanner) (domain.DeployToken, error) {
	var (
		t                domain.DeployToken
		created, expires int64
		used, revoked    sql.NullInt64
	)
	err := r.Scan(&t.ID, &t.ProjectID, &t.ProjectName, &t.Name, &t.Hint, &t.Scope, &t.CreatedBy, &t.CreatorName,
		&created, &expires, &used, &revoked)
	t.CreatedAt, t.ExpiresAt, t.LastUsedAt, t.RevokedAt = fromMS(created), fromMS(expires), fromNullMS(used), fromNullMS(revoked)
	return t, err
}

// DeployTokens returns a project's tokens that are not revoked, newest first.
func (d *DB) DeployTokens(ctx context.Context, projectID int64) ([]domain.DeployToken, error) {
	var out []domain.DeployToken
	err := scanRows(ctx, d.reader, func(r rowScanner) error {
		t, err := scanDeployToken(r)
		out = append(out, t)
		return err
	}, deployTokenSelect+" WHERE t.project_id = ? AND t.revoked_at IS NULL ORDER BY t.id DESC", projectID)
	return out, err
}

// RevokeDeployToken revokes a token of the project; false when there is no active one.
func (d *DB) RevokeDeployToken(ctx context.Context, projectID, id int64, now time.Time, audit domain.AuditEntry) (bool, error) {
	found := false
	err := d.WithTx(ctx, func(tx Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE deploy_token SET revoked_at = ? WHERE id = ? AND project_id = ? AND revoked_at IS NULL",
			ms(now), id, projectID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		found = true
		audit.ProjectID = projectID
		audit.Target = "deploy-token:" + strconv.FormatInt(id, 10)
		audit.Details = map[string]any{"kind": "deploy"}
		return AppendAudit(ctx, tx, audit)
	})
	return found, err
}

// DeployTokenByHash returns a usable token: not revoked or expired, its project active and its
// creator (if any) not disabled.
func (d *DB) DeployTokenByHash(ctx context.Context, hash [32]byte, now time.Time) (domain.DeployToken, bool, error) {
	t, err := scanDeployToken(d.reader.QueryRowContext(ctx, deployTokenSelect+`
		WHERE t.hash = ? AND t.revoked_at IS NULL AND t.expires_at > ? AND p.state = 'active' AND a.disabled_at IS NULL`, hash[:], ms(now)))
	if errors.Is(err, sql.ErrNoRows) {
		return t, false, nil
	}
	return t, err == nil, err
}

// TouchDeployToken records the token's last use.
func (d *DB) TouchDeployToken(ctx context.Context, id int64, now time.Time) error {
	return d.WithTx(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE deploy_token SET last_used_at = ? WHERE id = ?", ms(now), id)
		return err
	})
}
