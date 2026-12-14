package rest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/Nyv3n/webmcp-kit/audit"
	"github.com/Nyv3n/webmcp-kit/auth/breakglass"
	"github.com/Nyv3n/webmcp-kit/auth/handlers"
	"github.com/Nyv3n/webmcp-kit/auth/oauthas"
	"github.com/Nyv3n/webmcp-kit/auth/token"
	"github.com/Nyv3n/webmcp-kit/httpx"
	"github.com/Nyv3n/webmcp-kit/mcpx"
	"github.com/Nyv3n/webmcp-kit/webassets"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"slipway/internal/domain"
	"slipway/internal/service"
)

const maxJSONBody = 256 << 10

// Deps are the collaborators of the REST transport.
type Deps struct {
	Log            *slog.Logger
	ReadinessCheck func(r *http.Request) error

	// Services. A nil service leaves its routes unregistered (used by focused tests).
	Handshake *service.Projects
	Publish   *service.Publish
	Browse    *service.Browse
	// DownloadLinks issues single-use links for the clipboard helper.
	DownloadLinks *service.DownloadLinks
	Preview       *service.Preview
	Guide         *service.Guide
	Listeners     *service.Listeners
	Lifecycle     *service.Lifecycle
	Settings      *service.Settings
	// ReleasePolicies serves the project release policy.
	ReleasePolicies *service.ReleasePolicies
	// ReleaseTriggers serves the release trigger catalog.
	ReleaseTriggers *service.ReleaseTriggers
	// Events serves GET /events and the SSE stream (events.Hub).
	Events EventFeed
	// SSEHeartbeat is the interval of ": ping" comments on the event stream (default 15 s).
	SSEHeartbeat time.Duration
	Accounts     *service.Accounts
	Access       *service.Access
	Authz        *service.Authorizer
	// PublicBaseURL is the service's public URL: the base of every link.
	PublicBaseURL string
	// Kit is the kit's sign-in, session, allow-list, CSRF and OAuth stack; Root mounts it.
	Kit Kit
	// Favicon serves the tab icon (webassets.FaviconHandler of the logo) at GET /favicon.svg and
	// /favicon.ico, both public through httpx.KitPublic(); nil leaves them to the website handler.
	Favicon http.Handler
}

// Kit is the webmcp-kit stack built by internal/app.
type Kit struct {
	// Chain holds the chain settings the app decides (log, public URL, proxies, rate limits, audit);
	// Root adds authentication, CSRF, public routes and limits.
	Chain      httpx.Options
	Handlers   handlers.Deps
	OAuth      *oauthas.Server
	BreakGlass *breakglass.Token
	Tokens     *token.Registry
	// AgentName returns the client name of an agent grant, for audit and author labels.
	AgentName func(ctx context.Context, grantID int64) string
}

// API is the /api/v1 handler set.
type API struct {
	deps Deps
	mux  *http.ServeMux
	// routes are the registered patterns, the source of the OpenAPI document.
	routes  []string
	openapi openAPI
}

// NewAPI creates the REST API with health endpoints registered.
func NewAPI(d Deps) *API {
	a := &API{deps: d, mux: http.NewServeMux()}
	a.routes = append(a.routes, "GET /api/v1/healthz", "GET /api/v1/readyz")
	a.mux.HandleFunc("GET /api/v1/healthz", func(w http.ResponseWriter, _ *http.Request) {
		WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	a.mux.HandleFunc("GET /api/v1/readyz", func(w http.ResponseWriter, r *http.Request) {
		if d.ReadinessCheck != nil {
			if err := d.ReadinessCheck(r); err != nil {
				d.Log.WarnContext(r.Context(), "not ready", "error", err)
				WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
				return
			}
		}
		WriteJSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	a.registerOpenAPI()
	a.registerRules()
	if d.Preview != nil {
		a.registerPreview()
	}
	if d.Handshake != nil {
		a.registerProjects()
	}
	if d.Guide != nil {
		a.registerGuide()
	}
	if d.Browse != nil {
		a.registerBrowse()
	}
	if d.Publish != nil {
		a.registerPublish()
	}
	if d.Events != nil {
		a.registerEvents()
	}
	if d.Listeners != nil {
		a.registerListeners()
	}
	if d.Lifecycle != nil {
		a.registerLifecycle()
	}
	if d.Settings != nil {
		a.registerSettings()
	}
	if d.ReleasePolicies != nil {
		a.registerReleasePolicy()
	}
	if d.ReleaseTriggers != nil {
		a.registerReleaseTriggers()
	}
	if d.Accounts != nil {
		a.registerAccounts()
	}
	if d.Access != nil {
		a.registerAccess()
	}
	if d.Kit.OAuth != nil {
		// Served by the kit on the root mux (Root); listed here for the OpenAPI document.
		a.routes = append(a.routes, kitAPIRoutes...)
	}
	a.mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		WriteProblem(w, r, d.Log, d.PublicBaseURL, domain.NotFound("No API endpoint "+r.Method+" "+r.URL.Path+". See /api/v1/openapi.json."))
	})
	return a
}

// kitAPIRoutes are the /api/v1 routes the kit serves.
var kitAPIRoutes = []string{
	"GET /api/v1/me",
	"GET /api/v1/allowlist", "POST /api/v1/allowlist", "GET /api/v1/allowlist/{email}/impact",
	"DELETE /api/v1/allowlist/{email}", "POST /api/v1/allowlist/{email}/binding-reset", "PATCH /api/v1/accounts/{id}",
	"GET /api/v1/oauth/request", "POST /api/v1/oauth/approve", "POST /api/v1/oauth/deny",
	"GET /api/v1/agents", "DELETE /api/v1/agents/{id}",
	"GET /api/v1/audit",
}

// HandleFunc registers an API route (Go 1.22+ pattern, e.g. "GET /api/v1/projects/{project}").
// Handlers return an error, which is rendered as a problem document. The kit chain has already
// answered anonymous callers of non-public routes with 401; the services check the caller's rights
// again.
func (a *API) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request) error) {
	a.routes = append(a.routes, pattern)
	a.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(service.WithPrincipal(r.Context(), a.principal(r)))
		if err := h(w, r); err != nil {
			WriteProblem(w, r, a.deps.Log, a.deps.PublicBaseURL, err)
		}
	})
}

// Handler returns the API mux (behind the chain that Root builds).
func (a *API) Handler() http.Handler { return a.mux }

// PublicRoutes are Slipway's own routes that answer without credentials, on top of the kit's: the
// website's hashed assets, upload links (upload token in ?t=) and download links (token in the path).
var PublicRoutes = []httpx.Route{
	{Method: "GET", Pattern: "/assets/"},
	{Method: "PUT", Pattern: "/api/v1/uploads/{session}/files/{file}"},
	{Method: "GET", Pattern: "/dl/{token}"},
}

func isUpload(r *http.Request) bool {
	return r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/uploads/")
}

// maxUpload bounds an upload body only loosely; the publish service enforces the declared size.
const maxUpload = 1 << 42

// Root composes the API, the kit's sign-in, allow-list and OAuth routes, the MCP endpoint and the
// website behind the kit's chain: recover, request id, client IP, host check, security headers, size
// limits, rate limits, authentication and CSRF, in that order.
func Root(d Deps, api *API, mcpServer *sdk.Server, web http.Handler) (http.Handler, []httpx.Route) {
	k := d.Kit
	mux := http.NewServeMux()
	httpx.Handle(mux, "/api/v1/", api.Handler())
	httpx.Handle(mux, "/auth/", handlers.SignIn(k.Handlers))
	httpx.Handle(mux, "GET /api/v1/me", handlers.Me(k.Handlers, api.meExtra))
	al := handlers.AllowList(k.Handlers)
	httpx.Handle(mux, "/api/v1/allowlist", al)
	httpx.Handle(mux, "/api/v1/allowlist/", al)
	httpx.Handle(mux, "/api/v1/accounts/", al)
	httpx.Handle(mux, "GET /api/v1/audit", audit.Handler(k.Handlers.Audit))
	k.OAuth.Routes(mux)
	k.OAuth.API(mux, oauthCaller)
	base := strings.TrimSuffix(d.PublicBaseURL, "/")
	httpx.Handle(mux, mcpPath, mcpx.Handler(func(*http.Request, any) *sdk.Server { return mcpServer }, mcpx.Options{
		ResourceMetadataURL: base + "/.well-known/oauth-protected-resource" + mcpPath,
		Verify:              handlers.MCPVerify,
	}))
	if d.DownloadLinks != nil {
		httpx.Handle(mux, "GET /dl/{token}", api.DownloadLinkHandler())
	}
	if d.Favicon != nil {
		httpx.Handle(mux, "GET "+webassets.FaviconPath, d.Favicon)
		httpx.Handle(mux, "GET "+webassets.FaviconICOPath, d.Favicon)
	}
	httpx.Handle(mux, "/", web)

	o := k.Chain
	o.Auth = &authenticator{inner: handlers.NewAuthenticator(handlers.AuthOptions{
		Sessions: k.Handlers.Sessions, Allow: k.Handlers.Allow, Tokens: k.Tokens, BreakGlass: k.BreakGlass,
		OAuth: k.OAuth, Audit: k.Handlers.Audit, AppBearer: api.appBearer,
	}), agentName: k.AgentName}
	o.CSRF = k.Handlers.CSRF
	o.Public = append(o.Public, PublicRoutes...)
	o.Limits.PerRoute = map[string]int64{mcpPath: mcpx.DefaultMaxBody, "/api/v1/uploads/": maxUpload}
	exempt := o.Rate.Exempt
	o.Rate.Exempt = func(r *http.Request) bool { return isUpload(r) || exempt != nil && exempt(r) }
	o.BearerChallenge = k.OAuth.Challenge
	// GET /device is a browser link from a script: anonymous people sign in first, then come back.
	o.SignInRedirect = []httpx.Route{{Method: http.MethodGet, Pattern: "/device"}}
	o.CacheShell = func(r *http.Request) bool { return r.URL.Path == "/" }
	o.CacheAssets = func(r *http.Request) bool { return strings.HasPrefix(r.URL.Path, "/assets/") }
	return httpx.Chain(o, mux), httpx.Routes(mux)
}

// DecodeJSON strictly decodes a JSON request body into dst: application/json only, at most
// 256 KiB, no unknown fields, exactly one value.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		mt, _, err := mime.ParseMediaType(ct)
		if err != nil || mt != "application/json" {
			return domain.Invalid(domain.ProblemInvalidInput, "request.content_type", "Content-Type", ct,
				"Request body must be application/json.")
		}
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return &domain.Error{Code: domain.ProblemPayloadTooLarge, Detail: "Request body exceeds 256 KiB."}
		}
		return domain.Invalid(domain.ProblemInvalidInput, "request.json", "body", "", "Request body is not valid JSON for this endpoint: "+err.Error())
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return domain.Invalid(domain.ProblemInvalidInput, "request.json", "body", "", "Request body must contain a single JSON value.")
	}
	return nil
}
