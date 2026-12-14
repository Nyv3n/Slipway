package rest

import (
	"encoding/json"
	"net/http"

	"slipway/internal/domain"
	"slipway/internal/rules"
	"slipway/internal/service"
)

// VersionCheckView is the result of POST /preview/version (and the validate_version tool).
type VersionCheckView struct {
	Valid      bool     `json:"valid"`
	Normalized string   `json:"normalized,omitempty"`
	Exists     bool     `json:"exists"`
	Suggestion string   `json:"suggestion,omitempty"`
	Problem    *Problem `json:"problem,omitempty"`
}

// VersionCheckViewOf converts a version check.
func VersionCheckViewOf(base string, c service.VersionCheck) VersionCheckView {
	v := VersionCheckView{Valid: c.Valid, Normalized: c.Normalized, Exists: c.Exists, Suggestion: c.Suggestion}
	if c.Problem != nil {
		p := ProblemFor(base, c.Problem)
		v.Problem = &p
	}
	return v
}

// ChangelogPreviewView is the rendered changelog of POST /preview/changelog.
type ChangelogPreviewView struct {
	Markdown string `json:"markdown"`
	Text     string `json:"text"`
}

func (a *API) registerRules() {
	a.HandleFunc("GET /api/v1/rules/{topic}", func(w http.ResponseWriter, r *http.Request) error {
		t, ok := rules.ByPath(r.PathValue("topic"))
		if !ok {
			return domain.NotFound("No rules document " + r.PathValue("topic") + ". Available: versioning, changelog-format, workflow.")
		}
		w.Header().Set("Cache-Control", "no-cache") // documents change only with the service version
		writeText(w, "text/markdown; charset=utf-8", t.Text)
		return nil
	})
}

func (a *API) registerPreview() {
	a.HandleFunc("POST /api/v1/preview/version", func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Project string `json:"project"`
			Version string `json:"version"`
		}
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		c, err := a.deps.Preview.Version(r.Context(), service.PrincipalFrom(r.Context()), in.Project, in.Version)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, VersionCheckViewOf(a.deps.PublicBaseURL, c))
		return nil
	})

	a.HandleFunc("POST /api/v1/preview/changelog", func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Changelog json.RawMessage `json:"changelog"`
		}
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		cl, err := domain.ParseChangelog(in.Changelog)
		if err != nil {
			return err
		}
		out, err := a.deps.Preview.Changelog(cl)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, ChangelogPreviewView{Markdown: out.Markdown, Text: out.Text})
		return nil
	})
}
