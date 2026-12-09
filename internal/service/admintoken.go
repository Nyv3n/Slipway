package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"publishermcp/internal/auth"
	"publishermcp/internal/domain"
)

// AdminRotator replaces the admin credential (implemented by auth.Admin).
type AdminRotator interface {
	Rotate(ctx context.Context) (string, error)
}

// AuditRecorder writes a standalone audit entry (implemented by storage/sqlite).
type AuditRecorder interface {
	RecordAudit(ctx context.Context, e domain.AuditEntry) error
}

// AdminTokens rotates the admin credential (FR-005).
type AdminTokens struct {
	rotator AdminRotator
	audit   AuditRecorder
	now     func() time.Time
	log     *slog.Logger
}

// NewAdminTokens creates the service.
func NewAdminTokens(rotator AdminRotator, audit AuditRecorder, now func() time.Time, log *slog.Logger) *AdminTokens {
	if now == nil {
		now = time.Now
	}
	return &AdminTokens{rotator: rotator, audit: audit, now: now, log: log}
}

// Rotate issues a new admin token; the old one stops working at once. A token supplied by
// environment or file cannot be rotated here (conflict).
func (s *AdminTokens) Rotate(ctx context.Context, p Principal) (string, error) {
	if err := p.RequireAdmin(); err != nil {
		return "", err
	}
	token, err := s.rotator.Rotate(ctx)
	if errors.Is(err, auth.ErrAdminTokenExternal) {
		return "", domain.Conflict(domain.ProblemConflict,
			"The admin token is set by PUBLISHER_ADMIN_TOKEN or PUBLISHER_ADMIN_TOKEN_FILE; change it there and restart.")
	}
	if err != nil {
		return "", err
	}
	// The credential is already replaced; a failed audit write must not lose the only copy of the
	// new token, so it is logged instead of returned.
	if err := s.audit.RecordAudit(ctx, domain.AuditEntry{At: s.now().UTC(), Actor: p.Actor(), Action: "admin.token.rotate",
		Target: "admin"}); err != nil {
		s.log.ErrorContext(ctx, "audit of admin token rotation failed", "error", err)
	}
	return token, nil
}
