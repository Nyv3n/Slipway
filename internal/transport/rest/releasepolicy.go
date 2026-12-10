package rest

import (
	"net/http"
	"time"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

// ReleasePolicyView is a project's release policy (FR-094).
type ReleasePolicyView struct {
	Trigger    string    `json:"trigger"`
	Channel    string    `json:"channel"`
	Review     bool      `json:"review"`
	Versioning string    `json:"versioning"`
	UpdatedAt  time.Time `json:"updated_at"`
	UpdatedBy  string    `json:"updated_by"`
}

// ReleasePolicyViewOf converts a policy.
func ReleasePolicyViewOf(p domain.ReleasePolicy) ReleasePolicyView {
	return ReleasePolicyView{Trigger: p.Trigger, Channel: p.Channel, Review: p.Review, Versioning: p.Versioning,
		UpdatedAt: p.UpdatedAt, UpdatedBy: p.UpdatedBy}
}

type releasePolicyResponse struct {
	Configured bool               `json:"configured"`
	Policy     *ReleasePolicyView `json:"policy,omitempty"`
}

func policyResponse(p domain.ReleasePolicy, ok bool) releasePolicyResponse {
	if !ok {
		return releasePolicyResponse{}
	}
	v := ReleasePolicyViewOf(p)
	return releasePolicyResponse{Configured: true, Policy: &v}
}

func (a *API) registerReleasePolicy() {
	svc := a.deps.ReleasePolicies
	a.HandleFunc("GET /api/v1/projects/{project}/release-policy", func(w http.ResponseWriter, r *http.Request) error {
		p, ok, err := svc.Get(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"))
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, policyResponse(p, ok))
		return nil
	})
	a.HandleFunc("PUT /api/v1/projects/{project}/release-policy", func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Trigger    string `json:"trigger"`
			Channel    string `json:"channel"`
			Review     bool   `json:"review"`
			Versioning string `json:"versioning"`
		}
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		p, err := svc.Set(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"),
			domain.ReleasePolicy{Trigger: in.Trigger, Channel: in.Channel, Review: in.Review, Versioning: in.Versioning})
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, policyResponse(p, true))
		return nil
	})
}
