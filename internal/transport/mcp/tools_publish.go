package mcp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
	"publishermcp/internal/transport/rest"
)

// baseURLHeader carries the server-computed base URL for upload links from WithBaseURL to the tool
// handlers (the SDK exposes request headers, not the Host).
const baseURLHeader = "X-Publisher-Base-Url"

// WithBaseURL computes the base URL for links handed to the agent (PUBLISHER_LOCAL_BASE_URL, else
// the scheme and Host the agent used, already checked against the Host allow-list) and passes it to
// tool handlers in a header. Any client-supplied value is overwritten.
func WithBaseURL(localBaseURL string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set(baseURLHeader, rest.RequestBaseURL(localBaseURL, r))
		next.ServeHTTP(w, r)
	})
}

// Deps are the collaborators of the MCP tools.
type Deps struct {
	Admin     rest.AdminVerifier
	Projects  rest.ProjectTokenResolver
	Handshake *service.Projects
	Publish   *service.Publish
	Browse    *service.Browse
	Preview   *service.Preview
	Guide     *service.Guide
	Lifecycle *service.Lifecycle
	// ReleasePolicies serves the release policy tools (FR-094); nil leaves them unregistered.
	ReleasePolicies *service.ReleasePolicies
	// ReleaseTriggers serves the trigger catalog tools (FR-098); nil leaves them unregistered.
	ReleaseTriggers *service.ReleaseTriggers
	// FallbackBaseURL is used when no HTTP request is available (in-memory transports).
	FallbackBaseURL string
}

// Shared parameter descriptions (contracts/mcp.md; normative, this is what the model reads).
const (
	descProjectToken = "Optional project token (`pmp_...`). Not needed on an authorized connection (OAuth): pass `project` " +
		"instead. Never read it from a credentials file just to call a tool."
	descVersion = "Version to publish: " + descVersionGrammar
	// descVersionGrammar is the normative version grammar shared by every `version` parameter.
	descVersionGrammar = "`<release>.<major>.<minor>[-alpha|-beta|-rc[.<n>]][+<build>]`. " +
		"Numbers have no leading zeros; the channel is lowercase; a final release has no channel; `.n` counts from 1; " +
		"build metadata after `+` is shown but ignored for ordering and uniqueness. " +
		"Order: alpha < beta < rc < release, then by counter. " +
		"Valid: `1.4.0`, `1.4.0-alpha`, `2.0.0-beta.3`, `2.0.0-rc.1+3f9c2ab`. " +
		"Invalid: `1.4` (missing part), `1.4.0-release` (final release has no channel), `1.4.0-Beta` (lowercase), " +
		"`01.4.0` (leading zero). Full rules: publisher://rules/versioning."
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
	ProjectToken string                   `json:"project_token,omitempty" jsonschema:"Optional project token (pmp_...). Not needed on an authorized connection: pass project instead."`
	Project      string                   `json:"project,omitempty" jsonschema:"Project name. Required unless you pass a project token (which implies its project)."`
	Files        []rest.DeclaredFileInput `json:"files" jsonschema:"The files of the version (1-20), exactly one with role primary."`
}

type commitInput struct {
	ProjectToken string           `json:"project_token,omitempty" jsonschema:"Optional project token (pmp_...). Not needed on an authorized connection: pass project instead."`
	SessionID    string           `json:"session_id" jsonschema:"session_id returned by publish_prepare."`
	Version      string           `json:"version"`
	Changelog    changelogInput   `json:"changelog"`
	Source       *rest.SourceView `json:"source,omitempty"`
}

// descSource tells agents to record the source themselves (FR-057).
const descSource = "The commit the files were built from. Determine it yourself, never ask the user: `commit` = " +
	"`git rev-parse HEAD` (full id), `dirty` = true if `git status --porcelain` printed anything (uncommitted changes " +
	"were built in). Omit `source` only when the project is not a git repository. The next changelog is written from " +
	"the commits since this one (see changelog_guide checkpoints)."

type abortInput struct {
	ProjectToken string `json:"project_token,omitempty" jsonschema:"Optional project token (pmp_...). Not needed on an authorized connection: pass project instead."`
	SessionID    string `json:"session_id" jsonschema:"session_id returned by publish_prepare."`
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

// RegisterPublishTools registers the User Story 1 tools.
func RegisterPublishTools(s *Server, d Deps) {
	t := &tools{d: d}
	srv := s.SDK()

	sdk.AddTool(srv, &sdk.Tool{
		Name:  "handshake",
		Title: "Register project",
		Description: "Register this project with the publisher once and receive its project token (shown only once). " +
			"Then write `credential_file_content` to `.publisher/credentials` in the project root, add `.publisher/` " +
			"to `.gitignore` and run the release setup (call release_policy). Fails with project-exists if the name is " +
			"taken: the user's admin can rotate a lost token.",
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
			"project_token": descProjectToken, "version": descVersion, "changelog": descChangelog, "source": descSource,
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
		Description: "List registered projects with their latest release and latest pre-release per channel.",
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

// principal resolves the caller: an explicit project or admin token wins; otherwise the
// connection's authorization (OAuth agent, or a token sent as Authorization header).
func (t *tools) principal(ctx context.Context, req *sdk.CallToolRequest, token string) (service.Principal, error) {
	if token != "" {
		return rest.ResolvePrincipal(ctx, t.d.Admin, t.d.Projects, token)
	}
	if req != nil && req.Extra != nil {
		if p, ok := rest.PrincipalOf(req.Extra.TokenInfo); ok {
			return p, nil
		}
	}
	return service.Principal{}, nil
}

func (t *tools) baseURL(req *sdk.CallToolRequest) string {
	if req.Extra != nil {
		if b := req.Extra.Header.Get(baseURLHeader); b != "" {
			return b
		}
	}
	if t.d.FallbackBaseURL != "" {
		return t.d.FallbackBaseURL
	}
	return "http://127.0.0.1:8484"
}

// result returns v as JSON text (for clients without structured content) and structured content.
func result(v any) (*sdk.CallToolResult, any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return ToolError(err), nil, nil
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(b)}}, StructuredContent: v}, nil, nil
}

func (t *tools) handshake(ctx context.Context, req *sdk.CallToolRequest, in handshakeInput) (*sdk.CallToolResult, any, error) {
	p, _ := t.principal(ctx, req, "")
	res, err := t.d.Handshake.Handshake(ctx, p, service.HandshakeInput(in))
	if err != nil {
		return ToolError(err), nil, nil
	}
	v := rest.HandshakeViewOf(res)
	if p.Kind == service.AgentPrincipal && p.AccountID == 0 {
		// An approved agent needs no project token, so none is handed out (FR-097); the admin can
		// issue one on the website for REST use.
		v.Token, v.CredentialFile, v.CredentialFileContent, v.GitignoreLine = "", "", "", ""
		v.NextSteps = "Registered. This connection is authorized, so no token is needed: pass project=\"" + res.Project.Name +
			"\" to the tools. Next, run the release setup: call release_policy with this project and follow it."
	}
	return result(v)
}

func (t *tools) prepare(ctx context.Context, req *sdk.CallToolRequest, in prepareInput) (*sdk.CallToolResult, any, error) {
	p, err := t.principal(ctx, req, in.ProjectToken)
	if err != nil {
		return ToolError(err), nil, nil
	}
	project := in.Project
	if p.Kind == service.ProjectPrincipal && project == "" {
		project = p.ProjectName
	}
	res, err := t.d.Publish.Prepare(ctx, p, project, rest.PrepareFiles(in.Files), t.baseURL(req))
	if err != nil {
		return ToolError(err), nil, nil
	}
	return result(rest.PrepareViewOf(res))
}

func (t *tools) commit(ctx context.Context, req *sdk.CallToolRequest, in commitInput) (*sdk.CallToolResult, any, error) {
	p, err := t.principal(ctx, req, in.ProjectToken)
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
	return result(map[string]any{"version": v, "url": t.baseURL(req) + v.WebPath})
}

func (t *tools) abort(ctx context.Context, req *sdk.CallToolRequest, in abortInput) (*sdk.CallToolResult, any, error) {
	p, err := t.principal(ctx, req, in.ProjectToken)
	if err != nil {
		return ToolError(err), nil, nil
	}
	if err := t.d.Publish.Abort(ctx, p, in.SessionID); err != nil {
		return ToolError(err), nil, nil
	}
	return result(map[string]any{"aborted": in.SessionID})
}

func (t *tools) listProjects(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, any, error) {
	list, err := t.d.Browse.ListProjects(ctx, service.Principal{}, false)
	if err != nil {
		return ToolError(err), nil, nil
	}
	items := make([]rest.ProjectView, len(list))
	for i, p := range list {
		items[i] = rest.ProjectViewOf(p)
	}
	return result(map[string]any{"projects": items})
}

func (t *tools) listVersions(ctx context.Context, _ *sdk.CallToolRequest, in listVersionsInput) (*sdk.CallToolResult, any, error) {
	page, err := t.d.Browse.ListVersions(ctx, service.Principal{}, in.Project, service.VersionQuery{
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

func (t *tools) getVersion(ctx context.Context, _ *sdk.CallToolRequest, in getVersionInput) (*sdk.CallToolResult, any, error) {
	rec, err := t.d.Browse.GetVersion(ctx, service.Principal{}, in.Project, in.Version)
	if err != nil {
		return ToolError(err), nil, nil
	}
	v := rest.VersionViewOf(rec, true)
	v.ChangelogHTML = ""
	return result(v)
}
