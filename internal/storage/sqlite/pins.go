package sqlite

import (
	"context"
	"strconv"

	"slipway/internal/domain"
)

// Pin pins project for account at now (Unix ms). Pinning again changes nothing. A person keeps at
// most domain.MaxPins pins on projects scope may read; pins on projects they can no longer read do
// not count. Count and insert run in one transaction.
func (d *DB) Pin(ctx context.Context, account, project int64, scope domain.ReadScope, now int64) error {
	return d.WithTx(ctx, func(tx Tx) error {
		var exists int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM project_pin WHERE account_id = ? AND project_id = ?`,
			account, project).Scan(&exists)
		if err != nil || exists > 0 {
			return err
		}
		where, args := readScopeWhere(scope)
		var n int
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM project_pin
			WHERE account_id = ? AND project_id IN (SELECT id FROM project WHERE state = 'active' AND `+where+`)`,
			append([]any{account}, args...)...).Scan(&n)
		if err != nil {
			return err
		}
		if n >= domain.MaxPins {
			return domain.Invalid(domain.ProblemInvalidInput, domain.RulePinsLimit, "project", strconv.Itoa(n+1),
				"You can pin at most "+strconv.Itoa(domain.MaxPins)+" projects; unpin one first.")
		}
		// Each pin goes after the person's latest, so pins made within one millisecond keep their order.
		_, err = tx.ExecContext(ctx, `INSERT INTO project_pin (account_id, project_id, pinned_at)
			VALUES (?, ?, max(?, coalesce((SELECT max(pinned_at) + 1 FROM project_pin WHERE account_id = ?), 0)))`,
			account, project, now, account)
		return err
	})
}

// Unpin removes account's pin on project; removing a missing pin changes nothing.
func (d *DB) Unpin(ctx context.Context, account, project int64) error {
	_, err := d.writer.ExecContext(ctx, `DELETE FROM project_pin WHERE account_id = ? AND project_id = ?`, account, project)
	return err
}
