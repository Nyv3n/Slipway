package sqlite

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"testing/fstest"

	"github.com/Nyv3n/webmcp-kit/sqlitex"
)

// AppID is Slipway 3's PRAGMA application_id ("slp3"). A database without it was written by another
// application or by Slipway 2.x and is refused.
const AppID int32 = 0x736c7033

// ErrNeedsFreshVolume reports a database that is not a Slipway 3 database.
var ErrNeedsFreshVolume = errors.New("Slipway 3.0.0 needs a fresh data volume") //nolint:revive,staticcheck // a sentence shown to operators

//go:embed migrations/*.sql
var migrationFS embed.FS

// migrations are Slipway's forward-only migrations. The first one is the kit's reference schema
// followed by migrations/0001_schema.sql, so the kit tables come from the pinned kit, never a copy.
var migrations = mustMigrations()

func mustMigrations() fs.FS {
	names, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		panic(err)
	}
	out := fstest.MapFS{}
	for _, name := range names {
		body, err := migrationFS.ReadFile(name)
		if err != nil {
			panic(err)
		}
		base := name[len("migrations/"):]
		if base == "0001_schema.sql" {
			body = append([]byte(sqlitex.ReferenceSchema+"\n"), body...)
		}
		out[base] = &fstest.MapFile{Data: body}
	}
	return out
}

func options() sqlitex.Options {
	return sqlitex.Options{AppID: AppID, Migrations: migrations, ReadConns: readerPoolSize}
}

// openErr turns the kit's identity errors into the operator message.
func openErr(path string, err error) error {
	if errors.Is(err, sqlitex.ErrForeign) {
		return fmt.Errorf("%w: %s holds data of another application or of Slipway 2.x; start with an empty data directory (Slipway 2.x data is not migrated): %w",
			ErrNeedsFreshVolume, path, err)
	}
	return err
}

// Check inspects the database at path without changing it (check-config).
func Check(ctx context.Context, path string) (sqlitex.State, error) {
	return sqlitex.Check(ctx, path, options())
}
