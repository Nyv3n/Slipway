package discord

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"publishermcp/internal/domain"
)

// Discord limits (https://discord.com/developers/docs/resources/message).
const (
	MaxContent          = 2000
	MaxEmbedDescription = 4096
	MaxEmbedTitle       = 256
	MaxEmbedTotal       = 6000
)

// File is a file of a published version, as carried by the event snapshot.
type File struct {
	Name         string `json:"name"`
	Role         string `json:"role"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256"`
	DownloadPath string `json:"download_path"`
}

// Published is the part of a version.published snapshot the Discord listener uses.
type Published struct {
	Version           string `json:"version"`
	Channel           string `json:"channel"`
	Files             []File `json:"files"`
	ChangelogMarkdown string `json:"changelog_markdown"`
	WebPath           string `json:"web_path"`
	PublishedBy       string `json:"published_by"`
	Changelog         struct {
		Summary string `json:"summary"`
	} `json:"changelog"`
	Source *struct {
		Commit string `json:"commit"`
		Dirty  bool   `json:"dirty"`
	} `json:"source"`
}

// Embed is a Discord embed.
type Embed struct {
	Title       string       `json:"title,omitempty"`
	Description string       `json:"description,omitempty"`
	URL         string       `json:"url,omitempty"`
	Color       int          `json:"color"`
	Footer      *EmbedFooter `json:"footer,omitempty"`
}

// EmbedFooter is an embed's footer line.
type EmbedFooter struct {
	Text string `json:"text"`
}

// Message is one webhook post.
type Message struct {
	Content   string
	Embed     *Embed
	Attach    *File  // primary file to upload with this message
	Username  string // webhook name override; "" = the webhook's own
	AvatarURL string
	Mention   string // "", "here", "everyone" or a role id the content mentions; allowed to ping
}

// Options are what a listener and event contribute to the messages besides the event data.
type Options struct {
	Display    string // project display name
	Project    string // project name
	Limit      int64  // attachment limit in bytes
	PublicBase string // without trailing slash; "" = no links
	At         time.Time
	Format     *domain.DiscordFormat // nil = built-in messages (FR-092)
}

func (o Options) format() *domain.DiscordFormat {
	if o.Format == nil {
		return &domain.DiscordFormat{}
	}
	return o.Format
}

// mentionText is how a mention is written in message content.
func mentionText(m string) string {
	switch m {
	case "":
		return ""
	case "here", "everyone":
		return "@" + m
	}
	return "<@&" + m + ">"
}

var channelColors = map[string]int{"release": 0x2EA043, "rc": 0x1F6FEB, "beta": 0xD29922, "alpha": 0xCF222E}

// PlanPublished turns a published version into the messages to post, in order: the first carries
// the embed and the configured content line, the changelog is split over as many messages as needed
// (each content <= 2000 characters, split between sections and entries), and the last attaches the
// primary file if it is within the limit, or names it with size and checksum otherwise (FR-077).
// A download link is added only with a public base URL. The listener's format (FR-092) replaces
// texts and drops parts; empty fields keep the built-in message.
func PlanPublished(o Options, p Published) []Message {
	f := o.format()
	pf := f.Published
	var primary *File
	for i := range p.Files {
		if p.Files[i].Role == "primary" {
			primary = &p.Files[i]
		}
	}
	vars := publishedVars(o, p, primary)
	render := func(tmpl, fallback string, limit int) string {
		if tmpl == "" {
			return truncate(fallback, limit)
		}
		return truncate(strings.TrimSpace(domain.RenderTemplate(tmpl, vars)), limit)
	}

	var embed *Embed
	if !pf.HideEmbed {
		embed = &Embed{
			Title:       render(pf.Title, o.Display+" "+p.Version, MaxEmbedTitle),
			Description: render(pf.Description, p.Changelog.Summary, MaxEmbedDescription),
			Color:       channelColors[p.Channel],
		}
		if c, ok := pf.ColorValue(); ok {
			embed.Color = c
		}
		if footer := render(pf.Footer, "", domain.DiscordMaxFooter); footer != "" {
			embed.Footer = &EmbedFooter{Text: footer}
		}
		if room := MaxEmbedTotal - utf8.RuneCountInString(embed.Title) - footerLen(embed); utf8.RuneCountInString(embed.Description) > room {
			embed.Description = truncate(embed.Description, room)
		}
		if o.PublicBase != "" && p.WebPath != "" {
			embed.URL = o.PublicBase + p.WebPath
		}
		if embed.Title == "" && embed.Description == "" && embed.Footer == nil {
			embed = nil // Discord rejects empty embeds
		}
	}

	var chunks []string
	if !pf.HideChangelog {
		chunks = SplitChangelog(p.ChangelogMarkdown, MaxContent)
	}
	header := render(pf.Content, "", MaxContent)
	if m := mentionText(f.Mention); m != "" {
		header = truncate(strings.TrimSpace(m+" "+header), MaxContent)
	}
	if header != "" {
		if len(chunks) > 0 && utf8.RuneCountInString(header)+2+utf8.RuneCountInString(chunks[0]) <= MaxContent {
			chunks[0] = header + "\n\n" + chunks[0]
		} else {
			chunks = append([]string{header}, chunks...)
		}
	}

	var attach *File
	if primary != nil && !pf.HideFile {
		if primary.Size <= o.Limit {
			attach = primary
		} else {
			line := fmt.Sprintf("📦 %s · %s · sha256 %s", primary.Name, humanSize(primary.Size), primary.SHA256)
			if o.PublicBase != "" {
				line += "\n<" + o.PublicBase + primary.DownloadPath + ">"
			}
			if n := len(chunks); n > 0 && utf8.RuneCountInString(chunks[n-1])+2+utf8.RuneCountInString(line) <= MaxContent {
				chunks[n-1] += "\n\n" + line
			} else {
				chunks = append(chunks, line)
			}
		}
	}
	if len(chunks) == 0 {
		chunks = []string{""}
	}
	if chunks[0] == "" && embed == nil && attach == nil {
		chunks[0] = truncate(o.Display+" "+p.Version, MaxContent) // Discord rejects empty messages
	}
	msgs := make([]Message, len(chunks))
	for i, c := range chunks {
		msgs[i] = Message{Content: c, Username: f.Username, AvatarURL: f.AvatarURL}
	}
	msgs[0].Embed = embed
	msgs[0].Mention = f.Mention
	msgs[len(msgs)-1].Attach = attach
	return msgs
}

func footerLen(e *Embed) int {
	if e.Footer == nil {
		return 0
	}
	return utf8.RuneCountInString(e.Footer.Text)
}

func publishedVars(o Options, p Published, primary *File) map[string]string {
	v := map[string]string{
		"project": o.Display, "project_name": o.Project, "version": p.Version, "channel": p.Channel,
		"summary": p.Changelog.Summary, "published_by": p.PublishedBy, "date": o.At.UTC().Format(time.DateOnly),
		"url": "", "file": "", "file_size": "", "sha256": "", "commit": "", "commit_short": "",
	}
	if o.PublicBase != "" && p.WebPath != "" {
		v["url"] = o.PublicBase + p.WebPath
	}
	if primary != nil {
		v["file"], v["file_size"], v["sha256"] = primary.Name, humanSize(primary.Size), primary.SHA256
	}
	if p.Source != nil && p.Source.Commit != "" {
		v["commit"], v["commit_short"] = p.Source.Commit, p.Source.Commit[:min(7, len(p.Source.Commit))]
	}
	return v
}

var noticeTexts = map[string]string{
	"version.yanked":   "🙈 %s was yanked (hidden from listings).",
	"version.unyanked": "👀 %s is visible again.",
	"version.trashed":  "🗑️ %s was moved to the trash.",
	"version.restored": "♻️ %s was restored from the trash.",
	"version.deleted":  "❌ %s was deleted permanently.",
	"project.trashed":  "🗑️ Project %s was moved to the trash.",
	"project.restored": "♻️ Project %s was restored.",
	"project.deleted":  "❌ Project %s was deleted permanently.",
	"publisher.test":   "✅ Test message from PublisherMCP for %s.",
}

// Notice is the one-line message for events other than version.published; the listener's notice
// template for the event type replaces the built-in text.
func Notice(o Options, eventType, version string) Message {
	f := o.format()
	m := Message{Username: f.Username, AvatarURL: f.AvatarURL}
	if tmpl := f.Notices[eventType]; tmpl != "" {
		m.Content = truncate(strings.TrimSpace(domain.RenderTemplate(tmpl, map[string]string{
			"project": o.Display, "project_name": o.Project, "version": version, "event": eventType,
			"date": o.At.UTC().Format(time.DateOnly),
		})), MaxContent)
		if m.Content != "" {
			return m
		}
	}
	subject := "**" + o.Display + "**"
	if version != "" {
		subject += " " + version
	}
	text := noticeTexts[eventType]
	if text == "" {
		text = "ℹ️ %s: " + eventType
	}
	m.Content = fmt.Sprintf(text, subject)
	return m
}

// SplitChangelog splits rendered changelog Markdown (summary paragraph, "### Section" headings and
// "- entry" items with indented continuation lines) into chunks of at most limit characters. The
// summary is left out (it is the embed description). Chunks break between sections or entries; a
// section continued in the next chunk repeats its heading. An entry longer than a chunk is split at
// line breaks, then spaces, keeping fenced code blocks balanced. No entry text is dropped.
func SplitChangelog(md string, limit int) []string {
	type section struct {
		heading string
		entries []string
	}
	var sections []section
	for line := range strings.SplitSeq(strings.TrimRight(md, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "### "):
			sections = append(sections, section{heading: line})
		case len(sections) == 0:
			// summary paragraph before the first section
		case strings.HasPrefix(line, "- "):
			s := &sections[len(sections)-1]
			s.entries = append(s.entries, line)
		case line == "":
			// Between heading and entries, between sections, or inside an entry (code blocks):
			// keep it on the entry; trailing blank lines are trimmed below.
			s := &sections[len(sections)-1]
			if n := len(s.entries); n > 0 {
				s.entries[n-1] += "\n"
			}
		default: // continuation of the current entry
			s := &sections[len(sections)-1]
			if n := len(s.entries); n > 0 {
				s.entries[n-1] += "\n" + line
			}
		}
	}
	for i := range sections {
		for j, e := range sections[i].entries {
			sections[i].entries[j] = strings.TrimRight(e, "\n")
		}
	}

	var chunks []string
	var cur strings.Builder
	curLen := 0
	flush := func() {
		if curLen > 0 {
			chunks = append(chunks, cur.String())
		}
		cur.Reset()
		curLen = 0
	}
	add := func(s string) { // caller guarantees it fits
		if curLen > 0 {
			cur.WriteByte('\n')
			curLen++
		}
		cur.WriteString(s)
		curLen += utf8.RuneCountInString(s)
	}
	fits := func(s string) bool {
		extra := utf8.RuneCountInString(s)
		if curLen > 0 {
			extra++
		}
		return curLen+extra <= limit
	}
	for _, sec := range sections {
		headingDone := false
		for _, e := range sec.entries {
			heading := sec.heading
			if headingDone {
				heading = ""
			}
			block := e
			if heading != "" {
				block = heading + "\n" + e
			}
			if !fits(block) {
				flush()
				if headingDone {
					heading = sec.heading + " (continued)"
				}
				block = heading + "\n" + e
			}
			if fits(block) {
				add(block)
				headingDone = true
				continue
			}
			// The entry alone is too long: split it into pieces under the heading.
			h := heading
			for _, piece := range splitLong(e, limit-utf8.RuneCountInString(sec.heading+" (continued)")-1) {
				if !fits(h + "\n" + piece) {
					flush()
				}
				add(h + "\n" + piece)
				h = sec.heading + " (continued)"
			}
			headingDone = true
		}
	}
	flush()
	return chunks
}

// splitLong splits s into pieces of at most limit characters at line breaks, then spaces, then
// anywhere, closing and reopening fenced code blocks that span a cut.
func splitLong(s string, limit int) []string {
	const fence = "```"
	limit -= len(fence) + 1 // room to close a fence at a cut
	var out []string
	inFence := false
	for s != "" {
		prefix := ""
		if inFence {
			prefix = fence + "\n"
		}
		if utf8.RuneCountInString(prefix+s) <= limit+len(fence)+1 {
			out = append(out, prefix+s)
			break
		}
		cut := byteIndexAtRunes(s, limit-utf8.RuneCountInString(prefix))
		if i := strings.LastIndexByte(s[:cut], '\n'); i > 0 {
			cut = i
		} else if i := strings.LastIndexByte(s[:cut], ' '); i > 0 {
			cut = i
		}
		piece := s[:cut]
		for range strings.Count(piece, fence) {
			inFence = !inFence
		}
		if inFence {
			piece += "\n" + fence
		}
		out = append(out, prefix+piece)
		s = strings.TrimLeft(s[cut:], "\n ")
	}
	return out
}

func byteIndexAtRunes(s string, n int) int {
	if n <= 0 {
		return 0
	}
	i := 0
	for j := range s {
		if i == n {
			return j
		}
		i++
	}
	return len(s)
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGT"[exp])
}
