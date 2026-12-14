package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"

	"github.com/Nyv3n/webmcp-kit/sqlitex"
)

const readerPoolSize = 4

// Tx is the statement interface available inside WithTx.
type Tx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// DB holds one writer connection (all writes are serialized through it, which is how SQLite works
// best) and a small read-only pool for concurrent reads under WAL.
type DB struct {
	kit    *sqlitex.DB
	path   string
	writer *sql.DB
	reader *sql.DB
	knobs  atomic.Pointer[TestingKnobs]
}

// TestingKnobs inject faults for crash tests. Production code never sets them; nil fields do
// nothing.
type TestingKnobs struct {
	// BeforeCommit runs inside every write transaction right before COMMIT.
	BeforeCommit func()
	// AfterCommit runs right after a successful COMMIT.
	AfterCommit func()
}

// SetTestingKnobs installs (or with nil removes) fault-injection hooks.
func (d *DB) SetTestingKnobs(k *TestingKnobs) { d.knobs.Store(k) }

// SetMaxPageCount limits the database size in pages on the writer connection (0 lifts the limit to
// SQLite's maximum) and returns the current page count. Growing past the limit fails with
// SQLITE_FULL exactly like a full disk; fault-injection tests use it.
func (d *DB) SetMaxPageCount(ctx context.Context, pages int64) (current int64, err error) {
	if pages <= 0 {
		pages = 4294967294
	}
	if _, err := d.writer.ExecContext(ctx, "PRAGMA max_page_count = "+strconv.FormatInt(pages, 10)); err != nil {
		return 0, err
	}
	err = d.writer.QueryRowContext(ctx, "PRAGMA page_count").Scan(&current)
	return current, err
}

// Open opens the database at path, creating it from the baseline when it does not exist and applying
// pending migrations. A database of another application or of Slipway 2.x is refused unchanged with
// ErrNeedsFreshVolume.
func Open(ctx context.Context, path string) (*DB, error) {
	// Check reads the identity without the connection pragmas sqlitex.Open sets (WAL mode would rewrite
	// the header of a foreign file), so a refused file stays byte-identical.
	switch st, err := Check(ctx, path); {
	case err != nil:
		return nil, fmt.Errorf("check %s: %w", path, err)
	case st == sqlitex.StateForeign:
		return nil, openErr(path, sqlitex.ErrForeign)
	}
	k, err := sqlitex.Open(ctx, path, options())
	if err != nil {
		return nil, openErr(path, err)
	}
	return &DB{kit: k, writer: k.W, reader: k.R, path: path}, nil
}

// Kit returns the kit handle of the same database, for the kit stores.
func (d *DB) Kit() *sqlitex.DB { return d.kit }

// Close closes both pools.
func (d *DB) Close() error { return d.kit.Close() }

// Ping checks that both pools can serve queries (readiness).
func (d *DB) Ping(ctx context.Context) error { return d.kit.Ping(ctx) }

// WithTx runs fn inside a BEGIN IMMEDIATE transaction on the writer connection. The write lock is
// taken up front, so a transaction never fails half-way with SQLITE_BUSY on upgrade. fn's error
// (or a panic) rolls the transaction back.
func (d *DB) WithTx(ctx context.Context, fn func(Tx) error) (err error) {
	conn, err := d.writer.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire writer: %w", err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		// Roll back even if ctx is already cancelled.
		if _, rbErr := conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK"); rbErr != nil && err != nil {
			err = errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
		}
		if p := recover(); p != nil {
			panic(p)
		}
	}()

	if err := fn(conn); err != nil {
		return err
	}
	knobs := d.knobs.Load()
	if knobs != nil && knobs.BeforeCommit != nil {
		knobs.BeforeCommit()
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	committed = true
	if knobs != nil && knobs.AfterCommit != nil {
		knobs.AfterCommit()
	}
	return nil
}
