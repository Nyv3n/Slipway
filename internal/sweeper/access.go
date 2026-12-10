package sweeper

import (
	"context"
	"log/slog"
	"time"
)

// AccessStore removes expired sessions and pending invitations.
type AccessStore interface {
	DeleteExpiredAccess(ctx context.Context, now time.Time) (int64, error)
}

// AccessInterval is how often expired sessions and invitations are removed.
const AccessInterval = 15 * time.Minute

// AccessJob deletes expired sessions (FR-104) and pending invitations (FR-106). Expired rows are
// already ignored on every read; this only keeps the tables small.
func AccessJob(store AccessStore, now func() time.Time, log *slog.Logger) Job {
	if now == nil {
		now = time.Now
	}
	return Job{Name: "access", Interval: AccessInterval, Run: func(ctx context.Context) error {
		n, err := store.DeleteExpiredAccess(ctx, now())
		if err == nil && n > 0 {
			log.InfoContext(ctx, "expired sessions and invitations removed", "count", n)
		}
		return err
	}}
}
