package service

import (
	"context"
	"encoding/base64"
	"os"
	"strings"
	"time"

	"slipway/internal/domain"
)

// Pagination limits.
const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// Browse implements read access to projects, versions and files.
type Browse struct {
	projects ProjectStore
	versions VersionStore
	blobs    BlobStore
	authz    *Authorizer
}

// NewBrowse creates the browse service.
func NewBrowse(projects ProjectStore, versions VersionStore, blobs BlobStore, authz *Authorizer) *Browse {
	return &Browse{projects: projects, versions: versions, blobs: blobs, authz: authz}
}

// ProjectPage is one page of the project list.
type ProjectPage struct {
	Items      []domain.ProjectListItem
	NextCursor string // empty on the last page and for pinned=only
	Pins       bool   // Items carry the caller's pinned flag (signed-in people only)
}

// ListProjects lists the projects p may read, searched, filtered, ordered and paged by q; trashed
// ones too when includeTrashed and p is an admin. Pins (q.Pinned and the pinned flag) belong to
// signed-in people only; "my projects" needs a person (a signed-in person or an agent's).
func (s *Browse) ListProjects(ctx context.Context, p Principal, q domain.ProjectListQuery, includeTrashed bool) (ProjectPage, error) {
	if err := p.RequireSignedIn(); err != nil {
		return ProjectPage{}, err
	}
	q, err := q.Normalize()
	if err != nil {
		return ProjectPage{}, err
	}
	person := p.Kind == PersonPrincipal
	f := domain.ProjectFilter{
		Query: q.Query, Visibility: domain.Visibility(q.Visibility), Prerelease: q.Prerelease, Sort: q.Sort,
		Pinned: q.Pinned, IncludeTrashed: includeTrashed && p.IsAdmin(),
	}
	if q.Mine {
		if p.Kind != PersonPrincipal && p.Kind != AgentPrincipal {
			return ProjectPage{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleProjectsMine, "mine", "true",
				"mine=true lists the projects where your person has a role; deploy tokens and the admin token have no person. Leave mine out.")
		}
		f.MemberOf = p.AccountID
	}
	if person {
		f.PinsOf = p.AccountID
	} else if q.Pinned != "" {
		return ProjectPage{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleProjectsPinned, "pinned", q.Pinned,
			"Pins belong to people signed in on the website; agents and tokens list projects without them. Leave pinned out.")
	}
	if q.Pinned == domain.PinnedOnly {
		f.Limit = domain.MaxPins
		items, err := s.projects.ListProjectsPage(ctx, p.ReadScope(), f)
		return ProjectPage{Items: items, Pins: true}, err
	}
	if q.Cursor != "" {
		c, err := domain.DecodeProjectCursor(q.Cursor, q.Sort)
		if err != nil {
			return ProjectPage{}, err
		}
		f.After = &c
	}
	f.Limit = q.Limit + 1 // one extra row tells whether another page exists
	items, err := s.projects.ListProjectsPage(ctx, p.ReadScope(), f)
	if err != nil {
		return ProjectPage{}, err
	}
	page := ProjectPage{Items: items, Pins: person}
	if len(items) > q.Limit {
		page.Items = items[:q.Limit]
		page.NextCursor = page.Items[q.Limit-1].CursorAfter(q.Sort).Encode()
	}
	return page, nil
}

// Pin pins a project p may read for p, a signed-in person (agents and tokens are refused).
// Unreadable and unknown projects answer exactly like reading them.
func (s *Browse) Pin(ctx context.Context, p Principal, project string) error {
	if err := p.RequirePerson(); err != nil {
		return err
	}
	proj, err := s.GetProject(ctx, p, project)
	if err != nil {
		return err
	}
	if proj.State != domain.ProjectActive {
		return domain.NotFound("Project " + project + " does not exist.")
	}
	return s.projects.Pin(ctx, p.AccountID, proj.ID, p.ReadScope(), time.Now().UnixMilli())
}

// Unpin removes p's pin; it answers the same whether or not the pin or the project exists or is
// readable, so it reveals nothing.
func (s *Browse) Unpin(ctx context.Context, p Principal, project string) error {
	if err := p.RequirePerson(); err != nil {
		return err
	}
	proj, ok, err := s.projects.ProjectByName(ctx, project)
	if err != nil || !ok {
		return err
	}
	return s.projects.Unpin(ctx, p.AccountID, proj.ID)
}

// GetProject returns one project p may read; trashed projects are visible to admins only.
func (s *Browse) GetProject(ctx context.Context, p Principal, name string) (domain.Project, error) {
	return s.authz.Project(ctx, p, name, domain.ActRead)
}

// ProjectSummary returns a visible project with its latest release and pre-releases.
func (s *Browse) ProjectSummary(ctx context.Context, p Principal, name string) (domain.ProjectSummary, error) {
	proj, err := s.GetProject(ctx, p, name)
	if err != nil {
		return domain.ProjectSummary{}, err
	}
	return s.projects.ProjectSummary(ctx, proj)
}

// VersionQuery filters a version listing.
type VersionQuery struct {
	Channels       []string // alpha, beta, rc, release; empty = all
	IncludeYanked  bool
	IncludeTrashed bool // admin only
	Cursor         string
	Limit          int // 0 = default
}

// VersionPage is one page of a version listing.
type VersionPage struct {
	Items      []domain.VersionRecord
	NextCursor string // empty on the last page
}

// ListVersions lists a project's versions newest first with keyset pagination.
func (s *Browse) ListVersions(ctx context.Context, p Principal, project string, q VersionQuery) (VersionPage, error) {
	proj, err := s.GetProject(ctx, p, project)
	if err != nil {
		return VersionPage{}, err
	}
	f := domain.VersionFilter{IncludeYanked: q.IncludeYanked, IncludeTrashed: q.IncludeTrashed && p.IsAdmin()}
	for _, c := range q.Channels {
		ch, ok := domain.ParseChannel(strings.TrimSpace(c))
		if !ok {
			return VersionPage{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleVersionChannel, "channel", c,
				"Channel filter must be a comma-separated list of alpha, beta, rc, release.")
		}
		f.Channels = append(f.Channels, ch)
	}
	if f.Limit, err = pageLimit(q.Limit); err != nil {
		return VersionPage{}, err
	}
	if q.Cursor != "" {
		key, err := decodeCursor(q.Cursor)
		if err != nil {
			return VersionPage{}, err
		}
		f.After = &key
	}
	want := f.Limit
	f.Limit++ // one extra row tells whether another page exists
	items, err := s.versions.ListVersions(ctx, proj.ID, f)
	if err != nil {
		return VersionPage{}, err
	}
	page := VersionPage{Items: items}
	if len(items) > want {
		page.Items = items[:want]
		page.NextCursor = encodeCursor(page.Items[want-1].Version.Key())
	}
	return page, nil
}

// GetVersion returns one version with changelog and files. Build metadata in version is ignored;
// trashed versions are visible to the admin only.
func (s *Browse) GetVersion(ctx context.Context, p Principal, project, version string) (domain.VersionRecord, error) {
	proj, err := s.GetProject(ctx, p, project)
	if err != nil {
		return domain.VersionRecord{}, err
	}
	v, err := domain.CheckVersion(version)
	if err != nil {
		return domain.VersionRecord{}, err
	}
	rec, ok, err := s.versions.GetVersion(ctx, proj.ID, v.Key())
	if err != nil {
		return rec, err
	}
	if !ok || rec.State == domain.VersionTrashed && !p.IsAdmin() {
		return domain.VersionRecord{}, domain.NotFound("Version " + version + " of " + project + " does not exist.")
	}
	return rec, nil
}

// Download is an open file of a version. The caller must close Content.
type Download struct {
	Version domain.VersionRecord
	File    domain.File
	Content *os.File
}

// OpenFile opens a version's file for streaming.
func (s *Browse) OpenFile(ctx context.Context, p Principal, project, version, name string) (Download, error) {
	rec, err := s.GetVersion(ctx, p, project, version)
	if err != nil {
		return Download{}, err
	}
	for _, f := range rec.Files {
		if f.Name == name {
			content, err := s.blobs.Open(f.SHA256)
			if err != nil {
				return Download{}, err
			}
			return Download{Version: rec, File: f, Content: content}, nil
		}
	}
	return Download{}, domain.NotFound("File " + name + " does not exist in " + project + " " + version + ".")
}

// Cursors are opaque to clients: base64url of the canonical version (no build metadata).
func encodeCursor(k domain.VersionKey) string {
	v := domain.Version{Release: k.Release, Major: k.Major, Minor: k.Minor, Channel: k.Channel, Counter: k.Counter}
	return base64.RawURLEncoding.EncodeToString([]byte(v.String()))
}

func decodeCursor(c string) (domain.VersionKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err == nil {
		var v domain.Version
		if v, err = domain.ParseVersion(string(b)); err == nil {
			return v.Key(), nil
		}
	}
	return domain.VersionKey{}, domain.Invalid(domain.ProblemInvalidInput, "page.cursor", "cursor", c,
		"cursor must be a next_cursor value returned by a previous page.")
}
