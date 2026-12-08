package events

import (
	"encoding/json"
	"time"

	"publishermcp/internal/domain"
)

type envelopeProject struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

type envelope struct {
	Position   int64           `json:"position"`
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	OccurredAt string          `json:"occurred_at"`
	Project    envelopeProject `json:"project"`
	Data       json.RawMessage `json:"data"`
}

// Envelope renders an event as the JSON envelope shared by GET /events, the SSE stream and webhook
// bodies (contracts/events.md).
func Envelope(e domain.Event) ([]byte, error) {
	data := json.RawMessage(e.Payload)
	if len(data) == 0 {
		data = json.RawMessage("{}")
	}
	display := e.ProjectDisplay
	if display == "" {
		display = e.Project
	}
	return json.Marshal(envelope{
		Position:   e.Position,
		ID:         e.ID,
		Type:       e.Type,
		OccurredAt: e.OccurredAt.UTC().Format("2006-01-02T15:04:05.000Z"),
		Project:    envelopeProject{Name: e.Project, DisplayName: display},
		Data:       data,
	})
}

// TestEvent is the synthetic event sent by "test listener"; it is never stored (position 0).
func TestEvent(id string, project, display string, now time.Time) domain.Event {
	payload, _ := json.Marshal(map[string]string{"message": "Test event from PublisherMCP. Receivers can ignore it."})
	return domain.Event{ID: id, Type: domain.EventTest, Project: project, ProjectDisplay: display, OccurredAt: now, Payload: payload}
}
