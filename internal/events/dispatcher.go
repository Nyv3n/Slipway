package events

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"slipway/internal/domain"
)

// Store is the dispatcher's persistence (implemented by storage/sqlite.Listeners).
type Store interface {
	EnabledListeners(ctx context.Context) ([]domain.Listener, error)
	EventsAfter(ctx context.Context, after int64, limit int) ([]domain.Event, error)
	ScheduleDeliveries(ctx context.Context, batch []domain.DeliverySchedule, now time.Time) error
	ClaimDue(ctx context.Context, now time.Time, limit int) ([]domain.Delivery, error)
	RecordAttempt(ctx context.Context, deliveryID int64, u domain.DeliveryUpdate) error
	SaveProgress(ctx context.Context, deliveryID int64, progress string) error
	DisableListener(ctx context.Context, id int64, now time.Time, reason string) error
	ResetInFlight(ctx context.Context) (int64, error)
	// PrivateProjects names the private projects.
	PrivateProjects(ctx context.Context) (map[string]bool, error)
}

// Result is the outcome of one delivery attempt as reported by a Sender.
type Result struct {
	Outcome    string // domain.Outcome*
	HTTPStatus int
	Summary    string        // short, secret-free description for the delivery log
	RetryAfter time.Duration // minimum wait before the next attempt (Discord 429, Retry-After)
	Disable    bool          // the target is gone (410): disable the listener
}

// Sender delivers one event to one kind of target. checkpoint records progress of multi-message
// deliveries; d.Progress holds the checkpoint of earlier attempts.
type Sender interface {
	Send(ctx context.Context, l domain.Listener, d domain.Delivery, checkpoint func(progress string) error) Result
}

// Options configure a Dispatcher.
type Options struct {
	Workers      int           // concurrent deliveries; default 4
	Tick         time.Duration // fallback poll interval; default 5 s
	DrainTimeout time.Duration // how long Run waits for in-flight deliveries on shutdown; default 15 s
	Policy       Policy        // default DefaultPolicy
	Now          func() time.Time
	Log          *slog.Logger
}

// Dispatcher turns committed events into deliveries and sends them (transactional outbox, at least
// once). It wakes on the Signal and on a ticker, schedules events past each listener's cursor,
// claims due deliveries for a bounded worker pool and records every attempt before moving on.
type Dispatcher struct {
	store   Store
	senders map[string]Sender
	wake    <-chan struct{}
	opt     Options
	maxTry  int

	mu        sync.Mutex
	listeners map[int64]domain.Listener
}

// scheduleBatch is how many events one scheduling query reads.
const scheduleBatch = 500

// NewDispatcher builds a dispatcher; senders are keyed by listener kind.
func NewDispatcher(store Store, senders map[string]Sender, signal *Signal, opt Options) *Dispatcher {
	if opt.Workers <= 0 {
		opt.Workers = 4
	}
	if opt.Tick <= 0 {
		opt.Tick = 5 * time.Second
	}
	if opt.DrainTimeout <= 0 {
		opt.DrainTimeout = 15 * time.Second
	}
	if opt.Policy == (Policy{}) {
		opt.Policy = DefaultPolicy
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	return &Dispatcher{store: store, senders: senders, wake: signal.Subscribe(), opt: opt,
		maxTry: opt.Policy.MaxAttempts(), listeners: map[int64]domain.Listener{}}
}

// Run dispatches until ctx is done, then waits up to DrainTimeout for in-flight deliveries to
// finish and be recorded. Deliveries still unfinished stay in_flight and are reset on next start.
func (d *Dispatcher) Run(ctx context.Context) {
	if n, err := d.store.ResetInFlight(ctx); err != nil {
		d.opt.Log.Error("dispatcher: reset in-flight deliveries", "err", err)
	} else if n > 0 {
		d.opt.Log.Info("dispatcher: resuming interrupted deliveries", "count", n)
	}
	// Sends outlive ctx so a shutdown lets them finish; drain cancels them after DrainTimeout.
	sendCtx, cancelSends := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelSends()

	jobs := make(chan domain.Delivery)
	done := make(chan struct{}, d.opt.Workers)
	var wg sync.WaitGroup
	for range d.opt.Workers {
		wg.Go(func() {
			for job := range jobs {
				d.deliver(sendCtx, job)
				done <- struct{}{}
			}
		})
	}

	ticker := time.NewTicker(d.opt.Tick)
	defer ticker.Stop()
	// Scheduling (reading listeners and new events) runs only after a wake-up or tick, not after
	// every finished delivery. Claims prefetch up to one batch beyond the busy workers and stop once
	// a claim comes back short (nothing else is due) until the next wake-up or tick.
	limit := 2 * d.opt.Workers
	busy, needSchedule, mayClaim := 0, true, true
	var queue []domain.Delivery
	for {
		if needSchedule {
			d.schedule(ctx)
			needSchedule, mayClaim = false, true
		}
		if want := limit - busy - len(queue); mayClaim && want > 0 {
			claimed, err := d.store.ClaimDue(ctx, d.opt.Now(), want)
			if err != nil && ctx.Err() == nil {
				d.opt.Log.Error("dispatcher: claim deliveries", "err", err)
			}
			queue = append(queue, claimed...)
			mayClaim = len(claimed) == want
		}
		var out chan domain.Delivery
		var next domain.Delivery
		if len(queue) > 0 {
			out, next = jobs, queue[0]
		}
		select {
		case <-ctx.Done():
			close(jobs)
			// Up to 2 × Workers jobs can still report done (a worker may finish, report and take
			// the next job before this loop reads the report), more than the channel holds: keep
			// reading until every worker has exited, or they would block and the drain never end.
			go func() {
				for range done {
				}
			}()
			d.drain(&wg, cancelSends)
			close(done)
			return
		case out <- next:
			queue = queue[1:]
			busy++
		case <-done:
			busy--
		case <-d.wake:
			needSchedule = true
		case <-ticker.C:
			needSchedule = true
		}
	}
}

func (d *Dispatcher) drain(wg *sync.WaitGroup, cancel context.CancelFunc) {
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(d.opt.DrainTimeout):
		d.opt.Log.Warn("dispatcher: drain timeout, cancelling in-flight deliveries")
		cancel()
		<-finished
	}
}

// schedule creates deliveries for events past each enabled listener's cursor.
func (d *Dispatcher) schedule(ctx context.Context) {
	listeners, err := d.store.EnabledListeners(ctx)
	if err != nil {
		if ctx.Err() == nil {
			d.opt.Log.Error("dispatcher: load listeners", "err", err)
		}
		return
	}
	byID := make(map[int64]domain.Listener, len(listeners))
	for _, l := range listeners {
		byID[l.ID] = l
	}
	d.mu.Lock()
	d.listeners = byID
	d.mu.Unlock()
	if len(listeners) == 0 {
		return
	}
	cursors := make([]int64, len(listeners))
	from := listeners[0].Cursor
	needPrivate := false
	for i, l := range listeners {
		cursors[i] = l.Cursor
		from = min(from, l.Cursor)
		needPrivate = needPrivate || (l.Scope == domain.GuideScopeGlobal && !l.IncludePrivate)
	}
	var private map[string]bool
	if needPrivate { // only global listeners without include_private need to know
		var err error
		if private, err = d.store.PrivateProjects(ctx); err != nil {
			if ctx.Err() == nil {
				d.opt.Log.Error("dispatcher: read private projects", "err", err)
			}
			return
		}
	}
	for {
		evs, err := d.store.EventsAfter(ctx, from, scheduleBatch)
		if err != nil {
			if ctx.Err() == nil {
				d.opt.Log.Error("dispatcher: read events", "err", err)
			}
			return
		}
		if len(evs) == 0 {
			return
		}
		last := evs[len(evs)-1].Position
		metas := make([]domain.EventMeta, len(evs))
		for j, e := range evs {
			metas[j] = domain.MetaOf(e)
			metas[j].Private = private[e.Project]
		}
		batch := make([]domain.DeliverySchedule, 0, len(listeners))
		for i, l := range listeners {
			if cursors[i] >= last {
				continue
			}
			s := domain.DeliverySchedule{ListenerID: l.ID, Cursor: last}
			for j, e := range evs {
				if e.Position > cursors[i] && l.Matches(metas[j]) {
					s.Positions = append(s.Positions, e.Position)
				}
			}
			batch = append(batch, s)
			cursors[i] = last
		}
		if err := d.store.ScheduleDeliveries(ctx, batch, d.opt.Now()); err != nil {
			if ctx.Err() == nil {
				d.opt.Log.Error("dispatcher: schedule deliveries", "err", err)
			}
			return
		}
		if len(evs) < scheduleBatch {
			return
		}
		from = last
	}
}

// deliver performs one attempt and records it. Store writes use a context that survives shutdown.
func (d *Dispatcher) deliver(ctx context.Context, job domain.Delivery) {
	store := context.WithoutCancel(ctx)
	d.mu.Lock()
	l, ok := d.listeners[job.ListenerID]
	d.mu.Unlock()
	sender := d.senders[l.Kind]
	start := d.opt.Now()
	var res Result
	switch {
	case !ok:
		res = Result{Outcome: domain.OutcomeRejected, Summary: "listener was changed or disabled; will retry"}
	case sender == nil:
		res = Result{Outcome: domain.OutcomeRejected, Summary: "no sender for listener kind " + l.Kind}
	default:
		res = sender.Send(ctx, l, job, func(p string) error {
			job.Progress = p
			return d.store.SaveProgress(store, job.ID, p)
		})
	}
	end := d.opt.Now()
	u := d.outcome(job, res, end)
	u.Attempt = domain.DeliveryAttempt{DeliveryID: job.ID, At: start, Duration: end.Sub(start), Outcome: res.Outcome,
		HTTPStatus: res.HTTPStatus, Summary: res.Summary}
	if err := d.store.RecordAttempt(store, job.ID, u); err != nil {
		d.opt.Log.Error("dispatcher: record attempt", "delivery", job.ID, "err", err)
	}
	if res.Disable {
		if err := d.store.DisableListener(store, l.ID, end, res.Summary); err != nil {
			d.opt.Log.Error("dispatcher: disable listener", "listener", l.ID, "err", err)
		} else {
			d.opt.Log.Warn("dispatcher: listener disabled by its target", "listener", l.Name, "reason", res.Summary)
		}
	}
}

// outcome decides the delivery's next state after an attempt.
func (d *Dispatcher) outcome(job domain.Delivery, res Result, now time.Time) domain.DeliveryUpdate {
	u := domain.DeliveryUpdate{Progress: job.Progress}
	attempts := job.Attempts + 1
	switch {
	case res.Outcome == domain.OutcomeOK:
		u.Status = domain.DeliverySucceeded
	case res.Disable:
		u.Status, u.LastError = domain.DeliveryFailed, res.Summary
	case attempts >= d.maxTry:
		u.Status, u.LastError = domain.DeliveryFailed, res.Summary+" (gave up after "+d.opt.Policy.MaxRetry.String()+")"
	default:
		wait := max(d.opt.Policy.Delay(attempts, rand.Float64()), res.RetryAfter) //nolint:gosec // G404: jitter, not security
		u.Status, u.NextAttemptAt, u.LastError = domain.DeliveryPending, now.Add(wait), res.Summary
	}
	if u.NextAttemptAt.IsZero() {
		u.NextAttemptAt = now
	}
	return u
}

// ErrUnknownKind is returned by Test for a listener kind without a sender.
var ErrUnknownKind = errors.New("unknown listener kind")

// Test sends a synthetic slipway.test event to l right now, without storing anything, and
// returns the attempt (the test button). The event names the listener's project, or
// "slipway" for a global listener.
func (d *Dispatcher) Test(ctx context.Context, l domain.Listener) (domain.DeliveryAttempt, error) {
	sender := d.senders[l.Kind]
	if sender == nil {
		return domain.DeliveryAttempt{}, ErrUnknownKind
	}
	id, err := uuid.NewV7()
	if err != nil {
		return domain.DeliveryAttempt{}, err
	}
	project, ok := strings.CutPrefix(l.Scope, "project:")
	if !ok {
		project = "slipway"
	}
	e := TestEvent(id.String(), project, project, d.opt.Now())
	start := d.opt.Now()
	res := sender.Send(ctx, l, domain.Delivery{ListenerID: l.ID, Event: e, EventPosition: e.Position},
		func(string) error { return nil })
	return domain.DeliveryAttempt{At: start, Duration: d.opt.Now().Sub(start), Outcome: res.Outcome,
		HTTPStatus: res.HTTPStatus, Summary: res.Summary}, nil
}
