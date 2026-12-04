package steer

import (
	"encoding/json"
	"fmt"
	"sync"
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
			if ok, err := ps.ResumeUnheld(Pause{SessionID: "s1", AgentID: "a1"}, func(Pause) bool { panic("held pause resumed") }); ok || err != nil {
				return fmt.Errorf("held pause resumed: %v %v", ok, err)
			}
			if ok, err := ps.ResumeUnheld(Pause{SessionID: "s1", AgentID: "a2"}, func(Pause) bool { return true }); !ok || err != nil {
				return fmt.Errorf("unheld resume result %v %v", ok, err)
			}
			if ok, err := ps.ResumeUnheld(Pause{SessionID: "s1", AgentID: "a3"}, nil); !ok || err != nil {
				return fmt.Errorf("unheld resume with no commit %v %v", ok, err)
			}
			return nil
		}, nil, 1},
		{"resume unheld refused with an invalid id holds nothing", func(ps *Pauses) error {
			_, err := ps.ResumeUnheld(Pause{SessionID: "s1", AgentID: "../x"}, func(Pause) bool { return false })
			return err
		}, ErrTarget, 0},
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

// fix-pause-resume-retry, spec "Pause expires automatically": the restart
// resume of a pause a reopened log shows (ResumeUnheld) that the full queue
// refuses is held as an owed resume, retried by Expire until it is
// committed exactly once, and cancelled or replaced like the owed resume of
// an expired pause. Each case is named after the delta scenario it covers
// (FR-6C).
func TestPauseRestartResumeOwed(t *testing.T) {
	restart := Pause{SessionID: "s1", AgentID: "a1", Harness: "claude-code", Until: t0.Add(time.Hour)}
	// owe runs the reopen with the queue full: one refused commit, then the
	// owed entry is held and never denies.
	owe := func(t *testing.T, ps *Pauses) {
		t.Helper()
		refused := &commitLog{ok: false}
		if ok, err := ps.ResumeUnheld(restart, refused.commit); ok || err != nil {
			t.Fatalf("ResumeUnheld with the queue full = %v %v", ok, err)
		}
		if len(refused.seen) != 1 {
			t.Fatalf("restart resume submitted %d times", len(refused.seen))
		}
		got := refused.seen[0]
		if got.SessionID != "s1" || got.AgentID != "a1" || got.Harness != "claude-code" || !got.Until.IsZero() {
			t.Errorf("restart resume committed %+v", got)
		}
		if !ps.Has("s1", "a1") || ps.Len() != 1 {
			t.Fatalf("owed restart resume not held: has %v, len %d", ps.Has("s1", "a1"), ps.Len())
		}
		if ps.Check("s1", "a1", t0, func(Pause) bool { panic("Check committed an owed resume") }) {
			t.Fatal("an owed restart resume denies")
		}
	}
	tests := []struct {
		name string
		run  func(t *testing.T, ps *Pauses)
		// resumes: how many agent.resume commits succeed from Expire after
		// the case, with room in the queue (the log's count).
		resumes int
		wantLen int
	}{
		{"Restart resume retried after a full queue", func(t *testing.T, ps *Pauses) {
			owe(t, ps)
			refused := &commitLog{ok: false}
			for i := 0; i < 3; i++ {
				if n := ps.Expire(t0.Add(time.Duration(i)*time.Second), refused.commit); n != 0 {
					t.Fatalf("Expire with the queue full committed %d", n)
				}
			}
			if len(refused.seen) != 3 || ps.Len() != 1 {
				t.Fatalf("retries %d, held %d", len(refused.seen), ps.Len())
			}
		}, 1, 0},
		{"Restart resume recorded once", func(t *testing.T, ps *Pauses) {
			owe(t, ps)
			// The session is reopened again while the resume is owed: the
			// table holds the agent, so nothing new is submitted.
			if ok, err := ps.ResumeUnheld(restart, func(Pause) bool { panic("owed restart resume submitted twice") }); ok || err != nil {
				t.Fatalf("second reopen = %v %v", ok, err)
			}
			if ps.Len() != 1 {
				t.Fatalf("held %d", ps.Len())
			}
		}, 1, 0},
		{"Agent ends before the restart resume is recorded", func(t *testing.T, ps *Pauses) {
			owe(t, ps)
			ps.Drop("s1", "a1")
		}, 0, 0},
		{"Session ends before the restart resume is recorded", func(t *testing.T, ps *Pauses) {
			owe(t, ps)
			ps.DropSession("s1")
		}, 0, 0},
		{"Pause again before the restart resume is recorded", func(t *testing.T, ps *Pauses) {
			owe(t, ps)
			paused := &commitLog{ok: true}
			p, added, err := ps.Pause("s1", "a1", "claude-code", t0, nil, paused.commit)
			if !added || err != nil || len(paused.seen) != 1 || !p.Until.Equal(t0.Add(600*time.Second)) {
				t.Fatalf("Pause over the owed resume = %+v %v %v", p, added, err)
			}
			if !ps.Check("s1", "a1", t0.Add(time.Second), nil) {
				t.Error("the new pause does not deny")
			}
		}, 0, 1},
		{"Pause again refused keeps the restart resume owed", func(t *testing.T, ps *Pauses) {
			owe(t, ps)
			if _, _, err := ps.Pause("s1", "a1", "claude-code", t0, nil, func(Pause) bool { return false }); err != ErrNotLogged {
				t.Fatalf("Pause with agent.pause refused = %v", err)
			}
			if ps.Check("s1", "a1", t0, nil) || ps.Len() != 1 {
				t.Error("a refused pause changed the owed resume")
			}
		}, 1, 0},
		{"Resume request before the restart resume is recorded", func(t *testing.T, ps *Pauses) {
			owe(t, ps)
			for _, resume := range []func() (bool, error){
				func() (bool, error) {
					return ps.Resume("s1", "a1", func(Pause) bool { panic("user resume of an owed restart resume committed") })
				},
				func() (bool, error) {
					n, err := ps.ResumeAgent("a1", func(Pause) bool { panic("user resume of an owed restart resume committed") })
					return n != 0, err
				},
			} {
				if ok, err := resume(); ok || err != nil {
					t.Fatalf("user resume = %v %v", ok, err)
				}
			}
			if !ps.Has("s1", "a1") {
				t.Fatal("a user resume dropped the owed restart resume")
			}
		}, 1, 0},
		{"Restart resume at the cap stays best effort", func(t *testing.T, ps *Pauses) {
			for i := 0; i < MaxPaused; i++ {
				if _, _, err := ps.Pause(fmt.Sprintf("s%d", i%7+2), fmt.Sprintf("a%d", i), "h", t0, nil, nil); err != nil {
					t.Fatal(err)
				}
			}
			if ok, err := ps.ResumeUnheld(restart, func(Pause) bool { return false }); ok || err != ErrFull {
				t.Fatalf("ResumeUnheld at the cap = %v %v, want ErrFull", ok, err)
			}
			if ps.Has("s1", "a1") {
				t.Error("restart resume held beyond MaxPaused")
			}
		}, 0, MaxPaused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ps := newPauses(t)
			tt.run(t, ps)
			room := &commitLog{ok: true}
			if n := ps.Expire(t0, room.commit); n != tt.resumes {
				t.Errorf("Expire with room committed %d, want %d", n, tt.resumes)
			}
			for _, p := range room.seen {
				if p.SessionID != "s1" || p.AgentID != "a1" || p.Harness != "claude-code" {
					t.Errorf("retried resume %+v", p)
				}
			}
			// Once committed, never again.
			if n := ps.Expire(t0.Add(time.Second), room.commit); n != 0 {
				t.Errorf("second Expire committed %d more", n)
			}
			if ps.Len() != tt.wantLen {
				t.Errorf("Len = %d, want %d", ps.Len(), tt.wantLen)
			}
			if ps.Check("s1", "a1", t0.Add(time.Second), nil) != (tt.wantLen == 1) {
				t.Error("Check after the retry")
			}
		})
	}
}

// fix-pause-resume-retry, design decision 4 (once-only), run with -race:
// the sweep, the hook path, reopens, and the cancel paths race on one agent
// whose restart resume is owed. Every commit runs under the table's lock,
// so the counters need no more locking than the race detector checks.
// Without cancels, each owed entry is committed exactly once; with them, at
// most once (FR-6C).
func TestPauseRestartResumeRace(t *testing.T) {
	for _, cancels := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancels=%v", cancels), func(t *testing.T) {
			ps := newPauses(t)
			p := Pause{SessionID: "s1", AgentID: "a1", Harness: "h"}
			var owed, retried int // owed entries created, resumes committed by Expire
			refuse := func(Pause) bool { owed++; return false }
			if _, err := ps.ResumeUnheld(p, refuse); err != nil {
				t.Fatal(err)
			}
			var flip int
			retry := func(Pause) bool {
				flip++
				if flip%2 == 0 { // the queue is full every other time
					return false
				}
				retried++
				return true
			}
			var wg sync.WaitGroup
			run := func(f func(i int)) {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for i := 0; i < 200; i++ {
						f(i)
					}
				}()
			}
			for g := 0; g < 4; g++ {
				run(func(int) { ps.Expire(t0, retry) })
				run(func(int) {
					if ps.Check("s1", "a1", t0, nil) && !cancels {
						t.Error("an owed restart resume denies")
					}
				})
				run(func(int) { _, _ = ps.ResumeUnheld(p, refuse) }) // a reopen while the queue is full
				run(func(int) { _ = ps.Has("s1", "a1"); _ = ps.Len() })
				if cancels {
					run(func(i int) {
						switch i % 3 {
						case 0:
							ps.Drop("s1", "a1")
						case 1:
							ps.DropSession("s1")
						default:
							_, _, _ = ps.Pause("s1", "a1", "h", t0, nil, nil)
						}
					})
				}
			}
			wg.Wait()
			if cancels {
				ps.Drop("s1", "a1") // a pause the cancel goroutine left (it never expires at t0)
			}
			// One agent: at most one entry, drained within two sweeps (the
			// queue refuses every other commit). Bounded, so a count that
			// drifts from the entries held fails here instead of spinning
			// until the test binary's timeout (stage 3).
			for i := 0; ps.Len() != 0; i++ {
				if i == 100 {
					t.Fatalf("table not drained after %d sweeps: Len %d", i, ps.Len())
				}
				ps.Expire(t0, retry)
			}
			if !cancels && retried != owed {
				t.Errorf("%d owed restart resumes, %d committed", owed, retried)
			}
			if retried > owed {
				t.Errorf("%d owed restart resumes, %d committed: one was committed twice", owed, retried)
			}
			if owed < 1 {
				t.Errorf("no owed restart resume")
			}
		})
	}
}

// fix-pause-resume-retry, stage 5 round 1, spec "Pause expires
// automatically" › "Agent or session ends before the restart resume is
// recorded" (FR-6C): an end the hook path is submitting (BeginEnd) keeps
// ResumeUnheld from committing or holding a resume and Expire from
// committing one, for its agent (agent.stop) or every agent of its session
// (session.end), until the end is refused (CancelEnd) or folded
// (EndFolded, which also cancels the owed resumes it lifts and leaves a
// denying pause to the hook answer).
func TestPauseEndInFlight(t *testing.T) {
	restart := func(agent string) Pause { return Pause{SessionID: "s1", AgentID: agent, Harness: "h"} }
	never := func(Pause) bool { panic("a resume committed while its end is in flight") }
	// owe holds a restart resume of agent the queue refused.
	owe := func(t *testing.T, ps *Pauses, agent string) {
		t.Helper()
		if ok, err := ps.ResumeUnheld(restart(agent), func(Pause) bool { return false }); ok || err != nil {
			t.Fatalf("ResumeUnheld refused = %v %v", ok, err)
		}
		if !ps.Has("s1", agent) {
			t.Fatalf("owed resume of %s not held", agent)
		}
	}
	tests := []struct {
		name string
		run  func(t *testing.T, ps *Pauses)
	}{
		{"Agent end queued before the reopen", func(t *testing.T, ps *Pauses) {
			if !ps.BeginEnd("s1", "a1") {
				t.Fatal("BeginEnd refused")
			}
			for _, commit := range []bool{false, true} {
				c := &commitLog{ok: commit}
				if ok, err := ps.ResumeUnheld(restart("a1"), c.commit); ok || err != nil || len(c.seen) != 0 {
					t.Fatalf("ResumeUnheld with the end in flight = %v %v, %d commits", ok, err, len(c.seen))
				}
			}
			if ps.Has("s1", "a1") || ps.Len() != 0 {
				t.Fatal("a restart resume was held after the agent's end")
			}
			// Another agent of the session is not affected.
			if ok, _ := ps.ResumeUnheld(restart("a2"), func(Pause) bool { return true }); !ok {
				t.Error("another agent's restart resume was not committed")
			}
			ps.EndFolded("s1", "a1")
			if ps.Ending() != 0 {
				t.Errorf("Ending = %d after the fold", ps.Ending())
			}
		}},
		{"Session end queued before the reopen", func(t *testing.T, ps *Pauses) {
			ps.BeginEnd("s1", "")
			for _, a := range []string{"a1", "a2", "main"} {
				if ok, err := ps.ResumeUnheld(restart(a), never); ok || err != nil {
					t.Fatalf("ResumeUnheld(%s) with the session end in flight = %v %v", a, ok, err)
				}
			}
			if ok, _ := ps.ResumeUnheld(Pause{SessionID: "s2", AgentID: "a1"}, func(Pause) bool { return true }); !ok {
				t.Error("another session's restart resume was not committed")
			}
			ps.EndFolded("s1", "")
			if ps.Ending() != 0 || ps.Len() != 0 {
				t.Errorf("Ending %d, Len %d after the fold", ps.Ending(), ps.Len())
			}
		}},
		{"Sweep waits while the end is in flight", func(t *testing.T, ps *Pauses) {
			owe(t, ps, "a1")
			if _, _, err := ps.Pause("s1", "a2", "h", t0, nil, nil); err != nil {
				t.Fatal(err)
			}
			ps.BeginEnd("s1", "a1")
			ps.BeginEnd("s1", "a2")
			if n := ps.Expire(t0.Add(time.Hour), never); n != 0 {
				t.Fatalf("Expire committed %d", n)
			}
			// The queue refused both ends: the sweep resumes the next tick.
			ps.CancelEnd("s1", "a1")
			ps.CancelEnd("s1", "a2")
			ps.CancelEnd("s1", "a2") // more cancels than ends: no negative count
			if ps.Ending() != 0 {
				t.Fatalf("Ending = %d", ps.Ending())
			}
			room := &commitLog{ok: true}
			if n := ps.Expire(t0.Add(time.Hour), room.commit); n != 2 {
				t.Fatalf("Expire after the refusals committed %d, want 2", n)
			}
		}},
		{"Fold cancels owed resumes and keeps a denying pause", func(t *testing.T, ps *Pauses) {
			owe(t, ps, "a1")
			owe(t, ps, "a2")
			if _, _, err := ps.Pause("s1", "a3", "h", t0, nil, nil); err != nil {
				t.Fatal(err)
			}
			ps.BeginEnd("s1", "a1")
			ps.EndFolded("s1", "a1")
			if ps.Has("s1", "a1") || !ps.Has("s1", "a2") {
				t.Fatal("agent fold: wrong owed resume cancelled")
			}
			ps.EndFolded("s1", "a3") // never BeginEnd: nothing to remove
			if !ps.Check("s1", "a3", t0, nil) {
				t.Fatal("the fold of a stop lifted a denying pause")
			}
			ps.EndFolded("s1", "")
			if ps.Has("s1", "a2") || !ps.Check("s1", "a3", t0, nil) || ps.Len() != 1 {
				t.Fatalf("session fold: Len %d", ps.Len())
			}
			if ps.Ending() != 0 {
				t.Errorf("Ending = %d", ps.Ending())
			}
		}},
		{"Repeated ends are counted", func(t *testing.T, ps *Pauses) {
			ps.BeginEnd("s1", "a1")
			ps.BeginEnd("s1", "a1")
			ps.EndFolded("s1", "a1")
			if ok, _ := ps.ResumeUnheld(restart("a1"), never); ok {
				t.Fatal("ResumeUnheld with one of two ends still in flight committed")
			}
			ps.EndFolded("s1", "a1")
			ps.EndFolded("s1", "a1") // a fold BeginEnd never saw
			if ps.Ending() != 0 {
				t.Fatalf("Ending = %d", ps.Ending())
			}
			if ok, _ := ps.ResumeUnheld(restart("a1"), func(Pause) bool { return true }); !ok {
				t.Error("ResumeUnheld after every end folded did not commit")
			}
		}},
		{"Invalid ids and the cap", func(t *testing.T, ps *Pauses) {
			for _, k := range [][2]string{{"", ""}, {"../x", ""}, {"s1", "a/b"}} {
				if ps.BeginEnd(k[0], k[1]) {
					t.Errorf("BeginEnd(%q, %q) recorded", k[0], k[1])
				}
			}
			for i := 0; i < MaxEnding; i++ {
				if !ps.BeginEnd("s2", fmt.Sprintf("a%d", i)) {
					t.Fatalf("BeginEnd %d refused below the cap", i)
				}
			}
			if ps.BeginEnd("s1", "a1") || ps.Ending() != MaxEnding {
				t.Fatalf("BeginEnd past MaxEnding recorded: Ending %d", ps.Ending())
			}
			// Unrecorded, so best effort: the resume is committed as before.
			if ok, _ := ps.ResumeUnheld(restart("a1"), func(Pause) bool { return true }); !ok {
				t.Error("an unrecorded end held the restart resume back")
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.run(t, newPauses(t))
		})
	}
}

// fix-pause-resume-retry, stage 5 round 1 (FR-6C), run with -race: the
// sweep retries owed restart resumes while, agent after agent, a reopen
// holds one (the queue refused it) and the hook path submits the agent's
// stop (BeginEnd, then the submit, then the fold). The submits
// append to one log in queue order; no agent.resume may follow its agent's
// agent.stop, and none is committed twice.
func TestPauseEndOrderRace(t *testing.T) {
	const agents = 200
	ps := newPauses(t)
	var logMu sync.Mutex
	var log []string
	submit := func(line string) {
		logMu.Lock()
		log = append(log, line)
		logMu.Unlock()
	}
	var flip int // under ps.mu: every commit runs under the table's lock
	resume := func(p Pause) bool {
		flip++
		if flip%3 == 0 { // the queue is full now and then
			return false
		}
		submit("resume " + p.AgentID)
		return true
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
				ps.Expire(t0, resume)
			}
		}
	}()
	go func() {
		defer wg.Done()
		defer close(done)
		for i := 0; i < agents; i++ {
			a := fmt.Sprintf("a%d", i)
			// A reopen whose restart resume the full queue refused: owed.
			p := Pause{SessionID: "s1", AgentID: a, Harness: "h"}
			if _, err := ps.ResumeUnheld(p, func(Pause) bool { return false }); err != nil {
				t.Error(err)
			}
			ps.BeginEnd("s1", a)
			submit("stop " + a)
			// The end waits in the queue: the window in which a sweep that
			// ignored it would log a resume after it.
			time.Sleep(100 * time.Microsecond)
			ps.EndFolded("s1", a)
		}
	}()
	wg.Wait()
	if ps.Len() != 0 || ps.Ending() != 0 {
		t.Fatalf("Len %d, Ending %d after every agent ended", ps.Len(), ps.Ending())
	}
	stopped := map[string]bool{}
	resumed := map[string]int{}
	for _, line := range log {
		var kind, a string
		fmt.Sscan(line, &kind, &a)
		switch kind {
		case "stop":
			stopped[a] = true
		case "resume":
			if stopped[a] {
				t.Errorf("agent.resume of %s after its agent.stop", a)
			}
			if resumed[a]++; resumed[a] > 1 {
				t.Errorf("agent.resume of %s committed twice", a)
			}
		}
	}
}
