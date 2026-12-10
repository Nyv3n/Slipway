package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the process configuration. Every field has a safe default, so the service starts with
// zero configuration (constitution Principle VI). Precedence: environment > JSON file > default.
type Config struct {
	// ListenAddr is the HTTP listen address inside the container. Publish it to the host on loopback
	// only (docker run -p 127.0.0.1:8484:8484).
	ListenAddr string `json:"listen_addr"`
	// DataDir holds the database, blobs, secret key and generated admin token.
	DataDir string `json:"data_dir"`
	// AllowedHosts are the Host header names (without port) accepted for requests. Requests with any
	// other Host are rejected (DNS-rebinding protection). Remote access means adding names here.
	AllowedHosts []string `json:"allowed_hosts"`
	// PublicBaseURL, if set, is used for links shared outside this machine (e.g. Discord messages).
	PublicBaseURL string `json:"public_base_url"`
	// LocalBaseURL, if set, overrides the request-derived base URL in upload links.
	LocalBaseURL string `json:"local_base_url"`
	// MaxFileSize is the global default maximum artifact size in bytes.
	MaxFileSize int64 `json:"max_file_size"`
	// UploadTTL is how long an upload session stays open.
	UploadTTL Duration `json:"upload_ttl"`
	// LogLevel is debug, info, warn or error.
	LogLevel string `json:"log_level"`
	// RateLimit is the sustained request rate per client address (requests/s); RateBurst is the
	// burst size. File uploads are not counted.
	RateLimit int `json:"rate_limit"`
	RateBurst int `json:"rate_burst"`

	// AdminToken / AdminTokenFile supply the admin credential (environment only, never the JSON file).
	AdminToken     string `json:"-"`
	AdminTokenFile string `json:"-"`

	// Sign-in through an OpenID Connect provider (FR-102, FR-103; contracts/hosted-mode.md).
	OIDCIssuer       string   `json:"oidc_issuer"`
	OIDCClientID     string   `json:"oidc_client_id"`
	OIDCClientSecret string   `json:"-"` // environment or secret file only
	OIDCGroupsClaim  string   `json:"oidc_groups_claim"`
	AllowedEmails    []string `json:"allowed_emails"`
	AllowedDomains   []string `json:"allowed_domains"`
	AllowedGroup     string   `json:"allowed_group"`
	AdminEmails      []string `json:"admin_emails"`
}

// SignInEnabled reports whether an identity provider is configured.
func (c Config) SignInEnabled() bool { return c.OIDCIssuer != "" }

// Defaults.
const (
	DefaultListenAddr  = "0.0.0.0:8484"
	DefaultDataDir     = "/data"
	DefaultMaxFileSize = 512 << 20
	DefaultUploadTTL   = time.Hour
	DefaultRateLimit   = 20
	DefaultRateBurst   = 40
	maxRate            = 100000
)

// Default returns the zero-configuration defaults.
func Default() Config {
	return Config{
		ListenAddr:   DefaultListenAddr,
		DataDir:      DefaultDataDir,
		AllowedHosts: []string{"127.0.0.1", "localhost", "::1"},
		MaxFileSize:  DefaultMaxFileSize,
		UploadTTL:    Duration(DefaultUploadTTL),
		LogLevel:     "info",
		RateLimit:    DefaultRateLimit,
		RateBurst:    DefaultRateBurst,
	}
}

// Load builds the configuration from defaults, the optional JSON file (PUBLISHER_CONFIG, default
// <data dir>/publisher.json) and environment variables, then validates it.
func Load(getenv func(string) string) (Config, error) {
	c := Default()
	if v := getenv("PUBLISHER_DATA_DIR"); v != "" {
		c.DataDir = v
	}
	path := getenv("PUBLISHER_CONFIG")
	explicit := path != ""
	if !explicit {
		path = filepath.Join(c.DataDir, "publisher.json")
	}
	if err := c.loadFile(path, explicit); err != nil {
		return Config{}, err
	}
	if err := c.applyEnv(getenv); err != nil {
		return Config{}, err
	}
	return c, c.Validate()
}

func (c *Config) loadFile(path string, required bool) error {
	b, err := os.ReadFile(path) //nolint:gosec // path comes from operator configuration, not request input
	if errors.Is(err, fs.ErrNotExist) && !required {
		return nil
	}
	if err != nil {
		return fmt.Errorf("config: read %s: %w", path, err)
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(c); err != nil {
		return fmt.Errorf("config: parse %s: %w", path, err)
	}
	return nil
}

func (c *Config) applyEnv(getenv func(string) string) error {
	str := map[string]*string{
		"PUBLISHER_LISTEN_ADDR":        &c.ListenAddr,
		"PUBLISHER_DATA_DIR":           &c.DataDir,
		"PUBLISHER_PUBLIC_BASE_URL":    &c.PublicBaseURL,
		"PUBLISHER_LOCAL_BASE_URL":     &c.LocalBaseURL,
		"PUBLISHER_LOG_LEVEL":          &c.LogLevel,
		"PUBLISHER_ADMIN_TOKEN":        &c.AdminToken,
		"PUBLISHER_ADMIN_TOKEN_FILE":   &c.AdminTokenFile,
		"PUBLISHER_OIDC_ISSUER":        &c.OIDCIssuer,
		"PUBLISHER_OIDC_CLIENT_ID":     &c.OIDCClientID,
		"PUBLISHER_OIDC_CLIENT_SECRET": &c.OIDCClientSecret,
		"PUBLISHER_OIDC_GROUPS_CLAIM":  &c.OIDCGroupsClaim,
		"PUBLISHER_ALLOWED_GROUP":      &c.AllowedGroup,
	}
	for k, p := range str {
		if v := getenv(k); v != "" {
			*p = v
		}
	}
	if v := getenv("PUBLISHER_ALLOWED_HOSTS"); v != "" {
		c.AllowedHosts = splitList(v)
	}
	for k, p := range map[string]*[]string{"PUBLISHER_ALLOWED_EMAILS": &c.AllowedEmails, "PUBLISHER_ALLOWED_DOMAINS": &c.AllowedDomains,
		"PUBLISHER_ADMIN_EMAILS": &c.AdminEmails} {
		if v := getenv(k); v != "" {
			*p = splitList(v)
		}
	}
	if f := getenv("PUBLISHER_OIDC_CLIENT_SECRET_FILE"); f != "" && c.OIDCClientSecret == "" {
		b, err := os.ReadFile(f) //nolint:gosec // path comes from operator configuration
		if err != nil {
			return fmt.Errorf("config: PUBLISHER_OIDC_CLIENT_SECRET_FILE: %w", err)
		}
		c.OIDCClientSecret = strings.TrimSpace(string(b))
	}
	if v := getenv("PUBLISHER_MAX_FILE_SIZE"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return fmt.Errorf("config: PUBLISHER_MAX_FILE_SIZE: %w", err)
		}
		c.MaxFileSize = n
	}
	for k, p := range map[string]*int{"PUBLISHER_RATE_LIMIT": &c.RateLimit, "PUBLISHER_RATE_BURST": &c.RateBurst} {
		if v := getenv(k); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return fmt.Errorf("config: %s: %w", k, err)
			}
			*p = n
		}
	}
	if v := getenv("PUBLISHER_UPLOAD_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("config: PUBLISHER_UPLOAD_TTL: %w", err)
		}
		c.UploadTTL = Duration(d)
	}
	return nil
}

// Validate checks value ranges and formats.
func (c Config) Validate() error {
	var errs []error
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		errs = append(errs, fmt.Errorf("listen_addr %q: %w", c.ListenAddr, err))
	}
	if c.DataDir == "" {
		errs = append(errs, errors.New("data_dir must not be empty"))
	}
	if len(c.AllowedHosts) == 0 {
		errs = append(errs, errors.New("allowed_hosts must not be empty"))
	}
	for _, h := range c.AllowedHosts {
		if h == "" || h == "*" || strings.ContainsAny(h, ":/ ") && net.ParseIP(h) == nil {
			errs = append(errs, fmt.Errorf("allowed_hosts entry %q must be a host name or IP without port or wildcard", h))
		}
	}
	for name, u := range map[string]string{"public_base_url": c.PublicBaseURL, "local_base_url": c.LocalBaseURL} {
		if u == "" {
			continue
		}
		pu, err := url.Parse(u)
		if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" || pu.Path != "" && pu.Path != "/" {
			errs = append(errs, fmt.Errorf("%s %q must be an absolute http(s) URL without path", name, u))
		}
	}
	if c.MaxFileSize < 1 {
		errs = append(errs, errors.New("max_file_size must be positive"))
	}
	if time.Duration(c.UploadTTL) < time.Minute {
		errs = append(errs, errors.New("upload_ttl must be at least 1m"))
	}
	if c.RateLimit < 1 || c.RateLimit > maxRate {
		errs = append(errs, fmt.Errorf("rate_limit must be 1-%d requests per second", maxRate))
	}
	if c.RateBurst < c.RateLimit || c.RateBurst > maxRate {
		errs = append(errs, fmt.Errorf("rate_burst must be at least rate_limit and at most %d", maxRate))
	}
	errs = append(errs, c.validateSignIn()...)
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf("log_level %q must be debug, info, warn or error", c.LogLevel))
	}
	return errors.Join(errs...)
}

// validateSignIn checks the identity provider settings as a set: all required ones, an https
// public base URL (http only on loopback) and a non-empty allow-list.
func (c Config) validateSignIn() []error {
	if !c.SignInEnabled() {
		return nil
	}
	var errs []error
	issuerOK := false
	if u, err := url.Parse(c.OIDCIssuer); err == nil && u.Host != "" {
		switch u.Scheme {
		case "https":
			issuerOK = true
		case "http":
			issuerOK = isLoopbackHost(u.Hostname()) || c.devIssuerAllowed()
		}
	}
	if !issuerOK {
		errs = append(errs, fmt.Errorf("oidc_issuer %q must be an https URL (http only for a loopback or development provider)", c.OIDCIssuer))
	}
	if c.OIDCClientID == "" {
		errs = append(errs, errors.New("PUBLISHER_OIDC_CLIENT_ID is required with PUBLISHER_OIDC_ISSUER"))
	}
	if c.OIDCClientSecret == "" {
		errs = append(errs, errors.New("PUBLISHER_OIDC_CLIENT_SECRET (or _FILE) is required with PUBLISHER_OIDC_ISSUER"))
	}
	if c.PublicBaseURL == "" {
		errs = append(errs, errors.New("PUBLISHER_PUBLIC_BASE_URL is required with PUBLISHER_OIDC_ISSUER (the sign-in redirect is built from it)"))
	} else if u, err := url.Parse(c.PublicBaseURL); err == nil && u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		errs = append(errs, fmt.Errorf("public_base_url %q must use https; plain http is only allowed on loopback for development", c.PublicBaseURL))
	}
	if len(c.AllowedEmails) == 0 && len(c.AllowedDomains) == 0 && c.AllowedGroup == "" {
		errs = append(errs, errors.New("set at least one of PUBLISHER_ALLOWED_EMAILS, PUBLISHER_ALLOWED_DOMAINS or PUBLISHER_ALLOWED_GROUP"))
	}
	if len(c.AdminEmails) == 0 {
		errs = append(errs, errors.New("PUBLISHER_ADMIN_EMAILS is required with PUBLISHER_OIDC_ISSUER (at least one admin)"))
	}
	return errs
}

// devIssuerAllowed lets a development setup (loopback public base URL) use a plain-http provider
// on another host, such as the development provider through host.docker.internal.
func (c Config) devIssuerAllowed() bool {
	u, err := url.Parse(c.PublicBaseURL)
	return err == nil && u.Scheme == "http" && isLoopbackHost(u.Hostname())
}

func isLoopbackHost(h string) bool {
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// IsAllowedHost reports whether a Host header value (with or without port) is allowed.
func (c Config) IsAllowedHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	for _, a := range c.AllowedHosts {
		if strings.EqualFold(strings.Trim(a, "[]"), host) {
			return true
		}
	}
	return false
}

func splitList(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Duration is a time.Duration that reads "1h30m" style strings from JSON.
type Duration time.Duration

// UnmarshalJSON implements json.Unmarshaler.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// MarshalJSON implements json.Marshaler.
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}
