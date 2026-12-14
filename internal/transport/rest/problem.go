package rest

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/Nyv3n/webmcp-kit/httpx"

	"slipway/internal/domain"
)

// Problem is an RFC 9457 problem document extended with the rule/value/suggestion fields that let
// agents correct their input: the kit's problem shape, plus docs naming the rules document of a
// rule (the kit's httpx.Error has no docs field, so Slipway writes its own domain errors).
type Problem struct {
	Type       string `json:"type"`
	Title      string `json:"title"`
	Status     int    `json:"status"`
	Detail     string `json:"detail,omitempty"`
	Field      string `json:"field,omitempty"`
	Rule       string `json:"rule,omitempty"`
	Value      string `json:"value,omitempty"`
	Suggestion string `json:"suggestion,omitempty"`
	Docs       string `json:"docs,omitempty"`
	RequestID  string `json:"request_id,omitempty"`
}

type problemInfo struct {
	status int
	title  string
}

var problems = map[string]problemInfo{
	domain.ProblemInvalidVersion:     {http.StatusUnprocessableEntity, "Invalid version"},
	domain.ProblemVersionExists:      {http.StatusConflict, "Version already exists"},
	domain.ProblemInvalidChangelog:   {http.StatusUnprocessableEntity, "Invalid changelog"},
	domain.ProblemInvalidFile:        {http.StatusUnprocessableEntity, "Invalid file"},
	domain.ProblemChecksumMismatch:   {http.StatusBadRequest, "Checksum mismatch"},
	domain.ProblemFileTooLarge:       {http.StatusRequestEntityTooLarge, "File too large"},
	domain.ProblemTooManyFiles:       {http.StatusUnprocessableEntity, "Too many files"},
	domain.ProblemPrimaryFileCount:   {http.StatusUnprocessableEntity, "Exactly one primary file required"},
	domain.ProblemProjectExists:      {http.StatusConflict, "Project already exists"},
	domain.ProblemInvalidProjectName: {http.StatusUnprocessableEntity, "Invalid project name"},
	domain.ProblemInvalidInput:       {http.StatusUnprocessableEntity, "Invalid input"},
	domain.ProblemStaleRevision:      {http.StatusConflict, "Stale revision"},
	domain.ProblemNotFound:           {http.StatusNotFound, "Not found"},
	domain.ProblemUnauthorized:       {http.StatusUnauthorized, "Unauthorized"},
	domain.ProblemForbidden:          {http.StatusForbidden, "Forbidden"},
	domain.ProblemUploadExpired:      {http.StatusGone, "Upload session expired"},
	domain.ProblemConflict:           {http.StatusConflict, "Conflict"},
	domain.ProblemPayloadTooLarge:    {http.StatusRequestEntityTooLarge, "Payload too large"},
	domain.ProblemRateLimited:        {http.StatusTooManyRequests, "Too many requests"},
	domain.ProblemInternal:           {http.StatusInternalServerError, "Internal error"},
}

// ProblemFor converts an error into a problem document whose type is <public URL>/problems/<code>,
// as the kit's own answers. Non-domain errors become a bare 500 (type, title, status) so internals
// never leak to clients.
func ProblemFor(base string, err error) Problem {
	var de *domain.Error
	if !errors.As(err, &de) {
		de = &domain.Error{Code: domain.ProblemInternal}
	}
	info, ok := problems[de.Code]
	if !ok {
		de, info = &domain.Error{Code: domain.ProblemInternal}, problems[domain.ProblemInternal]
	}
	p := Problem{Type: strings.TrimSuffix(base, "/") + "/problems/" + de.Code, Title: info.title, Status: info.status}
	if p.Status >= 500 {
		return p
	}
	p.Detail, p.Field, p.Rule, p.Value, p.Suggestion, p.Docs = de.Detail, de.Field, de.Rule, de.Value, de.Suggestion, docsFor(de.Rule)
	return p
}

func docsFor(rule string) string {
	switch {
	case strings.HasPrefix(rule, "version."):
		return "/api/v1/rules/versioning"
	case strings.HasPrefix(rule, "changelog."):
		return "/api/v1/rules/changelog-format"
	}
	return ""
}

// WriteProblem writes err as application/problem+json with the kit's request id and logs server-side
// failures.
func WriteProblem(w http.ResponseWriter, r *http.Request, log *slog.Logger, base string, err error) {
	p := ProblemFor(base, err)
	p.RequestID = httpx.RequestID(r.Context())
	if p.Status >= 500 {
		log.ErrorContext(r.Context(), "request failed", "error", err, "request_id", p.RequestID)
	}
	if p.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="slipway"`)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
