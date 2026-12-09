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

// ReleaseTriggers and Versionings list the valid values.
var (
	ReleaseTriggers = []string{ReleaseManual, ReleaseEveryCommit, ReleaseVersionChange}
	Versionings     = []string{VersioningAuto, VersioningBuildFile}
)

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

// ValidateReleasePolicy normalizes (trim, lowercase) and checks a policy.
func ValidateReleasePolicy(p *ReleasePolicy) error {
	p.Trigger = strings.ToLower(strings.TrimSpace(p.Trigger))
	p.Channel = strings.ToLower(strings.TrimSpace(p.Channel))
	p.Versioning = strings.ToLower(strings.TrimSpace(p.Versioning))
	if !slices.Contains(ReleaseTriggers, p.Trigger) {
		return Invalid(ProblemInvalidInput, RuleReleasePolicy, "trigger", p.Trigger,
			"trigger must be one of "+strings.Join(ReleaseTriggers, ", ")+".")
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
