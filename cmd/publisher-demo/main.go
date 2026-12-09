// Command publisher-demo runs a local PublisherMCP instance filled with demo data, for reviewing the
// website, REST API and MCP endpoint without publishing anything real. Not for production: it uses a
// fixed, publicly known admin token.
//
//	go run ./cmd/publisher-demo            # http://127.0.0.1:8485, data in .cache/demo
//	go run ./cmd/publisher-demo -reset     # start over with fresh demo data
//	go run ./cmd/publisher-demo -seed http://127.0.0.1:8486 -token <admin token>
//	                                       # seed a running, empty instance (e.g. a container) and exit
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
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"publishermcp/internal/app"
	"publishermcp/internal/config"
	"publishermcp/internal/devseed"
	webui "publishermcp/web"
)

// AdminToken is the demo instance's admin token. It is public by design: never use it elsewhere.
const AdminToken = "demo-admin-token-not-a-secret-0123456789"

func main() {
	addr := flag.String("addr", "127.0.0.1:8485", "listen address")
	dataDir := flag.String("data", filepath.Join(".cache", "demo"), "data directory (created if missing)")
	reset := flag.Bool("reset", false, "delete the data directory first and seed fresh demo data")
	webDir := flag.String("web", filepath.Join("web", "dist"), "website build directory (ignored when the website is embedded)")
	large := flag.Int("large", 1000, "versions of the stress-test project (0 = none)")
	seed := flag.String("seed", "", "instead of serving: seed the running, empty instance at this base URL and exit")
	token := flag.String("token", AdminToken, "admin token of the instance given with -seed")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	if *seed != "" {
		err = seedRemote(ctx, *seed, *token, *large)
	} else {
		err = run(ctx, *addr, *dataDir, *webDir, *reset, *large)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "publisher-demo:", err)
		os.Exit(1)
	}
}

// clock is the instance clock; seeding moves it back so versions get realistic publish dates.
type clock struct{ age atomic.Int64 }

func (c *clock) Now() time.Time         { return time.Now().Add(-time.Duration(c.age.Load())) }
func (c *clock) SetAge(d time.Duration) { c.age.Store(int64(d)) }

func run(ctx context.Context, addr, dataDir, webDir string, reset bool, large int) error {
	if reset {
		if err := os.RemoveAll(dataDir); err != nil {
			return fmt.Errorf("reset: %w", err)
		}
	}
	_, statErr := os.Stat(filepath.Join(dataDir, "publisher.db"))
	fresh := errors.Is(statErr, fs.ErrNotExist)

	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	cfg, err := config.Load(func(k string) string {
		switch k {
		case "PUBLISHER_DATA_DIR":
			return dataDir
		case "PUBLISHER_LISTEN_ADDR":
			return addr
		case "PUBLISHER_ADMIN_TOKEN":
			return AdminToken
		case "PUBLISHER_LOCAL_BASE_URL":
			return "http://" + net.JoinHostPort(host, port)
		}
		return ""
	})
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

	if fresh {
		start := time.Now()
		fmt.Fprintln(os.Stderr, "seeding demo data …")
		if err := devseed.Seed(ctx, devseed.Options{
			Handler: a.Handler, Host: net.JoinHostPort(host, port), AdminToken: AdminToken,
			SetAge: clk.SetAge, LargeVersions: large,
		}); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "seeded in %s\n", time.Since(start).Round(time.Millisecond))
	}

	stopEvents := a.StartEvents(ctx)
	defer stopEvents()
	srv := &http.Server{Handler: a.Handler, ReadHeaderTimeout: 10 * time.Second}
	srv.RegisterOnShutdown(stopEvents)
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "\nPublisherMCP demo running\n  website:     http://%s/\n  REST API:    http://%s/api/v1/projects\n"+
		"  MCP:         http://%s/mcp\n  admin token: %s  (demo only)\n  data:        %s\nPress Ctrl+C to stop.\n",
		addr, addr, addr, AdminToken, dataDir)
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}

// seedRemote seeds a running instance through its REST API, e.g. a container started from the image.
// Publish dates are all "now" because the remote clock cannot be moved back. The instance needs a
// raised rate limit (PUBLISHER_RATE_LIMIT), since seeding sends thousands of requests.
func seedRemote(ctx context.Context, base, token string, large int) error {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("-seed %q must be an http(s) base URL", base)
	}
	start := time.Now()
	fmt.Fprintf(os.Stderr, "seeding %s …\n", base)
	if err := devseed.Seed(ctx, devseed.Options{
		Handler: httputil.NewSingleHostReverseProxy(u), Host: u.Host, AdminToken: token, LargeVersions: large,
	}); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "seeded in %s\n", time.Since(start).Round(time.Millisecond))
	return nil
}
