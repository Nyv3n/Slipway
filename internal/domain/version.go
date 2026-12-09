package domain

import (
	"strconv"
	"strings"
)

// Channel is a release channel. Its numeric value is the ordering rank:
// alpha < beta < rc < release.
type Channel uint8

// Release channels, in ascending order.
const (
	ChannelAlpha Channel = iota
	ChannelBeta
	ChannelRC
	ChannelRelease
)

const (
	maxVersionLen = 128
	maxVersionNum = 1<<31 - 1
)

var channelNames = [...]string{ChannelAlpha: "alpha", ChannelBeta: "beta", ChannelRC: "rc", ChannelRelease: "release"}

func (c Channel) String() string {
	if int(c) < len(channelNames) {
		return channelNames[c]
	}
	return "unknown"
}

// ParseChannel parses a channel name including "release".
func ParseChannel(s string) (Channel, bool) {
	for i, n := range channelNames {
		if n == s {
			return Channel(i), true
		}
	}
	return 0, false
}

// Version is a parsed version string:
//
//	<release>.<major>.<minor>[-<channel>[.<counter>]][+<build>]
//
// A version without a channel is a final release (Channel == ChannelRelease, Counter == 0).
// Counter 0 means "no counter". Build metadata is kept for display but ignored for ordering and
// identity.
type Version struct {
	Release uint32
	Major   uint32
	Minor   uint32
	Channel Channel
	Counter uint32
	Build   string
}

// VersionKey is the identity of a version within a project: everything except build metadata.
type VersionKey struct {
	Release, Major, Minor uint32
	Channel               Channel
	Counter               uint32
}

// ParseVersion parses and validates s. Errors are *Error values with Code ProblemInvalidVersion
// and a specific Rule. It does not allocate for valid input.
func ParseVersion(s string) (Version, error) {
	if len(s) > maxVersionLen {
		return Version{}, versionErr(RuleVersionLength, s,
			"Version is longer than 128 characters.")
	}
	core, build, hasBuild := strings.Cut(s, "+")
	if hasBuild {
		if err := validateBuild(build); err != nil {
			return Version{}, versionErr(RuleVersionBuild, s, err.Error())
		}
	}
	nums, pre, hasPre := strings.Cut(core, "-")

	var v Version
	v.Build = build
	if err := parseCore(nums, &v); err != nil {
		err.Value = s
		return Version{}, err
	}
	v.Channel = ChannelRelease
	if hasPre {
		if err := parsePre(pre, &v); err != nil {
			err.Value = s
			return Version{}, err
		}
	}
	return v, nil
}

// MustParseVersion is ParseVersion for trusted constants; it panics on invalid input.
func MustParseVersion(s string) Version {
	v, err := ParseVersion(s)
	if err != nil {
		panic(err)
	}
	return v
}

func parseCore(s string, v *Version) *Error {
	if s == "" || strings.Count(s, ".") != 2 {
		return versionErr(RuleVersionFormat, s,
			"Version must have exactly three numeric parts: <release>.<major>.<minor>, e.g. 1.4.0.")
	}
	a, rest, _ := strings.Cut(s, ".")
	b, c, _ := strings.Cut(rest, ".")
	var ok bool
	if v.Release, ok = parseNum(a); !ok {
		return numErr(a)
	}
	if v.Major, ok = parseNum(b); !ok {
		return numErr(b)
	}
	if v.Minor, ok = parseNum(c); !ok {
		return numErr(c)
	}
	return nil
}

func parsePre(s string, v *Version) *Error {
	name, counter, hasCounter := strings.Cut(s, ".")
	switch name {
	case "alpha":
		v.Channel = ChannelAlpha
	case "beta":
		v.Channel = ChannelBeta
	case "rc":
		v.Channel = ChannelRC
	default:
		return versionErr(RuleVersionChannel, s,
			"Channel '"+name+"' is not allowed. Allowed channels: alpha, beta, rc (lowercase). "+
				"A final release has no channel; a counter is separated by a dot (e.g. -beta.2).")
	}
	if !hasCounter {
		return nil
	}
	n, ok := parseNum(counter)
	if !ok || n == 0 {
		return versionErr(RuleVersionCounter, s,
			"Channel counter '"+counter+"' is invalid. It must be a positive whole number without leading zeros, e.g. -beta.1.")
	}
	v.Counter = n
	return nil
}

// parseNum parses a non-negative decimal without sign or leading zeros, up to 2^31-1.
func parseNum(s string) (uint32, bool) {
	if s == "" || len(s) > 10 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	var n uint64
	for i := range len(s) {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + uint64(c-'0')
	}
	if n > maxVersionNum {
		return 0, false
	}
	return uint32(n), true
}

func validateBuild(s string) error {
	if s == "" {
		return &Error{Detail: "Build metadata after '+' must not be empty, e.g. 1.4.0+3f9c2ab."}
	}
	for ident := range strings.SplitSeq(s, ".") {
		if ident == "" {
			return &Error{Detail: "Build metadata identifiers must not be empty (no '..' and no trailing dot)."}
		}
		for i := range len(ident) {
			c := ident[i]
			if !isBuildChar(c) {
				return &Error{Detail: "Build metadata may only contain letters, digits, '-' and '.' separators."}
			}
		}
	}
	return nil
}

func isBuildChar(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-'
}

func numErr(part string) *Error {
	return versionErr(RuleVersionNumber, part,
		"Version part '"+part+"' is invalid. Each of <release>.<major>.<minor> must be a whole number "+
			"from 0 to 2147483647 without leading zeros, signs or prefixes such as 'v'.")
}

func versionErr(rule, value, detail string) *Error {
	return &Error{Code: ProblemInvalidVersion, Rule: rule, Field: "version", Value: value, Detail: detail}
}

// String returns the canonical form, including build metadata.
func (v Version) String() string {
	var b strings.Builder
	b.Grow(24 + len(v.Build))
	b.WriteString(strconv.FormatUint(uint64(v.Release), 10))
	b.WriteByte('.')
	b.WriteString(strconv.FormatUint(uint64(v.Major), 10))
	b.WriteByte('.')
	b.WriteString(strconv.FormatUint(uint64(v.Minor), 10))
	if v.Channel != ChannelRelease {
		b.WriteByte('-')
		b.WriteString(v.Channel.String())
		if v.Counter > 0 {
			b.WriteByte('.')
			b.WriteString(strconv.FormatUint(uint64(v.Counter), 10))
		}
	}
	if v.Build != "" {
		b.WriteByte('+')
		b.WriteString(v.Build)
	}
	return b.String()
}

// Key returns the identity of v (build metadata dropped).
func (v Version) Key() VersionKey {
	return VersionKey{Release: v.Release, Major: v.Major, Minor: v.Minor, Channel: v.Channel, Counter: v.Counter}
}

// Compare orders versions: -1 if v < o, 0 if equal (ignoring build metadata), +1 if v > o.
func (v Version) Compare(o Version) int {
	switch {
	case v.Release != o.Release:
		return cmpU32(v.Release, o.Release)
	case v.Major != o.Major:
		return cmpU32(v.Major, o.Major)
	case v.Minor != o.Minor:
		return cmpU32(v.Minor, o.Minor)
	case v.Channel != o.Channel:
		return cmpU32(uint32(v.Channel), uint32(o.Channel))
	default:
		return cmpU32(v.Counter, o.Counter)
	}
}

func cmpU32(a, b uint32) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// String renders the key as a version without build metadata.
func (k VersionKey) String() string {
	return Version{Release: k.Release, Major: k.Major, Minor: k.Minor, Channel: k.Channel, Counter: k.Counter}.String()
}
