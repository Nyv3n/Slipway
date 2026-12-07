package sweeper

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// UploadStore expires staged upload sessions.
type UploadStore interface {
	ExpireUploadSessions(ctx context.Context, now time.Time, retain time.Duration) (expired, deleted int64, err error)
}

// TempCleaner removes orphaned temp files of interrupted uploads.
type TempCleaner interface {
	CleanTemp(cutoff time.Time) (int, error)
}

// Upload expiry settings.
const (
	UploadsInterval = time.Minute
	// finishedSessionRetention keeps aborted/expired/committed sessions briefly for diagnostics;
	// deleting them releases their staged blob references for garbage collection.
	finishedSessionRetention = 24 * time.Hour
	// tempFileMaxAge is well above the per-upload read deadline (1 h).
	tempFileMaxAge = 3 * time.Hour
)

// UploadsJob expires abandoned upload sessions (FR-056) and removes orphaned temp files.
func UploadsJob(store UploadStore, temp TempCleaner, now func() time.Time, log *slog.Logger) Job {
	if now == nil {
		now = time.Now
	}
	return Job{Name: "uploads", Interval: UploadsInterval, Run: func(ctx context.Context) error {
		t := now()
		expired, deleted, err := store.ExpireUploadSessions(ctx, t, finishedSessionRetention)
		removed, tmpErr := temp.CleanTemp(t.Add(-tempFileMaxAge))
		if expired+deleted > 0 || removed > 0 {
			log.InfoContext(ctx, "upload cleanup", "expired_sessions", expired, "deleted_sessions", deleted, "temp_files_removed", removed)
		}
		return errors.Join(err, tmpErr)
	}}
}
