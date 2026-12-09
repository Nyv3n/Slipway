package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"publishermcp/internal/domain"
)

const triggerColumns = `SELECT name, description, created_at, created_by, updated_at, updated_by FROM release_trigger`

// customTriggers lists the custom triggers by name.
func customTriggers(ctx context.Context, q querier) ([]domain.ReleaseTrigger, error) {
	var out []domain.ReleaseTrigger
	err := scanRows(ctx, q, func(rs rowScanner) error {
		var (
			t      domain.ReleaseTrigger
			ca, ua int64
		)
		if err := rs.Scan(&t.Name, &t.Description, &ca, &t.CreatedBy, &ua, &t.UpdatedBy); err != nil {
			return err
		}
		t.CreatedAt, t.UpdatedAt = fromMS(ca), fromMS(ua)
		out = append(out, t)
		return nil
	}, triggerColumns+` ORDER BY name`)
	return out, err
}

// ReleaseTriggers returns the catalog: built-in triggers first, then custom ones by name, each with
// the projects using it (FR-098).
func (d *DB) ReleaseTriggers(ctx context.Context) ([]domain.ReleaseTrigger, error) {
	custom, err := customTriggers(ctx, d.reader)
	if err != nil {
		return nil, err
	}
	usedBy := map[string][]string{}
	err = scanRows(ctx, d.reader, func(rs rowScanner) error {
		var trigger, project string
		if err := rs.Scan(&trigger, &project); err != nil {
			return err
		}
		usedBy[trigger] = append(usedBy[trigger], project)
		return nil
	}, `SELECT rp.trigger, p.name FROM release_policy rp JOIN project p ON p.id = rp.project_id ORDER BY p.name`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ReleaseTrigger, 0, len(domain.BuiltinTriggers)+len(custom))
	out = append(out, domain.BuiltinTriggers...)
	out = append(out, custom...)
	for i := range out {
		out[i].UsedBy = usedBy[out[i].Name]
	}
	return out, nil
}

// AddReleaseTrigger stores the custom trigger prepare returns for the whole catalog, in
// one transaction so concurrent additions cannot both pass the duplicate checks (FR-099).
func (d *DB) AddReleaseTrigger(ctx context.Context, prepare TriggerPrepare) (domain.ReleaseTrigger, error) {
	var t domain.ReleaseTrigger
	err := d.WithTx(ctx, func(tx Tx) error {
		custom, err := customTriggers(ctx, tx)
		if err != nil {
			return err
		}
		var audit domain.AuditEntry
		t, audit, err = prepare(append(append([]domain.ReleaseTrigger{}, domain.BuiltinTriggers...), custom...))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO release_trigger (name, description, created_at, created_by, updated_at, updated_by)
			VALUES (?, ?, ?, ?, ?, ?)`, t.Name, t.Description, ms(t.CreatedAt), t.CreatedBy, ms(t.CreatedAt), t.CreatedBy); err != nil {
			return err
		}
		return AppendAudit(ctx, tx, audit)
	})
	t.UpdatedAt, t.UpdatedBy = t.CreatedAt, t.CreatedBy
	return t, err
}

// TriggerPrepare validates a catalog change against the catalog and returns the final trigger and
// its audit entry.
type TriggerPrepare = func(catalog []domain.ReleaseTrigger) (domain.ReleaseTrigger, domain.AuditEntry, error)

// UpdateReleaseTrigger stores the description of the trigger prepare returns for the other
// triggers; found is false for unknown triggers.
func (d *DB) UpdateReleaseTrigger(ctx context.Context, name string, prepare TriggerPrepare) (bool, error) {
	found := false
	err := d.WithTx(ctx, func(tx Tx) error {
		custom, err := customTriggers(ctx, tx)
		if err != nil {
			return err
		}
		others := append([]domain.ReleaseTrigger{}, domain.BuiltinTriggers...)
		for _, c := range custom {
			if c.Name == name {
				found = true
			} else {
				others = append(others, c)
			}
		}
		if !found {
			return nil
		}
		t, audit, err := prepare(others)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE release_trigger SET description = ?, updated_at = ?, updated_by = ? WHERE name = ?`,
			t.Description, ms(t.UpdatedAt), t.UpdatedBy, name); err != nil {
			return err
		}
		return AppendAudit(ctx, tx, audit)
	})
	return found, err
}

// DeleteReleaseTrigger removes a custom trigger no policy uses. found is false for unknown
// triggers; usedBy lists the projects that still use it (then nothing is deleted).
func (d *DB) DeleteReleaseTrigger(ctx context.Context, name string, audit domain.AuditEntry) (found bool, usedBy []string, err error) {
	err = d.WithTx(ctx, func(tx Tx) error {
		var one int
		switch err := tx.QueryRowContext(ctx, `SELECT 1 FROM release_trigger WHERE name = ?`, name).Scan(&one); {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return err
		}
		found = true
		err := scanRows(ctx, tx, func(rs rowScanner) error {
			var p string
			if err := rs.Scan(&p); err != nil {
				return err
			}
			usedBy = append(usedBy, p)
			return nil
		}, `SELECT p.name FROM release_policy rp JOIN project p ON p.id = rp.project_id WHERE rp.trigger = ? ORDER BY p.name`, name)
		if err != nil || len(usedBy) > 0 {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM release_trigger WHERE name = ?`, name); err != nil {
			return err
		}
		return AppendAudit(ctx, tx, audit)
	})
	return found, usedBy, err
}

// requireTrigger fails unless name is a built-in or stored trigger (inside the policy transaction,
// so a trigger cannot be deleted between the check and the write).
func requireTrigger(ctx context.Context, tx Tx, name string) error {
	if domain.IsBuiltinTrigger(name) {
		return nil
	}
	var one int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM release_trigger WHERE name = ?`, name).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Invalid(domain.ProblemInvalidInput, domain.RuleReleasePolicy, "trigger", name,
			"Unknown trigger '"+name+"': pick one from the catalog (list_release_triggers) or add it first (add_release_trigger).")
	}
	return err
}
