package mcp

import (
	"context"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"publishermcp/internal/domain"
	"publishermcp/internal/rules"
	"publishermcp/internal/transport/rest"
)

type getRulesInput struct {
	Topic string `json:"topic" jsonschema:"Which document: versioning, changelog_format or workflow."`
}

type validateVersionInput struct {
	Version string `json:"version"`
	Project string `json:"project,omitempty" jsonschema:"Optional project name: also checks whether the version is still unused there."`
}

type previewChangelogInput struct {
	Changelog changelogInput `json:"changelog"`
}

// RegisterRulesTools registers the User Story 2 tools and the rules resources.
func RegisterRulesTools(s *Server, d Deps) {
	t := &tools{d: d}
	srv := s.SDK()
	readOnly := &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPtr(false)}

	topics := make([]string, 0, len(rules.Topics()))
	for _, tp := range rules.Topics() {
		topics = append(topics, tp.Name)
	}
	rulesSchema := schemaFor[getRulesInput](nil)
	rulesSchema.Properties["topic"].Enum = []any{}
	for _, name := range topics {
		rulesSchema.Properties["topic"].Enum = append(rulesSchema.Properties["topic"].Enum, name)
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name: "get_rules", Title: "Get rules", Annotations: readOnly, InputSchema: rulesSchema,
		Description: "Read a rules document as Markdown: versioning (version format, ordering, examples), " +
			"changelog_format (sections, limits, formatting) or workflow (all steps from handshake to publish). " +
			"The same texts are available as resources publisher://rules/*.",
	}, t.getRules)

	sdk.AddTool(srv, &sdk.Tool{
		Name: "validate_version", Title: "Validate version", Annotations: readOnly,
		InputSchema: schemaFor[validateVersionInput](map[string]string{"version": descVersion}),
		Description: "Check a version string before publishing. Returns whether it is valid, its normalized form, " +
			"whether it already exists in the project, and a suggested correction (or the next free version).",
	}, t.validateVersion)

	sdk.AddTool(srv, &sdk.Tool{
		Name: "preview_changelog", Title: "Preview changelog", Annotations: readOnly,
		InputSchema: schemaFor[previewChangelogInput](map[string]string{"changelog": descChangelog}),
		Description: "Validate a changelog and render it exactly as it will be published. Show the returned Markdown " +
			"to the user and wait for acceptance before publishing (unless the user runs you in auto mode). " +
			"Invalid changelogs return errors naming the rule and a suggested fix.",
	}, t.previewChangelog)

	for _, tp := range rules.Topics() {
		addTextResource(srv, "publisher://rules/"+tp.Path, tp.Name, tp.Title, tp.Text)
	}
	addTextResource(srv, "publisher://guide/default", "guide_default", "Default changelog guide", rules.DefaultGuide())
}

func addTextResource(srv *sdk.Server, uri, name, title, text string) {
	srv.AddResource(&sdk.Resource{URI: uri, Name: name, Title: title, MIMEType: "text/markdown", Size: int64(len(text))},
		func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
			return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: uri, MIMEType: "text/markdown", Text: text}}}, nil
		})
}

func (t *tools) getRules(_ context.Context, _ *sdk.CallToolRequest, in getRulesInput) (*sdk.CallToolResult, any, error) {
	tp, ok := rules.ByName(strings.TrimSpace(in.Topic))
	if !ok {
		return ToolError(domain.Invalid(domain.ProblemInvalidInput, "rules.topic", "topic", in.Topic,
			"topic must be versioning, changelog_format or workflow.")), nil, nil
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: tp.Text}}}, nil, nil
}

func (t *tools) validateVersion(ctx context.Context, req *sdk.CallToolRequest, in validateVersionInput) (*sdk.CallToolResult, any, error) {
	p, _ := t.principal(req)
	c, err := t.d.Preview.Version(ctx, p, in.Project, in.Version)
	if err != nil {
		return ToolError(err), nil, nil
	}
	return result(rest.VersionCheckViewOf(c))
}

func (t *tools) previewChangelog(_ context.Context, _ *sdk.CallToolRequest, in previewChangelogInput) (*sdk.CallToolResult, any, error) {
	cl, err := in.Changelog.toDomain()
	if err != nil {
		return ToolError(err), nil, nil
	}
	out, err := t.d.Preview.Changelog(cl)
	if err != nil {
		return ToolError(err), nil, nil
	}
	return &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: out.Markdown}},
		StructuredContent: rest.ChangelogPreviewView{Markdown: out.Markdown, Text: out.Text},
	}, nil, nil
}
