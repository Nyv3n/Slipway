package service

import (
	"context"
	"strings"
	"time"

	"publishermcp/internal/auth"
	"publishermcp/internal/domain"
)

// Credential file conventions (FR-003).
const (
	CredentialFile = ".publisher/credentials"
	GitignoreLine  = ".publisher/"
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

// HandshakeResult is returned exactly once; the token is not stored in plain text anywhere.
type HandshakeResult struct {
	Project               domain.Project
	Token                 string
	CredentialFile        string
	CredentialFileContent string
	GitignoreLine         string
	NextSteps             string
}

// Handshake registers a new project and issues its token (FR-001..FR-003). Any caller may register
// (FR-002); an existing name is rejected.
func (s *Projects) Handshake(ctx context.Context, in HandshakeInput) (HandshakeResult, error) {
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

	token, hash, err := auth.NewToken(auth.KindProject)
	if err != nil {
		return HandshakeResult{}, err
	}
	now := s.now().UTC()
	actor := domain.ProjectActor(in.Name)
	p, err := s.store.CreateProject(ctx, domain.Project{
		Name: in.Name, DisplayName: in.DisplayName, Description: in.Description,
		TokenHint: auth.Hint(token), CreatedAt: now, UpdatedAt: now,
	}, hash, 0, domain.AuditEntry{At: now, Actor: actor, Action: "project.create", Target: in.Name,
		Details: map[string]any{"display_name": in.DisplayName}})
	if err != nil {
		return HandshakeResult{}, err
	}
	return HandshakeResult{
		Project:               p,
		Token:                 token,
		CredentialFile:        CredentialFile,
		CredentialFileContent: credentialFileContent(p.Name, token),
		GitignoreLine:         GitignoreLine,
		NextSteps: "1. Write the credential file content to " + CredentialFile + " in the project root (create the " +
			".publisher folder). 2. Add the line `" + GitignoreLine + "` to .gitignore so the token is never committed. " +
			"3. Pass the token as project_token on every write call. The token is shown only now; if it is lost, " +
			"the admin can rotate it. 4. Run the release setup now: call release_policy and follow it (it asks the user " +
			"once how and when this project is released).",
	}, nil
}

func credentialFileContent(project, token string) string {
	return "# PublisherMCP credential for project " + project + ". Never commit this file.\n" +
		"PUBLISHER_PROJECT=" + project + "\n" +
		"PUBLISHER_TOKEN=" + token + "\n"
}
