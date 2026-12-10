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

var authPage = template.Must(template.New("auth").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}} · PublisherMCP</title>
<style>body{font-family:system-ui,sans-serif;max-width:34rem;margin:4rem auto;padding:0 1rem;line-height:1.5}
a{display:inline-block;margin-top:1rem}</style></head>
<body><h1>{{.Title}}</h1><p>{{.Message}}</p><a href="/auth/login">Sign in again</a></body></html>`))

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
