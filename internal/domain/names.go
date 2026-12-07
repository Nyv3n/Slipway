package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxProjectNameLen = 63
	maxDisplayNameLen = 100
	maxDescriptionLen = 1000
	maxFileNameLen    = 255
)

// ValidateProjectName checks ^[a-z0-9][a-z0-9._-]{0,62}$. Project names are immutable identities
// used in URLs.
func ValidateProjectName(s string) error {
	ok := len(s) >= 1 && len(s) <= maxProjectNameLen && isLowerAlnum(s[0])
	for i := 1; ok && i < len(s); i++ {
		c := s[i]
		ok = isLowerAlnum(c) || c == '.' || c == '_' || c == '-'
	}
	if !ok {
		return Invalid(ProblemInvalidProjectName, RuleProjectName, "name", s,
			"Project name must be 1-63 characters of lowercase letters, digits, '.', '_' or '-', "+
				"starting with a letter or digit, e.g. my-plugin.")
	}
	return nil
}

// ValidateDisplayName checks a human display name: 1-100 characters, not blank, no control characters.
func ValidateDisplayName(s string) error {
	n := utf8.RuneCountInString(s)
	if !utf8.ValidString(s) || strings.TrimSpace(s) == "" || n > maxDisplayNameLen || hasControl(s, false) {
		return Invalid(ProblemInvalidInput, RuleProjectDisplayName, "display_name", s,
			"Display name must be 1-100 characters, not blank, without control characters.")
	}
	return nil
}

// ValidateDescription checks a free-text description: at most 1000 characters; newlines and tabs allowed.
func ValidateDescription(s string) error {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxDescriptionLen || hasControl(s, true) {
		return Invalid(ProblemInvalidInput, RuleProjectDescription, "description", s,
			"Description must be at most 1000 characters without control characters (newlines and tabs are allowed).")
	}
	return nil
}

// ValidateFileName checks an artifact file name. File names are for display and download only;
// they never influence storage paths.
func ValidateFileName(s string) error {
	n := utf8.RuneCountInString(s)
	bad := !utf8.ValidString(s) || n < 1 || n > maxFileNameLen || s == "." || s == ".." ||
		strings.ContainsAny(s, `/\`) || hasControl(s, false)
	if bad {
		return Invalid(ProblemInvalidFile, RuleFileName, "name", s,
			"File name must be 1-255 characters without '/', '\\' or control characters, and must not be '.' or '..'.")
	}
	return nil
}

func isLowerAlnum(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }

func hasControl(s string, allowWhitespace bool) bool {
	for _, r := range s {
		if allowWhitespace && (r == '\n' || r == '\t' || r == '\r') {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
