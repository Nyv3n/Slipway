package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"

	_ "modernc.org/sqlite" // registers the "sqlite" driver (CGO-free SQLite 3.54.1)
)

// Per-connection settings. They live in the DSN so every pooled connection gets them.
const basePragmas = "_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)" +
	"&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"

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
	writer *sql.DB
	reader *sql.DB
	knobs  atomic.Pointer[TestingKnobs]
}

// TestingKnobs inject faults for crash tests (tests/integration/faults_test.go). Production code
// never sets them; nil fields do nothing.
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

// Open opens (creating if needed) the database file at path.
func Open(ctx context.Context, path string) (*DB, error) {
	writer, err := sql.Open("sqlite", path+"?"+basePragmas)
	if err != nil {
		return nil, fmt.Errorf("open writer: %w", err)
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	writer.SetConnMaxLifetime(0)
	if err := writer.PingContext(ctx); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("ping writer: %w", err)
	}

	reader, err := sql.Open("sqlite", path+"?"+basePragmas+"&_pragma=query_only(1)")
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("open reader: %w", err)
	}
	reader.SetMaxOpenConns(readerPoolSize)
	reader.SetMaxIdleConns(readerPoolSize)
	if err := reader.PingContext(ctx); err != nil {
		_ = writer.Close()
		_ = reader.Close()
		return nil, fmt.Errorf("ping reader: %w", err)
	}
	return &DB{writer: writer, reader: reader}, nil
}

// Close closes both pools.
func (d *DB) Close() error {
	return errors.Join(d.reader.Close(), d.writer.Close())
}

// Ping checks that both pools can serve queries (readiness).
func (d *DB) Ping(ctx context.Context) error {
	return errors.Join(d.writer.PingContext(ctx), d.reader.PingContext(ctx))
}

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
