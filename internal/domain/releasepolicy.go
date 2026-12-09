package domain

import (
	"slices"
	"strings"
	"time"
)

// RuleReleasePolicy is the rule of release policy errors (FR-094).
const RuleReleasePolicy = "release_policy"

// Release triggers: when an agent releases on its own.
const (
	ReleaseManual        = "manual"         // only when the user asks
	ReleaseEveryCommit   = "every_commit"   // after every commit that changes what users get
	ReleaseVersionChange = "version_change" // when the build file's version changed since the last publish
)

// Versioning strategies: how the agent picks the version.
const (
	VersioningAuto      = "auto"       // next version derived from the latest published one
	VersioningBuildFile = "build_file" // the version in the build file
)

// Versionings lists the valid versioning strategies.
var Versionings = []string{VersioningAuto, VersioningBuildFile}

// ReleasePolicy is how and when a project is released, decided by the user once (FR-094). A project
// without one behaves as manual.
type ReleasePolicy struct {
	Trigger    string
	Channel    string // alpha, beta, rc or release
	Review     bool   // the changelog waits for the user's approval
	Versioning string
	UpdatedAt  time.Time
	UpdatedBy  string
}

// ValidateReleasePolicy normalizes (trim, lowercase) and checks a policy. The trigger must be a
// built-in trigger or a valid name; whether a custom trigger exists is checked when storing.
func ValidateReleasePolicy(p *ReleasePolicy) error {
	p.Trigger = strings.ToLower(strings.TrimSpace(p.Trigger))
	p.Channel = strings.ToLower(strings.TrimSpace(p.Channel))
	p.Versioning = strings.ToLower(strings.TrimSpace(p.Versioning))
	if !ValidTriggerName(p.Trigger) {
		return Invalid(ProblemInvalidInput, RuleReleasePolicy, "trigger", p.Trigger,
			"trigger must name a release trigger from the catalog (list_release_triggers).")
	}
	if _, ok := ParseChannel(p.Channel); !ok {
		return Invalid(ProblemInvalidInput, RuleReleasePolicy, "channel", p.Channel, "channel must be alpha, beta, rc or release.")
	}
	if !slices.Contains(Versionings, p.Versioning) {
		return Invalid(ProblemInvalidInput, RuleReleasePolicy, "versioning", p.Versioning,
			"versioning must be one of "+strings.Join(Versionings, ", ")+".")
	}
	return nil
}
