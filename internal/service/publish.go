package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strconv"
	"time"

	"publishermcp/internal/auth"
	"publishermcp/internal/domain"
)

// BlobErrors are the blob store's sentinel errors, mapped to problem documents by Upload. They
// are passed in through PublishDeps so the service does not import storage.
type BlobErrors struct {
	ChecksumMismatch error
	TooLarge         error
	TooShort         error
}

// PublishDeps are the collaborators of the publish service.
type PublishDeps struct {
	Projects ProjectStore
	Versions VersionStore // optional; used to suggest a free version on version-exists
	Uploads  UploadStore
	Blobs    BlobStore
	BlobErrs BlobErrors
	Limits   LimitResolver
	Notifier Notifier
	Now      func() time.Time
	// UploadTTL is the lifetime of an upload session (FR-056, default 1 h).
	UploadTTL time.Duration
	// MaxConcurrentUploads bounds parallel upload streams (default 4).
	MaxConcurrentUploads int
}

// Publish implements staged, atomic publishing (FR-050..FR-056).
type Publish struct {
	d   PublishDeps
	sem chan struct{}
}

// NewPublish creates the publish service.
func NewPublish(d PublishDeps) *Publish {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.UploadTTL <= 0 {
		d.UploadTTL = time.Hour
	}
	if d.MaxConcurrentUploads <= 0 {
		d.MaxConcurrentUploads = 4
	}
	if d.Notifier == nil {
		d.Notifier = NopNotifier{}
	}
	return &Publish{d: d, sem: make(chan struct{}, d.MaxConcurrentUploads)}
}

// PrepareFile is a declared file plus an optional local path used only to build the upload
// commands.
type PrepareFile struct {
	domain.DeclaredFile
	PathHint string
}

// PrepareResult tells the agent where and how to upload each file.
type PrepareResult struct {
	SessionID string
	ExpiresAt time.Time
	Uploads   []UploadLink
}

// Prepare opens an upload session for a project after validating the declared files against the
// effective size limit, so oversize files are rejected before any byte is sent.
func (s *Publish) Prepare(ctx context.Context, p Principal, project string, files []PrepareFile, baseURL string) (PrepareResult, error) {
	if err := p.RequireProjectWrite(project); err != nil {
		return PrepareResult{}, err
	}
	proj, err := s.activeProject(ctx, project)
	if err != nil {
		return PrepareResult{}, err
	}
	limit, err := s.d.Limits.MaxFileSize(ctx, proj.ID)
	if err != nil {
		return PrepareResult{}, err
	}
	declared := make([]domain.DeclaredFile, len(files))
	for i, f := range files {
		declared[i] = f.DeclaredFile
	}
	valid, err := domain.ValidateDeclaredFiles(declared, limit)
	if err != nil {
		return PrepareResult{}, err
	}

	id, err := randomID()
	if err != nil {
		return PrepareResult{}, err
	}
	token, hash, err := auth.NewToken(auth.KindUpload)
	if err != nil {
		return PrepareResult{}, err
	}
	now := s.d.Now().UTC()
	sess := domain.UploadSession{ID: id, ProjectID: proj.ID, Project: proj.Name, CreatedAt: now, ExpiresAt: now.Add(s.d.UploadTTL)}
	for _, f := range valid {
		sess.Files = append(sess.Files, domain.StagedFile{File: f})
	}
	if err := s.d.Uploads.CreateUploadSession(ctx, sess, hash); err != nil {
		return PrepareResult{}, err
	}

	res := PrepareResult{SessionID: id, ExpiresAt: sess.ExpiresAt, Uploads: make([]UploadLink, len(valid))}
	for i, f := range valid {
		link := uploadURL(baseURL, id, f.Name, token)
		path := files[i].PathHint
		if path == "" {
			path = f.Name
		}
		res.Uploads[i] = UploadLink{
			Name: f.Name, URL: link, Method: "PUT",
			Headers:  map[string]string{"Content-Length": strconv.FormatInt(f.Size, 10)},
			Commands: uploadCommands(path, link),
		}
	}
	return res, nil
}

// UploadResult describes a stored file.
type UploadResult struct {
	Name    string
	Size    int64
	SHA256  string
	Created bool // false if identical content was already stored (deduplicated)
}

// Upload streams one declared file into the blob store, verifying size and checksum while
// streaming. Re-uploading the same file is allowed until the session is committed.
func (s *Publish) Upload(ctx context.Context, sessionID, name, uploadToken string, body io.Reader) (UploadResult, error) {
	sess, hash, ok, err := s.d.Uploads.UploadSession(ctx, sessionID)
	if err != nil {
		return UploadResult{}, err
	}
	given := auth.HashToken(uploadToken)
	if !ok || subtle.ConstantTimeCompare(given[:], hash[:]) != 1 {
		// Same answer for unknown sessions and wrong tokens: session ids are not secrets, tokens are.
		return UploadResult{}, domain.Unauthorized("The upload link is invalid. Use the exact URL returned by publish_prepare.")
	}
	if err := checkOpen(sess, s.d.Now()); err != nil {
		return UploadResult{}, err
	}
	var file *domain.StagedFile
	for i := range sess.Files {
		if sess.Files[i].Name == name {
			file = &sess.Files[i]
			break
		}
	}
	if file == nil {
		return UploadResult{}, domain.NotFound("File " + name + " was not declared in this upload session.")
	}

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return UploadResult{}, ctx.Err()
	}
	created, err := s.d.Blobs.Put(ctx, body, file.Size, file.SHA256)
	switch {
	case err == nil:
	case errors.Is(err, s.d.BlobErrs.ChecksumMismatch):
		return UploadResult{}, &domain.Error{Code: domain.ProblemChecksumMismatch, Rule: domain.RuleFileSHA256, Field: "sha256",
			Value: file.SHA256Hex(), Detail: "The uploaded bytes of " + name + " do not match the declared sha256. " +
				"Re-compute it (Get-FileHash -Algorithm SHA256 / sha256sum) or re-upload the right file."}
	case errors.Is(err, s.d.BlobErrs.TooLarge):
		return UploadResult{}, &domain.Error{Code: domain.ProblemFileTooLarge, Rule: domain.RuleFileSize, Field: "size",
			Value: strconv.FormatInt(file.Size, 10), Detail: "The upload of " + name + " is larger than its declared size."}
	case errors.Is(err, s.d.BlobErrs.TooShort):
		return UploadResult{}, &domain.Error{Code: domain.ProblemInvalidFile, Rule: domain.RuleFileSize, Field: "size",
			Value: strconv.FormatInt(file.Size, 10), Detail: "The upload of " + name + " ended before its declared size was reached."}
	default:
		return UploadResult{}, err
	}
	if err := s.d.Uploads.MarkStagedUploaded(ctx, sessionID, name, file.SHA256, file.Size, s.d.Now().UTC()); err != nil {
		return UploadResult{}, err
	}
	// Identical content was already stored; blob GC may have reclaimed it before the reference above
	// committed (it deletes content under the write lock), so check it is still there.
	if !created && !s.d.Blobs.Exists(file.SHA256) {
		return UploadResult{}, reclaimed(name)
	}
	return UploadResult{Name: name, Size: file.Size, SHA256: file.SHA256Hex(), Created: created}, nil
}

// Commit publishes an upload session as a version, atomically (FR-051). The changelog has already
// been validated by the caller (domain.NewChangelog / ParseChangelog), the source by
// domain.NormalizeSource (zero = none recorded, FR-057).
func (s *Publish) Commit(ctx context.Context, p Principal, sessionID, version string, changelog domain.Changelog, source domain.Source) (domain.VersionRecord, error) {
	sess, err := s.sessionFor(ctx, p, sessionID)
	if err != nil {
		return domain.VersionRecord{}, err
	}
	v, err := domain.CheckVersion(version)
	if err != nil {
		return domain.VersionRecord{}, err
	}
	rendered, err := changelog.Render()
	if err != nil {
		return domain.VersionRecord{}, err
	}
	for _, f := range sess.Files {
		if f.Uploaded && !s.d.Blobs.Exists(f.SHA256) {
			return domain.VersionRecord{}, reclaimed(f.Name)
		}
	}
	rec, _, err := s.d.Uploads.CommitPublish(ctx, domain.PublishCommit{
		SessionID: sess.ID, Version: v, Changelog: changelog, Rendered: rendered, Source: source,
		PublishedBy: p.Actor(), Now: s.d.Now().UTC(), Event: publishedEventData,
	})
	if err != nil {
		var de *domain.Error
		if errors.As(err, &de) && de.Code == domain.ProblemVersionExists && s.d.Versions != nil {
			if de.Suggestion = suggestFree(ctx, s.d.Versions, sess.ProjectID, v); de.Suggestion != "" {
				de.Detail += " The next free version is " + de.Suggestion + "."
			}
		}
		return domain.VersionRecord{}, err
	}
	s.d.Notifier.Notify()
	return rec, nil
}

// Abort discards an open upload session.
func (s *Publish) Abort(ctx context.Context, p Principal, sessionID string) error {
	if _, err := s.sessionFor(ctx, p, sessionID); err != nil {
		return err
	}
	return s.d.Uploads.AbortUploadSession(ctx, sessionID, s.d.Now().UTC())
}

// sessionFor loads a session and checks the principal may write to its project. A session of
// another project is reported as not found, so tokens cannot probe other projects' sessions.
func (s *Publish) sessionFor(ctx context.Context, p Principal, sessionID string) (domain.UploadSession, error) {
	if p.Kind == Anonymous {
		return domain.UploadSession{}, p.RequireProjectWrite("")
	}
	sess, _, ok, err := s.d.Uploads.UploadSession(ctx, sessionID)
	if err != nil {
		return sess, err
	}
	if !ok || !p.CanWriteProject(sess.Project) {
		return sess, domain.NotFound("Upload session " + sessionID + " does not exist for this project.")
	}
	return sess, nil
}

func (s *Publish) activeProject(ctx context.Context, name string) (domain.Project, error) {
	return lookupActiveProject(ctx, s.d.Projects, name)
}

// suggestFree returns the first unused version after v in its line (a few steps at most).
func suggestFree(ctx context.Context, versions VersionStore, projectID int64, v domain.Version) string {
	n := v
	for range 20 {
		n = domain.NextVersion(n)
		if _, exists, err := versions.GetVersion(ctx, projectID, n.Key()); err != nil {
			return ""
		} else if !exists {
			return n.String()
		}
	}
	return ""
}

func checkOpen(sess domain.UploadSession, now time.Time) error {
	switch {
	case sess.State == domain.SessionExpired || sess.State == domain.SessionOpen && !now.Before(sess.ExpiresAt):
		return domain.Conflict(domain.ProblemUploadExpired, "This upload session has expired. Call publish_prepare again.")
	case sess.State != domain.SessionOpen:
		return domain.Conflict(domain.ProblemConflict, "This upload session is already "+sess.State+".")
	}
	return nil
}

func randomID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// CanonicalVersion is the version without build metadata, used in URLs.
func CanonicalVersion(v domain.Version) string {
	v.Build = ""
	return v.String()
}

// VersionPath is the API path of a version.
func VersionPath(project string, v domain.Version) string {
	return "/api/v1/projects/" + url.PathEscape(project) + "/versions/" + url.PathEscape(CanonicalVersion(v))
}

// WebPath is the website (hash route) path of a version.
func WebPath(project string, v domain.Version) string {
	return "/#/projects/" + url.PathEscape(project) + "/versions/" + url.PathEscape(CanonicalVersion(v))
}

// publishedEventData builds the immutable version.published snapshot (contracts/events.md).
func publishedEventData(rec domain.VersionRecord) ([]byte, error) {
	type file struct {
		Name         string `json:"name"`
		Role         string `json:"role"`
		Size         int64  `json:"size"`
		SHA256       string `json:"sha256"`
		ContentType  string `json:"content_type"`
		DownloadPath string `json:"download_path"`
	}
	files := make([]file, len(rec.Files))
	base := VersionPath(rec.Project, rec.Version)
	for i, f := range rec.Files {
		files[i] = file{Name: f.Name, Role: string(f.Role), Size: f.Size, SHA256: f.SHA256Hex(),
			ContentType: f.ContentType, DownloadPath: base + "/files/" + url.PathEscape(f.Name)}
	}
	type source struct {
		Commit string `json:"commit"`
		Dirty  bool   `json:"dirty"`
	}
	var src *source
	if !rec.Source.IsZero() {
		src = &source{rec.Source.Commit, rec.Source.Dirty}
	}
	return json.Marshal(struct {
		Version           string           `json:"version"`
		Channel           string           `json:"channel"`
		PublishedBy       string           `json:"published_by"`
		Files             []file           `json:"files"`
		Changelog         domain.Changelog `json:"changelog"`
		ChangelogMarkdown string           `json:"changelog_markdown"`
		ChangelogText     string           `json:"changelog_text"`
		Source            *source          `json:"source,omitempty"`
		WebPath           string           `json:"web_path"`
	}{rec.Version.String(), rec.Version.Channel.String(), rec.PublishedBy, files, rec.Changelog,
		rec.Rendered.Markdown, rec.Rendered.Text, src, WebPath(rec.Project, rec.Version)})
}

// reclaimed reports content that blob GC removed concurrently with its upload (rare race).
func reclaimed(name string) error {
	return domain.Conflict(domain.ProblemConflict, "The stored content of "+name+" was reclaimed while it was being "+
		"uploaded. Upload "+name+" again (same command), then commit.")
}
