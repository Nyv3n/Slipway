package service

import (
	"context"
	"time"

	"publishermcp/internal/domain"
)

// SettingsStore persists layered settings (implemented by storage/sqlite).
type SettingsStore interface {
	Settings(ctx context.Context, scope string) (domain.SettingValues, error)
	ProjectSettings(ctx context.Context, projectID int64) (global, project domain.SettingValues, err error)
	ReplaceSettings(ctx context.Context, scope string, values domain.SettingValues, audit domain.AuditEntry) error
}

// Settings manages global settings and per-project overrides (FR-080). It is also the publish
// service's LimitResolver.
type Settings struct {
	store    SettingsStore
	projects ProjectStore
	defaults domain.Settings
	now      func() time.Time
}

// NewSettings creates the service; defaults are the built-in defaults with the configured
// max_file_size (PUBLISHER_MAX_FILE_SIZE) as the base value.
func NewSettings(store SettingsStore, projects ProjectStore, defaults domain.Settings, now func() time.Time) *Settings {
	if now == nil {
		now = time.Now
	}
	return &Settings{store: store, projects: projects, defaults: defaults, now: now}
}

// SettingsView shows the values set in one scope, the inherited values (defaults, or defaults plus
// global for a project) and the effective result.
type SettingsView struct {
	Scope     string
	Values    domain.SettingValues
	Inherited domain.SettingValues
	Effective domain.SettingValues
}

// lookupActiveProject returns an active project or a not-found error (callers checked access).
func lookupActiveProject(ctx context.Context, projects ProjectStore, name string) (domain.Project, error) {
	proj, ok, err := projects.ProjectByName(ctx, name)
	if err != nil {
		return proj, err
	}
	if !ok || proj.State != domain.ProjectActive {
		return proj, domain.NotFound("Project " + name + " does not exist.")
	}
	return proj, nil
}

func (s *Settings) scope(ctx context.Context, project string) (string, error) {
	if project == "" {
		return "global", nil
	}
	if _, err := lookupActiveProject(ctx, s.projects, project); err != nil {
		return "", err
	}
	return "project:" + project, nil
}

// Get returns the settings of the global scope (project "") or of a project (admin).
func (s *Settings) Get(ctx context.Context, p Principal, project string) (SettingsView, error) {
	if err := p.RequireAdmin(); err != nil {
		return SettingsView{}, err
	}
	scope, err := s.scope(ctx, project)
	if err != nil {
		return SettingsView{}, err
	}
	return s.view(ctx, scope)
}

func (s *Settings) view(ctx context.Context, scope string) (SettingsView, error) {
	global, err := s.store.Settings(ctx, "global")
	if err != nil {
		return SettingsView{}, err
	}
	v := SettingsView{Scope: scope, Values: global, Inherited: s.defaults.Values(), Effective: s.defaults.With(global, nil).Values()}
	if scope != "global" {
		proj, err := s.store.Settings(ctx, scope)
		if err != nil {
			return SettingsView{}, err
		}
		v.Values, v.Inherited, v.Effective = proj, v.Effective, s.defaults.With(global, proj).Values()
	}
	return v, nil
}

// Put replaces the values of a scope (admin); keys left out fall back to the inherited value.
func (s *Settings) Put(ctx context.Context, p Principal, project string, values domain.SettingValues) (SettingsView, error) {
	if err := p.RequireAdmin(); err != nil {
		return SettingsView{}, err
	}
	scope, err := s.scope(ctx, project)
	if err != nil {
		return SettingsView{}, err
	}
	norm, err := domain.NormalizeSettings(values)
	if err != nil {
		return SettingsView{}, err
	}
	details := make(map[string]any, len(norm))
	for k, v := range norm {
		details[k] = v
	}
	if err := s.store.ReplaceSettings(ctx, scope, norm, domain.AuditEntry{At: s.now(), Actor: p.Actor(),
		Action: "setting.update", Target: scope, Details: details}); err != nil {
		return SettingsView{}, err
	}
	return s.view(ctx, scope)
}

// Clear removes all overrides of a project (admin).
func (s *Settings) Clear(ctx context.Context, p Principal, project string) (SettingsView, error) {
	if project == "" {
		return SettingsView{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleSetting, "project", "",
			"Global settings cannot be deleted; set them with PUT /settings.")
	}
	return s.Put(ctx, p, project, nil)
}

// MaxFileSize implements LimitResolver: project ?? global ?? configured default.
func (s *Settings) MaxFileSize(ctx context.Context, projectID int64) (int64, error) {
	global, proj, err := s.store.ProjectSettings(ctx, projectID)
	if err != nil {
		return 0, err
	}
	return s.defaults.With(global, proj).MaxFileSize, nil
}
