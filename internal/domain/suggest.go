package domain

import "strings"

// CheckVersion parses s like ParseVersion and, when s is invalid, attaches the most likely intended
// version as the error's Suggestion (FR-014). Every user-facing path validates versions with it.
func CheckVersion(s string) (Version, error) {
	v, err := ParseVersion(s)
	if err == nil {
		return v, nil
	}
	if de, ok := err.(*Error); ok { //nolint:errorlint // ParseVersion returns *Error directly
		if sug, ok := SuggestVersion(s); ok {
			de.Suggestion = sug
			de.Detail += " Did you mean " + sug + "?"
		}
	}
	return v, err
}

var (
	finalAliases   = map[string]bool{"release": true, "final": true, "stable": true, "ga": true, "rel": true}
	channelAliases = map[string]string{"a": "alpha", "b": "beta", "pre": "rc", "preview": "beta", "snapshot": "alpha",
		"dev": "alpha", "candidate": "rc", "releasecandidate": "rc", "cr": "rc"}
	channelNamesOrdered = []string{"alpha", "beta", "rc"}
)

// SuggestVersion repairs common mistakes in a version string. The rules, applied in order
// (data-model.md "Suggestion rules"): trim and drop a leading "v"; lowercase the channel; map
// release/final/stable/ga to "no channel"; map aliases and misspellings (edit distance <= 2) of
// alpha, beta, rc to the nearest channel; strip leading zeros; pad missing parts (1.2 → 1.2.0);
// separate a glued counter (-beta1 → -beta.1); raise counter 0 to 1; sanitize build metadata. It
// reports ok only if the result is valid and differs from s.
func SuggestVersion(s string) (string, bool) {
	in := strings.TrimSpace(s)
	if len(in) > 2*maxVersionLen {
		return "", false
	}
	if len(in) > 1 && (in[0] == 'v' || in[0] == 'V') && in[1] >= '0' && in[1] <= '9' {
		in = in[1:]
	}
	rest, build, hasBuild := strings.Cut(in, "+")

	// The core ends at the first character that is neither a digit nor a dot.
	end := 0
	for end < len(rest) && (rest[end] >= '0' && rest[end] <= '9' || rest[end] == '.') {
		end++
	}
	core, pre := strings.TrimRight(rest[:end], "."), strings.TrimLeft(rest[end:], "-_. ")
	nums := strings.Split(core, ".")
	if core == "" || len(nums) > 3 {
		return "", false
	}
	for len(nums) < 3 {
		nums = append(nums, "0")
	}
	for i, n := range nums {
		v, ok := normalizeNum(n)
		if !ok {
			return "", false
		}
		nums[i] = v
	}
	out := strings.Join(nums, ".")

	if pre != "" {
		ch, counter, ok := suggestPre(pre)
		if !ok {
			return "", false
		}
		if ch != "" {
			out += "-" + ch
			if counter != "" {
				out += "." + counter
			}
		}
	}
	if hasBuild {
		if b := sanitizeBuild(build); b != "" {
			out += "+" + b
		}
	}
	if out == s {
		return "", false
	}
	if _, err := ParseVersion(out); err != nil {
		return "", false
	}
	return out, true
}

func normalizeNum(s string) (string, bool) {
	if s == "" {
		return "0", true
	}
	t := strings.TrimLeft(s, "0")
	if t == "" {
		t = "0"
	}
	if _, ok := parseNum(t); !ok {
		return "", false
	}
	return t, true
}

// suggestPre maps a pre-release part to channel and counter. channel "" means final release.
func suggestPre(pre string) (channel, counter string, ok bool) {
	p := strings.ToLower(pre)
	// Split name and counter: "beta.2", "beta-2", "beta_2", "beta2", "beta 2".
	i := 0
	for i < len(p) && (p[i] < '0' || p[i] > '9') {
		i++
	}
	name := strings.TrimRight(p[:i], ".-_ ")
	num := strings.Trim(p[i:], ".-_ ")
	if name == "" {
		return "", "", false
	}
	switch {
	case finalAliases[name]:
		return "", "", true
	case channelAliases[name] != "":
		channel = channelAliases[name]
	default:
		channel = nearest(name, channelNamesOrdered, 2)
		if channel == "" {
			return "", "", false
		}
	}
	if num != "" {
		n, ok := normalizeNum(num)
		if !ok {
			return "", "", false
		}
		if n == "0" {
			n = "1"
		}
		counter = n
	}
	return channel, counter, true
}

func sanitizeBuild(b string) string {
	var parts []string
	for ident := range strings.SplitSeq(b, ".") {
		var sb strings.Builder
		for i := range len(ident) {
			c := ident[i]
			if isBuildChar(c) {
				sb.WriteByte(c)
			} else {
				sb.WriteByte('-')
			}
		}
		if sb.Len() > 0 {
			parts = append(parts, sb.String())
		}
	}
	return strings.Join(parts, ".")
}

var sectionSynonyms = map[string]string{
	"add": "added", "adds": "added", "addition": "added", "additions": "added", "new": "added", "feature": "added",
	"features": "added", "feat": "added", "feats": "added",
	"change": "changed", "changes": "changed", "update": "changed", "updated": "changed", "updates": "changed",
	"improved": "changed", "improvement": "changed", "improvements": "changed", "modified": "changed",
	"deprecate": "deprecated", "deprecation": "deprecated", "deprecations": "deprecated",
	"remove": "removed", "removal": "removed", "removals": "removed", "deleted": "removed",
	"fix": "fixed", "fixes": "fixed", "bugfix": "fixed", "bugfixes": "fixed", "bug": "fixed", "bugs": "fixed",
	"vulnerability": "security", "vulnerabilities": "security", "cve": "security", "secure": "security",
}

// SuggestSection maps an unknown changelog section key to the most likely allowed one.
func SuggestSection(key string) (string, bool) {
	k := strings.ToLower(strings.TrimSpace(key))
	k = strings.NewReplacer("_", "", "-", "", " ", "").Replace(k)
	if _, ok := ParseSection(k); ok {
		return k, k != key
	}
	if s, ok := sectionSynonyms[k]; ok {
		return s, true
	}
	if s := nearest(k, sectionKeys[:], 2); s != "" {
		return s, true
	}
	return "", false
}

// nearest returns the candidate with the smallest edit distance <= maxDist (first wins ties).
func nearest(s string, candidates []string, maxDist int) string {
	// Very short inputs only match with distance 1, so "xy" does not become "rc".
	limit := maxDist
	if len(s) <= 2 {
		limit = 1
	}
	best, bestD := "", limit+1
	for _, c := range candidates {
		if d := editDistance(s, c); d <= limit && d < bestD {
			best, bestD = c, d
		}
	}
	return best
}

// editDistance is the optimal string alignment distance (Levenshtein plus adjacent
// transpositions), so "bta" and "beat" are close to "beta".
func editDistance(a, b string) int {
	if len(a) > 64 || len(b) > 64 {
		return 1 << 30
	}
	prev2 := make([]int, len(b)+1)
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(b)]
}

// NextVersion proposes the next version after v in the same line: the next counter for a
// pre-release (-beta → -beta.1, -beta.2 → -beta.3), otherwise the next minor (1.4.0 → 1.4.1).
func NextVersion(v Version) Version {
	n := Version{Release: v.Release, Major: v.Major, Minor: v.Minor, Channel: v.Channel, Counter: v.Counter}
	if v.Channel == ChannelRelease || v.Counter >= maxVersionNum {
		n.Channel, n.Counter = ChannelRelease, 0
		n.Minor++
		return n
	}
	n.Counter++
	return n
}
