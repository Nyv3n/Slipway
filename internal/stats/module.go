package stats

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"publishermcp/internal/auth"
	"publishermcp/internal/domain"
	"publishermcp/internal/service"
	"publishermcp/internal/sweeper"
	"publishermcp/internal/transport/rest"
)

// Retention and limits (FR-100).
const (
	rawRetention = 90 * 24 * time.Hour
	settleDelay  = tailLimit + time.Minute // telemetry arrives in batches (5 s by default)
	giveUpAfter  = 30 * time.Minute        // record a release as unmatched when no telemetry came by then
	maxBody      = 8 << 20
	tokenKind    = auth.TokenKind("pms_")
	metaToken    = "ingest_token_sha256"
	metaLast     = "last_event_at"
	logsPath     = "/otlp/v1/logs"
)

// Module is the enabled statistics module.
type Module struct {
	st        *store
	log       *slog.Logger
	now       func() time.Time
	localBase string
}

// Open opens (or creates) <dataDir>/stats.db. now may be nil (time.Now).
func Open(ctx context.Context, dataDir, localBaseURL string, log *slog.Logger, now func() time.Time) (*Module, error) {
	if now == nil {
		now = time.Now
	}
	st, err := openStore(ctx, filepath.Join(dataDir, "stats.db"))
	if err != nil {
		return nil, err
	}
	return &Module{st: st, log: log, now: now, localBase: localBaseURL}, nil
}

// Close closes the statistics database.
func (m *Module) Close() error { return m.st.close() }

// Attach registers the module: the MCP call recorder, the statistics API and the OTLP endpoint
// (added to mounts for rest.Deps.Mounts).
func (m *Module) Attach(api *rest.API, mcp *sdk.Server, mounts map[string]http.Handler) {
	mcp.AddReceivingMiddleware(m.recorder)
	api.HandleDoc("GET /api/v1/stats", "Usage statistics: tokens, estimated cost, releases and tool calls", rest.AccessAdmin, m.handleStats)
	api.HandleDoc("POST /api/v1/stats/ingest-token", "Create or replace the telemetry ingest token", rest.AccessAdmin, m.handleToken)
	mounts[logsPath] = http.HandlerFunc(m.handleLogs)
}

// Job attributes finished releases and prunes old raw records (run by the sweeper).
func (m *Module) Job() sweeper.Job {
	return sweeper.Job{Name: "stats", Interval: time.Minute, Run: m.runJob}
}

// recorder records every tools/call with its timing, caller, sizes and outcome (FR-100).
func (m *Module) recorder(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		ctr, ok := req.(*sdk.CallToolRequest)
		if method != "tools/call" || !ok || ctr.Params == nil {
			return next(ctx, method, req)
		}
		started := m.now()
		res, err := next(ctx, method, req)
		c := Call{Started: started, Ended: m.now(), Tool: clip(ctr.Params.Name, 100), RequestBytes: int64(len(ctr.Params.Arguments))}
		var args struct {
			Project string `json:"project"`
			Version string `json:"version"`
		}
		_ = json.Unmarshal(ctr.Params.Arguments, &args)
		c.Project, c.Version = clip(args.Project, 100), clip(args.Version, 100)
		if ctr.Extra != nil && ctr.Extra.TokenInfo != nil {
			c.Caller = clip(ctr.Extra.TokenInfo.UserID, 200)
			if p, ok := rest.PrincipalOf(ctr.Extra.TokenInfo); ok && c.Project == "" && p.Kind == service.ProjectPrincipal {
				c.Project = p.ProjectName
			}
		}
		if r, ok := res.(*sdk.CallToolResult); ok && err == nil {
			c.OK = !r.IsError
			for _, content := range r.Content {
				if t, ok := content.(*sdk.TextContent); ok {
					c.ResponseBytes += int64(len(t.Text))
					if c.Tool == "publish_commit" && c.OK {
						// The published version names project and version.
						var v struct {
							Version struct{ Project, Version string } `json:"version"`
						}
						if json.Unmarshal([]byte(t.Text), &v) == nil && v.Version.Project != "" {
							c.Project, c.Version = clip(v.Version.Project, 100), clip(v.Version.Version, 100)
						}
					}
				}
			}
		}
		if ierr := m.st.insertCall(context.WithoutCancel(ctx), c); ierr != nil {
			m.log.Warn("stats: record tool call", "tool", c.Tool, "err", ierr)
		}
		return res, err
	}
}

func (m *Module) runJob(ctx context.Context) error {
	now := m.now()
	pending, err := m.st.pendingCommits(ctx, now.Add(-settleDelay))
	if err != nil {
		return err
	}
	for _, commit := range pending {
		calls, err := m.st.callsBetween(ctx, commit.Ended.Add(-maxReleaseSpan), commit.Ended)
		if err != nil {
			return err
		}
		events, err := m.st.eventsBetween(ctx, commit.Ended.Add(-maxReleaseSpan), commit.Ended.Add(tailLimit))
		if err != nil {
			return err
		}
		r := attribute(calls, events, commit)
		if !r.Matched && now.Sub(commit.Ended) < giveUpAfter {
			continue // telemetry may still arrive
		}
		if err := m.st.insertRelease(ctx, r); err != nil {
			return err
		}
	}
	return m.st.prune(ctx, now.Add(-rawRetention))
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// handleLogs is the OTLP/HTTP JSON logs receiver (FR-100).
func (m *Module) handleLogs(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, msg string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": status, "message": msg})
	}
	if r.Method != http.MethodPost {
		fail(http.StatusMethodNotAllowed, "POST OTLP logs here.")
		return
	}
	want, err := m.st.meta(r.Context(), metaToken)
	if err != nil {
		fail(http.StatusInternalServerError, "internal error")
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || want == "" || subtle.ConstantTimeCompare([]byte(tokenHash(strings.TrimSpace(token))), []byte(want)) != 1 {
		fail(http.StatusUnauthorized, "Send the ingest token from the publisher's statistics page as Authorization: Bearer pms_...")
		return
	}
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		fail(http.StatusUnsupportedMediaType, "Only OTLP JSON is accepted: set OTEL_EXPORTER_OTLP_LOGS_PROTOCOL=http/json.")
		return
	}
	body := io.Reader(http.MaxBytesReader(w, r.Body, maxBody))
	switch strings.ToLower(r.Header.Get("Content-Encoding")) {
	case "", "identity":
	case "gzip":
		zr, err := gzip.NewReader(body)
		if err != nil {
			fail(http.StatusBadRequest, "Invalid gzip body.")
			return
		}
		defer func() { _ = zr.Close() }()
		body = zr
	default:
		fail(http.StatusUnsupportedMediaType, "Content-Encoding must be gzip or none.")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(body, maxBody+1))
	if err != nil || len(raw) > maxBody {
		fail(http.StatusRequestEntityTooLarge, "Body too large or unreadable.")
		return
	}
	evs, err := parseLogs(raw, m.now())
	if err != nil {
		fail(http.StatusBadRequest, "Body is not an OTLP JSON logs request.")
		return
	}
	if err := m.st.insertEvents(r.Context(), evs, m.now()); err != nil {
		m.log.Warn("stats: store events", "err", err)
		fail(http.StatusServiceUnavailable, "Could not store the events; retry.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte("{}"))
}

func (m *Module) handleToken(w http.ResponseWriter, r *http.Request) error {
	if err := service.PrincipalFrom(r.Context()).RequireAdmin(); err != nil {
		return err
	}
	token, _, err := auth.NewToken(tokenKind)
	if err != nil {
		return err
	}
	if err := m.st.setMeta(r.Context(), metaToken, tokenHash(token)); err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	rest.WriteJSON(w, http.StatusOK, map[string]any{"token": token, "settings": map[string]string{
		"CLAUDE_CODE_ENABLE_TELEMETRY":     "1",
		"OTEL_LOGS_EXPORTER":               "otlp",
		"OTEL_EXPORTER_OTLP_LOGS_PROTOCOL": "http/json",
		"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT": rest.RequestBaseURL(m.localBase, r) + logsPath,
		"OTEL_EXPORTER_OTLP_LOGS_HEADERS":  "Authorization=Bearer " + token,
	}})
	return nil
}

type usageView struct {
	Usage
	CostUSD float64 `json:"cost_usd"`
}

func viewOf(u Usage) usageView { return usageView{Usage: u, CostUSD: float64(u.CostMicros) / 1e6} }

type namedView struct {
	Key string `json:"key"`
	usageView
}

type releaseView struct {
	Project     string    `json:"project"`
	Version     string    `json:"version"`
	PublishedAt time.Time `json:"published_at"`
	Agent       string    `json:"agent"`
	Matched     bool      `json:"matched"`
	StartedAt   time.Time `json:"started_at"`
	EndedAt     time.Time `json:"ended_at"`
	usageView
}

func (m *Module) handleStats(w http.ResponseWriter, r *http.Request) error {
	if err := service.PrincipalFrom(r.Context()).RequireAdmin(); err != nil {
		return err
	}
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 365 {
			return domain.Invalid(domain.ProblemInvalidInput, "stats.days", "days", v, "days must be 1-365.")
		}
		days = n
	}
	ctx := r.Context()
	today := m.now().UTC().Truncate(24 * time.Hour)
	since := today.AddDate(0, 0, -(days - 1))
	byDay, err := m.st.dailyUsage(ctx, day(since), "day")
	if err != nil {
		return err
	}
	byModel, err := m.st.dailyUsage(ctx, day(since), "model")
	if err != nil {
		return err
	}
	rels, err := m.st.releases(ctx, since, 500)
	if err != nil {
		return err
	}
	tools, err := m.st.toolStats(ctx, since)
	if err != nil {
		return err
	}
	tokenHashV, err := m.st.meta(ctx, metaToken)
	if err != nil {
		return err
	}
	last, err := m.st.meta(ctx, metaLast)
	if err != nil {
		return err
	}

	// Every day of the period, zero when there was no usage.
	have := make(map[string]Usage, len(byDay))
	var total Usage
	for _, d := range byDay {
		have[d.Key] = d.Usage
		total.add(d.Usage)
	}
	dayViews := make([]namedView, 0, days)
	for d := since; !d.After(today); d = d.AddDate(0, 0, 1) {
		dayViews = append(dayViews, namedView{Key: day(d), usageView: viewOf(have[day(d)])})
	}
	modelViews := make([]namedView, len(byModel))
	for i, mu := range byModel {
		modelViews[i] = namedView{Key: mu.Key, usageView: viewOf(mu.Usage)}
	}
	var releaseCost int64
	relViews := make([]releaseView, len(rels))
	for i, rel := range rels {
		releaseCost += rel.Usage.CostMicros
		relViews[i] = releaseView{Project: rel.Project, Version: rel.Version, PublishedAt: rel.PublishedAt, Agent: rel.Caller,
			Matched: rel.Matched, StartedAt: rel.Start, EndedAt: rel.End, usageView: viewOf(rel.Usage)}
	}
	share := 0.0
	if total.CostMicros > 0 {
		share = float64(releaseCost) / float64(total.CostMicros)
	}
	var lastAt *string
	if last != "" {
		lastAt = &last
	}
	rest.WriteJSON(w, http.StatusOK, map[string]any{
		"since":              day(since),
		"ingest":             map[string]any{"token_set": tokenHashV != "", "last_event_at": lastAt},
		"totals":             viewOf(total),
		"days":               dayViews,
		"models":             modelViews,
		"releases":           relViews,
		"release_cost_share": share,
		"tools":              tools,
	})
	return nil
}
