package sqlite

import (
	"context"

	"publishermcp/internal/domain"
)

// Settings returns the values set in one scope ("global" or "project:<name>").
func (d *DB) Settings(ctx context.Context, scope string) (domain.SettingValues, error) {
	return scopeSettings(ctx, d.reader, scope)
}

func scopeSettings(ctx context.Context, q querier, scope string) (domain.SettingValues, error) {
	rows, err := q.QueryContext(ctx, "SELECT key, value FROM setting WHERE scope = ?", scope)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := domain.SettingValues{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// effectiveSettings resolves project ?? global ?? default for a project.
func effectiveSettings(ctx context.Context, q querier, project string) (domain.Settings, error) {
	global, err := scopeSettings(ctx, q, "global")
	if err != nil {
		return domain.Settings{}, err
	}
	proj, err := scopeSettings(ctx, q, "project:"+project)
	if err != nil {
		return domain.Settings{}, err
	}
	return domain.ResolveSettings(global, proj), nil
}

// EffectiveSettings returns the effective settings of a project (empty name: global ?? default).
func (d *DB) EffectiveSettings(ctx context.Context, project string) (domain.Settings, error) {
	return effectiveSettings(ctx, d.reader, project)
}

// ProjectSettings returns the global values and the values of a project, by project id.
func (d *DB) ProjectSettings(ctx context.Context, projectID int64) (global, project domain.SettingValues, err error) {
	var name string
	if err := d.reader.QueryRowContext(ctx, "SELECT name FROM project WHERE id = ?", projectID).Scan(&name); err != nil {
		return nil, nil, err
	}
	if global, err = scopeSettings(ctx, d.reader, "global"); err != nil {
		return nil, nil, err
	}
	project, err = scopeSettings(ctx, d.reader, "project:"+name)
	return global, project, err
}

// ReplaceSettings replaces all values of a scope with values (validated by the caller); an empty
// map clears the scope.
func (d *DB) ReplaceSettings(ctx context.Context, scope string, values domain.SettingValues, audit domain.AuditEntry) error {
	return d.WithTx(ctx, func(tx Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM setting WHERE scope = ?", scope); err != nil {
			return err
		}
		for k, v := range values {
			if _, err := tx.ExecContext(ctx, "INSERT INTO setting (scope, key, value) VALUES (?, ?, ?)", scope, k, v); err != nil {
				return err
			}
		}
		return AppendAudit(ctx, tx, audit)
	})
}
