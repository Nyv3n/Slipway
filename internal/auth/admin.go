package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"os"
	"strings"
)

const minBreakGlassLen = 32

// BreakGlass verifies the configured break-glass admin token. The token comes from the
// environment or a file at start; it is never generated, stored or revealed. Only its hash is kept
// in memory.
type BreakGlass struct {
	hash [32]byte
	set  bool
}

// NewBreakGlass reads the token from token (SLIPWAY_ADMIN_TOKEN) or else from file
// (SLIPWAY_ADMIN_TOKEN_FILE). Without either, or when disabled, no token is accepted.
func NewBreakGlass(token, file string, disabled bool) (*BreakGlass, error) {
	if token == "" && file != "" {
		b, err := os.ReadFile(file) //nolint:gosec // G304: the operator names the secret file
		if err != nil {
			return nil, fmt.Errorf("read admin token file: %w", err)
		}
		token = string(b)
	}
	token = strings.TrimSpace(token)
	if token == "" || disabled {
		return &BreakGlass{}, nil
	}
	if len(token) < minBreakGlassLen {
		return nil, fmt.Errorf("the break-glass admin token must be at least %d characters", minBreakGlassLen)
	}
	return &BreakGlass{hash: sha256.Sum256([]byte(token)), set: true}, nil
}

// Enabled reports whether a break-glass token is configured.
func (b *BreakGlass) Enabled() bool { return b != nil && b.set }

// Verify reports whether plain is the break-glass token (constant-time comparison of hashes).
func (b *BreakGlass) Verify(_ context.Context, plain string) (bool, error) {
	if !b.Enabled() {
		return false, nil
	}
	got := sha256.Sum256([]byte(plain))
	return subtle.ConstantTimeCompare(got[:], b.hash[:]) == 1, nil
}
