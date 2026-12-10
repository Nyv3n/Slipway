package service

import (
	"context"

	"publishermcp/internal/domain"
)

// AccessStore is what the Authorizer reads.
type AccessStore interface {
	ProjectByName(ctx context.Context, name string) (domain.Project, bool, error)
	MemberRole(ctx context.Context, projectID, accountID int64) (domain.Role, error)
	ReadableProjects(ctx context.Context, scope domain.ReadScope) (names map[string]struct{}, all bool, err error)
}

// Authorizer decides project access for every surface (research D15): it loads the project and
// the caller's role, then applies domain.Allowed. One indexed lookup per check.
type Authorizer struct{ store AccessStore }

// NewAuthorizer creates an Authorizer.
func NewAuthorizer(s AccessStore) *Authorizer { return &Authorizer{store: s} }

// Project returns the named project if p may do act on it. A project p may not read, and a trashed
// project for anyone but an admin, is reported as not found, so private projects stay invisible
// (FR-105).
func (a *Authorizer) Project(ctx context.Context, p Principal, name string, act domain.Action) (domain.Project, error) {
	if p.Kind == Anonymous {
		return domain.Project{}, errSignIn
	}
	proj, ok, err := a.store.ProjectByName(ctx, name)
	if err != nil {
		return proj, err
	}
	notFound := domain.NotFound("Project '" + name + "' does not exist.")
	if !ok || proj.State == domain.ProjectTrashed && !p.IsAdmin() {
		return domain.Project{}, notFound
	}
	role, err := a.Role(ctx, p, proj.ID)
	if err != nil {
		return proj, err
	}
	pa := domain.ProjectAccess{ID: proj.ID, Visibility: proj.Visibility, Role: role}
	s := p.Subject()
	switch {
	case domain.Allowed(s, act, pa):
		return proj, nil
	case !s.CanRead(pa):
		return domain.Project{}, notFound
	default:
		return proj, domain.Forbidden(forbiddenDetail(p, act, name))
	}
}

// Readable returns the names of the active projects p may read (all: every project), for event
// lists and streams.
func (a *Authorizer) Readable(ctx context.Context, p Principal) (names map[string]struct{}, all bool, err error) {
	if p.Kind == Anonymous {
		return nil, false, errSignIn
	}
	return a.store.ReadableProjects(ctx, p.ReadScope())
}

// Active is Project for an active (not trashed) project.
func (a *Authorizer) Active(ctx context.Context, p Principal, name string, act domain.Action) (domain.Project, error) {
	proj, err := a.Project(ctx, p, name, act)
	if err == nil && proj.State != domain.ProjectActive {
		return domain.Project{}, domain.NotFound("Project '" + name + "' does not exist.")
	}
	return proj, err
}

// Role returns the caller's role in the project (RoleNone for non-people and non-members).
func (a *Authorizer) Role(ctx context.Context, p Principal, projectID int64) (domain.Role, error) {
	if p.AccountID == 0 {
		return domain.RoleNone, nil
	}
	return a.store.MemberRole(ctx, projectID, p.AccountID)
}

func forbiddenDetail(p Principal, act domain.Action, name string) string {
	switch {
	case p.Kind == DeployPrincipal && act > domain.ActPublish:
		return "Deploy tokens cannot change project settings; a maintainer must do this."
	case p.Kind == DeployPrincipal || p.Kind == AgentPrincipal && p.Scope != domain.ScopePublish:
		return "This token has 'read' scope only; publishing and changes need 'publish' scope."
	case p.Kind == AgentPrincipal && act == domain.ActManage:
		return "Agents cannot manage members, deploy tokens or visibility; a maintainer does this on the website."
	case act == domain.ActAdmin:
		return "This action requires an admin."
	default:
		return "You need the maintainer role in project '" + name + "' for this; ask one of its maintainers."
	}
}
