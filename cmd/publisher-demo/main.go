// Command publisher-demo runs a local PublisherMCP instance filled with demo data, for reviewing the
// website, REST API and MCP endpoint without publishing anything real. It starts its own development
// identity provider on loopback, where anyone can sign in as one of the test people: never expose
// it or use it in production.
//
//	go run ./cmd/publisher-demo            # http://127.0.0.1:8485, data in .cache/demo
//	go run ./cmd/publisher-demo -reset     # start over with fresh demo data
//
// The website is served from web/dist (build it with `pnpm --dir web build`), or from the embedded
// copy when built with -tags embedweb.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"publishermcp/internal/app"
	"publishermcp/internal/config"
	"publishermcp/internal/devidp"
	"publishermcp/internal/devseed"
	webui "publishermcp/web"
)

// The demo's test people; alice is the admin who owns the demo projects.
var people = []devidp.Person{
	{Email: "alice@example.test", Name: "Alice (admin)"},
	{Email: "bob@example.test", Name: "Bob"},
	{Email: "carol@example.test", Name: "Carol"},
}

// clientSecret is the demo provider's client secret; public by design, loopback only.
const clientSecret = "demo-client-secret-not-a-secret" //nolint:gosec // G101: public demo value, loopback only

func main() {
	addr := flag.String("addr", "127.0.0.1:8485", "listen address")
	dataDir := flag.String("data", filepath.Join(".cache", "demo"), "data directory (created if missing)")
	reset := flag.Bool("reset", false, "delete the data directory first and seed fresh demo data")
	webDir := flag.String("web", filepath.Join("web", "dist"), "website build directory (ignored when the website is embedded)")
	idpAddr := flag.String("idp", "127.0.0.1:8495", "listen address of the development identity provider (loopback)")
	large := flag.Int("large", 1000, "versions of the stress-test project (0 = none)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *addr, *idpAddr, *dataDir, *webDir, *reset, *large); err != nil {
		fmt.Fprintln(os.Stderr, "publisher-demo:", err)
		os.Exit(1)
	}
}

// clock is the instance clock; seeding moves it back so versions get realistic publish dates.
type clock struct{ age atomic.Int64 }

func (c *clock) Now() time.Time         { return time.Now().Add(-time.Duration(c.age.Load())) }
func (c *clock) SetAge(d time.Duration) { c.age.Store(int64(d)) }

func run(ctx context.Context, addr, idpAddr, dataDir, webDir string, reset bool, large int) error {
	if reset {
		if err := os.RemoveAll(dataDir); err != nil {
			return fmt.Errorf("reset: %w", err)
		}
	}
	_, statErr := os.Stat(filepath.Join(dataDir, "publisher.db"))
	fresh := errors.Is(statErr, fs.ErrNotExist)

	base, issuer := "http://"+addr, "http://"+idpAddr
	idp, err := devidp.New(devidp.Options{Issuer: issuer, ClientID: "publisher-demo", ClientSecret: clientSecret,
		RedirectURIs: []string{base + "/auth/callback"}, People: people})
	if err != nil {
		return err
	}
	var lc net.ListenConfig
	idpLn, err := lc.Listen(ctx, "tcp", idpAddr)
	if err != nil {
		return fmt.Errorf("identity provider: %w", err)
	}
	idpSrv := &http.Server{Handler: idp.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = idpSrv.Serve(idpLn) }()
	defer func() { _ = idpSrv.Close() }()

	env := map[string]string{
		"PUBLISHER_DATA_DIR": dataDir, "PUBLISHER_LISTEN_ADDR": addr, "PUBLISHER_PUBLIC_BASE_URL": base,
		"PUBLISHER_OIDC_ISSUER": issuer, "PUBLISHER_OIDC_CLIENT_ID": "publisher-demo", "PUBLISHER_OIDC_CLIENT_SECRET": clientSecret,
		"PUBLISHER_ALLOWED_DOMAINS": "example.test", "PUBLISHER_ADMIN_EMAILS": people[0].Email,
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

	web := webui.FS()
	if web == nil {
		if _, err := os.Stat(filepath.Join(webDir, "index.html")); err == nil {
			web = os.DirFS(webDir)
		} else {
			fmt.Fprintf(os.Stderr, "note: %s/index.html not found; build the website with `pnpm --dir web build`\n", webDir)
		}
	}
	clk := &clock{}
	a, err := app.New(ctx, cfg, log, app.Options{Version: "demo", WebFS: web, Now: clk.Now})
	if err != nil {
		return err
	}
	defer func() { _ = a.Close() }()

	stopEvents := a.StartEvents(ctx)
	defer stopEvents()
	srv := &http.Server{Handler: a.Handler, ReadHeaderTimeout: 10 * time.Second}
	srv.RegisterOnShutdown(stopEvents)
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	if fresh {
		// The seed signs in as the admin through the provider, then drives the API in-process.
		start := time.Now()
		fmt.Fprintln(os.Stderr, "seeding demo data …")
		session, err := devidp.SignIn(ctx, nil, base, people[0].Email)
		if err != nil {
			return fmt.Errorf("sign in for seeding: %w", err)
		}
		if err := devseed.Seed(ctx, devseed.Options{
			Handler: a.Handler, Host: addr, Session: session, SetAge: clk.SetAge, LargeVersions: large,
		}); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "seeded in %s\n", time.Since(start).Round(time.Millisecond))
	}
	fmt.Fprintf(os.Stderr, "\nPublisherMCP demo running\n  website:  %s/  (sign in as alice@example.test, the admin, or bob/carol)\n"+
		"  MCP:      %s/mcp\n  provider: %s  (development only, anyone can sign in)\n  data:     %s\nPress Ctrl+C to stop.\n",
		base, base, issuer, dataDir)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}
