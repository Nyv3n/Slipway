package domain

import (
	"strings"
	"time"
)

// RuleSourceCommit is the rule name of an invalid source commit.
const RuleSourceCommit = "source.commit"

// MaxCheckpoints is how many checkpoints the changelog guide returns.
const MaxCheckpoints = 20

// Source is the commit a version's artifacts were built from (FR-057). The zero value means "no
// source recorded" (for example a project without git).
type Source struct {
	Commit string // full commit id, lowercase hex (40 for SHA-1, 64 for SHA-256 repositories)
	Dirty  bool   // the build included uncommitted changes
}

// IsZero reports whether no source is recorded.
func (s Source) IsZero() bool { return s.Commit == "" }

// Short returns the abbreviated commit id for display.
func (s Source) Short() string {
	if len(s.Commit) > 7 {
		return s.Commit[:7]
	}
	return s.Commit
}

// NormalizeSource validates a source given by an agent. An empty commit means no source; Dirty is
// meaningless without a commit and is dropped.
func NormalizeSource(commit string, dirty bool) (Source, error) {
	c := strings.ToLower(strings.TrimSpace(commit))
	if c == "" {
		return Source{}, nil
	}
	if (len(c) != 40 && len(c) != 64) || strings.Trim(c, "0123456789abcdef") != "" {
		return Source{}, Invalid(ProblemInvalidInput, RuleSourceCommit, "source.commit", commit,
			"source.commit must be the full commit id of HEAD: 40 hex characters (SHA-1) or 64 (SHA-256). "+
				"Get it with `git rev-parse HEAD`; omit source when the project does not use git.")
	}
	return Source{Commit: c, Dirty: dirty}, nil
}

// Checkpoint is a published version's recorded source: the point the next changelog starts from
// (FR-058).
type Checkpoint struct {
	Version     string
	Source      Source
	PublishedAt time.Time
}
