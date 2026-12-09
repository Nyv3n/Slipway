package domain

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Setting keys (data-model "setting").
const (
	SettingMaxFileSize     = "max_file_size"
	SettingKeepLastAlpha   = "keep_last.alpha"
	SettingKeepLastBeta    = "keep_last.beta"
	SettingKeepLastRC      = "keep_last.rc"
	SettingKeepLastRelease = "keep_last.release"
	SettingAutoPrune       = "auto_prune"
	SettingTrashDays       = "trash_days"
)

// SettingKeys lists the configurable keys in display order.
var SettingKeys = []string{SettingMaxFileSize, SettingKeepLastAlpha, SettingKeepLastBeta, SettingKeepLastRC,
	SettingKeepLastRelease, SettingAutoPrune, SettingTrashDays}

// Setting limits.
const (
	MaxFileSizeLimit = 64 << 30 // 64 GiB: an upper bound for a sane per-file limit
	MaxKeepLast      = 10_000
	MaxTrashDays     = 3650
	// DefaultMaxFileSize and DefaultTrashDays are the built-in defaults (FR-080).
	DefaultMaxFileSize = 512 << 20
	DefaultTrashDays   = 14
	// RuleSetting identifies setting validation problems.
	RuleSetting = "setting.value"
)

// Settings are effective retention and limit settings.
type Settings struct {
	MaxFileSize int64
	KeepLast    [4]int // per channel (indexed by Channel); 0 = unlimited
	AutoPrune   bool
	TrashDays   int
}

// DefaultSettings are used where neither the project nor the global scope sets a value.
var DefaultSettings = Settings{MaxFileSize: DefaultMaxFileSize, TrashDays: DefaultTrashDays}

// TrashPeriod is how long trashed items stay restorable.
func (s Settings) TrashPeriod() time.Duration { return time.Duration(s.TrashDays) * 24 * time.Hour }

// SettingValues are the raw values set in one scope, keyed by setting key.
type SettingValues map[string]string

func keepLastChannel(key string) (Channel, bool) {
	name, ok := strings.CutPrefix(key, "keep_last.")
	if !ok {
		return 0, false
	}
	c, ok := ParseChannel(name)
	return c, ok
}

// NormalizeSetting validates a value for key and returns its canonical form.
func NormalizeSetting(key, value string) (string, error) {
	value = strings.TrimSpace(value)
	invalid := func(detail string) error {
		return Invalid(ProblemInvalidInput, RuleSetting, key, value, detail)
	}
	switch key {
	case SettingMaxFileSize:
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 1 || n > MaxFileSizeLimit {
			return "", invalid("max_file_size must be a size in bytes between 1 and 68719476736 (64 GiB); 536870912 = 512 MiB.")
		}
		return strconv.FormatInt(n, 10), nil
	case SettingAutoPrune:
		b, err := strconv.ParseBool(value)
		if err != nil {
			return "", invalid("auto_prune must be true or false.")
		}
		return strconv.FormatBool(b), nil
	case SettingTrashDays:
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > MaxTrashDays {
			return "", invalid("trash_days must be a whole number of days between 1 and 3650.")
		}
		return strconv.Itoa(n), nil
	default:
		if _, ok := keepLastChannel(key); ok {
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 || n > MaxKeepLast {
				return "", invalid(key + " must be a whole number between 0 and 10000 (0 = keep all).")
			}
			return strconv.Itoa(n), nil
		}
		return "", Invalid(ProblemInvalidInput, RuleSetting, key, value,
			"Unknown setting. Known settings: "+strings.Join(SettingKeys, ", ")+".")
	}
}

// NormalizeSettings validates all values of one scope; values not given are left unset.
func NormalizeSettings(in SettingValues) (SettingValues, error) {
	out := make(SettingValues, len(in))
	for k, v := range in {
		n, err := NormalizeSetting(k, v)
		if err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, nil
}

// apply overlays the (already validated) values of one scope.
func (s *Settings) apply(v SettingValues) {
	for k, raw := range v {
		switch k {
		case SettingMaxFileSize:
			if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
				s.MaxFileSize = n
			}
		case SettingAutoPrune:
			s.AutoPrune = raw == "true"
		case SettingTrashDays:
			if n, err := strconv.Atoi(raw); err == nil {
				s.TrashDays = n
			}
		default:
			if c, ok := keepLastChannel(k); ok {
				if n, err := strconv.Atoi(raw); err == nil {
					s.KeepLast[c] = n
				}
			}
		}
	}
}

// ResolveSettings returns the effective settings: project value ?? global value ?? default.
func ResolveSettings(global, project SettingValues) Settings {
	return DefaultSettings.With(global, project)
}

// With overlays the global, then the project values on s (the defaults).
func (s Settings) With(global, project SettingValues) Settings {
	s.apply(global)
	s.apply(project)
	return s
}

// Values returns s as raw values of every key (for display of effective settings).
func (s Settings) Values() SettingValues {
	v := SettingValues{
		SettingMaxFileSize: strconv.FormatInt(s.MaxFileSize, 10),
		SettingAutoPrune:   strconv.FormatBool(s.AutoPrune),
		SettingTrashDays:   strconv.Itoa(s.TrashDays),
	}
	for c := ChannelAlpha; c <= ChannelRelease; c++ {
		v["keep_last."+c.String()] = strconv.Itoa(s.KeepLast[c])
	}
	return v
}

// PruneCandidate is a version considered by auto-prune.
type PruneCandidate struct {
	ID      int64
	Version Version
	State   string
}

// SelectPrune returns the IDs of the versions to move to the trash so that at most keep versions of
// the channel remain (FR-081): the oldest by version order. Published and yanked versions count;
// trashed ones neither count nor are selected. keep <= 0 means unlimited.
func SelectPrune(candidates []PruneCandidate, channel Channel, keep int) []int64 {
	if keep <= 0 {
		return nil
	}
	live := make([]PruneCandidate, 0, len(candidates))
	for _, c := range candidates {
		if c.Version.Channel == channel && c.State != VersionTrashed {
			live = append(live, c)
		}
	}
	if len(live) <= keep {
		return nil
	}
	slices.SortFunc(live, func(a, b PruneCandidate) int { return a.Version.Compare(b.Version) })
	excess := live[:len(live)-keep]
	ids := make([]int64, len(excess))
	for i, c := range excess {
		ids[i] = c.ID
	}
	return ids
}

// Version lifecycle actions.
const (
	ActionYank    = "yank"
	ActionUnyank  = "unyank"
	ActionTrash   = "trash"
	ActionRestore = "restore"
)

// Transition returns the state a version moves to by action from state (and its prior state, for
// restore). changed is false when the version is already in the target state (idempotent no-op).
func Transition(state, prior, action string) (next string, changed bool, err error) {
	trashedErr := func() error {
		return Conflict(ProblemConflict, "This version is in the trash; restore it first (restore_version).")
	}
	switch action {
	case ActionYank:
		switch state {
		case VersionPublished:
			return VersionYanked, true, nil
		case VersionYanked:
			return state, false, nil
		}
		return "", false, trashedErr()
	case ActionUnyank:
		switch state {
		case VersionYanked:
			return VersionPublished, true, nil
		case VersionPublished:
			return state, false, nil
		}
		return "", false, trashedErr()
	case ActionTrash:
		if state == VersionTrashed {
			return state, false, nil
		}
		return VersionTrashed, true, nil
	case ActionRestore:
		if state != VersionTrashed {
			return state, false, nil
		}
		if prior == VersionYanked {
			return VersionYanked, true, nil
		}
		return VersionPublished, true, nil
	}
	return "", false, Invalid(ProblemInvalidInput, "lifecycle.action", "action", action, "Unknown lifecycle action.")
}

// EventTypeFor returns the event type of a version state change.
func EventTypeFor(action string) string {
	switch action {
	case ActionYank:
		return EventVersionYanked
	case ActionUnyank:
		return EventVersionUnyanked
	case ActionTrash:
		return EventVersionTrashed
	case ActionRestore:
		return EventVersionRestored
	}
	return EventVersionDeleted
}

// LifecycleData is the data of visibility-change events (contracts/events.md "Other types").
type LifecycleData struct {
	Version       string     `json:"version,omitempty"`
	Actor         string     `json:"actor"`
	PreviousState string     `json:"previous_state"`
	NewState      string     `json:"new_state"`
	PurgeAt       *time.Time `json:"purge_at,omitempty"`
}

// Payload encodes the event data.
func (d LifecycleData) Payload() []byte {
	b, _ := json.Marshal(d) // plain struct; cannot fail
	return b
}

// ActionPurge removes a version permanently (admin, or the sweeper at purge_at).
const ActionPurge = "purge"

// VersionAction is one lifecycle change requested on a version.
type VersionAction struct {
	ProjectID int64
	Project   string
	Key       VersionKey
	Action    string // ActionYank, ActionUnyank, ActionTrash, ActionRestore, ActionPurge
	Actor     string
	Now       time.Time
}

// TrashedVersion is a version in the trash.
type TrashedVersion struct {
	Project    string
	Version    string
	PriorState string
	TrashedAt  time.Time
	PurgeAt    time.Time
}

// Trash lists trashed projects and versions, soonest purge first.
type Trash struct {
	Projects []Project
	Versions []TrashedVersion
}
