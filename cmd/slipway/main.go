// Command slipway runs the Slipway service: MCP server (/mcp), REST API (/api/v1) and the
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

	kitconfig "github.com/Nyv3n/webmcp-kit/config"
	"github.com/Nyv3n/webmcp-kit/sqlitex"

	"slipway/internal/app"
	"slipway/internal/config"
	"slipway/internal/ops"
	"slipway/internal/storage/sqlite"
	webui "slipway/web"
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
	if len(os.Args) > 1 && os.Args[1] == "check-config" {
		os.Exit(checkConfig(config.OSEnv(), os.Stdout))
	}
	if len(os.Args) > 1 && (os.Args[1] == "backup" || os.Args[1] == "restore") {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := opsCommand(ctx, os.Args[1], os.Args[2:], config.OSEnv(), os.Stdout)
		stop()
		os.Exit(code)
	}
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, config.OSEnv(), os.Stderr, nil); err != nil {
		fmt.Fprintln(os.Stderr, "slipway:", err)
		os.Exit(1)
	}
}

// opsCommand runs `slipway backup <dir>` or `slipway restore <dir>` with the instance's settings
// (SLIPWAY_DATA_DIR, SLIPWAY_SECRET_KEY_FILE). Exit 0 on success, 1 on failure, 2 on wrong usage.
func opsCommand(ctx context.Context, name string, args []string, env config.Env, w io.Writer) int {
	if len(args) != 1 || args[0] == "" {
		_, _ = fmt.Fprintf(w, "usage: slipway %s <dir>\n", name)
		return 2
	}
	cfg, err := config.Load(env)
	if err != nil {
		_, _ = fmt.Fprintln(w, "slipway:", err)
		return 1
	}
	paths := ops.Paths{DataDir: cfg.DataDir, SecretKeyFile: cfg.SecretKeyFile}
	if name == "backup" {
		m, err := ops.Backup(ctx, paths, args[0], time.Now)
		if err != nil {
			_, _ = fmt.Fprintln(w, "slipway backup:", err)
			return 1
		}
		_, _ = fmt.Fprintf(w, "backup written to %s: %d versions, %d files, %d blobs (%d bytes)\n", args[0], m.Versions, m.Files, m.Blobs, m.Bytes)
		return 0
	}
	if err := ops.Restore(ctx, args[0], paths); err != nil {
		_, _ = fmt.Fprintln(w, "slipway restore:", err)
		return 1
	}
	_, _ = fmt.Fprintf(w, "restored %s into %s; start the service\n", args[0], cfg.DataDir)
	return 0
}

// run starts the service and blocks until ctx is cancelled. ready, if non-nil, receives the bound
// address once the server accepts connections (used by tests).
func run(ctx context.Context, env config.Env, logOut io.Writer, ready chan<- net.Addr) error {
	cfg, err := config.Load(env)
	if err != nil {
		return err
	}
	if err := checkData(ctx, cfg); err != nil {
		return err
	}
	log := app.NewLogger(cfg, logOut)
	if v, _ := env.Lookup("GOMEMLIMIT"); v == "" {
		debug.SetMemoryLimit(defaultMemoryLimit)
	}
	a, err := app.New(ctx, cfg, log, app.Options{Version: version, WebFS: webui.FS()})
	if err != nil {
		return err
	}
	defer func() { _ = a.Close() }()

	sweepCtx, stopSweep := context.WithCancel(ctx)
	sweepDone := make(chan struct{})
	go func() { a.Sweeper.Run(sweepCtx); close(sweepDone) }()
	defer func() { stopSweep(); <-sweepDone }() // runs before a.Close
	stopEvents := a.StartEvents(ctx)
	defer stopEvents() // drains in-flight deliveries before a.Close

	srv := &http.Server{
		Handler:           a.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		// No global Read/WriteTimeout: uploads and SSE streams are long-lived; their handlers set
		// per-request deadlines via http.ResponseController.
		ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	srv.RegisterOnShutdown(stopEvents) // ends SSE streams so Shutdown does not wait for them
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.ListenAddr, err)
	}
	log.Info("slipway started", "version", version, "addr", ln.Addr().String(), "data_dir", cfg.DataDir)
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

// checkConfig is "slipway check-config": it loads the configuration exactly as the server does and
// checks the data directory read-only, without opening a listener or creating the database. It
// prints the effective non-secret settings and "ok", or every problem one per line.
func checkConfig(env config.Env, w io.Writer) int {
	var cfg config.Config
	return kitconfig.RunCheck(w, func() error {
		var err error
		cfg, err = config.Load(env)
		if err == nil {
			kitconfig.WriteSettings(w, cfg.Effective())
		}
		return err
	}, func() error {
		if cfg.DataDir == "" {
			return nil
		}
		return checkData(context.Background(), cfg)
	})
}

// checkData refuses a data directory that holds another application's or Slipway 2.x's database.
func checkData(ctx context.Context, cfg config.Config) error {
	switch st, err := sqlite.Check(ctx, filepath.Join(cfg.DataDir, "slipway.db")); {
	case err != nil:
		return fmt.Errorf("%s: cannot read the database: %w", config.Prefix+"_DATA_DIR", err)
	case st == sqlitex.StateForeign:
		return fmt.Errorf("%s=%s: %w; run the setup script for a new data volume", config.Prefix+"_DATA_DIR", cfg.DataDir, sqlite.ErrNeedsFreshVolume)
	case st == sqlitex.StateNewer:
		return fmt.Errorf("%s=%s: the database was written by a newer Slipway; run that version or restore a backup", config.Prefix+"_DATA_DIR", cfg.DataDir)
	}
	return nil
}

// healthcheck is the container HEALTHCHECK (distroless has no shell or curl).
func healthcheck(getenv func(string) string) int {
	addr := getenv(config.Prefix + "_LISTEN_ADDR")
	if addr == "" {
		addr = config.DefaultListenAddr
	}
	_, port, err := net.SplitHostPort(addr)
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
