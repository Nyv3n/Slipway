// Package stats is the optional usage statistics module (FR-100, FR-101): it receives Claude Code
// telemetry over OTLP/HTTP JSON, records the service's own MCP tool calls, attributes token usage
// to releases and serves the statistics API. It keeps its data in its own database file and
// attaches to the core only through generic extension points; deleting this package, its wiring
// block in internal/app and stats.db removes it completely.
package stats

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // the "sqlite" driver, as in internal/storage/sqlite
)

// Kind is a telemetry event kind.
type Kind int64

// Event kinds that are stored; others are ignored.
const (
	KindAPIRequest Kind = 1
	KindToolResult Kind = 2
	KindUserPrompt Kind = 3
)

// Event is a stored telemetry event: numbers and identifiers only, never content.
type Event struct {
	At         time.Time
	Session    string
	Kind       Kind
	Model      string
	Usage      Usage
	DurationMS int64
	Tool       string // tool_result: the tool name as Claude Code reports it ("mcp_tool" for MCP tools by default)
	Success    bool
}

// Usage are token counts and estimated cost.
type Usage struct {
	Requests      int64 `json:"requests"`
	Input         int64 `json:"input_tokens"`
	Output        int64 `json:"output_tokens"`
	CacheRead     int64 `json:"cache_read_tokens"`
	CacheCreation int64 `json:"cache_creation_tokens"`
	CostMicros    int64 `json:"-"`
}

func (u *Usage) add(o Usage) {
	u.Requests += o.Requests
	u.Input += o.Input
	u.Output += o.Output
	u.CacheRead += o.CacheRead
	u.CacheCreation += o.CacheCreation
	u.CostMicros += o.CostMicros
}

// Call is one of the service's own MCP tool calls.
type Call struct {
	Started, Ended time.Time
	Caller         string // the connection's identity (e.g. "agent:3"); empty when unknown
	Tool           string
	Project        string
	Version        string
	RequestBytes   int64
	ResponseBytes  int64
	OK             bool
}

// key identifies the caller for matching calls of one release: the identity, else the project.
func (c Call) key() string {
	if c.Caller != "" {
		return c.Caller
	}
	return "project:" + c.Project
}

// ReleaseUsage is the token usage attributed to one published version.
type ReleaseUsage struct {
	Project, Version string
	PublishedAt      time.Time
	Caller           string
	Matched          bool
	Session          string
	Start, End       time.Time
	Usage            Usage
}

const schema = `
CREATE TABLE event (
    at             INTEGER NOT NULL,
    session        TEXT    NOT NULL,
    kind           INTEGER NOT NULL,
    model          TEXT    NOT NULL,
    input          INTEGER NOT NULL,
    output         INTEGER NOT NULL,
    cache_read     INTEGER NOT NULL,
    cache_creation INTEGER NOT NULL,
    cost_micros    INTEGER NOT NULL,
    duration_ms    INTEGER NOT NULL,
    tool           TEXT    NOT NULL,
    success        INTEGER NOT NULL
) STRICT;
CREATE INDEX event_session ON event (session, at);
CREATE INDEX event_at ON event (at);

CREATE TABLE daily (
    day            TEXT    NOT NULL,
    model          TEXT    NOT NULL,
    requests       INTEGER NOT NULL,
    input          INTEGER NOT NULL,
    output         INTEGER NOT NULL,
    cache_read     INTEGER NOT NULL,
    cache_creation INTEGER NOT NULL,
    cost_micros    INTEGER NOT NULL,
    PRIMARY KEY (day, model)
) STRICT, WITHOUT ROWID;

CREATE TABLE mcp_call (
    started_at     INTEGER NOT NULL,
    ended_at       INTEGER NOT NULL,
    caller         TEXT    NOT NULL,
    tool           TEXT    NOT NULL,
    project        TEXT    NOT NULL,
    version        TEXT    NOT NULL,
    request_bytes  INTEGER NOT NULL,
    response_bytes INTEGER NOT NULL,
    ok             INTEGER NOT NULL
) STRICT;
CREATE INDEX mcp_call_ended ON mcp_call (ended_at);

CREATE TABLE release_usage (
    project        TEXT    NOT NULL,
    version        TEXT    NOT NULL,
    published_at   INTEGER NOT NULL,
    caller         TEXT    NOT NULL,
    matched        INTEGER NOT NULL,
    session        TEXT    NOT NULL,
    started_at     INTEGER NOT NULL,
    ended_at       INTEGER NOT NULL,
    requests       INTEGER NOT NULL,
    input          INTEGER NOT NULL,
    output         INTEGER NOT NULL,
    cache_read     INTEGER NOT NULL,
    cache_creation INTEGER NOT NULL,
    cost_micros    INTEGER NOT NULL,
    PRIMARY KEY (project, version)
) STRICT, WITHOUT ROWID;
CREATE INDEX release_usage_published ON release_usage (published_at);

CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) STRICT, WITHOUT ROWID;
`

const schemaVersion = 1

// store is the statistics database: one writer connection, a pool of readers (WAL).
type store struct {
	w, r *sql.DB
}

func openStore(ctx context.Context, path string) (*store, error) {
	const pragmas = "_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	w, err := sql.Open("sqlite", path+"?"+pragmas)
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	var v int
	if err := w.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		_ = w.Close()
		return nil, fmt.Errorf("stats database: %w", err)
	}
	switch {
	case v == 0:
		if _, err := w.ExecContext(ctx, schema+fmt.Sprintf("PRAGMA user_version = %d;", schemaVersion)); err != nil {
			_ = w.Close()
			return nil, fmt.Errorf("stats schema: %w", err)
		}
	case v > schemaVersion:
		_ = w.Close()
		return nil, fmt.Errorf("stats database version %d is newer than this build (%d)", v, schemaVersion)
	}
	r, err := sql.Open("sqlite", path+"?"+pragmas+"&_pragma=query_only(1)")
	if err != nil {
		_ = w.Close()
		return nil, err
	}
	return &store{w: w, r: r}, nil
}

func (s *store) close() error { return errors.Join(s.r.Close(), s.w.Close()) }

func ms(t time.Time) int64     { return t.UnixMilli() }
func fromMS(v int64) time.Time { return time.UnixMilli(v).UTC() }
func day(t time.Time) string   { return t.UTC().Format(time.DateOnly) }
func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// insertEvents stores events and adds API requests to the daily totals, in one transaction.
func (s *store) insertEvents(ctx context.Context, evs []Event, now time.Time) error {
	if len(evs) == 0 {
		return nil
	}
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	ins, err := tx.PrepareContext(ctx, `INSERT INTO event (at, session, kind, model, input, output, cache_read, cache_creation,
		cost_micros, duration_ms, tool, success) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer func() { _ = ins.Close() }()
	up, err := tx.PrepareContext(ctx, `INSERT INTO daily (day, model, requests, input, output, cache_read, cache_creation, cost_micros)
		VALUES (?, ?, 1, ?, ?, ?, ?, ?) ON CONFLICT (day, model) DO UPDATE SET requests = requests + 1,
		input = input + excluded.input, output = output + excluded.output, cache_read = cache_read + excluded.cache_read,
		cache_creation = cache_creation + excluded.cache_creation, cost_micros = cost_micros + excluded.cost_micros`)
	if err != nil {
		return err
	}
	defer func() { _ = up.Close() }()
	for _, e := range evs {
		u := e.Usage
		if _, err := ins.ExecContext(ctx, ms(e.At), e.Session, int64(e.Kind), e.Model, u.Input, u.Output, u.CacheRead, u.CacheCreation,
			u.CostMicros, e.DurationMS, e.Tool, boolInt(e.Success)); err != nil {
			return err
		}
		if e.Kind == KindAPIRequest {
			if _, err := up.ExecContext(ctx, day(e.At), e.Model, u.Input, u.Output, u.CacheRead, u.CacheCreation, u.CostMicros); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES ('last_event_at', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, now.UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *store) insertCall(ctx context.Context, c Call) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO mcp_call (started_at, ended_at, caller, tool, project, version, request_bytes,
		response_bytes, ok) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, ms(c.Started), ms(c.Ended), c.Caller, c.Tool, c.Project, c.Version,
		c.RequestBytes, c.ResponseBytes, boolInt(c.OK))
	return err
}

func (s *store) meta(ctx context.Context, key string) (string, error) {
	var v string
	err := s.r.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *store) setMeta(ctx context.Context, key, value string) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		key, value)
	return err
}

func scanCalls(rows *sql.Rows) ([]Call, error) {
	defer func() { _ = rows.Close() }()
	var out []Call
	for rows.Next() {
		var (
			c      Call
			st, en int64
			ok     int64
		)
		if err := rows.Scan(&st, &en, &c.Caller, &c.Tool, &c.Project, &c.Version, &c.RequestBytes, &c.ResponseBytes, &ok); err != nil {
			return nil, err
		}
		c.Started, c.Ended, c.OK = fromMS(st), fromMS(en), ok == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

const callColumns = `SELECT started_at, ended_at, caller, tool, project, version, request_bytes, response_bytes, ok FROM mcp_call`

// pendingCommits are successful publish_commit calls that ended before 'before' and have no
// release usage yet.
func (s *store) pendingCommits(ctx context.Context, before time.Time) ([]Call, error) {
	rows, err := s.r.QueryContext(ctx, callColumns+` c WHERE tool = 'publish_commit' AND ok = 1 AND ended_at < ? AND project <> ''
		AND NOT EXISTS (SELECT 1 FROM release_usage u WHERE u.project = c.project AND u.version = c.version) ORDER BY ended_at`, ms(before))
	if err != nil {
		return nil, err
	}
	return scanCalls(rows)
}

func (s *store) callsBetween(ctx context.Context, from, to time.Time) ([]Call, error) {
	rows, err := s.r.QueryContext(ctx, callColumns+` WHERE ended_at BETWEEN ? AND ? ORDER BY ended_at`, ms(from), ms(to))
	if err != nil {
		return nil, err
	}
	return scanCalls(rows)
}

func (s *store) eventsBetween(ctx context.Context, from, to time.Time) ([]Event, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT at, session, kind, model, input, output, cache_read, cache_creation, cost_micros,
		duration_ms, tool, success FROM event WHERE at BETWEEN ? AND ? ORDER BY at`, ms(from), ms(to))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Event
	for rows.Next() {
		var (
			e      Event
			at, ok int64
		)
		if err := rows.Scan(&at, &e.Session, &e.Kind, &e.Model, &e.Usage.Input, &e.Usage.Output, &e.Usage.CacheRead,
			&e.Usage.CacheCreation, &e.Usage.CostMicros, &e.DurationMS, &e.Tool, &ok); err != nil {
			return nil, err
		}
		e.At, e.Success = fromMS(at), ok == 1
		if e.Kind == KindAPIRequest {
			e.Usage.Requests = 1 // one row per request
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *store) insertRelease(ctx context.Context, r ReleaseUsage) error {
	u := r.Usage
	_, err := s.w.ExecContext(ctx, `INSERT INTO release_usage (project, version, published_at, caller, matched, session, started_at,
		ended_at, requests, input, output, cache_read, cache_creation, cost_micros) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project, version) DO NOTHING`, r.Project, r.Version, ms(r.PublishedAt), r.Caller, boolInt(r.Matched), r.Session,
		ms(r.Start), ms(r.End), u.Requests, u.Input, u.Output, u.CacheRead, u.CacheCreation, u.CostMicros)
	return err
}

// prune deletes raw events and calls older than cutoff (daily totals and release usage stay).
func (s *store) prune(ctx context.Context, cutoff time.Time) error {
	if _, err := s.w.ExecContext(ctx, `DELETE FROM event WHERE at < ?`, ms(cutoff)); err != nil {
		return err
	}
	_, err := s.w.ExecContext(ctx, `DELETE FROM mcp_call WHERE ended_at < ?`, ms(cutoff))
	return err
}

// NamedUsage is usage under a key (a day or a model).
type NamedUsage struct {
	Key string
	Usage
}

func (s *store) dailyUsage(ctx context.Context, since string, groupBy string) ([]NamedUsage, error) {
	col := map[string]string{"day": "day", "model": "model"}[groupBy]
	if col == "" {
		return nil, errors.New("bad grouping")
	}
	rows, err := s.r.QueryContext(ctx, `SELECT `+col+`, sum(requests), sum(input), sum(output), sum(cache_read), sum(cache_creation),
		sum(cost_micros) FROM daily WHERE day >= ? GROUP BY `+col+` ORDER BY `+col, since)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []NamedUsage
	for rows.Next() {
		var n NamedUsage
		if err := rows.Scan(&n.Key, &n.Requests, &n.Input, &n.Output, &n.CacheRead, &n.CacheCreation, &n.CostMicros); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *store) releases(ctx context.Context, since time.Time, limit int) ([]ReleaseUsage, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT project, version, published_at, caller, matched, session, started_at, ended_at,
		requests, input, output, cache_read, cache_creation, cost_micros FROM release_usage WHERE published_at >= ?
		ORDER BY published_at DESC LIMIT ?`, ms(since), limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []ReleaseUsage
	for rows.Next() {
		var (
			r                  ReleaseUsage
			pub, st, en, match int64
		)
		u := &r.Usage
		if err := rows.Scan(&r.Project, &r.Version, &pub, &r.Caller, &match, &r.Session, &st, &en, &u.Requests, &u.Input, &u.Output,
			&u.CacheRead, &u.CacheCreation, &u.CostMicros); err != nil {
			return nil, err
		}
		r.PublishedAt, r.Start, r.End, r.Matched = fromMS(pub), fromMS(st), fromMS(en), match == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// ToolStats summarizes the service's MCP tool calls.
type ToolStats struct {
	Tool          string  `json:"tool"`
	Calls         int64   `json:"calls"`
	Errors        int64   `json:"errors"`
	AvgMS         float64 `json:"avg_ms"`
	RequestBytes  int64   `json:"request_bytes"`
	ResponseBytes int64   `json:"response_bytes"`
}

func (s *store) toolStats(ctx context.Context, since time.Time) ([]ToolStats, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT tool, count(*), sum(1 - ok), avg(ended_at - started_at), sum(request_bytes),
		sum(response_bytes) FROM mcp_call WHERE ended_at >= ? GROUP BY tool ORDER BY count(*) DESC, tool`, ms(since))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []ToolStats{}
	for rows.Next() {
		var t ToolStats
		if err := rows.Scan(&t.Tool, &t.Calls, &t.Errors, &t.AvgMS, &t.RequestBytes, &t.ResponseBytes); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
