package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"slipway/internal/domain"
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
	// Without an explicit project the entry is linked to the project its action and target name,
	// looked up in the same transaction (one indexed lookup by the unique name).
	_, err = tx.ExecContext(ctx,
		`INSERT INTO audit_entry (at, actor, action, target_type, target, outcome, remote_addr, request_id, detail, project_id)
		 VALUES (?, ?, ?, ?, ?, 'ok', '', '', ?, COALESCE(?, (SELECT id FROM project WHERE name = ?)))`,
		at.UnixMilli(), e.Actor, e.Action, targetType(e.Target), e.Target, string(details), nullID(e.ProjectID), domain.AuditProject(e.Action, e.Target))
	return err
}

// targetType is the kind prefix of a target such as "account:7" ("" without one).
func targetType(target string) string {
	if kind, _, ok := strings.Cut(target, ":"); ok {
		return kind
	}
	return ""
}

// ListAudit returns up to limit entries older than beforeID (0 = newest), newest first.
func (d *DB) ListAudit(ctx context.Context, beforeID int64, limit int) ([]domain.AuditEntry, error) {
	return d.listAudit(ctx, 0, beforeID, limit)
}

// ListProjectAudit returns up to limit entries about one project older than beforeID (0 = newest),
// newest first.
func (d *DB) ListProjectAudit(ctx context.Context, projectID, beforeID int64, limit int) ([]domain.AuditEntry, error) {
	return d.listAudit(ctx, projectID, beforeID, limit)
}

func (d *DB) listAudit(ctx context.Context, projectID, beforeID int64, limit int) ([]domain.AuditEntry, error) {
	q := "SELECT id, at, actor, action, target, detail FROM audit_entry WHERE 1 = 1"
	args := []any{}
	if projectID > 0 {
		q += " AND project_id = ?" // audit_entry_project index (project_id, id)
		args = append(args, projectID)
	}
	if beforeID > 0 {
		q += " AND id < ?"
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
