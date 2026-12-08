package service

import (
	"context"
	"encoding/base64"
	"os"
	"strings"

	"publishermcp/internal/domain"
)

// Pagination limits (contracts/rest-api.md).
const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// Browse implements read access to projects, versions and files (FR-060).
type Browse struct {
	projects ProjectStore
	versions VersionStore
	blobs    BlobStore
}

// NewBrowse creates the browse service.
func NewBrowse(projects ProjectStore, versions VersionStore, blobs BlobStore) *Browse {
	return &Browse{projects: projects, versions: versions, blobs: blobs}
}

// ListProjects lists projects; trashed ones only for the admin.
func (s *Browse) ListProjects(ctx context.Context, p Principal, includeTrashed bool) ([]domain.ProjectSummary, error) {
	return s.projects.ListProjects(ctx, includeTrashed && p.IsAdmin())
}

// GetProject returns one project; trashed projects are visible to the admin only.
func (s *Browse) GetProject(ctx context.Context, p Principal, name string) (domain.Project, error) {
	proj, ok, err := s.projects.ProjectByName(ctx, name)
	if err != nil {
		return proj, err
	}
	if !ok || proj.State == domain.ProjectTrashed && !p.IsAdmin() {
		return domain.Project{}, domain.NotFound("Project " + name + " does not exist.")
	}
	return proj, nil
}

// ProjectSummary returns a visible project with its latest release and pre-releases (FR-061).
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
