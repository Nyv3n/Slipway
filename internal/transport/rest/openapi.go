package rest

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Access levels of an operation (contracts/rest-api.md, Authentication).
const (
	accessPublic  = "public"  // no token
	accessProject = "project" // project token of that project, or the admin token
	accessAdmin   = "admin"   // admin token
	accessAgent   = "agent"   // any project token, an approved agent or the admin token
	accessUpload  = "upload"  // upload token in the ?t= query parameter
	// Hosted service (FR-105-FR-108).
	accessSignedIn   = "signed-in"  // a signed-in person (session cookie)
	accessReader     = "reader"     // anyone who may read the project
	accessMaintainer = "maintainer" // a maintainer of the project or an admin
)

type routeDoc struct {
	summary string
	access  string
}

// routeDocs documents every route; the OpenAPI document is generated from the registered routes
// plus this table, so a route cannot be served without appearing in it (a missing entry yields an
// operation without summary, which the contract test rejects).
var routeDocs = map[string]routeDoc{
	"GET /api/v1/healthz":      {"Liveness", accessPublic},
	"GET /api/v1/readyz":       {"Readiness (database reachable)", accessPublic},
	"GET /api/v1/whoami":       {"Who the bearer token authenticates as", accessPublic},
	"GET /api/v1/openapi.json": {"This OpenAPI document", accessPublic},
	"GET /api/v1/rules/{topic}": {"Rules document (versioning, changelog-format, workflow) as Markdown",
		accessPublic},
	"POST /api/v1/preview/version":   {"Validate a version and check whether it exists", accessPublic},
	"POST /api/v1/preview/changelog": {"Validate and render a changelog without publishing", accessPublic},

	"GET /api/v1/projects":                                           {"List projects with latest release and pre-releases", accessPublic},
	"POST /api/v1/projects":                                          {"Handshake: register a project and receive its token once", accessPublic},
	"GET /api/v1/projects/{project}":                                 {"Project detail", accessPublic},
	"PATCH /api/v1/projects/{project}":                               {"Change display name or description (admin) or visibility (maintainer)", accessMaintainer},
	"DELETE /api/v1/projects/{project}":                              {"Move a project to the trash and revoke its token", accessAdmin},
	"POST /api/v1/projects/{project}/restore":                        {"Restore a trashed project with a new token", accessAdmin},
	"POST /api/v1/projects/{project}/token":                          {"Rotate the project token (old token invalid at once)", accessAdmin},
	"DELETE /api/v1/projects/{project}/token":                        {"Revoke the project token", accessAdmin},
	"GET /api/v1/projects/{project}/versions":                        {"List versions, newest first", accessPublic},
	"GET /api/v1/projects/{project}/versions/{version}":              {"Version with files and changelog", accessPublic},
	"DELETE /api/v1/projects/{project}/versions/{version}":           {"Move a version to the trash (admin: ?purge=true deletes now)", accessProject},
	"GET /api/v1/projects/{project}/versions/{version}/changelog":    {"Changelog as Markdown, text or JSON (?format=)", accessPublic},
	"GET /api/v1/projects/{project}/versions/{version}/files/{file}": {"Download a file (Range, ETag, Repr-Digest)", accessPublic},
	"POST /api/v1/projects/{project}/versions/{version}/yank":        {"Yank a version", accessProject},
	"POST /api/v1/projects/{project}/versions/{version}/unyank":      {"Unyank a version", accessProject},
	"POST /api/v1/projects/{project}/versions/{version}/restore":     {"Restore a version from the trash", accessProject},
	"POST /api/v1/projects/{project}/uploads":                        {"Open an upload session (publish step 1)", accessProject},
	"GET /api/v1/projects/{project}/settings":                        {"Project setting overrides", accessAdmin},
	"GET /api/v1/projects/{project}/release-policy":                  {"Project release policy", accessPublic},
	"GET /api/v1/release-triggers":                                   {"Release trigger catalog with author and usage", accessPublic},
	"POST /api/v1/release-triggers":                                  {"Add a custom release trigger", accessAgent},
	"PATCH /api/v1/release-triggers/{name}":                          {"Change a custom release trigger's description", accessAdmin},
	"DELETE /api/v1/release-triggers/{name}":                         {"Delete an unused custom release trigger", accessAdmin},
	"GET /api/v1/oauth/request":                                      {"Validate an agent authorization request (consent page)", accessSignedIn},
	"POST /api/v1/oauth/approve":                                     {"Approve an agent authorization request", accessSignedIn},
	"POST /api/v1/oauth/deny":                                        {"Deny an agent authorization request", accessSignedIn},
	"GET /api/v1/agents":                                             {"Your approved agents (admins: all)", accessSignedIn},
	"DELETE /api/v1/agents/{id}":                                     {"Revoke an agent (owner or admin)", accessSignedIn},
	"GET /api/v1/me":                                                 {"The signed-in person with project roles", accessSignedIn},
	"GET /api/v1/users":                                              {"Accounts", accessAdmin},
	"PATCH /api/v1/users/{id}":                                       {"Grant or remove admin, disable or enable an account", accessAdmin},
	"GET /api/v1/users/orphaned-projects":                            {"Projects without an active maintainer", accessAdmin},
	"GET /api/v1/projects/{project}/members":                         {"Members and pending invitations", accessReader},
	"POST /api/v1/projects/{project}/members":                        {"Add a member by email (pending until first sign-in)", accessMaintainer},
	"PATCH /api/v1/projects/{project}/members/{member}":              {"Change a member's role", accessMaintainer},
	"DELETE /api/v1/projects/{project}/members/{member}":             {"Remove a member or invitation", accessMaintainer},
	"GET /api/v1/projects/{project}/deploy-tokens":                   {"Active deploy tokens", accessMaintainer},
	"POST /api/v1/projects/{project}/deploy-tokens":                  {"Create a deploy token (shown once)", accessMaintainer},
	"DELETE /api/v1/projects/{project}/deploy-tokens/{id}":           {"Revoke a deploy token", accessMaintainer},
	"PUT /api/v1/projects/{project}/release-policy":                  {"Set the project release policy", accessProject},
	"PUT /api/v1/projects/{project}/settings":                        {"Replace project setting overrides", accessAdmin},
	"DELETE /api/v1/projects/{project}/settings":                     {"Remove all project setting overrides", accessAdmin},

	"PUT /api/v1/uploads/{session}/files/{file}": {"Stream one declared file", accessUpload},
	"DELETE /api/v1/uploads/{session}":           {"Abort an upload session", accessProject},
	"POST /api/v1/uploads/{session}/commit":      {"Publish the uploaded files as a version (publish step 2)", accessProject},

	"GET /api/v1/guide":                         {"Merged changelog guide (?project=) with layer texts and head revisions", accessPublic},
	"PUT /api/v1/guide/{scope}":                 {"New guide revision (scope global or project:<name>)", accessProject},
	"GET /api/v1/guide/{scope}/revisions":       {"Guide revisions, newest first", accessPublic},
	"GET /api/v1/guide/{scope}/revisions/{rev}": {"One guide revision (?diff_from= adds a diff)", accessPublic},
	"GET /api/v1/events":                        {"Events after a position", accessPublic},
	"GET /api/v1/events/stream":                 {"Live events (Server-Sent Events)", accessPublic},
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
	"POST /api/v1/admin/token":                  {"Rotate the admin token (refused when set by env or file)", accessAdmin},
}

var pathParam = regexp.MustCompile(`\{([a-z]+)\}`)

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
				case accessSignedIn:
					op["security"] = []any{map[string]any{"session": []any{}}}
				case accessReader, accessMaintainer:
					op["security"] = []any{map[string]any{"session": []any{}}, map[string]any{"bearer": []any{}}}
				default:
					op["security"] = []any{map[string]any{"bearer": []any{}}}
				}
			}
			matches := pathParam.FindAllStringSubmatch(path, -1)
			params := make([]any, 0, len(matches))
			for _, m := range matches {
				params = append(params, map[string]any{"name": m[1], "in": "path", "required": true,
					"schema": map[string]any{"type": "string"}})
			}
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
			"info": map[string]any{"title": "PublisherMCP REST API", "version": "1",
				"description": "Publishes, versions and indexes artifacts with changelogs. Errors are RFC 9457 problem documents."},
			"servers": []any{map[string]any{"url": "/api/v1"}},
			"paths":   paths,
			"components": map[string]any{
				"securitySchemes": map[string]any{
					"bearer":      map[string]any{"type": "http", "scheme": "bearer", "description": "Deploy token (pmd_), project token (pmp_) or admin token (pma_)."},
					"session":     map[string]any{"type": "apiKey", "in": "cookie", "name": sessionCookie, "description": "Session of a signed-in person (set by /auth/callback)."},
					"uploadToken": map[string]any{"type": "apiKey", "in": "query", "name": "t", "description": "Upload token (pmu_) from the upload link."},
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
