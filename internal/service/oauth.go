package service

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"publishermcp/internal/auth"
	"publishermcp/internal/domain"
)

// OAuth lifetimes (FR-096).
const (
	OAuthCodeTTL    = 5 * time.Minute
	OAuthAccessTTL  = time.Hour
	OAuthRefreshTTL = 90 * 24 * time.Hour
	touchInterval   = time.Minute
)

// OAuthStore persists clients, codes and grants (implemented by storage/sqlite).
type OAuthStore interface {
	CreateOAuthClient(ctx context.Context, c domain.OAuthClient) error
	OAuthClient(ctx context.Context, id string) (domain.OAuthClient, bool, error)
	CreateOAuthCode(ctx context.Context, c domain.OAuthCode, now time.Time) error
	ConsumeOAuthCode(ctx context.Context, hash [32]byte, now time.Time) (domain.OAuthCode, bool, error)
	CreateOAuthGrant(ctx context.Context, g domain.OAuthGrant, t domain.OAuthTokens, audit domain.AuditEntry) (int64, error)
	RotateOAuthGrant(ctx context.Context, refresh [32]byte, now time.Time, t domain.OAuthTokens) (domain.OAuthGrant, bool, error)
	OAuthGrantByAccess(ctx context.Context, access [32]byte, now time.Time) (domain.OAuthGrant, bool, error)
	TouchOAuthGrant(ctx context.Context, id int64, now time.Time) error
	ListOAuthGrants(ctx context.Context, owner int64) ([]domain.OAuthGrant, error)
	RevokeOAuthGrant(ctx context.Context, id, owner int64, now time.Time, audit domain.AuditEntry) (bool, error)
}

// OAuth is the authorization server for the MCP endpoint (FR-096, FR-097).
type OAuth struct {
	store OAuthStore
	now   func() time.Time
}

// NewOAuth creates the service. now may be nil (time.Now).
func NewOAuth(store OAuthStore, now func() time.Time) *OAuth {
	if now == nil {
		now = time.Now
	}
	return &OAuth{store: store, now: now}
}

// OAuthError is an OAuth protocol error (RFC 6749 §4.1.2.1, §5.2).
type OAuthError struct {
	Code        string // e.g. invalid_request, invalid_grant, access_denied
	Description string
}

func (e *OAuthError) Error() string { return e.Code + ": " + e.Description }

func oauthErr(code, desc string) *OAuthError { return &OAuthError{Code: code, Description: desc} }

// ValidRedirectURI accepts https URLs and http loopback URLs (any port), without fragment
// (RFC 8252 §7.3, OAuth 2.1).
func ValidRedirectURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.User != nil || u.Host == "" || !u.IsAbs() {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		if h == "localhost" {
			return true
		}
		ip := net.ParseIP(h)
		return ip != nil && ip.IsLoopback()
	}
	return false
}

// Register stores a public client (RFC 7591).
func (s *OAuth) Register(ctx context.Context, name string, redirectURIs []string, authMethod string, grantTypes, responseTypes []string) (domain.OAuthClient, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Unnamed agent"
	}
	if utf8.RuneCountInString(name) > 100 || strings.ContainsAny(name, "\r\n\t") {
		return domain.OAuthClient{}, oauthErr("invalid_client_metadata", "client_name must be at most 100 characters on one line.")
	}
	if authMethod != "" && authMethod != "none" {
		return domain.OAuthClient{}, oauthErr("invalid_client_metadata", "Only public clients are supported: token_endpoint_auth_method must be none.")
	}
	for _, g := range grantTypes {
		if g != "authorization_code" && g != "refresh_token" {
			return domain.OAuthClient{}, oauthErr("invalid_client_metadata", "grant_types may contain authorization_code and refresh_token.")
		}
	}
	for _, r := range responseTypes {
		if r != "code" {
			return domain.OAuthClient{}, oauthErr("invalid_client_metadata", "response_types may only contain code.")
		}
	}
	if len(redirectURIs) == 0 || len(redirectURIs) > 10 {
		return domain.OAuthClient{}, oauthErr("invalid_redirect_uri", "Provide 1-10 redirect_uris.")
	}
	for _, r := range redirectURIs {
		if len(r) > 2000 || !ValidRedirectURI(r) {
			return domain.OAuthClient{}, oauthErr("invalid_redirect_uri", "Redirect URIs must be https or http on a loopback address: "+r)
		}
	}
	id, err := randomID()
	if err != nil {
		return domain.OAuthClient{}, err
	}
	c := domain.OAuthClient{ID: id, Name: name, RedirectURIs: redirectURIs, CreatedAt: s.now().UTC()}
	return c, s.store.CreateOAuthClient(ctx, c)
}

// AuthRequest is an authorization request (RFC 6749 §4.1.1 with PKCE and resource indicators).
type AuthRequest struct {
	ResponseType, ClientID, RedirectURI, State, Scope, Challenge, ChallengeMethod, Resource string
}

// AuthRequestOf reads an authorization request from query parameters.
func AuthRequestOf(q url.Values) AuthRequest {
	return AuthRequest{ResponseType: q.Get("response_type"), ClientID: q.Get("client_id"), RedirectURI: q.Get("redirect_uri"),
		State: q.Get("state"), Scope: q.Get("scope"), Challenge: q.Get("code_challenge"),
		ChallengeMethod: q.Get("code_challenge_method"), Resource: q.Get("resource")}
}

// ValidatedRequest is an authorization request whose client and redirect URI are trusted.
type ValidatedRequest struct {
	Request      AuthRequest
	Client       domain.OAuthClient
	RedirectHost string
	// Problem is a protocol error to report to the client by redirect; nil = may be approved.
	Problem *OAuthError
}

// Validate checks an authorization request. An unknown client or redirect URI is returned as an
// error and must not be redirected to; other problems are returned in ValidatedRequest.Problem.
func (s *OAuth) Validate(ctx context.Context, r AuthRequest, resource string) (ValidatedRequest, error) {
	c, ok, err := s.store.OAuthClient(ctx, r.ClientID)
	if err != nil {
		return ValidatedRequest{}, err
	}
	if !ok {
		return ValidatedRequest{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleOAuth, "client_id", r.ClientID,
			"Unknown client: the agent must register first (POST /oauth/register).")
	}
	if r.RedirectURI == "" && len(c.RedirectURIs) == 1 {
		r.RedirectURI = c.RedirectURIs[0]
	}
	if !c.AllowsRedirect(r.RedirectURI) {
		return ValidatedRequest{}, domain.Invalid(domain.ProblemInvalidInput, domain.RuleOAuth, "redirect_uri", r.RedirectURI,
			"The redirect_uri is not registered for this client.")
	}
	u, _ := url.Parse(r.RedirectURI)
	v := ValidatedRequest{Request: r, Client: c, RedirectHost: u.Host}
	switch {
	case r.ResponseType != "code":
		v.Problem = oauthErr("unsupported_response_type", "response_type must be code.")
	case r.ChallengeMethod != "S256" || !domain.ValidPKCEChallenge(r.Challenge):
		v.Problem = oauthErr("invalid_request", "PKCE is required: code_challenge with code_challenge_method S256.")
	case !domain.ValidScope(r.Scope):
		v.Problem = oauthErr("invalid_scope", "Scopes are read and publish.")
	case r.Resource != "" && r.Resource != resource:
		v.Problem = oauthErr("invalid_target", "resource must be "+resource+".")
	}
	return v, nil
}

// redirect builds the client callback URL with params and the issuer (RFC 9207).
func redirect(r AuthRequest, issuer string, params url.Values) string {
	if r.State != "" {
		params.Set("state", r.State)
	}
	params.Set("iss", issuer)
	sep := "?"
	if strings.Contains(r.RedirectURI, "?") {
		sep = "&"
	}
	return r.RedirectURI + sep + params.Encode()
}

// RequireApprover allows signed-in people only: an agent acts with its approver's rights (FR-107),
// so the break-glass token, which belongs to nobody, cannot approve one.
func RequireApprover(p Principal) error {
	switch p.Kind {
	case PersonPrincipal:
		return nil
	case Anonymous:
		return domain.Unauthorized("Sign in to approve or deny an agent.")
	default:
		return domain.Forbidden("Only a signed-in person can approve or deny an agent.")
	}
}

// Approve issues an authorization code for a request the signed-in person approved, and returns
// where to send the browser. The agent will act with that person's rights (FR-107).
func (s *OAuth) Approve(ctx context.Context, p Principal, r AuthRequest, resource, issuer string) (string, error) {
	if err := RequireApprover(p); err != nil {
		return "", err
	}
	v, err := s.Validate(ctx, r, resource)
	if err != nil {
		return "", err
	}
	if v.Problem != nil {
		// The problem goes back to the client in the redirect, as RFC 6749 §4.1.2.1 requires.
		return redirect(v.Request, issuer, url.Values{"error": {v.Problem.Code}, "error_description": {v.Problem.Description}}), nil //nolint:nilerr // reported by redirect
	}
	code, hash, err := auth.NewToken(auth.KindUpload) // random 256-bit value; only its hash is stored
	if err != nil {
		return "", err
	}
	now := s.now().UTC()
	err = s.store.CreateOAuthCode(ctx, domain.OAuthCode{Hash: hash, ClientID: v.Client.ID, RedirectURI: v.Request.RedirectURI,
		Challenge: r.Challenge, Resource: resource, Scope: domain.GrantedScope(r.Scope), ApprovedBy: p.Actor(), AccountID: p.AccountID,
		ExpiresAt: now.Add(OAuthCodeTTL)}, now)
	if err != nil {
		return "", err
	}
	return redirect(v.Request, issuer, url.Values{"code": {code}}), nil
}

// Deny returns where to send the browser after the person refused a request.
func (s *OAuth) Deny(ctx context.Context, p Principal, r AuthRequest, resource, issuer string) (string, error) {
	if err := RequireApprover(p); err != nil {
		return "", err
	}
	v, err := s.Validate(ctx, r, resource)
	if err != nil {
		return "", err
	}
	return redirect(v.Request, issuer, url.Values{"error": {"access_denied"}, "error_description": {"The user denied access."}}), nil
}

// TokenRequest is a token endpoint request (RFC 6749 §4.1.3, §6).
type TokenRequest struct {
	GrantType, Code, RedirectURI, ClientID, CodeVerifier, RefreshToken, Resource, Scope string
}

// TokenResponse is a successful token response.
type TokenResponse struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
	Scope        string
}

func (s *OAuth) newTokens(now time.Time, scope string) (TokenResponse, domain.OAuthTokens, error) {
	access, ah, err := auth.NewToken(auth.KindAccess)
	if err != nil {
		return TokenResponse{}, domain.OAuthTokens{}, err
	}
	refresh, rh, err := auth.NewToken(auth.KindRefresh)
	if err != nil {
		return TokenResponse{}, domain.OAuthTokens{}, err
	}
	return TokenResponse{AccessToken: access, RefreshToken: refresh, ExpiresIn: int(OAuthAccessTTL / time.Second), Scope: scope},
		domain.OAuthTokens{Access: ah, Refresh: rh, AccessExpires: now.Add(OAuthAccessTTL), RefreshExpires: now.Add(OAuthRefreshTTL)}, nil
}

// Token handles the token endpoint. Protocol errors are *OAuthError.
func (s *OAuth) Token(ctx context.Context, r TokenRequest, resource string) (TokenResponse, error) {
	now := s.now().UTC()
	if r.Resource != "" && r.Resource != resource {
		return TokenResponse{}, oauthErr("invalid_target", "resource must be "+resource+".")
	}
	if !domain.ValidScope(r.Scope) {
		return TokenResponse{}, oauthErr("invalid_scope", "Scopes are read and publish.")
	}
	switch r.GrantType {
	case "authorization_code":
		hash, err := auth.RequireKind(r.Code, auth.KindUpload)
		if err != nil {
			return TokenResponse{}, oauthErr("invalid_grant", "The authorization code is invalid.")
		}
		c, ok, err := s.store.ConsumeOAuthCode(ctx, hash, now)
		if err != nil {
			return TokenResponse{}, err
		}
		if !ok || c.ClientID != r.ClientID || c.RedirectURI != r.RedirectURI || c.Resource != resource {
			return TokenResponse{}, oauthErr("invalid_grant", "The authorization code is invalid, expired, already used or was issued to another client or redirect_uri.")
		}
		if !domain.VerifyPKCE(r.CodeVerifier, c.Challenge) {
			return TokenResponse{}, oauthErr("invalid_grant", "code_verifier does not match the code_challenge.")
		}
		client, ok, err := s.store.OAuthClient(ctx, c.ClientID)
		if err != nil || !ok {
			return TokenResponse{}, errors.Join(err, oauthErr("invalid_client", "The client no longer exists."))
		}
		out, toks, err := s.newTokens(now, c.Scope)
		if err != nil {
			return TokenResponse{}, err
		}
		g := domain.OAuthGrant{ClientID: client.ID, ClientName: client.Name, Resource: c.Resource, Scope: c.Scope,
			ApprovedBy: c.ApprovedBy, CreatedAt: now, AccountID: c.AccountID}
		audit := domain.AuditEntry{At: now, Actor: c.ApprovedBy, Action: "agent.approve",
			Details: map[string]any{"client": client.Name, "client_id": client.ID, "scope": c.Scope}}
		if _, err := s.store.CreateOAuthGrant(ctx, g, toks, audit); err != nil {
			return TokenResponse{}, err
		}
		return out, nil
	case "refresh_token":
		hash, err := auth.RequireKind(r.RefreshToken, auth.KindRefresh)
		if err != nil {
			return TokenResponse{}, oauthErr("invalid_grant", "The refresh token is invalid.")
		}
		out, toks, err := s.newTokens(now, "")
		if err != nil {
			return TokenResponse{}, err
		}
		g, ok, err := s.store.RotateOAuthGrant(ctx, hash, now, toks)
		if errors.Is(err, domain.ErrRefreshReused) {
			return TokenResponse{}, oauthErr("invalid_grant", "The refresh token was already used; access was revoked. Approve the agent again.")
		}
		if err != nil {
			return TokenResponse{}, err
		}
		if !ok || (r.ClientID != "" && r.ClientID != g.ClientID) {
			return TokenResponse{}, oauthErr("invalid_grant", "The refresh token is invalid, expired or revoked.")
		}
		out.Scope = g.Scope
		return out, nil
	}
	return TokenResponse{}, oauthErr("unsupported_grant_type", "grant_type must be authorization_code or refresh_token.")
}

// Authenticate resolves an access token presented to the resource; ok is false for unknown,
// expired, revoked or other-audience tokens.
func (s *OAuth) Authenticate(ctx context.Context, token, resource string) (Principal, time.Time, bool, error) {
	if kind, perr := auth.ParseToken(token); perr != nil || kind != auth.KindAccess {
		return Principal{}, time.Time{}, false, nil //nolint:nilerr // a malformed token is simply not authenticated
	}
	hash := auth.HashToken(token)
	now := s.now().UTC()
	g, ok, err := s.store.OAuthGrantByAccess(ctx, hash, now)
	if err != nil || !ok || g.Resource != resource {
		return Principal{}, time.Time{}, false, err
	}
	if now.Sub(g.LastUsedAt) >= touchInterval {
		if err := s.store.TouchOAuthGrant(ctx, g.ID, now); err != nil {
			return Principal{}, time.Time{}, false, err
		}
	}
	p := Principal{Kind: AgentPrincipal, AgentName: g.ClientName, GrantID: g.ID, AccountID: g.AccountID, Login: g.Owner,
		Admin: g.OwnerAdmin, Scope: domain.GrantedScope(g.Scope)}
	return p, g.AccessExpiresAt, true, nil
}

// agentOwner returns whose agents p may see and revoke: 0 for everyone's (admins), the person's
// own account otherwise.
func agentOwner(p Principal) (int64, error) {
	switch {
	case p.IsAdmin():
		return 0, nil
	case p.Kind == PersonPrincipal:
		return p.AccountID, nil
	case p.Kind == Anonymous:
		return 0, domain.Unauthorized("Sign in to see your agents.")
	default:
		return 0, domain.Forbidden("Only a signed-in person can manage agents.")
	}
}

// Agents lists the caller's approved agents (admins: everyone's).
func (s *OAuth) Agents(ctx context.Context, p Principal) ([]domain.OAuthGrant, error) {
	owner, err := agentOwner(p)
	if err != nil {
		return nil, err
	}
	return s.store.ListOAuthGrants(ctx, owner)
}

// Revoke ends an agent's access immediately (its owner or an admin).
func (s *OAuth) Revoke(ctx context.Context, p Principal, id int64) error {
	owner, err := agentOwner(p)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	ok, err := s.store.RevokeOAuthGrant(ctx, id, owner, now, domain.AuditEntry{At: now, Actor: p.Actor(), Action: "agent.revoke",
		Target: "agent:" + strconv.FormatInt(id, 10)})
	if err == nil && !ok {
		err = domain.NotFound("Agent " + strconv.FormatInt(id, 10) + " is not approved.")
	}
	return err
}
