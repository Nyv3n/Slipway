package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// AdminCredential implements auth.AdminStore.
func (d *DB) AdminCredential(ctx context.Context) (hash [32]byte, source string, found bool, err error) {
	var h []byte
	err = d.reader.QueryRowContext(ctx, "SELECT token_hash, source FROM admin_credential WHERE id = 1").Scan(&h, &source)
	if errors.Is(err, sql.ErrNoRows) {
		return hash, "", false, nil
	}
	if err != nil {
		return hash, "", false, err
	}
	copy(hash[:], h)
	return hash, source, true, nil
}

// SetAdminCredential implements auth.AdminStore.
func (d *DB) SetAdminCredential(ctx context.Context, hash [32]byte, source string) error {
	return d.WithTx(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO admin_credential (id, token_hash, source, created_at)
			VALUES (1, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET token_hash = excluded.token_hash, source = excluded.source,
			created_at = excluded.created_at`, hash[:], source, time.Now().UnixMilli())
		return err
	})
}
