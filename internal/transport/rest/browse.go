package rest

import (
	"encoding/base64"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"slipway/internal/domain"
	"slipway/internal/service"
)

func (a *API) registerBrowse() {
	a.HandleFunc("GET /api/v1/projects", func(w http.ResponseWriter, r *http.Request) error {
		list, err := a.deps.Browse.ListProjects(r.Context(), service.PrincipalFrom(r.Context()), hasInclude(r, "trashed"))
		if err != nil {
			return err
		}
		items := make([]ProjectView, len(list))
		for i, p := range list {
			items[i] = ProjectViewOf(p)
		}
		WriteJSON(w, http.StatusOK, ListView[ProjectView]{Items: items})
		return nil
	})

	a.HandleFunc("GET /api/v1/projects/{project}", func(w http.ResponseWriter, r *http.Request) error {
		s, err := a.deps.Browse.ProjectSummary(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"))
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, ProjectViewOf(s))
		return nil
	})

	a.HandleFunc("GET /api/v1/projects/{project}/versions", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		vq := service.VersionQuery{
			IncludeYanked: hasInclude(r, "yanked"), IncludeTrashed: hasInclude(r, "trashed"), Cursor: q.Get("cursor"),
		}
		if c := q.Get("channel"); c != "" {
			vq.Channels = strings.Split(c, ",")
		}
		if l := q.Get("limit"); l != "" {
			n, err := strconv.Atoi(l)
			if err != nil {
				return domain.Invalid(domain.ProblemInvalidInput, "page.limit", "limit", l, "limit must be a number between 1 and 200.")
			}
			vq.Limit = n
		}
		page, err := a.deps.Browse.ListVersions(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), vq)
		if err != nil {
			return err
		}
		out := ListView[VersionView]{Items: make([]VersionView, len(page.Items))}
		for i, rec := range page.Items {
			out.Items[i] = VersionViewOf(rec, false)
		}
		if page.NextCursor != "" {
			out.NextCursor = &page.NextCursor
		}
		WriteJSON(w, http.StatusOK, out)
		return nil
	})

	a.HandleFunc("GET /api/v1/projects/{project}/versions/{version}", func(w http.ResponseWriter, r *http.Request) error {
		rec, err := a.deps.Browse.GetVersion(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), r.PathValue("version"))
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, VersionViewOf(rec, true))
		return nil
	})

	a.HandleFunc("GET /api/v1/projects/{project}/versions/{version}/changelog", func(w http.ResponseWriter, r *http.Request) error {
		rec, err := a.deps.Browse.GetVersion(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"), r.PathValue("version"))
		if err != nil {
			return err
		}
		switch f := r.URL.Query().Get("format"); f {
		case "", "md":
			writeText(w, "text/markdown; charset=utf-8", rec.Rendered.Markdown)
		case "text":
			writeText(w, "text/plain; charset=utf-8", rec.Rendered.Text)
		case "json":
			WriteJSON(w, http.StatusOK, rec.Changelog)
		default:
			return domain.Invalid(domain.ProblemInvalidInput, "changelog.format", "format", f, "format must be md, text or json.")
		}
		return nil
	})

	a.HandleFunc("GET /api/v1/projects/{project}/versions/{version}/files/{file}", func(w http.ResponseWriter, r *http.Request) error {
		dl, err := a.deps.Browse.OpenFile(r.Context(), service.PrincipalFrom(r.Context()),
			r.PathValue("project"), r.PathValue("version"), r.PathValue("file"))
		if err != nil {
			return err
		}
		// Published files never change, but they are private to readers: only the browser may cache.
		serveFile(w, r, dl, "private, max-age=31536000, immutable")
		return nil
	})

	a.HandleFunc("POST /api/v1/projects/{project}/versions/{version}/files/{file}/download-link", func(w http.ResponseWriter, r *http.Request) error {
		if a.deps.DownloadLinks == nil {
			return domain.NotFound("Download links are not available.")
		}
		l, err := a.deps.DownloadLinks.Issue(r.Context(), service.PrincipalFrom(r.Context()),
			r.PathValue("project"), r.PathValue("version"), r.PathValue("file"))
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		WriteJSON(w, http.StatusCreated, DownloadLinkView{
			URL: strings.TrimSuffix(a.deps.PublicBaseURL, "/") + "/dl/" + l.Token, Token: l.Token, ExpiresAt: l.ExpiresAt,
			File: l.File.Name, SHA256: l.File.SHA256Hex(),
		})
		return nil
	})
}

// DownloadLinkView is a single-use, 60-second link to one file.
type DownloadLinkView struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	File      string    `json:"file"`
	SHA256    string    `json:"sha256"`
}

// DownloadLinkHandler serves GET /dl/{token}: the token is the credential (the clipboard helper has
// no session), works once and expires after 60 seconds.
func (a *API) DownloadLinkHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dl, err := a.deps.DownloadLinks.Redeem(r.Context(), r.PathValue("token"))
		if err != nil {
			WriteProblem(w, r, a.deps.Log, a.deps.PublicBaseURL, err)
			return
		}
		serveFile(w, r, dl, "no-store")
	})
}

// serveFile streams a published file with its checksum headers. ServeContent handles Range,
// If-None-Match (against the ETag) and HEAD, and streams with a constant-size buffer.
func serveFile(w http.ResponseWriter, r *http.Request, dl service.Download, cacheControl string) {
	defer func() { _ = dl.Content.Close() }()
	h := w.Header()
	h.Set("Content-Type", dl.File.ContentType)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": dl.File.Name}))
	h.Set("ETag", `"sha256:`+dl.File.SHA256Hex()+`"`)
	digest := base64.StdEncoding.EncodeToString(dl.File.SHA256[:])
	h.Set("Repr-Digest", "sha-256=:"+digest+":")
	h.Set("Digest", "sha-256="+digest)
	h.Set("Cache-Control", cacheControl)
	http.ServeContent(w, r, "", dl.Version.PublishedAt, dl.Content)
}

func writeText(w http.ResponseWriter, contentType, body string) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}
