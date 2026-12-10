package rest

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

// GuideView is the merged changelog guide (GET /guide, changelog_guide tool).
type GuideView struct {
	Project    string `json:"project,omitempty"`
	Text       string `json:"text"`
	GlobalRev  int    `json:"global_rev"`
	ProjectRev *int   `json:"project_rev,omitempty"` // set when Project is
	// GlobalRules and ProjectRules are the raw head texts of the editable layers.
	GlobalRules  string  `json:"global_rules"`
	ProjectRules *string `json:"project_rules,omitempty"`
	// Checkpoints are the project's recorded source commits, newest first (FR-058); present (possibly
	// empty) whenever Project is set.
	Checkpoints *[]CheckpointView `json:"checkpoints,omitempty"`
}

// CheckpointView is a published version's source commit.
type CheckpointView struct {
	Version     string    `json:"version"`
	Commit      string    `json:"commit"`
	Dirty       bool      `json:"dirty"`
	PublishedAt time.Time `json:"published_at"`
}

// GuideViewOf converts a merged guide.
func GuideViewOf(g service.MergedGuide) GuideView {
	v := GuideView{Project: g.Project, Text: g.Text, GlobalRev: g.GlobalRev, GlobalRules: g.GlobalText}
	if g.Project != "" {
		rev, text := g.ProjectRev, g.ProjectText
		v.ProjectRev, v.ProjectRules = &rev, &text
		cps := make([]CheckpointView, len(g.Checkpoints))
		for i, c := range g.Checkpoints {
			cps[i] = CheckpointView{Version: c.Version, Commit: c.Source.Commit, Dirty: c.Source.Dirty, PublishedAt: c.PublishedAt}
		}
		v.Checkpoints = &cps
	}
	return v
}

// GuideRevisionView is one guide revision. Text is omitted in lists; Diff only on request.
type GuideRevisionView struct {
	Scope     string    `json:"scope"`
	Rev       int       `json:"rev"`
	Author    string    `json:"author"`
	Note      string    `json:"note,omitempty"`
	BaseRev   int       `json:"base_rev"`
	CreatedAt time.Time `json:"created_at"`
	Text      *string   `json:"text,omitempty"`
	DiffFrom  *int      `json:"diff_from,omitempty"`
	Diff      *string   `json:"diff,omitempty"`
	APIPath   string    `json:"api_path"`
}

// GuideRevisionViewOf converts a revision; withText includes its text.
func GuideRevisionViewOf(g domain.GuideRevision, withText bool) GuideRevisionView {
	v := GuideRevisionView{Scope: g.Scope, Rev: g.Rev, Author: g.Author, Note: g.Note, BaseRev: g.BaseRev,
		CreatedAt: g.CreatedAt, APIPath: GuideRevisionPath(g.Scope, g.Rev)}
	if withText {
		text := g.Text
		v.Text = &text
	}
	return v
}

// GuideRevisionPath is the API path of one revision.
func GuideRevisionPath(scope string, rev int) string {
	return "/api/v1/guide/" + url.PathEscape(scope) + "/revisions/" + strconv.Itoa(rev)
}

// GuideUpdateInput is the body of PUT /guide/{scope} (and the update_changelog_guide tool fields).
type GuideUpdateInput struct {
	BaseRev *int   `json:"base_rev"`
	Text    string `json:"text"`
	Note    string `json:"note,omitempty"`
}

// ToService validates presence of base_rev and converts the input.
func (in GuideUpdateInput) ToService(scope string) (service.GuideUpdate, error) {
	if in.BaseRev == nil {
		return service.GuideUpdate{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleGuideBaseRev, "base_rev", "",
			"base_rev is required: the head revision you based your edit on (0 if the scope has none yet). "+
				"Read it from GET /api/v1/guide (global_rev, project_rev).")
	}
	return service.GuideUpdate{Scope: scope, BaseRev: *in.BaseRev, Text: in.Text, Note: in.Note}, nil
}

func queryInt(r *http.Request, name string, def int) (int, error) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, domain.Invalid(domain.ProblemInvalidInput, "request.query", name, s, name+" must be a non-negative integer.")
	}
	return n, nil
}

func (a *API) registerGuide() {
	a.HandleFunc("GET /api/v1/guide", func(w http.ResponseWriter, r *http.Request) error {
		g, err := a.deps.Guide.Merged(r.Context(), service.PrincipalFrom(r.Context()), r.URL.Query().Get("project"))
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-cache")
		WriteJSON(w, http.StatusOK, GuideViewOf(g))
		return nil
	})

	a.HandleFunc("GET /api/v1/guide/{scope}/revisions", func(w http.ResponseWriter, r *http.Request) error {
		before, err := queryInt(r, "cursor", 0)
		if err != nil {
			return err
		}
		limit, err := queryInt(r, "limit", 0)
		if err != nil {
			return err
		}
		page, err := a.deps.Guide.Revisions(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("scope"), before, limit)
		if err != nil {
			return err
		}
		out := ListView[GuideRevisionView]{Items: make([]GuideRevisionView, len(page.Items))}
		for i, g := range page.Items {
			out.Items[i] = GuideRevisionViewOf(g, false)
		}
		if page.NextBefore > 0 {
			c := strconv.Itoa(page.NextBefore)
			out.NextCursor = &c
		}
		WriteJSON(w, http.StatusOK, out)
		return nil
	})

	a.HandleFunc("GET /api/v1/guide/{scope}/revisions/{rev}", func(w http.ResponseWriter, r *http.Request) error {
		rev, err := strconv.Atoi(r.PathValue("rev"))
		if err != nil || rev < 1 {
			return domain.NotFound("Guide revisions are numbered from 1.")
		}
		diffFrom, err := queryInt(r, "diff_from", -1)
		if err != nil {
			return err
		}
		d, err := a.deps.Guide.Revision(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("scope"), rev, diffFrom)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, GuideRevisionDetailView(d))
		return nil
	})

	a.HandleFunc("PUT /api/v1/guide/{scope}", func(w http.ResponseWriter, r *http.Request) error {
		var in GuideUpdateInput
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		upd, err := in.ToService(r.PathValue("scope"))
		if err != nil {
			return err
		}
		g, err := a.deps.Guide.Update(r.Context(), service.PrincipalFrom(r.Context()), upd)
		if err != nil {
			return err
		}
		v := GuideRevisionViewOf(g, false)
		w.Header().Set("Location", v.APIPath)
		WriteJSON(w, http.StatusCreated, v)
		return nil
	})
}

// GuideRevisionDetailView converts a revision with text and optional diff.
func GuideRevisionDetailView(d service.GuideRevisionDetail) GuideRevisionView {
	v := GuideRevisionViewOf(d.GuideRevision, true)
	if d.HasDiff {
		from, diff := d.DiffFrom, d.Diff
		v.DiffFrom, v.Diff = &from, &diff
	}
	return v
}
