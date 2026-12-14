package service

import (
	"context"
	"io"
	"os"
	"time"

	"slipway/internal/domain"
)

// ProjectStore persists projects (implemented by storage/sqlite).
type ProjectStore interface {
	CreateProject(ctx context.Context, p domain.Project, creator int64, audit domain.AuditEntry) (domain.Project, error)
	ProjectByName(ctx context.Context, name string) (domain.Project, bool, error)
	ListProjectsPage(ctx context.Context, scope domain.ReadScope, f domain.ProjectFilter) ([]domain.ProjectListItem, error)
	Pin(ctx context.Context, account, project int64, scope domain.ReadScope, now int64) error
	Unpin(ctx context.Context, account, project int64) error
	ProjectSummary(ctx context.Context, p domain.Project) (domain.ProjectSummary, error)
}

// VersionStore reads published versions.
type VersionStore interface {
	ListVersions(ctx context.Context, projectID int64, f domain.VersionFilter) ([]domain.VersionRecord, error)
	GetVersion(ctx context.Context, projectID int64, key domain.VersionKey) (domain.VersionRecord, bool, error)
}

// UploadStore persists upload sessions and performs the atomic publish commit.
type UploadStore interface {
	CreateUploadSession(ctx context.Context, s domain.UploadSession, tokenHash [32]byte) error
	UploadSession(ctx context.Context, id string) (domain.UploadSession, [32]byte, bool, error)
	MarkStagedUploaded(ctx context.Context, sessionID, name string, sum [32]byte, size int64, now time.Time) error
	AbortUploadSession(ctx context.Context, id string, now time.Time) error
	CommitPublish(ctx context.Context, c domain.PublishCommit) (domain.VersionRecord, domain.Event, error)
}

// BlobStore stores file contents by SHA-256 (implemented by storage/blob).
type BlobStore interface {
	Put(ctx context.Context, r io.Reader, size int64, want [32]byte) (created bool, err error)
	Open(sum [32]byte) (*os.File, error)
	// Exists reports whether content is stored (blob GC may reclaim unreferenced content).
	Exists(sum [32]byte) bool
}

// LimitResolver returns the effective maximum file size for a project. The first implementation
// returns the global setting; per-project overrides plug in here without changing services.
type LimitResolver interface {
	MaxFileSize(ctx context.Context, projectID int64) (int64, error)
}

// StaticLimit is a LimitResolver with one global value.
type StaticLimit int64

// MaxFileSize implements LimitResolver.
func (l StaticLimit) MaxFileSize(context.Context, int64) (int64, error) { return int64(l), nil }

// Notifier is told that new events were committed, so dispatchers can wake up. It must not block.
type Notifier interface {
	Notify()
}

// NopNotifier is a Notifier that does nothing (until the event dispatcher exists).
type NopNotifier struct{}

// Notify implements Notifier.
func (NopNotifier) Notify() {}
