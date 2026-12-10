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

// HandshakeView is the one-time handshake response.
type HandshakeView struct {
	Project               ProjectView `json:"project"`
	Token                 string      `json:"token"`
	CredentialFile        string      `json:"credential_file"`
	CredentialFileContent string      `json:"credential_file_content"`
	GitignoreLine         string      `json:"gitignore_line"`
	NextSteps             string      `json:"next_steps"`
}

// HandshakeViewOf converts a handshake result.
func HandshakeViewOf(r service.HandshakeResult) HandshakeView {
	return HandshakeView{Project: ProjectViewOfProject(r.Project), Token: r.Token, CredentialFile: r.CredentialFile,
		CredentialFileContent: r.CredentialFileContent, GitignoreLine: r.GitignoreLine, NextSteps: r.NextSteps}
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
		w.Header().Set("Cache-Control", "no-store") // the response carries a secret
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
