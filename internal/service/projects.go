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

// Handshake registers a new project (FR-001..FR-003); an existing name is rejected. A signed-in
// person or their agent becomes its maintainer and gets no token (FR-106, FR-108); other callers of
// the single-user version receive a project token once.
func (s *Projects) Handshake(ctx context.Context, p Principal, in HandshakeInput) (HandshakeResult, error) {
	switch {
	case p.AccountID != 0 && !p.Subject().CanCreateProject():
		return HandshakeResult{}, domain.Forbidden("Registering a project needs an agent with 'publish' scope.")
	case p.Kind == DeployPrincipal:
		return HandshakeResult{}, domain.Forbidden("Deploy tokens cannot register projects; a signed-in person or their agent does.")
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
	if p.AccountID != 0 {
		proj, err := s.store.CreateProject(ctx, domain.Project{
			Name: in.Name, DisplayName: in.DisplayName, Description: in.Description, CreatedAt: now, UpdatedAt: now,
		}, [32]byte{}, p.AccountID, domain.AuditEntry{At: now, Actor: p.Actor(), Action: "project.create", Target: in.Name,
			Details: map[string]any{"display_name": in.DisplayName}})
		if err != nil {
			return HandshakeResult{}, err
		}
		return HandshakeResult{Project: proj, NextSteps: "Registered; " + p.Login + " is its maintainer. No token is needed: " +
			"pass project=\"" + proj.Name + "\" to the tools. Servers and CI use deploy tokens, which a maintainer creates on " +
			"the project page. Next, run the release setup: call release_policy with this project and follow it."}, nil
	}
	token, hash, err := auth.NewToken(auth.KindProject)
	if err != nil {
		return HandshakeResult{}, err
	}
	actor := domain.ProjectActor(in.Name)
	proj, err := s.store.CreateProject(ctx, domain.Project{
		Name: in.Name, DisplayName: in.DisplayName, Description: in.Description,
		TokenHint: auth.Hint(token), CreatedAt: now, UpdatedAt: now,
	}, hash, 0, domain.AuditEntry{At: now, Actor: actor, Action: "project.create", Target: in.Name,
		Details: map[string]any{"display_name": in.DisplayName}})
	if err != nil {
		return HandshakeResult{}, err
	}
	return HandshakeResult{
		Project:               proj,
		Token:                 token,
		CredentialFile:        CredentialFile,
		CredentialFileContent: credentialFileContent(proj.Name, token),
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
