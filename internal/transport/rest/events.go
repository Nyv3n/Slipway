package rest

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

// EventFeed reads committed events and streams new ones (implemented by events.Hub).
type EventFeed interface {
	EventsAfter(ctx context.Context, after int64, limit int) ([]domain.Event, error)
	Subscribe(filter func(domain.Event) bool) (events <-chan domain.Event, cancel func())
}

const (
	sseWriteDeadline = 30 * time.Second
	sseBacklogBatch  = 500
	// readableRefresh is how often a stream reloads the projects its caller may read; an event of a
	// project outside the set reloads it at most once per readableRetry (a new or newly shared
	// project).
	readableRefresh = time.Minute
	readableRetry   = 2 * time.Second
)

// readableSet limits events to the projects the caller may read (FR-105).
type readableSet struct {
	load   func(ctx context.Context) (map[string]struct{}, bool, error)
	names  map[string]struct{}
	all    bool
	loaded time.Time
}

func (a *API) readableSet(ctx context.Context, r *http.Request) (*readableSet, error) {
	p := service.PrincipalFrom(r.Context())
	rs := &readableSet{load: func(ctx context.Context) (map[string]struct{}, bool, error) { return a.deps.Authz.Readable(ctx, p) }}
	return rs, rs.reload(ctx)
}

func (s *readableSet) reload(ctx context.Context) error {
	names, all, err := s.load(ctx)
	if err != nil {
		return err
	}
	s.names, s.all, s.loaded = names, all, time.Now()
	return nil
}

// allows reports whether the event's project is readable, reloading the set when it is stale or
// when the project is unknown (refresh false: never reload, for a one-shot listing).
func (s *readableSet) allows(ctx context.Context, project string, refresh bool) bool {
	if refresh && time.Since(s.loaded) > readableRefresh {
		_ = s.reload(ctx)
	}
	if s.all {
		return true
	}
	if _, ok := s.names[project]; ok {
		return true
	}
	if refresh && time.Since(s.loaded) > readableRetry && s.reload(ctx) == nil {
		_, ok := s.names[project]
		return s.all || ok
	}
	return false
}

func (a *API) registerEvents() {
	a.HandleFunc("GET /api/v1/events", a.listEvents)
	a.HandleFunc("GET /api/v1/events/stream", a.streamEvents)
}

// eventFilter parses ?types= and ?projects= (comma-separated; empty = all).
func eventFilter(r *http.Request) (func(domain.Event) bool, error) {
	split := func(name string) []string {
		var out []string
		for v := range strings.SplitSeq(r.URL.Query().Get(name), ",") {
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	types, projects := split("types"), split("projects")
	for _, t := range types {
		if !slices.Contains(domain.EventTypes, t) {
			return nil, domain.Invalid(domain.ProblemInvalidInput, "request.query", "types", t,
				"Unknown event type. Known types: "+strings.Join(domain.EventTypes, ", ")+".")
		}
	}
	if len(types) == 0 && len(projects) == 0 {
		return nil, nil
	}
	return func(e domain.Event) bool {
		return (len(types) == 0 || slices.Contains(types, e.Type)) && (len(projects) == 0 || slices.Contains(projects, e.Project))
	}, nil
}

func afterParam(r *http.Request) (int64, error) {
	s := r.URL.Query().Get("after")
	if s == "" {
		s = r.URL.Query().Get("cursor")
	}
	if s == "" {
		s = r.Header.Get("Last-Event-ID")
	}
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, domain.Invalid(domain.ProblemInvalidInput, "request.query", "after", s, "after must be an event position (a non-negative integer).")
	}
	return n, nil
}

// listEvents serves GET /events?after=&limit=: events ordered by position. next_cursor is the last
// position returned, or null once the caller has caught up.
func (a *API) listEvents(w http.ResponseWriter, r *http.Request) error {
	after, err := afterParam(r)
	if err != nil {
		return err
	}
	limit, err := queryInt(r, "limit", 50)
	if err != nil {
		return err
	}
	limit = min(max(limit, 1), 200)
	filter, err := eventFilter(r)
	if err != nil {
		return err
	}
	readable, err := a.readableSet(r.Context(), r)
	if err != nil {
		return err
	}
	evs, err := a.deps.Events.EventsAfter(r.Context(), after, limit)
	if err != nil {
		return err
	}
	out := ListView[json.RawMessage]{Items: make([]json.RawMessage, 0, len(evs))}
	for _, e := range evs {
		if filter != nil && !filter(e) || !readable.allows(r.Context(), e.Project, false) {
			continue
		}
		b, err := domain.EventEnvelope(e)
		if err != nil {
			return err
		}
		out.Items = append(out.Items, b)
	}
	if len(evs) == limit {
		c := strconv.FormatInt(evs[len(evs)-1].Position, 10)
		out.NextCursor = &c
	}
	w.Header().Set("Cache-Control", "no-cache")
	WriteJSON(w, http.StatusOK, out)
	return nil
}

// sseWriter writes Server-Sent Events, refreshing the write deadline before each write so a stuck
// client is disconnected while a healthy long-lived stream is not.
type sseWriter struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func (s sseWriter) write(chunk []byte) error {
	_ = s.rc.SetWriteDeadline(time.Now().Add(sseWriteDeadline))
	if _, err := s.w.Write(chunk); err != nil { //nolint:gosec // G705: text/event-stream of server-built JSON, not HTML
		return err
	}
	return s.rc.Flush()
}

func (s sseWriter) event(e domain.Event) error {
	env, err := domain.EventEnvelope(e)
	if err != nil {
		return err
	}
	buf := make([]byte, 0, len(env)+64)
	buf = append(buf, "id: "...)
	buf = strconv.AppendInt(buf, e.Position, 10)
	buf = append(buf, "\nevent: "...)
	buf = append(buf, e.Type...)
	buf = append(buf, "\ndata: "...)
	buf = append(buf, env...) // compact JSON: no newlines
	buf = append(buf, "\n\n"...)
	return s.write(buf)
}

// streamEvents serves GET /events/stream: the backlog after the resume position, then live events,
// with a heartbeat comment every 15 s. A client that lags too far is sent a "dropped" event naming
// the position to resume from, and the stream ends.
func (a *API) streamEvents(w http.ResponseWriter, r *http.Request) error {
	after, err := afterParam(r)
	if err != nil {
		return err
	}
	filter, err := eventFilter(r)
	if err != nil {
		return err
	}
	readable, err := a.readableSet(r.Context(), r)
	if err != nil {
		return err
	}
	// Subscribe first, so events committed while the backlog is sent are not missed.
	live, cancel := a.deps.Events.Subscribe(filter)
	defer cancel()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	sw := sseWriter{w: w, rc: http.NewResponseController(w)}
	if err := sw.write([]byte("retry: 3000\n\n")); err != nil {
		return nil //nolint:nilerr // client went away; nothing to report
	}

	ctx := r.Context()
	pos := after
	for {
		evs, err := a.deps.Events.EventsAfter(ctx, pos, sseBacklogBatch)
		if err != nil {
			return nil //nolint:nilerr // headers are sent; the client reconnects with Last-Event-ID
		}
		for _, e := range evs {
			if (filter == nil || filter(e)) && readable.allows(ctx, e.Project, true) {
				if sw.event(e) != nil {
					return nil
				}
			}
			pos = e.Position
		}
		if len(evs) < sseBacklogBatch {
			break
		}
	}

	interval := a.deps.SSEHeartbeat
	if interval <= 0 {
		interval = 15 * time.Second
	}
	heartbeat := time.NewTicker(interval)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-heartbeat.C:
			if sw.write([]byte(": ping\n\n")) != nil {
				return nil
			}
		case e, ok := <-live:
			if !ok {
				_ = sw.write([]byte("event: dropped\ndata: {\"resume_after\":" + strconv.FormatInt(pos, 10) + "}\n\n"))
				return nil
			}
			if e.Position <= pos {
				continue // already sent with the backlog
			}
			if readable.allows(ctx, e.Project, true) && sw.event(e) != nil {
				return nil
			}
			pos = e.Position
		}
	}
}
