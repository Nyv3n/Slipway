package service

import (
	"context"
	"database/sql"
	"time"

	"slipway/internal/auth"
	"slipway/internal/domain"
)

// AccessManagementStore persists members, deploy tokens and visibility.
type AccessManagementStore interface {
	Members(ctx context.Context, projectID int64, now time.Time) ([]domain.Member, error)
	// AddMember adds a member, or a pending invitation. The email must be on the sign-in allow-list
	// unless allowSignIn adds it there (source member) in the same transaction.
	AddMember(ctx context.Context, projectID int64, email string, role domain.Role, allowSignIn bool, now time.Time, audit domain.AuditEntry) (domain.Member, error)
	UpdateMemberRole(ctx context.Context, projectID, memberID int64, role domain.Role, audit domain.AuditEntry) (domain.Member, error)
	RemoveMember(ctx context.Context, projectID, memberID int64, audit domain.AuditEntry) error
	SetProjectVisibility(ctx context.Context, projectID int64, v domain.Visibility, now time.Time, audit domain.AuditEntry) error
	CreateDeployToken(ctx context.Context, t domain.DeployToken, hash [32]byte, audit domain.AuditEntry) (domain.DeployToken, error)
	// CreateDeployTokenIn is CreateDeployToken inside tx, a transaction of the same database.
	CreateDeployTokenIn(ctx context.Context, tx *sql.Tx, t domain.DeployToken, hash [32]byte, audit domain.AuditEntry) (domain.DeployToken, error)
	DeployTokens(ctx context.Context, projectID int64) ([]domain.DeployToken, error)
	RevokeDeployToken(ctx context.Context, projectID, id int64, now time.Time, audit domain.AuditEntry) (bool, error)
	DeployTokenByHash(ctx context.Context, hash [32]byte, now time.Time) (domain.DeployToken, bool, error)
	TouchDeployToken(ctx context.Context, id int64, now time.Time) error
}

// Access manages who may use a project: members, deploy tokens and visibility.
type Access struct {
	store AccessManagementStore
	authz *Authorizer
	now   func() time.Time
}

// NewAccess creates the service.
func NewAccess(store AccessManagementStore, authz *Authorizer, now func() time.Time) *Access {
	return &Access{store: store, authz: authz, now: nowFunc(now)}
}

func (s *Access) audit(p Principal, action, target string) domain.AuditEntry {
	return domain.AuditEntry{At: s.now().UTC(), Actor: p.Actor(), Action: action, Target: target}
}

// Members lists a project's members and pending invitations (readers).
func (s *Access) Members(ctx context.Context, p Principal, project string) ([]domain.Member, error) {
	proj, err := s.authz.Project(ctx, p, project, domain.ActRead)
	if err != nil {
		return nil, err
	}
	return s.store.Members(ctx, proj.ID, s.now().UTC())
}

// AddMember adds a person by email, pending until their first sign-in if needed (maintainers).
func (s *Access) AddMember(ctx context.Context, p Principal, project, email string, role domain.Role, allowSignIn bool) (domain.Member, error) {
	proj, err := s.authz.Project(ctx, p, project, domain.ActManage)
	if err != nil {
		return domain.Member{}, err
	}
	e, err := domain.ValidateEmail("email", email)
	if err != nil {
		return domain.Member{}, err
	}
	if err := validRole(role); err != nil {
		return domain.Member{}, err
	}
	if allowSignIn && !p.IsAdmin() {
		return domain.Member{}, &domain.Error{Code: domain.ProblemForbidden, Rule: "admin-required", Field: "allow_sign_in", Value: "true",
			Detail:     "Only admins decide who may sign in; leave allow_sign_in out and ask an admin to add this email to the allow-list.",
			Suggestion: "ask an admin to add this email on the People screen"}
	}
	return s.store.AddMember(ctx, proj.ID, e, role, allowSignIn, s.now().UTC(), s.audit(p, "member.add", project))
}

// UpdateMember changes a member's role (maintainers).
func (s *Access) UpdateMember(ctx context.Context, p Principal, project string, memberID int64, role domain.Role) (domain.Member, error) {
	proj, err := s.authz.Project(ctx, p, project, domain.ActManage)
	if err != nil {
		return domain.Member{}, err
	}
	if err := validRole(role); err != nil {
		return domain.Member{}, err
	}
	return s.store.UpdateMemberRole(ctx, proj.ID, memberID, role, s.audit(p, "member.update", project))
}

// RemoveMember removes a member or invitation (maintainers).
func (s *Access) RemoveMember(ctx context.Context, p Principal, project string, memberID int64) error {
	proj, err := s.authz.Project(ctx, p, project, domain.ActManage)
	if err != nil {
		return err
	}
	return s.store.RemoveMember(ctx, proj.ID, memberID, s.audit(p, "member.remove", project))
}

// SetVisibility makes a project internal or private (maintainers) and returns it.
func (s *Access) SetVisibility(ctx context.Context, p Principal, project string, v domain.Visibility) (domain.Project, error) {
	proj, err := s.authz.Project(ctx, p, project, domain.ActManage)
	if err != nil {
		return proj, err
	}
	if !domain.ValidVisibility(v) {
		return proj, domain.Invalid(domain.ProblemInvalidInput, domain.RuleAccess, "visibility", string(v), "Visibility must be 'internal' or 'private'.")
	}
	now := s.now().UTC()
	if err := s.store.SetProjectVisibility(ctx, proj.ID, v, now, s.audit(p, "project.visibility", project)); err != nil {
		return proj, err
	}
	proj.Visibility, proj.UpdatedAt = v, now
	return proj, nil
}

// DeployTokens lists a project's active deploy tokens (maintainers).
func (s *Access) DeployTokens(ctx context.Context, p Principal, project string) ([]domain.DeployToken, error) {
	proj, err := s.authz.Project(ctx, p, project, domain.ActManage)
	if err != nil {
		return nil, err
	}
	return s.store.DeployTokens(ctx, proj.ID)
}

// CreateDeployToken creates a token and returns it once with the plain value (maintainers).
func (s *Access) CreateDeployToken(ctx context.Context, p Principal, project, name, scope string, days int) (domain.DeployToken, string, error) {
	proj, err := s.authz.Project(ctx, p, project, domain.ActManage)
	if err != nil {
		return domain.DeployToken{}, "", err
	}
	if p.AccountID == 0 {
		return domain.DeployToken{}, "", domain.Forbidden("A deploy token belongs to the person who creates it; sign in on the website to create one.")
	}
	days, err = domain.ValidateDeployToken(name, scope, days)
	if err != nil {
		return domain.DeployToken{}, "", err
	}
	plain, hash, err := auth.Tokens.New(auth.KindDeploy)
	if err != nil {
		return domain.DeployToken{}, "", err
	}
	now := s.now().UTC()
	t, err := s.store.CreateDeployToken(ctx, domain.DeployToken{
		ProjectID: proj.ID, ProjectName: proj.Name, Name: name, Hint: auth.Hint(plain), Scope: scope, CreatedBy: p.AccountID,
		CreatorName: p.Login, CreatedAt: now, ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour),
	}, hash, s.audit(p, "credential.issue", project))
	return t, plain, err
}

// RevokeDeployToken revokes a token of the project (maintainers).
func (s *Access) RevokeDeployToken(ctx context.Context, p Principal, project string, id int64) error {
	proj, err := s.authz.Project(ctx, p, project, domain.ActManage)
	if err != nil {
		return err
	}
	ok, err := s.store.RevokeDeployToken(ctx, proj.ID, id, s.now().UTC(), s.audit(p, "credential.revoke", project))
	if err == nil && !ok {
		err = domain.NotFound("This project has no active deploy token with that id.")
	}
	return err
}

// deployTouchEvery throttles last-used writes so authentication stays mostly write-free.
const deployTouchEvery = time.Minute

// ResolveDeployToken authenticates a deploy token by the hash of a well-formed swd_ credential; ok
// is false for unknown, expired or revoked tokens.
func (s *Access) ResolveDeployToken(ctx context.Context, hash [32]byte) (Principal, bool, error) {
	now := s.now().UTC()
	t, ok, err := s.store.DeployTokenByHash(ctx, hash, now)
	if err != nil || !ok {
		return Principal{}, false, err
	}
	if now.Sub(t.LastUsedAt) >= deployTouchEvery {
		if err := s.store.TouchDeployToken(ctx, t.ID, now); err != nil {
			return Principal{}, false, err
		}
	}
	return Principal{Kind: DeployPrincipal, ProjectID: t.ProjectID, ProjectName: t.ProjectName, Scope: t.Scope,
		TokenID: t.ID, TokenName: t.Name, CreatorID: t.CreatedBy}, true, nil
}

func validRole(r domain.Role) error {
	if !domain.ValidRole(r) {
		return domain.Invalid(domain.ProblemInvalidInput, domain.RuleMembers, "role", string(r), "Role must be 'maintainer' or 'viewer'.")
	}
	return nil
}
