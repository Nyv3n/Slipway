package domain

import (
	"encoding/hex"
	"errors"
	"mime"
	"path"
	"strconv"
	"strings"
	"time"
)

// Rule identifiers for files and publishing.
const (
	RuleFileRole        = "file.role"
	RuleFileSize        = "file.size"
	RuleFileSHA256      = "file.sha256"
	RuleFileContentType = "file.content_type"
	RuleFileCount       = "file.count"
	RuleFilePrimary     = "file.primary"
	RuleFileUnique      = "file.unique"
)

// MaxFilesPerVersion bounds the files of one version (FR-052).
const MaxFilesPerVersion = 20

// Project states.
const (
	ProjectActive  = "active"
	ProjectTrashed = "trashed"
)

// Project is a registered project.
type Project struct {
	ID          int64 // internal; never exposed in the public API
	Name        string
	DisplayName string
	Description string
	TokenHint   string
	Visibility  Visibility
	State       string
	TrashedAt   time.Time
	PurgeAt     time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// FileRole is the role of a file within a version.
type FileRole string

// File roles. Exactly one file per version is primary.
const (
	RolePrimary FileRole = "primary"
	RoleSources FileRole = "sources"
	RoleJavadoc FileRole = "javadoc"
	RoleOther   FileRole = "other"
)

// ParseFileRole validates a role name.
func ParseFileRole(s string) (FileRole, bool) {
	switch r := FileRole(s); r {
	case RolePrimary, RoleSources, RoleJavadoc, RoleOther:
		return r, true
	}
	return "", false
}

// File is a file of a published version (or a declared file of an upload session).
type File struct {
	Name        string
	Role        FileRole
	Size        int64
	SHA256      [32]byte
	ContentType string
}

// SHA256Hex returns the checksum as lowercase hex.
func (f File) SHA256Hex() string { return hex.EncodeToString(f.SHA256[:]) }

// Version states.
const (
	VersionPublished = "published"
	VersionYanked    = "yanked"
	VersionTrashed   = "trashed"
)

// VersionRecord is a published version with its changelog and files.
type VersionRecord struct {
	ID          int64 // internal
	ProjectID   int64 // internal
	Project     string
	Version     Version
	State       string
	PublishedAt time.Time
	PublishedBy string
	TrashedAt   time.Time
	PurgeAt     time.Time
	Changelog   Changelog
	Rendered    Rendered
	Source      Source // zero when none was recorded
	Files       []File // in display order; nil in list results
}

// Primary returns the primary file.
func (v VersionRecord) Primary() (File, bool) {
	for _, f := range v.Files {
		if f.Role == RolePrimary {
			return f, true
		}
	}
	return File{}, false
}

// VersionRef is a short reference to a version, used in project overviews.
type VersionRef struct {
	Version     Version
	PublishedAt time.Time
}

// ProjectSummary is a project with its latest release and latest version per pre-release channel
// (yanked and trashed versions excluded).
type ProjectSummary struct {
	Project
	LatestRelease *VersionRef
	LatestPre     map[Channel]VersionRef // latest per pre-release channel (alpha, beta, rc) that has one
}

// Upload session states.
const (
	SessionOpen      = "open"
	SessionCommitted = "committed"
	SessionAborted   = "aborted"
	SessionExpired   = "expired"
)

// UploadSession is a staging area for the files of one publish.
type UploadSession struct {
	ID        string
	ProjectID int64
	Project   string
	State     string
	CreatedAt time.Time
	ExpiresAt time.Time
	Files     []StagedFile // in declaration order
}

// StagedFile is a declared file and whether its bytes have arrived and been verified.
type StagedFile struct {
	File
	Uploaded bool
}

// Event is an outbox event (contracts/events.md). Payload is the envelope's "data" JSON.
type Event struct {
	Position       int64
	ID             string // UUIDv7
	Type           string
	Project        string
	ProjectDisplay string // current display name; set when read, not stored with the event
	Version        string // empty for project events
	OccurredAt     time.Time
	Payload        []byte
}

// Event types.
const (
	EventVersionPublished = "version.published"
)

// VersionFilter selects versions for listing.
type VersionFilter struct {
	Channels       []Channel // empty = all
	IncludeYanked  bool
	IncludeTrashed bool
	After          *VersionKey // keyset cursor: versions strictly older than this key
	Limit          int
}

// PublishCommit is the input of the atomic publish commit.
type PublishCommit struct {
	SessionID   string
	Version     Version
	Changelog   Changelog
	Rendered    Rendered
	Source      Source
	PublishedBy string
	Now         time.Time
	// Event builds the version.published payload from the committed record (contracts/events.md).
	Event func(VersionRecord) ([]byte, error)
}

// DeclaredFile is one file an agent intends to upload.
type DeclaredFile struct {
	Name        string
	Role        string
	Size        int64
	SHA256      string // lowercase or uppercase hex
	ContentType string // optional
}

// ValidateDeclaredFiles checks a publish's file list: 1–20 files, valid unique names, known roles,
// exactly one primary, sizes within 0..maxSize, 64-hex checksums, valid content types. It returns
// the normalized files (content type defaulted from the extension, checksum decoded).
func ValidateDeclaredFiles(in []DeclaredFile, maxSize int64) ([]File, error) {
	if len(in) == 0 || len(in) > MaxFilesPerVersion {
		return nil, Invalid(ProblemTooManyFiles, RuleFileCount, "files", "",
			"A version needs 1-20 files; got "+strconv.Itoa(len(in))+".")
	}
	out := make([]File, len(in))
	seen := make(map[string]bool, len(in))
	primaries := 0
	for i, d := range in {
		field := "files[" + strconv.Itoa(i) + "]"
		if err := ValidateFileName(d.Name); err != nil {
			if de := (*Error)(nil); errors.As(err, &de) {
				de.Field = field + ".name"
			}
			return nil, err
		}
		key := strings.ToLower(d.Name)
		if seen[key] {
			return nil, Invalid(ProblemInvalidFile, RuleFileUnique, field+".name", d.Name,
				"File names must be unique within a version (case-insensitive).")
		}
		seen[key] = true
		role, ok := ParseFileRole(d.Role)
		if !ok {
			return nil, Invalid(ProblemInvalidFile, RuleFileRole, field+".role", d.Role,
				"File role must be one of primary, sources, javadoc, other.")
		}
		if role == RolePrimary {
			primaries++
		}
		if d.Size < 0 {
			return nil, Invalid(ProblemInvalidFile, RuleFileSize, field+".size", strconv.FormatInt(d.Size, 10),
				"File size must be the exact byte count (>= 0).")
		}
		if d.Size > maxSize {
			return nil, Invalid(ProblemFileTooLarge, RuleFileSize, field+".size", strconv.FormatInt(d.Size, 10),
				"File "+d.Name+" is "+strconv.FormatInt(d.Size, 10)+" bytes; the limit is "+strconv.FormatInt(maxSize, 10)+" bytes.")
		}
		var sum [32]byte
		if len(d.SHA256) != 64 {
			return nil, Invalid(ProblemInvalidFile, RuleFileSHA256, field+".sha256", d.SHA256,
				"sha256 must be the 64-character hex SHA-256 of the file (Get-FileHash -Algorithm SHA256 / sha256sum).")
		}
		if _, err := hex.Decode(sum[:], []byte(d.SHA256)); err != nil {
			return nil, Invalid(ProblemInvalidFile, RuleFileSHA256, field+".sha256", d.SHA256,
				"sha256 must be the 64-character hex SHA-256 of the file (Get-FileHash -Algorithm SHA256 / sha256sum).")
		}
		ct, err := normalizeContentType(d.ContentType, d.Name)
		if err != nil {
			return nil, Invalid(ProblemInvalidFile, RuleFileContentType, field+".content_type", d.ContentType,
				"content_type must be a valid MIME type such as application/java-archive, or omitted.")
		}
		out[i] = File{Name: d.Name, Role: role, Size: d.Size, SHA256: sum, ContentType: ct}
	}
	if primaries != 1 {
		return nil, Invalid(ProblemPrimaryFileCount, RuleFilePrimary, "files", strconv.Itoa(primaries),
			"Exactly one file must have role \"primary\" (the main artifact, e.g. the jar); got "+strconv.Itoa(primaries)+".")
	}
	return out, nil
}

var contentTypeByExt = map[string]string{
	".jar":  "application/java-archive",
	".zip":  "application/zip",
	".gz":   "application/gzip",
	".tgz":  "application/gzip",
	".json": "application/json",
	".txt":  "text/plain; charset=utf-8",
	".md":   "text/markdown; charset=utf-8",
	".pom":  "application/xml",
	".xml":  "application/xml",
	".exe":  "application/vnd.microsoft.portable-executable",
}

func normalizeContentType(ct, name string) (string, error) {
	if ct == "" {
		if t, ok := contentTypeByExt[strings.ToLower(path.Ext(name))]; ok {
			return t, nil
		}
		return "application/octet-stream", nil
	}
	if len(ct) > 255 {
		return "", errInvalidContentType
	}
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil || !strings.Contains(mt, "/") {
		return "", errInvalidContentType
	}
	return mime.FormatMediaType(mt, params), nil
}

var errInvalidContentType = &Error{Code: ProblemInvalidFile}
