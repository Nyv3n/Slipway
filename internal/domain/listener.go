package domain

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Event types (contracts/events.md).
const (
	EventVersionYanked   = "version.yanked"
	EventVersionUnyanked = "version.unyanked"
	EventVersionTrashed  = "version.trashed"
	EventVersionRestored = "version.restored"
	EventVersionDeleted  = "version.deleted"
	EventProjectTrashed  = "project.trashed"
	EventProjectRestored = "project.restored"
	EventProjectDeleted  = "project.deleted"
	// EventTest is the synthetic event sent by "test listener"; it is never stored.
	EventTest = "publisher.test"
)

// EventTypes lists the stored event types (valid in listener filters).
var EventTypes = []string{EventVersionPublished, EventVersionYanked, EventVersionUnyanked, EventVersionTrashed,
	EventVersionRestored, EventVersionDeleted, EventProjectTrashed, EventProjectRestored, EventProjectDeleted}

// Listener kinds.
const (
	ListenerDiscord = "discord"
	ListenerWebhook = "webhook"
)

// Delivery states.
const (
	DeliveryPending   = "pending"
	DeliveryInFlight  = "in_flight"
	DeliverySucceeded = "succeeded"
	DeliveryFailed    = "failed"
)

// Delivery attempt outcomes.
const (
	OutcomeOK           = "ok"
	OutcomeHTTPError    = "http_error"
	OutcomeNetworkError = "network_error"
	OutcomeTimeout      = "timeout"
	OutcomeRejected     = "rejected"
)

// DefaultAttachmentLimit is the Discord listener's default maximum attachment size (FR-077).
const DefaultAttachmentLimit = 10 << 20

// Listener rule identifiers.
const (
	RuleListenerName    = "listener.name"
	RuleListenerKind    = "listener.kind"
	RuleListenerURL     = "listener.url"
	RuleListenerSecret  = "listener.secret"
	RuleListenerFilter  = "listener.filter"
	RuleListenerLimit   = "listener.attachment_limit"
	RuleListenerBaseURL = "listener.public_base_url"
)

// ListenerFilter selects events; an empty list matches everything for that dimension.
type ListenerFilter struct {
	Types    []string `json:"types,omitempty"`
	Projects []string `json:"projects,omitempty"`
	Channels []string `json:"channels,omitempty"`
}

// ListenerSettings are stored encrypted (data-model listener.settings_enc).
type ListenerSettings struct {
	URL             string         `json:"url"`                        // webhook target or Discord webhook URL
	Secret          string         `json:"secret,omitempty"`           // webhook signing secret (whsec_...)
	AttachmentLimit int64          `json:"attachment_limit,omitempty"` // Discord; 0 = default
	PublicBaseURL   string         `json:"public_base_url,omitempty"`  // links in Discord messages; empty = none
	Discord         *DiscordFormat `json:"discord,omitempty"`          // Discord message format; nil = built-in (FR-092)
}

// Listener is a configured event target.
type Listener struct {
	ID      int64
	Name    string
	Kind    string
	Scope   string // "global" or "project:<name>"
	Enabled bool
	// IncludePrivate lets a global listener receive events of private projects (FR-104); a
	// project listener always receives its own project's events.
	IncludePrivate bool
	Filter         ListenerFilter
	Settings       ListenerSettings
	Cursor         int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Delivery is one event for one listener.
type Delivery struct {
	ID            int64
	ListenerID    int64
	EventPosition int64
	Status        string
	Attempts      int
	NextAttemptAt time.Time
	ConfirmedAt   time.Time
	Progress      string
	LastError     string
	Event         Event // type, project, version, time (payload omitted in lists)
	Recent        []DeliveryAttempt
}

// DeliveryAttempt records one try.
type DeliveryAttempt struct {
	ID         int64
	DeliveryID int64
	At         time.Time
	Duration   time.Duration
	Outcome    string
	HTTPStatus int
	Summary    string
}

// EventMeta is what filters look at.
type EventMeta struct {
	Type, Project, Channel string // Channel empty for project events
	Private                bool   // the project is private
}

// Matches reports whether the listener receives the event: its scope, its filter, and, for
// Discord listeners without a type filter, only version.published (contracts/events.md).
func (l Listener) Matches(e EventMeta) bool {
	p, _ := ParseGuideScope(l.Scope)
	if p != "" && p != e.Project {
		return false
	}
	if p == "" && e.Private && !l.IncludePrivate {
		return false
	}
	types := l.Filter.Types
	if len(types) == 0 && l.Kind == ListenerDiscord {
		types = []string{EventVersionPublished}
	}
	if len(types) > 0 && !slices.Contains(types, e.Type) {
		return false
	}
	if len(l.Filter.Projects) > 0 && !slices.Contains(l.Filter.Projects, e.Project) {
		return false
	}
	if len(l.Filter.Channels) > 0 && e.Channel != "" && !slices.Contains(l.Filter.Channels, e.Channel) {
		return false
	}
	return true
}

// MetaOf derives the filter view of a stored event.
func MetaOf(e Event) EventMeta {
	m := EventMeta{Type: e.Type, Project: e.Project}
	if e.Version != "" {
		if v, err := ParseVersion(e.Version); err == nil {
			m.Channel = v.Channel.String()
		}
	}
	return m
}

// ValidateListener checks and normalizes name, kind, scope, filter and attachment limit. URLs are
// validated by the service (the domain does no URL parsing).
func ValidateListener(l *Listener) error {
	l.Name = strings.TrimSpace(l.Name)
	if n := utf8.RuneCountInString(l.Name); n < 1 || n > 100 || hasControl(l.Name, false) {
		return Invalid(ProblemInvalidInput, RuleListenerName, "name", l.Name, "Listener name must be 1-100 characters.")
	}
	if l.Kind != ListenerDiscord && l.Kind != ListenerWebhook {
		return Invalid(ProblemInvalidInput, RuleListenerKind, "kind", l.Kind, "kind must be discord or webhook.")
	}
	if l.Scope == "" {
		l.Scope = GuideScopeGlobal
	}
	p, err := ParseGuideScope(l.Scope)
	if err != nil {
		return Invalid(ProblemInvalidInput, RuleListenerFilter, "scope", l.Scope, "scope must be 'global' or 'project:<name>'.")
	}
	if p != "" {
		l.IncludePrivate = false // only meaningful for global listeners
	}
	if err := validateFilter(&l.Filter); err != nil {
		return err
	}
	if l.Settings.AttachmentLimit < 0 || l.Settings.AttachmentLimit > 500<<20 {
		return Invalid(ProblemInvalidInput, RuleListenerLimit, "settings.attachment_limit",
			strconv.FormatInt(l.Settings.AttachmentLimit, 10), "attachment_limit must be 0-500 MiB in bytes (0 = 10 MiB default).")
	}
	if l.Settings.Discord != nil && l.Kind != ListenerDiscord {
		return Invalid(ProblemInvalidInput, RuleListenerDiscord, "settings.discord", "", "Only Discord listeners have a message format.")
	}
	f, err := ValidateDiscordFormat(l.Settings.Discord)
	if err != nil {
		return err
	}
	l.Settings.Discord = f
	return nil
}

func validateFilter(f *ListenerFilter) error {
	for _, t := range f.Types {
		if !slices.Contains(EventTypes, t) {
			return Invalid(ProblemInvalidInput, RuleListenerFilter, "filter.types", t,
				"Unknown event type; valid: "+strings.Join(EventTypes, ", ")+".")
		}
	}
	for _, p := range f.Projects {
		if err := ValidateProjectName(p); err != nil {
			return Invalid(ProblemInvalidInput, RuleListenerFilter, "filter.projects", p, "Invalid project name in filter.")
		}
	}
	for _, c := range f.Channels {
		if _, ok := ParseChannel(c); !ok {
			return Invalid(ProblemInvalidInput, RuleListenerFilter, "filter.channels", c, "Channels are alpha, beta, rc, release.")
		}
	}
	slices.Sort(f.Types)
	f.Types = slices.Compact(f.Types)
	slices.Sort(f.Projects)
	f.Projects = slices.Compact(f.Projects)
	slices.Sort(f.Channels)
	f.Channels = slices.Compact(f.Channels)
	return nil
}

// DeliveryUpdate is what one attempt changes on a delivery, stored together with the attempt.
type DeliveryUpdate struct {
	Attempt       DeliveryAttempt
	Status        string    // pending (retry), succeeded or failed
	NextAttemptAt time.Time // for pending
	Progress      string    // checkpoint for multi-message targets; kept on retry
	LastError     string
}

// DeliverySchedule is one listener's share of a scheduling pass: deliveries to create for the given
// event positions, and the cursor to move to (the newest event examined, matched or not).
type DeliverySchedule struct {
	ListenerID int64
	Cursor     int64
	Positions  []int64
}
