package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"publishermcp/internal/domain"
)

// RegisterPrompts registers the user-invoked prompts (slash commands in clients).
func RegisterPrompts(s *Server) {
	srv := s.SDK()
	srv.AddPrompt(&sdk.Prompt{
		Name:  "write_changelog",
		Title: "Write changelog",
		Description: "Draft a changelog for the project's next version from the changes since a git ref, " +
			"following the project's changelog guide, and preview it for your acceptance.",
		Arguments: []*sdk.PromptArgument{
			{Name: "project", Description: "Project name as registered with the publisher.", Required: true},
			{Name: "since", Description: "Git ref to compare against. Default: the newest checkpoint from changelog_guide that is an ancestor of HEAD."},
		},
	}, writeChangelogPrompt)

	srv.AddPrompt(&sdk.Prompt{
		Name:        "publish",
		Title:       "Publish a version",
		Description: "Run the whole publish workflow: build, changelog with review, upload and publish.",
		Arguments: []*sdk.PromptArgument{
			{Name: "project", Description: "Project name as registered with the publisher.", Required: true},
			{Name: "version", Description: "Version to publish; if omitted, propose one and ask."},
		},
	}, publishPrompt)
}

func promptProject(req *sdk.GetPromptRequest) (string, error) {
	p := strings.TrimSpace(req.Params.Arguments["project"])
	if err := domain.ValidateProjectName(p); err != nil {
		return "", err
	}
	return p, nil
}

func userPrompt(description, text string) *sdk.GetPromptResult {
	return &sdk.GetPromptResult{Description: description, Messages: []*sdk.PromptMessage{
		{Role: "user", Content: &sdk.TextContent{Text: text}},
	}}
}

func writeChangelogPrompt(_ context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
	project, err := promptProject(req)
	if err != nil {
		return nil, err
	}
	since := strings.TrimSpace(req.Params.Arguments["since"])
	if since == "" {
		since = "the newest checkpoint listed by `changelog_guide` that is an ancestor of HEAD (see its instructions)"
	} else {
		since = "`" + since + "`"
	}
	return userPrompt("Write a changelog for "+project, fmt.Sprintf(
		"Write the changelog for the next version of the publisher project %q.\n\n"+
			"1. Call `changelog_guide` with the project token from `.publisher/credentials` and follow its rules.\n"+
			"2. Inspect what changed since %s (commits and diffs), focusing on what users notice.\n"+
			"3. Draft the changelog per `publisher://rules/changelog-format` (Keep a Changelog sections, for users).\n"+
			"4. Call `preview_changelog`, show me the rendered Markdown and wait for my acceptance or change requests.\n"+
			"Do not publish anything.", project, since)), nil
}

func publishPrompt(_ context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
	project, err := promptProject(req)
	if err != nil {
		return nil, err
	}
	version := strings.TrimSpace(req.Params.Arguments["version"])
	versionStep := "Propose the next version per `publisher://rules/versioning`, check it with `validate_version` and ask me to confirm it."
	if version != "" {
		versionStep = fmt.Sprintf("Use version `%s`; check it with `validate_version` first and apply any suggestion only after asking me.", version)
	}
	return userPrompt("Publish "+project, fmt.Sprintf(
		"Publish a new version of the project %q with PublisherMCP, following `publisher://rules/workflow`.\n\n"+
			"1. If `.publisher/credentials` is missing, call `handshake` and store the credential as instructed, then run the "+
			"release setup from `release_policy` if it is not configured.\n"+
			"2. %s\n"+
			"3. Build the artifact.\n"+
			"4. Write the changelog: `changelog_guide`, draft, `preview_changelog`; show it to me and wait for acceptance "+
			"(skip waiting only in auto mode).\n"+
			"5. `publish_prepare`, run the returned upload commands, `publish_commit` with `source` (`git rev-parse HEAD`, "+
			"uncommitted changes from `git status --porcelain`).\n"+
			"6. Tell me the version URL.", project, versionStep)), nil
}
