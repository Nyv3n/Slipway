package rest

import (
	"context"
	"net/http"

	"github.com/Nyv3n/webmcp-kit/auth/allowlist"
	"github.com/Nyv3n/webmcp-kit/auth/handlers"
	"github.com/Nyv3n/webmcp-kit/auth/oauthas"
	"github.com/Nyv3n/webmcp-kit/auth/token"
	"github.com/Nyv3n/webmcp-kit/httpx"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"

	"slipway/internal/auth"
	"slipway/internal/domain"
	"slipway/internal/service"
)

// mcpPath is the MCP endpoint, the OAuth-protected resource of Slipway.
const mcpPath = "/mcp"

// authenticator is the kit's authenticator; for agents it also resolves the client name, so audit
// entries and published versions name the agent and its person.
type authenticator struct {
	inner     httpx.Authenticator
	agentName func(ctx context.Context, grantID int64) string
}

func (a *authenticator) Authenticate(r *http.Request) (httpx.Principal, error) {
	p, err := a.inner.Authenticate(r)
	if err != nil || p == nil || p.Kind != httpx.KindAgent {
		return p, err
	}
	name := ""
	if a.agentName != nil {
		name = a.agentName(r.Context(), p.GrantID)
	}
	p.App = service.Principal{Kind: service.AgentPrincipal, AgentName: name, GrantID: p.GrantID, AccountID: p.AccountID,
		Login: p.Email, Admin: p.Admin, Scope: domain.AgentScope(p.Scope)}
	return p, nil
}

// ServicePrincipal maps the kit's caller to Slipway's principal.
func ServicePrincipal(p httpx.Principal) service.Principal {
	if p == nil {
		return service.Principal{}
	}
	if sp, ok := p.App.(service.Principal); ok {
		return sp
	}
	switch p.Kind {
	case httpx.KindPerson:
		return service.Principal{Kind: service.PersonPrincipal, AccountID: p.AccountID, Login: p.Email, Admin: p.Admin}
	case httpx.KindBreakGlass:
		return service.Principal{Kind: service.AdminPrincipal}
	case httpx.KindAgent:
		return service.Principal{Kind: service.AgentPrincipal, GrantID: p.GrantID, AccountID: p.AccountID, Login: p.Email,
			Admin: p.Admin, Scope: domain.AgentScope(p.Scope)}
	}
	return service.Principal{}
}

func (a *API) principal(r *http.Request) service.Principal {
	p, _ := httpx.PrincipalFrom(r.Context())
	return ServicePrincipal(p)
}

// PrincipalOf returns the caller of an MCP request (the kit's mcpx stores it in TokenInfo.Extra).
func PrincipalOf(info *mcpauth.TokenInfo) (service.Principal, bool) {
	if info == nil {
		return service.Principal{}, false
	}
	p, ok := info.Extra["principal"].(httpx.Principal)
	if !ok || p == nil {
		return service.Principal{}, false
	}
	return ServicePrincipal(p), true
}

// oauthCaller is the caller of the kit's consent, agent and device routes: people and the break-glass
// token only. Agents and deploy tokens are not signed in there (the kit's OAuthCaller admits any
// authenticated caller).
func oauthCaller(r *http.Request) (oauthas.Caller, bool) {
	p, ok := httpx.PrincipalFrom(r.Context())
	if !ok || p.Kind != httpx.KindPerson && p.Kind != httpx.KindBreakGlass {
		return oauthas.Caller{}, false
	}
	return handlers.OAuthCaller(r)
}

// appBearer authenticates Slipway's own credentials on /api/v1: deploy tokens. Upload and download
// tokens work only inside their links.
func (a *API) appBearer(r *http.Request, kind token.Kind, hash [32]byte) (httpx.Principal, error) {
	switch kind {
	case auth.KindDeploy:
	case auth.KindUpload, auth.KindDownload:
		return nil, &httpx.Error{Code: "unauthorized", Rule: "token-format",
			Detail:     "Upload and download tokens are only valid inside their links, not as bearer tokens.",
			Suggestion: "send a deploy token (swd_) as Authorization: Bearer <token>"}
	default:
		return nil, &httpx.Error{Code: "unauthorized", Rule: "token-format", Detail: "This credential is not accepted here."}
	}
	if a.deps.Access == nil {
		return nil, &httpx.Error{Code: "unauthorized", Detail: "Deploy tokens are not accepted here."}
	}
	p, ok, err := a.deps.Access.ResolveDeployToken(r.Context(), hash)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &httpx.Error{Code: "unauthorized", Detail: "The deploy token is invalid, revoked or expired.",
			Suggestion: "create a new deploy token on the project page"}
	}
	label := p.Actor()
	return &httpx.Caller{Kind: httpx.KindApp, Email: label, Name: label, Scope: p.Scope, App: p}, nil
}

// meExtra adds the caller's project roles to GET /api/v1/me.
func (a *API) meExtra(r *http.Request, acc allowlist.Account) map[string]any {
	roles := map[string]string{}
	if a.deps.Accounts != nil {
		got, err := a.deps.Accounts.Roles(r.Context(), acc.ID)
		if err != nil {
			a.deps.Log.ErrorContext(r.Context(), "load roles", "error", err)
		}
		for p, role := range got {
			roles[p] = string(role)
		}
	}
	return map[string]any{"roles": roles}
}
