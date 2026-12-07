package service

import (
	"net/url"
	"strings"
)

// BaseURL returns the base for links handed to the local agent: the configured
// PUBLISHER_LOCAL_BASE_URL if set, otherwise the scheme and Host the caller used to reach the
// service (already checked against the Host allow-list by the transport). This keeps links correct
// when the container port is published on another host port, and never leaks the container's
// internal listen address.
func BaseURL(configured, scheme, host string) string {
	if configured != "" {
		return strings.TrimRight(configured, "/")
	}
	if scheme == "" {
		scheme = "http"
	}
	return scheme + "://" + host
}

// UploadCommands are ready-to-run upload commands for one file.
type UploadCommands struct {
	Curl       string
	PowerShell string
}

// UploadLink tells the agent how to upload one declared file.
type UploadLink struct {
	Name     string
	URL      string
	Method   string
	Headers  map[string]string
	Commands UploadCommands
}

func uploadURL(base, sessionID, name, token string) string {
	return base + "/api/v1/uploads/" + url.PathEscape(sessionID) + "/files/" + url.PathEscape(name) +
		"?t=" + url.QueryEscape(token)
}

// uploadCommands builds the commands for a local file path. Both commands quote with single quotes
// so no shell expands `$`, backticks or `%` inside paths: the curl command for POSIX shells and
// PowerShell (curl.exe on Windows), the PowerShell command escaping a quote by doubling it.
// -UseBasicParsing keeps Windows PowerShell 5.1 from depending on the IE engine.
func uploadCommands(path, link string) UploadCommands {
	return UploadCommands{
		Curl: "curl.exe --fail --silent --show-error -X PUT --data-binary " + posixQuote("@"+path) + " " + posixQuote(link),
		PowerShell: "Invoke-WebRequest -UseBasicParsing -Method Put -InFile " + psQuote(path) + " -Uri " + psQuote(link) +
			" | Out-Null",
	}
}

func posixQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// RedactUploadToken removes the upload token from a URL or log line.
func RedactUploadToken(s string) string {
	i := strings.Index(s, "t=pmu_")
	if i < 0 {
		return s
	}
	end := strings.IndexAny(s[i:], "& \"'")
	if end < 0 {
		return s[:i] + "t=[redacted]"
	}
	return s[:i] + "t=[redacted]" + s[i+end:]
}
