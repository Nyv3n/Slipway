// Package webhook delivers events to generic HTTP endpoints following the Standard Webhooks
// specification (contracts/events.md).
package webhook

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"publishermcp/internal/domain"
	"publishermcp/internal/events"
)

// Timeout is how long a receiver has to answer with 2xx.
const Timeout = 10 * time.Second

// Sender posts event envelopes, signed when the listener has a secret.
type Sender struct {
	client    *http.Client
	userAgent string
	now       func() time.Time
}

// New returns a webhook sender. Redirects are not followed: a 3xx counts as a failed attempt, so a
// signed body is never replayed to a host the admin did not configure.
func New(version string, transport http.RoundTripper, now func() time.Time) *Sender {
	if now == nil {
		now = time.Now
	}
	return &Sender{
		client: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		userAgent: "PublisherMCP/" + version,
		now:       now,
	}
}

// Send implements events.Sender.
func (s *Sender) Send(ctx context.Context, l domain.Listener, d domain.Delivery, _ func(string) error) events.Result {
	body, err := domain.EventEnvelope(d.Event)
	if err != nil {
		return events.Result{Outcome: domain.OutcomeRejected, Summary: "cannot encode event: " + err.Error()}
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.Settings.URL, bytes.NewReader(body))
	if err != nil {
		return events.Result{Outcome: domain.OutcomeRejected, Summary: "invalid target URL"}
	}
	ts := s.now().Unix()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", s.userAgent)
	req.Header.Set("Webhook-Id", d.Event.ID)
	req.Header.Set("Webhook-Timestamp", strconv.FormatInt(ts, 10))
	if l.Settings.Secret != "" {
		key, err := DecodeSecret(l.Settings.Secret)
		if err != nil {
			return events.Result{Outcome: domain.OutcomeRejected, Summary: "stored signing secret is invalid"}
		}
		req.Header.Set("Webhook-Signature", Sign(key, d.Event.ID, ts, body))
	}
	resp, err := s.client.Do(req) //nolint:gosec // G704: the target is the admin-configured listener URL
	if err != nil {
		return networkResult(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	// Read a little for the log and drain a bounded amount so the connection can be reused.
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return httpResult(resp, snippet)
}

func networkResult(ctx context.Context, err error) events.Result {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return events.Result{Outcome: domain.OutcomeTimeout, Summary: "no response within " + Timeout.String()}
	}
	// net/http errors include the URL, which may carry a token in its path or query: keep only the cause.
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) && ue.Unwrap() != nil {
		err = ue.Unwrap()
	}
	return events.Result{Outcome: domain.OutcomeNetworkError, Summary: truncate(err.Error(), 200)}
}

func httpResult(resp *http.Response, snippet []byte) events.Result {
	res := events.Result{HTTPStatus: resp.StatusCode, Summary: "HTTP " + strconv.Itoa(resp.StatusCode)}
	if len(snippet) > 0 {
		res.Summary += ": " + truncate(string(snippet), 160)
	}
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		res.Outcome = domain.OutcomeOK
	case resp.StatusCode == http.StatusGone:
		res.Outcome, res.Disable = domain.OutcomeHTTPError, true
	default:
		res.Outcome = domain.OutcomeHTTPError
		res.RetryAfter = RetryAfter(resp.Header.Get("Retry-After"))
	}
	return res
}

// RetryAfter parses a Retry-After header given in seconds (HTTP dates are ignored); capped at 1 h.
func RetryAfter(v string) time.Duration {
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return min(time.Duration(n*float64(time.Second)), time.Hour)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
