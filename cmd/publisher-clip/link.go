package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"publishermcp/internal/domain"
)

// Scheme is the custom URL scheme the helper is registered for.
const Scheme = "publishermcp"

// DefaultBaseURL is used when no config file exists.
const DefaultBaseURL = "http://127.0.0.1:8484"

const maxLinkLength = 2048

// Link is a validated "copy file" link (contracts/clipboard-helper.md).
type Link struct {
	Project string
	Version string
	File    string
	SHA256  string // 64 lowercase hex characters
}

var errLink = errors.New("invalid link")

// ParseLink strictly validates a publishermcp://copy link. Only the four documented keys are
// allowed, each exactly once; names follow the service's own grammar. Any host or path other than
// "copy" is rejected: the link never decides where the helper fetches from.
func ParseLink(raw string) (Link, error) {
	if len(raw) > maxLinkLength {
		return Link{}, fmt.Errorf("%w: longer than %d characters", errLink, maxLinkLength)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Link{}, fmt.Errorf("%w: %w", errLink, err)
	}
	if !strings.EqualFold(u.Scheme, Scheme) || u.Host != "copy" || (u.Path != "" && u.Path != "/") ||
		u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return Link{}, fmt.Errorf("%w: expected %s://copy?<query>", errLink, Scheme)
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Link{}, fmt.Errorf("%w: query: %w", errLink, err)
	}
	allowed := map[string]bool{"project": true, "version": true, "file": true, "sha256": true}
	for k, vs := range q {
		if !allowed[k] {
			return Link{}, fmt.Errorf("%w: unknown key %q", errLink, k)
		}
		if len(vs) != 1 {
			return Link{}, fmt.Errorf("%w: key %q must appear once", errLink, k)
		}
	}
	l := Link{Project: q.Get("project"), Version: q.Get("version"), File: q.Get("file"), SHA256: strings.ToLower(q.Get("sha256"))}
	if err := domain.ValidateProjectName(l.Project); err != nil {
		return Link{}, fmt.Errorf("%w: project: %w", errLink, err)
	}
	if _, err := domain.ParseVersion(l.Version); err != nil {
		return Link{}, fmt.Errorf("%w: version: %w", errLink, err)
	}
	if err := domain.ValidateFileName(l.File); err != nil || filepath.Base(l.File) != l.File {
		return Link{}, fmt.Errorf("%w: file name %q", errLink, l.File)
	}
	if b, err := hex.DecodeString(l.SHA256); err != nil || len(b) != 32 {
		return Link{}, fmt.Errorf("%w: sha256 must be 64 hex characters", errLink)
	}
	return l, nil
}

// Config is the helper's own configuration (%APPDATA%\PublisherMCP\clip.json).
type Config struct {
	BaseURL string `json:"base_url"`
}

// LoadConfig reads the config file; a missing file yields the default base URL.
func LoadConfig(path string) (Config, error) {
	c := Config{BaseURL: DefaultBaseURL}
	b, err := os.ReadFile(path) // #nosec G304 -- the helper's own config path
	switch {
	case errors.Is(err, os.ErrNotExist):
		return c, nil
	case err != nil:
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	base, err := checkBaseURL(c.BaseURL)
	if err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	c.BaseURL = base
	return c, nil
}

// checkBaseURL accepts an http(s) origin, optionally with a path prefix, and returns it without a
// trailing slash.
func checkBaseURL(s string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("base_url must be an http(s) URL such as %s, got %q", DefaultBaseURL, s)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// FileURL is the download URL of the link's file on the configured service.
func FileURL(base string, l Link) string {
	return base + "/api/v1/projects/" + url.PathEscape(l.Project) + "/versions/" + url.PathEscape(l.Version) +
		"/files/" + url.PathEscape(l.File)
}

// CachePath is where the file is stored: <cache>\<sha256>\<local name>. The name was validated to be
// a plain file name and is made Windows-safe, so the path cannot leave the cache directory.
func CachePath(cacheDir string, l Link) string {
	return filepath.Join(cacheDir, l.SHA256, LocalName(l.File))
}

// LocalName makes a published file name safe as a Windows file name: characters Windows reserves
// (including ':', which would address an NTFS alternate data stream) become '_', trailing dots and
// spaces are dropped, and reserved device names (CON, NUL, COM1, ...) get a '_' prefix.
func LocalName(name string) string {
	b := []rune(name)
	for i, r := range b {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			b[i] = '_'
		}
	}
	s := strings.TrimRight(string(b), ". ")
	if s == "" {
		return "_"
	}
	stem, _, _ := strings.Cut(s, ".")
	switch strings.ToUpper(strings.TrimRight(stem, " ")) {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return "_" + s
	}
	return s
}
