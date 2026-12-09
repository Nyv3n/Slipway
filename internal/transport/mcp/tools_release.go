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

// setupQuestions is the one-time release setup the agent runs with the user (FR-095); question 1
// offers the whole trigger catalog (FR-098).
func setupQuestions(catalog []domain.ReleaseTrigger) string {
	var b strings.Builder
	b.WriteString("Release policy: not configured yet. Run the release setup now, once: ask the user these four " +
		"questions (offer the options; the first is the recommendation; if you had to guess the project, confirm it too), " +
		"then call set_release_policy with the answers " +
		"and add `agent_instructions` to the project's CLAUDE.md (or AGENTS.md if the project uses that), creating the " +
		"file if needed, and commit it. If no one can answer (unattended run), do not release on your own; do only what " +
		"you were asked.\n\n" +
		"1. When should new versions be released? (triggers from the shared catalog)\n")
	for _, t := range catalog {
		b.WriteString("   - " + t.Name + ": " + t.Description + "\n")
	}
	b.WriteString("   If none fits the user's rule, do not pick the closest one and keep the rule elsewhere: propose a new " +
		"trigger (a short snake_case name and one sentence saying when to release), confirm both with the user, add it " +
		"with add_release_trigger and use it. Every agent can use it afterwards.\n")
	b.WriteString(setupRest)
	return b.String()
}

const setupRest = "2. Which channel should automatic releases use? beta (recommended during development), alpha, rc or release\n" +
	"3. Should the changelog wait for your approval before it is published?\n" +
	"   - no: publish directly\n" +
	"   - yes: show it to me first\n" +
	"4. How should the version number be chosen?\n" +
	"   - auto: the next version after the latest published one\n" +
	"   - build_file: the version in the build file\n"

// policyGuidance says what the policy means for the agent right now; custom is the policy's
// catalog entry when its trigger is not built in.
func policyGuidance(p domain.ReleasePolicy, custom *domain.ReleaseTrigger) string {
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
	case domain.ReleaseFeatureComplete:
		b.WriteString("When: release now, on your own, if you just finished a feature (or a group of related changes) " +
			"that needs a new build for the user to test or use, and it is not published yet. Version bumps, docs, tests " +
			"and small follow-up commits within the same feature do not start a release on their own; the checkpoints in " +
			"changelog_guide show which commits are unreleased.\n")
	case domain.ReleaseGitTag:
		b.WriteString("When: release now, on your own, if a version tag points at the current commit (git tag " +
			"--points-at HEAD) and that version is not published yet (list_versions); use the tag's version. Otherwise do " +
			"nothing.\n")
	case domain.ReleaseManual:
		b.WriteString("When: only when the user asks for a release. Do not release on your own.\n")
	default:
		if custom != nil {
			b.WriteString("When (custom trigger " + custom.Name + ", added by " + custom.CreatedBy + "): " + custom.Description +
				" Release now, on your own, if that is the case and the changes are not published yet; otherwise do nothing.\n")
			break
		}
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

func (t *tools) catalog(ctx context.Context) []domain.ReleaseTrigger {
	if t.d.ReleaseTriggers != nil {
		if ts, err := t.d.ReleaseTriggers.List(ctx); err == nil {
			return ts
		}
	}
	return domain.BuiltinTriggers
}

func (t *tools) policyResult(ctx context.Context, project string, pol domain.ReleasePolicy, ok bool) (*sdk.CallToolResult, any, error) {
	catalog := t.catalog(ctx)
	r := policyResult{Configured: ok, AgentInstructions: rules.AgentInstructions(project)}
	if !ok {
		r.Guidance = setupQuestions(catalog)
	} else {
		v := rest.ReleasePolicyViewOf(pol)
		var custom *domain.ReleaseTrigger
		for i := range catalog {
			if catalog[i].Name == pol.Trigger && !catalog[i].Builtin {
				custom = &catalog[i]
			}
		}
		r.Policy, r.Guidance = &v, policyGuidance(pol, custom)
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
		"trigger":       "When to release on your own: the name of a trigger from the catalog (list_release_triggers; release_policy lists them during the setup).",
		"channel":       "Channel of automatic releases: alpha, beta, rc or release.",
		"review":        "true: the changelog waits for the user's approval; false: publish directly.",
		"versioning":    "auto (next version after the latest published one) or build_file (the build file's version).",
	})
	schema.Properties["channel"].Enum = []any{"alpha", "beta", "rc", "release"}
	schema.Properties["versioning"].Enum = []any{domain.VersioningAuto, domain.VersioningBuildFile}
	sdk.AddTool(srv, &sdk.Tool{
		Name: "set_release_policy", Title: "Set release policy",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), IdempotentHint: true, OpenWorldHint: boolPtr(false)},
		Description: "Store the user's answers from the release setup (see release_policy), or a change the user asks for. " +
			"Never change the policy on your own.",
		InputSchema: schema,
	}, t.setReleasePolicy)

	if d.ReleaseTriggers == nil {
		return
	}
	sdk.AddTool(srv, &sdk.Tool{
		Name: "list_release_triggers", Title: "List release triggers",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: boolPtr(false)},
		Description: "The shared catalog of release triggers (when to release on your own), with descriptions, " +
			"authors and the projects using them.",
	}, t.listReleaseTriggers)
	addSchema := schemaFor[addReleaseTriggerInput](map[string]string{
		"project_token":     descProjectToken,
		"name":              "Short snake_case name, 3-40 characters, e.g. nightly_build. Must not be close to an existing name.",
		"description":       "One sentence (at most 200 characters) saying when to release, e.g. \"When the nightly build succeeds.\"",
		"confirmed_by_user": "true only after the user confirmed this name and description.",
	})
	sdk.AddTool(srv, &sdk.Tool{
		Name: "add_release_trigger", Title: "Add a release trigger",
		Annotations: &sdk.ToolAnnotations{DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(false)},
		Description: "Add a custom release trigger to the shared catalog when none of the existing ones fits the user's rule. " +
			"Check list_release_triggers first, propose name and description to the user, and call this only after they " +
			"confirmed. Every agent and project can use it afterwards; the admin can edit or remove it.",
		InputSchema: addSchema,
	}, t.addReleaseTrigger)
}

type addReleaseTriggerInput struct {
	ProjectToken    string `json:"project_token,omitempty"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	ConfirmedByUser bool   `json:"confirmed_by_user,omitempty"`
}

type triggerList struct {
	Items []rest.ReleaseTriggerView `json:"items"`
}

func triggerText(ts []rest.ReleaseTriggerView) string {
	var b strings.Builder
	for _, t := range ts {
		b.WriteString("- " + t.Name + ": " + t.Description)
		if !t.Builtin {
			b.WriteString(" (custom, added by " + t.CreatedBy + ")")
		}
		if len(t.UsedBy) > 0 {
			b.WriteString(" [used by " + strings.Join(t.UsedBy, ", ") + "]")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (t *tools) listReleaseTriggers(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, any, error) {
	ts, err := t.d.ReleaseTriggers.List(ctx)
	if err != nil {
		return ToolError(err), nil, nil
	}
	l := triggerList{Items: rest.ReleaseTriggerViews(ts)}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "Release triggers:\n" + triggerText(l.Items)}},
		StructuredContent: l}, nil, nil
}

func (t *tools) addReleaseTrigger(ctx context.Context, req *sdk.CallToolRequest, in addReleaseTriggerInput) (*sdk.CallToolResult, any, error) {
	if !in.ConfirmedByUser {
		return ToolError(domain.Invalid(domain.ProblemInvalidInput, domain.RuleReleaseTrigger, "confirmed_by_user", "false",
			"Ask the user first: propose the name and description, and call again with confirmed_by_user true once they agree.")), nil, nil
	}
	p, err := t.principal(ctx, req, in.ProjectToken)
	if err != nil {
		return ToolError(err), nil, nil
	}
	tr, err := t.d.ReleaseTriggers.Add(ctx, p, in.Name, in.Description)
	if err != nil {
		return ToolError(err), nil, nil
	}
	v := rest.ReleaseTriggerViewOf(tr)
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "Added release trigger " + v.Name + ": " + v.Description +
		"\nUse it with set_release_policy (trigger: " + v.Name + ")."}}, StructuredContent: v}, nil, nil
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
	return t.policyResult(ctx, project, pol, ok)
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
	return t.policyResult(ctx, project, pol, true)
}
