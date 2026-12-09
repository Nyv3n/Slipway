package mcp

import (
	"context"
	"strconv"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
	"publishermcp/internal/transport/rest"
)

type changelogGuideInput struct {
	ProjectToken string `json:"project_token,omitempty"`
	Project      string `json:"project,omitempty" jsonschema:"Project name. Required unless you pass a project token (the token implies its project)."`
}

type updateGuideInput struct {
	ProjectToken string `json:"project_token,omitempty"`
	Scope        string `json:"scope"`
	BaseRev      int    `json:"base_rev" jsonschema:"Head revision of the scope you based the edit on: project_rev or global_rev from changelog_guide (0 if the scope has no revision yet). Stale values are rejected; then fetch the guide again and reapply your change."`
	Text         string `json:"text" jsonschema:"The complete new rules of the scope in Markdown (replaces the previous text; empty clears the rules). Start from project_rules or global_rules returned by changelog_guide and change only what the user asked for. At most 32 KiB."`
	Note         string `json:"note,omitempty" jsonschema:"Optional one-line summary of the change, at most 200 characters, e.g. Always mention config keys."`
	Project      string `json:"project,omitempty" jsonschema:"Project name for scope project. Required unless you pass a project token."`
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
			"project > global > default. Call it before every changelog you write. It also lists the project's " +
			"checkpoints (published versions with the commit each was built from): write the changelog from the git " +
			"commits since the newest checkpoint that is an ancestor of HEAD, on your own. The structured result also " +
			"returns the raw rules and head revisions (global_rev, project_rev) needed by update_changelog_guide.",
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

func (t *tools) changelogGuide(ctx context.Context, req *sdk.CallToolRequest, in changelogGuideInput) (*sdk.CallToolResult, any, error) {
	project := strings.TrimSpace(in.Project)
	if in.ProjectToken != "" {
		p, err := t.principal(ctx, req, in.ProjectToken)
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
	text := g.Text + "\n---\n" + revs + " (base_rev for update_changelog_guide).\n"
	if project != "" {
		text += checkpointText(g.Checkpoints)
	}
	return &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: text}},
		StructuredContent: rest.GuideViewOf(g),
	}, nil, nil
}

// checkpointText tells the agent which changes the changelog covers (FR-058), written to be followed
// without user input.
func checkpointText(cps []domain.Checkpoint) string {
	var b strings.Builder
	b.WriteString("\n## What this changelog covers\n\n")
	if len(cps) == 0 {
		b.WriteString("No checkpoints yet: no published version of this project recorded its commit. If nothing was " +
			"published before, this is the first release: describe what the project offers to its users. Otherwise " +
			"describe the changes since the latest published version (list_versions shows its date).\n")
	} else {
		b.WriteString("Checkpoints, newest first (version, commit it was built from, publish time):\n")
		for _, c := range cps {
			b.WriteString("- " + c.Version + "  " + c.Source.Commit + "  " + c.PublishedAt.UTC().Format(time.RFC3339))
			if c.Source.Dirty {
				b.WriteString("  (built with uncommitted changes)")
			}
			b.WriteString("\n")
		}
		b.WriteString("\nDo this yourself, without asking the user: take the first checkpoint whose commit is an " +
			"ancestor of HEAD (`git merge-base --is-ancestor <commit> HEAD` exits 0) and write the changelog from " +
			"`git log --no-merges <commit>..HEAD` plus uncommitted changes (`git status --porcelain`, `git diff HEAD`). " +
			"If that checkpoint was built with uncommitted changes, leave out what it already shipped. If no " +
			"checkpoint is an ancestor (history rewritten, other branch), use the commits since the newest " +
			"checkpoint's publish time (`git log --since=<time>`).\n")
	}
	b.WriteString("When committing, pass `source` to publish_commit: `git rev-parse HEAD` and whether " +
		"`git status --porcelain` printed anything (omit it only without git).\n")
	return b.String()
}

func (t *tools) updateGuide(ctx context.Context, req *sdk.CallToolRequest, in updateGuideInput) (*sdk.CallToolResult, any, error) {
	p, err := t.principal(ctx, req, in.ProjectToken)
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
