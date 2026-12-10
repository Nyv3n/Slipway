package rest

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

// ProjectTokenView is a project with a newly issued token (shown once).
type ProjectTokenView struct {
	Project ProjectView `json:"project"`
	Token   string      `json:"token"`
}

// ProjectPatchInput is the body of PATCH /projects/{project}.
type ProjectPatchInput struct {
	DisplayName *string `json:"display_name"`
	Description *string `json:"description"`
	// Visibility is set by maintainers (FR-105); the other fields by admins.
	Visibility *string `json:"visibility"`
}

// TrashedVersionView is a version in the trash.
type TrashedVersionView struct {
	Project    string    `json:"project"`
	Version    string    `json:"version"`
	PriorState string    `json:"prior_state"`
	TrashedAt  time.Time `json:"trashed_at"`
	PurgeAt    time.Time `json:"purge_at"`
}

// TrashView lists trashed projects and versions.
type TrashView struct {
	Projects []ProjectView        `json:"projects"`
	Versions []TrashedVersionView `json:"versions"`
}

// TrashViewOf converts the trash.
func TrashViewOf(t domain.Trash) TrashView {
	v := TrashView{Projects: make([]ProjectView, len(t.Projects)), Versions: make([]TrashedVersionView, len(t.Versions))}
	for i, p := range t.Projects {
		v.Projects[i] = ProjectViewOfProject(p)
	}
	for i, tv := range t.Versions {
		v.Versions[i] = TrashedVersionView(tv)
	}
	return v
}

// AuditView is an audit log entry.
type AuditView struct {
	ID      int64          `json:"id"`
	At      time.Time      `json:"at"`
	Actor   string         `json:"actor"`
	Action  string         `json:"action"`
	Target  string         `json:"target"`
	Details map[string]any `json:"details"`
}

func (a *API) registerLifecycle() {
	svc := a.deps.Lifecycle
	versionAction := func(action string) func(http.ResponseWriter, *http.Request) error {
		return func(w http.ResponseWriter, r *http.Request) error {
			rec, err := svc.ChangeVersion(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), r.PathValue("version"), action)
			if err != nil {
				return err
			}
			WriteJSON(w, http.StatusOK, VersionViewOf(rec, true))
			return nil
		}
	}
	a.HandleFunc("POST /api/v1/projects/{project}/versions/{version}/yank", versionAction(domain.ActionYank))
	a.HandleFunc("POST /api/v1/projects/{project}/versions/{version}/unyank", versionAction(domain.ActionUnyank))
	a.HandleFunc("POST /api/v1/projects/{project}/versions/{version}/restore", versionAction(domain.ActionRestore))
	trash := versionAction(domain.ActionTrash)
	a.HandleFunc("DELETE /api/v1/projects/{project}/versions/{version}", func(w http.ResponseWriter, r *http.Request) error {
		if r.URL.Query().Get("purge") != "true" {
			return trash(w, r)
		}
		if err := svc.PurgeVersion(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), r.PathValue("version")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})

	a.HandleFunc("PATCH /api/v1/projects/{project}", func(w http.ResponseWriter, r *http.Request) error {
		var in ProjectPatchInput
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		p := service.PrincipalFrom(r.Context())
		var (
			proj domain.Project
			err  error
		)
		if in.DisplayName != nil || in.Description != nil || in.Visibility == nil {
			if err := p.RequireAdmin(); err != nil {
				return err
			}
			if proj, err = svc.UpdateProject(r.Context(), p, r.PathValue("project"),
				service.ProjectUpdate{DisplayName: in.DisplayName, Description: in.Description}); err != nil {
				return err
			}
		}
		if in.Visibility != nil {
			if a.deps.Access == nil {
				return domain.Invalid(domain.ProblemInvalidInput, domain.RuleAccess, "visibility", *in.Visibility, "Visibility needs sign-in to be configured.")
			}
			if proj, err = a.deps.Access.SetVisibility(r.Context(), p, r.PathValue("project"), domain.Visibility(*in.Visibility)); err != nil {
				return err
			}
		}
		WriteJSON(w, http.StatusOK, ProjectViewOfProject(proj))
		return nil
	})
	a.HandleFunc("DELETE /api/v1/projects/{project}", func(w http.ResponseWriter, r *http.Request) error {
		p, err := svc.TrashProject(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"))
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, ProjectViewOfProject(p))
		return nil
	})
	tokenResponse := func(w http.ResponseWriter, res service.TokenResult) {
		w.Header().Set("Cache-Control", "no-store") // carries a secret
		WriteJSON(w, http.StatusOK, ProjectTokenView{Project: ProjectViewOfProject(res.Project), Token: res.Token})
	}
	a.HandleFunc("POST /api/v1/projects/{project}/restore", func(w http.ResponseWriter, r *http.Request) error {
		res, err := svc.RestoreProject(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"))
		if err != nil {
			return err
		}
		tokenResponse(w, res)
		return nil
	})
	a.HandleFunc("POST /api/v1/projects/{project}/token", func(w http.ResponseWriter, r *http.Request) error {
		res, err := svc.RotateToken(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"))
		if err != nil {
			return err
		}
		tokenResponse(w, res)
		return nil
	})
	a.HandleFunc("DELETE /api/v1/projects/{project}/token", func(w http.ResponseWriter, r *http.Request) error {
		p, err := svc.RevokeToken(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"))
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, ProjectViewOfProject(p))
		return nil
	})

	a.HandleFunc("GET /api/v1/trash", func(w http.ResponseWriter, r *http.Request) error {
		t, err := svc.Trash(r.Context(), service.PrincipalFrom(r.Context()))
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-cache")
		WriteJSON(w, http.StatusOK, TrashViewOf(t))
		return nil
	})
	a.HandleFunc("GET /api/v1/audit", func(w http.ResponseWriter, r *http.Request) error {
		before, err := queryInt(r, "cursor", 0)
		if err != nil {
			return err
		}
		limit, err := queryInt(r, "limit", 0)
		if err != nil {
			return err
		}
		page, err := svc.Audit(r.Context(), service.PrincipalFrom(r.Context()), int64(before), limit)
		if err != nil {
			return err
		}
		out := ListView[AuditView]{Items: make([]AuditView, len(page.Items))}
		for i, e := range page.Items {
			out.Items[i] = AuditView{ID: e.ID, At: e.At, Actor: e.Actor, Action: e.Action, Target: e.Target, Details: e.Details}
			if out.Items[i].Details == nil {
				out.Items[i].Details = map[string]any{}
			}
		}
		if page.NextBefore > 0 {
			c := strconv.FormatInt(page.NextBefore, 10)
			out.NextCursor = &c
		}
		w.Header().Set("Cache-Control", "no-cache")
		WriteJSON(w, http.StatusOK, out)
		return nil
	})
}

// SettingsView shows a scope's own values, what it inherits and the effective result.
type SettingsView struct {
	Scope     string            `json:"scope"`
	Values    map[string]string `json:"values"`
	Inherited map[string]string `json:"inherited"`
	Effective map[string]string `json:"effective"`
}

// SettingsViewOf converts a settings view.
func SettingsViewOf(v service.SettingsView) SettingsView {
	nonNil := func(m domain.SettingValues) map[string]string {
		if m == nil {
			return map[string]string{}
		}
		return m
	}
	return SettingsView{Scope: v.Scope, Values: nonNil(v.Values), Inherited: nonNil(v.Inherited), Effective: nonNil(v.Effective)}
}

// SettingsInput is the body of PUT /settings and PUT /projects/{project}/settings: the complete set
// of values of the scope. Values may be JSON strings, numbers or booleans.
type SettingsInput struct {
	Values map[string]json.RawMessage `json:"values"`
}

func (in SettingsInput) toDomain() domain.SettingValues {
	out := make(domain.SettingValues, len(in.Values))
	for k, raw := range in.Values {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			s = string(raw) // number or boolean literal
		}
		out[k] = s
	}
	return out
}

func (a *API) registerSettings() {
	svc := a.deps.Settings
	get := func(project string) func(http.ResponseWriter, *http.Request) error {
		return func(w http.ResponseWriter, r *http.Request) error {
			name := project
			if name == "" {
				name = r.PathValue("project")
			}
			v, err := svc.Get(r.Context(), service.PrincipalFrom(r.Context()), name)
			if err != nil {
				return err
			}
			WriteJSON(w, http.StatusOK, SettingsViewOf(v))
			return nil
		}
	}
	put := func(w http.ResponseWriter, r *http.Request) error {
		if err := service.PrincipalFrom(r.Context()).RequireAdmin(); err != nil {
			return err
		}
		var in SettingsInput
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		v, err := svc.Put(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), in.toDomain())
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, SettingsViewOf(v))
		return nil
	}
	a.HandleFunc("GET /api/v1/settings", get(""))
	a.HandleFunc("PUT /api/v1/settings", put)
	a.HandleFunc("GET /api/v1/projects/{project}/settings", get(""))
	a.HandleFunc("PUT /api/v1/projects/{project}/settings", put)
	a.HandleFunc("DELETE /api/v1/projects/{project}/settings", func(w http.ResponseWriter, r *http.Request) error {
		v, err := svc.Clear(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"))
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, SettingsViewOf(v))
		return nil
	})
}
