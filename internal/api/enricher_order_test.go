package api

import (
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// TestEnricherOrderStageBeforeCorrelator (FR-20, FR-32, FR-40): the stage
// detector runs before the parent correlator, so the change id carried by
// a sub-agent's stage event reaches the correlator, and the report it
// derives for that sub-agent names the change. With the correlator first,
// it never sees the stage event and the report has no change. Recorded
// Claude Code 2.1.332 payloads of one session: main's Agent call, the
// sub-agent's start, its `openspec validate add-auth`, its stop, and the
// call's result.
func TestEnricherOrderStageBeforeCorrelator(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000001"
	const child = "a66ac15846127ede3"
	it := newIngestT(t, func(o *IngestOptions) { o.Stage = hermeticStage(t) })
	bodies := [][]byte{
		recorded(t, "pre-tool-use-agent.json", func(map[string]any) {}),
		recorded(t, "subagent-start.json", func(map[string]any) {}),
		recorded(t, "pre-tool-use-bash-subagent.json", func(m map[string]any) {
			m["tool_input"] = map[string]any{"command": "openspec validate add-auth --strict"}
		}),
		recorded(t, "subagent-stop.json", func(map[string]any) {}),
		recorded(t, "post-tool-use-agent.json", func(map[string]any) {}),
	}
	for _, b := range bodies {
		assertHookBody(t, it.post("/v1/hooks/claude-code", b, nil), "{}")
	}
	var stageSeen, reported bool
	for _, e := range it.logs(t)[session] {
		switch {
		case e.Kind == event.KindStageEnter && e.Agent.ID == child:
			stageSeen = e.ChangeID == "add-auth"
		case e.Kind == event.KindMsgReport:
			reported = true
			if !stageSeen {
				t.Fatalf("report %s logged before the sub-agent's stage event", e.ID)
			}
			if e.ChangeID != "add-auth" {
				t.Errorf("report change_id %q, want add-auth: the correlator did not see the stage event's change", e.ChangeID)
			}
		}
	}
	if !reported {
		t.Fatal("no msg.report in the log")
	}
}
