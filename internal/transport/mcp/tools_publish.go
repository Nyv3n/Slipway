package mcp

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"slipway/internal/domain"
	"slipway/internal/service"
	"slipway/internal/transport/rest"
)

// Deps are the collaborators of the MCP tools.
type Deps struct {
	Handshake *service.Projects
	Publish   *service.Publish
	Browse    *service.Browse
	Preview   *service.Preview
	Guide     *service.Guide
	Lifecycle *service.Lifecycle
	// ReleasePolicies serves the release policy tools; nil leaves them unregistered.
	ReleasePolicies *service.ReleasePolicies
	// ReleaseTriggers serves the trigger catalog tools; nil leaves them unregistered.
	ReleaseTriggers *service.ReleaseTriggers
	// BaseURL is the service's public base URL, the base of links handed to agents.
	BaseURL string
}

// Shared parameter descriptions (normative, this is what the model reads).
const (
	descVersion = "Version to publish: " + descVersionGrammar
	// descVersionGrammar is the normative version grammar shared by every `version` parameter.
	descVersionGrammar = "`<release>.<major>.<minor>[-alpha|-beta|-rc[.<n>]][+<build>]`. " +
		"Numbers have no leading zeros; the channel is lowercase; a final release has no channel; `.n` counts from 1; " +
		"build metadata after `+` is shown but ignored for ordering and uniqueness. " +
		"Order: alpha < beta < rc < release, then by counter. " +
		"Valid: `1.4.0`, `1.4.0-alpha`, `2.0.0-beta.3`, `2.0.0-rc.1+3f9c2ab`. " +
		"Invalid: `1.4` (missing part), `1.4.0-release` (final release has no channel), `1.4.0-Beta` (lowercase), " +
		"`01.4.0` (leading zero). Full rules: slipway://rules/versioning."
	descChangelog = "Structured changelog for humans (users of the artifact, not developers): Keep a Changelog sections, " +
		"user-facing wording, one change per entry. `summary` is optional (<= 500 chars). Sections: added, changed, " +
		"deprecated, removed, fixed, security; omit empty ones; at least one entry in total. Each entry 1-2000 chars, " +
		"Markdown inline formatting and fenced code allowed, no HTML; whole changelog <= 64 KiB. " +
		"Follow the project's guide from `changelog_guide`."
)

type changelogInput struct {
	Summary  string        `json:"summary,omitempty" jsonschema:"Optional one-paragraph summary, at most 500 characters."`
	Sections sectionsInput `json:"sections" jsonschema:"Entries per Keep a Changelog section. Omit empty sections."`
}

type sectionsInput struct {
	Added      []string `json:"added,omitempty" jsonschema:"New features."`
	Changed    []string `json:"changed,omitempty" jsonschema:"Changes in existing functionality."`
	Deprecated []string `json:"deprecated,omitempty" jsonschema:"Soon-to-be removed features."`
	Removed    []string `json:"removed,omitempty" jsonschema:"Removed features."`
	Fixed      []string `json:"fixed,omitempty" jsonschema:"Bug fixes."`
	Security   []string `json:"security,omitempty" jsonschema:"Vulnerability fixes."`
}

func (c changelogInput) toDomain() (domain.Changelog, error) {
	s := c.Sections
	m := map[string][]string{}
	for k, v := range map[string][]string{"added": s.Added, "changed": s.Changed, "deprecated": s.Deprecated,
		"removed": s.Removed, "fixed": s.Fixed, "security": s.Security} {
		if len(v) > 0 {
			m[k] = v
		}
	}
	return domain.NewChangelog(c.Summary, m)
}

type handshakeInput struct {
	Name        string `json:"name" jsonschema:"Unique project name: 1-63 chars of lowercase letters, digits, '.', '_' or '-', starting with a letter or digit, e.g. my-plugin. Immutable; used in URLs."`
	DisplayName string `json:"display_name,omitempty" jsonschema:"Human-readable name, e.g. My Plugin. Defaults to name."`
	Description string `json:"description,omitempty" jsonschema:"Optional short description, at most 1000 characters."`
}

type prepareInput struct {
	Project string                   `json:"project,omitempty" jsonschema:"Project name."`
	Files   []rest.DeclaredFileInput `json:"files" jsonschema:"The files of the version (1-20), exactly one with role primary."`
}

type commitInput struct {
	SessionID string           `json:"session_id" jsonschema:"session_id returned by publish_prepare."`
	Version   string           `json:"version"`
	Changelog changelogInput   `json:"changelog"`
	Source    *rest.SourceView `json:"source,omitempty"`
}

// descSource tells agents to record the source themselves.
const descSource = "The commit the files were built from. Determine it yourself, never ask the user: `commit` = " +
	"`git rev-parse HEAD` (full id), `dirty` = true if `git status --porcelain` printed anything (uncommitted changes " +
	"were built in). Omit `source` only when the project is not a git repository. The next changelog is written from " +
	"the commits since this one (see changelog_guide checkpoints)."

type abortInput struct {
	SessionID string `json:"session_id" jsonschema:"session_id returned by publish_prepare."`
}

type listProjectsInput struct {
	Query      string `json:"query,omitempty" jsonschema:"Text found in the project's name, display name or description, any case, matched literally; at most 100 characters. Example: arena"`
	Visibility string `json:"visibility,omitempty" jsonschema:"Only projects with this visibility: internal or private. Default: any."`
	Mine       bool   `json:"mine,omitempty" jsonschema:"true: only projects where your person has a role (maintainer or viewer)."`
	Prerelease bool   `json:"prerelease,omitempty" jsonschema:"true: only projects whose newest version is a pre-release newer than the latest release."`
	Sort       string `json:"sort,omitempty" jsonschema:"Order: released (default; latest release first, unreleased projects last), name (A-Z) or created (newest first)."`
	Limit      int    `json:"limit,omitempty" jsonschema:"Page size 1-100, default 30."`
	Cursor     string `json:"cursor,omitempty" jsonschema:"next_cursor from the previous call with the same sort."`
}

type listVersionsInput struct {
	Project       string   `json:"project" jsonschema:"Project name."`
	Channel       []string `json:"channel,omitempty" jsonschema:"Only these channels: alpha, beta, rc, release. Default: all."`
	IncludeYanked bool     `json:"include_yanked,omitempty" jsonschema:"Also list yanked versions."`
	Limit         int      `json:"limit,omitempty" jsonschema:"Page size 1-200, default 50."`
	Cursor        string   `json:"cursor,omitempty" jsonschema:"next_cursor from the previous page."`
}

type getVersionInput struct {
	Project string `json:"project" jsonschema:"Project name."`
	Version string `json:"version" jsonschema:"Version string; build metadata after '+' is ignored for lookup."`
}

func boolPtr(b bool) *bool { return &b }

// RegisterPublishTools registers the project and publishing tools.
func RegisterPublishTools(s *Server, d Deps) {
	t := &tools{d: d}
	srv := s.SDK()

	sdk.AddTool(srv, &sdk.Tool{
		Name:  "handshake",
		Title: "Register project",
		Description: "Register this project with Slipway once; the user who approved this connection becomes its " +
			"maintainer and no token is needed. Then run the release setup (call release_policy). Fails with " +
			"project-exists if the name is taken: a maintainer of that project can add the user as a member.",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(false)},
	}, t.handshake)

	sdk.AddTool(srv, &sdk.Tool{
		Name:  "publish_prepare",
		Title: "Prepare publish (upload links)",
		Description: "Step 1 of publishing: declare the files of the new version and get one upload URL plus ready-to-run " +
			"`curl.exe` and PowerShell commands per file. Compute `size` (bytes) and `sha256` first: PowerShell " +
			"`(Get-Item f).Length` and `(Get-FileHash -Algorithm SHA256 f).Hash`, or `stat -c %s f` and `sha256sum f`. " +
			"Run every returned command, then call publish_commit with the session_id before it expires (1 h).",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(false)},
	}, t.prepare)

	sdk.AddTool(srv, &sdk.Tool{
		Name:  "publish_commit",
		Title: "Publish version",
		Description: "Step 2 of publishing: atomically publish the uploaded files as a version with its changelog. " +
			"In non-auto mode, show the changelog to the user (preview_changelog) and get acceptance first. " +
			"Published versions are immutable; a version (ignoring +build) can be published only once.",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: false, OpenWorldHint: boolPtr(false)},
		InputSchema: schemaFor[commitInput](map[string]string{
			"version": descVersion, "changelog": descChangelog, "source": descSource,
		}),
	}, t.commit)

	sdk.AddTool(srv, &sdk.Tool{
		Name:        "publish_abort",
		Title:       "Abort publish",
		Description: "Discard an upload session from publish_prepare that will not be committed.",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true, OpenWorldHint: boolPtr(false)},
	}, t.abort)

	readOnly := &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPtr(false)}
	sdk.AddTool(srv, &sdk.Tool{
		Name: "list_projects", Title: "List projects", Annotations: readOnly,
		Description: "List the projects you may read with their latest release and latest pre-release per channel, " +
			"one page at a time (30 by default), latest release first unless sort says otherwise. Narrow the list with " +
			"query (part of the name, display name or description) and the filters; continue with the returned " +
			"next_cursor and the same sort until it is absent. Example: {\"query\":\"arena\",\"sort\":\"name\",\"limit\":5}.",
	}, t.listProjects)
	sdk.AddTool(srv, &sdk.Tool{
		Name: "list_versions", Title: "List versions", Annotations: readOnly,
		Description: "List a project's versions, newest first (ordering per the version rules), paginated.",
	}, t.listVersions)
	sdk.AddTool(srv, &sdk.Tool{
		Name: "get_version", Title: "Get version", Annotations: readOnly,
		Description: "Get one version with its files (name, role, size, sha256, download path) and changelog.",
	}, t.getVersion)
}

// schemaFor infers the input schema of T and overrides top-level property descriptions with the
// normative texts above (too long for struct tags).
func schemaFor[T any](descs map[string]string) *jsonschema.Schema {
	schema, err := jsonschema.For[T](nil)
	if err != nil {
		panic(err) // static types; fails at startup and in tests
	}
	for k, v := range descs {
		if p, ok := schema.Properties[k]; ok {
			p.Description = v
		}
	}
	return schema
}

type tools struct{ d Deps }

// principal returns the caller the MCP gate authorized: an approved agent or the break-glass admin
// token (anonymous on transports without the gate).
func (t *tools) principal(req *sdk.CallToolRequest) (service.Principal, error) {
	if req != nil && req.Extra != nil {
		if p, ok := rest.PrincipalOf(req.Extra.TokenInfo); ok {
			return p, nil
		}
	}
	return service.Principal{}, nil
}

func (t *tools) baseURL() string { return strings.TrimSuffix(t.d.BaseURL, "/") }

// result returns v as JSON text (for clients without structured content) and structured content.
func result(v any) (*sdk.CallToolResult, any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return ToolError(err), nil, nil
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(b)}}, StructuredContent: v}, nil, nil
}

func (t *tools) handshake(ctx context.Context, req *sdk.CallToolRequest, in handshakeInput) (*sdk.CallToolResult, any, error) {
	p, _ := t.principal(req)
	res, err := t.d.Handshake.Handshake(ctx, p, service.HandshakeInput(in))
	if err != nil {
		return ToolError(err), nil, nil
	}
	return result(rest.HandshakeViewOf(res))
}

func (t *tools) prepare(ctx context.Context, req *sdk.CallToolRequest, in prepareInput) (*sdk.CallToolResult, any, error) {
	p, err := t.principal(req)
	if err != nil {
		return ToolError(err), nil, nil
	}
	res, err := t.d.Publish.Prepare(ctx, p, in.Project, rest.PrepareFiles(in.Files), t.baseURL())
	if err != nil {
		return ToolError(err), nil, nil
	}
	return result(rest.PrepareViewOf(res))
}

func (t *tools) commit(ctx context.Context, req *sdk.CallToolRequest, in commitInput) (*sdk.CallToolResult, any, error) {
	p, err := t.principal(req)
	if err != nil {
		return ToolError(err), nil, nil
	}
	cl, err := in.Changelog.toDomain()
	if err != nil {
		return ToolError(err), nil, nil
	}
	src, err := rest.SourceOf(in.Source)
	if err != nil {
		return ToolError(err), nil, nil
	}
	rec, err := t.d.Publish.Commit(ctx, p, in.SessionID, in.Version, cl, src)
	if err != nil {
		return ToolError(err), nil, nil
	}
	v := rest.VersionViewOf(rec, true)
	v.ChangelogHTML = "" // not useful to agents
	return result(map[string]any{"version": v, "url": t.baseURL() + v.WebPath})
}

func (t *tools) abort(ctx context.Context, req *sdk.CallToolRequest, in abortInput) (*sdk.CallToolResult, any, error) {
	p, err := t.principal(req)
	if err != nil {
		return ToolError(err), nil, nil
	}
	if err := t.d.Publish.Abort(ctx, p, in.SessionID); err != nil {
		return ToolError(err), nil, nil
	}
	return result(map[string]any{"aborted": in.SessionID})
}

func (t *tools) listProjects(ctx context.Context, req *sdk.CallToolRequest, in listProjectsInput) (*sdk.CallToolResult, any, error) {
	p, _ := t.principal(req)
	page, err := t.d.Browse.ListProjects(ctx, p, domain.ProjectListQuery{
		Query: in.Query, Visibility: in.Visibility, Mine: in.Mine, Prerelease: in.Prerelease,
		Sort: domain.ProjectSort(in.Sort), Limit: in.Limit, Cursor: in.Cursor,
	}, false)
	if err != nil {
		return ToolError(err), nil, nil
	}
	page.Pins = false // pins are a website view (owner decision 2026-12-14)
	list := rest.ProjectListViewOf(page)
	out := map[string]any{"projects": list.Items}
	if list.NextCursor != nil {
		out["next_cursor"] = *list.NextCursor
	}
	return result(out)
}

func (t *tools) listVersions(ctx context.Context, req *sdk.CallToolRequest, in listVersionsInput) (*sdk.CallToolResult, any, error) {
	p, _ := t.principal(req)
	page, err := t.d.Browse.ListVersions(ctx, p, in.Project, service.VersionQuery{
		Channels: in.Channel, IncludeYanked: in.IncludeYanked, Limit: in.Limit, Cursor: in.Cursor,
	})
	if err != nil {
		return ToolError(err), nil, nil
	}
	items := make([]rest.VersionView, len(page.Items))
	for i, r := range page.Items {
		items[i] = rest.VersionViewOf(r, false)
	}
	out := rest.ListView[rest.VersionView]{Items: items}
	if page.NextCursor != "" {
		out.NextCursor = &page.NextCursor
	}
	return result(out)
}

func (t *tools) getVersion(ctx context.Context, req *sdk.CallToolRequest, in getVersionInput) (*sdk.CallToolResult, any, error) {
	p, _ := t.principal(req)
	rec, err := t.d.Browse.GetVersion(ctx, p, in.Project, in.Version)
	if err != nil {
		return ToolError(err), nil, nil
	}
	v := rest.VersionViewOf(rec, true)
	v.ChangelogHTML = ""
	return result(v)
}
