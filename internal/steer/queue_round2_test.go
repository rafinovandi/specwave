package steer

import (
	"errors"
	"fmt"
	"testing"
)

// SEC-11, FR-67 (stage 5 loop round 2): the list of empty ended sessions
// EndSession keeps for making room never grows past about twice the session
// bound, however many of its ids go stale (here: each session restarted,
// so StartSession forgets it).
func TestEndedEmptyStaysBounded(t *testing.T) {
	q := New(Direct)
	for i := range 3 * MaxTrackedAgents {
		id := fmt.Sprintf("s%d", i)
		q.EndSession(id)
		q.StartSession(id)
		if n := len(q.endedEmpty); n > 2*MaxTrackedAgents+1 {
			t.Fatalf("after %d sessions endedEmpty holds %d ids", i+1, n)
		}
	}
	if len(q.sessions) != 0 {
		t.Errorf("%d sessions tracked, want 0", len(q.sessions))
	}
	q.EndSession("a")
	q.EndSession("a") // known: not listed twice
	if q.compactEndedEmpty(); len(q.endedEmpty) != 1 || q.endedEmpty[0] != "a" {
		t.Errorf("after compaction endedEmpty = %v, want [a]", q.endedEmpty)
	}
}

// FR-69 (stage 5 round 3 follow-up 1, user decision 2026-12-01): an agent
// whose stop block is restored from a log that shows it ended ranks as
// evictable (endedInLog), but once it is live again, respawned (Spawn) or
// sent a note (Push), it is a live agent whose stop block is used and must
// never be evicted, or a later stop could block it a second time. At the
// MaxTrackedAgents bound with every other entry holding a note, a push for
// a new agent then finds no room (ErrFull) and the agent keeps its flag.
// Without the clearing in Spawn or Push the agent is evicted and the push
// succeeds.
func TestLiveAgainClearsEndedInLog_FR69(t *testing.T) {
	const r = "restored-agent"
	tests := []struct {
		name  string
		alive func(t *testing.T, q *Queue)
	}{
		{"respawned", func(t *testing.T, q *Queue) { q.Spawn(sess, r) }},
		{"sent a note", func(t *testing.T, q *Queue) {
			n := mustPush(t, q, note(r, "after the restart"))
			if d, ok := q.Take(sess, r, ViaToolPre); !ok || d.Note.ID != n.ID {
				t.Fatalf("Take = %+v %v, want the note", d, ok)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := New(Direct)
			q.Recover(sess, "claude-code", []RecoveredAgent{{AgentID: r, StopBlocked: true, Ended: true}})
			if a := q.sessions[sess].agents[r]; a == nil || !a.stopBlocked || !a.endedInLog {
				t.Fatalf("after Recover entry = %+v, want stop-blocked and ended in the log", a)
			}
			tt.alive(t, q)
			for i := 1; i < MaxTrackedAgents; i++ {
				mustPush(t, q, note(fmt.Sprintf("busy-%d", i), "x"))
			}
			if _, err := q.Push(note("newcomer", "x"), nil); !errors.Is(err, ErrFull) {
				t.Fatalf("push at the bound = %v, want ErrFull (the live, stop-blocked agent kept)", err)
			}
			mustPush(t, q, note(r, "before finishing"))
			if _, block, _ := q.Stop(sess, r); block {
				t.Error("the agent was blocked a second time at its stop")
			}
		})
	}
}
