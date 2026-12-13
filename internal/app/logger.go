package app

import (
	"io"
	"log/slog"

	"github.com/Nyv3n/webmcp-kit/logx"

	"slipway/internal/auth"
	"slipway/internal/config"
)

// NewLogger is the service's logger: JSON lines at SLIPWAY_LOG_LEVEL through the kit's redactor, which
// replaces every sw?_ credential, the configured secrets and, unless SLIPWAY_LOG_EMAILS, email
// addresses.
func NewLogger(cfg config.Config, w io.Writer) *slog.Logger {
	return logx.New(w, cfg.LogLevel, logx.NewRedactor(auth.Tokens.RedactPattern(),
		[]string{cfg.AdminToken, cfg.OIDC.ClientSecret}, !cfg.LogEmails))
}
