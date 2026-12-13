package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Nyv3n/webmcp-kit/sqlitex"
)

// BackupTo writes a consistent copy of the database to target (which must not exist) while the
// service keeps serving, and checks the copy's integrity.
func (d *DB) BackupTo(ctx context.Context, target string) error {
	return sqlitex.Backup(ctx, d.kit, target)
}

// Contents describes a database file for a backup manifest.
type Contents struct {
	SchemaVersion   int
	Versions, Files int64
}

// Inspect checks a database file without changing it: it must pass PRAGMA integrity_check and be a
// Slipway 3 database this build can open (not foreign, not newer). It returns what it holds.
func Inspect(ctx context.Context, path string) (Contents, error) {
	switch st, err := Check(ctx, path); {
	case err != nil:
		return Contents{}, fmt.Errorf("%s is not a readable SQLite database: %w", path, err)
	case st == sqlitex.StateForeign || st == sqlitex.StateEmpty:
		return Contents{}, fmt.Errorf("%s is not a Slipway 3 database (application_id differs)", path)
	case st == sqlitex.StateNewer:
		return Contents{}, fmt.Errorf("%s was written by a newer Slipway; restore it with that version", path)
	}
	db, err := sql.Open("sqlite", path+"?_pragma=query_only(1)")
	if err != nil {
		return Contents{}, err
	}
	defer func() { _ = db.Close() }()
	var res string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&res); err != nil {
		return Contents{}, err
	}
	if res != "ok" {
		return Contents{}, errors.New(path + " failed the integrity check: " + res)
	}
	var c Contents
	err = db.QueryRowContext(ctx, `SELECT (SELECT user_version FROM pragma_user_version),
		(SELECT COUNT(*) FROM version), (SELECT COUNT(*) FROM file)`).Scan(&c.SchemaVersion, &c.Versions, &c.Files)
	return c, err
}
