package mcp

import (
	"context"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"publishermcp/internal/domain"
	"publishermcp/internal/rules"
	"publishermcp/internal/service"
	"publishermcp/internal/transport/rest"
)

type releasePolicyInput struct {
	ProjectToken string `json:"project_token,omitempty"`
	Project      string `json:"project,omitempty"`
}

type setReleasePolicyInput struct {
	ProjectToken string `json:"project_token,omitempty"`
	Project      string `json:"project,omitempty"`
	Trigger      string `json:"trigger"`
	Channel      string `json:"channel"`
	Review       bool   `json:"review"`
	Versioning   string `json:"versioning"`
}

// setupQuestions is the one-time release setup the agent runs with the user (FR-095).
const setupQuestions = "Release policy: not configured yet. Run the release setup now, once: ask the user these four " +
	"questions (offer the options; the first is the recommendation; if you had to guess the project, confirm it too), " +
	"then call set_release_policy with the answers " +
	"and add `agent_instructions` to the project's CLAUDE.md (or AGENTS.md if the project uses that), creating the " +
	"file if needed, and commit it. If no one can answer (unattended run), do not release on your own; do only what " +
	"you were asked.\n\n" +
	"1. When should new versions be released?\n" +
	"   - every_commit: automatically after every commit that changes what users get\n" +
	"   - version_change: automatically when the version in the build file changes\n" +
	"   - manual: only when I ask\n" +
	"2. Which channel should automatic releases use? beta (recommended during development), alpha, rc or release\n" +
	"3. Should the changelog wait for your approval before it is published?\n" +
	"   - no: publish directly\n" +
	"   - yes: show it to me first\n" +
	"4. How should the version number be chosen?\n" +
	"   - auto: the next version after the latest published one\n" +
	"   - build_file: the version in the build file\n"

// policyGuidance says what the policy means for the agent right now.
func policyGuidance(p domain.ReleasePolicy) string {
	var b strings.Builder
	review := "off"
	if p.Review {
		review = "on"
	}
	b.WriteString("Release policy (set by " + p.UpdatedBy + " at " + p.UpdatedAt.UTC().Format(time.RFC3339) + "): trigger " +
		p.Trigger + ", channel " + p.Channel + ", review " + review + ", versioning " + p.Versioning + ".\n\n")
	switch p.Trigger {
	case domain.ReleaseEveryCommit:
		b.WriteString("When: if commits since the latest published version change what users get (features, fixes, " +
			"behavior, configuration), release now, on your own, without asking. Commits that only touch docs, tests, CI " +
			"or invisible refactoring do not need a release. The checkpoints in changelog_guide show which commits are " +
			"unreleased.\n")
	case domain.ReleaseVersionChange:
		b.WriteString("When: release now, on your own, if the version in the build file (for example `version` in " +
			"build.gradle.kts, pom.xml, package.json) is not published yet (list_versions); otherwise do nothing.\n")
	default:
		b.WriteString("When: only when the user asks for a release. Do not release on your own.\n")
	}
	if p.Versioning == domain.VersioningBuildFile {
		b.WriteString("Version: the version in the build file. If it is already published, increase it in the build file " +
			"per publisher://rules/versioning, commit that, then build.\n")
	} else {
		b.WriteString("Version: the next version after the latest published one (list_versions), in channel " + p.Channel +
			": on the same line count up (1.0.0-beta.1 → 1.0.0-beta.2); otherwise increase per publisher://rules/versioning " +
			"for the kind of changes, then add the channel. Check it with validate_version. Update the build file's version " +
			"to match if it has one, and commit that.\n")
	}
	if p.Review {
		b.WriteString("Changelog: show the preview to the user and publish only after they accept.\n")
	} else {
		b.WriteString("Changelog: publish directly after preview_changelog validates it; do not wait for the user.\n")
	}
	return b.String()
}

type policyResult struct {
	Configured        bool                    `json:"configured"`
	Policy            *rest.ReleasePolicyView `json:"policy,omitempty"`
	Guidance          string                  `json:"guidance"`
	AgentInstructions string                  `json:"agent_instructions"`
}

// descProject names the project on authorized connections.
const descProject = "Project name, e.g. warp-signs. Required unless you pass a project token."

func (t *tools) policyResult(project string, pol domain.ReleasePolicy, ok bool) (*sdk.CallToolResult, any, error) {
	r := policyResult{Configured: ok, Guidance: setupQuestions, AgentInstructions: rules.AgentInstructions(project)}
	if ok {
		v := rest.ReleasePolicyViewOf(pol)
		r.Policy, r.Guidance = &v, policyGuidance(pol)
	}
	text := r.Guidance + "\n---\nagent_instructions (keep in CLAUDE.md/AGENTS.md):\n\n" + r.AgentInstructions
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}, StructuredContent: r}, nil, nil
}

// projectOf resolves the caller and the project: a project token implies its project, otherwise
// the project argument names it.
func (t *tools) projectOf(ctx context.Context, req *sdk.CallToolRequest, token, project string) (service.Principal, string, error) {
	p, err := t.principal(ctx, req, token)
	if err != nil {
		return p, "", err
	}
	project = strings.TrimSpace(project)
	if p.Kind == service.ProjectPrincipal {
		if project != "" && project != p.ProjectName {
			return p, "", domain.Forbidden("This token belongs to another project; it may only change project '" + p.ProjectName + "'.")
		}
		return p, p.ProjectName, nil
	}
	if project == "" {
		return p, "", domain.Invalid(domain.ProblemInvalidInput, domain.RuleReleasePolicy, "project", "",
			"Pass project: the project name (it is named in the project's CLAUDE.md release block; otherwise see list_projects).")
	}
	return p, project, nil
}

// RegisterReleaseTools registers the release policy tools (FR-094, FR-095).
func RegisterReleaseTools(s *Server, d Deps) {
	if d.ReleasePolicies == nil {
		return
	}
	t := &tools{d: d}
	srv := s.SDK()
	sdk.AddTool(srv, &sdk.Tool{
		Name: "release_policy", Title: "Get release policy",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPtr(false)},
		Description: "Call after every commit in a project released with PublisherMCP: returns how and when the user wants " +
			"this project released and what to do now (release on your own, or not). If it is not configured yet, it returns " +
			"the one-time setup questions to ask the user. Also returns `agent_instructions` for the project's CLAUDE.md.",
		InputSchema: schemaFor[releasePolicyInput](map[string]string{"project_token": descProjectToken, "project": descProject}),
	}, t.releasePolicy)

	schema := schemaFor[setReleasePolicyInput](map[string]string{
		"project_token": descProjectToken,
		"project":       descProject,
		"trigger":       "When to release on your own: every_commit (after commits users notice), version_change (when the build file's version changes) or manual (only when asked).",
		"channel":       "Channel of automatic releases: alpha, beta, rc or release.",
		"review":        "true: the changelog waits for the user's approval; false: publish directly.",
		"versioning":    "auto (next version after the latest published one) or build_file (the build file's version).",
	})
	schema.Properties["trigger"].Enum = []any{domain.ReleaseEveryCommit, domain.ReleaseVersionChange, domain.ReleaseManual}
	schema.Properties["channel"].Enum = []any{"alpha", "beta", "rc", "release"}
	schema.Properties["versioning"].Enum = []any{domain.VersioningAuto, domain.VersioningBuildFile}
	sdk.AddTool(srv, &sdk.Tool{
		Name: "set_release_policy", Title: "Set release policy",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true, OpenWorldHint: boolPtr(false)},
		Description: "Store the user's answers from the release setup (see release_policy), or a change the user asks for. " +
			"Never change the policy on your own.",
		InputSchema: schema,
	}, t.setReleasePolicy)
}

func (t *tools) releasePolicy(ctx context.Context, req *sdk.CallToolRequest, in releasePolicyInput) (*sdk.CallToolResult, any, error) {
	_, project, err := t.projectOf(ctx, req, in.ProjectToken, in.Project)
	if err != nil {
		return ToolError(err), nil, nil
	}
	pol, ok, err := t.d.ReleasePolicies.Get(ctx, project)
	if err != nil {
		return ToolError(err), nil, nil
	}
	return t.policyResult(project, pol, ok)
}

func (t *tools) setReleasePolicy(ctx context.Context, req *sdk.CallToolRequest, in setReleasePolicyInput) (*sdk.CallToolResult, any, error) {
	p, project, err := t.projectOf(ctx, req, in.ProjectToken, in.Project)
	if err != nil {
		return ToolError(err), nil, nil
	}
	pol, err := t.d.ReleasePolicies.Set(ctx, p, project, domain.ReleasePolicy{
		Trigger: in.Trigger, Channel: in.Channel, Review: in.Review, Versioning: in.Versioning,
	})
	if err != nil {
		return ToolError(err), nil, nil
	}
	return t.policyResult(project, pol, true)
}
