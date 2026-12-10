package service

import (
	"context"
	"strings"
	"time"

	"publishermcp/internal/domain"
)

// TriggerPrepare validates a catalog change against the catalog and returns the final trigger and
// its audit entry; the store calls it inside its write transaction.
type TriggerPrepare = func(catalog []domain.ReleaseTrigger) (domain.ReleaseTrigger, domain.AuditEntry, error)

// ReleaseTriggerStore persists the trigger catalog (implemented by storage/sqlite).
type ReleaseTriggerStore interface {
	ReleaseTriggers(ctx context.Context) ([]domain.ReleaseTrigger, error)
	AddReleaseTrigger(ctx context.Context, prepare TriggerPrepare) (domain.ReleaseTrigger, error)
	UpdateReleaseTrigger(ctx context.Context, name string, prepare TriggerPrepare) (bool, error)
	DeleteReleaseTrigger(ctx context.Context, name string, audit domain.AuditEntry) (bool, []string, error)
}

// ReleaseTriggers manages the shared release trigger catalog (FR-098, FR-099).
type ReleaseTriggers struct {
	store ReleaseTriggerStore
	now   func() time.Time
}

// NewReleaseTriggers creates the service. now may be nil (time.Now).
func NewReleaseTriggers(store ReleaseTriggerStore, now func() time.Time) *ReleaseTriggers {
	if now == nil {
		now = time.Now
	}
	return &ReleaseTriggers{store: store, now: now}
}

// List returns the catalog (anyone signed in).
func (s *ReleaseTriggers) List(ctx context.Context, p Principal) ([]domain.ReleaseTrigger, error) {
	if err := p.RequireSignedIn(); err != nil {
		return nil, err
	}
	return s.store.ReleaseTriggers(ctx)
}

// Add stores a custom trigger. People, agents with 'publish' scope and admins may add triggers; the
// MCP tool makes agents confirm with the user first.
func (s *ReleaseTriggers) Add(ctx context.Context, p Principal, name, description string) (domain.ReleaseTrigger, error) {
	if err := p.RequireSignedIn(); err != nil {
		return domain.ReleaseTrigger{}, err
	}
	if !p.Subject().CanCreateProject() {
		return domain.ReleaseTrigger{}, domain.Forbidden("Adding a release trigger needs a signed-in person or an agent with 'publish' scope.")
	}
	now := s.now().UTC()
	return s.store.AddReleaseTrigger(ctx, func(catalog []domain.ReleaseTrigger) (domain.ReleaseTrigger, domain.AuditEntry, error) {
		t := domain.ReleaseTrigger{Name: domain.NormalizeTriggerName(name), Description: description, CreatedAt: now, CreatedBy: p.Actor()}
		names := make([]string, len(catalog))
		for i, c := range catalog {
			names[i] = c.Name
		}
		if err := domain.ValidateTriggerName(t.Name, names); err != nil {
			return t, domain.AuditEntry{}, err
		}
		if err := domain.ValidateTriggerDescription(&t.Description, catalog); err != nil {
			return t, domain.AuditEntry{}, err
		}
		return t, domain.AuditEntry{At: now, Actor: t.CreatedBy, Action: "release_trigger.add", Target: "release_trigger:" + t.Name,
			Details: map[string]any{"description": t.Description}}, nil
	})
}

// UpdateDescription changes a custom trigger's description (admin).
func (s *ReleaseTriggers) UpdateDescription(ctx context.Context, p Principal, name, description string) error {
	if err := p.RequireAdmin(); err != nil {
		return err
	}
	name = domain.NormalizeTriggerName(name)
	if domain.IsBuiltinTrigger(name) {
		return domain.Invalid(domain.ProblemInvalidInput, domain.RuleReleaseTrigger, "name", name, "Built-in triggers cannot be changed.")
	}
	now := s.now().UTC()
	found, err := s.store.UpdateReleaseTrigger(ctx, name, func(others []domain.ReleaseTrigger) (domain.ReleaseTrigger, domain.AuditEntry, error) {
		t := domain.ReleaseTrigger{Name: name, Description: description, UpdatedAt: now, UpdatedBy: p.Actor()}
		if err := domain.ValidateTriggerDescription(&t.Description, others); err != nil {
			return t, domain.AuditEntry{}, err
		}
		return t, domain.AuditEntry{At: now, Actor: t.UpdatedBy, Action: "release_trigger.update", Target: "release_trigger:" + name,
			Details: map[string]any{"description": t.Description}}, nil
	})
	if err == nil && !found {
		err = domain.NotFound("Release trigger '" + name + "' does not exist.")
	}
	return err
}

// Delete removes a custom trigger no project uses (admin).
func (s *ReleaseTriggers) Delete(ctx context.Context, p Principal, name string) error {
	if err := p.RequireAdmin(); err != nil {
		return err
	}
	name = domain.NormalizeTriggerName(name)
	if domain.IsBuiltinTrigger(name) {
		return domain.Invalid(domain.ProblemInvalidInput, domain.RuleReleaseTrigger, "name", name, "Built-in triggers cannot be deleted.")
	}
	found, usedBy, err := s.store.DeleteReleaseTrigger(ctx, name, domain.AuditEntry{At: s.now().UTC(), Actor: p.Actor(),
		Action: "release_trigger.delete", Target: "release_trigger:" + name})
	switch {
	case err != nil:
		return err
	case !found:
		return domain.NotFound("Release trigger '" + name + "' does not exist.")
	case len(usedBy) > 0:
		return domain.Conflict(domain.ProblemConflict, "Release trigger '"+name+"' is used by "+strings.Join(usedBy, ", ")+
			"; change their release policies first.")
	}
	return nil
}
