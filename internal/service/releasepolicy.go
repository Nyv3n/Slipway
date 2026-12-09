package service

import (
	"context"
	"time"

	"publishermcp/internal/domain"
)

// ReleasePolicyStore persists release policies (implemented by storage/sqlite).
type ReleasePolicyStore interface {
	ReleasePolicy(ctx context.Context, projectID int64) (domain.ReleasePolicy, bool, error)
	SetReleasePolicy(ctx context.Context, projectID int64, p domain.ReleasePolicy, audit domain.AuditEntry) error
}

// ReleasePolicies reads and sets projects' release policies (FR-094).
type ReleasePolicies struct {
	store    ReleasePolicyStore
	projects ProjectStore
	now      func() time.Time
}

// NewReleasePolicies creates the service. now may be nil (time.Now).
func NewReleasePolicies(store ReleasePolicyStore, projects ProjectStore, now func() time.Time) *ReleasePolicies {
	if now == nil {
		now = time.Now
	}
	return &ReleasePolicies{store: store, projects: projects, now: now}
}

// Get returns a project's policy; ok is false when the user has not configured one yet (public).
func (s *ReleasePolicies) Get(ctx context.Context, project string) (domain.ReleasePolicy, bool, error) {
	p, err := lookupActiveProject(ctx, s.projects, project)
	if err != nil {
		return domain.ReleasePolicy{}, false, err
	}
	return s.store.ReleasePolicy(ctx, p.ID)
}

// Set stores a project's policy (the project's token or the admin).
func (s *ReleasePolicies) Set(ctx context.Context, pr Principal, project string, pol domain.ReleasePolicy) (domain.ReleasePolicy, error) {
	if err := pr.RequireProjectWrite(project); err != nil {
		return pol, err
	}
	p, err := lookupActiveProject(ctx, s.projects, project)
	if err != nil {
		return pol, err
	}
	if err := domain.ValidateReleasePolicy(&pol); err != nil {
		return pol, err
	}
	pol.UpdatedAt, pol.UpdatedBy = s.now().UTC(), pr.Actor()
	audit := domain.AuditEntry{At: pol.UpdatedAt, Actor: pol.UpdatedBy, Action: "project.release_policy", Target: "project:" + project,
		Details: map[string]any{"trigger": pol.Trigger, "channel": pol.Channel, "review": pol.Review, "versioning": pol.Versioning}}
	return pol, s.store.SetReleasePolicy(ctx, p.ID, pol, audit)
}
