package project

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

// Steering goldens (add-steering-queue, FR-6A): the note rules of
// testdata/sessions/README.md, for the Go projector and the TypeScript
// reducer alike.
func init() {
	generated["steering-notes"] = steeringNoteEvents
	generated["cap-notes"] = capNoteEvents
}

func noteQueued(id, text string) obj { return obj{"note_id": id, "text": text} }

func noteVia(id, via string) obj { return obj{"note_id": id, "via": via} }

// steeringNoteEvents: queued, delivered at tool.pre and tool.post, delivered
// as a block at agent.stop (the agent goes back to work), withdrawn, expired
// at agent.stop and at session.end; events that change nothing (a second
// transition, a repeated or missing note_id, a note of another agent, an
// unknown note); a capture-off note (no text) and a note cut to 2,000 code
// points.
func steeringNoteEvents() []event.Event {
	b := newLog('G', 15, "7d2e9b40-3c1a-4e5f-8b6d-a20000000a01")
	a1, b1 := sub("a1", "backend-engineer"), sub("b1", "frontend-engineer")
	b.add(event.KindSessionStart, mainAgent, "", startCwd)
	b.add(event.KindAgentSpawn, a1, "add-auth", obj{"transcript_path": "/t/agent-a1.jsonl"})
	b.add(event.KindAgentSpawn, b1, "", obj{"transcript_path": "/t/agent-b1.jsonl"})
	b.add(event.KindSteerQueued, event.Agent{ID: "a1"}, "", noteQueued("n-1", "Use the scratch database, not staging."))
	b.add(event.KindSteerQueued, event.Agent{ID: "a1"}, "", noteQueued("n-2", "Then run the tests."))
	b.add(event.KindSteerQueued, event.Agent{ID: "b1"}, "", noteQueued("n-3", "Check the copy."))
	b.add(event.KindToolPre, a1, "add-auth", obj{"tool": "Bash", "call_id": "c1", "summary": "go test ./..."})
	b.add(event.KindSteerDelivered, event.Agent{ID: "a1"}, "", noteVia("n-1", "tool.pre"))
	b.add(event.KindSteerDelivered, event.Agent{ID: "a1"}, "", noteVia("n-1", "tool.post")) // already delivered: nothing
	b.add(event.KindSteerWithdrawn, event.Agent{ID: "b1"}, "", obj{"note_id": "n-3"})
	b.add(event.KindSteerDelivered, event.Agent{ID: "b1"}, "", noteVia("n-3", "tool.pre"))       // withdrawn: nothing
	b.add(event.KindSteerQueued, event.Agent{ID: "a1"}, "", noteQueued("n-1", "a repeated id"))  // first wins
	b.add(event.KindSteerQueued, event.Agent{ID: "a1"}, "", obj{"text": "no note_id"})           // ignored
	b.add(event.KindSteerQueued, event.Agent{ID: "a1"}, "", obj{"note_id": 7, "text": "x"})      // not a string: ignored
	b.add(event.KindSteerDelivered, event.Agent{ID: "a1"}, "", noteVia("n-unknown", "tool.pre")) // unknown: nothing
	b.add(event.KindSteerQueued, event.Agent{ID: "b1"}, "", noteQueued("n-4", "Use the design tokens."))
	b.add(event.KindToolPost, b1, "", obj{"tool": "Edit", "call_id": "c2"})
	b.add(event.KindSteerDelivered, event.Agent{ID: "b1"}, "", noteVia("n-4", "tool.post"))
	b.add(event.KindSteerDelivered, event.Agent{ID: "a1"}, "", noteVia("n-4", "tool.pre")) // b1's note on a1: nothing
	// a1 stops with n-2 queued: the stop is blocked, so a1 runs again.
	b.add(event.KindAgentStop, a1, "add-auth", obj{"exit": "done"})
	b.add(event.KindSteerDelivered, event.Agent{ID: "a1"}, "", noteVia("n-2", "agent.stop"))
	b.add(event.KindSteerQueued, event.Agent{ID: "a1"}, "", noteQueued("n-5", "One more thing."))
	b.add(event.KindAgentStop, a1, "add-auth", obj{"exit": "done"})
	b.add(event.KindSteerExpired, event.Agent{ID: "a1"}, "", noteVia("n-5", "agent.stop"))
	b.add(event.KindSteerExpired, event.Agent{ID: "a1"}, "", noteVia("n-5", "session.end")) // already expired
	// Notes for the orchestrator: capture off (no text), and a text cut to
	// 2,000 code points; both expire at session.end.
	b.add(event.KindSteerQueued, mainAgent, "", obj{"note_id": "n-6", "text_hash": strings.Repeat("ab", 32), "text_len": 12})
	b.add(event.KindSteerQueued, mainAgent, "", noteQueued("n-7", strings.Repeat("\U0001F642", MaxMessageText+1)))
	b.add(event.KindSessionEnd, mainAgent, "", obj{"reason": "prompt_input_exit"})
	b.add(event.KindSteerExpired, mainAgent, "", noteVia("n-6", "session.end"))
	b.add(event.KindSteerExpired, mainAgent, "", noteVia("n-7", "session.end"))
	return b.out
}

// capNoteEvents: MaxNotesPerAgent notes for one agent; three leave the queued
// state (two delivered, one withdrawn), so the next three notes each remove
// the oldest of those; then every note is queued and two more are refused
// (Dropped.Notes 2). A refused note's later delivery changes nothing.
func capNoteEvents() []event.Event {
	b := newLog('H', 16, "7d2e9b40-3c1a-4e5f-8b6d-a20000000b01")
	a1 := event.Agent{ID: "a1"}
	b.add(event.KindSessionStart, mainAgent, "", startCwd)
	b.add(event.KindAgentSpawn, sub("a1", "backend-engineer"), "", nil)
	id := func(i int) string { return fmt.Sprintf("n-%02d", i) }
	for i := 0; i < MaxNotesPerAgent; i++ {
		b.add(event.KindSteerQueued, a1, "", noteQueued(id(i), "note "+id(i)))
	}
	b.add(event.KindSteerDelivered, a1, "", noteVia(id(3), "tool.pre"))
	b.add(event.KindSteerWithdrawn, a1, "", obj{"note_id": id(1)})
	b.add(event.KindSteerDelivered, a1, "", noteVia(id(7), "tool.post"))
	for i := MaxNotesPerAgent; i < MaxNotesPerAgent+5; i++ {
		b.add(event.KindSteerQueued, a1, "", noteQueued(id(i), "note "+id(i)))
	}
	b.add(event.KindSteerDelivered, a1, "", noteVia(id(MaxNotesPerAgent+4), "tool.pre"))
	return b.out
}

// TestSteeringGoldens checks the committed steering states against FR-6A
// directly, besides the exact match of TestGoldenSessions.
func TestSteeringGoldens(t *testing.T) {
	s := readGoldenState(t, "steering-notes")
	type want struct{ status, via string }
	notes := func(ag string) map[string]Note {
		out := map[string]Note{}
		for _, n := range s.Agents[ag].Notes {
			out[n.ID] = n
		}
		return out
	}
	checks := map[string]map[string]want{
		"a1":   {"n-1": {NoteDelivered, "tool.pre"}, "n-2": {NoteDelivered, "agent.stop"}, "n-5": {NoteExpired, "agent.stop"}},
		"b1":   {"n-3": {NoteWithdrawn, ""}, "n-4": {NoteDelivered, "tool.post"}},
		"main": {"n-6": {NoteExpired, "session.end"}, "n-7": {NoteExpired, "session.end"}},
	}
	for ag, ns := range checks {
		got := notes(ag)
		if len(got) != len(ns) {
			t.Errorf("%s notes %v, want %d", ag, got, len(ns))
		}
		for id, w := range ns {
			n := got[id]
			if n.Status != w.status || n.Via != w.via || n.QueuedAt.IsZero() || n.DeliveredAt.IsZero() != (w.status != NoteDelivered) {
				t.Errorf("%s %s = %+v, want %s via %q", ag, id, n, w.status, w.via)
			}
		}
	}
	if n := notes("a1")["n-1"]; n.Text != "Use the scratch database, not staging." {
		t.Errorf("first queued text wins: %q", n.Text)
	}
	if n := notes("main"); n["n-6"].Text != "" || utf8.RuneCountInString(n["n-7"].Text) != MaxMessageText {
		t.Errorf("main notes: capture-off text %q, cut text %d code points", n["n-6"].Text, utf8.RuneCountInString(n["n-7"].Text))
	}
	if a1 := s.Agents["a1"]; a1.Status != AgentDone || a1.EndedAt.IsZero() {
		t.Errorf("a1 after its final stop: %s, ended %v", a1.Status, a1.EndedAt)
	}

	// Mid-log: after the blocked stop and its delivery, a1 is running again.
	evs := steeringNoteEvents()
	st := New()
	for _, e := range evs {
		st = Apply(st, e)
		if e.Kind == event.KindSteerDelivered && strings.Contains(string(e.Payload), "agent.stop") {
			if a1 := st.Agents["a1"]; a1.Status != AgentRunning || !a1.EndedAt.IsZero() {
				t.Errorf("after a block at agent.stop a1 is %s, ended %v; want running, null", a1.Status, a1.EndedAt)
			}
		}
	}

	c := readGoldenState(t, "cap-notes")
	a1 := c.Agents["a1"]
	if len(a1.Notes) != MaxNotesPerAgent || c.Dropped != (Dropped{Notes: 2}) {
		t.Fatalf("cap-notes: %d notes, dropped %+v", len(a1.Notes), c.Dropped)
	}
	var ids []string
	for _, n := range a1.Notes {
		ids = append(ids, n.ID)
		if n.Status != NoteQueued {
			t.Errorf("cap-notes: %s is %s, want every kept note queued", n.ID, n.Status)
		}
	}
	if ids[0] != "n-00" || ids[len(ids)-1] != "n-22" || strings.Contains(strings.Join(ids, ","), "n-01") ||
		strings.Contains(strings.Join(ids, ","), "n-03") || strings.Contains(strings.Join(ids, ","), "n-07") {
		t.Errorf("cap-notes: kept %v", ids)
	}
}
