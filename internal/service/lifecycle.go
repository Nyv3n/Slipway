package service

import (
	"context"
	"strings"
	"time"

	"publishermcp/internal/auth"
	"publishermcp/internal/domain"
)

// LifecycleStore changes visibility of versions and projects (implemented by storage/sqlite). Each
// method writes the change, its event and its audit entry in one transaction.
type LifecycleStore interface {
	ChangeVersionState(ctx context.Context, a domain.VersionAction) (domain.VersionRecord, *domain.Event, error)
	PurgeVersion(ctx context.Context, a domain.VersionAction) (domain.Event, error)
	UpdateProject(ctx context.Context, name, display, description string, now time.Time, audit domain.AuditEntry) (domain.Project, error)
	TrashProject(ctx context.Context, name, actor string, now time.Time) (domain.Project, error)
	RestoreProject(ctx context.Context, name string, tokenHash [32]byte, hint, actor string, now time.Time) (domain.Project, error)
	SetProjectToken(ctx context.Context, name string, tokenHash *[32]byte, hint, actor string, now time.Time) (domain.Project, error)
	ListTrash(ctx context.Context) (domain.Trash, error)
	ListAudit(ctx context.Context, beforeID int64, limit int) ([]domain.AuditEntry, error)
}

// Lifecycle implements yank, trash, restore and purge of versions and the admin project actions
// (US6).
type Lifecycle struct {
	store    LifecycleStore
	projects ProjectStore
	notifier Notifier
	now      func() time.Time
}

// NewLifecycle creates the service.
func NewLifecycle(store LifecycleStore, projects ProjectStore, notifier Notifier, now func() time.Time) *Lifecycle {
	if now == nil {
		now = time.Now
	}
	if notifier == nil {
		notifier = NopNotifier{}
	}
	return &Lifecycle{store: store, projects: projects, notifier: notifier, now: now}
}

func (s *Lifecycle) versionAction(ctx context.Context, p Principal, project, version, action string, anyState bool) (domain.VersionAction, error) {
	var (
		proj domain.Project
		err  error
	)
	if anyState {
		var ok bool
		proj, ok, err = s.projects.ProjectByName(ctx, project)
		if err == nil && !ok {
			err = domain.NotFound("Project " + project + " does not exist.")
		}
	} else {
		proj, err = lookupActiveProject(ctx, s.projects, project)
	}
	if err != nil {
		return domain.VersionAction{}, err
	}
	v, err := domain.ParseVersion(version)
	if err != nil {
		return domain.VersionAction{}, err
	}
	return domain.VersionAction{ProjectID: proj.ID, Project: proj.Name, Key: v.Key(), Action: action, Actor: p.Actor(),
		Now: s.now().UTC()}, nil
}

// ChangeVersion yanks, unyanks, trashes or restores a version of the caller's project (FR-082).
// A change to the current state is a no-op and returns the version unchanged.
func (s *Lifecycle) ChangeVersion(ctx context.Context, p Principal, project, version, action string) (domain.VersionRecord, error) {
	if err := p.RequireProjectWrite(project); err != nil {
		return domain.VersionRecord{}, err
	}
	a, err := s.versionAction(ctx, p, project, version, action, false)
	if err != nil {
		return domain.VersionRecord{}, err
	}
	rec, ev, err := s.store.ChangeVersionState(ctx, a)
	if err != nil {
		return rec, err
	}
	if ev != nil {
		s.notifier.Notify()
	}
	return rec, nil
}

// PurgeVersion deletes a version permanently at once (admin, FR-085).
func (s *Lifecycle) PurgeVersion(ctx context.Context, p Principal, project, version string) error {
	if err := p.RequireAdmin(); err != nil {
		return err
	}
	a, err := s.versionAction(ctx, p, project, version, domain.ActionPurge, true)
	if err != nil {
		return err
	}
	if _, err := s.store.PurgeVersion(ctx, a); err != nil {
		return err
	}
	s.notifier.Notify()
	return nil
}

// ProjectUpdate changes a project's display name and/or description (nil keeps the value).
type ProjectUpdate struct {
	DisplayName *string
	Description *string
}

// UpdateProject renames a project or changes its description (admin).
func (s *Lifecycle) UpdateProject(ctx context.Context, p Principal, name string, in ProjectUpdate) (domain.Project, error) {
	if err := p.RequireAdmin(); err != nil {
		return domain.Project{}, err
	}
	cur, err := lookupActiveProject(ctx, s.projects, name)
	if err != nil {
		return cur, err
	}
	display, desc := cur.DisplayName, cur.Description
	if in.DisplayName != nil {
		display = strings.TrimSpace(*in.DisplayName)
		if err := domain.ValidateDisplayName(display); err != nil {
			return cur, err
		}
	}
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
		if err := domain.ValidateDescription(desc); err != nil {
			return cur, err
		}
	}
	now := s.now().UTC()
	return s.store.UpdateProject(ctx, name, display, desc, now, domain.AuditEntry{At: now, Actor: p.Actor(),
		Action: "project.update", Target: name, Details: map[string]any{"display_name": display}})
}

// TrashProject moves a project to the trash and revokes its token (admin, FR-009a).
func (s *Lifecycle) TrashProject(ctx context.Context, p Principal, name string) (domain.Project, error) {
	if err := p.RequireAdmin(); err != nil {
		return domain.Project{}, err
	}
	proj, err := s.store.TrashProject(ctx, name, p.Actor(), s.now().UTC())
	if err == nil {
		s.notifier.Notify()
	}
	return proj, err
}

// TokenResult is a project with a newly issued token, shown once.
type TokenResult struct {
	Project domain.Project
	Token   string
}

// RestoreProject restores a trashed project with a new token (admin).
func (s *Lifecycle) RestoreProject(ctx context.Context, p Principal, name string) (TokenResult, error) {
	if err := p.RequireAdmin(); err != nil {
		return TokenResult{}, err
	}
	token, hash, err := auth.NewToken(auth.KindProject)
	if err != nil {
		return TokenResult{}, err
	}
	proj, err := s.store.RestoreProject(ctx, name, hash, auth.Hint(token), p.Actor(), s.now().UTC())
	if err != nil {
		return TokenResult{}, err
	}
	s.notifier.Notify()
	return TokenResult{Project: proj, Token: token}, nil
}

// RotateToken issues a new project token; the old one stops working immediately (admin, FR-007).
func (s *Lifecycle) RotateToken(ctx context.Context, p Principal, name string) (TokenResult, error) {
	if err := p.RequireAdmin(); err != nil {
		return TokenResult{}, err
	}
	token, hash, err := auth.NewToken(auth.KindProject)
	if err != nil {
		return TokenResult{}, err
	}
	proj, err := s.store.SetProjectToken(ctx, name, &hash, auth.Hint(token), p.Actor(), s.now().UTC())
	if err != nil {
		return TokenResult{}, err
	}
	return TokenResult{Project: proj, Token: token}, nil
}

// RevokeToken invalidates a project's token without issuing a new one (admin, FR-007).
func (s *Lifecycle) RevokeToken(ctx context.Context, p Principal, name string) (domain.Project, error) {
	if err := p.RequireAdmin(); err != nil {
		return domain.Project{}, err
	}
	return s.store.SetProjectToken(ctx, name, nil, "", p.Actor(), s.now().UTC())
}

// Trash lists trashed projects and versions (admin).
func (s *Lifecycle) Trash(ctx context.Context, p Principal) (domain.Trash, error) {
	if err := p.RequireAdmin(); err != nil {
		return domain.Trash{}, err
	}
	return s.store.ListTrash(ctx)
}

// AuditPage is one page of the audit log, newest first.
type AuditPage struct {
	Items      []domain.AuditEntry
	NextBefore int64
}

// Audit returns audit entries older than beforeID (0 = newest) (admin, FR-087).
func (s *Lifecycle) Audit(ctx context.Context, p Principal, beforeID int64, limit int) (AuditPage, error) {
	if err := p.RequireAdmin(); err != nil {
		return AuditPage{}, err
	}
	limit, err := pageLimit(limit)
	if err != nil {
		return AuditPage{}, err
	}
	items, err := s.store.ListAudit(ctx, beforeID, limit+1)
	if err != nil {
		return AuditPage{}, err
	}
	page := AuditPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		page.NextBefore = page.Items[limit-1].ID
	}
	return page, nil
}
