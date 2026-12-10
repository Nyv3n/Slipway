package domain

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"time"
)

// OAuth scope and rule (FR-096).
const (
	ScopePublish = "publish"
	RuleOAuth    = "oauth"
)

// ErrRefreshReused reports that a rotated-away refresh token was presented again; its grant has been
// revoked (OAuth 2.1 §4.3.1 reuse detection).
var ErrRefreshReused = errors.New("refresh token reused")

// OAuthTokens are the hashes and expiries of an issued token pair.
type OAuthTokens struct {
	Access, Refresh               [32]byte
	AccessExpires, RefreshExpires time.Time
}

// OAuthClient is a registered public client (RFC 7591).
type OAuthClient struct {
	ID           string
	Name         string
	RedirectURIs []string
	CreatedAt    time.Time
}

// AllowsRedirect reports whether uri exactly matches a registered redirect URI.
func (c OAuthClient) AllowsRedirect(uri string) bool {
	for _, r := range c.RedirectURIs {
		if r == uri {
			return true
		}
	}
	return false
}

// OAuthCode is an issued authorization code (stored by hash, single use).
type OAuthCode struct {
	Hash        [32]byte
	ClientID    string
	RedirectURI string
	Challenge   string // PKCE S256 code challenge
	Resource    string
	Scope       string
	ApprovedBy  string
	// AccountID is the approving person (0 for approvals by the break-glass admin token).
	AccountID int64
	ExpiresAt time.Time
}

// OAuthGrant is an approved agent: one client authorization with its current tokens.
type OAuthGrant struct {
	ID         int64
	ClientID   string
	ClientName string
	Resource   string
	Scope      string
	ApprovedBy string
	CreatedAt  time.Time
	LastUsedAt time.Time
	RevokedAt  time.Time // zero = active
	// AccessExpiresAt is the current access token's expiry.
	AccessExpiresAt time.Time
	// AccountID is the person the agent acts for (0: grant of the single-user version); Owner and
	// OwnerAdmin are that person's email and admin flag.
	AccountID  int64
	Owner      string
	OwnerAdmin bool
}

// ValidPKCEChallenge reports whether c is a S256 challenge: base64url of 32 bytes (RFC 7636).
func ValidPKCEChallenge(c string) bool {
	if len(c) != 43 {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(c)
	return err == nil
}

// VerifyPKCE checks a code verifier (43-128 unreserved characters) against a S256 challenge in
// constant time (RFC 7636 §4.6).
func VerifyPKCE(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	if strings.ContainsFunc(verifier, func(r rune) bool {
		return (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && (r < '0' || r > '9') && !strings.ContainsRune("-._~", r)
	}) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}

// ValidScope reports whether a requested scope string ("" = default) only asks for what the
// service grants: read and/or publish.
func ValidScope(scope string) bool {
	for _, s := range strings.Fields(scope) {
		if s != ScopePublish && s != ScopeRead {
			return false
		}
	}
	return true
}

// GrantedScope is the scope granted for a valid request: publish unless only read was asked for
// (publish includes read; FR-107).
func GrantedScope(scope string) string {
	f := strings.Fields(scope)
	if len(f) > 0 && !slices.Contains(f, ScopePublish) {
		return ScopeRead
	}
	return ScopePublish
}
