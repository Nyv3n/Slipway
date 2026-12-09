package sweeper

import (
	"context"
	"log/slog"
	"time"
)

// TrashStore purges trashed items whose trash period has ended.
type TrashStore interface {
	PurgeExpired(ctx context.Context, now time.Time, limit int) (versions, projects int, err error)
}

// Trash purge settings.
const (
	TrashInterval   = 5 * time.Minute
	trashPurgeBatch = 200 // per transaction; the job loops until nothing is due
)

// TrashJob permanently removes trashed versions and projects at their purge time (FR-084, FR-009a);
// a purged project releases its name.
func TrashJob(store TrashStore, notify func(), now func() time.Time, log *slog.Logger) Job {
	if now == nil {
		now = time.Now
	}
	return Job{Name: "trash", Interval: TrashInterval, Run: func(ctx context.Context) error {
		t := now()
		var totalV, totalP int
		for ctx.Err() == nil {
			v, p, err := store.PurgeExpired(ctx, t, trashPurgeBatch)
			totalV, totalP = totalV+v, totalP+p
			if err != nil {
				return err
			}
			if v+p < trashPurgeBatch {
				break
			}
		}
		if totalV+totalP > 0 {
			log.InfoContext(ctx, "trash purged", "versions", totalV, "projects", totalP)
			if notify != nil {
				notify()
			}
		}
		return nil
	}}
}
