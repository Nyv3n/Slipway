package rest

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"publishermcp/internal/auth/oidc"
	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

const maxJSONBody = 256 << 10

// Deps are the collaborators of the REST transport.
type Deps struct {
	Log            *slog.Logger
	AllowedHost    func(hostport string) bool
	Admin          AdminVerifier
	Projects       ProjectTokenResolver
	RatePerSec     int // default 20
	RateBurst      int // default 40
	ReadinessCheck func(r *http.Request) error

	// Services. A nil service leaves its routes unregistered (used by focused tests).
	Handshake   *service.Projects
	Publish     *service.Publish
	Browse      *service.Browse
	Preview     *service.Preview
	Guide       *service.Guide
	Listeners   *service.Listeners
	Lifecycle   *service.Lifecycle
	AdminTokens *service.AdminTokens
	Settings    *service.Settings
	// ReleasePolicies serves the project release policy (FR-094).
	ReleasePolicies *service.ReleasePolicies
	// ReleaseTriggers serves the release trigger catalog (FR-098).
	ReleaseTriggers *service.ReleaseTriggers
	// OAuth authorizes agents on the MCP endpoint (FR-096); nil leaves /mcp open (focused tests).
	OAuth *service.OAuth
	// Events serves GET /events and the SSE stream (events.Hub).
	Events EventFeed
	// SSEHeartbeat is the interval of ": ping" comments on the event stream (default 15 s).
	SSEHeartbeat time.Duration
	// LocalBaseURL overrides the request-derived base of upload links (PUBLISHER_LOCAL_BASE_URL).
	LocalBaseURL string

	// Hosted service (FR-102-FR-111). SignIn nil leaves /auth/* unregistered.
	SignIn   SignInProvider
	Sealer   oidc.Sealer
	Accounts *service.Accounts
	Access   *service.Access
	// PublicBaseURL is the service's public URL: sign-in redirects and cookie security.
	PublicBaseURL string
}

// API is the /api/v1 handler set.
type API struct {
	deps    Deps
	mux     *http.ServeMux
	limiter *rateLimiter
	// routes are the registered patterns, the source of the OpenAPI document.
	routes  []string
	openapi openAPI
}

// NewAPI creates the REST API with health endpoints registered.
func NewAPI(d Deps) *API {
	if d.RatePerSec == 0 {
		d.RatePerSec = 20
	}
	if d.RateBurst == 0 {
		d.RateBurst = 40
	}
	a := &API{deps: d, mux: http.NewServeMux(), limiter: newRateLimiter(d.RatePerSec, d.RateBurst)}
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
	a.HandleFunc("GET /api/v1/whoami", whoami)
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
	if d.OAuth != nil {
		a.registerOAuth()
	}
	if d.Accounts != nil {
		a.registerAccounts()
	}
	if d.Access != nil {
		a.registerAccess()
	}
	if d.AdminTokens != nil {
		a.HandleFunc("POST /api/v1/admin/token", func(w http.ResponseWriter, r *http.Request) error {
			token, err := d.AdminTokens.Rotate(r.Context(), service.PrincipalFrom(r.Context()))
			if err != nil {
				return err
			}
			w.Header().Set("Cache-Control", "no-store") // carries a secret
			WriteJSON(w, http.StatusOK, map[string]string{"token": token})
			return nil
		})
	}
	a.mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		WriteProblem(w, r, d.Log, domain.NotFound("No API endpoint "+r.Method+" "+r.URL.Path+". See /api/v1/openapi.json."))
	})
	return a
}

// whoami reports who the bearer token authenticates as; the website uses it to verify a token
// before keeping it.
func whoami(w http.ResponseWriter, r *http.Request) error {
	p := service.PrincipalFrom(r.Context())
	body := map[string]string{"actor": p.Actor()}
	if p.ProjectName != "" {
		body["project"] = p.ProjectName
	}
	WriteJSON(w, http.StatusOK, body)
	return nil
}

// HandleFunc registers an API route (Go 1.22+ pattern, e.g. "GET /api/v1/projects/{project}").
// Handlers return an error, which is rendered as a problem document.
func (a *API) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request) error) {
	a.routes = append(a.routes, pattern)
	a.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			WriteProblem(w, r, a.deps.Log, err)
		}
	})
}

// Handler returns the API handler with authentication and rate limiting applied.
func (a *API) Handler() http.Handler {
	return withRateLimit(a.limiter, a.deps.Log, a.withAuth(a.mux))
}

// Root composes the API, the MCP endpoint and the website behind the global middleware: request
// log + panic recovery, Host allow-list, cross-origin protection for unsafe methods and security
// headers.
func Root(d Deps, api *API, mcp http.Handler, web http.Handler) http.Handler {
	root := http.NewServeMux()
	root.Handle("/api/v1/", api.Handler())
	if d.OAuth != nil {
		mcp = api.MCPAuth(mcp)
		oauth := api.OAuthHandler()
		root.Handle("/.well-known/", oauth)
		root.Handle("/oauth/", oauth)
	}
	root.Handle("/mcp", withRateLimit(api.limiter, d.Log, mcp))
	if d.SignIn != nil {
		root.Handle("/auth/", api.SignInHandler())
	}
	root.Handle("/", web)

	cop := http.NewCrossOriginProtection()
	h := cop.Handler(root)
	h = withSecurityHeaders(h)
	h = withHostCheck(d.AllowedHost, d.Log, h)
	return withRequestLog(d.Log, h)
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
