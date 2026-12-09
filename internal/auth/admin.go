package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
)

// Admin credential sources.
const (
	SourceGenerated = "generated"
	SourceEnv       = "env"
	SourceFile      = "file"
)

const minSuppliedTokenLen = 32

// AdminStore persists the admin credential hash (implemented by the storage layer).
type AdminStore interface {
	AdminCredential(ctx context.Context) (hash [32]byte, source string, found bool, err error)
	SetAdminCredential(ctx context.Context, hash [32]byte, source string) error
}

// AdminOptions configure the bootstrap.
type AdminOptions struct {
	Token     string // PUBLISHER_ADMIN_TOKEN
	TokenFile string // PUBLISHER_ADMIN_TOKEN_FILE
	// RevealPath is where a generated token is written once (0600), e.g. /data/admin-token.txt.
	RevealPath string
}

// Admin verifies and rotates the admin credential.
type Admin struct {
	store      AdminStore
	revealPath string
	log        *slog.Logger
}

// ErrAdminTokenExternal is returned when rotation is attempted for an env/file-supplied token.
var ErrAdminTokenExternal = errors.New("auth: the admin token is supplied by environment or file; rotate it there")

// BootstrapAdmin ensures an admin credential exists (FR-009). Precedence: environment variable,
// token file, stored credential, newly generated credential. A generated token is revealed exactly
// once: in the startup log and in RevealPath.
func BootstrapAdmin(ctx context.Context, store AdminStore, opts AdminOptions, log *slog.Logger) (*Admin, error) {
	a := &Admin{store: store, revealPath: opts.RevealPath, log: log}

	supplied, source, err := suppliedToken(opts)
	if err != nil {
		return nil, err
	}
	if supplied != "" {
		if err := store.SetAdminCredential(ctx, HashToken(supplied), source); err != nil {
			return nil, err
		}
		log.Info("admin credential loaded", "source", source)
		return a, nil
	}

	_, storedSource, found, err := store.AdminCredential(ctx)
	if err != nil {
		return nil, err
	}
	if found {
		log.Info("admin credential present", "source", storedSource)
		return a, nil
	}
	plain, err := a.generate(ctx, true)
	if err != nil {
		return nil, err
	}
	// Deliberate, one-time reveal required by FR-009; never logged again.
	log.Warn("generated admin token (shown once; also written to the reveal file)",
		"admin_token", plain, "file", opts.RevealPath)
	return a, nil
}

func suppliedToken(opts AdminOptions) (token, source string, err error) {
	switch {
	case opts.Token != "":
		token, source = strings.TrimSpace(opts.Token), SourceEnv
	case opts.TokenFile != "":
		b, err := os.ReadFile(opts.TokenFile)
		if err != nil {
			return "", "", fmt.Errorf("read admin token file: %w", err)
		}
		token, source = strings.TrimSpace(string(b)), SourceFile
	default:
		return "", "", nil
	}
	if len(token) < minSuppliedTokenLen {
		return "", "", fmt.Errorf("supplied admin token must be at least %d characters", minSuppliedTokenLen)
	}
	return token, source, nil
}

func (a *Admin) generate(ctx context.Context, reveal bool) (string, error) {
	plain, hash, err := NewToken(KindAdmin)
	if err != nil {
		return "", err
	}
	if reveal && a.revealPath != "" {
		if err := os.WriteFile(a.revealPath, []byte(plain+"\n"), 0o600); err != nil {
			return "", fmt.Errorf("write admin token file: %w", err)
		}
	}
	if err := a.store.SetAdminCredential(ctx, hash, SourceGenerated); err != nil {
		return "", err
	}
	return plain, nil
}

// Verify reports whether plain is the admin token (constant-time comparison of hashes).
func (a *Admin) Verify(ctx context.Context, plain string) (bool, error) {
	stored, _, found, err := a.store.AdminCredential(ctx)
	if err != nil || !found {
		return false, err
	}
	got := HashToken(plain)
	return subtle.ConstantTimeCompare(got[:], stored[:]) == 1, nil
}

// Rotate replaces a generated admin token and returns the new one, shown once to the caller only:
// it is not written to the reveal file, and a reveal file left from the first start is removed
// because its token no longer works.
func (a *Admin) Rotate(ctx context.Context) (string, error) {
	_, source, found, err := a.store.AdminCredential(ctx)
	if err != nil {
		return "", err
	}
	if found && source != SourceGenerated {
		return "", ErrAdminTokenExternal
	}
	plain, err := a.generate(ctx, false)
	if err != nil {
		return "", err
	}
	if a.revealPath != "" {
		if err := os.Remove(a.revealPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			a.log.Warn("could not remove the stale admin token file", "file", a.revealPath, "error", err)
		}
	}
	return plain, nil
}
