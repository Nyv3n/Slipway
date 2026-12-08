package mcp

import (
	"context"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
	"publishermcp/internal/transport/rest"
)

type changelogGuideInput struct {
	ProjectToken string `json:"project_token,omitempty"`
	Project      string `json:"project,omitempty" jsonschema:"Project name. Only needed without a project token (the token implies its project)."`
}

type updateGuideInput struct {
	ProjectToken string `json:"project_token"`
	Scope        string `json:"scope"`
	BaseRev      int    `json:"base_rev" jsonschema:"Head revision of the scope you based the edit on: project_rev or global_rev from changelog_guide (0 if the scope has no revision yet). Stale values are rejected; then fetch the guide again and reapply your change."`
	Text         string `json:"text" jsonschema:"The complete new rules of the scope in Markdown (replaces the previous text; empty clears the rules). Start from project_rules or global_rules returned by changelog_guide and change only what the user asked for. At most 32 KiB."`
	Note         string `json:"note,omitempty" jsonschema:"Optional one-line summary of the change, at most 200 characters, e.g. Always mention config keys."`
	Project      string `json:"project,omitempty" jsonschema:"Project name for scope project. Only needed with the admin token."`
}

const descGuideScope = "Which rules to change. `project`: rules for this project only (the default choice for any " +
	"feedback about this project's changelogs). `global`: rules for ALL projects of the user. Use `global` ONLY when " +
	"the user explicitly asked for a rule that applies to all projects; never decide that on your own."

// RegisterGuideTools registers the User Story 3 tools.
func RegisterGuideTools(s *Server, d Deps) {
	t := &tools{d: d}
	srv := s.SDK()

	sdk.AddTool(srv, &sdk.Tool{
		Name: "changelog_guide", Title: "Get changelog guide",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPtr(false)},
		Description: "Get the changelog guide to follow when writing a changelog for this project: the built-in " +
			"default guide, the user's global rules and the project's rules, merged in that order with precedence " +
			"project > global > default. Call it before every changelog you write. The structured result also returns " +
			"the raw rules and head revisions (global_rev, project_rev) needed by update_changelog_guide.",
		InputSchema: schemaFor[changelogGuideInput](map[string]string{"project_token": descProjectToken}),
	}, t.changelogGuide)

	scopeSchema := schemaFor[updateGuideInput](map[string]string{"project_token": descProjectToken, "scope": descGuideScope})
	scopeSchema.Properties["scope"].Enum = []any{"project", "global"}
	sdk.AddTool(srv, &sdk.Tool{
		Name: "update_changelog_guide", Title: "Update changelog guide rules",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: false, OpenWorldHint: boolPtr(false)},
		Description: "Record lasting changelog feedback from the user as a guide rule, e.g. \"always mention config keys\". " +
			"Creates a new revision of the project's (or, only on explicit request, the global) rules; earlier revisions " +
			"stay viewable. Only call this when the user gives feedback meant for future changelogs, not for one-off fixes.",
		InputSchema: scopeSchema,
	}, t.updateGuide)
}

func (t *tools) changelogGuide(ctx context.Context, _ *sdk.CallToolRequest, in changelogGuideInput) (*sdk.CallToolResult, any, error) {
	project := strings.TrimSpace(in.Project)
	if in.ProjectToken != "" {
		p, err := t.principal(ctx, in.ProjectToken)
		if err != nil {
			return ToolError(err), nil, nil
		}
		if p.Kind == service.ProjectPrincipal {
			project = p.ProjectName
		}
	}
	g, err := t.d.Guide.Merged(ctx, project)
	if err != nil {
		return ToolError(err), nil, nil
	}
	revs := "Head revisions: global_rev " + strconv.Itoa(g.GlobalRev)
	if project != "" {
		revs += ", project_rev " + strconv.Itoa(g.ProjectRev)
	}
	return &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: g.Text + "\n---\n" + revs + " (base_rev for update_changelog_guide).\n"}},
		StructuredContent: rest.GuideViewOf(g),
	}, nil, nil
}

func (t *tools) updateGuide(ctx context.Context, _ *sdk.CallToolRequest, in updateGuideInput) (*sdk.CallToolResult, any, error) {
	p, err := t.principal(ctx, in.ProjectToken)
	if err != nil {
		return ToolError(err), nil, nil
	}
	var scope string
	switch in.Scope {
	case "global":
		scope = domain.GuideScopeGlobal
	case "project":
		project := strings.TrimSpace(in.Project)
		if p.Kind == service.ProjectPrincipal {
			if project != "" && project != p.ProjectName {
				return ToolError(domain.Forbidden("This token belongs to another project; it may only change project '" +
					p.ProjectName + "'.")), nil, nil
			}
			project = p.ProjectName
		}
		if project == "" {
			return ToolError(domain.Invalid(domain.ProblemInvalidInput, domain.RuleGuideScope, "project", "",
				"project is required for scope project when using the admin token.")), nil, nil
		}
		scope = domain.ProjectGuideScope(project)
	default:
		return ToolError(domain.Invalid(domain.ProblemInvalidInput, domain.RuleGuideScope, "scope", in.Scope,
			"scope must be project or global.")), nil, nil
	}
	g, err := t.d.Guide.Update(ctx, p, service.GuideUpdate{Scope: scope, BaseRev: in.BaseRev, Text: in.Text, Note: in.Note})
	if err != nil {
		return ToolError(err), nil, nil
	}
	return result(rest.GuideRevisionViewOf(g, false))
}
