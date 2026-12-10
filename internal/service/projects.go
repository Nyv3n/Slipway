package service

import (
	"context"
	"strings"
	"time"

	"publishermcp/internal/domain"
)

// Projects implements project registration.
type Projects struct {
	store ProjectStore
	now   func() time.Time
}

// NewProjects creates the project service. now may be nil (time.Now).
func NewProjects(store ProjectStore, now func() time.Time) *Projects {
	if now == nil {
		now = time.Now
	}
	return &Projects{store: store, now: now}
}

// HandshakeInput registers a project.
type HandshakeInput struct {
	Name        string
	DisplayName string // optional, defaults to Name
	Description string // optional
}

// HandshakeResult is the registered project and what the agent does next.
type HandshakeResult struct {
	Project   domain.Project
	NextSteps string
}

// Handshake registers a new project (FR-001..FR-003); an existing name is rejected. The signed-in
// person, or the person behind the agent, becomes its maintainer (FR-106).
func (s *Projects) Handshake(ctx context.Context, p Principal, in HandshakeInput) (HandshakeResult, error) {
	switch {
	case p.Kind == Anonymous:
		return HandshakeResult{}, errSignIn
	case p.AccountID == 0:
		return HandshakeResult{}, domain.Forbidden("Projects are registered by a signed-in person or their agent, who becomes the maintainer.")
	case !p.Subject().CanCreateProject():
		return HandshakeResult{}, domain.Forbidden("Registering a project needs an agent with 'publish' scope.")
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := domain.ValidateProjectName(in.Name); err != nil {
		return HandshakeResult{}, err
	}
	if in.DisplayName = strings.TrimSpace(in.DisplayName); in.DisplayName == "" {
		in.DisplayName = in.Name
	}
	if err := domain.ValidateDisplayName(in.DisplayName); err != nil {
		return HandshakeResult{}, err
	}
	in.Description = strings.TrimSpace(in.Description)
	if err := domain.ValidateDescription(in.Description); err != nil {
		return HandshakeResult{}, err
	}

	now := s.now().UTC()
	proj, err := s.store.CreateProject(ctx, domain.Project{
		Name: in.Name, DisplayName: in.DisplayName, Description: in.Description, CreatedAt: now, UpdatedAt: now,
	}, p.AccountID, domain.AuditEntry{At: now, Actor: p.Actor(), Action: "project.create", Target: in.Name,
		Details: map[string]any{"display_name": in.DisplayName}})
	if err != nil {
		return HandshakeResult{}, err
	}
	return HandshakeResult{Project: proj, NextSteps: "Registered; " + p.Login + " is its maintainer. No token is needed: " +
		"pass project=\"" + proj.Name + "\" to the tools. Servers and CI use deploy tokens, which a maintainer creates on " +
		"the project page. Next, run the release setup: call release_policy with this project and follow it."}, nil
}
