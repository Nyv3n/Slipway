package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"publishermcp/internal/domain"
)

const guideCols = "scope, rev, text, author, note, base_rev, created_at"

// guideMetaCols select a revision with an empty text (list views stay small).
const guideMetaCols = "scope, rev, '', author, note, base_rev, created_at"

func scanGuide(r rowScanner) (domain.GuideRevision, error) {
	var (
		g       domain.GuideRevision
		created int64
	)
	err := r.Scan(&g.Scope, &g.Rev, &g.Text, &g.Author, &g.Note, &g.BaseRev, &created)
	g.CreatedAt = fromMS(created)
	return g, err
}

func guideRow(ctx context.Context, q querier, query string, args ...any) (domain.GuideRevision, bool, error) {
	g, err := scanGuide(q.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.GuideRevision{}, false, nil
	}
	return g, err == nil, err
}

// GuideHead returns the newest revision of a scope (found is false if the scope has none). The
// UNIQUE(scope, rev) index serves the lookup directly.
func (d *DB) GuideHead(ctx context.Context, scope string) (domain.GuideRevision, bool, error) {
	return guideRow(ctx, d.reader, "SELECT "+guideCols+" FROM guide_revision WHERE scope = ? ORDER BY rev DESC LIMIT 1", scope)
}

// GuideRevision returns one revision of a scope.
func (d *DB) GuideRevision(ctx context.Context, scope string, rev int) (domain.GuideRevision, bool, error) {
	return guideRow(ctx, d.reader, "SELECT "+guideCols+" FROM guide_revision WHERE scope = ? AND rev = ?", scope, rev)
}

// ListGuideRevisions returns up to limit revisions older than beforeRev (0 = newest), newest
// first, without their text.
func (d *DB) ListGuideRevisions(ctx context.Context, scope string, beforeRev, limit int) ([]domain.GuideRevision, error) {
	q := "SELECT " + guideMetaCols + " FROM guide_revision WHERE scope = ?"
	args := []any{scope}
	if beforeRev > 0 {
		q += " AND rev < ?"
		args = append(args, beforeRev)
	}
	q += " ORDER BY rev DESC LIMIT ?"
	args = append(args, limit)
	rows, err := d.reader.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.GuideRevision, 0, min(limit, 64))
	for rows.Next() {
		g, err := scanGuide(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// AppendGuideRevision stores g as the next revision of its scope if g.BaseRev is still the head
// (optimistic concurrency, FR-044), together with the audit entry. The head check and the insert
// run in one writer transaction, so two concurrent edits on the same base cannot both succeed.
// It returns the stored revision with Rev set.
func (d *DB) AppendGuideRevision(ctx context.Context, g domain.GuideRevision, audit domain.AuditEntry) (domain.GuideRevision, error) {
	err := d.WithTx(ctx, func(tx Tx) error {
		var head int
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(rev), 0) FROM guide_revision WHERE scope = ?", g.Scope).Scan(&head); err != nil {
			return fmt.Errorf("guide head: %w", err)
		}
		if g.BaseRev != head {
			return domain.StaleRevision(g.Scope, g.BaseRev, head)
		}
		g.Rev = head + 1
		if _, err := tx.ExecContext(ctx, "INSERT INTO guide_revision ("+guideCols+") VALUES (?, ?, ?, ?, ?, ?, ?)",
			g.Scope, g.Rev, g.Text, g.Author, g.Note, g.BaseRev, ms(g.CreatedAt)); err != nil {
			return fmt.Errorf("insert guide revision: %w", err)
		}
		if audit.Details == nil {
			audit.Details = map[string]any{}
		}
		audit.Details["rev"] = g.Rev
		return AppendAudit(ctx, tx, audit)
	})
	if err != nil {
		return domain.GuideRevision{}, err
	}
	return g, nil
}
