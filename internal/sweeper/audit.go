package sweeper

import (
	"context"
	"log/slog"
	"time"
)

// AuditStore deletes old audit entries.
type AuditStore interface {
	DeleteBefore(ctx context.Context, t time.Time) (int64, error)
}

// AuditInterval is how often old audit entries are removed.
const AuditInterval = 6 * time.Hour

// AuditJob deletes audit entries older than retentionDays (SLIPWAY_AUDIT_RETENTION_DAYS).
func AuditJob(store AuditStore, retentionDays int, now func() time.Time, log *slog.Logger) Job {
	if now == nil {
		now = time.Now
	}
	keep := time.Duration(retentionDays) * 24 * time.Hour
	return Job{Name: "audit", Interval: AuditInterval, Run: func(ctx context.Context) error {
		n, err := store.DeleteBefore(ctx, now().Add(-keep))
		if err == nil && n > 0 {
			log.InfoContext(ctx, "old audit entries removed", "count", n)
		}
		return err
	}}
}
