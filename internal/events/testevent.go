package events

import (
	"encoding/json"
	"time"

	"publishermcp/internal/domain"
)

// TestEvent is the synthetic event sent by "test listener"; it is never stored (position 0).
func TestEvent(id, project, display string, now time.Time) domain.Event {
	payload, _ := json.Marshal(map[string]string{"message": "Test event from PublisherMCP. Receivers can ignore it."})
	return domain.Event{ID: id, Type: domain.EventTest, Project: project, ProjectDisplay: display, OccurredAt: now, Payload: payload}
}
