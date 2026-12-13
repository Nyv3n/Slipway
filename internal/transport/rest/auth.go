package rest

import (
	"context"
	"net/http"
	"strings"

	"github.com/Nyv3n/webmcp-kit/auth/token"

	"slipway/internal/auth"
	"slipway/internal/domain"
	"slipway/internal/service"
)

// AdminVerifier checks the break-glass admin token (auth.BreakGlass).
type AdminVerifier interface {
	Verify(ctx context.Context, plain string) (bool, error)
}

var errInvalidToken = domain.Unauthorized("The token is invalid, revoked or expired.")

// resolveBearer authenticates a bearer token on the REST API: a deploy token or the break-glass admin
// token. Agents'
// OAuth tokens are for the MCP endpoint only.
func (a *API) resolveBearer(ctx context.Context, plain string) (service.Principal, error) {
	kind, _, err := auth.Tokens.Parse(plain)
	switch {
	case err == nil && kind == auth.KindDeploy:
		if a.deps.Access == nil {
			return service.Principal{}, errInvalidToken
		}
		p, ok, err := a.deps.Access.ResolveDeployToken(ctx, plain)
		if err != nil {
			return p, err
		}
		if !ok {
			return p, domain.Unauthorized("The deploy token is invalid, revoked or expired.")
		}
		return p, nil
	case err == nil && kind == auth.KindUpload:
		return service.Principal{}, domain.Unauthorized("Upload tokens are only valid inside upload links, not as bearer tokens.")
	case err == nil && (kind == token.KindOAuthAccess || kind == token.KindOAuthRefresh || kind == token.KindSession):
		return service.Principal{}, domain.Unauthorized("Agent tokens work on the MCP endpoint and sessions as the website cookie, not as REST bearer tokens.")
	}
	// The break-glass token is operator-chosen and need not have a known prefix.
	if a.deps.BreakGlass != nil {
		ok, err := a.deps.BreakGlass.Verify(ctx, plain)
		if err != nil {
			return service.Principal{}, err
		}
		if ok {
			return service.Principal{Kind: service.AdminPrincipal}, nil
		}
	}
	return service.Principal{}, errInvalidToken
}

// withAuth resolves the caller into a Principal stored in the request context: a bearer token
// (deploy or break-glass token) or, without one, the session cookie of a signed-in person.
func (a *API) withAuth(next http.Handler) http.Handler {
	log := a.deps.Log
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var token string
		if h := r.Header.Get("Authorization"); h != "" {
			scheme, value, ok := strings.Cut(h, " ")
			if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(value) == "" {
				WriteProblem(w, r, log, domain.Unauthorized("Authorization header must be 'Bearer <token>'."))
				return
			}
			token = strings.TrimSpace(value)
		}
		p, err := a.resolve(r, token)
		if err != nil {
			WriteProblem(w, r, log, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(service.WithPrincipal(r.Context(), p)))
	})
}

func (a *API) resolve(r *http.Request, token string) (service.Principal, error) {
	if token != "" {
		return a.resolveBearer(r.Context(), token)
	}
	st := a.sessionToken(r)
	if st == "" || a.deps.Accounts == nil {
		return service.Principal{}, nil
	}
	p, ok, err := a.deps.Accounts.Session(r.Context(), st)
	if err != nil || ok {
		return p, err
	}
	return service.Principal{}, nil // expired or ended session: anonymous; the website signs in again
}
