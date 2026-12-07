package sqlite

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"publishermcp/internal/domain"
)

// AppendEvent writes an outbox event inside tx, so it commits atomically with the change it
// describes (transactional outbox). An empty ID gets a fresh UUIDv7. The returned event carries its
// position.
func AppendEvent(ctx context.Context, tx Tx, e domain.Event) (domain.Event, error) {
	if e.ID == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return e, fmt.Errorf("event id: %w", err)
		}
		e.ID = id.String()
	}
	var version any
	if e.Version != "" {
		version = e.Version
	}
	err := tx.QueryRowContext(ctx, `INSERT INTO event (event_id, type, project, version, occurred_at, payload)
		VALUES (?, ?, ?, ?, ?, ?) RETURNING position`,
		e.ID, e.Type, e.Project, version, ms(e.OccurredAt), string(e.Payload)).Scan(&e.Position)
	if err != nil {
		return e, fmt.Errorf("append event: %w", err)
	}
	return e, nil
}
