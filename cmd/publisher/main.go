// Command publisher runs the PublisherMCP service: MCP server (/mcp), REST API (/api/v1) and the
// embedded website (/) on one port.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"syscall"
	"time"

	"publishermcp/internal/auth"
	"publishermcp/internal/config"
	"publishermcp/internal/storage/blob"
	"publishermcp/internal/storage/sqlite"
	"publishermcp/internal/transport/mcp"
	"publishermcp/internal/transport/rest"
	"publishermcp/internal/transport/web"
	webui "publishermcp/web"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

const (
	defaultMemoryLimit = 96 << 20
	shutdownTimeout    = 15 * time.Second
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck(os.Getenv))
	}
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stderr, nil); err != nil {
		fmt.Fprintln(os.Stderr, "publisher:", err)
		os.Exit(1)
	}
}

// run starts the service and blocks until ctx is cancelled. ready, if non-nil, receives the bound
// address once the server accepts connections (used by tests).
func run(ctx context.Context, getenv func(string) string, logOut io.Writer, ready chan<- net.Addr) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	log := newLogger(logOut, cfg.LogLevel)
	if getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(defaultMemoryLimit)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	db, err := sqlite.Open(ctx, filepath.Join(cfg.DataDir, "publisher.db"))
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := db.Migrate(ctx); err != nil {
		return err
	}
	if _, err := blob.Open(cfg.DataDir); err != nil {
		return err
	}
	if _, err := auth.OpenSecretBox(filepath.Join(cfg.DataDir, "secret.key")); err != nil {
		return err
	}
	admin, err := auth.BootstrapAdmin(ctx, db, auth.AdminOptions{
		Token:      cfg.AdminToken,
		TokenFile:  cfg.AdminTokenFile,
		RevealPath: filepath.Join(cfg.DataDir, "admin-token.txt"),
	}, log)
	if err != nil {
		return err
	}

	deps := rest.Deps{
		Log:            log,
		AllowedHost:    cfg.IsAllowedHost,
		Admin:          admin,
		ReadinessCheck: func(r *http.Request) error { return db.Ping(r.Context()) },
	}
	api := rest.NewAPI(deps)
	mcpServer := mcp.NewServer(version, log)
	handler := rest.Root(deps, api, mcpServer.Handler(), web.Handler(webui.FS()))

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		// No global Read/WriteTimeout: uploads and SSE streams are long-lived; their handlers set
		// per-request deadlines via http.ResponseController.
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.ListenAddr, err)
	}
	log.Info("publisher started", "version", version, "addr", ln.Addr().String(), "data_dir", cfg.DataDir)
	if ready != nil {
		ready <- ln.Addr()
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func newLogger(w io.Writer, level string) *slog.Logger {
	var l slog.Level
	_ = l.UnmarshalText([]byte(level))
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: l}))
}

// healthcheck is the container HEALTHCHECK (distroless has no shell or curl).
func healthcheck(getenv func(string) string) int {
	cfg, err := config.Load(getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_, port, err := net.SplitHostPort(cfg.ListenAddr)
	if err != nil {
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
		"http://127.0.0.1:"+port+"/api/v1/readyz", nil)
	if err != nil {
		return 1
	}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
