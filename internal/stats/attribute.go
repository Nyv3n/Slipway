package stats

import (
	"time"
)

// Attribution limits (FR-101).
const (
	maxReleaseSpan = 3 * time.Hour    // a release check older than this before the commit is not its start
	matchBefore    = 3 * time.Second  // a tool_result may be stamped slightly before the call's end
	matchAfter     = 15 * time.Second // ... or after it (the agent receives the result later)
	tailLimit      = 5 * time.Minute  // the agent's wrap-up after publishing counts until its next prompt, at most this long
)

// releaseStart is when the release of commit began: the caller's latest release_policy call after
// its previous successful publish_commit (else its first publish_prepare since then, else the
// commit itself), within maxReleaseSpan. calls are the caller's calls, ordered by end time.
func releaseStart(calls []Call, commit Call) time.Time {
	floor := commit.Ended.Add(-maxReleaseSpan)
	for _, c := range calls {
		if c.key() == commit.key() && c.Tool == "publish_commit" && c.OK && c.Ended.Before(commit.Started) && c.Ended.After(floor) {
			floor = c.Ended
		}
	}
	var policy, prepare time.Time
	for _, c := range calls {
		if c.key() != commit.key() || !c.Started.After(floor) || c.Started.After(commit.Started) {
			continue
		}
		switch c.Tool {
		case "release_policy":
			policy = c.Started // latest wins: calls are ordered
		case "publish_prepare":
			if prepare.IsZero() {
				prepare = c.Started
			}
		}
	}
	switch {
	case !policy.IsZero():
		return policy
	case !prepare.IsZero():
		return prepare
	}
	return commit.Started
}

// matchSession finds the telemetry session that made the commit call: the session with a
// tool_result closest to the call's end. Telemetry reports MCP tools as "mcp_tool" unless detailed
// logging is on, so the time is the key; with detailed logging the tool name must fit too.
func matchSession(events []Event, commit Call) (string, bool) {
	best, bestGap := "", time.Duration(-1)
	for _, e := range events {
		if e.Kind != KindToolResult || e.At.Before(commit.Ended.Add(-matchBefore)) || e.At.After(commit.Ended.Add(matchAfter)) {
			continue
		}
		if e.Tool != "mcp_tool" && !hasSuffix(e.Tool, "publish_commit") {
			continue
		}
		gap := e.At.Sub(commit.Ended)
		if gap < 0 {
			gap = -gap
		}
		if bestGap < 0 || gap < bestGap {
			best, bestGap = e.Session, gap
		}
	}
	return best, bestGap >= 0
}

func hasSuffix(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}

// releaseEnd is when the agent's turn after the commit ended: its next prompt in the session, or
// tailLimit after the commit.
func releaseEnd(events []Event, session string, commitEnd time.Time) time.Time {
	end := commitEnd.Add(tailLimit)
	for _, e := range events {
		if e.Session == session && e.Kind == KindUserPrompt && e.At.After(commitEnd) && e.At.Before(end) {
			end = e.At
		}
	}
	return end
}

// attribute computes the usage of the release made by commit from the caller's calls and the
// telemetry events around it. Matched is false when no session fits (no telemetry yet or none
// configured).
func attribute(calls []Call, events []Event, commit Call) ReleaseUsage {
	r := ReleaseUsage{Project: commit.Project, Version: commit.Version, PublishedAt: commit.Ended, Caller: commit.Caller,
		Start: releaseStart(calls, commit), End: commit.Ended}
	session, ok := matchSession(events, commit)
	if !ok {
		return r
	}
	r.Matched, r.Session = true, session
	r.End = releaseEnd(events, session, commit.Ended)
	for _, e := range events {
		if e.Session == session && e.Kind == KindAPIRequest && !e.At.Before(r.Start) && e.At.Before(r.End) {
			r.Usage.add(e.Usage)
		}
	}
	return r
}
