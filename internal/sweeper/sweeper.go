package sweeper

import (
	"context"
	"log/slog"
	"time"
)

// Job is a periodic maintenance task. Run must be safe to repeat; a failure is logged and the job
// runs again at its next interval.
type Job struct {
	Name     string
	Interval time.Duration
	Run      func(ctx context.Context) error
}

// Sweeper runs registered jobs from a single goroutine, so jobs never overlap and the database sees
// at most one maintenance writer at a time.
type Sweeper struct {
	log  *slog.Logger
	jobs []Job
}

// New creates a sweeper.
func New(log *slog.Logger) *Sweeper { return &Sweeper{log: log} }

// Register adds a job. Call before Run.
func (s *Sweeper) Register(j Job) { s.jobs = append(s.jobs, j) }

// Jobs returns the registered jobs (tests run them directly).
func (s *Sweeper) Jobs() []Job { return append([]Job(nil), s.jobs...) }

// Run executes every job once at start, then each at its interval, until ctx is cancelled.
func (s *Sweeper) Run(ctx context.Context) {
	if len(s.jobs) == 0 {
		return
	}
	next := make([]time.Time, len(s.jobs))
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		now := time.Now()
		earliest := now.Add(24 * time.Hour)
		for i, j := range s.jobs {
			if !now.Before(next[i]) {
				s.run(ctx, j)
				next[i] = time.Now().Add(j.Interval)
			}
			if next[i].Before(earliest) {
				earliest = next[i]
			}
		}
		timer.Reset(time.Until(earliest))
	}
}

func (s *Sweeper) run(ctx context.Context, j Job) {
	start := time.Now()
	if err := j.Run(ctx); err != nil && ctx.Err() == nil {
		s.log.WarnContext(ctx, "sweeper job failed", "job", j.Name, "error", err)
		return
	}
	s.log.DebugContext(ctx, "sweeper job done", "job", j.Name, "duration_ms", time.Since(start).Milliseconds())
}
