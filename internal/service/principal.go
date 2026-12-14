package service

import (
	"context"

	"slipway/internal/domain"
)

// PrincipalKind says who is calling.
type PrincipalKind uint8

// Principal kinds.
const (
	Anonymous PrincipalKind = iota
	// AdminPrincipal is the configured break-glass admin token.
	AdminPrincipal
	// AgentPrincipal is an agent approved via OAuth; it acts with the rights of the
	// approving person, capped by Scope.
	AgentPrincipal
	// PersonPrincipal is a signed-in person.
	PersonPrincipal
	// DeployPrincipal is a deploy token of one project.
	DeployPrincipal
)

// Principal is the authenticated caller, resolved once per request by the transport.
type Principal struct {
	Kind        PrincipalKind
	ProjectID   int64  // set for DeployPrincipal
	ProjectName string // set for DeployPrincipal
	AgentName   string // set for AgentPrincipal: the client's name
	GrantID     int64  // set for AgentPrincipal
	// AccountID, Login and Admin describe the person (PersonPrincipal, or the person who approved
	// an AgentPrincipal).
	AccountID int64
	Login     string
	Admin     bool
	// Scope caps agents and deploy tokens ("read" or "publish").
	Scope string
	// TokenID and TokenName identify a deploy token; CreatorID is the person who created it (it acts
	// only with the token's scope on its project, never with the creator's roles).
	TokenID   int64
	TokenName string
	CreatorID int64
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

// ReadScope selects the projects p may read in listings.
func (p Principal) ReadScope() domain.ReadScope {
	switch {
	case p.Kind == AdminPrincipal, p.Admin && (p.Kind == PersonPrincipal || p.Kind == AgentPrincipal):
		return domain.ReadScope{All: true}
	case p.Kind == PersonPrincipal || p.Kind == AgentPrincipal:
		return domain.ReadScope{AccountID: p.AccountID}
	case p.Kind == DeployPrincipal:
		return domain.ReadScope{ProjectID: p.ProjectID}
	default:
		return domain.ReadScope{}
	}
}

// Actor returns the audit/author name of the principal.
func (p Principal) Actor() string {
	switch p.Kind {
	case AdminPrincipal:
		return domain.ActorAdmin
	case AgentPrincipal:
		return domain.AgentActor(p.AgentName, p.Login)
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

// RequireSignedIn returns an unauthorized error for an anonymous caller.
func (p Principal) RequireSignedIn() error {
	if p.Kind == Anonymous {
		return errSignIn
	}
	return nil
}

// RequirePerson returns an error unless p is a person signed in on the website: agents, deploy
// tokens and the admin token are refused (pins are a personal website view).
func (p Principal) RequirePerson() error {
	switch p.Kind {
	case PersonPrincipal:
		return nil
	case Anonymous:
		return errSignIn
	}
	e := domain.Forbidden("Only a person signed in on the website can do this; agents and tokens cannot.")
	e.Rule = domain.RuleAccessPerson
	return e
}

var errSignIn = domain.Unauthorized("Sign in on the website, or send an agent, deploy or admin token.")

// RequireAdmin returns a forbidden/unauthorized error unless p is an admin.
func (p Principal) RequireAdmin() error {
	switch {
	case p.IsAdmin():
		return nil
	case p.Kind == Anonymous:
		return errSignIn
	default:
		return domain.Forbidden("This action requires an admin; your account, agent or token is not one.")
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
