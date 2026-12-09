package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"publishermcp/internal/domain"
)

// ReleasePolicy returns a project's release policy; ok is false when none is configured (FR-094).
func (d *DB) ReleasePolicy(ctx context.Context, projectID int64) (domain.ReleasePolicy, bool, error) {
	var (
		p  domain.ReleasePolicy
		at int64
	)
	err := d.reader.QueryRowContext(ctx, `SELECT trigger, channel, review, versioning, updated_at, updated_by
		FROM release_policy WHERE project_id = ?`, projectID).Scan(&p.Trigger, &p.Channel, &p.Review, &p.Versioning, &at, &p.UpdatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	p.UpdatedAt = fromMS(at)
	return p, true, nil
}

// SetReleasePolicy stores a project's release policy and its audit entry atomically.
func (d *DB) SetReleasePolicy(ctx context.Context, projectID int64, p domain.ReleasePolicy, audit domain.AuditEntry) error {
	return d.WithTx(ctx, func(tx Tx) error {
		if err := requireTrigger(ctx, tx, p.Trigger); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO release_policy (project_id, trigger, channel, review, versioning, updated_at, updated_by)
			VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (project_id) DO UPDATE SET trigger = excluded.trigger,
			channel = excluded.channel, review = excluded.review, versioning = excluded.versioning,
			updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			projectID, p.Trigger, p.Channel, p.Review, p.Versioning, ms(p.UpdatedAt), p.UpdatedBy); err != nil {
			return err
		}
		return AppendAudit(ctx, tx, audit)
	})
}
