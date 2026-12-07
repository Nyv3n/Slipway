package web

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

const fallbackPage = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>PublisherMCP</title></head>
<body><h1>PublisherMCP</h1><p>The website was not built into this binary. Build with
<code>-tags embedweb</code> after <code>pnpm --dir web build</code>. The API is available under
<a href="/api/v1/healthz">/api/v1</a>.</p></body></html>`

// Handler serves the single-page website from dist (the Vite build output). Hashed assets under
// /assets/ are cached immutably; index.html is never cached so new releases load immediately.
// Routing is hash-based, so every non-asset path serves index.html. A nil dist serves a fallback page.
func Handler(dist fs.FS) http.Handler {
	if dist == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write([]byte(fallbackPage))
		})
	}
	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := path.Clean("/" + r.URL.Path)
		if strings.HasPrefix(p, "/assets/") {
			if _, err := fs.Stat(dist, strings.TrimPrefix(p, "/")); err == nil {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				files.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, dist, "index.html")
	})
}
