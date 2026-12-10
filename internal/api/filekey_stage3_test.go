package api

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
)

// TestFileToolHooksFailOpen_NFR05 is the fail-open check of
// crew-card-liveliness task 8.2 (NFR-05, FR-11, claude-code-adapter "Hook
// response unchanged"): with the ingest queue full, every file-writing tool
// hook of the NFR-01 mix (Edit, Write, a failed Write, NotebookEdit) and a
// malformed Edit body are answered 200 {} at once, never with a decision,
// updatedInput, or continue, and the events are dropped and counted rather
// than slowing the handler.
func TestFileToolHooksFailOpen_NFR05(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	it := newIngestT(t, func(o *IngestOptions) {
		o.queueSize, o.sessionQueue = 1, 1
		o.Enrichers = []func(string) pipeline.Enricher{func(string) pipeline.Enricher {
			return pipeline.EnricherFunc(func(e event.Event) []event.Event {
				once.Do(func() { <-release }) // the first event holds the session goroutine
				return []event.Event{e}
			})
		}}
	})
	defer close(release)

	var bodies [][]byte
	for _, m := range fileToolBodies(t) {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, b)
	}
	malformed := []byte(`{"hook_event_name":"PostToolUse","tool_name":"Edit","tool_input":{"file_path":`)
	bodies = append(bodies, malformed)

	for round := 0; round < 3; round++ {
		for i, b := range bodies {
			start := time.Now()
			assertHookBody(t, it.post("/v1/hooks/claude-code", b, nil), "{}")
			if d := time.Since(start); d > 500*time.Millisecond {
				t.Errorf("NFR-05: round %d body %d waited %s with the queue full", round, i, d)
			}
		}
	}
	if st := it.in.Pipeline().Stats(); st.Dropped == 0 {
		t.Errorf("NFR-05: queue full, yet nothing was dropped: %+v", st)
	}
}
