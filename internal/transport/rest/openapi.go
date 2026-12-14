package rest

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Access levels of an operation. REST callers are signed-in
// people (session cookie), deploy tokens and the break-glass admin token.
const (
	accessPublic        = "public"        // no credentials (health checks only)
	accessUpload        = "upload"        // upload token in the ?t= query parameter
	accessAuthenticated = "authenticated" // any caller; results limited to the projects it may read
	accessSignedIn      = "signed-in"     // a signed-in person
	accessPerson        = "person"        // a person's website session only; agents and tokens refused
	accessReader        = "reader"        // anyone who may read the project
	accessPublisher     = "publisher"     // maintainers, and 'publish' deploy tokens of the project
	accessMaintainer    = "maintainer"    // maintainers of the project and admins
	accessAdmin         = "admin"         // admins and the break-glass token
)

type routeDoc struct {
	summary string
	access  string
}

// routeDocs documents every route; the OpenAPI document is generated from the registered routes
// plus this table, so a route cannot be served without appearing in it (a missing entry yields an
// operation without summary, which the contract test rejects). The access level also decides
// whether anonymous callers reach the handler (HandleFunc).
var routeDocs = map[string]routeDoc{
	"GET /api/v1/healthz":            {"Liveness", accessPublic},
	"GET /api/v1/readyz":             {"Readiness (database reachable)", accessPublic},
	"GET /api/v1/openapi.json":       {"This OpenAPI document", accessAuthenticated},
	"GET /api/v1/rules/{topic}":      {"Rules document (versioning, changelog-format, workflow) as Markdown", accessAuthenticated},
	"POST /api/v1/preview/version":   {"Validate a version and check whether it exists", accessAuthenticated},
	"POST /api/v1/preview/changelog": {"Validate and render a changelog without publishing", accessAuthenticated},

	"GET /api/v1/projects":                                                          {"List the projects you may read, searched, filtered, sorted and paged, with latest release and pre-releases", accessAuthenticated},
	"PUT /api/v1/projects/{project}/pin":                                            {"Pin a project to the top of your own project list", accessPerson},
	"DELETE /api/v1/projects/{project}/pin":                                         {"Unpin a project", accessPerson},
	"POST /api/v1/projects":                                                         {"Handshake: register a project; you become its maintainer", accessSignedIn},
	"GET /api/v1/projects/{project}":                                                {"Project detail", accessReader},
	"PATCH /api/v1/projects/{project}":                                              {"Change display name or description (admin) or visibility (maintainer)", accessMaintainer},
	"DELETE /api/v1/projects/{project}":                                             {"Move a project to the trash", accessAdmin},
	"POST /api/v1/projects/{project}/restore":                                       {"Restore a trashed project", accessAdmin},
	"GET /api/v1/projects/{project}/versions":                                       {"List versions, newest first", accessReader},
	"GET /api/v1/projects/{project}/versions/{version}":                             {"Version with files and changelog", accessReader},
	"DELETE /api/v1/projects/{project}/versions/{version}":                          {"Move a version to the trash (admin: ?purge=true deletes now)", accessPublisher},
	"GET /api/v1/projects/{project}/versions/{version}/changelog":                   {"Changelog as Markdown, text or JSON (?format=)", accessReader},
	"POST /api/v1/projects/{project}/versions/{version}/files/{file}/download-link": {"Single-use 60-second download link for the clipboard helper", accessReader},
	"GET /api/v1/projects/{project}/versions/{version}/files/{file}":                {"Download a file (Range, ETag, Repr-Digest)", accessReader},
	"POST /api/v1/projects/{project}/versions/{version}/yank":                       {"Yank a version", accessPublisher},
	"POST /api/v1/projects/{project}/versions/{version}/unyank":                     {"Unyank a version", accessPublisher},
	"POST /api/v1/projects/{project}/versions/{version}/restore":                    {"Restore a version from the trash", accessPublisher},
	"POST /api/v1/projects/{project}/uploads":                                       {"Open an upload session (publish step 1)", accessPublisher},
	"GET /api/v1/projects/{project}/settings":                                       {"Project setting overrides", accessAdmin},
	"PUT /api/v1/projects/{project}/settings":                                       {"Replace project setting overrides", accessAdmin},
	"DELETE /api/v1/projects/{project}/settings":                                    {"Remove all project setting overrides", accessAdmin},
	"GET /api/v1/projects/{project}/release-policy":                                 {"Project release policy", accessReader},
	"PUT /api/v1/projects/{project}/release-policy":                                 {"Set the project release policy", accessMaintainer},
	"GET /api/v1/projects/{project}/audit":                                          {"The project's audit entries, newest first", accessReader},
	"GET /api/v1/projects/{project}/members":                                        {"Members and pending invitations", accessReader},
	"GET /api/v1/projects/{project}/member-candidates":                              {"Allow-listed people who can be added as members", accessMaintainer},
	"POST /api/v1/projects/{project}/members":                                       {"Add a member by email (pending until first sign-in)", accessMaintainer},
	"PATCH /api/v1/projects/{project}/members/{member}":                             {"Change a member's role", accessMaintainer},
	"DELETE /api/v1/projects/{project}/members/{member}":                            {"Remove a member or invitation", accessMaintainer},
	"GET /api/v1/projects/{project}/deploy-tokens":                                  {"Active deploy tokens", accessMaintainer},
	"POST /api/v1/projects/{project}/deploy-tokens":                                 {"Create a deploy token (shown once)", accessMaintainer},
	"DELETE /api/v1/projects/{project}/deploy-tokens/{id}":                          {"Revoke a deploy token", accessMaintainer},

	"GET /api/v1/release-triggers":           {"Release trigger catalog with author and usage", accessAuthenticated},
	"POST /api/v1/release-triggers":          {"Add a custom release trigger", accessSignedIn},
	"PATCH /api/v1/release-triggers/{name}":  {"Change a custom release trigger's description", accessAdmin},
	"DELETE /api/v1/release-triggers/{name}": {"Delete an unused custom release trigger", accessAdmin},

	"GET /api/v1/oauth/request":           {"Validate an agent authorization request (consent page)", accessSignedIn},
	"POST /api/v1/oauth/approve":          {"Approve an agent authorization request", accessSignedIn},
	"POST /api/v1/oauth/deny":             {"Deny an agent authorization request", accessSignedIn},
	"GET /api/v1/agents":                  {"Your approved agents", accessSignedIn},
	"DELETE /api/v1/agents/{id}":          {"Revoke one of your agents", accessSignedIn},
	"GET /api/v1/me":                      {"The signed-in person, the CSRF token for unsafe requests and project roles", accessSignedIn},
	"GET /api/v1/users/orphaned-projects": {"Projects without an active maintainer", accessAdmin},

	"GET /api/v1/allowlist":                        {"Who may sign in, with their accounts (?q=, ?cursor=)", accessAdmin},
	"POST /api/v1/allowlist":                       {"Allow a person to sign in by email", accessAdmin},
	"GET /api/v1/allowlist/{email}/impact":         {"What removing a person would end (sessions, agents, deploy tokens, device requests)", accessAdmin},
	"DELETE /api/v1/allowlist/{email}":             {"Remove a person: ends their sessions, agents and the credentials they created", accessAdmin},
	"POST /api/v1/allowlist/{email}/binding-reset": {"Let a person sign in once with a new identity-provider account", accessAdmin},
	"PATCH /api/v1/accounts/{id}":                  {"Grant or remove admin, disable or enable an account", accessAdmin},

	"PUT /api/v1/uploads/{session}/files/{file}": {"Stream one declared file", accessUpload},
	"DELETE /api/v1/uploads/{session}":           {"Abort an upload session", accessPublisher},
	"POST /api/v1/uploads/{session}/commit":      {"Publish the uploaded files as a version (publish step 2)", accessPublisher},

	"GET /api/v1/guide":                         {"Merged changelog guide (?project=) with layer texts and head revisions", accessAuthenticated},
	"PUT /api/v1/guide/{scope}":                 {"New guide revision (project:<name>: maintainers; global: admins)", accessMaintainer},
	"GET /api/v1/guide/{scope}/revisions":       {"Guide revisions, newest first", accessAuthenticated},
	"GET /api/v1/guide/{scope}/revisions/{rev}": {"One guide revision (?diff_from= adds a diff)", accessAuthenticated},
	"GET /api/v1/events":                        {"Events of the projects you may read, after a position", accessAuthenticated},
	"GET /api/v1/events/stream":                 {"Live events of the projects you may read (Server-Sent Events)", accessAuthenticated},
	"GET /api/v1/listeners":                     {"List listeners", accessAdmin},
	"POST /api/v1/listeners":                    {"Create a listener", accessAdmin},
	"GET /api/v1/listeners/{id}":                {"Listener detail", accessAdmin},
	"PUT /api/v1/listeners/{id}":                {"Update a listener", accessAdmin},
	"DELETE /api/v1/listeners/{id}":             {"Delete a listener", accessAdmin},
	"GET /api/v1/listeners/{id}/deliveries":     {"Delivery log of a listener", accessAdmin},
	"POST /api/v1/listeners/{id}/test":          {"Send a test event to a listener", accessAdmin},
	"POST /api/v1/listeners/preview":            {"Preview Discord messages for a draft format", accessAdmin},
	"POST /api/v1/deliveries/{id}/retry":        {"Retry a failed delivery", accessAdmin},
	"GET /api/v1/settings":                      {"Global settings", accessAdmin},
	"PUT /api/v1/settings":                      {"Replace global settings", accessAdmin},
	"GET /api/v1/trash":                         {"Trashed projects and versions", accessAdmin},
	"GET /api/v1/audit":                         {"Audit log, newest first", accessAdmin},
}

var pathParam = regexp.MustCompile(`\{([a-z]+)\}`)

// queryParams documents the query parameters of routes that take them.
var queryParams = map[string][]any{
	"GET /api/v1/projects": {
		queryParam("q", "string", "Text in the name, display name or description; any ASCII case, matched literally; at most 100 characters. Example: arena"),
		queryEnum("visibility", "Only projects with this visibility.", "internal", "private"),
		queryParam("mine", "boolean", "true: only projects where your person has a role (people and agents)."),
		queryParam("prerelease", "boolean", "true: only projects whose newest version is a pre-release newer than the latest release."),
		queryEnum("sort", "Order; default released (latest release first, unreleased projects last, newest created first).", "released", "name", "created"),
		queryEnum("pinned", "Signed-in people only. only: your pins in pin order (at most 50, unpaged); exclude: everything else.", "only", "exclude"),
		queryParam("limit", "integer", "Page size 1-100; default 30."),
		queryParam("cursor", "string", "next_cursor of the previous page with the same sort."),
		queryEnum("include", "Admins: also list trashed projects.", "trashed"),
	},
}

func queryParam(name, typ, desc string) any {
	return map[string]any{"name": name, "in": "query", "description": desc, "schema": map[string]any{"type": typ}}
}

func queryEnum(name, desc string, values ...string) any {
	return map[string]any{"name": name, "in": "query", "description": desc, "schema": map[string]any{"type": "string", "enum": values}}
}

type openAPI struct {
	once sync.Once
	body []byte
}

// document builds the OpenAPI 3.1 document from the registered routes.
func (a *API) openAPIDocument() []byte {
	a.openapi.once.Do(func() {
		paths := map[string]map[string]any{}
		routes := append([]string(nil), a.routes...)
		sort.Strings(routes)
		for _, pattern := range routes {
			method, full, ok := strings.Cut(pattern, " ")
			if !ok || !strings.HasPrefix(full, "/api/v1/") {
				continue
			}
			path := strings.TrimPrefix(full, "/api/v1")
			op := map[string]any{
				"operationId": operationID(method, path),
				"responses": map[string]any{
					"2XX":     map[string]any{"description": "Success"},
					"default": map[string]any{"$ref": "#/components/responses/Problem"},
				},
			}
			if doc, ok := routeDocs[pattern]; ok {
				op["summary"] = doc.summary
				op["x-access"] = doc.access
				switch doc.access {
				case accessPublic:
					op["security"] = []any{}
				case accessUpload:
					op["security"] = []any{map[string]any{"uploadToken": []any{}}}
				case accessSignedIn, accessPerson:
					op["security"] = []any{map[string]any{"session": []any{}}}
				default:
					op["security"] = []any{map[string]any{"session": []any{}}, map[string]any{"bearer": []any{}}}
				}
			}
			matches := pathParam.FindAllStringSubmatch(path, -1)
			params := make([]any, 0, len(matches))
			for _, m := range matches {
				params = append(params, map[string]any{"name": m[1], "in": "path", "required": true,
					"schema": map[string]any{"type": "string"}})
			}
			params = append(params, queryParams[pattern]...)
			if len(params) > 0 {
				op["parameters"] = params
			}
			if paths[path] == nil {
				paths[path] = map[string]any{}
			}
			paths[path][strings.ToLower(method)] = op
		}
		doc := map[string]any{
			"openapi": "3.1.0",
			"info": map[string]any{"title": "Slipway REST API", "version": "3.0.0",
				"description": "Publishes, versions and indexes artifacts with changelogs. Errors are RFC 9457 problem documents."},
			"servers": []any{map[string]any{"url": "/api/v1"}},
			"paths":   paths,
			"components": map[string]any{
				"securitySchemes": map[string]any{
					"bearer":      map[string]any{"type": "http", "scheme": "bearer", "description": "Deploy token (swd_) or the break-glass admin token."},
					"session":     map[string]any{"type": "apiKey", "in": "cookie", "name": "__Host-slipway_session", "description": "Session of a signed-in person (set by /auth/callback); unsafe requests also send X-CSRF-Token (from GET /me) and a matching Origin."},
					"uploadToken": map[string]any{"type": "apiKey", "in": "query", "name": "t", "description": "Upload token (swu_) from the upload link."},
				},
				"responses": map[string]any{
					"Problem": map[string]any{"description": "Problem document (application/problem+json)",
						"content": map[string]any{"application/problem+json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Problem"}}}},
				},
				"schemas": map[string]any{
					"Problem": map[string]any{"type": "object", "required": []any{"type", "title", "status"},
						"properties": map[string]any{
							"type": map[string]any{"type": "string"}, "title": map[string]any{"type": "string"},
							"status": map[string]any{"type": "integer"}, "detail": map[string]any{"type": "string"},
							"field": map[string]any{"type": "string"}, "rule": map[string]any{"type": "string"},
							"value": map[string]any{"type": "string"}, "suggestion": map[string]any{"type": "string"},
							"docs": map[string]any{"type": "string"},
						}},
				},
			},
		}
		b, err := json.Marshal(doc)
		if err != nil {
			panic(err) // static structure
		}
		a.openapi.body = b
	})
	return a.openapi.body
}

// operationID derives a stable id such as "post_projects_project_versions_version_yank".
func operationID(method, path string) string {
	r := strings.NewReplacer("/", "_", "{", "", "}", "", ".", "_", "-", "_")
	return strings.ToLower(method) + strings.TrimRight(r.Replace(path), "_")
}

func (a *API) registerOpenAPI() {
	a.HandleFunc("GET /api/v1/openapi.json", func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, err := w.Write(a.openAPIDocument())
		return err
	})
}
