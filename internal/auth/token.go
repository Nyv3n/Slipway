package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

// TokenKind is the prefix that identifies what a token grants.
type TokenKind string

// Token kinds. Prefixes make leaked tokens recognizable by secret scanners and let the server reject
// a token of the wrong kind before any lookup.
const (
	// KindProject is the prefix of project tokens from the single-user version; they live on only as
	// migrated deploy tokens.
	KindProject TokenKind = "pmp_"
	KindAdmin   TokenKind = "pma_"
	KindUpload  TokenKind = "pmu_"
	// KindAccess and KindRefresh are OAuth tokens of approved agents (FR-096).
	KindAccess  TokenKind = "pmo_"
	KindRefresh TokenKind = "pmr_"
	// KindSession is a website session cookie value; KindDeploy a per-project deploy token (FR-104,
	// FR-108).
	KindSession TokenKind = "pms_"
	KindDeploy  TokenKind = "pmd_"
	// KindDownload is a single-use download link for the clipboard helper (FR-065).
	KindDownload TokenKind = "pml_"
)

const (
	tokenBytes   = 32
	tokenBodyLen = 43 // base64url (no padding) of 32 bytes
)

// ErrMalformedToken is returned for tokens that cannot be valid.
var ErrMalformedToken = errors.New("auth: malformed token")

// ErrWrongTokenKind is returned when a token of another kind is presented.
var ErrWrongTokenKind = errors.New("auth: wrong token kind")

// NewToken returns a fresh 256-bit random token and its SHA-256 hash. Only the hash is stored;
// SHA-256 is appropriate (and fast) for high-entropy secrets, no slow KDF is needed.
func NewToken(kind TokenKind) (plain string, hash [32]byte, err error) {
	var raw [tokenBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", hash, err
	}
	plain = string(kind) + base64.RawURLEncoding.EncodeToString(raw[:])
	return plain, HashToken(plain), nil
}

// HashToken returns the storage hash of a token.
func HashToken(plain string) [32]byte {
	return sha256.Sum256([]byte(plain))
}

// ParseToken validates the token shape and returns its kind. It does not check that the token
// exists; callers look up HashToken(plain).
func ParseToken(plain string) (TokenKind, error) {
	if len(plain) != 4+tokenBodyLen {
		return "", ErrMalformedToken
	}
	kind := TokenKind(plain[:4])
	switch kind {
	case KindProject, KindAdmin, KindUpload, KindAccess, KindRefresh, KindSession, KindDeploy, KindDownload:
	default:
		return "", ErrMalformedToken
	}
	body := plain[4:]
	if strings.ContainsFunc(body, func(r rune) bool { return !isBase64URL(r) }) {
		return "", ErrMalformedToken
	}
	return kind, nil
}

// RequireKind validates plain and checks that it is of the wanted kind, returning its hash.
func RequireKind(plain string, want TokenKind) ([32]byte, error) {
	kind, err := ParseToken(plain)
	if err != nil {
		return [32]byte{}, err
	}
	if kind != want {
		return [32]byte{}, ErrWrongTokenKind
	}
	return HashToken(plain), nil
}

// Hint returns the last four characters of a token for display ("…a1B2").
func Hint(plain string) string {
	if len(plain) < 4 {
		return ""
	}
	return plain[len(plain)-4:]
}

func isBase64URL(r rune) bool {
	return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_'
}
