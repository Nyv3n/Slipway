package domain

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// RuleReleaseTrigger is the rule of release trigger catalog errors (FR-098, FR-099).
const RuleReleaseTrigger = "release_trigger"

// More built-in release triggers (FR-098); see also ReleaseManual and friends.
const (
	ReleaseFeatureComplete = "feature_complete" // after a finished feature that needs a new build
	ReleaseGitTag          = "git_tag"          // when a version tag is created and not yet published
)

// MaxTriggerDescription is the longest trigger description, in characters.
const MaxTriggerDescription = 200

// ReleaseTrigger is an entry of the trigger catalog: built in, or added by an agent or the admin.
type ReleaseTrigger struct {
	Name        string
	Description string
	Builtin     bool
	CreatedAt   time.Time // zero for built-in triggers
	CreatedBy   string
	UpdatedAt   time.Time
	UpdatedBy   string
	UsedBy      []string // projects whose policy names it
}

// BuiltinTriggers are fixed; their order is the order the setup offers them.
var BuiltinTriggers = []ReleaseTrigger{
	{Name: ReleaseEveryCommit, Description: "Automatically after every commit that changes what users get.", Builtin: true},
	{Name: ReleaseFeatureComplete, Description: "Automatically when a feature is finished and needs a new build to test or use.", Builtin: true},
	{Name: ReleaseVersionChange, Description: "Automatically when the version in the build file changes.", Builtin: true},
	{Name: ReleaseGitTag, Description: "Automatically when a version tag is created that is not published yet.", Builtin: true},
	{Name: ReleaseManual, Description: "Only when the user asks.", Builtin: true},
}

// IsBuiltinTrigger reports whether name is a built-in trigger.
func IsBuiltinTrigger(name string) bool {
	for _, t := range BuiltinTriggers {
		if t.Name == name {
			return true
		}
	}
	return false
}

// ValidTriggerName reports whether name is a trigger slug: 3-40 characters, a lowercase letter
// first, then lowercase letters, digits and '_'.
func ValidTriggerName(name string) bool {
	if len(name) < 3 || len(name) > 40 || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	for i := 1; i < len(name); i++ {
		c := name[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

// NormalizeTriggerName trims and lowercases a trigger name.
func NormalizeTriggerName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// ValidateTriggerName checks a new trigger's name against the rules and the existing names.
func ValidateTriggerName(name string, existing []string) error {
	if !ValidTriggerName(name) {
		return Invalid(ProblemInvalidInput, RuleReleaseTrigger, "name", name,
			"name must be 3-40 characters: a lowercase letter, then lowercase letters, digits or '_' (e.g. nightly_build).")
	}
	for _, e := range existing {
		if NearDuplicateTrigger(name, e) {
			return Invalid(ProblemInvalidInput, RuleReleaseTrigger, "name", name,
				"name is too close to the existing trigger '"+e+"'; use that one if it fits, or choose a clearly different name.")
		}
	}
	return nil
}

// ValidateTriggerDescription normalizes (trims, collapses spaces) and checks a description against
// the rules and the other triggers' descriptions.
func ValidateTriggerDescription(desc *string, others []ReleaseTrigger) error {
	*desc = strings.Join(strings.Fields(*desc), " ")
	n := utf8.RuneCountInString(*desc)
	if n == 0 || n > MaxTriggerDescription {
		return Invalid(ProblemInvalidInput, RuleReleaseTrigger, "description", "",
			"description must be 1-200 characters: one sentence saying when to release.")
	}
	for _, r := range *desc {
		if unicode.IsControl(r) {
			return Invalid(ProblemInvalidInput, RuleReleaseTrigger, "description", "", "description must be plain text on one line.")
		}
	}
	for _, o := range others {
		if strings.EqualFold(strings.Join(strings.Fields(o.Description), " "), *desc) {
			return Invalid(ProblemInvalidInput, RuleReleaseTrigger, "description", "",
				"The trigger '"+o.Name+"' already has this description; use it instead.")
		}
	}
	return nil
}

// NearDuplicateTrigger reports whether two names are the same ignoring '_' or differ by at most
// two edits (insertions, deletions, substitutions).
func NearDuplicateTrigger(a, b string) bool {
	if strings.ReplaceAll(a, "_", "") == strings.ReplaceAll(b, "_", "") {
		return true
	}
	return editDistanceAtMost(a, b, 2)
}

// editDistanceAtMost reports whether the Levenshtein distance of a and b (ASCII) is at most k,
// in O(len·k) time and O(len) memory.
func editDistanceAtMost(a, b string, k int) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > k {
		return false
	}
	prev := make([]int, len(a)+1)
	cur := make([]int, len(a)+1)
	for i := range prev {
		prev[i] = i
	}
	for j := 1; j <= len(b); j++ {
		cur[0] = j
		best := cur[0]
		for i := 1; i <= len(a); i++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[i] = min(prev[i]+1, cur[i-1]+1, prev[i-1]+cost)
			best = min(best, cur[i])
		}
		if best > k {
			return false
		}
		prev, cur = cur, prev
	}
	return prev[len(a)] <= k
}
