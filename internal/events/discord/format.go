package discord

import (
	"fmt"
	"strings"
	"unicode/utf8"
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
	Changelog         struct {
		Summary string `json:"summary"`
	} `json:"changelog"`
}

// Embed is a Discord embed.
type Embed struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
	Color       int    `json:"color"`
}

// Message is one webhook post.
type Message struct {
	Content string
	Embed   *Embed
	Attach  *File // primary file to upload with this message
}

var channelColors = map[string]int{"release": 0x2EA043, "rc": 0x1F6FEB, "beta": 0xD29922, "alpha": 0xCF222E}

// PlanPublished turns a published version into the messages to post, in order: the first carries
// the embed, the changelog is split over as many messages as needed (each content <= 2000
// characters, split between sections and entries), and the last attaches the primary file if it is
// within limit, or names it with size and checksum otherwise (FR-077). A download link is added
// only when publicBase is set.
func PlanPublished(displayName string, p Published, limit int64, publicBase string) []Message {
	embed := &Embed{
		Title:       truncate(displayName+" "+p.Version, MaxEmbedTitle),
		Description: truncate(p.Changelog.Summary, MaxEmbedDescription),
		Color:       channelColors[p.Channel],
	}
	if publicBase != "" && p.WebPath != "" {
		embed.URL = publicBase + p.WebPath
	}
	chunks := SplitChangelog(p.ChangelogMarkdown, MaxContent)

	var primary *File
	for i := range p.Files {
		if p.Files[i].Role == "primary" {
			primary = &p.Files[i]
		}
	}
	var attach *File
	if primary != nil {
		if primary.Size <= limit {
			attach = primary
		} else {
			line := fmt.Sprintf("📦 %s · %s · sha256 %s", primary.Name, humanSize(primary.Size), primary.SHA256)
			if publicBase != "" {
				line += "\n<" + publicBase + primary.DownloadPath + ">"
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
	msgs := make([]Message, len(chunks))
	for i, c := range chunks {
		msgs[i].Content = c
	}
	msgs[0].Embed = embed
	msgs[len(msgs)-1].Attach = attach
	return msgs
}

// Notice is the one-line message for events other than version.published.
func Notice(eventType, displayName, version string) Message {
	subject := "**" + displayName + "**"
	if version != "" {
		subject += " " + version
	}
	text := map[string]string{
		"version.yanked":   "🙈 %s was yanked (hidden from listings).",
		"version.unyanked": "👀 %s is visible again.",
		"version.trashed":  "🗑️ %s was moved to the trash.",
		"version.restored": "♻️ %s was restored from the trash.",
		"version.deleted":  "❌ %s was deleted permanently.",
		"project.trashed":  "🗑️ Project %s was moved to the trash.",
		"project.restored": "♻️ Project %s was restored.",
		"project.deleted":  "❌ Project %s was deleted permanently.",
		"publisher.test":   "✅ Test message from PublisherMCP for %s.",
	}[eventType]
	if text == "" {
		text = "ℹ️ %s: " + eventType
	}
	return Message{Content: fmt.Sprintf(text, subject)}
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
