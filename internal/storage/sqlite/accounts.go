package sqlite

import (
	"context"
	"time"

	"slipway/internal/domain"
)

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

// DeleteExpiredInvitations removes pending invitations past their expiry (sweeper).
func (d *DB) DeleteExpiredInvitations(ctx context.Context, now time.Time) (int64, error) {
	var n int64
	err := d.WithTx(ctx, func(tx Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM project_member WHERE expires_at IS NOT NULL AND expires_at <= ?", ms(now))
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}
