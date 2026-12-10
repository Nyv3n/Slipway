package service

import (
	"context"
	"strings"
	"time"

	"publishermcp/internal/domain"
)

// LifecycleStore changes visibility of versions and projects (implemented by storage/sqlite). Each
// method writes the change, its event and its audit entry in one transaction.
type LifecycleStore interface {
	ChangeVersionState(ctx context.Context, a domain.VersionAction) (domain.VersionRecord, *domain.Event, error)
	PurgeVersion(ctx context.Context, a domain.VersionAction) (domain.Event, error)
	UpdateProject(ctx context.Context, name, display, description string, now time.Time, audit domain.AuditEntry) (domain.Project, error)
	TrashProject(ctx context.Context, name, actor string, now time.Time) (domain.Project, error)
	RestoreProject(ctx context.Context, name, actor string, now time.Time) (domain.Project, error)
	ListTrash(ctx context.Context) (domain.Trash, error)
	ListAudit(ctx context.Context, beforeID int64, limit int) ([]domain.AuditEntry, error)
	ListProjectAudit(ctx context.Context, projectID, beforeID int64, limit int) ([]domain.AuditEntry, error)
}

// Lifecycle implements yank, trash, restore and purge of versions and the admin project actions
// (US6).
type Lifecycle struct {
	store    LifecycleStore
	authz    *Authorizer
	notifier Notifier
	now      func() time.Time
}

// NewLifecycle creates the service.
func NewLifecycle(store LifecycleStore, authz *Authorizer, notifier Notifier, now func() time.Time) *Lifecycle {
	if now == nil {
		now = time.Now
	}
	if notifier == nil {
		notifier = NopNotifier{}
	}
	return &Lifecycle{store: store, authz: authz, notifier: notifier, now: now}
}

// versionAction checks p may do act on the project (purge: also a trashed one) and builds the action.
func (s *Lifecycle) versionAction(ctx context.Context, p Principal, project, version, action string, act domain.Action) (domain.VersionAction, error) {
	var (
		proj domain.Project
		err  error
	)
	if act == domain.ActAdmin {
		proj, err = s.authz.Project(ctx, p, project, act)
	} else {
		proj, err = s.authz.Active(ctx, p, project, act)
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

// ChangeVersion yanks, unyanks, trashes or restores a version (publishers of the project, FR-082).
// A change to the current state is a no-op and returns the version unchanged.
func (s *Lifecycle) ChangeVersion(ctx context.Context, p Principal, project, version, action string) (domain.VersionRecord, error) {
	a, err := s.versionAction(ctx, p, project, version, action, domain.ActPublish)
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
	a, err := s.versionAction(ctx, p, project, version, domain.ActionPurge, domain.ActAdmin)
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
	cur, err := s.authz.Active(ctx, p, name, domain.ActAdmin)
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

// TrashProject moves a project to the trash (admin, FR-009a).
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

// RestoreProject restores a trashed project (admin). Its members and deploy tokens are kept.
func (s *Lifecycle) RestoreProject(ctx context.Context, p Principal, name string) (domain.Project, error) {
	if err := p.RequireAdmin(); err != nil {
		return domain.Project{}, err
	}
	proj, err := s.store.RestoreProject(ctx, name, p.Actor(), s.now().UTC())
	if err != nil {
		return proj, err
	}
	s.notifier.Notify()
	return proj, nil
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
	return auditPage(items, limit, err)
}

// ProjectAudit returns the audit entries of one project older than beforeID (0 = newest), for
// everyone who may read the project (FR-105).
func (s *Lifecycle) ProjectAudit(ctx context.Context, p Principal, project string, beforeID int64, limit int) (AuditPage, error) {
	proj, err := s.authz.Project(ctx, p, project, domain.ActRead)
	if err != nil {
		return AuditPage{}, err
	}
	limit, err = pageLimit(limit)
	if err != nil {
		return AuditPage{}, err
	}
	items, err := s.store.ListProjectAudit(ctx, proj.ID, beforeID, limit+1)
	return auditPage(items, limit, err)
}

// auditPage cuts a list fetched with limit+1 rows into a page and the next cursor.
func auditPage(items []domain.AuditEntry, limit int, err error) (AuditPage, error) {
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
