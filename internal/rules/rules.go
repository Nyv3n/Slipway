package rules

import (
	"embed"
	"strings"
)

//go:embed *.md
var docs embed.FS

func mustRead(name string) string {
	b, err := docs.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return strings.TrimSpace(string(b)) + "\n"
}

// Topic names a rules document. The same names are used by the REST paths (/rules/<path>), MCP
// resources (publisher://rules/<path>) and the get_rules tool (topic).
type Topic struct {
	Name  string // get_rules topic, e.g. "changelog_format"
	Path  string // URL path segment, e.g. "changelog-format"
	Title string
	Text  string
}

// Loaded once at startup; documents are immutable and served from memory.
var (
	instructions      = mustRead("instructions.md")
	agentInstructions = mustRead("agent-instructions.md")
	defaultGuide      = mustRead("default-guide.md")
	topics            = []Topic{
		{Name: "versioning", Path: "versioning", Title: "Versioning rules", Text: mustRead("versioning.md")},
		{Name: "changelog_format", Path: "changelog-format", Title: "Changelog format", Text: mustRead("changelog-format.md")},
		{Name: "workflow", Path: "workflow", Title: "Agent workflow", Text: mustRead("workflow.md")},
	}
)

// Instructions returns the MCP server instructions sent to agents at initialization.
func Instructions() string { return strings.TrimSpace(instructions) }

// AgentInstructions returns the block agents keep in a project's CLAUDE.md/AGENTS.md so they check
// the release policy after every commit (FR-095).
func AgentInstructions(project string) string {
	return strings.ReplaceAll(agentInstructions, "{project}", project)
}

// DefaultGuide returns the built-in changelog guide (the first layer of every merged guide).
func DefaultGuide() string { return defaultGuide }

// Topics lists the rules documents.
func Topics() []Topic { return topics }

// ByName returns a document by get_rules topic name.
func ByName(name string) (Topic, bool) {
	for _, t := range topics {
		if t.Name == name {
			return t, true
		}
	}
	return Topic{}, false
}

// ByPath returns a document by URL path segment.
func ByPath(path string) (Topic, bool) {
	for _, t := range topics {
		if t.Path == path {
			return t, true
		}
	}
	return Topic{}, false
}
