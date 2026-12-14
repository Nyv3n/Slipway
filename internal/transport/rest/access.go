package rest

import (
	"net/http"
	"strconv"
	"time"

	"slipway/internal/domain"
	"slipway/internal/service"
)

// ProjectRefView names a project.
type ProjectRefView struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

// MemberView is a project member or pending invitation.
type MemberView struct {
	ID        int64      `json:"id"`
	Email     string     `json:"email"`
	Name      string     `json:"name"`
	Role      string     `json:"role"`
	Pending   bool       `json:"pending"`
	Disabled  bool       `json:"disabled"`
	AddedBy   string     `json:"added_by"`
	AddedAt   time.Time  `json:"added_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// MemberCandidateView is a person who can be added as a member; name is empty before the first sign-in.
type MemberCandidateView struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// MemberInput adds a member; MemberPatchInput changes a role.
type MemberInput struct {
	Email string `json:"email"`
	Role  string `json:"role"`
	// AllowSignIn also puts the email on the sign-in allow-list (admins only).
	AllowSignIn bool `json:"allow_sign_in"`
}

// MemberPatchInput changes a member's role.
type MemberPatchInput struct {
	Role string `json:"role"`
}

// DeployTokenView is a deploy token without its secret.
type DeployTokenView struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"`
	Scope      string     `json:"scope"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// DeployTokenInput creates a deploy token.
type DeployTokenInput struct {
	Name          string `json:"name"`
	Scope         string `json:"scope"`
	ExpiresInDays int    `json:"expires_in_days"`
}

// NewDeployTokenView is a created token with its secret, shown once.
type NewDeployTokenView struct {
	DeployTokenView
	Token string `json:"token"`
}

func memberView(m domain.Member) MemberView {
	return MemberView{ID: m.ID, Email: m.Email, Name: m.Name, Role: string(m.Role), Pending: m.Pending(), Disabled: m.Disabled,
		AddedBy: m.AddedBy, AddedAt: m.AddedAt, ExpiresAt: optTime(m.ExpiresAt)}
}

func deployTokenView(t domain.DeployToken) DeployTokenView {
	return DeployTokenView{ID: t.ID, Name: t.Name, Hint: t.Hint, Scope: t.Scope, CreatedBy: t.CreatorName,
		CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt, LastUsedAt: optTime(t.LastUsedAt)}
}

func (a *API) registerAccounts() {
	svc := a.deps.Accounts
	a.HandleFunc("GET /api/v1/users/orphaned-projects", func(w http.ResponseWriter, r *http.Request) error {
		list, err := svc.Orphaned(r.Context(), service.PrincipalFrom(r.Context()))
		if err != nil {
			return err
		}
		items := make([]ProjectRefView, len(list))
		for i, p := range list {
			items[i] = ProjectRefView{Name: p.Name, DisplayName: p.DisplayName}
		}
		WriteJSON(w, http.StatusOK, ListView[ProjectRefView]{Items: items})
		return nil
	})
}

func (a *API) registerAccess() {
	svc := a.deps.Access
	a.HandleFunc("GET /api/v1/projects/{project}/members", func(w http.ResponseWriter, r *http.Request) error {
		list, err := svc.Members(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"))
		if err != nil {
			return err
		}
		items := make([]MemberView, len(list))
		for i, m := range list {
			items[i] = memberView(m)
		}
		WriteJSON(w, http.StatusOK, ListView[MemberView]{Items: items})
		return nil
	})
	a.HandleFunc("GET /api/v1/projects/{project}/member-candidates", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		in := service.CandidateQuery{Query: q.Get("q"), Cursor: q.Get("cursor"), Limit: 10}
		if l := q.Get("limit"); l != "" {
			n, err := strconv.Atoi(l)
			if err != nil {
				return domain.Invalid(domain.ProblemInvalidInput, "page.limit", "limit", l, "limit must be a number between 1 and 50, e.g. limit=10.")
			}
			in.Limit = n
		}
		page, err := svc.MemberCandidates(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), in)
		if err != nil {
			return err
		}
		out := ListView[MemberCandidateView]{Items: make([]MemberCandidateView, len(page.Items))}
		for i, c := range page.Items {
			out.Items[i] = MemberCandidateView(c)
		}
		if page.NextCursor != "" {
			out.NextCursor = &page.NextCursor
		}
		WriteJSON(w, http.StatusOK, out)
		return nil
	})
	a.HandleFunc("POST /api/v1/projects/{project}/members", func(w http.ResponseWriter, r *http.Request) error {
		var in MemberInput
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		m, err := svc.AddMember(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), in.Email, domain.Role(in.Role), in.AllowSignIn)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusCreated, memberView(m))
		return nil
	})
	a.HandleFunc("PATCH /api/v1/projects/{project}/members/{member}", func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "member", "Member")
		if err != nil {
			return err
		}
		var in MemberPatchInput
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		m, err := svc.UpdateMember(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), id, domain.Role(in.Role))
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, memberView(m))
		return nil
	})
	a.HandleFunc("DELETE /api/v1/projects/{project}/members/{member}", func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "member", "Member")
		if err != nil {
			return err
		}
		if err := svc.RemoveMember(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	a.HandleFunc("GET /api/v1/projects/{project}/deploy-tokens", func(w http.ResponseWriter, r *http.Request) error {
		list, err := svc.DeployTokens(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"))
		if err != nil {
			return err
		}
		items := make([]DeployTokenView, len(list))
		for i, t := range list {
			items[i] = deployTokenView(t)
		}
		WriteJSON(w, http.StatusOK, ListView[DeployTokenView]{Items: items})
		return nil
	})
	a.HandleFunc("POST /api/v1/projects/{project}/deploy-tokens", func(w http.ResponseWriter, r *http.Request) error {
		var in DeployTokenInput
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		t, plain, err := svc.CreateDeployToken(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), in.Name, in.Scope, in.ExpiresInDays)
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store") // carries a secret
		WriteJSON(w, http.StatusCreated, NewDeployTokenView{DeployTokenView: deployTokenView(t), Token: plain})
		return nil
	})
	a.HandleFunc("DELETE /api/v1/projects/{project}/deploy-tokens/{id}", func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", "Deploy token")
		if err != nil {
			return err
		}
		if err := svc.RevokeDeployToken(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
}
