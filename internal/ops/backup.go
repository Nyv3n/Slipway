// Package ops implements the operator commands `slipway backup` and `slipway restore`: a consistent
// copy of the database, the blob store (every blob checked against its SHA-256) and the secret key.
package ops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"slipway/internal/storage/blob"
	"slipway/internal/storage/sqlite"
)

// Paths are the files of a running instance (SLIPWAY_DATA_DIR and SLIPWAY_SECRET_KEY_FILE).
type Paths struct{ DataDir, SecretKeyFile string }

// Manifest is MANIFEST.json of a backup.
type Manifest struct {
	CreatedAt     time.Time `json:"created_at"`
	SchemaVersion int       `json:"schema_version"`
	Versions      int64     `json:"versions"`
	Files         int64     `json:"files"`
	Blobs         int64     `json:"blobs"`
	Bytes         int64     `json:"bytes"`
}

const (
	dbName       = "slipway.db"
	keyName      = "secret.key"
	manifestName = "MANIFEST.json"
	blobsDir     = "blobs"
)

// Backup writes a backup of p into target, which must be empty or absent. It runs while the service
// serves: the database copy is consistent (VACUUM INTO), and blobs are content-addressed, so a blob
// written meanwhile is either complete or not yet listed.
func Backup(ctx context.Context, p Paths, target string, now func() time.Time) (Manifest, error) {
	if err := requireEmpty(target, "backup directory"); err != nil {
		return Manifest{}, err
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return Manifest{}, err
	}
	// Opening a missing database would create an empty one: there is nothing to back up then.
	if _, err := os.Stat(filepath.Join(p.DataDir, dbName)); err != nil {
		return Manifest{}, fmt.Errorf("no database to back up in %s: %w", p.DataDir, err)
	}
	db, err := sqlite.Open(ctx, filepath.Join(p.DataDir, dbName))
	if err != nil {
		return Manifest{}, err
	}
	err = db.BackupTo(ctx, filepath.Join(target, dbName))
	if cerr := db.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Manifest{}, err
	}
	c, err := sqlite.Inspect(ctx, filepath.Join(target, dbName))
	if err != nil {
		return Manifest{}, err
	}
	m := Manifest{CreatedAt: now().UTC(), SchemaVersion: c.SchemaVersion, Versions: c.Versions, Files: c.Files}
	err = walkBlobs(filepath.Join(p.DataDir, blobsDir), func(sum [32]byte, path, rel string) error {
		n, err := copyVerified(path, filepath.Join(target, blobsDir, rel), sum)
		m.Blobs++
		m.Bytes += n
		return err
	})
	if err != nil {
		return Manifest{}, err
	}
	if _, err := copyFile(p.SecretKeyFile, filepath.Join(target, keyName), nil); err != nil {
		return Manifest{}, fmt.Errorf("copy the secret key: %w", err)
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Manifest{}, err
	}
	return m, os.WriteFile(filepath.Join(target, manifestName), append(raw, '\n'), 0o600)
}

// Restore puts the backup in dir into p's data directory, which must be empty or absent. It checks the
// manifest, the database (integrity, Slipway 3 identity) and every blob's hash; on any failure the data
// directory is left empty and the error names the first problem.
func Restore(ctx context.Context, dir string, p Paths) (err error) {
	if err := requireEmpty(p.DataDir, "data directory (SLIPWAY_DATA_DIR)"); err != nil {
		return err
	}
	if _, err := os.Stat(p.SecretKeyFile); err == nil {
		return fmt.Errorf("the secret key file %s already exists; restore needs it absent", p.SecretKeyFile)
	}
	var m Manifest
	raw, err := os.ReadFile(filepath.Join(dir, manifestName)) //nolint:gosec // the backup the operator named
	if err != nil {
		return fmt.Errorf("%s is not a Slipway backup: %w", dir, err)
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("%s: %w", manifestName, err)
	}
	c, err := sqlite.Inspect(ctx, filepath.Join(dir, dbName))
	if err != nil {
		return err
	}
	if c.SchemaVersion != m.SchemaVersion || c.Versions != m.Versions || c.Files != m.Files {
		return fmt.Errorf("%s does not match %s (schema %d, %d versions, %d files)", dbName, manifestName, c.SchemaVersion, c.Versions, c.Files)
	}

	if err := os.MkdirAll(p.DataDir, 0o700); err != nil {
		return err
	}
	defer func() {
		if err != nil { // leave nothing half-restored behind
			entries, _ := os.ReadDir(p.DataDir)
			for _, e := range entries {
				_ = os.RemoveAll(filepath.Join(p.DataDir, e.Name()))
			}
			_ = os.Remove(p.SecretKeyFile)
		}
	}()
	if _, err := copyFile(filepath.Join(dir, dbName), filepath.Join(p.DataDir, dbName), nil); err != nil {
		return err
	}
	store, err := blob.Open(p.DataDir)
	if err != nil {
		return err
	}
	var blobs, bytes int64
	err = walkBlobs(filepath.Join(dir, blobsDir), func(sum [32]byte, path, _ string) error {
		f, err := os.Open(path) //nolint:gosec // a file of the backup the operator named
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if _, err := store.Put(ctx, f, st.Size(), sum); err != nil {
			return fmt.Errorf("blob %x: %w", sum, err)
		}
		blobs++
		bytes += st.Size()
		return nil
	})
	if err != nil {
		return err
	}
	if blobs != m.Blobs || bytes != m.Bytes {
		return fmt.Errorf("the backup holds %d blobs (%d bytes), %s lists %d (%d bytes)", blobs, bytes, manifestName, m.Blobs, m.Bytes)
	}
	if err := os.MkdirAll(filepath.Dir(p.SecretKeyFile), 0o700); err != nil {
		return err
	}
	_, err = copyFile(filepath.Join(dir, keyName), p.SecretKeyFile, nil)
	return err
}

func requireEmpty(dir, what string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("the %s %s must be empty or absent", what, dir)
	}
	return nil
}

// walkBlobs calls fn for every blob file under root (<aa>/<bb>/<64 hex>), with its path relative to root.
func walkBlobs(root string, fn func(sum [32]byte, path, rel string) error) error {
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, herr := hex.DecodeString(d.Name())
		if herr != nil || len(b) != 32 {
			return fmt.Errorf("unexpected file in the blob store: %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		return fn([32]byte(b), path, rel)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// copyVerified copies a blob and checks its content against sum.
func copyVerified(src, dst string, sum [32]byte) (int64, error) {
	h := sha256.New()
	n, err := copyFile(src, dst, h)
	if err != nil {
		return n, err
	}
	if [32]byte(h.Sum(nil)) != sum {
		return n, fmt.Errorf("blob %s does not match its SHA-256; the blob store is damaged", src)
	}
	return n, nil
}

func copyFile(src, dst string, also io.Writer) (int64, error) {
	in, err := os.Open(src) //nolint:gosec // a path from the instance's configuration or the backup
	if err != nil {
		return 0, err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return 0, err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // inside the target the operator named
	if err != nil {
		return 0, err
	}
	w := io.Writer(out)
	if also != nil {
		w = io.MultiWriter(out, also)
	}
	n, err := io.Copy(w, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return n, err
}
