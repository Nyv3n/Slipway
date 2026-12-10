// Package app wires the service together: storage, services and transports behind one handler.
// cmd/publisher runs it; contract and integration tests use it to exercise the real stack.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"publishermcp/internal/auth"
	"publishermcp/internal/auth/oidc"
	"publishermcp/internal/config"
	"publishermcp/internal/domain"
	"publishermcp/internal/events"
	"publishermcp/internal/events/discord"
	"publishermcp/internal/events/webhook"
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
	// Dispatcher delivers events to listeners; Hub streams them to SSE clients. Start both with
	// StartEvents.
	Dispatcher *events.Dispatcher
	Hub        *events.Hub
	Signal     *events.Signal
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
	box, err := auth.OpenSecretBox(filepath.Join(cfg.DataDir, "secret.key"))
	if err != nil {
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

	now := opt.Now
	if now == nil {
		now = time.Now
	}
	signal := &events.Signal{}
	listeners := db.Listeners(box)
	discordSender := discord.New(opt.Version, nil, func(sum [32]byte) (io.ReadCloser, error) { return blobs.Open(sum) })
	dispatcher := events.NewDispatcher(listeners, map[string]events.Sender{
		domain.ListenerWebhook: webhook.New(opt.Version, nil, now),
		domain.ListenerDiscord: discordSender,
	}, signal, events.Options{Now: now, Log: log})
	hub := events.NewHub(db, signal, log)
	listenerSvc := service.NewListeners(service.ListenerDeps{
		Store: listeners, Tester: dispatcher, Notifier: signal, Now: opt.Now, Previewer: discordSender, Samples: db,
		NewSecret: webhook.NewSecret, CheckSecret: func(s string) error { _, err := webhook.DecodeSecret(s); return err },
	})

	projects := service.NewProjects(db, opt.Now)
	defaults := domain.DefaultSettings
	defaults.MaxFileSize = cfg.MaxFileSize
	settings := service.NewSettings(db, db, defaults, opt.Now)
	lifecycle := service.NewLifecycle(db, db, signal, opt.Now)
	publish := service.NewPublish(service.PublishDeps{
		Projects: db, Versions: db, Uploads: db, Blobs: blobs,
		BlobErrs:  service.BlobErrors{ChecksumMismatch: blob.ErrChecksumMismatch, TooLarge: blob.ErrTooLarge, TooShort: blob.ErrTooShort},
		Limits:    settings,
		Notifier:  signal,
		Now:       opt.Now,
		UploadTTL: time.Duration(cfg.UploadTTL),
	})
	browse := service.NewBrowse(db, db, blobs)
	preview := service.NewPreview(db, db)
	guide := service.NewGuide(db, db, db, rules.DefaultGuide(), opt.Now)

	releasePolicies := service.NewReleasePolicies(db, db, opt.Now)
	releaseTriggers := service.NewReleaseTriggers(db, opt.Now)
	oauth := service.NewOAuth(db, opt.Now)
	authz := service.NewAuthorizer(db)
	access := service.NewAccess(db, authz, opt.Now)
	deps := rest.Deps{
		Log:             log,
		AllowedHost:     cfg.IsAllowedHost,
		Admin:           admin,
		Projects:        db,
		ReadinessCheck:  func(r *http.Request) error { return db.Ping(r.Context()) },
		Handshake:       projects,
		Publish:         publish,
		Browse:          browse,
		Preview:         preview,
		Guide:           guide,
		Listeners:       listenerSvc,
		Lifecycle:       lifecycle,
		ReleasePolicies: releasePolicies,
		ReleaseTriggers: releaseTriggers,
		OAuth:           oauth,
		Settings:        settings,
		AdminTokens:     service.NewAdminTokens(admin, db, opt.Now, log),
		RatePerSec:      cfg.RateLimit,
		RateBurst:       cfg.RateBurst,
		Events:          hub,
		LocalBaseURL:    cfg.LocalBaseURL,
		Access:          access,
		PublicBaseURL:   cfg.PublicBaseURL,
	}
	if cfg.SignInEnabled() {
		deps.SignIn = oidc.New(oidc.Config{
			Issuer: cfg.OIDCIssuer, ClientID: cfg.OIDCClientID, ClientSecret: cfg.OIDCClientSecret,
			RedirectURL: strings.TrimSuffix(cfg.PublicBaseURL, "/") + "/auth/callback", GroupsClaim: cfg.OIDCGroupsClaim, Now: opt.Now,
		})
		deps.Sealer = box
	}
	// Without an identity provider nobody can sign in, but the account endpoints still answer.
	deps.Accounts = service.NewAccounts(db, service.AccountsConfig{
		Allow:       domain.AllowList{Emails: cfg.AllowedEmails, Domains: cfg.AllowedDomains, Group: cfg.AllowedGroup},
		AdminEmails: cfg.AdminEmails,
	}, opt.Now)
	api := rest.NewAPI(deps)
	mcpServer := mcp.NewServer(opt.Version, log)
	mcpDeps := mcp.Deps{
		Admin: admin, Projects: db, Handshake: projects, Publish: publish, Browse: browse, Preview: preview, Guide: guide, Lifecycle: lifecycle,
		ReleasePolicies: releasePolicies, ReleaseTriggers: releaseTriggers,
		FallbackBaseURL: cfg.LocalBaseURL,
	}
	mcp.RegisterPublishTools(mcpServer, mcpDeps)
	mcp.RegisterRulesTools(mcpServer, mcpDeps)
	mcp.RegisterGuideTools(mcpServer, mcpDeps)
	mcp.RegisterLifecycleTools(mcpServer, mcpDeps)
	mcp.RegisterReleaseTools(mcpServer, mcpDeps)
	mcp.RegisterPrompts(mcpServer)
	handler := rest.Root(deps, api, mcp.WithBaseURL(cfg.LocalBaseURL, mcpServer.Handler()), web.Handler(opt.WebFS))
	sw := sweeper.New(log)
	sw.Register(sweeper.UploadsJob(db, blobs, opt.Now, log))
	sw.Register(sweeper.TrashJob(db, signal.Notify, opt.Now, log))
	sw.Register(sweeper.BlobsJob(db, blobs, opt.Now, log))
	sw.Register(sweeper.OrphansJob(db, blobs, opt.Now, log))
	sw.Register(sweeper.AccessJob(db, opt.Now, log))
	return &App{Handler: handler, DB: db, Blobs: blobs, MCP: mcpServer, Publish: publish, Sweeper: sw,
		Dispatcher: dispatcher, Hub: hub, Signal: signal}, nil
}

// Close releases the database.
func (a *App) Close() error { return a.DB.Close() }

// StartEvents runs the event hub and the dispatcher until stop is called (or ctx ends). stop is
// idempotent: it ends all SSE streams, lets in-flight deliveries finish (bounded by the
// dispatcher's drain timeout) and returns when both have stopped. Register it with
// http.Server.RegisterOnShutdown so open streams do not hold up a graceful shutdown.
func (a *App) StartEvents(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() { a.Hub.Run(ctx) })
	wg.Go(func() { a.Dispatcher.Run(ctx) })
	var once sync.Once
	return func() { once.Do(func() { cancel(); wg.Wait() }) }
}
