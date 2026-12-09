package sweeper

import (
	"context"
	"log/slog"
	"time"
)

// OrphanStore finds and removes stored content that has no blob row.
type OrphanStore interface {
	UnknownBlobs(ctx context.Context, sums [][32]byte) ([][32]byte, error)
	RemoveOrphanBlobs(ctx context.Context, sums [][32]byte, remove func([32]byte) error) (int, error)
}

// BlobWalker lists stored content and deletes it.
type BlobWalker interface {
	Walk(fn func(sum [32]byte, modTime time.Time) error) error
	Delete(sum [32]byte) error
}

// Orphan sweep settings. The sweep walks the whole store, so it runs rarely: at start (after a
// crash is when orphans appear) and every few hours.
const (
	OrphansInterval = 6 * time.Hour
	orphanBatch     = 500
)

// OrphansJob removes stored content that no blob row records (left by a crash between storing and
// recording content). Files younger than the blob grace period may belong to an upload in progress
// and are left alone.
func OrphansJob(store OrphanStore, blobs BlobWalker, now func() time.Time, log *slog.Logger) Job {
	if now == nil {
		now = time.Now
	}
	return Job{Name: "blob-orphans", Interval: OrphansInterval, Run: func(ctx context.Context) error {
		cutoff := now().Add(-blobGrace)
		batch := make([][32]byte, 0, orphanBatch)
		removed := 0
		flush := func() error {
			unknown, err := store.UnknownBlobs(ctx, batch)
			batch = batch[:0]
			if err != nil || len(unknown) == 0 {
				return err
			}
			n, err := store.RemoveOrphanBlobs(ctx, unknown, blobs.Delete)
			removed += n
			return err
		}
		err := blobs.Walk(func(sum [32]byte, mod time.Time) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !mod.Before(cutoff) {
				return nil
			}
			batch = append(batch, sum)
			if len(batch) == orphanBatch {
				return flush()
			}
			return nil
		})
		if err == nil {
			err = flush()
		}
		if removed > 0 {
			log.InfoContext(ctx, "orphaned blob content removed", "count", removed)
		}
		return err
	}}
}
