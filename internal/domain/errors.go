package domain

// Problem codes. They are the stable, machine-readable error identifiers shared by the REST API
// (RFC 9457 "type" suffix) and MCP tool errors. See specs/001-artifact-publisher/contracts/rest-api.md.
const (
	ProblemInvalidVersion     = "invalid-version"
	ProblemVersionExists      = "version-exists"
	ProblemInvalidChangelog   = "invalid-changelog"
	ProblemInvalidFile        = "invalid-file"
	ProblemChecksumMismatch   = "checksum-mismatch"
	ProblemFileTooLarge       = "file-too-large"
	ProblemTooManyFiles       = "too-many-files"
	ProblemPrimaryFileCount   = "primary-file-count"
	ProblemProjectExists      = "project-exists"
	ProblemInvalidProjectName = "invalid-project-name"
	ProblemInvalidInput       = "invalid-input"
	ProblemStaleRevision      = "stale-revision"
	ProblemNotFound           = "not-found"
	ProblemUnauthorized       = "unauthorized"
	ProblemForbidden          = "forbidden"
	ProblemUploadExpired      = "upload-expired"
	ProblemConflict           = "conflict"
	ProblemPayloadTooLarge    = "payload-too-large"
	ProblemRateLimited        = "rate-limited"
	ProblemInternal           = "internal"
)

// Rule identifiers name the exact rule a value violated, so agents can look it up in the rules
// documents and fix their input (constitution Principle V).
const (
	RuleVersionFormat  = "version.format"
	RuleVersionNumber  = "version.number"
	RuleVersionChannel = "version.channel"
	RuleVersionCounter = "version.counter"
	RuleVersionBuild   = "version.build"
	RuleVersionLength  = "version.length"
	RuleVersionUnique  = "version.unique"

	RuleProjectName        = "project.name"
	RuleProjectDisplayName = "project.display_name"
	RuleProjectDescription = "project.description"
	RuleFileName           = "file.name"
)

// Error is the domain error type. Every validation failure carries the violated rule, the field,
// the offending value and, where one can be derived, a suggested correction.
type Error struct {
	Code       string // problem code, e.g. ProblemInvalidVersion
	Rule       string // violated rule, e.g. RuleVersionChannel
	Field      string // input field name, e.g. "version"
	Value      string // offending value as submitted
	Suggestion string // likely intended value; empty if none
	Detail     string // human- and model-readable explanation
}

func (e *Error) Error() string {
	if e.Detail != "" {
		return e.Detail
	}
	return e.Code
}

// Invalid builds a validation error.
func Invalid(code, rule, field, value, detail string) *Error {
	return &Error{Code: code, Rule: rule, Field: field, Value: value, Detail: detail}
}

// NotFound builds a not-found error for the given resource description.
func NotFound(detail string) *Error {
	return &Error{Code: ProblemNotFound, Detail: detail}
}

// Unauthorized builds an authentication error.
func Unauthorized(detail string) *Error {
	return &Error{Code: ProblemUnauthorized, Detail: detail}
}

// Forbidden builds an authorization error.
func Forbidden(detail string) *Error {
	return &Error{Code: ProblemForbidden, Detail: detail}
}

// Conflict builds a conflict error with the given problem code.
func Conflict(code, detail string) *Error {
	return &Error{Code: code, Detail: detail}
}
