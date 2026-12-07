package rest

import (
	"encoding/base64"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"publishermcp/internal/domain"
	"publishermcp/internal/service"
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
		p, err := a.deps.Browse.GetProject(r.Context(), service.PrincipalFrom(r.Context()), r.PathValue("project"))
		if err != nil {
			return err
		}
		WriteJSON(w, http.StatusOK, ProjectViewOfProject(p))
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
		defer func() { _ = dl.Content.Close() }()
		h := w.Header()
		h.Set("Content-Type", dl.File.ContentType)
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": dl.File.Name}))
		h.Set("ETag", `"sha256:`+dl.File.SHA256Hex()+`"`)
		digest := base64.StdEncoding.EncodeToString(dl.File.SHA256[:])
		h.Set("Repr-Digest", "sha-256=:"+digest+":")
		h.Set("Digest", "sha-256="+digest)
		h.Set("Cache-Control", "public, max-age=31536000, immutable") // published files never change
		// ServeContent handles Range, If-None-Match (against the ETag above) and HEAD, and streams
		// with a constant-size buffer.
		http.ServeContent(w, r, "", dl.Version.PublishedAt, dl.Content)
		return nil
	})
}

func writeText(w http.ResponseWriter, contentType, body string) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}
