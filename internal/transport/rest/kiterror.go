package rest

import (
	"errors"

	"github.com/Nyv3n/webmcp-kit/httpx"

	"slipway/internal/domain"
)

// KitError hands a domain error to the kit, which writes it as a problem with the same fields.
func KitError(err error) error {
	var de *domain.Error
	if errors.As(err, &de) {
		return &httpx.Error{Code: de.Code, Detail: de.Detail, Field: de.Field, Rule: de.Rule, Value: de.Value, Suggestion: de.Suggestion}
	}
	return err
}
