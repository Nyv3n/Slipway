package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"slipway/internal/domain"
)

// Sealer encrypts listener settings at rest (the kit's secretbox.Box); context binds a sealed value
// to its row.
type Sealer interface {
	Seal(plaintext []byte, context string) ([]byte, error)
	Open(sealed []byte, context string) ([]byte, error)
}

// Listeners stores listeners, deliveries and attempts. Settings (target URLs, secrets) are
// encrypted with AES-256-GCM, bound to the listener id so sealed blobs cannot be swapped between rows.
type Listeners struct {
	db  *DB
	box Sealer
}

// Listeners returns the listener repository using box for settings encryption.
func (d *DB) Listeners(box Sealer) *Listeners { return &Listeners{db: d, box: box} }

// recentAttempts is how many attempts per delivery the delivery log shows.
const recentAttempts = 10

func settingsAAD(id int64) string { return "listener:" + strconv.FormatInt(id, 10) }

func (r *Listeners) seal(id int64, s domain.ListenerSettings) ([]byte, error) {
	plain, err := json.Marshal(s) //nolint:gosec // G117: marshaled only to be encrypted at rest
	if err != nil {
		return nil, err
	}
	return r.box.Seal(plain, settingsAAD(id))
}

const listenerCols = "id, name, kind, scope, enabled, include_private, filter_json, settings_enc, cursor, created_at, updated_at"

func (r *Listeners) scan(row rowScanner) (domain.Listener, error) {
	var (
		l                domain.Listener
		filter           string
		sealed           []byte
		created, updated int64
	)
	if err := row.Scan(&l.ID, &l.Name, &l.Kind, &l.Scope, &l.Enabled, &l.IncludePrivate, &filter, &sealed, &l.Cursor, &created, &updated); err != nil {
		return l, err
	}
	l.CreatedAt, l.UpdatedAt = fromMS(created), fromMS(updated)
	if err := json.Unmarshal([]byte(filter), &l.Filter); err != nil {
		return l, fmt.Errorf("listener %d filter: %w", l.ID, err)
	}
	plain, err := r.box.Open(sealed, settingsAAD(l.ID))
	if err != nil {
		return l, fmt.Errorf("listener %d settings: %w", l.ID, err)
	}
	if err := json.Unmarshal(plain, &l.Settings); err != nil {
		return l, fmt.Errorf("listener %d settings: %w", l.ID, err)
	}
	return l, nil
}

func (r *Listeners) list(ctx context.Context, q querier, where string, args ...any) ([]domain.Listener, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+listenerCols+" FROM listener"+where+" ORDER BY id", args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []domain.Listener
	for rows.Next() {
		l, err := r.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListListeners returns all listeners, oldest first.
func (r *Listeners) ListListeners(ctx context.Context) ([]domain.Listener, error) {
	return r.list(ctx, r.db.reader, "")
}

// EnabledListeners returns the listeners the dispatcher serves.
func (r *Listeners) EnabledListeners(ctx context.Context) ([]domain.Listener, error) {
	return r.list(ctx, r.db.reader, " WHERE enabled = 1")
}

// PrivateProjects returns the names of private projects; the dispatcher keeps their events from
// global listeners that do not include them.
func (r *Listeners) PrivateProjects(ctx context.Context) (map[string]bool, error) {
	rows, err := r.db.reader.QueryContext(ctx, "SELECT name FROM project WHERE visibility = 'private'")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out[name] = true
	}
	return out, rows.Err()
}

// Listener returns one listener.
func (r *Listeners) Listener(ctx context.Context, id int64) (domain.Listener, bool, error) {
	l, err := r.scan(r.db.reader.QueryRowContext(ctx, "SELECT "+listenerCols+" FROM listener WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Listener{}, false, nil
	}
	return l, err == nil, err
}

func nameTaken(name string) error {
	return domain.Conflict(domain.ProblemConflict, "A listener named "+strconv.Quote(name)+" already exists; choose another name.")
}

// CreateListener stores a new listener. Its cursor starts at the newest event: a listener receives
// events published after it was created, not the backlog.
func (r *Listeners) CreateListener(ctx context.Context, l domain.Listener, audit domain.AuditEntry) (domain.Listener, error) {
	filter, err := json.Marshal(l.Filter)
	if err != nil {
		return l, err
	}
	err = r.db.WithTx(ctx, func(tx Tx) error {
		err := tx.QueryRowContext(ctx, `INSERT INTO listener (name, kind, scope, enabled, include_private, filter_json, settings_enc, cursor, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, x'', (SELECT COALESCE(MAX(position), 0) FROM event), ?, ?) RETURNING id, cursor`,
			l.Name, l.Kind, l.Scope, l.Enabled, l.IncludePrivate, string(filter), ms(l.CreatedAt), ms(l.UpdatedAt)).Scan(&l.ID, &l.Cursor)
		if isUniqueViolation(err) {
			return nameTaken(l.Name)
		}
		if err != nil {
			return err
		}
		sealed, err := r.seal(l.ID, l.Settings)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE listener SET settings_enc = ? WHERE id = ?", sealed, l.ID); err != nil {
			return err
		}
		audit.Target = "listener:" + strconv.FormatInt(l.ID, 10)
		return AppendAudit(ctx, tx, audit)
	})
	return l, err
}

// UpdateListener replaces a listener's name, scope, enabled flag, filter and settings. Re-enabling
// a listener does not replay events missed while it was disabled: its cursor jumps to the newest.
func (r *Listeners) UpdateListener(ctx context.Context, l domain.Listener, audit domain.AuditEntry) (bool, error) {
	filter, err := json.Marshal(l.Filter)
	if err != nil {
		return false, err
	}
	sealed, err := r.seal(l.ID, l.Settings)
	if err != nil {
		return false, err
	}
	found := false
	err = r.db.WithTx(ctx, func(tx Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE listener SET name = ?, scope = ?, include_private = ?, filter_json = ?, settings_enc = ?, updated_at = ?,
			cursor = CASE WHEN enabled = 0 AND ? = 1 THEN (SELECT COALESCE(MAX(position), 0) FROM event) ELSE cursor END,
			enabled = ? WHERE id = ?`,
			l.Name, l.Scope, l.IncludePrivate, string(filter), sealed, ms(l.UpdatedAt), l.Enabled, l.Enabled, l.ID)
		if isUniqueViolation(err) {
			return nameTaken(l.Name)
		}
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		found = true
		return AppendAudit(ctx, tx, audit)
	})
	return found, err
}

// DeleteListener removes a listener with its deliveries and attempts.
func (r *Listeners) DeleteListener(ctx context.Context, id int64, audit domain.AuditEntry) (bool, error) {
	found := false
	err := r.db.WithTx(ctx, func(tx Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM listener WHERE id = ?", id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		found = true
		return AppendAudit(ctx, tx, audit)
	})
	return found, err
}

// DisableListener turns a listener off (410 Gone from its target) and records why.
func (r *Listeners) DisableListener(ctx context.Context, id int64, now time.Time, reason string) error {
	return r.db.WithTx(ctx, func(tx Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE listener SET enabled = 0, updated_at = ? WHERE id = ? AND enabled = 1", ms(now), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		return AppendAudit(ctx, tx, domain.AuditEntry{At: now, Actor: domain.ActorDispatcher, Action: "listener.disable",
			Target: "listener:" + strconv.FormatInt(id, 10), Details: map[string]any{"reason": reason}})
	})
}

// ScheduleDeliveries creates pending deliveries and moves each listener's cursor, for all
// listeners of one scheduling pass in one transaction: an event is scheduled exactly once even if
// the process stops between the two steps. Positions already scheduled are ignored.
func (r *Listeners) ScheduleDeliveries(ctx context.Context, batch []domain.DeliverySchedule, now time.Time) error {
	if len(batch) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(tx Tx) error {
		for _, s := range batch {
			for _, p := range s.Positions {
				if _, err := tx.ExecContext(ctx, `INSERT INTO delivery (listener_id, event_position, status, next_attempt_at)
					VALUES (?, ?, 'pending', ?) ON CONFLICT (listener_id, event_position) DO NOTHING`, s.ListenerID, p, ms(now)); err != nil {
					return fmt.Errorf("schedule delivery: %w", err)
				}
			}
			if _, err := tx.ExecContext(ctx, "UPDATE listener SET cursor = ? WHERE id = ? AND cursor < ?", s.Cursor, s.ListenerID, s.Cursor); err != nil {
				return err
			}
		}
		return nil
	})
}

const deliveryCols = `d.id, d.listener_id, d.event_position, d.status, d.attempts, d.next_attempt_at, d.confirmed_at,
	COALESCE(d.progress, ''), COALESCE(d.last_error, ''), e.event_id, e.type, e.project, COALESCE(e.version, ''), e.occurred_at,
	COALESCE(p.display_name, e.project)`

const deliveryFrom = " FROM delivery d JOIN event e ON e.position = d.event_position LEFT JOIN project p ON p.name = e.project"

func scanDelivery(row rowScanner, extra ...any) (domain.Delivery, error) {
	var (
		d                domain.Delivery
		next, occurred   int64
		confirmed        sql.NullInt64
		eventID, evType  string
		project, version string
		display          string
	)
	dest := append([]any{&d.ID, &d.ListenerID, &d.EventPosition, &d.Status, &d.Attempts, &next, &confirmed,
		&d.Progress, &d.LastError, &eventID, &evType, &project, &version, &occurred, &display}, extra...)
	if err := row.Scan(dest...); err != nil {
		return d, err
	}
	d.NextAttemptAt, d.ConfirmedAt = fromMS(next), fromNullMS(confirmed)
	d.Event = domain.Event{Position: d.EventPosition, ID: eventID, Type: evType, Project: project, Version: version,
		OccurredAt: fromMS(occurred), ProjectDisplay: display}
	return d, nil
}

// ClaimDue marks up to limit due pending deliveries in_flight and returns them with their events
// (payload included), oldest event first.
func (r *Listeners) ClaimDue(ctx context.Context, now time.Time, limit int) ([]domain.Delivery, error) {
	var out []domain.Delivery
	err := r.db.WithTx(ctx, func(tx Tx) error {
		rows, err := tx.QueryContext(ctx, `UPDATE delivery SET status = 'in_flight' WHERE id IN (
			SELECT d.id FROM delivery d JOIN listener l ON l.id = d.listener_id
			WHERE d.status = 'pending' AND d.next_attempt_at <= ? AND l.enabled = 1
			ORDER BY d.next_attempt_at, d.id LIMIT ?) RETURNING id`, ms(now), limit)
		if err != nil {
			return err
		}
		ids := make([]string, 0, limit)
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return err
			}
			ids = append(ids, strconv.FormatInt(id, 10))
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(ids) == 0 {
			return err
		}
		// The ids are integers formatted above, so joining them into the query is safe.
		rows, err = tx.QueryContext(ctx, "SELECT "+deliveryCols+", e.payload"+deliveryFrom+ //nolint:gosec // integer ids only
			" WHERE d.id IN ("+strings.Join(ids, ",")+") ORDER BY d.event_position, d.id")
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var payload string
			d, err := scanDelivery(rows, &payload)
			if err != nil {
				return err
			}
			d.Event.Payload = []byte(payload)
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

// ResetInFlight returns deliveries left in_flight by a previous process to pending (startup).
func (r *Listeners) ResetInFlight(ctx context.Context) (int64, error) {
	var n int64
	err := r.db.WithTx(ctx, func(tx Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE delivery SET status = 'pending' WHERE status = 'in_flight'")
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		return nil
	})
	return n, err
}

// RecordAttempt stores an attempt and the delivery's new state together.
func (r *Listeners) RecordAttempt(ctx context.Context, deliveryID int64, u domain.DeliveryUpdate) error {
	a := u.Attempt
	var status any
	if a.HTTPStatus != 0 {
		status = a.HTTPStatus
	}
	var confirmed any
	if u.Status == domain.DeliverySucceeded {
		confirmed = ms(a.At)
	}
	return r.db.WithTx(ctx, func(tx Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_attempt (delivery_id, at, duration_ms, outcome, http_status, summary)
			VALUES (?, ?, ?, ?, ?, ?)`, deliveryID, ms(a.At), a.Duration.Milliseconds(), a.Outcome, status, a.Summary); err != nil {
			return fmt.Errorf("record attempt: %w", err)
		}
		_, err := tx.ExecContext(ctx, `UPDATE delivery SET status = ?, attempts = attempts + 1, next_attempt_at = ?,
			confirmed_at = ?, progress = NULLIF(?, ''), last_error = NULLIF(?, '') WHERE id = ?`,
			u.Status, ms(u.NextAttemptAt), confirmed, u.Progress, u.LastError, deliveryID)
		return err
	})
}

// SaveProgress checkpoints a multi-message delivery after each confirmed message.
func (r *Listeners) SaveProgress(ctx context.Context, deliveryID int64, progress string) error {
	return r.db.WithTx(ctx, func(tx Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE delivery SET progress = ? WHERE id = ?", progress, deliveryID)
		return err
	})
}

// RetryDelivery makes a failed (or waiting) delivery due now with a fresh attempt budget; its
// progress checkpoint is kept, so already posted messages are not repeated.
func (r *Listeners) RetryDelivery(ctx context.Context, id int64, now time.Time, audit domain.AuditEntry) (domain.Delivery, bool, error) {
	var (
		d     domain.Delivery
		found bool
	)
	err := r.db.WithTx(ctx, func(tx Tx) error {
		var status string
		err := tx.QueryRowContext(ctx, "SELECT status FROM delivery WHERE id = ?", id).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		switch status {
		case domain.DeliverySucceeded:
			return domain.Conflict(domain.ProblemConflict, "This delivery already succeeded; there is nothing to retry.")
		case domain.DeliveryInFlight:
			return domain.Conflict(domain.ProblemConflict, "This delivery is being sent right now; retry after the attempt finishes.")
		}
		if _, err := tx.ExecContext(ctx, "UPDATE delivery SET status = 'pending', attempts = 0, next_attempt_at = ? WHERE id = ?",
			ms(now), id); err != nil {
			return err
		}
		if err := AppendAudit(ctx, tx, audit); err != nil {
			return err
		}
		d, err = scanDelivery(tx.QueryRowContext(ctx, "SELECT "+deliveryCols+deliveryFrom+" WHERE d.id = ?", id))
		return err
	})
	return d, found, err
}

// ListDeliveries returns a listener's deliveries newest first (keyset by id), each with its most
// recent attempts.
func (r *Listeners) ListDeliveries(ctx context.Context, listenerID, beforeID int64, limit int) ([]domain.Delivery, error) {
	q := "SELECT " + deliveryCols + deliveryFrom + " WHERE d.listener_id = ?"
	args := []any{listenerID}
	if beforeID > 0 {
		q += " AND d.id < ?"
		args = append(args, beforeID)
	}
	q += " ORDER BY d.id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := r.db.reader.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Delivery, 0, limit)
	index := make(map[int64]int, limit)
	for rows.Next() {
		d, err := scanDelivery(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		index[d.ID] = len(out)
		out = append(out, d)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(out) == 0 {
		return out, err
	}
	// Attempts of the page in one query: the newest recentAttempts per delivery.
	rows, err = r.db.reader.QueryContext(ctx, `SELECT id, delivery_id, at, duration_ms, outcome, COALESCE(http_status, 0), summary FROM (
		SELECT a.*, ROW_NUMBER() OVER (PARTITION BY a.delivery_id ORDER BY a.id DESC) AS rn
		FROM delivery_attempt a JOIN delivery d ON d.id = a.delivery_id
		WHERE d.listener_id = ? AND d.id BETWEEN ? AND ?) WHERE rn <= ? ORDER BY id DESC`,
		listenerID, out[len(out)-1].ID, out[0].ID, recentAttempts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			a       domain.DeliveryAttempt
			at, dur int64
		)
		if err := rows.Scan(&a.ID, &a.DeliveryID, &at, &dur, &a.Outcome, &a.HTTPStatus, &a.Summary); err != nil {
			return nil, err
		}
		a.At, a.Duration = fromMS(at), time.Duration(dur)*time.Millisecond
		if i, ok := index[a.DeliveryID]; ok {
			out[i].Recent = append(out[i].Recent, a)
		}
	}
	return out, rows.Err()
}

// LatestPublishedEvent returns the newest version.published event of a project, or of any project
// when project is "" (Discord previews). It walks the event log from the newest end.
func (d *DB) LatestPublishedEvent(ctx context.Context, project string) (domain.Event, bool, error) {
	var (
		e        domain.Event
		occurred int64
		payload  string
	)
	err := d.reader.QueryRowContext(ctx, `SELECT e.position, e.event_id, e.type, e.project, COALESCE(e.version, ''), e.occurred_at,
		e.payload, COALESCE(p.display_name, e.project) FROM event e LEFT JOIN project p ON p.name = e.project
		WHERE e.type = 'version.published' AND (? = '' OR e.project = ?) ORDER BY e.position DESC LIMIT 1`, project, project).Scan(
		&e.Position, &e.ID, &e.Type, &e.Project, &e.Version, &occurred, &payload, &e.ProjectDisplay)
	if errors.Is(err, sql.ErrNoRows) {
		return e, false, nil
	}
	if err != nil {
		return e, false, err
	}
	e.OccurredAt, e.Payload = fromMS(occurred), []byte(payload)
	return e, true, nil
}

// EventsAfter returns up to limit events after position, oldest first, with payloads and current
// project display names.
func (d *DB) EventsAfter(ctx context.Context, after int64, limit int) ([]domain.Event, error) {
	rows, err := d.reader.QueryContext(ctx, `SELECT e.position, e.event_id, e.type, e.project, COALESCE(e.version, ''), e.occurred_at,
		e.payload, COALESCE(p.display_name, e.project) FROM event e LEFT JOIN project p ON p.name = e.project
		WHERE e.position > ? ORDER BY e.position LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Event, 0, min(limit, 256))
	for rows.Next() {
		var (
			e        domain.Event
			occurred int64
			payload  string
		)
		if err := rows.Scan(&e.Position, &e.ID, &e.Type, &e.Project, &e.Version, &occurred, &payload, &e.ProjectDisplay); err != nil {
			return nil, err
		}
		e.OccurredAt, e.Payload = fromMS(occurred), []byte(payload)
		out = append(out, e)
	}
	return out, rows.Err()
}

// EventsAfter is also offered on the listener repository for the dispatcher.
func (r *Listeners) EventsAfter(ctx context.Context, after int64, limit int) ([]domain.Event, error) {
	return r.db.EventsAfter(ctx, after, limit)
}

// LatestEventPosition returns the newest event position (0 without events).
func (d *DB) LatestEventPosition(ctx context.Context) (int64, error) {
	var p int64
	err := d.reader.QueryRowContext(ctx, "SELECT COALESCE(MAX(position), 0) FROM event").Scan(&p)
	return p, err
}
