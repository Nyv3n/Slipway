package rest

import (
	"encoding/json"
	"net/http"
	"time"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

// uploadReadTimeout bounds one upload stream (no global server read timeout exists).
const uploadReadTimeout = time.Hour

// DeclaredFileInput is one file of a prepare request (REST and MCP).
type DeclaredFileInput struct {
	Name        string `json:"name"`
	Role        string `json:"role"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	ContentType string `json:"content_type,omitempty"`
	PathHint    string `json:"path_hint,omitempty"`
}

// PrepareFiles converts declared files for the publish service.
func PrepareFiles(in []DeclaredFileInput) []service.PrepareFile {
	out := make([]service.PrepareFile, len(in))
	for i, f := range in {
		out[i] = service.PrepareFile{PathHint: f.PathHint, DeclaredFile: domain.DeclaredFile{
			Name: f.Name, Role: f.Role, Size: f.Size, SHA256: f.SHA256, ContentType: f.ContentType}}
	}
	return out
}

// PrepareView tells the agent where and how to upload.
type PrepareView struct {
	SessionID string           `json:"session_id"`
	ExpiresAt time.Time        `json:"expires_at"`
	Uploads   []UploadLinkView `json:"uploads"`
}

// UploadLinkView is one upload link.
type UploadLinkView struct {
	Name     string            `json:"name"`
	URL      string            `json:"url"`
	Method   string            `json:"method"`
	Headers  map[string]string `json:"headers"`
	Commands map[string]string `json:"commands"`
}

// PrepareViewOf converts a prepare result.
func PrepareViewOf(r service.PrepareResult) PrepareView {
	v := PrepareView{SessionID: r.SessionID, ExpiresAt: r.ExpiresAt, Uploads: make([]UploadLinkView, len(r.Uploads))}
	for i, u := range r.Uploads {
		v.Uploads[i] = UploadLinkView{Name: u.Name, URL: u.URL, Method: u.Method, Headers: u.Headers,
			Commands: map[string]string{"curl": u.Commands.Curl, "powershell": u.Commands.PowerShell}}
	}
	return v
}

// RequestBaseURL is the base URL for links given to the caller of r (see service.BaseURL).
func RequestBaseURL(configured string, r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return service.BaseURL(configured, scheme, r.Host)
}

type commitRequest struct {
	Version   string          `json:"version"`
	Changelog json.RawMessage `json:"changelog"`
	Source    *SourceView     `json:"source"`
}

// SourceOf normalizes an optional source given with a commit.
func SourceOf(s *SourceView) (domain.Source, error) {
	if s == nil {
		return domain.Source{}, nil
	}
	return domain.NormalizeSource(s.Commit, s.Dirty)
}

func (a *API) registerPublish() {
	a.HandleFunc("POST /api/v1/projects/{project}/uploads", func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Files []DeclaredFileInput `json:"files"`
		}
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		res, err := a.deps.Publish.Prepare(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"),
			PrepareFiles(in.Files), RequestBaseURL(a.deps.PublicBaseURL, r))
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store") // upload links carry a token
		WriteJSON(w, http.StatusCreated, PrepareViewOf(res))
		return nil
	})

	a.HandleFunc("PUT /api/v1/uploads/{session}/files/{file}", func(w http.ResponseWriter, r *http.Request) error {
		if r.ContentLength < 0 {
			return domain.Invalid(domain.ProblemInvalidInput, "upload.content_length", "Content-Length", "",
				"Uploads need a Content-Length header; send the file as the raw request body (curl --data-binary @file).")
		}
		_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadReadTimeout))
		res, err := a.deps.Publish.Upload(r.Context(), r.PathValue("session"), r.PathValue("file"), r.URL.Query().Get("t"), r.Body)
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, map[string]any{"name": res.Name, "size": res.Size, "sha256": res.SHA256, "deduplicated": !res.Created})
		return nil
	})

	a.HandleFunc("DELETE /api/v1/uploads/{session}", func(w http.ResponseWriter, r *http.Request) error {
		if err := a.deps.Publish.Abort(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("session")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})

	a.HandleFunc("POST /api/v1/uploads/{session}/commit", func(w http.ResponseWriter, r *http.Request) error {
		var in commitRequest
		if err := DecodeJSON(w, r, &in); err != nil {
			return err
		}
		cl, err := domain.ParseChangelog(in.Changelog)
		if err != nil {
			return err
		}
		src, err := SourceOf(in.Source)
		if err != nil {
			return err
		}
		rec, err := a.deps.Publish.Commit(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("session"), in.Version, cl, src)
		if err != nil {
			return err
		}
		view := VersionViewOf(rec, true)
		w.Header().Set("Location", view.APIPath)
		WriteJSON(w, http.StatusCreated, map[string]any{"version": view, "url": RequestBaseURL(a.deps.PublicBaseURL, r) + view.WebPath})
		return nil
	})
}
