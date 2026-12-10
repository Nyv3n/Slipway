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

// Config is the process configuration of the hosted service (constitution Principle VI,
// contracts/hosted-mode.md). The sign-in settings, the public base URL and the allow-list are
// required; everything else has a safe default. Precedence: environment > JSON file > default.
type Config struct {
	// ListenAddr is the HTTP listen address inside the container, reached through the TLS proxy.
	ListenAddr string `json:"listen_addr"`
	// DataDir holds the database, blobs and the secret key.
	DataDir string `json:"data_dir"`
	// PublicBaseURL is the service's public URL (https; http only on loopback for development). It
	// is the base of every link the service hands out, and its host is the only accepted Host
	// header besides loopback names (DNS-rebinding protection).
	PublicBaseURL string `json:"public_base_url"`
	// TrustedProxies are the addresses and CIDR ranges whose X-Forwarded-For and X-Forwarded-Proto
	// headers are believed (default: loopback and the Docker bridge range).
	TrustedProxies []string `json:"trusted_proxies"`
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

	// AdminToken / AdminTokenFile supply the optional break-glass admin token (environment only,
	// never the JSON file, never generated); AdminTokenDisabled ignores a configured one.
	AdminToken         string `json:"-"`
	AdminTokenFile     string `json:"-"`
	AdminTokenDisabled bool   `json:"-"`

	// SessionIdle and SessionMax limit website sessions (FR-104).
	SessionIdle Duration `json:"session_idle"`
	SessionMax  Duration `json:"session_max"`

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

// Defaults.
const (
	DefaultListenAddr  = "0.0.0.0:8484"
	DefaultDataDir     = "/data"
	DefaultMaxFileSize = 512 << 20
	DefaultUploadTTL   = time.Hour
	DefaultRateLimit   = 20
	DefaultRateBurst   = 40
	maxRate            = 100000
	DefaultSessionIdle = 12 * time.Hour
	DefaultSessionMax  = 7 * 24 * time.Hour
)

// DefaultTrustedProxies are loopback and the Docker bridge range, where the TLS proxy runs in the
// documented Compose setup.
var DefaultTrustedProxies = []string{"127.0.0.0/8", "::1/128", "172.16.0.0/12"}

// Default returns the defaults of the optional settings.
func Default() Config {
	return Config{
		ListenAddr:      DefaultListenAddr,
		DataDir:         DefaultDataDir,
		TrustedProxies:  DefaultTrustedProxies,
		MaxFileSize:     DefaultMaxFileSize,
		UploadTTL:       Duration(DefaultUploadTTL),
		LogLevel:        "info",
		RateLimit:       DefaultRateLimit,
		RateBurst:       DefaultRateBurst,
		SessionIdle:     Duration(DefaultSessionIdle),
		SessionMax:      Duration(DefaultSessionMax),
		OIDCGroupsClaim: "groups",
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
	for k, p := range map[string]*[]string{"PUBLISHER_TRUSTED_PROXIES": &c.TrustedProxies, "PUBLISHER_ALLOWED_EMAILS": &c.AllowedEmails, "PUBLISHER_ALLOWED_DOMAINS": &c.AllowedDomains,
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
	for k, p := range map[string]*Duration{"PUBLISHER_UPLOAD_TTL": &c.UploadTTL, "PUBLISHER_SESSION_IDLE": &c.SessionIdle,
		"PUBLISHER_SESSION_MAX": &c.SessionMax} {
		if v := getenv(k); v != "" {
			d, err := time.ParseDuration(v)
			if err != nil {
				return fmt.Errorf("config: %s: %w", k, err)
			}
			*p = Duration(d)
		}
	}
	if v := getenv("PUBLISHER_ADMIN_TOKEN_DISABLED"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("config: PUBLISHER_ADMIN_TOKEN_DISABLED: %w", err)
		}
		c.AdminTokenDisabled = b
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
	for _, p := range c.TrustedProxies {
		if _, err := ParseProxy(p); err != nil {
			errs = append(errs, err)
		}
	}
	if time.Duration(c.SessionIdle) < time.Minute || c.SessionMax < c.SessionIdle {
		errs = append(errs, errors.New("session_idle must be at least 1m and session_max at least session_idle"))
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

// validateSignIn checks the required settings: the identity provider, an https public base URL
// (http only on loopback), a non-empty allow-list and at least one admin.
func (c Config) validateSignIn() []error {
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
	switch {
	case c.OIDCIssuer == "":
		errs = append(errs, errors.New("PUBLISHER_OIDC_ISSUER is required: the URL of your OpenID Connect provider"))
	case !issuerOK:
		errs = append(errs, fmt.Errorf("oidc_issuer %q must be an https URL (http only for a loopback or development provider)", c.OIDCIssuer))
	}
	if c.OIDCClientID == "" {
		errs = append(errs, errors.New("PUBLISHER_OIDC_CLIENT_ID is required: the client registered at the provider"))
	}
	if c.OIDCClientSecret == "" {
		errs = append(errs, errors.New("PUBLISHER_OIDC_CLIENT_SECRET (or PUBLISHER_OIDC_CLIENT_SECRET_FILE) is required"))
	}
	pu, err := url.Parse(c.PublicBaseURL)
	switch {
	case c.PublicBaseURL == "":
		errs = append(errs, errors.New("PUBLISHER_PUBLIC_BASE_URL is required: the https URL people open (the sign-in redirect is built from it)"))
	case err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" || pu.Path != "" && pu.Path != "/":
		errs = append(errs, fmt.Errorf("public_base_url %q must be an absolute https URL without path", c.PublicBaseURL))
	case pu.Scheme == "http" && !isLoopbackHost(pu.Hostname()):
		errs = append(errs, fmt.Errorf("public_base_url %q must use https; plain http is only allowed on loopback for development", c.PublicBaseURL))
	}
	if len(c.AllowedEmails) == 0 && len(c.AllowedDomains) == 0 && c.AllowedGroup == "" {
		errs = append(errs, errors.New("set at least one of PUBLISHER_ALLOWED_EMAILS, PUBLISHER_ALLOWED_DOMAINS or PUBLISHER_ALLOWED_GROUP"))
	}
	if len(c.AdminEmails) == 0 {
		errs = append(errs, errors.New("PUBLISHER_ADMIN_EMAILS is required (at least one admin)"))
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

// IsAllowedHost reports whether a Host header value (with or without port) is allowed: the public
// base URL's host, or a loopback name (container health checks and local development).
func (c Config) IsAllowedHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	if isLoopbackHost(host) {
		return true
	}
	u, err := url.Parse(c.PublicBaseURL)
	return err == nil && strings.EqualFold(strings.Trim(u.Hostname(), "[]"), host)
}

// ParseProxy parses a trusted proxy entry: an IP address or a CIDR range.
func ParseProxy(s string) (*net.IPNet, error) {
	if _, n, err := net.ParseCIDR(s); err == nil {
		return n, nil
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return nil, fmt.Errorf("trusted_proxies entry %q must be an IP address or CIDR range", s)
	}
	bits := 128
	if ip4 := ip.To4(); ip4 != nil {
		ip, bits = ip4, 32
	}
	return &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}, nil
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
