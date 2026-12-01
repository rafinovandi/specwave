package steer

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// commitLog records the pauses a commit callback saw; ok decides the answer.
type commitLog struct {
	ok   bool
	seen []Pause
}

func (c *commitLog) commit(p Pause) bool {
	c.seen = append(c.seen, p)
	return c.ok
}

func newPauses(t *testing.T) *Pauses {
	t.Helper()
	return NewPauses(600 * time.Second)
}

// Task 2.1, spec "Pause expires automatically" (FR-6C, TRD §7.3): with a
// fake clock, the pause still denies at 599 s and lifts at 600 s, logging
// one agent.resume (expired), through the hook-path check and the sweep
// alike.
func TestPauseExpiry_FR6C(t *testing.T) {
	for _, path := range []string{"check", "sweep"} {
		t.Run(path, func(t *testing.T) {
			ps := newPauses(t)
			paused := &commitLog{ok: true}
			if _, added, err := ps.Pause("s1", "a1", "claude-code", t0, nil, paused.commit); err != nil || !added {
				t.Fatalf("Pause = %v %v", added, err)
			}
			if len(paused.seen) != 1 || !paused.seen[0].Until.Equal(t0.Add(600*time.Second)) {
				t.Fatalf("pause committed %+v", paused.seen)
			}
			resumed := &commitLog{ok: true}
			lift := func(at time.Duration) bool { // reports whether still paused
				now := t0.Add(at)
				if path == "check" {
					return ps.Check("s1", "a1", now, resumed.commit)
				}
				ps.Expire(now, resumed.commit)
				return ps.Has("s1", "a1")
			}
			if !lift(599*time.Second) || len(resumed.seen) != 0 {
				t.Fatalf("at 599 s: lifted (resumes %d)", len(resumed.seen))
			}
			if !ps.Check("s1", "a1", t0.Add(599*time.Second+999*time.Millisecond), resumed.commit) {
				t.Fatal("at 599.999 s: lifted")
			}
			if lift(600*time.Second) || len(resumed.seen) != 1 {
				t.Fatalf("at 600 s: still paused (resumes %d)", len(resumed.seen))
			}
			if ps.Check("s1", "a1", t0.Add(601*time.Second), resumed.commit) || ps.Len() != 0 || len(resumed.seen) != 1 {
				t.Errorf("after expiry: len %d, resumes %d", ps.Len(), len(resumed.seen))
			}
		})
	}
}

// A resume that could not be logged at expiry still lifts the pause (it no
// longer denies) and is retried by the next sweep until it is logged.
func TestPauseOwedResume(t *testing.T) {
	ps := newPauses(t)
	if _, _, err := ps.Pause("s1", "a1", "h", t0, nil, nil); err != nil {
		t.Fatal(err)
	}
	failing := &commitLog{ok: false}
	if ps.Check("s1", "a1", t0.Add(time.Hour), failing.commit) {
		t.Fatal("an expired pause whose resume failed still denies")
	}
	if !ps.Has("s1", "a1") || ps.Len() != 1 {
		t.Fatal("the owed resume was forgotten")
	}
	// The user's resume does not see it (nothing to lift), the sweep logs it.
	if ok, err := ps.Resume("s1", "a1", failing.commit); ok || err != nil {
		t.Errorf("Resume of a lifted pause = %v %v", ok, err)
	}
	if n := ps.Expire(t0.Add(time.Hour), failing.commit); n != 0 || ps.Len() != 1 {
		t.Errorf("failed retry: %d committed, %d held", n, ps.Len())
	}
	ok := &commitLog{ok: true}
	if n := ps.Expire(t0.Add(time.Hour), ok.commit); n != 1 || ps.Len() != 0 {
		t.Errorf("retry: %d committed, %d held", n, ps.Len())
	}
	// A new pause replaces an owed resume.
	_, _, _ = ps.Pause("s1", "a2", "h", t0, nil, nil)
	ps.Check("s1", "a2", t0.Add(time.Hour), failing.commit)
	if _, added, err := ps.Pause("s1", "a2", "h", t0.Add(time.Hour), nil, nil); !added || err != nil {
		t.Fatalf("pause over an owed resume = %v %v", added, err)
	}
	if !ps.Check("s1", "a2", t0.Add(time.Hour+time.Second), nil) || ps.Len() != 1 {
		t.Error("the new pause does not deny")
	}
}

func TestPauseTable(t *testing.T) {
	ended := func(v bool) func() bool { return func() bool { return v } }
	tests := []struct {
		name    string
		run     func(ps *Pauses) error
		wantErr error
		wantLen int
	}{
		{"invalid session", func(ps *Pauses) error { _, _, err := ps.Pause("../x", "a1", "h", t0, nil, nil); return err }, ErrTarget, 0},
		{"invalid agent", func(ps *Pauses) error { _, _, err := ps.Pause("s1", "", "h", t0, nil, nil); return err }, ErrTarget, 0},
		{"ended agent", func(ps *Pauses) error { _, _, err := ps.Pause("s1", "a1", "h", t0, ended(true), nil); return err }, ErrEnded, 0},
		{"commit refused", func(ps *Pauses) error {
			_, _, err := ps.Pause("s1", "a1", "h", t0, ended(false), func(Pause) bool { return false })
			return err
		}, ErrNotLogged, 0},
		{"already paused keeps the first expiry", func(ps *Pauses) error {
			first, _, _ := ps.Pause("s1", "a1", "h", t0, nil, nil)
			again, added, err := ps.Pause("s1", "a1", "h", t0.Add(time.Minute), nil, func(Pause) bool { panic("committed twice") })
			if added || !again.Until.Equal(first.Until) {
				return fmt.Errorf("second pause added %v, until %v", added, again.Until)
			}
			return err
		}, nil, 1},
		{"full", func(ps *Pauses) error {
			for i := 0; i < MaxPaused; i++ {
				if _, _, err := ps.Pause(fmt.Sprintf("s%d", i%7), fmt.Sprintf("a%d", i), "h", t0, nil, nil); err != nil {
					return err
				}
			}
			_, _, err := ps.Pause("s1", "one-more", "h", t0, nil, nil)
			return err
		}, ErrFull, MaxPaused},
		{"resume by the user", func(ps *Pauses) error {
			_, _, _ = ps.Pause("s1", "a1", "h", t0, nil, nil)
			c := &commitLog{ok: true}
			ok, err := ps.Resume("s1", "a1", c.commit)
			if !ok || len(c.seen) != 1 || c.seen[0].AgentID != "a1" {
				return fmt.Errorf("resume %v, commits %+v", ok, c.seen)
			}
			if ok, _ := ps.Resume("s1", "a1", c.commit); ok {
				return fmt.Errorf("second resume lifted again")
			}
			return err
		}, nil, 0},
		{"resume not logged keeps the pause", func(ps *Pauses) error {
			_, _, _ = ps.Pause("s1", "a1", "h", t0, nil, nil)
			_, err := ps.Resume("s1", "a1", func(Pause) bool { return false })
			return err
		}, ErrNotLogged, 1},
		{"resume in every session", func(ps *Pauses) error {
			_, _, _ = ps.Pause("s1", "main", "h", t0, nil, nil)
			_, _, _ = ps.Pause("s2", "main", "h", t0, nil, nil)
			_, _, _ = ps.Pause("s2", "a1", "h", t0, nil, nil)
			n, err := ps.ResumeAgent("main", nil)
			if n != 2 {
				return fmt.Errorf("lifted %d", n)
			}
			return err
		}, nil, 1},
		{"resume in every session, one not logged", func(ps *Pauses) error {
			_, _, _ = ps.Pause("s1", "main", "h", t0, nil, nil)
			_, _, _ = ps.Pause("s2", "main", "h", t0, nil, nil)
			calls := 0
			_, err := ps.ResumeAgent("main", func(Pause) bool { calls++; return calls == 1 })
			return err
		}, ErrNotLogged, 1},
		{"drop and drop session", func(ps *Pauses) error {
			_, _, _ = ps.Pause("s1", "a1", "h", t0, nil, nil)
			_, _, _ = ps.Pause("s1", "a2", "h", t0, nil, nil)
			_, _, _ = ps.Pause("s2", "a1", "h", t0, nil, nil)
			ps.Drop("s1", "a1")
			ps.Drop("s1", "nobody")
			if ps.Has("s1", "a1") || !ps.Has("s1", "a2") {
				return fmt.Errorf("drop")
			}
			ps.DropSession("s1")
			ps.DropSession("never")
			if ps.Has("s1", "a2") || !ps.Has("s2", "a1") {
				return fmt.Errorf("drop session")
			}
			return nil
		}, nil, 1},
		{"resume unheld", func(ps *Pauses) error {
			_, _, _ = ps.Pause("s1", "a1", "h", t0, nil, nil)
			if ps.ResumeUnheld("s1", "a1", func() bool { panic("held pause resumed") }) {
				return fmt.Errorf("held pause resumed")
			}
			if !ps.ResumeUnheld("s1", "a2", func() bool { return true }) || ps.ResumeUnheld("s1", "a3", func() bool { return false }) {
				return fmt.Errorf("unheld resume result")
			}
			return nil
		}, nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ps := newPauses(t)
			if err := tt.run(ps); err != tt.wantErr {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if ps.Len() != tt.wantLen {
				t.Errorf("Len = %d, want %d", ps.Len(), tt.wantLen)
			}
		})
	}
}

func TestNewPausesDefault(t *testing.T) {
	if NewPauses(0).Max() != DefaultPauseMax || NewPauses(-time.Second).Max() != DefaultPauseMax || NewPauses(time.Minute).Max() != time.Minute {
		t.Error("NewPauses max")
	}
}

// The pause events: agent.pause with reason user, agent.resume with the
// given reason; each valid and naming the paused agent, nothing else.
func TestPauseEvents(t *testing.T) {
	r := NewRecorder(RecorderOptions{Now: func() time.Time { return t0.Add(1500 * time.Microsecond) }})
	p := Pause{SessionID: "s1", AgentID: "a1", Harness: "claude-code", Until: t0.Add(time.Hour)}
	for _, tt := range []struct {
		e      event.Event
		kind   event.Kind
		reason string
	}{
		{r.Paused(p), event.KindAgentPause, ReasonUser},
		{r.Resumed(p, ReasonUser), event.KindAgentResume, ReasonUser},
		{r.Resumed(p, ReasonExpired), event.KindAgentResume, ReasonExpired},
	} {
		if err := tt.e.Validate(); err != nil {
			t.Errorf("%s: %v", tt.kind, err)
		}
		var pl map[string]any
		if err := json.Unmarshal(tt.e.Payload, &pl); err != nil || len(pl) != 1 || pl["reason"] != tt.reason {
			t.Errorf("%s payload %s", tt.kind, tt.e.Payload)
		}
		if tt.e.Kind != tt.kind || tt.e.SessionID != "s1" || tt.e.Agent.ID != "a1" || tt.e.Harness != "claude-code" || !tt.e.TS.Equal(t0.Add(time.Millisecond)) {
			t.Errorf("%s: %+v", tt.kind, tt.e)
		}
	}
}

// Queue.Ended and Queue.EndAgent, used by the pause routes and the stop of
// a paused agent.
func TestQueueEndedAndEndAgent(t *testing.T) {
	q := New(Direct)
	if q.Ended("s1", "a1") {
		t.Error("unknown agent reported ended")
	}
	if _, err := q.Push(Note{SessionID: "s1", AgentID: "a1", Text: "x"}, nil); err != nil {
		t.Fatal(err)
	}
	if q.Ended("s1", "a1") {
		t.Error("live agent reported ended")
	}
	if got := q.EndAgent("s1", "a1"); len(got) != 1 || got[0].Text != "x" {
		t.Errorf("EndAgent expired %+v", got)
	}
	if !q.Ended("s1", "a1") || q.Len() != 0 {
		t.Error("EndAgent did not end the agent")
	}
	if got := q.EndAgent("s1", "never-queued"); len(got) != 0 || !q.Ended("s1", "never-queued") {
		t.Errorf("EndAgent of an untracked agent: %+v", got)
	}
	q.Spawn("s1", "a1")
	if q.Ended("s1", "a1") {
		t.Error("respawned agent reported ended")
	}
	q.EndSession("s2")
	if !q.Ended("s2", "anyone") {
		t.Error("agent of an ended session not reported ended")
	}
}
