package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// cacheKeep is the number of most recently used files kept in the cache.
const cacheKeep = 10

// maxFileSize bounds a download (the service's own limit is lower by default).
const maxFileSize = 4 << 30

var (
	errMismatch = errors.New("checksum mismatch")
	errStatus   = errors.New("unexpected response")
)

// Fetch makes sure the link's file is in the cache and returns its path. A cached copy is reused
// after re-verifying its hash. Downloads stream to a temporary file while hashing; the file is only
// moved into place when both the link's sha256 and the response ETag match.
func Fetch(ctx context.Context, client *http.Client, base, cacheDir string, l Link) (string, error) {
	dst := CachePath(cacheDir, l)
	if ok, err := verifyFile(dst, l.SHA256); err == nil && ok {
		now := time.Now()
		_ = os.Chtimes(filepath.Dir(dst), now, now) // mark as recently used
		return dst, nil
	}
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}

	// The host comes only from the helper's own config (never from the link), so this is not SSRF.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, DownloadURL(base, l), nil) // #nosec G704
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req) // #nosec G704 -- see above
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: %s from %s", errStatus, resp.Status, base) // not the URL: it holds the token
	}
	if want := `"sha256:` + l.SHA256 + `"`; resp.Header.Get("ETag") != want {
		return "", fmt.Errorf("%w: ETag %q, link expects %s", errMismatch, resp.Header.Get("ETag"), want)
	}

	tmp, err := os.CreateTemp(dir, ".part-*")
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		if !keep {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, maxFileSize+1))
	if err != nil {
		return "", err
	}
	if n > maxFileSize {
		return "", fmt.Errorf("%w: file larger than %d bytes", errStatus, int64(maxFileSize))
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != l.SHA256 {
		return "", fmt.Errorf("%w: downloaded %s, link expects %s", errMismatch, got, l.SHA256)
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return "", err
	}
	keep = true
	return dst, nil
}

// verifyFile reports whether path exists with the given SHA-256.
func verifyFile(path, want string) (bool, error) {
	f, err := os.Open(path) // #nosec G304 -- path is built from validated parts inside the cache
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return hex.EncodeToString(h.Sum(nil)) == want, nil
}

// PruneCache keeps the cacheKeep most recently used entries (one directory per sha256), never the
// one in use, and deletes the rest. Only directories named like a sha256 are touched.
func PruneCache(cacheDir, inUse string) error {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return err
	}
	type entry struct {
		name string
		mod  time.Time
	}
	var dirs []entry
	for _, e := range entries {
		if !e.IsDir() || !isHex64(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		dirs = append(dirs, entry{e.Name(), info.ModTime()})
	}
	slices.SortFunc(dirs, func(a, b entry) int { return b.mod.Compare(a.mod) })
	var errs []error
	for i, d := range dirs {
		if i < cacheKeep || d.name == inUse {
			continue
		}
		errs = append(errs, os.RemoveAll(filepath.Join(cacheDir, d.name)))
	}
	return errors.Join(errs...)
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
