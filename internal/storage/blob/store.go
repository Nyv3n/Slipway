package blob

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// Errors returned by Put. The service layer maps them to domain problems.
var (
	ErrChecksumMismatch = errors.New("blob: content does not match the declared SHA-256")
	ErrTooLarge         = errors.New("blob: content is larger than the declared size")
	ErrTooShort         = errors.New("blob: content is shorter than the declared size")
)

const copyBufSize = 64 << 10

var bufPool = sync.Pool{New: func() any { b := make([]byte, copyBufSize); return &b }}

// Store is a SHA-256 content-addressed file store:
//
//	<root>/blobs/<hex[0:2]>/<hex[2:4]>/<hex>   stored content
//	<root>/tmp/                                 in-progress writes
//
// Content is streamed through a hasher into a temp file, fsynced, verified, then atomically renamed
// into place. A blob path therefore only ever contains complete, verified content.
type Store struct {
	blobs string
	tmp   string
	knobs atomic.Pointer[TestingKnobs]
}

// TestingKnobs inject faults for crash and fault-injection tests (tests/integration/faults_test.go).
// Production code never sets them; nil fields do nothing.
type TestingKnobs struct {
	// WrapWrite wraps the temp file writer, e.g. to fail with "no space left on device".
	WrapWrite func(io.Writer) io.Writer
	// BeforeRename runs after the temp file is complete and synced, before it is renamed into place.
	BeforeRename func()
	// AfterRename runs once the content is in place.
	AfterRename func()
}

// SetTestingKnobs installs (or with nil removes) fault-injection hooks.
func (s *Store) SetTestingKnobs(k *TestingKnobs) { s.knobs.Store(k) }

// Open prepares the store directories and removes leftover temp files from a previous run.
func Open(root string) (*Store, error) {
	s := &Store{blobs: filepath.Join(root, "blobs"), tmp: filepath.Join(root, "tmp")}
	for _, d := range []string{s.blobs, s.tmp} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return nil, fmt.Errorf("blob: create %s: %w", d, err)
		}
	}
	entries, err := os.ReadDir(s.tmp)
	if err != nil {
		return nil, fmt.Errorf("blob: read tmp: %w", err)
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(s.tmp, e.Name())); err != nil {
			return nil, fmt.Errorf("blob: clean tmp: %w", err)
		}
	}
	return s, nil
}

// Path returns the content address of sum on disk.
func (s *Store) Path(sum [32]byte) string {
	h := hex.EncodeToString(sum[:])
	return filepath.Join(s.blobs, h[0:2], h[2:4], h)
}

// Exists reports whether content with this digest is stored.
func (s *Store) Exists(sum [32]byte) bool {
	_, err := os.Stat(s.Path(sum))
	return err == nil
}

// Open opens stored content for reading. The caller must close it.
func (s *Store) Open(sum [32]byte) (*os.File, error) {
	return os.Open(s.Path(sum))
}

// Delete removes stored content; deleting missing content is not an error.
func (s *Store) Delete(sum [32]byte) error {
	err := os.Remove(s.Path(sum))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Put streams exactly size bytes from r into the store and verifies them against want. It reports
// created=false when identical content was already stored (deduplication). On any error nothing is
// left behind.
func (s *Store) Put(ctx context.Context, r io.Reader, size int64, want [32]byte) (created bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f, err := s.tempFile()
	if err != nil {
		return false, err
	}
	tmpName := f.Name()
	defer func() {
		if f != nil {
			_ = f.Close()
		}
		if err != nil || !created {
			_ = os.Remove(tmpName)
		}
	}()

	h := sha256.New()
	bp := bufPool.Get().(*[]byte)
	defer bufPool.Put(bp)
	knobs := s.knobs.Load()
	var dst io.Writer = f
	if knobs != nil && knobs.WrapWrite != nil {
		dst = knobs.WrapWrite(f)
	}
	// Read one byte more than declared to detect oversized bodies without buffering.
	src := io.LimitReader(&ctxReader{ctx: ctx, r: r}, size+1)
	n, err := io.CopyBuffer(io.MultiWriter(dst, h), src, *bp)
	if err != nil {
		return false, err
	}
	switch {
	case n > size:
		return false, ErrTooLarge
	case n < size:
		return false, ErrTooShort
	}
	var got [32]byte
	h.Sum(got[:0])
	if got != want {
		return false, ErrChecksumMismatch
	}
	final := s.Path(want)
	if _, statErr := os.Stat(final); statErr == nil {
		return false, nil // already stored (deduplicated): no fsync needed; temp file removed by defer
	}
	if err := f.Sync(); err != nil {
		return false, fmt.Errorf("blob: sync: %w", err)
	}
	if err := f.Close(); err != nil {
		f = nil
		return false, fmt.Errorf("blob: close: %w", err)
	}
	f = nil

	dir := filepath.Dir(final)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return false, fmt.Errorf("blob: mkdir: %w", err)
	}
	if knobs != nil && knobs.BeforeRename != nil {
		knobs.BeforeRename()
	}
	if err := os.Rename(tmpName, final); err != nil {
		// A concurrent writer may have stored the same content first (on Windows the rename fails
		// if the target is open). Identical content means success.
		if _, statErr := os.Stat(final); statErr == nil {
			return false, nil
		}
		return false, fmt.Errorf("blob: rename: %w", err)
	}
	syncDir(dir)
	if knobs != nil && knobs.AfterRename != nil {
		knobs.AfterRename()
	}
	return true, nil
}

// CleanTemp removes temp files last modified before cutoff: leftovers of uploads whose process
// state was lost. Active uploads keep writing, so their files stay newer than any sane cutoff.
func (s *Store) CleanTemp(cutoff time.Time) (removed int, err error) {
	entries, err := os.ReadDir(s.tmp)
	if err != nil {
		return 0, fmt.Errorf("blob: read tmp: %w", err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(s.tmp, e.Name())); err == nil {
			removed++
		}
	}
	return removed, nil
}

func (s *Store) tempFile() (*os.File, error) {
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.tmp, hex.EncodeToString(rnd[:])), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("blob: create temp: %w", err)
	}
	return f, nil
}

// syncDir makes the rename durable on POSIX systems; Windows does not support directory fsync.
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	if d, err := os.Open(dir); err == nil { //nolint:gosec // dir is derived from a hex digest under the store root
		_ = d.Sync()
		_ = d.Close()
	}
}

// ctxReader aborts a long copy promptly when the request is cancelled.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// Walk calls fn for every stored blob with its digest and modification time, in no particular
// order. Files whose names are not digests are skipped.
func (s *Store) Walk(fn func(sum [32]byte, modTime time.Time) error) error {
	return filepath.WalkDir(s.blobs, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name := d.Name()
		var sum [32]byte
		if len(name) != 2*len(sum) || !isHex(name) {
			return nil // not content
		}
		_, _ = hex.Decode(sum[:], []byte(name)) // validated above
		info, err := d.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // removed meanwhile
			}
			return err
		}
		return fn(sum, info.ModTime())
	})
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
