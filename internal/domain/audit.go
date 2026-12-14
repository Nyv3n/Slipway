package domain

import (
	"strings"
	"time"
)

// AuditEntry records a management, deletion or configuration action.
type AuditEntry struct {
	ID      int64
	At      time.Time
	Actor   string         // "project:<name>", "admin", "system:prune", "system:sweeper"
	Action  string         // e.g. "version.trash", "token.rotate"
	Target  string         // e.g. "my-plugin@1.2.0"
	Details map[string]any // free-form; secrets are redacted before storage
	// Outcome is ok, denied or failed (the kit's outcomes); Slipway's own entries are ok.
	Outcome string
	// ProjectID links the entry to a project for the project's audit view (0 = none).
	ProjectID int64
}

// Actor names.
const (
	ActorAdmin      = "admin"
	ActorPrune      = "system:prune"
	ActorSweeper    = "system:sweeper"
	ActorDispatcher = "system:dispatcher"
)

// AuditProject names the project an audit entry is about, for the project's audit view, or
// "" when it is about none: targets "project:<name>" and "<name>@<version>", or a bare project name
// for project, version, member and deploy-token actions.
func AuditProject(action, target string) string {
	name := ""
	switch {
	case strings.HasPrefix(target, "project:"):
		name = target[len("project:"):]
	case strings.Contains(target, "@"):
		name, _, _ = strings.Cut(target, "@")
	default:
		for _, prefix := range []string{"project.", "version.", "member."} {
			if strings.HasPrefix(action, prefix) {
				name = target
			}
		}
	}
	if ValidateProjectName(name) != nil {
		return ""
	}
	return name
}

var secretKeyHints = []string{"token", "secret", "password", "webhook", "url", "key", "authorization"}

// RedactDetails returns a copy of details with values of secret-looking keys replaced by "[redacted]".
func RedactDetails(details map[string]any) map[string]any {
	if len(details) == 0 {
		return nil
	}
	out := make(map[string]any, len(details))
	for k, v := range details {
		lk := strings.ToLower(k)
		redact := false
		for _, h := range secretKeyHints {
			if strings.Contains(lk, h) {
				redact = true
				break
			}
		}
		if redact {
			out[k] = "[redacted]"
			continue
		}
		if nested, ok := v.(map[string]any); ok {
			out[k] = RedactDetails(nested)
			continue
		}
		out[k] = v
	}
	return out
}
