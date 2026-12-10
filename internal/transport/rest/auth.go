package rest

import (
	"context"
	"net/http"
	"strings"

	"publishermcp/internal/auth"
	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

// AdminVerifier checks the admin token.
type AdminVerifier interface {
	Verify(ctx context.Context, plain string) (bool, error)
}

// ProjectTokenResolver maps a project token hash to its project.
type ProjectTokenResolver interface {
	ProjectByTokenHash(ctx context.Context, hash [32]byte) (id int64, name string, ok bool, err error)
}

// ResolvePrincipal authenticates a bearer token. An empty token yields Anonymous.
func ResolvePrincipal(ctx context.Context, admin AdminVerifier, projects ProjectTokenResolver, token string) (service.Principal, error) {
	if token == "" {
		return service.Principal{}, nil
	}
	invalid := domain.Unauthorized("The token is invalid, revoked or expired.")
	kind, err := auth.ParseToken(token)
	if err != nil {
		// Supplied admin tokens (env/file) need not have the pma_ shape.
		if ok, verr := admin.Verify(ctx, token); verr == nil && ok {
			return service.Principal{Kind: service.AdminPrincipal}, nil
		}
		return service.Principal{}, invalid
	}
	switch kind {
	case auth.KindAdmin:
		ok, err := admin.Verify(ctx, token)
		if err != nil {
			return service.Principal{}, err
		}
		if !ok {
			return service.Principal{}, invalid
		}
		return service.Principal{Kind: service.AdminPrincipal}, nil
	case auth.KindProject:
		if projects == nil {
			return service.Principal{}, invalid
		}
		id, name, ok, err := projects.ProjectByTokenHash(ctx, auth.HashToken(token))
		if err != nil {
			return service.Principal{}, err
		}
		if !ok {
			return service.Principal{}, invalid
		}
		return service.Principal{Kind: service.ProjectPrincipal, ProjectID: id, ProjectName: name}, nil
	default:
		return service.Principal{}, domain.Unauthorized("Upload tokens are only valid inside upload links, not as bearer tokens.")
	}
}

// withAuth resolves the caller into a Principal stored in the request context: a bearer token
// (deploy, admin or project token) or, without one, the session cookie of a signed-in person.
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
	ctx := r.Context()
	if token == "" {
		if a.deps.Accounts == nil {
			return service.Principal{}, nil
		}
		st := a.sessionToken(r)
		if st == "" {
			return service.Principal{}, nil
		}
		p, ok, err := a.deps.Accounts.Session(ctx, st)
		if err != nil || ok {
			return p, err
		}
		return service.Principal{}, nil // expired or ended session: anonymous; the website signs in again
	}
	if kind, _ := auth.ParseToken(token); kind == auth.KindDeploy {
		if a.deps.Access == nil {
			return service.Principal{}, domain.Unauthorized("The token is invalid, revoked or expired.")
		}
		p, ok, err := a.deps.Access.ResolveDeployToken(ctx, token)
		if err != nil {
			return p, err
		}
		if !ok {
			return p, domain.Unauthorized("The deploy token is invalid, revoked or expired.")
		}
		return p, nil
	}
	return ResolvePrincipal(ctx, a.deps.Admin, a.deps.Projects, token)
}
