package service

import (
	"context"

	"publishermcp/internal/domain"
)

// PrincipalKind says who is calling.
type PrincipalKind uint8

// Principal kinds.
const (
	Anonymous PrincipalKind = iota
	ProjectPrincipal
	AdminPrincipal
	// AgentPrincipal is an agent the admin approved via OAuth (FR-097): it may create and change
	// projects but not administer the service.
	AgentPrincipal
)

// Principal is the authenticated caller, resolved once per request by the transport.
type Principal struct {
	Kind        PrincipalKind
	ProjectID   int64  // set for ProjectPrincipal
	ProjectName string // set for ProjectPrincipal
	AgentName   string // set for AgentPrincipal: the client's name
	GrantID     int64  // set for AgentPrincipal
}

// Actor returns the audit/author name of the principal.
func (p Principal) Actor() string {
	switch p.Kind {
	case AdminPrincipal:
		return domain.ActorAdmin
	case ProjectPrincipal:
		return domain.ProjectActor(p.ProjectName)
	case AgentPrincipal:
		return "agent:" + p.AgentName
	default:
		return "anonymous"
	}
}

// IsAdmin reports whether the principal holds the admin credential.
func (p Principal) IsAdmin() bool { return p.Kind == AdminPrincipal }

// CanWriteProject reports whether the principal may change the named project.
func (p Principal) CanWriteProject(project string) bool {
	return p.Kind == AdminPrincipal || p.Kind == AgentPrincipal || p.Kind == ProjectPrincipal && p.ProjectName == project
}

// RequireAdmin returns a forbidden/unauthorized error unless p is the admin.
func (p Principal) RequireAdmin() error {
	switch p.Kind {
	case AdminPrincipal:
		return nil
	case Anonymous:
		return domain.Unauthorized("This action requires the admin token (Authorization: Bearer pma_...).")
	default:
		return domain.Forbidden("This action requires the admin token; a project token or approved agent is not sufficient.")
	}
}

// RequireProjectWrite returns an error unless p may change the named project.
func (p Principal) RequireProjectWrite(project string) error {
	switch {
	case p.CanWriteProject(project):
		return nil
	case p.Kind == Anonymous:
		return domain.Unauthorized("This action requires the project token from .publisher/credentials (starts with pmp_).")
	default:
		return domain.Forbidden("This token belongs to another project; it may only change project '" + p.ProjectName + "'.")
	}
}

type principalKey struct{}

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the principal stored in ctx (Anonymous if none).
func PrincipalFrom(ctx context.Context) Principal {
	p, _ := ctx.Value(principalKey{}).(Principal)
	return p
}
