package rest

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"publishermcp/internal/auth/oidc"
	"publishermcp/internal/domain"
	"publishermcp/internal/service"
)

// SignInProvider is the OpenID Connect relying party (auth/oidc.RP).
type SignInProvider interface {
	Begin(ctx context.Context, returnTo string) (string, oidc.LoginState, error)
	Finish(ctx context.Context, st oidc.LoginState, state, code string) (oidc.Identity, error)
}

// Cookie names. With an https public base URL the __Host- prefix pins them to this origin
// (FR-104); plain-http loopback development cannot use it.
const (
	sessionCookie       = "__Host-publisher"
	loginCookie         = "__Host-publisher-login"
	devSessionCookie    = "publisher"
	devLoginCookie      = "publisher-login"
	loginCookieMaxAge   = int(oidc.LoginStateTTL / 1e9)
	sessionCookieMaxAge = int(domain.SessionMax / 1e9)
)

func (a *API) secureCookies() bool { return strings.HasPrefix(a.deps.PublicBaseURL, "https://") }

func (a *API) cookieNames() (session, login string) {
	if a.secureCookies() {
		return sessionCookie, loginCookie
	}
	return devSessionCookie, devLoginCookie
}

func (a *API) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	//nolint:gosec // G124: Secure is set whenever the public base URL is https; config allows plain http only on loopback (development)
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true,
		Secure: a.secureCookies(), SameSite: http.SameSiteLaxMode})
}

// sessionToken returns the session cookie value, if any.
func (a *API) sessionToken(r *http.Request) string {
	name, _ := a.cookieNames()
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

// safeReturnPath accepts same-origin absolute paths only ("/x", "/#/projects/y"), never "//host"
// or "/\host" which browsers treat as another origin.
func safeReturnPath(p string) string {
	if p == "" || p[0] != '/' || len(p) > 1 && (p[1] == '/' || p[1] == '\\') || strings.ContainsAny(p, "\r\n") {
		return "/"
	}
	return p
}

// authPage is the page shown when a sign-in does not succeed. It is served outside the website
// bundle, so its styles are inline (the Content Security Policy allows inline styles, no scripts).
// The colours are the hex values of specs/001-artifact-publisher/shared-palette.md (neutrals and
// the PublisherMCP accent, light and dark); the look follows design-guide.md (sign-in card with the
// gradient edge on the stripe texture, buttons with an icon and a word). The icons are the logo
// mark and Lucide's refresh-cw (see THIRD_PARTY_NOTICES.md).
var authPage = template.Must(template.New("auth").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{.Title}} · PublisherMCP</title>
<style>
:root{color-scheme:light;--bg:#f6fbfc;--surface:#fff;--sunken:#eaf3f5;--border:#d3dfe2;--strong:#728489;--fg:#063944;--muted:#50686e;--accent:#208182;--accent-text:#107879;--on-accent:#fff;--stripe:rgba(32,129,130,.1);--g1:#063944;--g2:#208182;--g3:#7fd0cf}
@media (prefers-color-scheme:dark){:root{color-scheme:dark;--bg:#031318;--surface:#061c22;--sunken:#020d11;--border:#1c3238;--strong:#597077;--fg:#e4eff2;--muted:#9cb1b7;--accent:#5db5b6;--accent-text:#5db5b6;--on-accent:#031318;--stripe:rgba(93,181,182,.1);--g1:#208182;--g2:#5db5b6;--g3:#a9e3e2}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:grid;place-items:center;padding:16px;font:14px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,"Helvetica Neue",Arial,sans-serif;color:var(--fg);background:var(--bg) repeating-linear-gradient(45deg,var(--stripe) 0 1px,transparent 1px 8px)}
main{width:min(26rem,100%);border:1px solid var(--border);border-radius:10px;background:var(--surface);overflow:hidden}
.edge{height:3px;background:linear-gradient(90deg,var(--g1),var(--g2),var(--g3))}
.body{padding:32px;display:flex;flex-direction:column;gap:16px}
.brand{display:flex;align-items:center;gap:8px;font-weight:600;color:var(--muted)}
.brand svg{color:var(--accent-text)}
h1{margin:0;font-size:24px;font-weight:600;line-height:1.25}
.bar{width:48px;height:3px;margin-top:8px;border-radius:999px;background:linear-gradient(90deg,var(--g1),var(--g2),var(--g3))}
p{margin:0;font-size:16px}
.actions{display:flex;flex-wrap:wrap;gap:8px}
a{display:inline-flex;align-items:center;justify-content:center;gap:8px;min-height:44px;padding:0 12px;border:1px solid var(--strong);border-radius:6px;color:var(--fg);font-weight:500;text-decoration:none;flex:1 1 auto}
a:hover{background:var(--sunken)}
a.primary{border-color:var(--accent);background:var(--accent);color:var(--on-accent)}
a.primary:hover{background:var(--accent-text);border-color:var(--accent-text)}
a:focus-visible{outline:2px solid var(--accent-text);outline-offset:2px}
</style></head>
<body><main><div class="edge"></div><div class="body">
<div class="brand"><svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3 20 7.5v9L12 21l-8-4.5v-9z"/><path d="M12 12 20 7.5"/><path d="M12 12 4 7.5"/><path d="M12 12v9"/></svg><span>PublisherMCP</span></div>
<div><h1>{{.Title}}</h1><div class="bar"></div></div>
<p>{{.Message}}</p>
<div class="actions"><a class="primary" href="/auth/login"><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/></svg><span>Sign in again</span></a><a href="/"><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3 20 7.5v9L12 21l-8-4.5v-9z"/><path d="M12 12 20 7.5"/><path d="M12 12 4 7.5"/><path d="M12 12v9"/></svg><span>Back to PublisherMCP</span></a></div>
</div></main></body></html>`))

func writeAuthPage(w http.ResponseWriter, status int, title, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = authPage.Execute(w, struct{ Title, Message string }{title, msg})
}

// SignInHandler serves /auth/login, /auth/callback and /auth/logout (outside /api/v1).
func (a *API) SignInHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/login", a.login)
	mux.HandleFunc("GET /auth/callback", a.callback)
	mux.HandleFunc("POST /auth/logout", a.logout)
	return withRateLimit(a.limiter, a.deps.Log, mux)
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	to, st, err := a.deps.SignIn.Begin(r.Context(), safeReturnPath(r.URL.Query().Get("return_to")))
	if err != nil {
		a.deps.Log.WarnContext(r.Context(), "sign-in unavailable", "error", err)
		writeAuthPage(w, http.StatusServiceUnavailable, "Sign-in is unavailable",
			"The identity provider cannot be reached right now. Existing sessions keep working; try again in a moment.")
		return
	}
	sealed, err := oidc.SealState(a.deps.Sealer, st)
	if err != nil {
		writeAuthPage(w, http.StatusInternalServerError, "Sign-in failed", "Please try again.")
		return
	}
	_, name := a.cookieNames()
	a.setCookie(w, name, sealed, loginCookieMaxAge)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, to, http.StatusFound) //nolint:gosec // the provider's authorization endpoint from discovery
}

func (a *API) callback(w http.ResponseWriter, r *http.Request) {
	_, name := a.cookieNames()
	a.setCookie(w, name, "", -1)
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		writeAuthPage(w, http.StatusUnauthorized, "Sign-in cancelled", "The identity provider reported: "+e+".")
		return
	}
	c, err := r.Cookie(name)
	if err != nil {
		writeAuthPage(w, http.StatusBadRequest, "Sign-in expired", "This sign-in was not started in this browser or took too long.")
		return
	}
	st, err := oidc.OpenState(a.deps.Sealer, c.Value)
	if err != nil {
		writeAuthPage(w, http.StatusBadRequest, "Sign-in expired", "This sign-in was not started in this browser or took too long.")
		return
	}
	id, err := a.deps.SignIn.Finish(r.Context(), st, q.Get("state"), q.Get("code"))
	if err != nil {
		status, msg := http.StatusBadRequest, "The identity provider's answer could not be verified. Please sign in again."
		if errors.Is(err, oidc.ErrProviderUnavailable) {
			status, msg = http.StatusServiceUnavailable, "The identity provider cannot be reached right now; try again in a moment."
		}
		a.deps.Log.WarnContext(r.Context(), "sign-in rejected", "error", err)
		writeAuthPage(w, status, "Sign-in failed", msg)
		return
	}
	token, _, err := a.deps.Accounts.SignIn(r.Context(), service.Identity(id))
	var de *domain.Error
	if errors.As(err, &de) && de.Code == domain.ProblemForbidden {
		writeAuthPage(w, http.StatusForbidden, "Access not granted", de.Detail)
		return
	}
	if err != nil {
		a.deps.Log.ErrorContext(r.Context(), "sign-in failed", "error", err)
		writeAuthPage(w, http.StatusInternalServerError, "Sign-in failed", "Please try again.")
		return
	}
	session, _ := a.cookieNames()
	a.setCookie(w, session, token, sessionCookieMaxAge)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, a.publicURL(st.ReturnTo), http.StatusFound) //nolint:gosec // same-origin path checked by safeReturnPath
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if t := a.sessionToken(r); t != "" {
		if err := a.deps.Accounts.SignOut(r.Context(), t); err != nil {
			WriteProblem(w, r, a.deps.Log, err)
			return
		}
	}
	name, _ := a.cookieNames()
	a.setCookie(w, name, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

// publicURL joins the public base URL and a same-origin path.
func (a *API) publicURL(path string) string {
	base := strings.TrimSuffix(a.deps.PublicBaseURL, "/")
	if u, err := url.Parse(base); err != nil || u.Host == "" {
		return safeReturnPath(path)
	}
	return base + safeReturnPath(path)
}
