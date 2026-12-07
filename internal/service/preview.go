package service

import (
	"context"
	"errors"

	"publishermcp/internal/domain"
)

// Preview implements the side-effect-free validation endpoints used before publishing.
type Preview struct {
	projects ProjectStore
	versions VersionStore
}

// NewPreview creates the preview service.
func NewPreview(projects ProjectStore, versions VersionStore) *Preview {
	return &Preview{projects: projects, versions: versions}
}

// VersionCheck is the result of validating a version string.
type VersionCheck struct {
	Valid      bool
	Normalized string // canonical form (build metadata kept), when valid
	Exists     bool   // already published in the given project
	Suggestion string // corrected value if invalid, next free version if it exists
	Problem    *domain.Error
}

// Version validates a version and, if project is given, whether it is still free there.
func (s *Preview) Version(ctx context.Context, project, version string) (VersionCheck, error) {
	v, err := domain.CheckVersion(version)
	if err != nil {
		var de *domain.Error
		if !errors.As(err, &de) {
			return VersionCheck{}, err
		}
		return VersionCheck{Suggestion: de.Suggestion, Problem: de}, nil
	}
	res := VersionCheck{Valid: true, Normalized: v.String()}
	if project == "" {
		return res, nil
	}
	proj, ok, err := s.projects.ProjectByName(ctx, project)
	if err != nil {
		return res, err
	}
	if !ok || proj.State != domain.ProjectActive {
		return res, domain.NotFound("Project " + project + " does not exist.")
	}
	existing, exists, err := s.versions.GetVersion(ctx, proj.ID, v.Key())
	if err != nil {
		return res, err
	}
	if exists {
		res.Exists = true
		res.Suggestion = suggestFree(ctx, s.versions, proj.ID, v)
		res.Problem = &domain.Error{Code: domain.ProblemVersionExists, Rule: domain.RuleVersionUnique, Field: "version",
			Value: version, Suggestion: res.Suggestion,
			Detail: "Version " + existing.Version.String() + " is already published in " + project + "."}
	}
	return res, nil
}

// Changelog renders a validated changelog exactly as a publish would.
func (s *Preview) Changelog(c domain.Changelog) (domain.Rendered, error) {
	return c.Render()
}
