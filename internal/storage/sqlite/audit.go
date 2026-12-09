package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"publishermcp/internal/domain"
)

// AppendAudit writes an audit entry inside tx, so the entry commits atomically with the change it
// describes. Details are redacted before storage.
func AppendAudit(ctx context.Context, tx Tx, e domain.AuditEntry) error {
	details, err := json.Marshal(domain.RedactDetails(e.Details))
	if err != nil {
		return fmt.Errorf("audit: marshal details: %w", err)
	}
	if string(details) == "null" {
		details = []byte("{}")
	}
	at := e.At
	if at.IsZero() {
		at = time.Now()
	}
	_, err = tx.ExecContext(ctx,
		"INSERT INTO audit_entry (at, actor, action, target, details, project_id) VALUES (?, ?, ?, ?, ?, ?)",
		at.UnixMilli(), e.Actor, e.Action, e.Target, string(details), nullID(e.ProjectID))
	return err
}

// ListAudit returns up to limit entries older than beforeID (0 = newest), newest first.
func (d *DB) ListAudit(ctx context.Context, beforeID int64, limit int) ([]domain.AuditEntry, error) {
	q := "SELECT id, at, actor, action, target, details FROM audit_entry"
	args := []any{}
	if beforeID > 0 {
		q += " WHERE id < ?"
		args = append(args, beforeID)
	}
	q += " ORDER BY id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := d.reader.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.AuditEntry, 0, limit)
	for rows.Next() {
		var (
			e       domain.AuditEntry
			at      int64
			details string
		)
		if err := rows.Scan(&e.ID, &at, &e.Actor, &e.Action, &e.Target, &details); err != nil {
			return nil, err
		}
		e.At = time.UnixMilli(at).UTC()
		if err := json.Unmarshal([]byte(details), &e.Details); err != nil {
			return nil, fmt.Errorf("audit: decode details of %d: %w", e.ID, err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RecordAudit writes an audit entry on its own, for changes that live outside this database's
// transactions (the admin credential rotation).
func (d *DB) RecordAudit(ctx context.Context, e domain.AuditEntry) error {
	return d.WithTx(ctx, func(tx Tx) error { return AppendAudit(ctx, tx, e) })
}
