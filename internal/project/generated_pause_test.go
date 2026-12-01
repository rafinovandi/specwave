package project

import (
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// Pause golden (add-soft-pause, FR-6C): the agent.pause and agent.resume
// rules of testdata/sessions/README.md, for the Go projector and the
// TypeScript reducer alike.
func init() {
	generated["steering-pause"] = pauseEvents
}

func pauseReason(r string) obj { return obj{"reason": r} }

// pauseEvents: a user pause and a user resume (a note queued meanwhile is
// delivered only after the resume), a pause that expires, a pause on the
// orchestrator, a pause lifted by the agent's stop and one by the session's
// end, pauses that change nothing (an ended agent, an ended session, a
// resume of an agent not paused), and a pause after the session resumed
// that stays in the final state.
func pauseEvents() []event.Event {
	b := newLog('J', 17, "7d2e9b40-3c1a-4e5f-8b6d-a20000000c01")
	a1, b1, c1 := sub("a1", "backend-engineer"), sub("b1", "frontend-engineer"), sub("c1", "qa-engineer")
	b.add(event.KindSessionStart, mainAgent, "", startCwd)
	b.add(event.KindAgentSpawn, a1, "add-auth", nil)
	b.add(event.KindAgentSpawn, b1, "", nil)
	b.add(event.KindAgentSpawn, c1, "", nil)
	b.add(event.KindAgentPause, event.Agent{ID: "a1"}, "", pauseReason("user"))
	b.add(event.KindSteerQueued, event.Agent{ID: "a1"}, "", noteQueued("n-1", "Use the scratch database."))
	b.add(event.KindToolPre, a1, "add-auth", obj{"tool": "Bash", "call_id": "c1", "summary": "make migrate"}) // denied, note stays queued
	b.add(event.KindAgentResume, event.Agent{ID: "a1"}, "", pauseReason("user"))
	b.add(event.KindToolPre, a1, "add-auth", obj{"tool": "Bash", "call_id": "c2", "summary": "make migrate"})
	b.add(event.KindSteerDelivered, event.Agent{ID: "a1"}, "", noteVia("n-1", "tool.pre"))
	b.add(event.KindAgentPause, event.Agent{ID: "b1"}, "", pauseReason("user"))
	b.add(event.KindAgentResume, event.Agent{ID: "b1"}, "", pauseReason("expired"))
	b.add(event.KindAgentResume, event.Agent{ID: "b1"}, "", pauseReason("user")) // not paused: nothing
	b.add(event.KindAgentPause, mainAgent, "", pauseReason("user"))
	b.add(event.KindAgentPause, event.Agent{ID: "a1"}, "", pauseReason("user"))
	b.add(event.KindAgentStop, a1, "add-auth", obj{"exit": "done"})                // lifts a1's pause
	b.add(event.KindAgentPause, event.Agent{ID: "a1"}, "", pauseReason("user"))    // ended agent: nothing
	b.add(event.KindAgentPause, event.Agent{ID: "c1"}, "", pauseReason("user"))    // lifted by session.end
	b.add(event.KindSessionEnd, mainAgent, "", obj{"reason": "prompt_input_exit"}) // lifts main's and c1's
	b.add(event.KindAgentPause, event.Agent{ID: "b1"}, "", pauseReason("user"))    // ended session: nothing
	b.add(event.KindSessionStart, mainAgent, "", obj{"source": "resume"})
	b.add(event.KindAgentPause, event.Agent{ID: "b1"}, "", pauseReason("user")) // stays paused
	return b.out
}

// TestPauseGolden checks the pause golden against FR-6C directly, after
// each event, besides the exact match of TestGoldenSessions.
func TestPauseGolden(t *testing.T) {
	evs := pauseEvents()
	want := [][]string{ // paused agents after each event, in id order
		nil, nil, nil, nil,
		{"a1"}, {"a1"}, {"a1"},
		nil, nil, nil,
		{"b1"}, nil, nil,
		{"main"}, {"a1", "main"},
		{"main"}, {"main"}, {"c1", "main"},
		nil, nil, nil,
		{"b1"},
	}
	if len(want) != len(evs) {
		t.Fatalf("%d expectations for %d events", len(want), len(evs))
	}
	st := New()
	for i, e := range evs {
		st = Apply(st, e)
		var got []string
		for _, id := range []string{"a1", "b1", "c1", "main"} {
			if ag := st.Agents[id]; ag != nil && ag.Paused {
				got = append(got, id)
			}
		}
		if len(got) != len(want[i]) {
			t.Fatalf("after event %d (%s): paused %v, want %v", i, e.Kind, got, want[i])
		}
		for j := range got {
			if got[j] != want[i][j] {
				t.Fatalf("after event %d (%s): paused %v, want %v", i, e.Kind, got, want[i])
			}
		}
		if e.Kind == event.KindToolPre && i == 6 {
			if n := st.Agents["a1"].Notes; len(n) != 1 || n[0].Status != NoteQueued {
				t.Errorf("note while paused: %+v, want queued", n)
			}
		}
	}
	g := readGoldenState(t, "steering-pause")
	if !g.Agents["b1"].Paused || g.Agents["a1"].Paused || g.Agents["c1"].Paused || g.Agents["main"].Paused {
		t.Errorf("golden paused flags: a1 %v b1 %v c1 %v main %v", g.Agents["a1"].Paused, g.Agents["b1"].Paused, g.Agents["c1"].Paused, g.Agents["main"].Paused)
	}
}
