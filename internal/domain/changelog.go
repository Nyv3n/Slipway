package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Changelog rules (data-model.md "changelog").
const (
	maxEntryChars     = 2000
	maxSummaryChars   = 500
	maxChangelogBytes = 64 << 10
)

// Changelog rule identifiers.
const (
	RuleChangelogFormat  = "changelog.format"
	RuleChangelogSection = "changelog.section"
	RuleChangelogEmpty   = "changelog.empty"
	RuleChangelogEntry   = "changelog.entry"
	RuleChangelogSummary = "changelog.summary"
	RuleChangelogSize    = "changelog.size"
)

// Section is a Keep a Changelog section. The numeric order is the render order.
type Section uint8

// Sections in render order.
const (
	SectionAdded Section = iota
	SectionChanged
	SectionDeprecated
	SectionRemoved
	SectionFixed
	SectionSecurity
	sectionCount
)

var (
	sectionKeys   = [sectionCount]string{"added", "changed", "deprecated", "removed", "fixed", "security"}
	sectionTitles = [sectionCount]string{"Added", "Changed", "Deprecated", "Removed", "Fixed", "Security"}
)

// Key is the section's JSON key, e.g. "added".
func (s Section) Key() string { return sectionKeys[s] }

// Title is the section's heading, e.g. "Added".
func (s Section) Title() string { return sectionTitles[s] }

// ParseSection maps a JSON key to its section. Keys are case-sensitive.
func ParseSection(key string) (Section, bool) {
	for i, k := range sectionKeys {
		if k == key {
			return Section(i), true
		}
	}
	return 0, false
}

// Changelog is a validated, structured changelog. The zero value is not valid; build one with
// NewChangelog or ParseChangelog.
type Changelog struct {
	Summary  string
	sections [sectionCount][]string
}

// Rendered holds the three renderings of a changelog, computed once at publish.
type Rendered struct {
	Markdown string
	Text     string
	HTML     string
}

// Entries returns the entries of one section (nil if empty). The slice must not be modified.
func (c Changelog) Entries(s Section) []string { return c.sections[s] }

// Count returns the total number of entries.
func (c Changelog) Count() int {
	n := 0
	for _, e := range c.sections {
		n += len(e)
	}
	return n
}

// NewChangelog validates and normalizes a changelog: line endings become \n, the summary and
// every entry are trimmed. Sections are keyed by their JSON key ("added", "fixed", ...).
func NewChangelog(summary string, sections map[string][]string) (Changelog, error) {
	var c Changelog
	if unknown := unknownSections(sections); unknown != "" {
		err := invalidChangelog(RuleChangelogSection, "changelog.sections", unknown,
			fmt.Sprintf("Unknown changelog section %q. Allowed sections (lowercase): %s.", unknown, strings.Join(sectionKeys[:], ", ")))
		if sug, ok := SuggestSection(unknown); ok {
			err.Suggestion = sug
			err.Detail += " Did you mean " + sug + "?"
		}
		return c, err
	}

	c.Summary = normalizeText(summary)
	if !utf8.ValidString(c.Summary) || hasControl(c.Summary, true) || utf8.RuneCountInString(c.Summary) > maxSummaryChars {
		return Changelog{}, invalidChangelog(RuleChangelogSummary, "changelog.summary", summary,
			fmt.Sprintf("Summary must be at most %d characters of valid text without control characters.", maxSummaryChars))
	}
	total := len(c.Summary)
	for i := range sectionCount {
		raw := sections[sectionKeys[i]]
		if len(raw) == 0 {
			continue
		}
		entries := make([]string, len(raw))
		for j, e := range raw {
			n := normalizeText(e)
			chars := utf8.RuneCountInString(n)
			if !utf8.ValidString(n) || hasControl(n, true) || chars < 1 || chars > maxEntryChars {
				return Changelog{}, invalidChangelog(RuleChangelogEntry,
					fmt.Sprintf("changelog.sections.%s[%d]", sectionKeys[i], j), e,
					fmt.Sprintf("Each changelog entry must be 1-%d characters of valid text without control characters (got %d).", maxEntryChars, chars))
			}
			entries[j] = n
			total += len(n)
		}
		c.sections[i] = entries
	}
	if c.Count() == 0 {
		return Changelog{}, invalidChangelog(RuleChangelogEmpty, "changelog.sections", "",
			"A changelog needs at least one entry, e.g. {\"sections\":{\"added\":[\"Support for X\"]}}.")
	}
	if total > maxChangelogBytes {
		return Changelog{}, invalidChangelog(RuleChangelogSize, "changelog", "",
			fmt.Sprintf("Changelog text totals %d bytes; the limit is %d (64 KiB). Shorten or merge entries.", total, maxChangelogBytes))
	}
	return c, nil
}

func unknownSections(sections map[string][]string) string {
	var unknown []string
	for k := range sections {
		if _, ok := ParseSection(k); !ok {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) == 0 {
		return ""
	}
	slices.Sort(unknown) // deterministic error for several unknown keys
	return unknown[0]
}

func normalizeText(s string) string {
	if strings.IndexByte(s, '\r') >= 0 {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
	}
	return strings.TrimSpace(s)
}

func invalidChangelog(rule, field, value, detail string) *Error {
	return Invalid(ProblemInvalidChangelog, rule, field, value, detail)
}

// changelogJSON is the stored and wire form. Field order gives the canonical render order.
type changelogJSON struct {
	Summary  string       `json:"summary,omitempty"`
	Sections sectionsJSON `json:"sections"`
}

type sectionsJSON struct {
	Added      []string `json:"added,omitempty"`
	Changed    []string `json:"changed,omitempty"`
	Deprecated []string `json:"deprecated,omitempty"`
	Removed    []string `json:"removed,omitempty"`
	Fixed      []string `json:"fixed,omitempty"`
	Security   []string `json:"security,omitempty"`
}

// MarshalJSON returns the canonical JSON form: sections in render order, empty ones omitted.
func (c Changelog) MarshalJSON() ([]byte, error) {
	s := c.sections
	return json.Marshal(changelogJSON{Summary: c.Summary, Sections: sectionsJSON{
		Added: s[SectionAdded], Changed: s[SectionChanged], Deprecated: s[SectionDeprecated],
		Removed: s[SectionRemoved], Fixed: s[SectionFixed], Security: s[SectionSecurity],
	}})
}

// ParseChangelog strictly decodes and validates the JSON form
// {"summary": "...", "sections": {"added": ["..."], ...}}.
func ParseChangelog(data []byte) (Changelog, error) {
	var in struct {
		Summary  string              `json:"summary"`
		Sections map[string][]string `json:"sections"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	err := dec.Decode(&in)
	if err == nil && dec.Decode(&struct{}{}) != io.EOF {
		err = errors.New("unexpected data after the changelog object")
	}
	if err != nil {
		return Changelog{}, invalidChangelog(RuleChangelogFormat, "changelog", "",
			"Changelog must be a JSON object {\"summary\": string, \"sections\": {\"added\": [string], ...}}: "+err.Error())
	}
	return NewChangelog(in.Summary, in.Sections)
}

// Markdown renders the changelog body (no version heading) as stable Markdown: the summary, then
// one "### Section" list per non-empty section in render order.
func (c Changelog) Markdown() string {
	var b strings.Builder
	if c.Summary != "" {
		b.WriteString(c.Summary)
	}
	for i, entries := range c.sections {
		if len(entries) == 0 {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("### ")
		b.WriteString(sectionTitles[i])
		b.WriteString("\n")
		for _, e := range entries {
			b.WriteString("\n- ")
			writeIndented(&b, e, "  ")
		}
	}
	b.WriteByte('\n')
	return b.String()
}

// writeIndented writes s, indenting every line after the first (blank lines stay empty).
func writeIndented(b *strings.Builder, s, indent string) {
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			b.WriteByte('\n')
			if line != "" {
				b.WriteString(indent)
			}
		}
		b.WriteString(line)
	}
}

// Text renders the changelog as plain text: Markdown formatting removed, links as "text (url)".
func (c Changelog) Text() string {
	var b strings.Builder
	if c.Summary != "" {
		b.WriteString(plainText(c.Summary))
	}
	for i, entries := range c.sections {
		if len(entries) == 0 {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(sectionTitles[i])
		for _, e := range entries {
			b.WriteString("\n- ")
			writeIndented(&b, plainText(e), "  ")
		}
	}
	b.WriteByte('\n')
	return b.String()
}

// HTML renders the changelog with goldmark in safe mode plus two independent layers: the AST is
// sanitized before rendering (raw HTML becomes escaped text, images become their alt text, links
// must be http, https or mailto) and the output must pass a strict tag/attribute allow-list.
func (c Changelog) HTML() (string, error) {
	var buf bytes.Buffer
	buf.Grow(len(c.Summary) + 64*c.Count())
	if err := markdown.Convert([]byte(c.Markdown()), &buf); err != nil {
		return "", fmt.Errorf("render changelog: %w", err)
	}
	if err := checkHTMLAllowList(buf.Bytes()); err != nil {
		return "", fmt.Errorf("rendered changelog failed the HTML allow-list: %w", err)
	}
	return buf.String(), nil
}

// Render computes all three renderings.
func (c Changelog) Render() (Rendered, error) {
	h, err := c.HTML()
	if err != nil {
		return Rendered{}, err
	}
	return Rendered{Markdown: c.Markdown(), Text: c.Text(), HTML: h}, nil
}

// markdown is safe for concurrent use. WithUnsafe is never enabled.
var markdown = goldmark.New(
	goldmark.WithExtensions(extension.Strikethrough, extension.Linkify),
	goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(sanitizer{}, 0))),
)

var mdParser = markdown.Parser()

// sanitizer rewrites the AST before rendering; see Changelog.HTML.
type sanitizer struct{}

func (sanitizer) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	src := reader.Source()
	var targets []ast.Node
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.RawHTML, *ast.HTMLBlock, *ast.Image:
			targets = append(targets, n)
			return ast.WalkSkipChildren, nil
		case *ast.Link:
			if !allowedURL(n.Destination) {
				targets = append(targets, n)
			}
		case *ast.AutoLink:
			if !allowedURL(n.URL(src)) {
				targets = append(targets, n)
			}
		}
		return ast.WalkContinue, nil
	})
	for _, n := range targets {
		parent := n.Parent()
		if parent == nil {
			continue
		}
		switch n := n.(type) {
		case *ast.RawHTML:
			var v []byte
			for i := range n.Segments.Len() {
				seg := n.Segments.At(i)
				v = append(v, seg.Value(src)...)
			}
			parent.ReplaceChild(parent, n, rawString(v))
		case *ast.HTMLBlock:
			var v []byte
			for i := range n.Lines().Len() {
				seg := n.Lines().At(i)
				v = append(v, seg.Value(src)...)
			}
			if n.HasClosure() {
				v = append(v, n.ClosureLine.Value(src)...)
			}
			p := ast.NewParagraph()
			p.AppendChild(p, rawString(bytes.TrimRight(v, "\n")))
			parent.ReplaceChild(parent, n, p)
		case *ast.Image:
			parent.ReplaceChild(parent, n, rawString([]byte(inlineText(n, src))))
		case *ast.Link:
			for c := n.FirstChild(); c != nil; {
				next := c.NextSibling()
				parent.InsertBefore(parent, n, c)
				c = next
			}
			parent.RemoveChild(parent, n)
		case *ast.AutoLink:
			parent.ReplaceChild(parent, n, rawString(n.Label(src)))
		}
	}
}

// rawString is a text node the renderer always HTML-escapes and never interprets.
func rawString(v []byte) *ast.String {
	s := ast.NewString(v)
	s.SetRaw(true)
	return s
}

// allowedURL accepts only absolute http, https and mailto URLs. The check runs on the raw value and
// on its entity-, percent- and whitespace-decoded form, so encoded schemes (e.g. "&#106;avascript:")
// cannot slip through.
func allowedURL(raw []byte) bool {
	if !hasAllowedScheme(strings.TrimSpace(string(raw))) {
		return false
	}
	s := html.UnescapeString(string(raw))
	for range 3 {
		u := percentDecode(s)
		if u == s {
			break
		}
		s = u
	}
	s = strings.Map(func(r rune) rune {
		if r <= ' ' || r == 0x7f {
			return -1
		}
		return r
	}, s)
	return hasAllowedScheme(s)
}

// percentDecode decodes %XX escapes; malformed escapes are kept as they are.
func percentDecode(s string) string {
	if strings.IndexByte(s, '%') < 0 {
		return s
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b = append(b, byte(v))
				i += 2
				continue
			}
		}
		b = append(b, s[i])
	}
	return string(b)
}

func hasAllowedScheme(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "mailto:")
}

// plainText renders one Markdown snippet as plain text.
func plainText(md string) string {
	src := []byte(md)
	doc := mdParser.Parse(text.NewReader(src))
	return strings.TrimRight(blocksText(doc, src, "\n\n"), "\n")
}

func blocksText(n ast.Node, src []byte, sep string) string {
	var parts []string
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if s := blockText(c, src); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, sep)
}

func blockText(n ast.Node, src []byte) string {
	switch n := n.(type) {
	case *ast.Paragraph, *ast.TextBlock, *ast.Heading:
		return inlineText(n, src)
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		var b strings.Builder
		for i := range n.Lines().Len() {
			seg := n.Lines().At(i)
			b.Write(seg.Value(src))
		}
		return strings.TrimRight(b.String(), "\n")
	case *ast.List:
		var b strings.Builder
		sep := "\n\n"
		if n.IsTight {
			sep = "\n"
		}
		num := n.Start
		for item := n.FirstChild(); item != nil; item = item.NextSibling() {
			marker := "- "
			if n.IsOrdered() {
				marker = strconv.Itoa(num) + ". "
				num++
			}
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(marker)
			writeIndented(&b, blocksText(item, src, sep), strings.Repeat(" ", len(marker)))
		}
		return b.String()
	case *ast.Blockquote:
		lines := strings.Split(blocksText(n, src, "\n\n"), "\n")
		for i, l := range lines {
			lines[i] = strings.TrimRight("> "+l, " ")
		}
		return strings.Join(lines, "\n")
	case *ast.ThematicBreak:
		return "---"
	default:
		return blocksText(n, src, "\n\n")
	}
}

func inlineText(n ast.Node, src []byte) string {
	var b strings.Builder
	writeInline(&b, n, src)
	return b.String()
}

func writeInline(b *strings.Builder, n ast.Node, src []byte) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			v := c.Segment.Value(src)
			if !c.IsRaw() {
				v = util.ResolveNumericReferences(util.ResolveEntityNames(util.UnescapePunctuations(v)))
			}
			b.Write(v)
			if c.SoftLineBreak() || c.HardLineBreak() {
				b.WriteByte('\n')
			}
		case *ast.String:
			b.Write(c.Value)
		case *ast.CodeSpan:
			for t := c.FirstChild(); t != nil; t = t.NextSibling() {
				switch t := t.(type) {
				case *ast.Text:
					b.Write(t.Segment.Value(src))
				case *ast.String:
					b.Write(t.Value)
				}
			}
		case *ast.Link:
			label := inlineText(c, src)
			b.WriteString(label)
			if dest := string(c.Destination); dest != label {
				b.WriteString(" (")
				b.WriteString(dest)
				b.WriteByte(')')
			}
		case *ast.AutoLink:
			b.Write(c.Label(src))
		case *extast.Strikethrough, *ast.Emphasis:
			writeInline(b, c, src)
		default:
			writeInline(b, c, src)
		}
	}
}

// Allowed output of the HTML renderer: tag → allowed attributes.
var htmlAllowList = map[string]map[string]bool{
	"p": nil, "ul": nil, "li": nil, "em": nil, "strong": nil, "del": nil, "pre": nil,
	"blockquote": nil, "hr": nil, "br": nil,
	"h1": nil, "h2": nil, "h3": nil, "h4": nil, "h5": nil, "h6": nil,
	"ol":   {"start": true},
	"code": {"class": true},
	"a":    {"href": true, "title": true},
}

var voidTags = map[string]bool{"hr": true, "br": true}

// checkHTMLAllowList is a fail-closed scanner over the renderer output. It accepts only the
// well-formed subset goldmark emits: allow-listed tags, double-quoted allow-listed attributes,
// balanced nesting, and http/https/mailto links.
func checkHTMLAllowList(b []byte) error {
	var stack []string
	for i := 0; i < len(b); {
		if b[i] != '<' {
			i++
			continue
		}
		end := bytes.IndexByte(b[i:], '>')
		if end < 0 {
			return errors.New("unterminated tag")
		}
		tag := b[i+1 : i+end]
		i += end + 1
		if len(tag) > 0 && tag[0] == '/' {
			name := string(tag[1:])
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return fmt.Errorf("unbalanced closing tag </%s>", name)
			}
			stack = stack[:len(stack)-1]
			continue
		}
		name, attrs, err := parseTag(tag)
		if err != nil {
			return err
		}
		allowed, ok := htmlAllowList[name]
		if !ok {
			return fmt.Errorf("tag <%s> not allowed", name)
		}
		for k, v := range attrs {
			if !allowed[k] {
				return fmt.Errorf("attribute %s on <%s> not allowed", k, name)
			}
			switch k {
			case "href":
				if !hasAllowedScheme(html.UnescapeString(v)) {
					return fmt.Errorf("link target %q not allowed", v)
				}
			case "start":
				if _, err := strconv.ParseUint(v, 10, 32); err != nil {
					return fmt.Errorf("list start %q not a number", v)
				}
			case "class":
				// The value is quoted and escaped; goldmark may keep tabs from the info string.
				if !strings.HasPrefix(v, "language-") {
					return fmt.Errorf("class %q not allowed", v)
				}
			}
		}
		if !voidTags[name] {
			stack = append(stack, name)
		}
	}
	if len(stack) > 0 {
		return fmt.Errorf("unclosed tag <%s>", stack[len(stack)-1])
	}
	return nil
}

// parseTag parses `name` followed by ` attr="value"` pairs (the exact form goldmark writes).
func parseTag(tag []byte) (string, map[string]string, error) {
	j := 0
	for j < len(tag) && (tag[j] >= 'a' && tag[j] <= 'z' || j > 0 && tag[j] >= '0' && tag[j] <= '9') {
		j++
	}
	if j == 0 {
		return "", nil, errors.New("malformed tag")
	}
	name := string(tag[:j])
	var attrs map[string]string
	for rest := tag[j:]; len(rest) > 0; {
		if rest[0] != ' ' {
			return "", nil, fmt.Errorf("malformed attributes in <%s>", name)
		}
		rest = rest[1:]
		eq := bytes.Index(rest, []byte(`="`))
		if eq <= 0 {
			return "", nil, fmt.Errorf("malformed attribute in <%s>", name)
		}
		key := string(rest[:eq])
		for _, c := range key {
			if c < 'a' || c > 'z' {
				return "", nil, fmt.Errorf("malformed attribute name in <%s>", name)
			}
		}
		rest = rest[eq+2:]
		q := bytes.IndexByte(rest, '"')
		if q < 0 {
			return "", nil, fmt.Errorf("unterminated attribute in <%s>", name)
		}
		if attrs == nil {
			attrs = make(map[string]string, 2)
		}
		if _, dup := attrs[key]; dup {
			return "", nil, fmt.Errorf("duplicate attribute %s in <%s>", key, name)
		}
		attrs[key] = string(rest[:q])
		rest = rest[q+1:]
	}
	return name, attrs, nil
}
