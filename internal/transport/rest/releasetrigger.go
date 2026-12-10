package rest

import (
	"net/http"
	"time"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

// ReleaseTriggerView is an entry of the release trigger catalog (FR-098).
type ReleaseTriggerView struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Builtin     bool       `json:"builtin"`
	CreatedBy   string     `json:"created_by"`
	CreatedAt   *time.Time `json:"created_at"`
	UpdatedBy   string     `json:"updated_by"`
	UpdatedAt   *time.Time `json:"updated_at"`
	UsedBy      []string   `json:"used_by"`
}

// ReleaseTriggerViewOf converts a catalog entry.
func ReleaseTriggerViewOf(t domain.ReleaseTrigger) ReleaseTriggerView {
	v := ReleaseTriggerView{Name: t.Name, Description: t.Description, Builtin: t.Builtin, CreatedBy: t.CreatedBy,
		UpdatedBy: t.UpdatedBy, UsedBy: t.UsedBy}
	if v.UsedBy == nil {
		v.UsedBy = []string{}
	}
	if !t.Builtin {
		ca, ua := t.CreatedAt, t.UpdatedAt
		v.CreatedAt, v.UpdatedAt = &ca, &ua
	}
	return v
}

// ReleaseTriggerViews converts the catalog.
func ReleaseTriggerViews(ts []domain.ReleaseTrigger) []ReleaseTriggerView {
	out := make([]ReleaseTriggerView, len(ts))
	for i, t := range ts {
		out[i] = ReleaseTriggerViewOf(t)
	}
	return out
}

func (a *API) registerReleaseTriggers() {
	svc := a.deps.ReleaseTriggers
	a.HandleFunc("GET /api/v1/release-triggers", func(w http.ResponseWriter, r *http.Request) error {
		ts, err := svc.List(r.Context(), service.PrincipalFrom(r.Context()))
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, ListView[ReleaseTriggerView]{Items: ReleaseTriggerViews(ts)})
		return nil
	})
	a.HandleFunc("POST /api/v1/release-triggers", func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		t, err := svc.Add(r.Context(), service.PrincipalFrom(r.Context()), in.Name, in.Description)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusCreated, ReleaseTriggerViewOf(t))
		return nil
	})
	a.HandleFunc("PATCH /api/v1/release-triggers/{name}", func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Description string `json:"description"`
		}
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		name := r.PathValue("name")
		if err := svc.UpdateDescription(r.Context(), service.PrincipalFrom(r.Context()), name, in.Description); err != nil {
			return err
		}
		ts, err := svc.List(r.Context(), service.PrincipalFrom(r.Context()))
		if err != nil {
			return err
		}
		for _, t := range ts {
			if t.Name == domain.NormalizeTriggerName(name) {
				WriteJSON(w, http.StatusOK, ReleaseTriggerViewOf(t))
				return nil
			}
		}
		return domain.NotFound("Release trigger '" + name + "' does not exist.")
	})
	a.HandleFunc("DELETE /api/v1/release-triggers/{name}", func(w http.ResponseWriter, r *http.Request) error {
		if err := svc.Delete(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("name")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}
