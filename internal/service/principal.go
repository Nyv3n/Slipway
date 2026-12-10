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
	// AgentPrincipal is an agent approved via OAuth (FR-097). With AccountID set it acts with the
	// rights of the approving person, capped by Scope (FR-107); without, it is a grant from the
	// single-user version that may change every project.
	AgentPrincipal
	// PersonPrincipal is a signed-in person (FR-103).
	PersonPrincipal
	// DeployPrincipal is a deploy token of one project (FR-108).
	DeployPrincipal
)

// Principal is the authenticated caller, resolved once per request by the transport.
type Principal struct {
	Kind        PrincipalKind
	ProjectID   int64  // set for ProjectPrincipal and DeployPrincipal
	ProjectName string // set for ProjectPrincipal and DeployPrincipal
	AgentName   string // set for AgentPrincipal: the client's name
	GrantID     int64  // set for AgentPrincipal
	// AccountID, Login and Admin describe the person (PersonPrincipal, or the person who approved
	// an AgentPrincipal).
	AccountID int64
	Login     string
	Admin     bool
	// Scope caps agents and deploy tokens ("read" or "publish").
	Scope string
	// TokenID and TokenName identify a deploy token.
	TokenID   int64
	TokenName string
}

// Subject maps the principal to the access rules (domain.Allowed).
func (p Principal) Subject() domain.Subject {
	switch p.Kind {
	case AdminPrincipal:
		return domain.Subject{Kind: domain.SubjectBreakGlass}
	case PersonPrincipal:
		return domain.Subject{Kind: domain.SubjectPerson, Admin: p.Admin}
	case AgentPrincipal:
		return domain.Subject{Kind: domain.SubjectAgent, Admin: p.Admin, Scope: p.Scope}
	case DeployPrincipal:
		return domain.Subject{Kind: domain.SubjectDeployToken, Scope: p.Scope, ProjectID: p.ProjectID}
	default:
		return domain.Subject{}
	}
}

// legacyAgent reports an agent grant without an owner (single-user version).
func (p Principal) legacyAgent() bool { return p.Kind == AgentPrincipal && p.AccountID == 0 }

// Actor returns the audit/author name of the principal.
func (p Principal) Actor() string {
	switch p.Kind {
	case AdminPrincipal:
		return domain.ActorAdmin
	case ProjectPrincipal:
		return domain.ProjectActor(p.ProjectName)
	case AgentPrincipal:
		if p.Login != "" {
			return domain.AgentActor(p.AgentName, p.Login)
		}
		return "agent:" + p.AgentName
	case PersonPrincipal:
		return domain.PersonActor(p.Login)
	case DeployPrincipal:
		return domain.DeployTokenActor(p.ProjectName, p.TokenName)
	default:
		return "anonymous"
	}
}

// IsAdmin reports whether the principal may administer the service: the break-glass admin token
// or a signed-in admin.
func (p Principal) IsAdmin() bool {
	return p.Kind == AdminPrincipal || p.Kind == PersonPrincipal && p.Admin
}

// CanWriteProject reports whether the principal may change the named project.
func (p Principal) CanWriteProject(project string) bool {
	return p.Kind == AdminPrincipal || p.Kind == AgentPrincipal || p.Kind == ProjectPrincipal && p.ProjectName == project
}

// RequireAdmin returns a forbidden/unauthorized error unless p is the admin.
func (p Principal) RequireAdmin() error {
	switch {
	case p.IsAdmin():
		return nil
	case p.Kind == Anonymous:
		return domain.Unauthorized("This action requires the admin token (Authorization: Bearer pma_...).")
	default:
		return domain.Forbidden("This action requires an admin; your account, agent or token is not one.")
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
