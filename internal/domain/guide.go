package domain

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Guide limits (data-model.md, guide_revision).
const (
	MaxGuideTextBytes = 32 << 10
	MaxGuideNoteRunes = 200
)

// Guide scopes.
const (
	GuideScopeGlobal        = "global"
	guideScopeProjectPrefix = "project:"
)

// Guide rule identifiers.
const (
	RuleGuideScope   = "guide.scope"
	RuleGuideText    = "guide.text"
	RuleGuideNote    = "guide.note"
	RuleGuideBaseRev = "guide.base_rev"
)

// GuideRevision is one immutable state of a guide rule set (global or one project's).
type GuideRevision struct {
	Scope     string // "global" or "project:<name>"
	Rev       int    // 1, 2, ... per scope
	Text      string // Markdown rules; empty means the rules were cleared
	Author    string // "project:<name>" or "admin"
	Note      string
	BaseRev   int // head revision the edit was based on
	CreatedAt time.Time
}

// ProjectGuideScope returns the scope of a project's guide rules.
func ProjectGuideScope(project string) string { return guideScopeProjectPrefix + project }

// ParseGuideScope validates a scope and returns the project name for project scopes ("" for global).
func ParseGuideScope(scope string) (project string, err error) {
	if scope == GuideScopeGlobal {
		return "", nil
	}
	name, ok := strings.CutPrefix(scope, guideScopeProjectPrefix)
	if !ok {
		return "", Invalid(ProblemInvalidInput, RuleGuideScope, "scope", scope,
			"Guide scope must be 'global' or 'project:<name>', e.g. project:my-plugin.")
	}
	if err := ValidateProjectName(name); err != nil {
		return "", Invalid(ProblemInvalidInput, RuleGuideScope, "scope", scope,
			"Guide scope names an invalid project: "+err.Error())
	}
	return name, nil
}

// NormalizeGuideText validates guide rule text and normalizes line endings and trailing
// whitespace, so stored revisions diff cleanly. Empty text (rules cleared) is allowed.
func NormalizeGuideText(text string) (string, error) {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "", Invalid(ProblemInvalidInput, RuleGuideText, "text", "", "Guide text must be UTF-8 text without NUL characters.")
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimRight(text, " \t\r\n")
	if text != "" {
		text += "\n"
	}
	if len(text) > MaxGuideTextBytes {
		return "", Invalid(ProblemInvalidInput, RuleGuideText, "text", "",
			"Guide text is "+strconv.Itoa(len(text))+" bytes; at most 32 KiB (32768 bytes) is allowed. "+
				"Keep rules short: state each rule once, without examples the default guide already gives.")
	}
	return text, nil
}

// ValidateGuideNote checks the optional change note of a guide revision.
func ValidateGuideNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if n := utf8.RuneCountInString(note); n > MaxGuideNoteRunes || strings.ContainsAny(note, "\r\n") {
		return "", Invalid(ProblemInvalidInput, RuleGuideNote, "note", note,
			"The note must be a single line of at most 200 characters describing the change.")
	}
	return note, nil
}

// StaleRevision reports that an edit was based on an outdated head revision (FR-044).
func StaleRevision(scope string, baseRev, head int) *Error {
	return &Error{Code: ProblemStaleRevision, Rule: RuleGuideBaseRev, Field: "base_rev",
		Value: strconv.Itoa(baseRev), Suggestion: strconv.Itoa(head),
		Detail: "The " + scope + " guide is at revision " + strconv.Itoa(head) + ", but the edit was based on revision " +
			strconv.Itoa(baseRev) + ". Fetch the current text, apply your change to it and retry with base_rev " +
			strconv.Itoa(head) + "."}
}

// GuideLayer is one layer of the merged guide; Rev 0 means the layer has no revision yet.
type GuideLayer struct {
	Text string
	Rev  int
}

// MergeGuide combines the default guide, the global rules and (if project is not empty) the
// project's rules, in that order, each under its own heading, and states the precedence
// explicitly so the model resolves conflicts the same way the user intended (FR-041).
func MergeGuide(defaultGuide string, global GuideLayer, project string, proj GuideLayer) string {
	var b strings.Builder
	b.Grow(len(defaultGuide) + len(global.Text) + len(proj.Text) + 512)
	if project != "" {
		b.WriteString("# Changelog guide for " + project + "\n\n")
		b.WriteString("Three layers follow. Where they conflict, the project rules win over the global rules, and the " +
			"global rules win over the default guide.\n\n")
	} else {
		b.WriteString("# Changelog guide\n\n")
		b.WriteString("Two layers follow. Where they conflict, the global rules win over the default guide. " +
			"Project rules, if any, are added when the guide is requested for a project.\n\n")
	}
	b.WriteString("## 1. Default guide (built in)\n\n")
	b.WriteString(demoteHeadings(strings.TrimSpace(defaultGuide)) + "\n\n")
	writeLayer(&b, "## 2. Global rules (all projects)", global, "No global rules are set.")
	if project != "" {
		writeLayer(&b, "## 3. Project rules ("+project+")", proj, "No project rules are set.")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func writeLayer(b *strings.Builder, heading string, l GuideLayer, empty string) {
	b.WriteString(heading)
	if l.Rev > 0 {
		b.WriteString(", revision " + strconv.Itoa(l.Rev))
	}
	b.WriteString("\n\n")
	if t := strings.TrimSpace(l.Text); t != "" {
		b.WriteString(demoteHeadings(t) + "\n\n")
	} else {
		b.WriteString("_" + empty + "_\n\n")
	}
}

// demoteHeadings shifts ATX headings outside fenced code down two levels (capped at level 6), so
// headings inside a layer nest under the layer heading instead of breaking the merged structure.
func demoteHeadings(text string) string {
	if !strings.Contains(text, "#") {
		return text
	}
	lines := strings.Split(text, "\n")
	var fence string
	for i, l := range lines {
		t := strings.TrimLeft(l, " ")
		if len(l)-len(t) > 3 {
			continue // indented code
		}
		if fence != "" {
			// A closing fence is a run of the same character, at least as long, then only spaces.
			if rest := strings.TrimLeft(t, fence[:1]); len(t)-len(rest) >= len(fence) && strings.TrimSpace(rest) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			n := len(t) - len(strings.TrimLeft(t, t[:1]))
			fence = strings.Repeat(t[:1], n)
			continue
		}
		level := len(t) - len(strings.TrimLeft(t, "#"))
		if level == 0 || level > 6 || len(t) > level && t[level] != ' ' && t[level] != '\t' {
			continue
		}
		lines[i] = strings.Repeat("#", min(level+2, 6)) + t[level:]
	}
	return strings.Join(lines, "\n")
}
