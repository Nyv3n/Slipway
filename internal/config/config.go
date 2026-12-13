package config

import (
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Nyv3n/webmcp-kit/config"
)

// Prefix is the prefix of every Slipway setting.
const Prefix = "SLIPWAY"

// Config is the process configuration.
type Config struct {
	config.Kit
	// MaxFileSize is the global default maximum artifact size in bytes.
	MaxFileSize int64
	// UploadTTL is how long an upload session stays open.
	UploadTTL time.Duration
}

// Slipway's defaults that differ from the kit's.
const (
	DefaultListenAddr  = "0.0.0.0:8484"
	DefaultMaxFileSize = 512 << 20
	DefaultUploadTTL   = time.Hour
)

// peopleHint is added to the refusal of 2.x allow-list settings.
const peopleHint = "people are managed in the app (People screen)"

// Env is where settings come from.
type Env struct {
	Lookup  func(string) (string, bool)
	Environ []string
}

// OSEnv is the process environment.
func OSEnv() Env { return Env{Lookup: os.LookupEnv, Environ: os.Environ()} }

// MapEnv is an environment held in a map (tests and tools).
func MapEnv(m map[string]string) Env {
	env := make([]string, 0, len(m))
	for k, v := range m {
		env = append(env, k+"="+v)
	}
	return Env{Lookup: func(k string) (string, bool) { v, ok := m[k]; return v, ok }, Environ: env}
}

// Load reads and validates the configuration; the error lists every problem, one per line.
func Load(env Env) (Config, error) {
	l := config.NewLoader(Prefix, env.Lookup, env.Environ)
	l.SetDefault("LISTEN_ADDR", DefaultListenAddr)
	for _, old := range []string{"ALLOWED_EMAILS", "ALLOWED_DOMAINS", "ALLOWED_GROUP"} {
		l.Renamed(old, peopleHint)
	}
	c := Config{Kit: config.LoadKit(l)}
	c.MaxFileSize = int64(l.Int("MAX_FILE_SIZE", DefaultMaxFileSize, 1, 1<<40))
	c.UploadTTL = l.Duration("UPLOAD_TTL", DefaultUploadTTL, time.Minute)
	return c, l.Finish()
}

// Effective lists the non-secret settings for check-config.
func (c Config) Effective() []config.Setting {
	return append(c.Kit.Effective(),
		config.Setting{Name: Prefix + "_MAX_FILE_SIZE", Value: itoa(c.MaxFileSize)},
		config.Setting{Name: Prefix + "_UPLOAD_TTL", Value: c.UploadTTL.String()})
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// PublicBaseURL is the public URL as a string without a trailing slash.
func (c Config) PublicBaseURL() string {
	if c.PublicURL == nil {
		return ""
	}
	return strings.TrimSuffix(c.PublicURL.String(), "/")
}

// IsAllowedHost reports whether a Host header value (with or without port) is allowed: the public
// URL's host, or a loopback name (container health checks and local development).
func (c Config) IsAllowedHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	if config.IsLoopbackHost(host) {
		return true
	}
	return c.PublicURL != nil && strings.EqualFold(strings.Trim(c.PublicURL.Hostname(), "[]"), host)
}
