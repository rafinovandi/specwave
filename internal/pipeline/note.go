package pipeline

import (
	"encoding/json"
	"time"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/event"
)

// NoteHarness is the harness of a note made when no harness is known (a
// hook posted to a harness without an adapter, a drop with no harness). It
// names Specwave itself and passes event.ValidIdent.
const NoteHarness = brand.Name

// Note returns a valid note event for sessionID, attributed to the
// orchestrator, stamped with now truncated to whole milliseconds in UTC, with
// a fresh event.NewID. An unusable session id becomes UnknownSession and an
// unusable harness NoteHarness. payload must hold a "type" string; values
// must be JSON-encodable (a failure encodes {"type":"encode_error"}).
func Note(sessionID, harness string, now time.Time, payload map[string]any) event.Event {
	if !event.ValidIdent(sessionID) {
		sessionID = UnknownSession
	}
	if !event.ValidIdent(harness) {
		harness = NoteHarness
	}
	data, err := json.Marshal(payload)
	if err != nil {
		data = []byte(`{"type":"encode_error"}`)
	}
	return event.Event{
		V:         event.SchemaVersion,
		ID:        event.NewID(),
		TS:        now.UTC().Truncate(time.Millisecond),
		Harness:   harness,
		SessionID: sessionID,
		Agent:     event.Agent{ID: event.MainAgentID},
		Kind:      event.KindNote,
		Payload:   data,
	}
}
