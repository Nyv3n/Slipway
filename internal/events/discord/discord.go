// Package discord delivers events to Discord webhooks (contracts/events.md "Discord delivery").
package discord

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"publishermcp/internal/domain"
	"publishermcp/internal/events"
	"publishermcp/internal/events/webhook"
)

// OpenBlob opens a stored file by SHA-256 (the blob store); the caller closes it.
type OpenBlob func(sum [32]byte) (io.ReadCloser, error)

// Sender posts to Discord webhooks.
type Sender struct {
	client    *http.Client
	userAgent string
	open      OpenBlob
}

// messageTimeout bounds one post; an attachment upload gets more time.
const (
	messageTimeout = 15 * time.Second
	uploadTimeout  = 5 * time.Minute
)

// New returns a Discord sender.
func New(version string, transport http.RoundTripper, open OpenBlob) *Sender {
	return &Sender{
		client: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		userAgent: "PublisherMCP/" + version,
		open:      open,
	}
}

// Send implements events.Sender. For version.published it posts the planned messages in order,
// starting after the checkpoint of earlier attempts, and checkpoints after each confirmed post, so a
// retry continues instead of reposting (FR-075a). Other events post a one-line notice.
func (s *Sender) Send(ctx context.Context, l domain.Listener, d domain.Delivery, checkpoint func(string) error) events.Result {
	msgs, err := s.plan(l, d.Event)
	if err != nil {
		return events.Result{Outcome: domain.OutcomeRejected, Summary: err.Error()}
	}
	start, _ := strconv.Atoi(d.Progress)
	start = min(max(start, 0), len(msgs))
	var last events.Result
	for i := start; i < len(msgs); i++ {
		last = s.post(ctx, l.Settings.URL, msgs[i])
		if last.Outcome != domain.OutcomeOK {
			if len(msgs) > 1 {
				last.Summary = fmt.Sprintf("message %d of %d: %s", i+1, len(msgs), last.Summary)
			}
			return last
		}
		if err := checkpoint(strconv.Itoa(i + 1)); err != nil {
			return events.Result{Outcome: domain.OutcomeRejected, Summary: "cannot save progress: " + err.Error()}
		}
	}
	if len(msgs) > 1 {
		last.Summary = fmt.Sprintf("posted %d messages", len(msgs))
	}
	return last
}

func (s *Sender) plan(l domain.Listener, e domain.Event) ([]Message, error) {
	o := Options{Display: e.ProjectDisplay, Project: e.Project, Limit: l.Settings.AttachmentLimit,
		PublicBase: strings.TrimRight(l.Settings.PublicBaseURL, "/"), At: e.OccurredAt, Format: l.Settings.Discord}
	if o.Display == "" {
		o.Display = e.Project
	}
	if o.Limit <= 0 {
		o.Limit = domain.DefaultAttachmentLimit
	}
	if e.Type != domain.EventVersionPublished {
		return []Message{Notice(o, e.Type, e.Version)}, nil
	}
	var p Published
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return nil, errors.New("cannot read event snapshot")
	}
	return PlanPublished(o, p), nil
}

// Preview renders the messages a listener would post for an event, without sending (FR-093).
func (s *Sender) Preview(l domain.Listener, e domain.Event) ([]domain.DiscordPreview, error) {
	msgs, err := s.plan(l, e)
	if err != nil {
		return nil, err
	}
	out := make([]domain.DiscordPreview, len(msgs))
	for i, m := range msgs {
		out[i] = domain.DiscordPreview{Content: m.Content, Username: m.Username, AvatarURL: m.AvatarURL}
		if m.Embed != nil {
			out[i].Embed = &domain.DiscordPreviewEmbed{Title: m.Embed.Title, Description: m.Embed.Description,
				URL: m.Embed.URL, Color: m.Embed.Color}
			if m.Embed.Footer != nil {
				out[i].Embed.Footer = m.Embed.Footer.Text
			}
		}
		if m.Attach != nil {
			out[i].Attachment = &domain.DiscordPreviewFile{Name: m.Attach.Name, Size: m.Attach.Size}
		}
	}
	return out, nil
}

type allowedMentions struct {
	Parse []string `json:"parse"`
	Roles []string `json:"roles,omitempty"`
}

// allowed permits exactly the configured mention to ping; nothing else ever does.
func allowed(mention string) allowedMentions {
	switch mention {
	case "":
		return allowedMentions{Parse: []string{}}
	case "here", "everyone":
		return allowedMentions{Parse: []string{"everyone"}}
	}
	return allowedMentions{Parse: []string{}, Roles: []string{mention}}
}

type attachmentRef struct {
	ID       int    `json:"id"`
	Filename string `json:"filename"`
}

type payload struct {
	Content         string          `json:"content,omitempty"`
	Username        string          `json:"username,omitempty"`
	AvatarURL       string          `json:"avatar_url,omitempty"`
	Embeds          []Embed         `json:"embeds,omitempty"`
	AllowedMentions allowedMentions `json:"allowed_mentions"`
	Attachments     []attachmentRef `json:"attachments,omitempty"`
}

// post sends one message with ?wait=true, so a 2xx confirms Discord stored it.
func (s *Sender) post(ctx context.Context, target string, m Message) events.Result {
	u, err := url.Parse(target)
	if err != nil {
		return events.Result{Outcome: domain.OutcomeRejected, Summary: "invalid webhook URL"}
	}
	q := u.Query()
	q.Set("wait", "true")
	u.RawQuery = q.Encode()

	pl := payload{Content: m.Content, Username: m.Username, AvatarURL: m.AvatarURL, AllowedMentions: allowed(m.Mention)}
	if m.Embed != nil {
		pl.Embeds = []Embed{*m.Embed}
	}
	timeout := messageTimeout
	var body io.Reader
	var size int64
	contentType := "application/json"
	if m.Attach != nil {
		pl.Attachments = []attachmentRef{{ID: 0, Filename: m.Attach.Name}}
		r, n, ct, closeFn, err := s.multipart(pl, m.Attach)
		if err != nil {
			return events.Result{Outcome: domain.OutcomeRejected, Summary: err.Error()}
		}
		defer closeFn()
		body, size, contentType, timeout = r, n, ct, uploadTimeout
	} else {
		b, err := json.Marshal(pl)
		if err != nil {
			return events.Result{Outcome: domain.OutcomeRejected, Summary: "cannot encode message"}
		}
		body, size = bytes.NewReader(b), int64(len(b))
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), body)
	if err != nil {
		return events.Result{Outcome: domain.OutcomeRejected, Summary: "invalid webhook URL"}
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", s.userAgent)
	resp, err := s.client.Do(req) //nolint:gosec // G704: the target is the admin-configured Discord webhook
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return events.Result{Outcome: domain.OutcomeTimeout, Summary: "no response within " + timeout.String()}
		}
		var ue interface{ Unwrap() error }
		if errors.As(err, &ue) && ue.Unwrap() != nil {
			err = ue.Unwrap() // drop the URL: it contains the webhook token
		}
		return events.Result{Outcome: domain.OutcomeNetworkError, Summary: err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	return result(resp, raw)
}

func result(resp *http.Response, raw []byte) events.Result {
	res := events.Result{HTTPStatus: resp.StatusCode, Summary: "HTTP " + strconv.Itoa(resp.StatusCode)}
	var apiErr struct {
		Message    string  `json:"message"`
		RetryAfter float64 `json:"retry_after"`
	}
	_ = json.Unmarshal(raw, &apiErr)
	if apiErr.Message != "" && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		res.Summary += ": " + apiErr.Message
	}
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		res.Outcome = domain.OutcomeOK
	case resp.StatusCode == http.StatusGone, resp.StatusCode == http.StatusNotFound, resp.StatusCode == http.StatusUnauthorized:
		// 404 Unknown Webhook / 401 Invalid Webhook Token: the webhook was deleted or its token reset.
		res.Outcome, res.Disable = domain.OutcomeHTTPError, true
	case resp.StatusCode == http.StatusTooManyRequests:
		res.Outcome = domain.OutcomeHTTPError
		res.RetryAfter = max(time.Duration(apiErr.RetryAfter*float64(time.Second)), webhook.RetryAfter(resp.Header.Get("Retry-After")))
		res.RetryAfter = min(res.RetryAfter, time.Hour)
		res.Summary = "HTTP 429: rate limited, retry after " + res.RetryAfter.Round(time.Millisecond).String()
	default:
		res.Outcome = domain.OutcomeHTTPError
	}
	return res
}

// multipart streams payload_json and the file as multipart/form-data with an exact Content-Length:
// the parts around the file are rendered up front, the file itself is read from the blob store.
func (s *Sender) multipart(pl payload, f *File) (io.Reader, int64, string, func(), error) {
	sum, err := hex.DecodeString(f.SHA256)
	if err != nil || len(sum) != 32 || s.open == nil {
		return nil, 0, "", nil, errors.New("cannot locate the primary file")
	}
	js, err := json.Marshal(pl)
	if err != nil {
		return nil, 0, "", nil, errors.New("cannot encode message")
	}
	var head bytes.Buffer
	mw := multipart.NewWriter(&head)
	pw, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="payload_json"`},
		"Content-Type":        {"application/json"},
	})
	if err != nil {
		return nil, 0, "", nil, err
	}
	_, _ = pw.Write(js)
	if _, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {fmt.Sprintf(`form-data; name="files[0]"; filename="%s"`, escapeQuotes(f.Name))},
		"Content-Type":        {"application/octet-stream"},
	}); err != nil {
		return nil, 0, "", nil, err
	}
	// The closing boundary follows the file contents (what multipart.Writer.Close would write).
	tailBytes := []byte("\r\n--" + mw.Boundary() + "--\r\n")

	var key [32]byte
	copy(key[:], sum)
	file, err := s.open(key)
	if err != nil {
		return nil, 0, "", nil, errors.New("cannot open the primary file")
	}
	r := io.MultiReader(&head, io.LimitReader(file, f.Size), bytes.NewReader(tailBytes))
	return r, int64(head.Len()) + f.Size + int64(len(tailBytes)), mw.FormDataContentType(), func() { _ = file.Close() }, nil
}

var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"")

func escapeQuotes(s string) string { return quoteEscaper.Replace(s) }
