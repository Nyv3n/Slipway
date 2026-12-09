// Package oidc is the service's OpenID Connect relying party (FR-103, research D13): the
// authorization code flow with PKCE, state and nonce, and ID token verification through go-oidc.
// The provider is discovered lazily, so an unreachable provider blocks only new sign-ins, never the
// start of the service or existing sessions.
package oidc

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Config configures the relying party.
type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	// RedirectURL is <public base URL>/auth/callback.
	RedirectURL string
	// GroupsClaim is the ID token claim holding group names (default "groups").
	GroupsClaim string
	// HTTPClient talks to the provider (default: 10 s timeout).
	HTTPClient *http.Client
	Now        func() time.Time
}

// Identity is a verified sign-in.
type Identity struct {
	// Subject is issuer + " " + sub: stable and unique across providers.
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Groups        []string
}

// LoginState travels in a sealed, short-lived cookie between Begin and Finish.
type LoginState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	ReturnTo string `json:"r"`
	Expires  int64  `json:"e"` // unix seconds
}

// LoginStateTTL bounds how long a sign-in may take.
const LoginStateTTL = 10 * time.Minute

// ErrProviderUnavailable means discovery failed; sign-in is retried on the next attempt.
var ErrProviderUnavailable = errors.New("oidc: identity provider unavailable")

// ErrInvalidLogin means the callback did not match a sign-in this browser started, or the
// provider's answer failed verification.
var ErrInvalidLogin = errors.New("oidc: invalid sign-in response")

const retryAfterFailure = 5 * time.Second

// RP is the relying party. It is safe for concurrent use.
type RP struct {
	cfg Config

	mu       sync.Mutex
	provider *gooidc.Provider
	oauth    oauth2.Config
	verifier *gooidc.IDTokenVerifier
	failedAt time.Time
	lastErr  error
}

// New returns a relying party; it does not contact the provider.
func New(cfg Config) *RP {
	if cfg.GroupsClaim == "" {
		cfg.GroupsClaim = "groups"
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	cfg.Issuer = strings.TrimSuffix(cfg.Issuer, "/")
	return &RP{cfg: cfg}
}

func (r *RP) ctx(ctx context.Context) context.Context {
	return gooidc.ClientContext(ctx, r.cfg.HTTPClient)
}

// ready discovers the provider once; after a failure it waits a few seconds before trying again.
func (r *RP) ready(ctx context.Context) (*gooidc.Provider, oauth2.Config, *gooidc.IDTokenVerifier, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.provider != nil {
		return r.provider, r.oauth, r.verifier, nil
	}
	if now := r.cfg.Now(); !r.failedAt.IsZero() && now.Sub(r.failedAt) < retryAfterFailure {
		return nil, oauth2.Config{}, nil, r.lastErr
	}
	p, err := gooidc.NewProvider(r.ctx(ctx), r.cfg.Issuer)
	if err != nil {
		r.failedAt, r.lastErr = r.cfg.Now(), fmt.Errorf("%w: %w", ErrProviderUnavailable, err)
		return nil, oauth2.Config{}, nil, r.lastErr
	}
	r.provider = p
	r.oauth = oauth2.Config{
		ClientID: r.cfg.ClientID, ClientSecret: r.cfg.ClientSecret, RedirectURL: r.cfg.RedirectURL,
		Endpoint: p.Endpoint(), Scopes: []string{gooidc.ScopeOpenID, "email", "profile"},
	}
	r.verifier = p.Verifier(&gooidc.Config{ClientID: r.cfg.ClientID, Now: r.cfg.Now})
	return r.provider, r.oauth, r.verifier, nil
}

// Begin starts a sign-in: it returns the provider URL to redirect to and the state to seal into the
// login cookie.
func (r *RP) Begin(ctx context.Context, returnTo string) (string, LoginState, error) {
	_, oc, _, err := r.ready(ctx)
	if err != nil {
		return "", LoginState{}, err
	}
	st := LoginState{
		State: oauth2.GenerateVerifier(), Nonce: oauth2.GenerateVerifier(), Verifier: oauth2.GenerateVerifier(),
		ReturnTo: returnTo, Expires: r.cfg.Now().Add(LoginStateTTL).Unix(),
	}
	u := oc.AuthCodeURL(st.State, gooidc.Nonce(st.Nonce), oauth2.S256ChallengeOption(st.Verifier))
	return u, st, nil
}

// Finish verifies the callback against st, exchanges the code and verifies the ID token.
func (r *RP) Finish(ctx context.Context, st LoginState, state, code string) (Identity, error) {
	if st.State == "" || r.cfg.Now().Unix() > st.Expires || subtle.ConstantTimeCompare([]byte(state), []byte(st.State)) != 1 || code == "" {
		return Identity{}, ErrInvalidLogin
	}
	_, oc, verifier, err := r.ready(ctx)
	if err != nil {
		return Identity{}, err
	}
	tok, err := oc.Exchange(r.ctx(ctx), code, oauth2.VerifierOption(st.Verifier))
	if err != nil {
		return Identity{}, fmt.Errorf("%w: code exchange: %w", ErrInvalidLogin, err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" {
		return Identity{}, fmt.Errorf("%w: no id_token", ErrInvalidLogin)
	}
	idt, err := verifier.Verify(r.ctx(ctx), raw)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrInvalidLogin, err)
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(st.Nonce)) != 1 {
		return Identity{}, fmt.Errorf("%w: nonce mismatch", ErrInvalidLogin)
	}
	var claims map[string]json.RawMessage
	if err := idt.Claims(&claims); err != nil {
		return Identity{}, fmt.Errorf("%w: %w", ErrInvalidLogin, err)
	}
	id := Identity{Subject: idt.Issuer + " " + idt.Subject, EmailVerified: true}
	_ = json.Unmarshal(claims["email"], &id.Email)
	_ = json.Unmarshal(claims["name"], &id.Name)
	if v, ok := claims["email_verified"]; ok {
		if err := json.Unmarshal(v, &id.EmailVerified); err != nil {
			id.EmailVerified = false // e.g. "false" as a string: treat anything unclear as unverified
		}
	}
	if v, ok := claims[r.cfg.GroupsClaim]; ok {
		_ = json.Unmarshal(v, &id.Groups)
	}
	if id.Name == "" {
		id.Name, _, _ = strings.Cut(id.Email, "@")
	}
	return id, nil
}

// Sealer encrypts and authenticates small values (auth.SecretBox).
type Sealer interface {
	Seal(plaintext, aad []byte) ([]byte, error)
	Open(sealed, aad []byte) ([]byte, error)
}

var loginStateAAD = []byte("publisher login state v1")

// SealState encodes st for the login cookie.
func SealState(s Sealer, st LoginState) (string, error) {
	b, err := json.Marshal(st)
	if err != nil {
		return "", err
	}
	sealed, err := s.Seal(b, loginStateAAD)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// OpenState decodes a login cookie value; tampered or foreign values fail.
func OpenState(s Sealer, v string) (LoginState, error) {
	var st LoginState
	raw, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil {
		return st, ErrInvalidLogin
	}
	b, err := s.Open(raw, loginStateAAD)
	if err != nil {
		return st, ErrInvalidLogin
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, ErrInvalidLogin
	}
	return st, nil
}
