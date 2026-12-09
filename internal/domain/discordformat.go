package domain

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// RuleListenerDiscord is the rule of Discord message format errors (FR-092).
const RuleListenerDiscord = "listener.discord"

// Discord limits (https://discord.com/developers/docs/resources/message, webhook).
const (
	DiscordMaxContent     = 2000
	DiscordMaxTitle       = 256
	DiscordMaxDescription = 4096
	DiscordMaxFooter      = 2048
	DiscordMaxUsername    = 80
)

// DiscordFormat is a Discord listener's message format (FR-092). The zero value, and every empty
// field, keeps the built-in message.
type DiscordFormat struct {
	Username  string `json:"username,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	// Mention is "", "here", "everyone" or a role id; it prefixes release messages.
	Mention   string            `json:"mention,omitempty"`
	Published DiscordPublished  `json:"published"`
	Notices   map[string]string `json:"notices,omitempty"` // event type → template
}

// DiscordPublished shapes the messages of a version.published event.
type DiscordPublished struct {
	Content       string `json:"content,omitempty"` // text before the changelog in the first message
	Title         string `json:"title,omitempty"`
	Description   string `json:"description,omitempty"`
	Footer        string `json:"footer,omitempty"`
	Color         string `json:"color,omitempty"` // "#rrggbb"; empty = channel color
	HideEmbed     bool   `json:"hide_embed,omitempty"`
	HideChangelog bool   `json:"hide_changelog,omitempty"`
	HideFile      bool   `json:"hide_file,omitempty"`
}

// PublishedPlaceholders and NoticePlaceholders are the names templates may use.
var (
	PublishedPlaceholders = []string{"project", "project_name", "version", "channel", "summary", "url", "file",
		"file_size", "sha256", "published_by", "commit", "commit_short", "date"}
	NoticePlaceholders = []string{"project", "project_name", "version", "event", "date"}
)

// NoticeEventTypes are the event types with a notice template: every stored type but
// version.published, plus the test event.
var NoticeEventTypes = append(slices.Clone(EventTypes[1:]), EventTest)

// IsZero reports whether the format changes nothing.
func (f *DiscordFormat) IsZero() bool {
	return f == nil || (f.Username == "" && f.AvatarURL == "" && f.Mention == "" && f.Published == DiscordPublished{} && len(f.Notices) == 0)
}

// ColorValue returns the custom embed color and whether one is set (validated: "#rrggbb").
func (p DiscordPublished) ColorValue() (int, bool) {
	if p.Color == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(p.Color[1:], 16, 32)
	return int(n), err == nil
}

// ValidateDiscordFormat trims and checks a format; it returns nil for a format that changes nothing.
// The avatar URL is checked by the service (the domain parses no URLs).
func ValidateDiscordFormat(f *DiscordFormat) (*DiscordFormat, error) {
	if f == nil {
		return nil, nil
	}
	const field = "settings.discord."
	f.Username = strings.TrimSpace(f.Username)
	f.AvatarURL = strings.TrimSpace(f.AvatarURL)
	f.Mention = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(f.Mention)), "@")
	if u := strings.ToLower(f.Username); utf8.RuneCountInString(f.Username) > DiscordMaxUsername || hasControl(f.Username, false) ||
		strings.Contains(u, "discord") || strings.Contains(u, "clyde") {
		return nil, Invalid(ProblemInvalidInput, RuleListenerDiscord, field+"username", f.Username,
			"username must be at most 80 characters without line breaks and must not contain \"discord\" or \"clyde\" (Discord refuses those).")
	}
	if !validMention(f.Mention) {
		return nil, Invalid(ProblemInvalidInput, RuleListenerDiscord, field+"mention", f.Mention,
			"mention must be empty, \"here\", \"everyone\" or a role id (digits; Discord: Server Settings → Roles → Copy Role ID).")
	}
	p := &f.Published
	p.Color = strings.ToLower(strings.TrimSpace(p.Color))
	if p.Color != "" && (len(p.Color) != 7 || p.Color[0] != '#' || strings.Trim(p.Color[1:], "0123456789abcdef") != "") {
		return nil, Invalid(ProblemInvalidInput, RuleListenerDiscord, field+"published.color", p.Color,
			"color must be #rrggbb, e.g. #2ea043, or empty for the channel color.")
	}
	for _, t := range []struct {
		name string
		text *string
		max  int
	}{
		{"content", &p.Content, DiscordMaxContent}, {"title", &p.Title, DiscordMaxTitle},
		{"description", &p.Description, DiscordMaxDescription}, {"footer", &p.Footer, DiscordMaxFooter},
	} {
		*t.text = strings.TrimSpace(*t.text)
		if err := checkTemplate(field+"published."+t.name, *t.text, t.max, PublishedPlaceholders); err != nil {
			return nil, err
		}
	}
	for typ, text := range f.Notices {
		if !slices.Contains(NoticeEventTypes, typ) {
			return nil, Invalid(ProblemInvalidInput, RuleListenerDiscord, field+"notices", typ,
				"Unknown notice type; valid: "+strings.Join(NoticeEventTypes, ", ")+".")
		}
		text = strings.TrimSpace(text)
		if text == "" {
			delete(f.Notices, typ)
			continue
		}
		if err := checkTemplate(field+"notices."+typ, text, DiscordMaxContent, NoticePlaceholders); err != nil {
			return nil, err
		}
		f.Notices[typ] = text
	}
	if f.IsZero() {
		return nil, nil
	}
	return f, nil
}

func validMention(m string) bool {
	if m == "" || m == "here" || m == "everyone" {
		return true
	}
	return len(m) >= 17 && len(m) <= 20 && strings.Trim(m, "0123456789") == ""
}

func checkTemplate(field, text string, maxLen int, allowed []string) error {
	if utf8.RuneCountInString(text) > maxLen {
		return Invalid(ProblemInvalidInput, RuleListenerDiscord, field, truncateRunes(text, 40)+"…",
			"Template is longer than Discord allows here ("+strconv.Itoa(maxLen)+" characters).")
	}
	if name, ok := firstBadPlaceholder(text, allowed); !ok {
		return Invalid(ProblemInvalidInput, RuleListenerDiscord, field, name,
			"Unknown placeholder "+name+"; available: {"+strings.Join(allowed, "}, {")+"}. Write {{ and }} for literal braces.")
	}
	return nil
}

// firstBadPlaceholder returns the first placeholder not in allowed (or an unclosed "{").
func firstBadPlaceholder(text string, allowed []string) (string, bool) {
	bad, ok := "", true
	scanTemplate(text, func(string) {}, func(name string) {
		if ok && !slices.Contains(allowed, name) {
			bad, ok = "{"+name+"}", false
		}
	}, func(rest string) {
		if ok {
			bad, ok = truncateRunes(rest, 20), false
		}
	})
	return bad, ok
}

// scanTemplate splits a template into literal text and {name} placeholders; "{{" and "}}" are
// literal braces. A "{" that does not start a placeholder calls bad with the rest of the text and
// is kept literally.
func scanTemplate(text string, lit, placeholder, bad func(string)) {
	for text != "" {
		i := strings.IndexAny(text, "{}")
		if i < 0 {
			lit(text)
			return
		}
		lit(text[:i])
		rest := text[i:]
		switch {
		case strings.HasPrefix(rest, "{{"), strings.HasPrefix(rest, "}}"):
			lit(rest[:1])
			text = rest[2:]
		case rest[0] == '}':
			lit("}")
			text = rest[1:]
		default:
			end := strings.IndexByte(rest, '}')
			if end > 1 && isPlaceholderName(rest[1:end]) {
				placeholder(rest[1:end])
				text = rest[end+1:]
			} else {
				bad(rest)
				lit("{")
				text = rest[1:]
			}
		}
	}
}

func isPlaceholderName(s string) bool {
	for _, c := range s {
		if (c < 'a' || c > 'z') && c != '_' {
			return false
		}
	}
	return s != ""
}

// RenderTemplate substitutes placeholders; unknown names are kept as written.
func RenderTemplate(text string, vars map[string]string) string {
	var b strings.Builder
	b.Grow(len(text) + 64)
	scanTemplate(text, func(s string) { b.WriteString(s) }, func(name string) {
		if v, ok := vars[name]; ok {
			b.WriteString(v)
		} else {
			b.WriteString("{" + name + "}")
		}
	}, func(string) {})
	return b.String()
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// DiscordPreview is one rendered Discord message, as the website previews it (FR-093).
type DiscordPreview struct {
	Content    string
	Username   string
	AvatarURL  string
	Embed      *DiscordPreviewEmbed
	Attachment *DiscordPreviewFile
}

// DiscordPreviewEmbed is a previewed embed.
type DiscordPreviewEmbed struct {
	Title, Description, URL, Footer string
	Color                           int
}

// DiscordPreviewFile is a previewed attachment.
type DiscordPreviewFile struct {
	Name string
	Size int64
}
