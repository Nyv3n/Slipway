package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
	"publishermcp/internal/transport/rest"
)

type lifecycleInput struct {
	ProjectToken string `json:"project_token,omitempty"`
	Version      string `json:"version"`
	Project      string `json:"project,omitempty" jsonschema:"Project name; required unless you pass a project token (which implies its project)."`
}

const descLifecycleVersion = "Exact version to change (build metadata after `+` is ignored for lookup): " + descVersionGrammar

// RegisterLifecycleTools registers the User Story 6 version tools (yank, unyank, delete, restore).
func RegisterLifecycleTools(s *Server, d Deps) {
	t := &tools{d: d}
	srv := s.SDK()
	schema := func() any {
		return schemaFor[lifecycleInput](map[string]string{"project_token": descProjectToken, "version": descLifecycleVersion})
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name:  "yank_version",
		Title: "Yank version",
		Description: "Hide a version from listings and \"latest\" without deleting it (e.g. a broken build); it stays " +
			"downloadable by exact version and is marked yanked. Reversible with unyank_version. Prefer this over " +
			"delete_version for \"hide this build\".",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true, OpenWorldHint: boolPtr(false)},
		InputSchema: schema(),
	}, t.lifecycle(domain.ActionYank))
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "unyank_version",
		Title:       "Unyank version",
		Description: "Make a yanked version visible in listings and \"latest\" again.",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true, OpenWorldHint: boolPtr(false)},
		InputSchema: schema(),
	}, t.lifecycle(domain.ActionUnyank))
	sdk.AddTool(srv, &sdk.Tool{
		Name:  "delete_version",
		Title: "Delete version (to trash)",
		Description: "Move a version to the trash: it disappears for everyone and is removed permanently at `purge_at` " +
			"(trash period, default 14 days) unless restored with restore_version before then. Ask the user first.",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(true), IdempotentHint: true, OpenWorldHint: boolPtr(false)},
		InputSchema: schema(),
	}, t.lifecycle(domain.ActionTrash))
	sdk.AddTool(srv, &sdk.Tool{
		Name:        "restore_version",
		Title:       "Restore version",
		Description: "Restore a version from the trash to the state it had before (published or yanked).",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true, OpenWorldHint: boolPtr(false)},
		InputSchema: schema(),
	}, t.lifecycle(domain.ActionRestore))
}

func (t *tools) lifecycle(action string) func(context.Context, *sdk.CallToolRequest, lifecycleInput) (*sdk.CallToolResult, any, error) {
	return func(ctx context.Context, req *sdk.CallToolRequest, in lifecycleInput) (*sdk.CallToolResult, any, error) {
		p, err := t.principal(ctx, req, in.ProjectToken)
		if err != nil {
			return ToolError(err), nil, nil
		}
		project := in.Project
		if p.Kind == service.ProjectPrincipal && project == "" {
			project = p.ProjectName
		}
		rec, err := t.d.Lifecycle.ChangeVersion(ctx, p, project, in.Version, action)
		if err != nil {
			return ToolError(err), nil, nil
		}
		v := rest.VersionViewOf(rec, false)
		return result(v)
	}
}
