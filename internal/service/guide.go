package service

import (
	"context"
	"strconv"
	"time"

	"publishermcp/internal/domain"
)

// GuideStore persists guide revisions (implemented by storage/sqlite).
type GuideStore interface {
	GuideHead(ctx context.Context, scope string) (domain.GuideRevision, bool, error)
	GuideRevision(ctx context.Context, scope string, rev int) (domain.GuideRevision, bool, error)
	ListGuideRevisions(ctx context.Context, scope string, beforeRev, limit int) ([]domain.GuideRevision, error)
	AppendGuideRevision(ctx context.Context, g domain.GuideRevision, audit domain.AuditEntry) (domain.GuideRevision, error)
}

// Guide implements the layered changelog guide (FR-040–FR-044).
type Guide struct {
	guides       GuideStore
	projects     ProjectStore
	checkpoints  CheckpointStore
	defaultGuide string
	now          func() time.Time
}

// CheckpointStore lists a project's recorded source commits (implemented by storage/sqlite).
type CheckpointStore interface {
	SourceCheckpoints(ctx context.Context, projectID int64, limit int) ([]domain.Checkpoint, error)
}

// NewGuide creates the guide service. now may be nil (time.Now).
func NewGuide(guides GuideStore, projects ProjectStore, checkpoints CheckpointStore, defaultGuide string, now func() time.Time) *Guide {
	if now == nil {
		now = time.Now
	}
	return &Guide{guides: guides, projects: projects, checkpoints: checkpoints, defaultGuide: defaultGuide, now: now}
}

// MergedGuide is the guide as an agent reads it, with the head revisions needed for edits.
type MergedGuide struct {
	Project    string // empty for the default + global guide
	Text       string
	GlobalRev  int // 0 if no global revision exists yet
	ProjectRev int // 0 if no project revision exists yet (or Project is empty)
	// GlobalText and ProjectText are the raw head texts, the starting point for edits.
	GlobalText, ProjectText string
	// Checkpoints are the project's recorded source commits, newest first (FR-058); nil without a
	// project.
	Checkpoints []domain.Checkpoint
}

// Merged returns default + global (+ project, if given) rules.
func (s *Guide) Merged(ctx context.Context, project string) (MergedGuide, error) {
	out := MergedGuide{Project: project}
	global, _, err := s.guides.GuideHead(ctx, domain.GuideScopeGlobal)
	if err != nil {
		return out, err
	}
	var proj domain.GuideRevision
	if project != "" {
		p, err := lookupActiveProject(ctx, s.projects, project)
		if err != nil {
			return out, err
		}
		if proj, _, err = s.guides.GuideHead(ctx, domain.ProjectGuideScope(project)); err != nil {
			return out, err
		}
		if s.checkpoints != nil {
			if out.Checkpoints, err = s.checkpoints.SourceCheckpoints(ctx, p.ID, domain.MaxCheckpoints); err != nil {
				return out, err
			}
		}
	}
	out.GlobalRev, out.ProjectRev = global.Rev, proj.Rev
	out.GlobalText, out.ProjectText = global.Text, proj.Text
	out.Text = domain.MergeGuide(s.defaultGuide,
		domain.GuideLayer{Text: global.Text, Rev: global.Rev}, project, domain.GuideLayer{Text: proj.Text, Rev: proj.Rev})
	return out, nil
}

// GuidePage is one page of a scope's revision history, newest first, without texts.
type GuidePage struct {
	Items      []domain.GuideRevision
	NextBefore int // pass as beforeRev for the next page; 0 = no more pages
}

// Revisions lists a scope's revisions older than beforeRev (0 = newest).
func (s *Guide) Revisions(ctx context.Context, scope string, beforeRev, limit int) (GuidePage, error) {
	if err := s.checkScope(ctx, scope); err != nil {
		return GuidePage{}, err
	}
	n, err := pageLimit(limit)
	if err != nil {
		return GuidePage{}, err
	}
	items, err := s.guides.ListGuideRevisions(ctx, scope, beforeRev, n+1)
	if err != nil {
		return GuidePage{}, err
	}
	page := GuidePage{Items: items}
	if len(items) > n {
		page.Items = items[:n]
		page.NextBefore = items[n-1].Rev
	}
	return page, nil
}

// GuideRevisionDetail is one revision, optionally with a unified diff from another revision.
type GuideRevisionDetail struct {
	domain.GuideRevision
	DiffFrom int    // revision the diff starts from (0 = empty text); meaningful when HasDiff
	HasDiff  bool   // a diff was requested
	Diff     string // unified diff DiffFrom -> Rev; "" when the texts are equal
}

// Revision returns one revision; diffFrom >= 0 also computes the diff from that revision (0 =
// from the empty guide), diffFrom < 0 skips it.
func (s *Guide) Revision(ctx context.Context, scope string, rev, diffFrom int) (GuideRevisionDetail, error) {
	if err := s.checkScope(ctx, scope); err != nil {
		return GuideRevisionDetail{}, err
	}
	g, err := s.revision(ctx, scope, rev)
	if err != nil {
		return GuideRevisionDetail{}, err
	}
	out := GuideRevisionDetail{GuideRevision: g}
	if diffFrom < 0 {
		return out, nil
	}
	var from domain.GuideRevision
	if diffFrom > 0 {
		if from, err = s.revision(ctx, scope, diffFrom); err != nil {
			return out, err
		}
	}
	out.HasDiff, out.DiffFrom = true, diffFrom
	out.Diff = domain.UnifiedDiff(scope+"@"+strconv.Itoa(diffFrom), scope+"@"+strconv.Itoa(rev), from.Text, g.Text)
	return out, nil
}

func (s *Guide) revision(ctx context.Context, scope string, rev int) (domain.GuideRevision, error) {
	g, ok, err := s.guides.GuideRevision(ctx, scope, rev)
	if err != nil {
		return g, err
	}
	if !ok {
		return g, domain.NotFound("The " + scope + " guide has no revision " + strconv.Itoa(rev) + ".")
	}
	return g, nil
}

// GuideUpdate is a new text for one scope, based on the head revision the editor saw.
type GuideUpdate struct {
	Scope   string
	BaseRev int // 0 when the scope has no revision yet
	Text    string
	Note    string
}

// Update stores a new revision. A project token may edit its own project's rules and the global
// rules (FR-042); the admin may edit any scope. A stale BaseRev is rejected (FR-044).
func (s *Guide) Update(ctx context.Context, p Principal, in GuideUpdate) (domain.GuideRevision, error) {
	project, err := domain.ParseGuideScope(in.Scope)
	if err != nil {
		return domain.GuideRevision{}, err
	}
	switch {
	case p.Kind == Anonymous:
		return domain.GuideRevision{}, domain.Unauthorized(
			"Editing guide rules requires the project token from .publisher/credentials or the admin token.")
	case project != "":
		if err := p.RequireProjectWrite(project); err != nil {
			return domain.GuideRevision{}, err
		}
		if _, err := lookupActiveProject(ctx, s.projects, project); err != nil {
			return domain.GuideRevision{}, err
		}
	}
	if in.BaseRev < 0 {
		return domain.GuideRevision{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleGuideBaseRev, "base_rev",
			strconv.Itoa(in.BaseRev), "base_rev is the current head revision of the scope (0 if it has none).")
	}
	text, err := domain.NormalizeGuideText(in.Text)
	if err != nil {
		return domain.GuideRevision{}, err
	}
	note, err := domain.ValidateGuideNote(in.Note)
	if err != nil {
		return domain.GuideRevision{}, err
	}
	now := s.now().UTC()
	return s.guides.AppendGuideRevision(ctx,
		domain.GuideRevision{Scope: in.Scope, Text: text, Author: p.Actor(), Note: note, BaseRev: in.BaseRev, CreatedAt: now},
		domain.AuditEntry{At: now, Actor: p.Actor(), Action: "guide.update", Target: in.Scope,
			Details: map[string]any{"base_rev": in.BaseRev, "bytes": len(text), "note": note}})
}

// checkScope validates a scope for reading; project scopes must name an existing project.
func (s *Guide) checkScope(ctx context.Context, scope string) error {
	project, err := domain.ParseGuideScope(scope)
	if err != nil || project == "" {
		return err
	}
	_, err = lookupActiveProject(ctx, s.projects, project)
	return err
}

// lookupActiveProject returns an active project or a not-found error.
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

// pageLimit applies the default page size and validates an explicit one.
func pageLimit(limit int) (int, error) {
	switch {
	case limit == 0:
		return DefaultPageSize, nil
	case limit < 1 || limit > MaxPageSize:
		return 0, domain.Invalid(domain.ProblemInvalidInput, "page.limit", "limit", strconv.Itoa(limit),
			"limit must be between 1 and "+strconv.Itoa(MaxPageSize)+".")
	}
	return limit, nil
}
