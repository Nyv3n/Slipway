package web

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/Nyv3n/webmcp-kit/webassets"
)

const fallbackPage = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Slipway</title></head>
<body><h1>Slipway</h1><p>The website was not built into this binary. Build with
<code>-tags embedweb</code> after <code>pnpm --dir web build</code>. The API is available under
<a href="/api/v1/healthz">/api/v1</a>.</p></body></html>`

// Handler serves the single-page website from dist (the Vite build output). Hashed assets under
// /assets/ and the kit's files under /_kit/ (theme script, styles, icons) are cached immutably;
// index.html is never cached so new releases load immediately. The page names the kit's theme script
// as /_kit/theme.js; Handler writes its content-hashed path in. Routing is hash-based, so every other
// path serves index.html. A nil dist serves a fallback page.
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
	kit := webassets.Handler()
	page, pageErr := fs.ReadFile(dist, "index.html")
	page = []byte(strings.ReplaceAll(string(page), `"/_kit/theme.js"`, `"`+webassets.Path("theme.js")+`"`))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if containsDotDot(r.URL.Path) {
			http.Error(w, "invalid URL path", http.StatusBadRequest)
			return
		}
		p := path.Clean("/" + r.URL.Path)
		if strings.HasPrefix(p, webassets.Prefix) {
			kit.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "/assets/") {
			if _, err := fs.Stat(dist, strings.TrimPrefix(p, "/")); err == nil {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				files.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}
		if pageErr != nil {
			http.Error(w, "the website build has no index.html", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if r.Method == http.MethodGet {
			_, _ = w.Write(page)
		}
	})
}

// containsDotDot reports whether a URL path has a ".." segment (refused, as net/http's file server does).
func containsDotDot(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}
