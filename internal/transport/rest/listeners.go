package rest

import (
	"net/http"
	"strconv"
	"time"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

// ListenerFilterView is a listener's event filter; empty lists match everything.
type ListenerFilterView struct {
	Types    []string `json:"types"`
	Projects []string `json:"projects"`
	Channels []string `json:"channels"`
}

// ListenerSettingsView shows settings with the target URL and secret masked (FR-079).
type ListenerSettingsView struct {
	URL             string                `json:"url"` // masked
	SecretSet       bool                  `json:"secret_set"`
	SecretHint      string                `json:"secret_hint,omitempty"`
	AttachmentLimit int64                 `json:"attachment_limit"`
	PublicBaseURL   string                `json:"public_base_url"`
	Discord         *domain.DiscordFormat `json:"discord,omitempty"` // message format (FR-092); absent = built-in
}

// ListenerView is a listener as returned by the API.
type ListenerView struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Scope   string `json:"scope"`
	Enabled bool   `json:"enabled"`
	// IncludePrivate: a global listener also receives events of private projects.
	IncludePrivate bool                 `json:"include_private"`
	Filter         ListenerFilterView   `json:"filter"`
	Settings       ListenerSettingsView `json:"settings"`
	Cursor         int64                `json:"cursor"`
	CreatedAt      time.Time            `json:"created_at"`
	UpdatedAt      time.Time            `json:"updated_at"`
	// Secret is the full signing secret, present only in the response that created or rotated it.
	Secret string `json:"secret,omitempty"`
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ListenerViewOf converts a listener, masking its secrets.
func ListenerViewOf(l domain.Listener) ListenerView {
	limit := l.Settings.AttachmentLimit
	if l.Kind == domain.ListenerDiscord && limit == 0 {
		limit = domain.DefaultAttachmentLimit
	}
	return ListenerView{
		ID: l.ID, Name: l.Name, Kind: l.Kind, Scope: l.Scope, Enabled: l.Enabled, IncludePrivate: l.IncludePrivate, Cursor: l.Cursor,
		Filter: ListenerFilterView{Types: orEmpty(l.Filter.Types), Projects: orEmpty(l.Filter.Projects), Channels: orEmpty(l.Filter.Channels)},
		Settings: ListenerSettingsView{URL: service.MaskURL(l.Settings.URL), SecretSet: l.Settings.Secret != "",
			SecretHint: service.MaskSecret(l.Settings.Secret), AttachmentLimit: limit, PublicBaseURL: l.Settings.PublicBaseURL,
			Discord: l.Settings.Discord},
		CreatedAt: l.CreatedAt, UpdatedAt: l.UpdatedAt,
	}
}

// ListenerInputView is the body of POST /listeners and PUT /listeners/{id}.
type ListenerInputView struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Scope   string `json:"scope"`
	Enabled *bool  `json:"enabled"`
	// IncludePrivate: a global listener also receives events of private projects.
	IncludePrivate bool               `json:"include_private"`
	Filter         ListenerFilterView `json:"filter"`
	Settings       struct {
		URL             *string               `json:"url"`    // omit on update to keep
		Secret          *string               `json:"secret"` // omit to keep (generated on create); "" = unsigned
		RotateSecret    bool                  `json:"rotate_secret"`
		AttachmentLimit int64                 `json:"attachment_limit"`
		PublicBaseURL   string                `json:"public_base_url"`
		Discord         *domain.DiscordFormat `json:"discord"` // nil = built-in messages
	} `json:"settings"`
}

func (in ListenerInputView) toService() service.ListenerInput {
	return service.ListenerInput{
		Name: in.Name, Kind: in.Kind, Scope: in.Scope, Enabled: in.Enabled, IncludePrivate: in.IncludePrivate,
		Filter: domain.ListenerFilter{Types: in.Filter.Types, Projects: in.Filter.Projects, Channels: in.Filter.Channels},
		URL:    in.Settings.URL, Secret: in.Settings.Secret, RotateSecret: in.Settings.RotateSecret,
		AttachmentLimit: in.Settings.AttachmentLimit, PublicBaseURL: in.Settings.PublicBaseURL, Discord: in.Settings.Discord,
	}
}

// previewRequest is the body of POST /listeners/preview (FR-093).
type previewRequest struct {
	Scope     string `json:"scope"`
	EventType string `json:"event_type"`
	Settings  struct {
		AttachmentLimit int64                 `json:"attachment_limit"`
		PublicBaseURL   string                `json:"public_base_url"`
		Discord         *domain.DiscordFormat `json:"discord"`
	} `json:"settings"`
}

// PreviewEmbedView is a previewed embed.
type PreviewEmbedView struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
	Color       int    `json:"color"`
	Footer      string `json:"footer,omitempty"`
}

// PreviewFileView is a previewed attachment.
type PreviewFileView struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// PreviewMessageView is one previewed Discord message.
type PreviewMessageView struct {
	Content    string            `json:"content"`
	Username   string            `json:"username,omitempty"`
	AvatarURL  string            `json:"avatar_url,omitempty"`
	Embed      *PreviewEmbedView `json:"embed,omitempty"`
	Attachment *PreviewFileView  `json:"attachment,omitempty"`
}

// PreviewView is the response of POST /listeners/preview.
type PreviewView struct {
	Sample   string               `json:"sample"`
	Messages []PreviewMessageView `json:"messages"`
}

// PreviewViewOf converts a rendered preview.
func PreviewViewOf(p service.ListenerPreview) PreviewView {
	out := PreviewView{Sample: p.Sample, Messages: make([]PreviewMessageView, len(p.Messages))}
	for i, m := range p.Messages {
		v := PreviewMessageView{Content: m.Content, Username: m.Username, AvatarURL: m.AvatarURL}
		if m.Embed != nil {
			v.Embed = &PreviewEmbedView{Title: m.Embed.Title, Description: m.Embed.Description, URL: m.Embed.URL,
				Color: m.Embed.Color, Footer: m.Embed.Footer}
		}
		if m.Attachment != nil {
			v.Attachment = &PreviewFileView{Name: m.Attachment.Name, Size: m.Attachment.Size}
		}
		out.Messages[i] = v
	}
	return out
}

// AttemptView is one delivery attempt.
type AttemptView struct {
	At         time.Time `json:"at"`
	DurationMS int64     `json:"duration_ms"`
	Outcome    string    `json:"outcome"`
	HTTPStatus int       `json:"http_status,omitempty"`
	Summary    string    `json:"summary"`
}

// AttemptViewOf converts an attempt.
func AttemptViewOf(a domain.DeliveryAttempt) AttemptView {
	return AttemptView{At: a.At, DurationMS: a.Duration.Milliseconds(), Outcome: a.Outcome, HTTPStatus: a.HTTPStatus, Summary: a.Summary}
}

// DeliveryEventView identifies the event of a delivery.
type DeliveryEventView struct {
	Position   int64     `json:"position"`
	ID         string    `json:"id"`
	Type       string    `json:"type"`
	Project    string    `json:"project"`
	Version    string    `json:"version,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
}

// DeliveryView is one entry of a delivery log.
type DeliveryView struct {
	ID            int64             `json:"id"`
	ListenerID    int64             `json:"listener_id"`
	Event         DeliveryEventView `json:"event"`
	Status        string            `json:"status"`
	Attempts      int               `json:"attempts"`
	NextAttemptAt *time.Time        `json:"next_attempt_at,omitempty"` // pending only
	ConfirmedAt   *time.Time        `json:"confirmed_at,omitempty"`
	Progress      string            `json:"progress,omitempty"`
	LastError     string            `json:"last_error,omitempty"`
	Recent        []AttemptView     `json:"recent_attempts"`
}

// DeliveryViewOf converts a delivery.
func DeliveryViewOf(d domain.Delivery) DeliveryView {
	v := DeliveryView{ID: d.ID, ListenerID: d.ListenerID, Status: d.Status, Attempts: d.Attempts, Progress: d.Progress,
		LastError: d.LastError, Recent: make([]AttemptView, len(d.Recent)),
		Event: DeliveryEventView{Position: d.Event.Position, ID: d.Event.ID, Type: d.Event.Type, Project: d.Event.Project,
			Version: d.Event.Version, OccurredAt: d.Event.OccurredAt}}
	if d.Status == domain.DeliveryPending {
		t := d.NextAttemptAt
		v.NextAttemptAt = &t
	}
	if !d.ConfirmedAt.IsZero() {
		t := d.ConfirmedAt
		v.ConfirmedAt = &t
	}
	for i, a := range d.Recent {
		v.Recent[i] = AttemptViewOf(a)
	}
	return v
}

func pathID(r *http.Request, name, what string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id < 1 {
		return 0, domain.NotFound(what + " " + strconv.Quote(r.PathValue(name)) + " does not exist.")
	}
	return id, nil
}

// ListenerPath is the API path of a listener.
func ListenerPath(id int64) string { return "/api/v1/listeners/" + strconv.FormatInt(id, 10) }

func (a *API) registerListeners() {
	svc := a.deps.Listeners
	a.HandleFunc("GET /api/v1/listeners", func(w http.ResponseWriter, r *http.Request) error {
		ls, err := svc.List(r.Context(), service.PrincipalFrom(r.Context()))
		if err != nil {
			return err
		}
		out := ListView[ListenerView]{Items: make([]ListenerView, len(ls))}
		for i, l := range ls {
			out.Items[i] = ListenerViewOf(l)
		}
		WriteJSON(w, http.StatusOK, out)
		return nil
	})

	a.HandleFunc("POST /api/v1/listeners", func(w http.ResponseWriter, r *http.Request) error {
		if err := service.PrincipalFrom(r.Context()).RequireAdmin(); err != nil {
			return err
		}
		var in ListenerInputView
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		res, err := svc.Create(r.Context(), service.PrincipalFrom(r.Context()), in.toService())
		if err != nil {
			return err
		}
		v := ListenerViewOf(res.Listener)
		v.Secret = res.NewSecret
		w.Header().Set("Location", ListenerPath(v.ID))
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusCreated, v)
		return nil
	})

	a.HandleFunc("GET /api/v1/listeners/{id}", func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", "Listener")
		if err != nil {
			return err
		}
		l, err := svc.Get(r.Context(), service.PrincipalFrom(r.Context()), id)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, ListenerViewOf(l))
		return nil
	})

	a.HandleFunc("PUT /api/v1/listeners/{id}", func(w http.ResponseWriter, r *http.Request) error {
		if err := service.PrincipalFrom(r.Context()).RequireAdmin(); err != nil {
			return err
		}
		id, err := pathID(r, "id", "Listener")
		if err != nil {
			return err
		}
		var in ListenerInputView
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		res, err := svc.Update(r.Context(), service.PrincipalFrom(r.Context()), id, in.toService())
		if err != nil {
			return err
		}
		v := ListenerViewOf(res.Listener)
		v.Secret = res.NewSecret
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusOK, v)
		return nil
	})

	a.HandleFunc("DELETE /api/v1/listeners/{id}", func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", "Listener")
		if err != nil {
			return err
		}
		if err := svc.Delete(r.Context(), service.PrincipalFrom(r.Context()), id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})

	a.HandleFunc("GET /api/v1/listeners/{id}/deliveries", func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", "Listener")
		if err != nil {
			return err
		}
		before, err := queryInt(r, "cursor", 0)
		if err != nil {
			return err
		}
		limit, err := queryInt(r, "limit", 0)
		if err != nil {
			return err
		}
		page, err := svc.Deliveries(r.Context(), service.PrincipalFrom(r.Context()), id, int64(before), limit)
		if err != nil {
			return err
		}
		out := ListView[DeliveryView]{Items: make([]DeliveryView, len(page.Items))}
		for i, d := range page.Items {
			out.Items[i] = DeliveryViewOf(d)
		}
		if page.NextBefore > 0 {
			c := strconv.FormatInt(page.NextBefore, 10)
			out.NextCursor = &c
		}
		w.Header().Set("Cache-Control", "no-cache")
		WriteJSON(w, http.StatusOK, out)
		return nil
	})

	a.HandleFunc("POST /api/v1/deliveries/{id}/retry", func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", "Delivery")
		if err != nil {
			return err
		}
		d, err := svc.Retry(r.Context(), service.PrincipalFrom(r.Context()), id)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusAccepted, DeliveryViewOf(d))
		return nil
	})

	a.HandleFunc("POST /api/v1/listeners/preview", func(w http.ResponseWriter, r *http.Request) error {
		var in previewRequest
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		pv, err := svc.Preview(r.Context(), service.PrincipalFrom(r.Context()), service.ListenerInput{
			Scope: in.Scope, AttachmentLimit: in.Settings.AttachmentLimit, PublicBaseURL: in.Settings.PublicBaseURL,
			Discord: in.Settings.Discord,
		}, in.EventType)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, PreviewViewOf(pv))
		return nil
	})
	a.HandleFunc("POST /api/v1/listeners/{id}/test", func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", "Listener")
		if err != nil {
			return err
		}
		at, err := svc.Test(r.Context(), service.PrincipalFrom(r.Context()), id)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, AttemptViewOf(at))
		return nil
	})
}
