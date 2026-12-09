package sweeper

import (
	"context"
	"log/slog"
	"time"
)

// BlobCollector deletes unreferenced blob rows, calling remove for each while holding the write lock.
type BlobCollector interface {
	CollectBlobs(ctx context.Context, createdBefore time.Time, limit int, remove func([32]byte) error) (int, error)
}

// BlobRemover deletes stored content.
type BlobRemover interface {
	Delete(sum [32]byte) error
}

// Blob GC settings.
const (
	BlobsInterval = 15 * time.Minute
	blobBatch     = 500
	// blobGrace leaves recently created blobs alone, so content of an upload in progress is never a
	// candidate even before its reference is visible.
	blobGrace = time.Hour
)

// BlobsJob reclaims stored content that no version (including trashed ones) and no upload session
// references (FR-086).
func BlobsJob(store BlobCollector, blobs BlobRemover, now func() time.Time, log *slog.Logger) Job {
	if now == nil {
		now = time.Now
	}
	return Job{Name: "blobs", Interval: BlobsInterval, Run: func(ctx context.Context) error {
		cutoff := now().Add(-blobGrace)
		total := 0
		for ctx.Err() == nil {
			n, err := store.CollectBlobs(ctx, cutoff, blobBatch, blobs.Delete)
			total += n
			if err != nil {
				return err
			}
			if n < blobBatch {
				break
			}
		}
		if total > 0 {
			log.InfoContext(ctx, "blobs reclaimed", "count", total)
		}
		return nil
	}}
}
