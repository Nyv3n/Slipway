// Command publisher-devidp is a development OpenID provider for running PublisherMCP locally (the
// binary, `go run ./cmd/publisher`, or the container) without a real identity provider. Its picker
// page lets anyone sign in as one of the fixed test people, so it only ever listens on loopback:
// never expose it or use it in production.
//
//	go run ./cmd/publisher-devidp                  # issuer http://127.0.0.1:8495
//
// then start the publisher with the variables it prints. In a container the provider shares the
// publisher's network namespace and must bind all interfaces (-allow-any-address); Compose then
// publishes its port on the host's loopback only (compose.dev.yaml).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"publishermcp/internal/devidp"
)

// Client defaults match compose.dev.yaml and the README; the secret is public by design.
const (
	defaultClientID     = "publisher-dev"
	defaultClientSecret = "dev-client-secret-not-a-secret" //nolint:gosec // G101: public development value, loopback only
)

// People are the fixed test identities: Alice is meant to be the admin; Mallory is outside the
// usual allow-list (example.test), to try the "access not granted" page.
var People = []devidp.Person{
	{Email: "alice@example.test", Name: "Alice"},
	{Email: "bob@example.test", Name: "Bob"},
	{Email: "carol@example.test", Name: "Carol"},
	{Email: "mallory@evil.test", Name: "Mallory"},
}

type options struct {
	addr, issuer, clientID, clientSecret, redirects string
	anyAddress                                      bool
}

func main() {
	var o options
	flag.StringVar(&o.addr, "addr", "127.0.0.1:8495", "listen address (loopback unless -allow-any-address)")
	flag.StringVar(&o.issuer, "issuer", "", "issuer URL as the browser and the publisher reach it (default http://<addr>)")
	flag.StringVar(&o.clientID, "client-id", defaultClientID, "accepted client ID")
	flag.StringVar(&o.clientSecret, "client-secret", defaultClientSecret, "accepted client secret")
	flag.StringVar(&o.redirects, "redirect", "http://127.0.0.1:8484/auth/callback", "allowed redirect URIs, comma-separated")
	flag.BoolVar(&o.anyAddress, "allow-any-address", false, "bind a non-loopback address (containers sharing the publisher's network namespace only)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, o, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "publisher-devidp:", err)
		os.Exit(1)
	}
}

// check validates the options and returns the issuer: the listen address must be loopback (unless
// explicitly allowed), the issuer a plain-http loopback URL, and redirects loopback URLs too, so the
// provider can never sign anyone in to a public service.
func (o options) check() (string, []string, error) {
	host, _, err := net.SplitHostPort(o.addr)
	if err != nil {
		return "", nil, fmt.Errorf("-addr %q: %w", o.addr, err)
	}
	if !o.anyAddress && !loopback(host) {
		return "", nil, fmt.Errorf("-addr %q is not a loopback address; anyone reaching it could sign in as a test person", o.addr)
	}
	issuer := o.issuer
	if issuer == "" {
		issuer = "http://" + o.addr
	}
	issuer = strings.TrimRight(issuer, "/")
	if err := loopbackURL(issuer); err != nil {
		return "", nil, fmt.Errorf("-issuer: %w", err)
	}
	var redirects []string
	for _, r := range strings.Split(o.redirects, ",") {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if err := loopbackURL(r); err != nil {
			return "", nil, fmt.Errorf("-redirect: %w", err)
		}
		redirects = append(redirects, r)
	}
	if len(redirects) == 0 {
		return "", nil, errors.New("-redirect: at least one redirect URI is needed")
	}
	return issuer, redirects, nil
}

func run(ctx context.Context, o options, out io.Writer) error {
	issuer, redirects, err := o.check()
	if err != nil {
		return err
	}
	idp, err := devidp.New(devidp.Options{Issuer: issuer, ClientID: o.clientID, ClientSecret: o.clientSecret,
		RedirectURIs: redirects, People: People})
	if err != nil {
		return err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", o.addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: idp.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	base, _, _ := strings.Cut(strings.TrimPrefix(redirects[0], "http://"), "/")
	_, _ = fmt.Fprintf(out, `Development identity provider at %s (test people: %s).
Start the publisher with:
  PUBLISHER_PUBLIC_BASE_URL=http://%s
  PUBLISHER_OIDC_ISSUER=%s
  PUBLISHER_OIDC_CLIENT_ID=%s
  PUBLISHER_OIDC_CLIENT_SECRET=%s
  PUBLISHER_ALLOWED_DOMAINS=example.test
  PUBLISHER_ADMIN_EMAILS=%s
`, issuer, names(), base, issuer, o.clientID, o.clientSecret, People[0].Email)

	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown) //nolint:contextcheck // the run context is already done
	case err := <-errc:
		return err
	}
}

func names() string {
	s := make([]string, len(People))
	for i, p := range People {
		s[i] = p.Email
	}
	return strings.Join(s, ", ")
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func loopbackURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Host == "" || !loopback(u.Hostname()) {
		return fmt.Errorf("%q must be a plain-http loopback URL such as http://127.0.0.1:8495", raw)
	}
	return nil
}
