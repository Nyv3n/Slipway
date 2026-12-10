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
	store ReleasePolicyStore
	authz *Authorizer
	now   func() time.Time
}

// NewReleasePolicies creates the service. now may be nil (time.Now).
func NewReleasePolicies(store ReleasePolicyStore, authz *Authorizer, now func() time.Time) *ReleasePolicies {
	if now == nil {
		now = time.Now
	}
	return &ReleasePolicies{store: store, authz: authz, now: now}
}

// Get returns a project's policy; ok is false when the user has not configured one yet (readers).
func (s *ReleasePolicies) Get(ctx context.Context, pr Principal, project string) (domain.ReleasePolicy, bool, error) {
	p, err := s.authz.Active(ctx, pr, project, domain.ActRead)
	if err != nil {
		return domain.ReleasePolicy{}, false, err
	}
	return s.store.ReleasePolicy(ctx, p.ID)
}

// Set stores a project's policy (maintainers and their publish agents).
func (s *ReleasePolicies) Set(ctx context.Context, pr Principal, project string, pol domain.ReleasePolicy) (domain.ReleasePolicy, error) {
	p, err := s.authz.Active(ctx, pr, project, domain.ActConfigure)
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
