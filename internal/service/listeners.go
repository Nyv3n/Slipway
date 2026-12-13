package service

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"slipway/internal/domain"
)

// ListenerStore persists listeners and deliveries (implemented by storage/sqlite.Listeners).
type ListenerStore interface {
	ListListeners(ctx context.Context) ([]domain.Listener, error)
	Listener(ctx context.Context, id int64) (domain.Listener, bool, error)
	CreateListener(ctx context.Context, l domain.Listener, audit domain.AuditEntry) (domain.Listener, error)
	UpdateListener(ctx context.Context, l domain.Listener, audit domain.AuditEntry) (bool, error)
	DeleteListener(ctx context.Context, id int64, audit domain.AuditEntry) (bool, error)
	ListDeliveries(ctx context.Context, listenerID, beforeID int64, limit int) ([]domain.Delivery, error)
	RetryDelivery(ctx context.Context, id int64, now time.Time, audit domain.AuditEntry) (domain.Delivery, bool, error)
}

// ListenerTester sends a synthetic test event right away (implemented by events.Dispatcher).
type ListenerTester interface {
	Test(ctx context.Context, l domain.Listener) (domain.DeliveryAttempt, error)
}

// ListenerDeps are the collaborators of the listener service.
type ListenerDeps struct {
	Store    ListenerStore
	Tester   ListenerTester
	Notifier Notifier
	// NewSecret creates a webhook signing secret; CheckSecret validates one supplied by the admin.
	NewSecret   func() (string, error)
	CheckSecret func(string) error
	// CheckTarget refuses target URLs the egress guard would never connect to (non-public addresses,
	// credentials in the URL); nil checks nothing beyond the URL rules.
	CheckTarget func(ctx context.Context, rawURL string) error
	Now         func() time.Time
	// Previewer and Samples render draft Discord messages; nil disables previews.
	Previewer ListenerPreviewer
	Samples   SampleEvents
}

// Listeners is the admin service for publish listeners.
type Listeners struct{ d ListenerDeps }

// NewListeners creates the service.
func NewListeners(d ListenerDeps) *Listeners {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Notifier == nil {
		d.Notifier = NopNotifier{}
	}
	return &Listeners{d: d}
}

// ListenerInput is a create or full update of a listener. On update, a nil URL or Secret keeps the
// stored value (responses only show masked values, so clients cannot send them back).
type ListenerInput struct {
	Name            string
	Kind            string // create only; a listener's kind cannot change
	Scope           string
	Enabled         *bool // default true
	IncludePrivate  bool  // global listeners: also events of private projects
	Filter          domain.ListenerFilter
	URL             *string
	Secret          *string // webhook: own whsec_ secret; "" removes signing
	RotateSecret    bool    // webhook: generate a new secret (returned once)
	AttachmentLimit int64
	PublicBaseURL   string
	Discord         *domain.DiscordFormat // Discord message format; nil = built-in
}

// ListenerResult is a stored listener plus, once, a newly generated or supplied secret.
type ListenerResult struct {
	Listener  domain.Listener
	NewSecret string
}

func (s *Listeners) apply(ctx context.Context, l *domain.Listener, in ListenerInput, creating bool) error {
	l.Name, l.Scope, l.Filter, l.IncludePrivate = in.Name, in.Scope, in.Filter, in.IncludePrivate
	l.Settings.AttachmentLimit = in.AttachmentLimit
	l.Settings.PublicBaseURL = strings.TrimRight(strings.TrimSpace(in.PublicBaseURL), "/")
	l.Settings.Discord = in.Discord
	if in.Enabled != nil {
		l.Enabled = *in.Enabled
	} else if creating {
		l.Enabled = true
	}
	if in.URL != nil {
		l.Settings.URL = strings.TrimSpace(*in.URL)
	}
	if err := domain.ValidateListener(l); err != nil {
		return err
	}
	if err := validateTarget(l.Kind, l.Settings.URL); err != nil {
		return err
	}
	if in.URL != nil && s.d.CheckTarget != nil {
		if err := s.d.CheckTarget(ctx, l.Settings.URL); err != nil {
			return domain.Invalid(domain.ProblemInvalidInput, domain.RuleListenerURL, "settings.url", MaskURL(l.Settings.URL),
				"url must reach a public address: "+err.Error()+". Deliveries never go to loopback, private, link-local or metadata addresses.")
		}
	}
	if err := validateLinks(l.Settings); err != nil {
		return err
	}
	if l.Kind != domain.ListenerWebhook {
		if in.Secret != nil && *in.Secret != "" || in.RotateSecret {
			return domain.Invalid(domain.ProblemInvalidInput, domain.RuleListenerKind, "settings.secret", "",
				"Only webhook listeners have a signing secret.")
		}
		l.Settings.Secret = ""
	}
	return nil
}

func (s *Listeners) secret(l *domain.Listener, in ListenerInput, creating bool) (string, error) {
	if l.Kind != domain.ListenerWebhook {
		return "", nil
	}
	switch {
	case in.Secret != nil && *in.Secret != "":
		if err := s.d.CheckSecret(*in.Secret); err != nil {
			return "", domain.Invalid(domain.ProblemInvalidInput, domain.RuleListenerSecret, "settings.secret", MaskSecret(*in.Secret),
				"secret must be whsec_ followed by base64 (Standard Webhooks). Omit it to have one generated.")
		}
		l.Settings.Secret = *in.Secret
		return l.Settings.Secret, nil
	case in.Secret != nil: // explicit empty: unsigned deliveries
		l.Settings.Secret = ""
		return "", nil
	case creating || in.RotateSecret:
		sec, err := s.d.NewSecret()
		if err != nil {
			return "", err
		}
		l.Settings.Secret = sec
		return sec, nil
	}
	return "", nil
}

func listenerAudit(p Principal, action string, l domain.Listener, now time.Time) domain.AuditEntry {
	return domain.AuditEntry{At: now, Actor: p.Actor(), Action: action, Target: "listener:" + strconv.FormatInt(l.ID, 10),
		Details: map[string]any{"name": l.Name, "kind": l.Kind, "scope": l.Scope, "enabled": l.Enabled, "include_private": l.IncludePrivate}}
}

// List returns all listeners (admin).
func (s *Listeners) List(ctx context.Context, p Principal) ([]domain.Listener, error) {
	if err := p.RequireAdmin(); err != nil {
		return nil, err
	}
	return s.d.Store.ListListeners(ctx)
}

// Get returns one listener (admin).
func (s *Listeners) Get(ctx context.Context, p Principal, id int64) (domain.Listener, error) {
	if err := p.RequireAdmin(); err != nil {
		return domain.Listener{}, err
	}
	return s.get(ctx, id)
}

func (s *Listeners) get(ctx context.Context, id int64) (domain.Listener, error) {
	l, ok, err := s.d.Store.Listener(ctx, id)
	if err != nil {
		return l, err
	}
	if !ok {
		return l, domain.NotFound("Listener " + strconv.FormatInt(id, 10) + " does not exist.")
	}
	return l, nil
}

// Create adds a listener (admin). A webhook gets a generated signing secret unless one is supplied;
// it is returned once and only masked afterwards.
func (s *Listeners) Create(ctx context.Context, p Principal, in ListenerInput) (ListenerResult, error) {
	if err := p.RequireAdmin(); err != nil {
		return ListenerResult{}, err
	}
	now := s.d.Now()
	l := domain.Listener{Kind: in.Kind, CreatedAt: now, UpdatedAt: now}
	if in.URL == nil {
		empty := ""
		in.URL = &empty
	}
	if err := s.apply(ctx, &l, in, true); err != nil {
		return ListenerResult{}, err
	}
	sec, err := s.secret(&l, in, true)
	if err != nil {
		return ListenerResult{}, err
	}
	l, err = s.d.Store.CreateListener(ctx, l, listenerAudit(p, "listener.create", l, now))
	return ListenerResult{Listener: l, NewSecret: sec}, err
}

// Update replaces a listener's configuration (admin).
func (s *Listeners) Update(ctx context.Context, p Principal, id int64, in ListenerInput) (ListenerResult, error) {
	if err := p.RequireAdmin(); err != nil {
		return ListenerResult{}, err
	}
	l, err := s.get(ctx, id)
	if err != nil {
		return ListenerResult{}, err
	}
	if in.Kind != "" && in.Kind != l.Kind {
		return ListenerResult{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleListenerKind, "kind", in.Kind,
			"A listener's kind cannot change; create a new listener instead.")
	}
	if err := s.apply(ctx, &l, in, false); err != nil {
		return ListenerResult{}, err
	}
	sec, err := s.secret(&l, in, false)
	if err != nil {
		return ListenerResult{}, err
	}
	l.UpdatedAt = s.d.Now()
	ok, err := s.d.Store.UpdateListener(ctx, l, listenerAudit(p, "listener.update", l, l.UpdatedAt))
	if err != nil {
		return ListenerResult{}, err
	}
	if !ok {
		return ListenerResult{}, domain.NotFound("Listener " + strconv.FormatInt(id, 10) + " does not exist.")
	}
	l, err = s.get(ctx, id) // cursor may have moved
	if l.Enabled {
		s.d.Notifier.Notify()
	}
	return ListenerResult{Listener: l, NewSecret: sec}, err
}

// Delete removes a listener and its delivery log (admin).
func (s *Listeners) Delete(ctx context.Context, p Principal, id int64) error {
	if err := p.RequireAdmin(); err != nil {
		return err
	}
	l, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	ok, err := s.d.Store.DeleteListener(ctx, id, listenerAudit(p, "listener.delete", l, s.d.Now()))
	if err == nil && !ok {
		err = domain.NotFound("Listener " + strconv.FormatInt(id, 10) + " does not exist.")
	}
	return err
}

// DeliveryPage is one page of a delivery log, newest first.
type DeliveryPage struct {
	Items      []domain.Delivery
	NextBefore int64 // 0 = no more
}

// Deliveries returns a listener's delivery log with recent attempts (admin).
func (s *Listeners) Deliveries(ctx context.Context, p Principal, id, beforeID int64, limit int) (DeliveryPage, error) {
	if err := p.RequireAdmin(); err != nil {
		return DeliveryPage{}, err
	}
	limit, err := pageLimit(limit)
	if err != nil {
		return DeliveryPage{}, err
	}
	if _, err := s.get(ctx, id); err != nil {
		return DeliveryPage{}, err
	}
	items, err := s.d.Store.ListDeliveries(ctx, id, beforeID, limit+1)
	if err != nil {
		return DeliveryPage{}, err
	}
	page := DeliveryPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		page.NextBefore = page.Items[limit-1].ID
	}
	return page, nil
}

// Retry re-triggers a failed or waiting delivery now (admin).
func (s *Listeners) Retry(ctx context.Context, p Principal, deliveryID int64) (domain.Delivery, error) {
	if err := p.RequireAdmin(); err != nil {
		return domain.Delivery{}, err
	}
	now := s.d.Now()
	d, ok, err := s.d.Store.RetryDelivery(ctx, deliveryID, now, domain.AuditEntry{At: now, Actor: p.Actor(),
		Action: "delivery.retry", Target: "delivery:" + strconv.FormatInt(deliveryID, 10)})
	if err != nil {
		return d, err
	}
	if !ok {
		return d, domain.NotFound("Delivery " + strconv.FormatInt(deliveryID, 10) + " does not exist.")
	}
	s.d.Notifier.Notify()
	return d, nil
}

// Test sends a synthetic slipway.test event to the listener now and reports the attempt; nothing
// is stored in the delivery log (admin).
func (s *Listeners) Test(ctx context.Context, p Principal, id int64) (domain.DeliveryAttempt, error) {
	if err := p.RequireAdmin(); err != nil {
		return domain.DeliveryAttempt{}, err
	}
	l, err := s.get(ctx, id)
	if err != nil {
		return domain.DeliveryAttempt{}, err
	}
	return s.d.Tester.Test(ctx, l)
}

var discordHosts = map[string]bool{"discord.com": true, "discordapp.com": true, "canary.discord.com": true, "ptb.discord.com": true}

// validateTarget checks a listener's target URL: http(s) without credentials for webhooks; an https
// Discord webhook URL for Discord listeners.
func validateTarget(kind, raw string) error {
	invalid := func(detail string) error {
		return domain.Invalid(domain.ProblemInvalidInput, domain.RuleListenerURL, "settings.url", MaskURL(raw), detail)
	}
	if raw == "" {
		return invalid("url is required: the address events are delivered to.")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return invalid("url must be an absolute http(s) URL without credentials or fragment.")
	}
	switch kind {
	case domain.ListenerDiscord:
		if u.Scheme != "https" || !discordHosts[strings.ToLower(u.Hostname())] || !strings.HasPrefix(u.Path, "/api/webhooks/") {
			return invalid("url must be a Discord webhook URL: https://discord.com/api/webhooks/<id>/<token> " +
				"(channel settings → Integrations → Webhooks → Copy Webhook URL).")
		}
	default:
		if u.Scheme != "https" && u.Scheme != "http" {
			return invalid("url must use http or https.")
		}
	}
	return nil
}

// MaskURL shows scheme and host of a target URL and only the last 4 characters of the rest, which
// for Discord is the webhook token.
func MaskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "…"
	}
	rest := strings.TrimPrefix(raw, u.Scheme+"://"+u.Host)
	if r := []rune(rest); len(r) > 4 {
		rest = "/…" + string(r[len(r)-4:])
	}
	return u.Scheme + "://" + u.Host + rest
}

// MaskSecret shows only the prefix and the last 4 characters of a secret.
func MaskSecret(s string) string {
	if s == "" {
		return ""
	}
	prefix, body, ok := strings.Cut(s, "_")
	if !ok {
		prefix, body = "", s
	} else {
		prefix += "_"
	}
	if r := []rune(body); len(r) > 4 {
		return prefix + "…" + string(r[len(r)-4:])
	}
	return prefix + "…"
}
