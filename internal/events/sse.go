package events

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"publishermcp/internal/domain"
)

// EventReader reads committed events (implemented by storage/sqlite.DB).
type EventReader interface {
	EventsAfter(ctx context.Context, after int64, limit int) ([]domain.Event, error)
	LatestEventPosition(ctx context.Context) (int64, error)
}

// SubscriberBuffer is how many live events a subscriber may lag behind before it is dropped.
const SubscriberBuffer = 256

type subscriber struct {
	ch     chan domain.Event
	filter func(domain.Event) bool
}

// Hub fans committed events out to live subscribers (the SSE stream). One goroutine reads new
// events once per wake-up and offers them to every subscriber without blocking; a subscriber whose
// buffer is full is dropped (its channel closed) and must resume from its last position. A
// subscriber that falls behind therefore never slows publishing or other subscribers.
type Hub struct {
	store EventReader
	wake  <-chan struct{}
	tick  time.Duration
	log   *slog.Logger

	mu   sync.Mutex
	subs map[*subscriber]struct{}
	head int64
}

// NewHub creates a hub woken by signal.
func NewHub(store EventReader, signal *Signal, log *slog.Logger) *Hub {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Hub{store: store, wake: signal.Subscribe(), tick: 5 * time.Second, log: log, subs: map[*subscriber]struct{}{}}
}

// EventsAfter reads events from the store (backlog and polling).
func (h *Hub) EventsAfter(ctx context.Context, after int64, limit int) ([]domain.Event, error) {
	return h.store.EventsAfter(ctx, after, limit)
}

// Subscribe registers a live subscriber for events matching filter (nil = all). The channel is
// closed when the subscriber is dropped for lagging; cancel unregisters it. Subscribe before reading
// the backlog so no event falls between the two; skip positions already sent.
func (h *Hub) Subscribe(filter func(domain.Event) bool) (events <-chan domain.Event, cancel func()) {
	s := &subscriber{ch: make(chan domain.Event, SubscriberBuffer), filter: filter}
	h.mu.Lock()
	h.subs[s] = struct{}{}
	h.mu.Unlock()
	return s.ch, func() {
		h.mu.Lock()
		delete(h.subs, s) // a dropped subscriber is already gone; its channel stays closed
		h.mu.Unlock()
	}
}

// Run delivers events to subscribers until ctx is done.
func (h *Hub) Run(ctx context.Context) {
	head, err := h.store.LatestEventPosition(ctx)
	if err != nil && ctx.Err() == nil {
		h.log.Error("event hub: read head", "err", err)
	}
	h.head = head
	ticker := time.NewTicker(h.tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			h.closeAll()
			return
		case <-h.wake:
		case <-ticker.C:
		}
		h.pump(ctx)
	}
}

func (h *Hub) pump(ctx context.Context) {
	for {
		evs, err := h.store.EventsAfter(ctx, h.head, scheduleBatch)
		if err != nil {
			if ctx.Err() == nil {
				h.log.Error("event hub: read events", "err", err)
			}
			return
		}
		if len(evs) == 0 {
			return
		}
		h.mu.Lock()
		for s := range h.subs {
			for _, e := range evs {
				if s.filter != nil && !s.filter(e) {
					continue
				}
				select {
				case s.ch <- e:
				default: // lagging: drop; the client resumes from its last position
					close(s.ch)
					delete(h.subs, s)
				}
				if _, ok := h.subs[s]; !ok {
					break
				}
			}
		}
		h.mu.Unlock()
		h.head = evs[len(evs)-1].Position
		if len(evs) < scheduleBatch {
			return
		}
	}
}

func (h *Hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		close(s.ch)
		delete(h.subs, s)
	}
}
