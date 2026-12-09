package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Stored content without a blob row is an orphan: left behind when the process stopped between
// storing content and recording it, or when recording failed (session expired meanwhile). Blob GC
// works on rows, so orphans are found by walking the store and checking digests in batches.

// UnknownBlobs returns the digests among sums that have no blob row (read-only, no write lock).
func (d *DB) UnknownBlobs(ctx context.Context, sums [][32]byte) ([][32]byte, error) {
	if len(sums) == 0 {
		return nil, nil
	}
	known := make(map[[32]byte]bool, len(sums))
	args := make([]any, len(sums))
	for i := range sums {
		args[i] = sums[i][:]
	}
	err := scanRows(ctx, d.reader, func(r rowScanner) error {
		var b []byte
		err := r.Scan(&b)
		known[toHash(b)] = true
		return err
	}, "SELECT sha256 FROM blob WHERE sha256 IN (?"+strings.Repeat(",?", len(sums)-1)+")", args...)
	if err != nil {
		return nil, err
	}
	var out [][32]byte
	for _, s := range sums {
		if !known[s] {
			out = append(out, s)
		}
	}
	return out, nil
}

// RemoveOrphanBlobs removes the content of each digest that still has no blob row. It re-checks
// and removes under the write lock, so an upload recording the same digest concurrently either
// commits first (content kept) or finds the content gone and asks for the upload again.
func (d *DB) RemoveOrphanBlobs(ctx context.Context, sums [][32]byte, remove func([32]byte) error) (int, error) {
	n := 0
	err := d.WithTx(ctx, func(tx Tx) error {
		for _, sum := range sums {
			var one int
			err := tx.QueryRowContext(ctx, "SELECT 1 FROM blob WHERE sha256 = ?", sum[:]).Scan(&one)
			if err == nil {
				continue // recorded meanwhile
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err := remove(sum); err != nil {
				return fmt.Errorf("remove orphan content: %w", err)
			}
			n++
		}
		return nil
	})
	return n, err
}
