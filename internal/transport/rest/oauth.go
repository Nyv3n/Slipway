package rest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Nyv3n/webmcp-kit/auth/token"

	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"

	"slipway/internal/auth"
	"slipway/internal/domain"
	"slipway/internal/service"
)

// PrincipalKey is the TokenInfo.Extra key under which the MCP gate stores the caller.
const PrincipalKey = "principal"

const (
	mcpPath          = "/mcp"
	resourceMetaPath = "/.well-known/oauth-protected-resource"
)

func (a *API) base(r *http.Request) string { return RequestBaseURL(a.deps.PublicBaseURL, r) }

// MCPResource is the canonical resource URI of the MCP endpoint behind r (RFC 8707).
func (a *API) MCPResource(r *http.Request) string { return a.base(r) + mcpPath }

func writeOAuthJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, v)
}

func writeOAuthError(w http.ResponseWriter, err error) {
	var oe *service.OAuthError
	if errors.As(err, &oe) {
		status := http.StatusBadRequest
		if oe.Code == "invalid_client" {
			status = http.StatusUnauthorized
		}
		writeOAuthJSON(w, status, map[string]string{"error": oe.Code, "error_description": oe.Description})
		return
	}
	writeOAuthJSON(w, http.StatusInternalServerError, map[string]string{"error": "server_error", "error_description": "Internal error."})
}

// OAuthHandler serves the OAuth metadata and endpoints outside /api/v1.
func (a *API) OAuthHandler() http.Handler {
	mux := http.NewServeMux()
	svc := a.deps.OAuth
	resourceMeta := func(w http.ResponseWriter, r *http.Request) {
		writeOAuthJSON(w, http.StatusOK, map[string]any{
			"resource": a.MCPResource(r), "authorization_servers": []string{a.base(r)}, "scopes_supported": []string{domain.ScopeRead, domain.ScopePublish},
			"bearer_methods_supported": []string{"header"}, "resource_name": "Slipway",
		})
	}
	mux.HandleFunc("GET "+resourceMetaPath, resourceMeta)
	mux.HandleFunc("GET "+resourceMetaPath+mcpPath, resourceMeta)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		b := a.base(r)
		writeOAuthJSON(w, http.StatusOK, map[string]any{
			"issuer": b, "authorization_endpoint": b + "/oauth/authorize", "token_endpoint": b + "/oauth/token",
			"registration_endpoint": b + "/oauth/register", "scopes_supported": []string{domain.ScopeRead, domain.ScopePublish},
			"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"},
			"authorization_response_iss_parameter_supported": true,
		})
	})
	mux.HandleFunc("POST /oauth/register", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			RedirectURIs  []string `json:"redirect_uris"`
			ClientName    string   `json:"client_name"`
			AuthMethod    string   `json:"token_endpoint_auth_method"`
			GrantTypes    []string `json:"grant_types"`
			ResponseTypes []string `json:"response_types"`
		}
		// Clients send further metadata (RFC 7591 §2); unknown members are ignored.
		if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
			writeOAuthJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_client_metadata", "error_description": "Body must be JSON client metadata."})
			return
		}
		c, err := svc.Register(r.Context(), in.ClientName, in.RedirectURIs, in.AuthMethod, in.GrantTypes, in.ResponseTypes)
		if err != nil {
			writeOAuthError(w, err)
			return
		}
		writeOAuthJSON(w, http.StatusCreated, map[string]any{
			"client_id": c.ID, "client_name": c.Name, "redirect_uris": c.RedirectURIs, "client_id_issued_at": c.CreatedAt.Unix(),
			"token_endpoint_auth_method": "none", "grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		})
	})
	mux.HandleFunc("GET /oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		v, err := svc.Validate(r.Context(), service.AuthRequestOf(r.URL.Query()), a.MCPResource(r))
		if err != nil {
			// Never redirect to an unverified client or redirect URI (RFC 6749 §4.1.2.1).
			http.Error(w, "Authorization request rejected: "+errorDetail(err), http.StatusBadRequest)
			return
		}
		if v.Problem != nil {
			q := url.Values{"error": {v.Problem.Code}, "error_description": {v.Problem.Description}, "iss": {a.base(r)}}
			if v.Request.State != "" {
				q.Set("state", v.Request.State)
			}
			// The redirect URI exactly matches one the client registered (checked by Validate).
			http.Redirect(w, r, v.Request.RedirectURI+"?"+q.Encode(), http.StatusFound) //nolint:gosec // G710: registered redirect URI
			return
		}
		// The signed-in admin approves on the website (consent page).
		http.Redirect(w, r, "/#/authorize?"+r.URL.RawQuery, http.StatusFound) //nolint:gosec // G710: same-origin path; the query only lands in the fragment
	})
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			writeOAuthJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "error_description": "Body must be form-encoded."})
			return
		}
		f := r.PostForm
		res, err := svc.Token(r.Context(), service.TokenRequest{GrantType: f.Get("grant_type"), Code: f.Get("code"),
			RedirectURI: f.Get("redirect_uri"), ClientID: f.Get("client_id"), CodeVerifier: f.Get("code_verifier"),
			RefreshToken: f.Get("refresh_token"), Resource: f.Get("resource"), Scope: f.Get("scope")}, a.MCPResource(r))
		if err != nil {
			writeOAuthError(w, err)
			return
		}
		w.Header().Set("Pragma", "no-cache")
		writeOAuthJSON(w, http.StatusOK, map[string]any{"access_token": res.AccessToken, "token_type": "Bearer",
			"expires_in": res.ExpiresIn, "refresh_token": res.RefreshToken, "scope": res.Scope})
	})
	return withRateLimit(a.limiter, a.deps.Log, mux)
}

func errorDetail(err error) string {
	var de *domain.Error
	if errors.As(err, &de) {
		return de.Detail
	}
	return "internal error"
}

// MCPAuth requires authorization on the MCP endpoint: OAuth access tokens of approved
// agents, or the break-glass admin token. The caller is passed to tools in TokenInfo.Extra.
func (a *API) MCPAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resource := a.MCPResource(r)
		verify := func(ctx context.Context, plain string, _ *http.Request) (*mcpauth.TokenInfo, error) {
			if kind, _, _ := auth.Tokens.Parse(plain); kind == token.KindOAuthAccess {
				p, _, ok, err := a.deps.OAuth.Authenticate(ctx, plain, resource)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, mcpauth.ErrInvalidToken
				}
				return &mcpauth.TokenInfo{Scopes: []string{p.Scope},
					UserID: "agent:" + strconv.FormatInt(p.GrantID, 10), Extra: map[string]any{PrincipalKey: p}}, nil
			}
			ok := false
			if a.deps.BreakGlass != nil {
				var err error
				if ok, err = a.deps.BreakGlass.Verify(ctx, plain); err != nil {
					return nil, err
				}
			}
			if !ok {
				return nil, mcpauth.ErrInvalidToken
			}
			p := service.Principal{Kind: service.AdminPrincipal}
			return &mcpauth.TokenInfo{Scopes: []string{domain.ScopePublish},
				UserID: p.Actor(), Extra: map[string]any{PrincipalKey: p}}, nil
		}
		mcpauth.RequireBearerToken(verify, &mcpauth.RequireBearerTokenOptions{
			ResourceMetadataURL: a.base(r) + resourceMetaPath + mcpPath, // no required scope: read agents use the read tools
			// Expiry is checked by the service against its own clock on every request (access tokens
			// expire; the break-glass token does not), so the SDK's wall-clock check is not used.
			AllowMissingExpiration: true,
		})(next).ServeHTTP(w, r)
	})
}

// PrincipalOf returns the caller the MCP gate stored, if any.
func PrincipalOf(info *mcpauth.TokenInfo) (service.Principal, bool) {
	if info == nil {
		return service.Principal{}, false
	}
	p, ok := info.Extra[PrincipalKey].(service.Principal)
	return p, ok
}

// AgentView is an approved agent.
type AgentView struct {
	ID         int64  `json:"id"`
	ClientName string `json:"client_name"`
	ClientID   string `json:"client_id"`
	ApprovedBy string `json:"approved_by"`
	// Owner is the email of the person the agent acts for ("" for grants of the single-user version).
	Owner      string    `json:"owner"`
	Scope      string    `json:"scope"`
	CreatedAt  time.Time `json:"created_at"`
	LastUsedAt time.Time `json:"last_used_at"`
}

func (a *API) registerOAuth() {
	svc := a.deps.OAuth
	type consent struct {
		Query string `json:"query"` // the authorization request's query string
	}
	request := func(r *http.Request, raw string) (service.AuthRequest, error) {
		q, err := url.ParseQuery(raw)
		if err != nil {
			return service.AuthRequest{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleOAuth, "query", "", "Malformed authorization request.")
		}
		return service.AuthRequestOf(q), nil
	}
	a.HandleFunc("GET /api/v1/oauth/request", func(w http.ResponseWriter, r *http.Request) error {
		if err := service.RequireApprover(service.PrincipalFrom(r.Context())); err != nil {
			return err
		}
		v, err := svc.Validate(r.Context(), service.AuthRequestOf(r.URL.Query()), a.MCPResource(r))
		if err != nil {
			return err
		}
		out := map[string]any{"client_name": v.Client.Name, "redirect_host": v.RedirectHost, "scope": domain.GrantedScope(v.Request.Scope)}
		if v.Problem != nil {
			out["error"] = v.Problem.Description
		}
		WriteJSON(w, http.StatusOK, out)
		return nil
	})
	for _, act := range []string{"approve", "deny"} {
		a.HandleFunc("POST /api/v1/oauth/"+act, func(w http.ResponseWriter, r *http.Request) error {
			var in consent
			if err := DecodeJSON(w, r, &in); err != nil {
				return err
			}
			req, err := request(r, in.Query)
			if err != nil {
				return err
			}
			p := service.PrincipalFrom(r.Context())
			var to string
			if act == "approve" {
				to, err = svc.Approve(r.Context(), p, req, a.MCPResource(r), a.base(r))
			} else {
				to, err = svc.Deny(r.Context(), p, req, a.MCPResource(r), a.base(r))
			}
			if err != nil {
				return err
			}
			w.Header().Set("Cache-Control", "no-store")
			WriteJSON(w, http.StatusOK, map[string]string{"redirect_to": to})
			return nil
		})
	}
	a.HandleFunc("GET /api/v1/agents", func(w http.ResponseWriter, r *http.Request) error {
		gs, err := svc.Agents(r.Context(), service.PrincipalFrom(r.Context()))
		if err != nil {
			return err
		}
		items := make([]AgentView, len(gs))
		for i, g := range gs {
			items[i] = AgentView{ID: g.ID, ClientName: g.ClientName, ClientID: g.ClientID, ApprovedBy: g.ApprovedBy,
				Owner: g.Owner, Scope: domain.GrantedScope(g.Scope), CreatedAt: g.CreatedAt, LastUsedAt: g.LastUsedAt}
		}
		WriteJSON(w, http.StatusOK, ListView[AgentView]{Items: items})
		return nil
	})
	a.HandleFunc("DELETE /api/v1/agents/{id}", func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", "Agent")
		if err != nil {
			return err
		}
		if err := svc.Revoke(r.Context(), service.PrincipalFrom(r.Context()), id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}
