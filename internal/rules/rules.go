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
	return strings.TrimSpace(string(b))
}

// Instructions returns the MCP server instructions sent to agents at initialization.
func Instructions() string { return mustRead("instructions.md") }
