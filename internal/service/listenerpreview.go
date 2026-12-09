package service

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"

	"publishermcp/internal/domain"
)

// ListenerPreviewer renders a Discord listener's messages without sending (implemented by
// events/discord.Sender).
type ListenerPreviewer interface {
	Preview(l domain.Listener, e domain.Event) ([]domain.DiscordPreview, error)
}

// SampleEvents finds the newest version.published event, of one project or ("") of any (implemented
// by storage/sqlite).
type SampleEvents interface {
	LatestPublishedEvent(ctx context.Context, project string) (domain.Event, bool, error)
}

// Preview samples.
const (
	SampleLatest  = "latest"
	SampleExample = "example"
)

// ListenerPreview is a rendered draft (FR-093).
type ListenerPreview struct {
	Sample   string // SampleLatest or SampleExample
	Messages []domain.DiscordPreview
}

// Preview renders the messages a Discord listener with the given draft settings would post for
// eventType (default version.published), from the newest published version in its scope or an
// example version. Nothing is stored or sent (admin).
func (s *Listeners) Preview(ctx context.Context, p Principal, in ListenerInput, eventType string) (ListenerPreview, error) {
	if err := p.RequireAdmin(); err != nil {
		return ListenerPreview{}, err
	}
	if s.d.Previewer == nil || s.d.Samples == nil {
		return ListenerPreview{}, domain.Conflict(domain.ProblemConflict, "Previews are not available.")
	}
	if eventType == "" {
		eventType = domain.EventVersionPublished
	}
	if eventType != domain.EventVersionPublished && !slices.Contains(domain.NoticeEventTypes, eventType) {
		return ListenerPreview{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleListenerDiscord, "event_type", eventType,
			"event_type must be version.published or one of "+strings.Join(domain.NoticeEventTypes, ", ")+".")
	}
	l := domain.Listener{Name: "preview", Kind: domain.ListenerDiscord, Scope: in.Scope, Settings: domain.ListenerSettings{
		AttachmentLimit: in.AttachmentLimit, PublicBaseURL: strings.TrimRight(strings.TrimSpace(in.PublicBaseURL), "/"), Discord: in.Discord,
	}}
	if err := domain.ValidateListener(&l); err != nil {
		return ListenerPreview{}, err
	}
	if err := validateLinks(l.Settings); err != nil {
		return ListenerPreview{}, err
	}

	project, _ := strings.CutPrefix(l.Scope, "project:")
	if l.Scope == domain.GuideScopeGlobal {
		project = ""
	}
	e, found, err := s.d.Samples.LatestPublishedEvent(ctx, project)
	if err != nil {
		return ListenerPreview{}, err
	}
	out := ListenerPreview{Sample: SampleLatest}
	if !found {
		e, out.Sample = exampleEvent(project, s.d.Now()), SampleExample
	}
	if eventType != domain.EventVersionPublished {
		e.Type, e.Payload = eventType, nil
		if strings.HasPrefix(eventType, "project.") || eventType == domain.EventTest {
			e.Version = ""
		}
	}
	out.Messages, err = s.d.Previewer.Preview(l, e)
	return out, err
}

// validateLinks checks the URLs a Discord message links to.
func validateLinks(st domain.ListenerSettings) error {
	if st.PublicBaseURL != "" {
		u, err := url.Parse(st.PublicBaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return domain.Invalid(domain.ProblemInvalidInput, domain.RuleListenerBaseURL, "settings.public_base_url", st.PublicBaseURL,
				"public_base_url must be an http(s) URL without query or fragment, e.g. https://publisher.example.com.")
		}
	}
	if st.Discord != nil && st.Discord.AvatarURL != "" {
		u, err := url.Parse(st.Discord.AvatarURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return domain.Invalid(domain.ProblemInvalidInput, domain.RuleListenerDiscord, "settings.discord.avatar_url", st.Discord.AvatarURL,
				"avatar_url must be an http(s) image URL, e.g. https://example.com/bot.png.")
		}
	}
	return nil
}

// exampleEvent is shown when nothing was published in the scope yet.
func exampleEvent(project string, now time.Time) domain.Event {
	display := project
	if project == "" {
		project, display = "example-plugin", "Example Plugin"
	}
	md := "Homes can now be shared with friends.\n\n### Added\n\n- `/home share <player>` gives a friend access to a home.\n\n" +
		"### Fixed\n\n- Homes in unloaded chunks no longer fail to teleport.\n"
	payload, _ := json.Marshal(map[string]any{
		"version": "1.2.0", "channel": "release", "published_by": "project:" + project,
		"changelog":          map[string]any{"summary": "Homes can now be shared with friends."},
		"changelog_markdown": md, "web_path": WebPath(project, domain.MustParseVersion("1.2.0")),
		"files": []map[string]any{{"name": project + "-1.2.0.jar", "role": "primary", "size": 1572864,
			"sha256": strings.Repeat("3f", 32), "download_path": "/api/v1/projects/" + project + "/versions/1.2.0/files/" + project + "-1.2.0.jar"}},
		"source": map[string]any{"commit": strings.Repeat("3f9c2ab", 5) + "00000", "dirty": false},
	})
	return domain.Event{ID: "preview", Type: domain.EventVersionPublished, Project: project, ProjectDisplay: display,
		Version: "1.2.0", OccurredAt: now, Payload: payload}
}
