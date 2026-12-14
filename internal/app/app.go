// Package app wires the service together: storage, services and transports behind one handler.
// cmd/slipway runs it; contract and integration tests use it to exercise the real stack.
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
	"sync"
	"time"

	"github.com/Nyv3n/webmcp-kit/audit"
	"github.com/Nyv3n/webmcp-kit/auth/allowlist"
	"github.com/Nyv3n/webmcp-kit/auth/breakglass"
	"github.com/Nyv3n/webmcp-kit/auth/handlers"
	"github.com/Nyv3n/webmcp-kit/auth/oauthas"
	"github.com/Nyv3n/webmcp-kit/auth/oidc"
	"github.com/Nyv3n/webmcp-kit/auth/secretbox"
	"github.com/Nyv3n/webmcp-kit/auth/session"
	"github.com/Nyv3n/webmcp-kit/auth/token"
	"github.com/Nyv3n/webmcp-kit/egress"
	"github.com/Nyv3n/webmcp-kit/httpx"
	"github.com/Nyv3n/webmcp-kit/templates"
	"github.com/Nyv3n/webmcp-kit/webassets"

	"slipway/internal/auth"
	"slipway/internal/config"
	"slipway/internal/domain"
	"slipway/internal/events"
	"slipway/internal/events/discord"
	"slipway/internal/events/webhook"
	"slipway/internal/rules"
	"slipway/internal/service"
	"slipway/internal/storage/blob"
	"slipway/internal/storage/sqlite"
	"slipway/internal/sweeper"
	"slipway/internal/transport/mcp"
	"slipway/internal/transport/rest"
	"slipway/internal/transport/web"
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
	// Routes lists every route of the root mux (the kit conformance suite checks the public ones).
	Routes []httpx.Route
	// Allow is the kit's allow-list service; Tokens the credential registry.
	Allow  *allowlist.Service
	Tokens *token.Registry
}

// Options customize New (tests).
type Options struct {
	Version string
	WebFS   fs.FS // nil serves the fallback page
	Now     func() time.Time
	// AllowPrivateEgress lets listeners deliver to loopback and private addresses. Tests only: no
	// setting enables it, so a running service always delivers to public addresses only.
	AllowPrivateEgress bool
}

// New opens the data directory and builds the handler. Close releases resources.
func New(ctx context.Context, cfg config.Config, log *slog.Logger, opt Options) (*App, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	db, err := sqlite.Open(ctx, filepath.Join(cfg.DataDir, "slipway.db"))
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
	blobs, err := blob.Open(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	box, err := secretbox.OpenKeyFile(cfg.SecretKeyFile, true)
	if err != nil {
		return nil, err
	}
	bg, err := breakglass.New(cfg.AdminToken, cfg.AdminTokenDisabled)
	if err != nil {
		return nil, err
	}
	if bg.Enabled() {
		log.Warn("break-glass admin token configured; keep it for emergencies and remove it when not needed")
	}

	now := opt.Now
	if now == nil {
		now = time.Now
	}
	signal := &events.Signal{}
	listeners := db.Listeners(box)
	// Deliveries go only to public addresses, checked at save time and again at connect time (no
	// DNS rebinding), with no redirects and no proxy variables.
	policy := egress.Policy{AllowHTTP: true, Allow: func(string) (bool, bool) { return true, opt.AllowPrivateEgress }}
	outbound := egress.Client(policy).Transport
	discordSender := discord.New(opt.Version, outbound, func(sum [32]byte) (io.ReadCloser, error) { return blobs.Open(sum) })
	dispatcher := events.NewDispatcher(listeners, map[string]events.Sender{
		domain.ListenerWebhook: webhook.New(opt.Version, outbound, now),
		domain.ListenerDiscord: discordSender,
	}, signal, events.Options{Now: now, Log: log})
	hub := events.NewHub(db, signal, log)
	listenerSvc := service.NewListeners(service.ListenerDeps{
		Store: listeners, Tester: dispatcher, Notifier: signal, Now: opt.Now, Previewer: discordSender, Samples: db,
		NewSecret: webhook.NewSecret, CheckSecret: func(s string) error { _, err := webhook.DecodeSecret(s); return err },
		CheckTarget: func(ctx context.Context, raw string) error { return egress.Check(ctx, policy, raw) },
	})

	authz := service.NewAuthorizer(db)
	projects := service.NewProjects(db, opt.Now)
	defaults := domain.DefaultSettings
	defaults.MaxFileSize = cfg.MaxFileSize
	settings := service.NewSettings(db, db, defaults, opt.Now)
	lifecycle := service.NewLifecycle(db, authz, signal, opt.Now)
	publish := service.NewPublish(service.PublishDeps{
		Authz: authz, Versions: db, Uploads: db, Blobs: blobs,
		BlobErrs:  service.BlobErrors{ChecksumMismatch: blob.ErrChecksumMismatch, TooLarge: blob.ErrTooLarge, TooShort: blob.ErrTooShort},
		Limits:    settings,
		Notifier:  signal,
		Now:       opt.Now,
		UploadTTL: cfg.UploadTTL,
	})
	browse := service.NewBrowse(db, db, blobs, authz)
	preview := service.NewPreview(authz, db)
	guide := service.NewGuide(db, authz, db, rules.DefaultGuide(), opt.Now)
	releasePolicies := service.NewReleasePolicies(db, authz, opt.Now)
	releaseTriggers := service.NewReleaseTriggers(db, opt.Now)
	access := service.NewAccess(db, authz, opt.Now)

	kit, err := buildKit(cfg, log, db, box, bg, access, now)
	if err != nil {
		return nil, err
	}
	base := cfg.PublicBaseURL()
	deps := rest.Deps{
		Log:             log,
		ReadinessCheck:  func(r *http.Request) error { return db.Ping(r.Context()) },
		Handshake:       projects,
		Publish:         publish,
		Browse:          browse,
		DownloadLinks:   service.NewDownloadLinks(browse, now),
		Preview:         preview,
		Guide:           guide,
		Listeners:       listenerSvc,
		Lifecycle:       lifecycle,
		ReleasePolicies: releasePolicies,
		ReleaseTriggers: releaseTriggers,
		Settings:        settings,
		Events:          hub,
		Access:          access,
		Authz:           authz,
		Accounts:        service.NewAccounts(db),
		PublicBaseURL:   base,
		Kit:             kit.rest,
	}
	api := rest.NewAPI(deps)
	mcpServer := mcp.NewServer(opt.Version, log)
	mcpDeps := mcp.Deps{
		Handshake: projects, Publish: publish, Browse: browse, Preview: preview, Guide: guide, Lifecycle: lifecycle,
		ReleasePolicies: releasePolicies, ReleaseTriggers: releaseTriggers,
		BaseURL: base,
	}
	mcp.RegisterPublishTools(mcpServer, mcpDeps)
	mcp.RegisterRulesTools(mcpServer, mcpDeps)
	mcp.RegisterGuideTools(mcpServer, mcpDeps)
	mcp.RegisterLifecycleTools(mcpServer, mcpDeps)
	mcp.RegisterReleaseTools(mcpServer, mcpDeps)
	mcp.RegisterPrompts(mcpServer)
	deps.Favicon, err = webassets.FaviconHandler(web.Brand.Logo)
	if err != nil {
		return nil, fmt.Errorf("tab icon: %w", err)
	}
	handler, routes := rest.Root(deps, api, mcpServer.SDK(), web.Handler(opt.WebFS))
	sw := sweeper.New(log)
	sw.Register(sweeper.UploadsJob(db, blobs, opt.Now, log))
	sw.Register(sweeper.TrashJob(db, signal.Notify, opt.Now, log))
	sw.Register(sweeper.BlobsJob(db, blobs, opt.Now, log))
	sw.Register(sweeper.OrphansJob(db, blobs, opt.Now, log))
	sw.Register(sweeper.AccessJob(accessSweep{db: db, sessions: kit.sessions, oauth: kit.stores.OAuth}, opt.Now, log))
	sw.Register(sweeper.AuditJob(kit.stores.Audit, cfg.AuditRetentionDays, opt.Now, log))
	return &App{Handler: handler, Routes: routes, DB: db, Blobs: blobs, MCP: mcpServer, Publish: publish, Sweeper: sw,
		Dispatcher: dispatcher, Hub: hub, Signal: signal, Allow: kit.allow, Tokens: auth.Tokens}, nil
}

// kitStack is the webmcp-kit sign-in, session, allow-list, CSRF, OAuth and audit stack.
type kitStack struct {
	rest     rest.Kit
	stores   sqlite.KitStores
	sessions *session.Manager
	allow    *allowlist.Service
}

// buildKit wires the kit packages in the order the kit documents.
func buildKit(cfg config.Config, log *slog.Logger, db *sqlite.DB, box *secretbox.Box, bg *breakglass.Token, access *service.Access,
	now func() time.Time) (kitStack, error) {
	base := cfg.PublicBaseURL()
	st := db.KitStores()
	auditLog := audit.New(st.Audit, log)
	sessions := session.NewManager(st.Sessions, session.Options{CookieName: "slipway", Secure: cfg.PublicURL.Scheme == "https",
		Idle: cfg.SessionIdle, Max: cfg.SessionMax, Tokens: auth.Tokens, Now: now})
	pages, err := templates.New(web.Brand)
	if err != nil {
		return kitStack{}, err
	}
	var allow *allowlist.Service // set below; the device grant resolves approvers through it
	approver := func(ctx context.Context, id int64) (service.Principal, error) {
		a, err := allow.Account(ctx, id)
		if err != nil {
			return service.Principal{}, err
		}
		if a.DisabledAt != nil {
			return service.Principal{}, domain.Forbidden("The person who approved this request can no longer sign in.")
		}
		return service.Principal{Kind: service.PersonPrincipal, AccountID: a.ID, Login: a.Email, Admin: a.Admin}, nil
	}
	oauth, err := oauthas.New(st.OAuth, oauthas.Options{
		Issuer:        base,
		Resources:     []oauthas.Resource{{Path: "/mcp", Name: "Slipway MCP", Scopes: []string{domain.ScopeRead, domain.ScopePublish}}},
		StaticClients: []oauthas.StaticClient{DeviceClient},
		Device:        device(access, approver, pages.DeviceResult),
		Tokens:        auth.Tokens, Box: box, Audit: auditLog, Now: now,
	})
	if err != nil {
		return kitStack{}, err
	}
	hooks := append([]allowlist.RevokeHook{sessions.RevokeHook()}, oauth.RevokeHooks()...)
	hooks = append(hooks, db.DeployTokenHook(now))
	allow = allowlist.New(st.AllowList, allowlist.Options{AdminEmails: cfg.AdminEmails, Sources: []string{"member"}, Audit: auditLog, Now: now}, hooks...)
	guard := handlers.CSRFGuard(base, box)
	hd := handlers.Deps{
		RP: oidc.New(oidc.Config{Issuer: cfg.OIDC.Issuer, ClientID: cfg.OIDC.ClientID, ClientSecret: cfg.OIDC.ClientSecret,
			RedirectURL: base + "/auth/callback", SwitchPrompt: cfg.OIDC.SwitchPrompt}),
		Box: box, Sessions: sessions, Allow: allow, CSRF: guard, Audit: auditLog, Pages: pages, Brand: web.Brand,
		PublicURL: base, Log: log,
	}
	agentName := func(ctx context.Context, grantID int64) string {
		g, err := st.OAuth.Grant(ctx, nil, grantID)
		if err != nil {
			return ""
		}
		c, err := st.OAuth.Client(ctx, g.ClientID)
		if err != nil {
			return ""
		}
		return c.Name
	}
	return kitStack{
		rest: rest.Kit{
			Chain: httpx.Options{Log: log, PublicURL: cfg.PublicURL, Hosted: cfg.Hosted, TrustedProxies: cfg.TrustedProxies,
				Rate:  httpx.RateOptions{PerSecond: cfg.RateLimit, Burst: cfg.RateBurst, StrictPerMinute: cfg.RateStrict},
				Audit: auditLog, Now: now},
			Handlers: hd, OAuth: oauth, BreakGlass: bg, Tokens: auth.Tokens, AgentName: agentName,
		},
		stores: st, sessions: sessions, allow: allow,
	}, nil
}

// accessSweep removes expired sessions, OAuth codes, device requests and pending invitations.
type accessSweep struct {
	db       *sqlite.DB
	sessions *session.Manager
	oauth    interface {
		DeleteExpired(ctx context.Context, now time.Time) error
	}
}

func (s accessSweep) DeleteExpiredAccess(ctx context.Context, now time.Time) (int64, error) {
	if err := s.sessions.Sweep(ctx); err != nil {
		return 0, err
	}
	if err := s.oauth.DeleteExpired(ctx, now); err != nil {
		return 0, err
	}
	return s.db.DeleteExpiredInvitations(ctx, now)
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
