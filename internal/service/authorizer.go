package service

import (
	"context"

	"publishermcp/internal/domain"
)

// AccessStore is what the Authorizer reads.
type AccessStore interface {
	ProjectByName(ctx context.Context, name string) (domain.Project, bool, error)
	MemberRole(ctx context.Context, projectID, accountID int64) (domain.Role, error)
}

// Authorizer decides project access for every surface (research D15): it loads the project and
// the caller's role, then applies domain.Allowed. One indexed lookup per check.
type Authorizer struct{ store AccessStore }

// NewAuthorizer creates an Authorizer.
func NewAuthorizer(s AccessStore) *Authorizer { return &Authorizer{store: s} }

// Project returns the named project (active or trashed) if p may do act on it. A project p may
// not read is reported as not found, so private projects stay invisible (FR-105).
func (a *Authorizer) Project(ctx context.Context, p Principal, name string, act domain.Action) (domain.Project, error) {
	proj, ok, err := a.store.ProjectByName(ctx, name)
	if err != nil {
		return proj, err
	}
	notFound := domain.NotFound("Project '" + name + "' does not exist.")
	if !ok {
		return proj, notFound
	}
	pa, err := a.access(ctx, p, proj)
	if err != nil {
		return proj, err
	}
	readable, allowed := a.decide(p, pa, act)
	switch {
	case allowed:
		return proj, nil
	case !readable && p.Kind == Anonymous:
		return proj, domain.Unauthorized("Sign in, or send an agent or deploy token, to use project '" + name + "'.")
	case !readable:
		return proj, notFound
	case p.Kind == Anonymous:
		return proj, domain.Unauthorized("This action needs a signed-in maintainer, an agent with 'publish' scope or a 'publish' deploy token.")
	default:
		return proj, domain.Forbidden(forbiddenDetail(p, act, name))
	}
}

// Role returns the caller's role in the project (RoleNone for non-people and non-members).
func (a *Authorizer) Role(ctx context.Context, p Principal, projectID int64) (domain.Role, error) {
	if p.AccountID == 0 {
		return domain.RoleNone, nil
	}
	return a.store.MemberRole(ctx, projectID, p.AccountID)
}

func (a *Authorizer) access(ctx context.Context, p Principal, proj domain.Project) (domain.ProjectAccess, error) {
	pa := domain.ProjectAccess{ID: proj.ID, Visibility: proj.Visibility}
	role, err := a.Role(ctx, p, proj.ID)
	pa.Role = role
	return pa, err
}

// decide applies the access rules, keeping the single-user callers working until they are
// removed (T174): project tokens act on their own project, anonymous callers read internal
// projects, and agent grants without an owner change every project.
func (a *Authorizer) decide(p Principal, pa domain.ProjectAccess, act domain.Action) (readable, allowed bool) {
	switch {
	case p.Kind == Anonymous:
		readable = pa.Visibility == domain.VisibilityInternal
		return readable, readable && act == domain.ActRead
	case p.Kind == ProjectPrincipal:
		readable = pa.Visibility == domain.VisibilityInternal || pa.ID == p.ProjectID
		return readable, act == domain.ActRead && readable || pa.ID == p.ProjectID && act <= domain.ActConfigure
	case p.legacyAgent():
		return true, act <= domain.ActConfigure
	}
	s := p.Subject()
	return s.CanRead(pa), domain.Allowed(s, act, pa)
}

func forbiddenDetail(p Principal, act domain.Action, name string) string {
	switch {
	case p.Kind == DeployPrincipal && act > domain.ActPublish:
		return "Deploy tokens cannot change project settings; a maintainer must do this."
	case p.Kind == DeployPrincipal || p.Kind == AgentPrincipal && p.Scope != domain.ScopePublish:
		return "This token has 'read' scope only; publishing and changes need 'publish' scope."
	case p.Kind == AgentPrincipal && act == domain.ActManage:
		return "Agents cannot manage members, deploy tokens or visibility; the maintainer does this on the website."
	case act == domain.ActAdmin:
		return "This action requires an admin."
	default:
		return "You need the maintainer role in project '" + name + "' for this; ask one of its maintainers."
	}
}
