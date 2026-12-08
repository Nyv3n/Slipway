// Package app wires the service together: storage, services and transports behind one handler.
// cmd/publisher runs it; contract and integration tests use it to exercise the real stack.
package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"publishermcp/internal/auth"
	"publishermcp/internal/config"
	"publishermcp/internal/rules"
	"publishermcp/internal/service"
	"publishermcp/internal/storage/blob"
	"publishermcp/internal/storage/sqlite"
	"publishermcp/internal/sweeper"
	"publishermcp/internal/transport/mcp"
	"publishermcp/internal/transport/rest"
	"publishermcp/internal/transport/web"
)

// App is a wired service instance.
type App struct {
	Handler http.Handler
	DB      *sqlite.DB
	Blobs   *blob.Store
	MCP     *mcp.Server
	Publish *service.Publish
	// Sweeper runs maintenance jobs; the caller starts it with Run and stops it via its context
	// before Close.
	Sweeper *sweeper.Sweeper
}

// Options customize New (tests).
type Options struct {
	Version string
	WebFS   fs.FS // nil serves the fallback page
	Now     func() time.Time
}

// New opens the data directory and builds the handler. Close releases resources.
func New(ctx context.Context, cfg config.Config, log *slog.Logger, opt Options) (*App, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	db, err := sqlite.Open(ctx, filepath.Join(cfg.DataDir, "publisher.db"))
	if err != nil {
		return nil, err
	}
	a, err := build(ctx, cfg, log, opt, db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return a, nil
}

func build(ctx context.Context, cfg config.Config, log *slog.Logger, opt Options, db *sqlite.DB) (*App, error) {
	if err := db.Migrate(ctx); err != nil {
		return nil, err
	}
	blobs, err := blob.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	if _, err := auth.OpenSecretBox(filepath.Join(cfg.DataDir, "secret.key")); err != nil {
		return nil, err
	}
	admin, err := auth.BootstrapAdmin(ctx, db, auth.AdminOptions{
		Token:      cfg.AdminToken,
		TokenFile:  cfg.AdminTokenFile,
		RevealPath: filepath.Join(cfg.DataDir, "admin-token.txt"),
	}, log)
	if err != nil {
		return nil, err
	}

	projects := service.NewProjects(db, opt.Now)
	publish := service.NewPublish(service.PublishDeps{
		Projects: db, Versions: db, Uploads: db, Blobs: blobs,
		BlobErrs:  service.BlobErrors{ChecksumMismatch: blob.ErrChecksumMismatch, TooLarge: blob.ErrTooLarge, TooShort: blob.ErrTooShort},
		Limits:    service.StaticLimit(cfg.MaxFileSize),
		Now:       opt.Now,
		UploadTTL: time.Duration(cfg.UploadTTL),
	})
	browse := service.NewBrowse(db, db, blobs)
	preview := service.NewPreview(db, db)
	guide := service.NewGuide(db, db, rules.DefaultGuide(), opt.Now)

	deps := rest.Deps{
		Log:            log,
		AllowedHost:    cfg.IsAllowedHost,
		Admin:          admin,
		Projects:       db,
		ReadinessCheck: func(r *http.Request) error { return db.Ping(r.Context()) },
		Handshake:      projects,
		Publish:        publish,
		Browse:         browse,
		Preview:        preview,
		Guide:          guide,
		LocalBaseURL:   cfg.LocalBaseURL,
	}
	api := rest.NewAPI(deps)
	mcpServer := mcp.NewServer(opt.Version, log)
	mcpDeps := mcp.Deps{
		Admin: admin, Projects: db, Handshake: projects, Publish: publish, Browse: browse, Preview: preview, Guide: guide,
		FallbackBaseURL: cfg.LocalBaseURL,
	}
	mcp.RegisterPublishTools(mcpServer, mcpDeps)
	mcp.RegisterRulesTools(mcpServer, mcpDeps)
	mcp.RegisterGuideTools(mcpServer, mcpDeps)
	mcp.RegisterPrompts(mcpServer)
	handler := rest.Root(deps, api, mcp.WithBaseURL(cfg.LocalBaseURL, mcpServer.Handler()), web.Handler(opt.WebFS))
	sw := sweeper.New(log)
	sw.Register(sweeper.UploadsJob(db, blobs, opt.Now, log))
	return &App{Handler: handler, DB: db, Blobs: blobs, MCP: mcpServer, Publish: publish, Sweeper: sw}, nil
}

// Close releases the database.
func (a *App) Close() error { return a.DB.Close() }
