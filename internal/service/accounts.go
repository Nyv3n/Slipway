package service

import (
	"context"
	"time"

	"slipway/internal/domain"
)

// AccountStore reads what Slipway adds to the kit's accounts: project roles and orphaned projects.
// Sign-in, sessions and the allow-list belong to the kit.
type AccountStore interface {
	OrphanedProjects(ctx context.Context) ([]domain.ProjectRef, error)
	AccountRoles(ctx context.Context, accountID int64) (map[string]domain.Role, error)
}

// Accounts answers Slipway's questions about people.
type Accounts struct {
	store AccountStore
}

// NewAccounts creates the accounts service.
func NewAccounts(store AccountStore) *Accounts { return &Accounts{store: store} }

// Roles returns the project roles of an account (project name → role).
func (s *Accounts) Roles(ctx context.Context, accountID int64) (map[string]domain.Role, error) {
	return s.store.AccountRoles(ctx, accountID)
}

// Orphaned returns projects without an active maintainer (admins).
func (s *Accounts) Orphaned(ctx context.Context, p Principal) ([]domain.ProjectRef, error) {
	if err := p.RequireAdmin(); err != nil {
		return nil, err
	}
	return s.store.OrphanedProjects(ctx)
}

// nowFunc defaults a nil clock to time.Now.
func nowFunc(now func() time.Time) func() time.Time {
	if now == nil {
		return time.Now
	}
	return now
}
