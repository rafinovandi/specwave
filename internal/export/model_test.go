package export

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// TestRedactedExportKeepsModelDropsNotePath is show-agent-models task 4.4
// (FR-71, SEC-06; design D8): a redacted export keeps the agent.model the
// context meter puts on usage.tokens, keeps only the type of the prompt and
// turn-end notes, and carries no transcript_path the adapter put on those
// notes. The content export keeps both.
func TestRedactedExportKeepsModelDropsNotePath(t *testing.T) {
	const (
		model = "claude-sonnet-4-5-20250929"
		path  = "/home/u/.claude/projects/-home-u-proj/00000000-0000-4000-8000-0000000000aa.jsonl"
	)
	ts := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	mk := func(kind event.Kind, agent event.Agent, payload string) event.Event {
		ts = ts.Add(time.Second)
		return event.Event{V: event.SchemaVersion, ID: event.NewID(), TS: ts, Harness: "claude-code",
			SessionID: "s-model", Agent: agent, Kind: kind, Payload: json.RawMessage(payload)}
	}
	events := []event.Event{
		mk(event.KindNote, event.Agent{ID: event.MainAgentID},
			`{"type":"user_prompt","prompt_hash":"x","prompt_len":3,"transcript_path":"`+path+`"}`),
		mk(event.KindUsageTokens, event.Agent{ID: event.MainAgentID, Model: model},
			`{"context_tokens":900,"peak_context_tokens":900,"window":200000}`),
		mk(event.KindUsageTokens, event.Agent{ID: "a1"}, `{"unavailable":true,"reason":"unsafe_path"}`),
		mk(event.KindNote, event.Agent{ID: event.MainAgentID},
			`{"type":"turn_end","resumed":false,"transcript_path":"`+path+`"}`),
	}
	for _, e := range events {
		if err := e.Validate(); err != nil {
			t.Fatalf("test event invalid: %v", err)
		}
	}

	t.Run("Event", func(t *testing.T) {
		for _, e := range events {
			got := Event(e, false)
			if got.Agent != e.Agent {
				t.Errorf("%s: agent %+v, want the envelope's %+v", e.Kind, got.Agent, e.Agent)
			}
			if bytes.Contains(got.Payload, []byte("transcript_path")) {
				t.Errorf("%s: redacted payload %s keeps transcript_path", e.Kind, got.Payload)
			}
			if e.Kind == event.KindNote {
				var p map[string]json.RawMessage
				if err := json.Unmarshal(got.Payload, &p); err != nil || len(p) != 1 || p["type"] == nil {
					t.Errorf("redacted note payload %s, want only its type", got.Payload)
				}
			}
			if full := Event(e, true); !bytes.Equal(full.Payload, e.Payload) && e.Kind == event.KindNote {
				t.Errorf("content export changed the note payload: %s", full.Payload)
			}
		}
	})

	t.Run("export files", func(t *testing.T) {
		html, jsonl := build(t, events, false)
		for name, out := range map[string][]byte{"html": html, "events.jsonl": jsonl} {
			if bytes.Contains(out, []byte("transcript_path")) || bytes.Contains(out, []byte("/home/u/.claude")) {
				t.Errorf("%s holds the note's transcript path", name)
			}
			if !bytes.Contains(out, []byte(`"model":"`+model+`"`)) {
				t.Errorf("%s lacks agent.model %s", name, model)
			}
		}
		var models, notes int
		for _, line := range strings.Split(strings.TrimSpace(string(jsonl)), "\n") {
			e, err := event.Decode([]byte(line))
			if err != nil {
				t.Fatal(err)
			}
			switch e.Kind {
			case event.KindUsageTokens:
				if e.Agent.Model == model {
					models++
				}
			case event.KindNote:
				var p map[string]json.RawMessage
				if json.Unmarshal(e.Payload, &p) == nil && len(p) == 1 && p["type"] != nil {
					notes++
				}
			}
		}
		if models != 1 || notes != 2 {
			t.Errorf("events.jsonl: %d readings with the model (want 1), %d notes with only a type (want 2)", models, notes)
		}
	})
}
