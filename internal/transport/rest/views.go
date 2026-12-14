package rest

import (
	"net/url"
	"time"

	"slipway/internal/domain"
	"slipway/internal/service"
)

// JSON views of domain objects. They are the public wire format and are
// shared with the MCP tools, so both transports return identical shapes.

// ProjectView is a project.
type ProjectView struct {
	Name          string                     `json:"name"`
	DisplayName   string                     `json:"display_name"`
	Description   string                     `json:"description"`
	Visibility    string                     `json:"visibility"`
	State         string                     `json:"state"`
	CreatedAt     time.Time                  `json:"created_at"`
	UpdatedAt     time.Time                  `json:"updated_at"`
	TrashedAt     *time.Time                 `json:"trashed_at,omitempty"`
	PurgeAt       *time.Time                 `json:"purge_at,omitempty"`
	LatestRelease *VersionRefView            `json:"latest_release,omitempty"`
	LatestPre     map[string]*VersionRefView `json:"latest_prerelease,omitempty"`
}

// ProjectListItemView is a project of the list: the project view plus its latest release time and,
// for signed-in people, whether they pinned it.
type ProjectListItemView struct {
	ProjectView
	ReleasedAt *time.Time `json:"released_at"`
	Pinned     *bool      `json:"pinned,omitempty"`
}

// ProjectListViewOf converts a page of the project list.
func ProjectListViewOf(page service.ProjectPage) ListView[ProjectListItemView] {
	items := make([]ProjectListItemView, len(page.Items))
	for i, it := range page.Items {
		items[i] = ProjectListItemView{ProjectView: ProjectViewOf(it.ProjectSummary)}
		if it.ReleasedAt != nil {
			t := time.UnixMilli(*it.ReleasedAt).UTC()
			items[i].ReleasedAt = &t
		}
		if page.Pins {
			items[i].Pinned = &page.Items[i].Pinned
		}
	}
	out := ListView[ProjectListItemView]{Items: items}
	if page.NextCursor != "" {
		out.NextCursor = &page.NextCursor
	}
	return out
}

// VersionRefView is a short version reference.
type VersionRefView struct {
	Version     string    `json:"version"`
	PublishedAt time.Time `json:"published_at"`
}

// FileView is a file of a version.
type FileView struct {
	Name         string `json:"name"`
	Role         string `json:"role"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256"`
	ContentType  string `json:"content_type"`
	DownloadPath string `json:"download_path"`
}

// VersionView is a version; list items omit changelog bodies and files.
type VersionView struct {
	Project           string            `json:"project"`
	Version           string            `json:"version"`
	Channel           string            `json:"channel"`
	State             string            `json:"state"`
	PublishedAt       time.Time         `json:"published_at"`
	PublishedBy       string            `json:"published_by"`
	TrashedAt         *time.Time        `json:"trashed_at,omitempty"`
	PurgeAt           *time.Time        `json:"purge_at,omitempty"`
	Summary           string            `json:"summary,omitempty"`
	Changelog         *domain.Changelog `json:"changelog,omitempty"`
	ChangelogMarkdown string            `json:"changelog_markdown,omitempty"`
	ChangelogText     string            `json:"changelog_text,omitempty"`
	ChangelogHTML     string            `json:"changelog_html,omitempty"`
	Files             []FileView        `json:"files,omitempty"`
	Source            *SourceView       `json:"source,omitempty"`
	APIPath           string            `json:"api_path"`
	WebPath           string            `json:"web_path"`
}

// SourceView is the commit a version was built from.
type SourceView struct {
	Commit string `json:"commit"`
	Dirty  bool   `json:"dirty"`
}

// ListView is a paginated list.
type ListView[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func optTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// ProjectViewOf converts a project summary.
func ProjectViewOf(s domain.ProjectSummary) ProjectView {
	v := ProjectViewOfProject(s.Project)
	if s.LatestRelease != nil {
		v.LatestRelease = &VersionRefView{Version: s.LatestRelease.Version.String(), PublishedAt: s.LatestRelease.PublishedAt}
	}
	if len(s.LatestPre) > 0 {
		v.LatestPre = make(map[string]*VersionRefView, len(s.LatestPre))
		for ch, ref := range s.LatestPre {
			v.LatestPre[ch.String()] = &VersionRefView{Version: ref.Version.String(), PublishedAt: ref.PublishedAt}
		}
	}
	return v
}

// ProjectViewOfProject converts a project without version information.
func ProjectViewOfProject(p domain.Project) ProjectView {
	return ProjectView{Name: p.Name, DisplayName: p.DisplayName, Description: p.Description, Visibility: string(p.Visibility), State: p.State,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, TrashedAt: optTime(p.TrashedAt), PurgeAt: optTime(p.PurgeAt)}
}

// VersionViewOf converts a version. Detail views (files loaded) include changelog bodies and files.
func VersionViewOf(r domain.VersionRecord, detail bool) VersionView {
	v := VersionView{
		Project: r.Project, Version: r.Version.String(), Channel: r.Version.Channel.String(), State: r.State,
		PublishedAt: r.PublishedAt, PublishedBy: r.PublishedBy, TrashedAt: optTime(r.TrashedAt), PurgeAt: optTime(r.PurgeAt),
		Summary: r.Changelog.Summary, APIPath: service.VersionPath(r.Project, r.Version), WebPath: service.WebPath(r.Project, r.Version),
	}
	if !r.Source.IsZero() {
		v.Source = &SourceView{Commit: r.Source.Commit, Dirty: r.Source.Dirty}
	}
	if detail {
		cl := r.Changelog
		v.Changelog = &cl
		v.ChangelogMarkdown, v.ChangelogText, v.ChangelogHTML = r.Rendered.Markdown, r.Rendered.Text, r.Rendered.HTML
		v.Files = make([]FileView, len(r.Files))
		for i, f := range r.Files {
			v.Files[i] = FileView{Name: f.Name, Role: string(f.Role), Size: f.Size, SHA256: f.SHA256Hex(),
				ContentType: f.ContentType, DownloadPath: v.APIPath + "/files/" + url.PathEscape(f.Name)}
		}
	}
	return v
}
