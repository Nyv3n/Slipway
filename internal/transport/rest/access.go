package rest

import (
	"net/http"
	"time"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

// MeView is the signed-in person (GET /me).
type MeView struct {
	ID    int64             `json:"id"`
	Email string            `json:"email"`
	Name  string            `json:"name"`
	Admin bool              `json:"admin"`
	Roles map[string]string `json:"roles"` // project name → maintainer|viewer
}

// AccountView is an account in the admin list.
type AccountView struct {
	ID          int64      `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	Admin       bool       `json:"admin"`
	Disabled    bool       `json:"disabled"`
	CreatedAt   time.Time  `json:"created_at"`
	LastLoginAt time.Time  `json:"last_login_at"`
	DisabledAt  *time.Time `json:"disabled_at,omitempty"`
}

// AccountPatchInput grants or removes admin and disables or enables an account.
type AccountPatchInput struct {
	Admin    *bool `json:"admin"`
	Disabled *bool `json:"disabled"`
}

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

// MemberInput adds a member; MemberPatchInput changes a role.
type MemberInput struct {
	Email string `json:"email"`
	Role  string `json:"role"`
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

func accountView(a domain.Account) AccountView {
	return AccountView{ID: a.ID, Email: a.Email, Name: a.Name, Admin: a.Admin, Disabled: a.Disabled(),
		CreatedAt: a.CreatedAt, LastLoginAt: a.LastLoginAt, DisabledAt: optTime(a.DisabledAt)}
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
	a.HandleFunc("GET /api/v1/me", func(w http.ResponseWriter, r *http.Request) error {
		me, err := svc.Me(r.Context(), service.PrincipalFrom(r.Context()))
		if err != nil {
			return err
		}
		roles := make(map[string]string, len(me.Roles))
		for p, role := range me.Roles {
			roles[p] = string(role)
		}
		WriteJSON(w, http.StatusOK, MeView{ID: me.Account.ID, Email: me.Account.Email, Name: me.Account.Name, Admin: me.Account.Admin, Roles: roles})
		return nil
	})
	a.HandleFunc("GET /api/v1/users", func(w http.ResponseWriter, r *http.Request) error {
		list, err := svc.List(r.Context(), service.PrincipalFrom(r.Context()))
		if err != nil {
			return err
		}
		items := make([]AccountView, len(list))
		for i, acc := range list {
			items[i] = accountView(acc)
		}
		WriteJSON(w, http.StatusOK, ListView[AccountView]{Items: items})
		return nil
	})
	a.HandleFunc("PATCH /api/v1/users/{id}", func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id", "Account")
		if err != nil {
			return err
		}
		var in AccountPatchInput
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		acc, err := svc.Update(r.Context(), service.PrincipalFrom(r.Context()), id, in.Admin, in.Disabled)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, accountView(acc))
		return nil
	})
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
	a.HandleFunc("POST /api/v1/projects/{project}/members", func(w http.ResponseWriter, r *http.Request) error {
		var in MemberInput
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		m, err := svc.AddMember(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), in.Email, domain.Role(in.Role))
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
