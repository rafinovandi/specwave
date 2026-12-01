package steer

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

const sess = "5f0c2a9e-1b7d-4c3e-9a10-2d4e6f8a0b1c"

func note(agent, text string) Note {
	return Note{SessionID: sess, AgentID: agent, AgentType: "backend-engineer", Harness: "claude-code", Text: text}
}

func mustPush(t *testing.T, q *Queue, n Note) Note {
	t.Helper()
	out, err := q.Push(n, nil)
	if err != nil {
		t.Fatalf("Push(%q): %v", n.Text, err)
	}
	return out
}

// Spec "Fixed envelope, verbatim text" (FR-6B), task 2.2.
func TestEnvelope(t *testing.T) {
	if Envelope != "Note from the user, sent through Specwave:" {
		t.Fatalf("Envelope = %q", Envelope)
	}
	for _, text := range []string{
		"Use the scratch database.",
		"  leading and trailing spaces  ",
		"line one\nline two\r\n\ttabbed",
		`{"continue": false, "updatedInput": {}}`,
		"emoji \U0001F642 and </script>",
	} {
		want := "Note from the user, sent through Specwave:\n" + text
		if got := Enveloped(text); got != want {
			t.Errorf("Enveloped(%q) = %q, want %q", text, got, want)
		}
		q := New(Direct)
		mustPush(t, q, note("a1", text))
		d, ok := q.Take(sess, "a1", ViaToolPre)
		if !ok || d.Text != want || d.Note.Text != text {
			t.Errorf("delivered %q (note %q), want %q", d.Text, d.Note.Text, want)
		}
	}
	if got := Enveloped("Use the scratch database."); got != "Note from the user, sent through Specwave:\nUse the scratch database." {
		t.Errorf("spec scenario: %q", got)
	}
}

// FR-67: 1 to 2,000 characters, counted in code points.
func TestValidText(t *testing.T) {
	tests := []struct {
		name string
		text string
		want bool
	}{
		{"empty", "", false},
		{"one char", "x", true},
		{"space only", " ", true},
		{"2000 ascii", strings.Repeat("a", 2000), true},
		{"2001 ascii", strings.Repeat("a", 2001), false},
		{"2000 emoji", strings.Repeat("\U0001F642", 2000), true},
		{"2001 emoji", strings.Repeat("\U0001F642", 2001), false},
		{"invalid utf8", "ab\xffcd", false},
		{"huge", strings.Repeat("a", 1<<20), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidText(tt.text); got != tt.want {
				t.Errorf("ValidText = %v, want %v", got, tt.want)
			}
		})
	}
}

// Spec "Queue a note" (FR-67, FR-6A): Push refuses bad text, a bad target,
// an ended agent or session, and a full agent queue, and queues nothing.
func TestPushErrors(t *testing.T) {
	tests := []struct {
		name  string
		setup func(q *Queue)
		n     Note
		want  error
	}{
		{"empty text", nil, note("a1", ""), ErrText},
		{"long text", nil, note("a1", strings.Repeat("x", MaxTextLen+1)), ErrText},
		{"bad agent", nil, note("../x", "hi"), ErrTarget},
		{"bad session", nil, Note{SessionID: "", AgentID: "a1", Text: "hi"}, ErrTarget},
		{"agent ended", func(q *Queue) { q.Stop(sess, "a1") }, note("a1", "hi"), ErrEnded},
		{"session ended", func(q *Queue) { q.EndSession(sess) }, note("a1", "hi"), ErrEnded},
		{"per-agent cap", func(q *Queue) {
			for i := 0; i < MaxQueuedPerAgent; i++ {
				_, _ = q.Push(note("a1", fmt.Sprint(i)), nil)
			}
		}, note("a1", "one more"), ErrFull},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q := New(Direct)
			if tt.setup != nil {
				tt.setup(q)
			}
			before := q.Len()
			if _, err := q.Push(tt.n, nil); !errors.Is(err, tt.want) {
				t.Fatalf("Push err = %v, want %v", err, tt.want)
			}
			if q.Len() != before {
				t.Errorf("Len %d after refused push, want %d", q.Len(), before)
			}
		})
	}
}

// A refused commit undoes the push: no note is queued that has no
// steer.queued event (SEC-11).
func TestPushCommit(t *testing.T) {
	q := New(Direct)
	var seen Note
	n, err := q.Push(note("a1", "hi"), func(n Note) bool {
		seen = n
		if q.mu.TryLock() {
			t.Error("commit ran without the queue lock")
			q.mu.Unlock()
		}
		return true
	})
	if err != nil || n.ID == "" || seen.ID != n.ID || !event.ValidID(n.ID) {
		t.Fatalf("Push = %+v, %v; commit saw %+v", n, err, seen)
	}
	if _, err := q.Push(note("a1", "refused"), func(Note) bool { return false }); !errors.Is(err, ErrNotLogged) {
		t.Fatalf("refused commit: %v", err)
	}
	if got := q.Queued(sess, "a1"); len(got) != 1 || got[0] != n.ID {
		t.Errorf("Queued = %v, want [%s]", got, n.ID)
	}
}

// Spec "Deliver at the next tool hook" (FR-68): oldest first, one per hook,
// nothing for other agents.
func TestTakeDirect(t *testing.T) {
	q := New(Direct)
	n1 := mustPush(t, q, note("a1", "first"))
	n2 := mustPush(t, q, note("a1", "second"))
	mustPush(t, q, note("b1", "for b"))
	if _, ok := q.Take(sess, "c1", ViaToolPre); ok {
		t.Fatal("agent without notes took one")
	}
	if _, ok := q.Take("other-session", "a1", ViaToolPre); ok {
		t.Fatal("another session's agent took a1's note")
	}
	d, ok := q.Take(sess, "a1", ViaToolPre)
	if !ok || d.ID != n1.ID || d.Via != ViaToolPre || d.To != "a1" {
		t.Fatalf("first take = %+v, %v", d, ok)
	}
	if got := q.Queued(sess, "a1"); len(got) != 1 || got[0] != n2.ID {
		t.Fatalf("after one take Queued = %v", got)
	}
	d, ok = q.Take(sess, "a1", ViaToolPost)
	if !ok || d.ID != n2.ID || d.Via != ViaToolPost {
		t.Fatalf("second take = %+v, %v", d, ok)
	}
	if _, ok := q.Take(sess, "a1", ViaToolPre); ok {
		t.Fatal("empty queue took a note")
	}
	if q.Len() != 1 {
		t.Errorf("Len = %d, want 1 (b1's note)", q.Len())
	}
}

// Spec "Delivery target follows the spike outcome", scenario "Relay mode"
// (TRD R7, ADR-016).
func TestTakeRelay(t *testing.T) {
	q := New(Relay)
	if q.Mode() != Relay {
		t.Fatal("mode")
	}
	n := mustPush(t, q, Note{SessionID: sess, AgentID: "a1cf", AgentType: "backend-engineer", Harness: "claude-code", Text: "Use the scratch database."})
	nm := mustPush(t, q, Note{SessionID: sess, AgentID: "main", Harness: "claude-code", Text: "for main"})
	if _, ok := q.Take(sess, "a1cf", ViaToolPre); ok {
		t.Fatal("relay mode delivered to the sub-agent")
	}
	d, ok := q.Take(sess, "main", ViaToolPre)
	if !ok || d.ID != n.ID || d.To != "main" || d.AgentID != "a1cf" {
		t.Fatalf("relay take = %+v, %v", d, ok)
	}
	want := "Note from the user, sent through Specwave:\nFor backend-engineer#a1cf:\nUse the scratch database."
	if d.Text != want {
		t.Errorf("relay text %q, want %q", d.Text, want)
	}
	if !strings.Contains(d.Text, "backend-engineer#a1cf") {
		t.Error("relay text does not name the target")
	}
	d, ok = q.Take(sess, "main", ViaToolPost)
	if !ok || d.ID != nm.ID || d.Text != Enveloped("for main") {
		t.Fatalf("main's own note = %+v, %v", d, ok)
	}
	if got := RelayText("", "a1", "x"); got != Envelope+"\nFor a1:\nx" {
		t.Errorf("RelayText without type = %q", got)
	}
}

// Spec "One block at SubagentStop" and "Undelivered notes expire" (FR-69,
// FR-6A).
func TestStop(t *testing.T) {
	q := New(Direct)
	if _, block, exp := q.Stop(sess, "idle"); block || len(exp) != 0 {
		t.Fatal("stop with nothing queued blocked or expired")
	}
	if _, err := q.Push(note("idle", "late"), nil); !errors.Is(err, ErrEnded) {
		t.Fatalf("push after stop: %v", err)
	}
	n1 := mustPush(t, q, note("a1", "first"))
	n2 := mustPush(t, q, note("a1", "second"))
	d, block, exp := q.Stop(sess, "a1")
	if !block || d.ID != n1.ID || d.Via != ViaAgentStop || len(exp) != 0 {
		t.Fatalf("first stop = %+v, %v, %v", d, block, exp)
	}
	if _, err := q.Push(note("a1", "while continuing"), nil); err != nil {
		t.Fatalf("push after a blocked stop: %v", err)
	}
	d, block, exp = q.Stop(sess, "a1")
	if block || d.ID != "" {
		t.Fatalf("second stop blocked: %+v", d)
	}
	if len(exp) != 2 || exp[0].ID != n2.ID {
		t.Fatalf("expired = %+v, want n2 first and the later note", exp)
	}
	if q.Len() != 0 {
		t.Errorf("Len = %d after expiry", q.Len())
	}
	// A respawned agent takes notes again but is never blocked again.
	q.Spawn(sess, "a1")
	mustPush(t, q, note("a1", "after respawn"))
	if _, block, exp := q.Stop(sess, "a1"); block || len(exp) != 1 {
		t.Fatalf("stop after respawn: block %v, expired %d", block, len(exp))
	}
}

// Task 2.1 (FR-69): concurrent stop hooks block at most once.
func TestConcurrentStopsBlockOnce(t *testing.T) {
	for round := 0; round < 50; round++ {
		q := New(Direct)
		for i := 0; i < 3; i++ {
			mustPush(t, q, note("a1", fmt.Sprint(i)))
		}
		var blocks, expired atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < 16; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, block, exp := q.Stop(sess, "a1")
				if block {
					blocks.Add(1)
				}
				expired.Add(int32(len(exp)))
			}()
		}
		close(start)
		wg.Wait()
		if blocks.Load() != 1 || expired.Load() != 2 {
			t.Fatalf("round %d: %d blocks, %d expired; want 1 and 2", round, blocks.Load(), expired.Load())
		}
	}
}

// Task 4.3 (FR-6A, FR-67): a session end expires its notes and refuses
// pushes, also for a session the queue never held; a resumed session takes
// notes again.
func TestEndAndStartSession(t *testing.T) {
	q := New(Direct)
	mustPush(t, q, note("main", "m"))
	mustPush(t, q, note("a1", "a"))
	exp := q.EndSession(sess)
	if len(exp) != 2 || q.Len() != 0 {
		t.Fatalf("EndSession expired %d, Len %d", len(exp), q.Len())
	}
	if _, err := q.Push(note("main", "x"), nil); !errors.Is(err, ErrEnded) {
		t.Fatalf("push into ended session: %v", err)
	}
	q.StartSession(sess)
	mustPush(t, q, note("main", "resumed"))
	if _, err := q.Push(note("a1", "still ended?"), nil); err != nil {
		t.Fatalf("sub-agent of a resumed session: %v", err)
	}
	if exp := q.EndSession("never-seen"); len(exp) != 0 {
		t.Fatal("unknown session expired notes")
	}
	if _, err := q.Push(Note{SessionID: "never-seen", AgentID: "main", Text: "x"}, nil); !errors.Is(err, ErrEnded) {
		t.Fatalf("push into a session that ended before any note: %v", err)
	}
}

// Spec "Withdraw a queued note" (FR-6A, SEC-11).
func TestWithdraw(t *testing.T) {
	q := New(Direct)
	n1 := mustPush(t, q, note("a1", "one"))
	n2 := mustPush(t, q, note("a1", "two"))
	n3 := mustPush(t, q, note("a1", "three"))
	if _, err := q.Withdraw("b1", n2.ID, nil); !errors.Is(err, ErrNotQueued) {
		t.Fatalf("withdraw for another agent: %v", err)
	}
	if _, err := q.Withdraw("a1", n2.ID, func(Note) bool { return false }); !errors.Is(err, ErrNotLogged) {
		t.Fatalf("refused commit: %v", err)
	}
	got, err := q.Withdraw("a1", n2.ID, func(n Note) bool { return n.ID == n2.ID })
	if err != nil || got.ID != n2.ID {
		t.Fatalf("Withdraw = %+v, %v", got, err)
	}
	if _, err := q.Withdraw("a1", n2.ID, nil); !errors.Is(err, ErrNotQueued) {
		t.Fatalf("second withdraw: %v", err)
	}
	if ids := q.Queued(sess, "a1"); len(ids) != 2 || ids[0] != n1.ID || ids[1] != n3.ID {
		t.Fatalf("Queued = %v", ids)
	}
	d, _ := q.Take(sess, "a1", ViaToolPre)
	if _, err := q.Withdraw("a1", d.ID, nil); !errors.Is(err, ErrNotQueued) {
		t.Fatalf("withdraw of a delivered note: %v", err)
	}
	q.Stop(sess, "a1")
	q.Stop(sess, "a1")
	if _, err := q.Withdraw("a1", n3.ID, nil); !errors.Is(err, ErrNotQueued) {
		t.Fatalf("withdraw of an expired note: %v", err)
	}
}

// SEC-11, FR-69: a delivery whose response was never sent goes back to the
// head of its queue, once, and a returned stop block clears the once-only
// flag.
func TestReturn(t *testing.T) {
	q := New(Direct)
	n1 := mustPush(t, q, note("a1", "one"))
	n2 := mustPush(t, q, note("a1", "two"))
	d, _ := q.Take(sess, "a1", ViaToolPre)
	q.Return(d)
	q.Return(d) // twice: no duplicate
	if ids := q.Queued(sess, "a1"); len(ids) != 2 || ids[0] != n1.ID || ids[1] != n2.ID {
		t.Fatalf("after Return Queued = %v", ids)
	}
	d, block, _ := q.Stop(sess, "a1")
	if !block {
		t.Fatal("stop did not block")
	}
	q.Return(d) // the block was never sent: the agent may be blocked again
	if d2, block, _ := q.Stop(sess, "a1"); !block || d2.ID != n1.ID {
		t.Fatalf("stop after a returned block = %+v, %v", d2, block)
	}
	q.Stop(sess, "a1") // ends a1
	q.Return(Delivery{Note: n2, Via: ViaToolPre})
	if q.Len() != 0 {
		t.Error("Return queued a note for an ended agent")
	}
	q.Return(Delivery{Note: Note{ID: "x", SessionID: "nope", AgentID: "a1"}})
}

// FR-67 (409 queue_full) and the MaxTrackedAgents bound: past it a push is
// refused until an idle entry can be evicted, and a stop of an untracked
// agent adds nothing.
func TestTrackedAgentsBound(t *testing.T) {
	q := New(Direct)
	for i := 0; i < MaxTrackedAgents; i++ {
		mustPush(t, q, note(fmt.Sprintf("a%d", i), "x"))
	}
	if _, err := q.Push(note("one-more", "x"), nil); !errors.Is(err, ErrFull) {
		t.Fatalf("push past MaxTrackedAgents: %v", err)
	}
	if _, block, exp := q.Stop(sess, "untracked"); block || exp != nil {
		t.Fatal("stop of an untracked agent at the cap")
	}
	// Free one entry: the next push evicts it.
	q.Take(sess, "a0", ViaToolPre)
	mustPush(t, q, note("one-more", "x"))
	if q.tracked != MaxTrackedAgents {
		t.Errorf("tracked = %d, want %d", q.tracked, MaxTrackedAgents)
	}
}

// SEC-11, FR-6A, store.capture_content (ARCHITECTURE §9): every steer.*
// event is valid, keeps the note text verbatim with capture on and only its
// keyed hash and length with capture off.
func TestRecorder(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 123456789, time.UTC)
	key := []byte("specwave-test-steering-key-32byt")
	n := Note{ID: event.NewID(), SessionID: sess, AgentID: "a1", Harness: "claude-code", Text: "Use the scratch database."}
	decode := func(e event.Event) map[string]any {
		t.Helper()
		if err := e.Validate(); err != nil {
			t.Fatalf("%s invalid: %v", e.Kind, err)
		}
		if !e.TS.Equal(now.Truncate(time.Millisecond)) || e.SessionID != sess || e.Agent.ID != "a1" || e.Harness != "claude-code" {
			t.Fatalf("envelope %+v", e)
		}
		var p map[string]any
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	on := NewRecorder(RecorderOptions{CaptureContent: true, HashKey: key, Now: func() time.Time { return now }})
	if p := decode(on.Queued(n)); p["text"] != n.Text || p["note_id"] != n.ID || len(p) != 2 {
		t.Errorf("queued, capture on: %v", p)
	}
	off := NewRecorder(RecorderOptions{HashKey: key, Now: func() time.Time { return now }})
	p := decode(off.Queued(n))
	if _, has := p["text"]; has || p["text_len"] != float64(len(n.Text)) || len(p["text_hash"].(string)) != 64 {
		t.Errorf("queued, capture off: %v", p)
	}
	nokey := NewRecorder(RecorderOptions{HashKey: key[:31], Now: func() time.Time { return now }})
	if p := decode(nokey.Queued(n)); p["text_hash"] != nil || p["text_len"] == nil {
		t.Errorf("queued, short key: %v", p)
	}
	d := Delivery{Note: n, Via: ViaToolPre, To: "a1"}
	if p := decode(on.Delivered(d)); p["via"] != "tool.pre" || p["to"] != nil {
		t.Errorf("delivered: %v", p)
	}
	d.To = "main"
	if p := decode(on.Delivered(d)); p["to"] != "main" {
		t.Errorf("relayed: %v", p)
	}
	if p := decode(on.Expired(n, ViaAgentStop)); p["via"] != "agent.stop" {
		t.Errorf("expired: %v", p)
	}
	// Expired by Recover: no hook, so via is absent, never "".
	if p := decode(on.Expired(n, "")); p["note_id"] != n.ID || len(p) != 1 {
		t.Errorf("expired without via: %v", p)
	}
	if p := decode(on.Withdrawn(n)); p["note_id"] != n.ID || len(p) != 1 {
		t.Errorf("withdrawn: %v", p)
	}
	if e := NewRecorder(RecorderOptions{}).Withdrawn(n); e.ID == "" || e.TS.IsZero() {
		t.Error("default clock and ids unset")
	}
}

// Restart defect (stage 3, FR-6A, FR-69): Recover reconciles the queue with
// a reopened session's log. It never queues a note; it returns as expired
// the notes the log shows queued that this queue never issued, and it
// restores the once-only stop block.
func TestRecover(t *testing.T) {
	old1, old2 := event.NewID(), event.NewID() // queued by an earlier server

	t.Run("fresh queue expires every logged queued note", func(t *testing.T) {
		q := New(Direct)
		got := q.Recover(sess, "claude-code", []RecoveredAgent{
			{AgentID: "a1", AgentType: "backend-engineer", Queued: []string{old1, old2}},
			{AgentID: "a2", Queued: []string{"not-an-id"}},
			{AgentID: "bad/agent", Queued: []string{old1}},
		})
		if len(got) != 2 || got[0].ID != old1 || got[1].ID != old2 {
			t.Fatalf("expired = %+v, want old1, old2", got)
		}
		want := Note{ID: old1, SessionID: sess, AgentID: "a1", AgentType: "backend-engineer", Harness: "claude-code"}
		if got[0] != want {
			t.Errorf("note = %+v, want %+v", got[0], want)
		}
		if q.Len() != 0 {
			t.Errorf("Recover queued %d notes", q.Len())
		}
		if _, ok := q.Take(sess, "a1", ViaToolPre); ok {
			t.Error("an expired note was delivered")
		}
		if got := q.Recover("bad/session", "", []RecoveredAgent{{AgentID: "a1", Queued: []string{old1}}}); got != nil {
			t.Errorf("invalid session: %+v", got)
		}
	})

	t.Run("notes issued here are left alone", func(t *testing.T) {
		q := New(Direct)
		taken := mustPush(t, q, note("a1", "delivered, event not logged yet"))
		live := mustPush(t, q, note("a1", "still queued"))
		if d, ok := q.Take(sess, "a1", ViaToolPre); !ok || d.ID != taken.ID {
			t.Fatal("take")
		}
		withdrawn := mustPush(t, q, note("a2", "withdrawn, event not logged yet"))
		if _, err := q.Withdraw("a2", withdrawn.ID, nil); err != nil {
			t.Fatal(err)
		}
		got := q.Recover(sess, "claude-code", []RecoveredAgent{
			{AgentID: "a1", Queued: []string{old1, live.ID, taken.ID}},
			{AgentID: "a2", Queued: []string{withdrawn.ID}},
		})
		if len(got) != 1 || got[0].ID != old1 {
			t.Fatalf("expired = %+v, want only old1", got)
		}
		if ids := q.Queued(sess, "a1"); len(ids) != 1 || ids[0] != live.ID {
			t.Errorf("queued = %v, want [live]", ids)
		}
	})

	t.Run("another session falls back to the queue's first id", func(t *testing.T) {
		q := New(Direct)
		mine := mustPush(t, q, note("a1", "here"))
		other := "6a1d3b0f-2c8e-4d4f-8b21-3e5f7a9b1c2d"
		later := event.NewID()
		got := q.Recover(other, "claude-code", []RecoveredAgent{{AgentID: "a9", Queued: []string{old1, later}}})
		if len(got) != 1 || got[0].ID != old1 {
			t.Fatalf("expired = %+v, want only old1 (older than %s)", got, mine.ID)
		}
	})

	t.Run("stop block restored", func(t *testing.T) {
		q := New(Direct)
		q.Recover(sess, "claude-code", []RecoveredAgent{{AgentID: "a1", StopBlocked: true}})
		n := mustPush(t, q, note("a1", "after the restart"))
		d, block, exp := q.Stop(sess, "a1")
		if block || d.ID != "" {
			t.Fatalf("stop blocked again after the restart: %+v", d)
		}
		if len(exp) != 1 || exp[0].ID != n.ID {
			t.Fatalf("expired = %+v, want the note queued after the restart", exp)
		}
		// Without the flag the first stop still blocks.
		mustPush(t, q, note("a2", "before finishing"))
		if _, block, _ := q.Stop(sess, "a2"); !block {
			t.Error("an agent never blocked was not blocked")
		}
	})

	// Stage 5 round 3 (FR-69, MaxTrackedAgents bound): a stop block
	// restored for an agent the log shows ended ranks for eviction like an
	// ended one, so it never pins the bound; a live blocked agent still
	// never goes, and a push for the ended agent (a respawn the projection
	// shows live) is not refused.
	t.Run("ended agent's restored flag is evictable", func(t *testing.T) {
		q := New(Direct)
		q.Recover(sess, "claude-code", []RecoveredAgent{
			{AgentID: "done-agent", StopBlocked: true, Ended: true},
			{AgentID: "live-agent", StopBlocked: true},
		})
		for i := 0; q.tracked < MaxTrackedAgents; i++ {
			id := fmt.Sprintf("blocked-%d", i)
			mustPush(t, q, note(id, "x"))
			if _, block, _ := q.Stop(sess, id); !block {
				t.Fatalf("%s not blocked", id)
			}
		}
		if _, err := q.Push(note("new", "x"), nil); err != nil {
			t.Fatalf("push at the bound: %v, want the ended agent's entry evicted", err)
		}
		if q.sessions[sess].agents["done-agent"] != nil {
			t.Error("the recovered, ended agent was not evicted")
		}
		if q.sessions[sess].agents["live-agent"] == nil {
			t.Error("the recovered, live, stop-blocked agent was evicted")
		}
		if _, err := q.Push(note("new-2", "x"), nil); !errors.Is(err, ErrFull) {
			t.Errorf("push with nothing evictable: %v, want ErrFull", err)
		}

		q = New(Direct)
		q.Recover(sess, "claude-code", []RecoveredAgent{{AgentID: "a1", StopBlocked: true, Ended: true}})
		n := mustPush(t, q, note("a1", "after a respawn"))
		if _, block, exp := q.Stop(sess, "a1"); block || len(exp) != 1 || exp[0].ID != n.ID {
			t.Errorf("stop after the restart: block %v, expired %+v; want no block and the note expired", block, exp)
		}

		// An entry the queue held already is newer than the log: not marked.
		q = New(Direct)
		mustPush(t, q, note("a1", "x"))
		q.Take(sess, "a1", ViaToolPre)
		q.Recover(sess, "claude-code", []RecoveredAgent{{AgentID: "a1", StopBlocked: true, Ended: true}})
		if a := q.sessions[sess].agents["a1"]; a == nil || a.endedInLog || evictRank(a) != evictNever {
			t.Errorf("held entry marked ended from the log: %+v", a)
		}
	})
}

// Stage 5 loop round 1 (FR-69, SEC review): stop hooks with made-up agent
// ids, which any loopback client can send, must not push a live agent's
// stopBlocked flag out of the queue. Before the fix each such stop at the
// cap evicted a random idle entry, so the blocked agent below was soon
// forgotten and blocked a second time.
func TestForgedStopsKeepStopBlocked_FR69(t *testing.T) {
	const real = "8b1e4c2d-0000-4000-8000-00000000beef"
	q := New(Direct)
	n := note("blocked-agent", "first")
	n.SessionID = real
	mustPush(t, q, n)
	if _, block, _ := q.Stop(real, "blocked-agent"); !block {
		t.Fatal("first stop did not block")
	}
	for i := 0; i < 2*MaxTrackedAgents; i++ {
		if _, block, exp := q.Stop(sess, fmt.Sprintf("forged-%d", i)); block || len(exp) != 0 {
			t.Fatalf("forged stop %d: block %v, expired %v", i, block, exp)
		}
	}
	if q.tracked > MaxTrackedAgents {
		t.Fatalf("tracked = %d, above %d", q.tracked, MaxTrackedAgents)
	}
	n.Text = "second"
	mustPush(t, q, n)
	d, block, exp := q.Stop(real, "blocked-agent")
	if block {
		t.Fatalf("blocked twice, delivered %q", d.Text)
	}
	if len(exp) != 1 || exp[0].Text != "second" {
		t.Errorf("expired = %v, want the second note", exp)
	}
}

// Eviction order at the cap (FR-69): a live agent whose stop block is used
// is never evicted; idle agents that were never blocked go first, ended
// ones before live ones.
func TestEvictionKeepsLiveStopBlocked(t *testing.T) {
	const real = "8b1e4c2d-0000-4000-8000-00000000beef"
	q := New(Direct)
	n := note("blocked-agent", "first")
	n.SessionID = real
	mustPush(t, q, n)
	if _, block, _ := q.Stop(real, "blocked-agent"); !block {
		t.Fatal("first stop did not block")
	}
	// Fill the cap with idle live agents, plus one ended agent.
	for i := 1; q.tracked < MaxTrackedAgents-1; i++ {
		mustPush(t, q, note(fmt.Sprintf("idle-%d", i), "x"))
		q.Take(sess, fmt.Sprintf("idle-%d", i), ViaToolPre)
	}
	q.Stop(sess, "ended-agent")
	if q.tracked != MaxTrackedAgents {
		t.Fatalf("tracked = %d", q.tracked)
	}
	// The first eviction takes the ended agent.
	mustPush(t, q, note("new-0", "x"))
	if q.sessions[sess].agents["ended-agent"] != nil {
		t.Error("the ended, never blocked agent was not evicted first")
	}
	// Many more evictions never take the blocked agent.
	for i := 1; i <= 64; i++ {
		mustPush(t, q, note(fmt.Sprintf("new-%d", i), "x"))
		if q.sessions[real] == nil || q.sessions[real].agents["blocked-agent"] == nil {
			t.Fatalf("eviction %d dropped the live, stop-blocked agent", i)
		}
	}
	n.Text = "second"
	mustPush(t, q, n)
	if _, block, _ := q.Stop(real, "blocked-agent"); block {
		t.Fatal("blocked twice")
	}
}

// FR-69, FR-67: at the cap with only live, stop-blocked agents and agents
// with notes, nothing can be evicted, so Push refuses with ErrFull (409
// queue_full).
func TestEvictionNothingToEvict(t *testing.T) {
	q := New(Direct)
	for i := 0; i < MaxTrackedAgents; i++ {
		id := fmt.Sprintf("a%d", i)
		mustPush(t, q, note(id, "x"))
		if i%2 == 0 {
			if _, block, _ := q.Stop(sess, id); !block {
				t.Fatalf("%s not blocked", id)
			}
		}
	}
	if _, err := q.Push(note("one-more", "x"), nil); !errors.Is(err, ErrFull) {
		t.Fatalf("push = %v, want ErrFull", err)
	}
	// Once a blocked agent has ended its entry may go.
	q.Stop(sess, "a0")
	mustPush(t, q, note("one-more", "x"))
	if q.sessions[sess].agents["a0"] != nil {
		t.Error("the ended, blocked agent was not evicted")
	}
}

// SEC-11 (stage 5 loop round 2): session ends with made-up ids (any
// loopback client can send them) used to fill the queue's sessions with
// empty entries for good, after which a real session the queue did not
// hold was no longer marked ended and a note posted before the projection
// caught up was not refused. The oldest empty ended entry now makes room,
// a restarted empty session is forgotten, and an entry with agents stays.
func TestForgedSessionEndsStayBounded(t *testing.T) {
	q := New(Direct)
	q.Stop("kept-session", "a1") // an ended session with an agent entry
	for i := range 2 * MaxTrackedAgents {
		if exp := q.EndSession(fmt.Sprintf("forged-%d", i)); len(exp) != 0 {
			t.Fatalf("a made-up session expired %d notes", len(exp))
		}
	}
	if n := len(q.sessions); n > MaxTrackedAgents {
		t.Fatalf("%d sessions tracked, want at most %d", n, MaxTrackedAgents)
	}
	if q.sessions["kept-session"] == nil {
		t.Error("the ended session with an agent entry was dropped")
	}
	q.EndSession("real-session")
	if _, err := q.Push(Note{SessionID: "real-session", AgentID: event.MainAgentID, Text: "late"}, nil); !errors.Is(err, ErrEnded) {
		t.Fatalf("push into a real session ended after the flood: %v, want ErrEnded", err)
	}
	last := fmt.Sprintf("forged-%d", 2*MaxTrackedAgents-1)
	before := len(q.sessions)
	q.StartSession(last)
	if q.sessions[last] != nil || len(q.sessions) != before-1 {
		t.Errorf("a restarted session with no agent entry is still tracked (%d → %d)", before, len(q.sessions))
	}
	mustPush(t, q, Note{SessionID: last, AgentID: event.MainAgentID, Text: "resumed"})
}
