package rest

import (
	"net/http"
	"strings"

	"publishermcp/internal/service"
)

type handshakeRequest struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
}

// HandshakeView is the handshake response: the project and what to do next.
type HandshakeView struct {
	Project   ProjectView `json:"project"`
	NextSteps string      `json:"next_steps"`
}

// HandshakeViewOf converts a handshake result.
func HandshakeViewOf(r service.HandshakeResult) HandshakeView {
	return HandshakeView{Project: ProjectViewOfProject(r.Project), NextSteps: r.NextSteps}
}

func (a *API) registerProjects() {
	a.HandleFunc("POST /api/v1/projects", func(w http.ResponseWriter, r *http.Request) error {
		var in handshakeRequest
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		res, err := a.deps.Handshake.Handshake(r.Context(), service.PrincipalFrom(r.Context()), service.HandshakeInput(in))
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusCreated, HandshakeViewOf(res))
		return nil
	})
}

// hasInclude reports whether ?include= (comma-separated) contains v.
func hasInclude(r *http.Request, v string) bool {
	for _, s := range strings.Split(r.URL.Query().Get("include"), ",") {
		if strings.TrimSpace(s) == v {
			return true
		}
	}
	return false
}
