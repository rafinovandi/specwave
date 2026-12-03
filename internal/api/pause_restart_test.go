package api

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
	"github.com/santekno/specwave/internal/store"
)

// fix-pause-resume-retry: the agent.resume (expired) a reopened session's
// log owes for a pause a restart cleared, when the ingest queue refuses it.
//
// The full queue is injected through the steering submit seam
// (IngestOptions.steerSubmit): holding the real queue full at the instant
// the session goroutine runs its recovery cannot be done without timing,
// since the event that reopens the session is itself queued. The seam
// refuses every agent.resume while refuse is set, exactly as a full queue
// does (pipeline.Submit returns false at once), and passes every other
// event to the pipeline.

// resumeSeam stands in for pipeline.Submit for the agent.resume events of
// the steering glue.
type resumeSeam struct {
	refuse   atomic.Bool
	attempts atomic.Int32 // agent.resume submits seen, refused or not
}

func (r *resumeSeam) submit(e event.Event, next func(event.Event) bool) bool {
	if e.Kind != event.KindAgentResume {
		return next(e)
	}
	r.attempts.Add(1)
	if r.refuse.Load() {
		return false
	}
	return next(e)
}

// restartPauseT is restartSteerT with test options: a new Ingest over the
// store in dir, with steering on and mod applied.
func restartPauseT(t *testing.T, dir string, mod func(*IngestOptions)) *steerT {
	t.Helper()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	opts := IngestOptions{Config: config.Default(), HashKey: testKey, Store: st}
	opts.Config.Interaction.Steer = true
	opts.Config.Store.CaptureContent = true
	if mod != nil {
		mod(&opts)
	}
	in, err := NewIngest(opts)
	if err != nil {
		t.Fatal(err)
	}
	it := &ingestT{in: in, st: st, dir: dir, h: NewHandler(Options{Port: testPort, Ingest: in})}
	t.Cleanup(func() { it.close(t) })
	return &steerT{ingestT: it, h: NewHandler(Options{Port: testPort, Token: goodToken, Ingest: in})}
}

// owedRestart pauses fxSubagent, restarts the server with mod and the seam
// refusing agent.resume, and sends the sub-agent's PreToolUse, which reopens
// the session from its log: the hook is answered {} (the restart lifted the
// pause, fail open) and the refused restart resume is held as owed.
func owedRestart(t *testing.T, mod func(*IngestOptions)) (*steerT, *resumeSeam) {
	t.Helper()
	s1, _ := newPauseT(t, time.Hour)
	s1.start(t)
	if code, _ := s1.pause(t, fxSubagent, true); code != http.StatusNoContent {
		t.Fatalf("PUT = %d", code)
	}
	s1.waitPaused(t, fxSubagent, true)
	s1.close(t)

	seam := &resumeSeam{}
	seam.refuse.Store(true)
	s2 := restartPauseT(t, s1.dir, func(o *IngestOptions) {
		o.steerSubmit = seam.submit
		if mod != nil {
			mod(o)
		}
	})
	if body := s2.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Fatalf("PreToolUse after the restart, queue full = %s, want {}", body)
	}
	waitFor(t, "the owed restart resume", func() bool { return s2.in.steer.pauses.Has(fxSession, fxSubagent) })
	if n := seam.attempts.Load(); n < 1 {
		t.Fatalf("restart resume never submitted")
	}
	// The owed resume never denies: the next PreToolUse is answered too.
	if body := s2.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Fatalf("second PreToolUse with the restart resume owed = %s, want {}", body)
	}
	return s2, seam
}

// sweepOnce runs one tick of the pause sweep, as steering.sweep does.
func (s *steerT) sweepOnce() int {
	return s.in.steer.pauses.Expire(s.in.now(), s.in.steer.resumed(steer.ReasonExpired))
}

// waitLive waits until session is live in the pipeline and answers a
// snapshot: a reopened session has run its recovery (steering.recovered)
// by then.
func (s *steerT) waitLive(t *testing.T, session string) project.State {
	t.Helper()
	var st project.State
	waitFor(t, "session "+session+" live", func() bool {
		var ok bool
		st, ok = s.in.pipe.State(context.Background(), session)
		return ok
	})
	return st
}

// Spec "Pause expires automatically" › "Restart resume retried after a full
// queue" (FR-6C, NFR-05): the restart resume the full queue refuses at
// reopen is retried by the running sweep; once the queue has room the log
// gains exactly one agent.resume (expired) and the projection shows the
// agent not paused.
func TestPauseRestartResumeRetriedAfterFullQueue(t *testing.T) {
	s, seam := owedRestart(t, func(o *IngestOptions) { o.pauseTick = 5 * time.Millisecond })
	// The sweep retries while the queue stays full; the agent stays shown
	// paused in the meantime, and its hooks pass.
	waitFor(t, "sweep retries", func() bool { return seam.attempts.Load() >= 3 })
	if !s.in.steer.pauses.Has(fxSession, fxSubagent) {
		t.Fatal("the owed restart resume was forgotten while the queue was full")
	}
	if st := s.waitLive(t, fxSession); !st.Agents[fxSubagent].Paused {
		t.Fatal("projection lost the pause with no agent.resume recorded")
	}
	seam.refuse.Store(false)
	waitFor(t, "the retried restart resume", func() bool { return s.in.steer.pauses.Len() == 0 })
	s.waitPaused(t, fxSubagent, false)
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Errorf("PreToolUse after the retry = %s", body)
	}
	time.Sleep(50 * time.Millisecond) // more sweeps: nothing more to submit
	got := pauseLines(t, s.logs(t)[fxSession])
	want := []string{"agent.pause " + fxSubagent + " user", "agent.resume " + fxSubagent + " expired"}
	if !equalLines(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
}

// Stage 3: spec "Pause expires automatically" › "Restart resume retried
// after a full queue" (FR-6C, NFR-05) with the real ingest queue and no
// submit seam, so the production commit (pipeline.Submit) is the one that
// refuses. The session goroutine runs its enricher factories before it
// recovers its log (pipeline session.open): a factory that holds the
// reopened session there leaves the dispatcher blocked on the session's
// inbox, so fillers stay in the queue until one is dropped, and nothing
// drains the queue before the recovery submits the restart resume. Every
// hook is answered 200 with {} meanwhile (fail open); the refused resume is
// held as owed and recorded exactly once by the sweep after the queue
// drains.
func TestPauseRestartResumeRealFullQueue_NFR05(t *testing.T) {
	s1, _ := newPauseT(t, time.Hour)
	s1.start(t)
	if code, _ := s1.pause(t, fxSubagent, true); code != http.StatusNoContent {
		t.Fatalf("PUT = %d", code)
	}
	s1.waitPaused(t, fxSubagent, true)
	s1.close(t)

	var hold atomic.Bool
	hold.Store(true)
	held := make(chan struct{}, 1)
	release := make(chan struct{})
	s := restartPauseT(t, s1.dir, func(o *IngestOptions) {
		o.pauseTick = time.Hour // the test runs the sweep
		o.queueSize, o.sessionQueue = 4, 1
		o.Enrichers = []func(string) pipeline.Enricher{func(sid string) pipeline.Enricher {
			if sid == fxSession && hold.CompareAndSwap(true, false) {
				held <- struct{}{}
				<-release
			}
			return pipeline.EnricherFunc(func(e event.Event) []event.Event { return []event.Event{e} })
		}}
	})
	unhold := sync.OnceFunc(func() { close(release) })
	defer unhold()
	stats := s.in.Pipeline().Stats

	// The sub-agent's PreToolUse reopens the session: the restart lifted
	// the pause, so it is answered {} at once.
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Fatalf("PreToolUse after the restart = %s, want {}", body)
	}
	select {
	case <-held:
	case <-time.After(10 * time.Second):
		t.Fatal("the session was never reopened")
	}
	for i := 0; ; i++ {
		if i == 50 {
			t.Fatal("the ingest queue never filled")
		}
		before := stats().Dropped
		// A Stop of the held session's orchestrator: the dispatcher blocks
		// on that session's inbox (the fixture's own session is another).
		if body := s.hook(t, "stop.json", map[string]any{"session_id": fxSession}); body != "{}" {
			t.Fatalf("filler Stop = %q, want {}", body)
		}
		if stats().Dropped > before {
			break
		}
	}
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Errorf("PreToolUse with the queue full = %s, want {}", body)
	}
	if s.in.steer.pauses.Len() != 0 {
		t.Fatal("a pause entry before the reopened session recovered")
	}
	dropped := stats().Dropped
	unhold()

	// The recovery met the full queue: the restart resume was dropped and
	// counted, and it is owed; the projection still shows the pause.
	waitFor(t, "the owed restart resume", func() bool { return s.in.steer.pauses.Has(fxSession, fxSubagent) })
	if stats().Dropped <= dropped {
		t.Error("the refused restart resume was not counted as a queue drop")
	}
	if st := s.waitLive(t, fxSession); !st.Agents[fxSubagent].Paused {
		t.Fatal("projection lost the pause with no agent.resume recorded")
	}
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Errorf("PreToolUse with the restart resume owed = %s, want {}", body)
	}

	// The sweep retries until the drained queue takes it: one commit.
	committed := 0
	waitFor(t, "the retried restart resume", func() bool {
		committed += s.sweepOnce()
		return !s.in.steer.pauses.Has(fxSession, fxSubagent)
	})
	if committed != 1 {
		t.Errorf("sweeps committed %d restart resumes, want 1", committed)
	}
	s.waitPaused(t, fxSubagent, false)
	if n := s.sweepOnce(); n != 0 {
		t.Errorf("a later sweep committed %d", n)
	}
	got := pauseLines(t, s.logs(t)[fxSession])
	want := []string{"agent.pause " + fxSubagent + " user", "agent.resume " + fxSubagent + " expired"}
	if !equalLines(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
}

// Spec "Pause expires automatically" › "Restart resume recorded once": a
// reopen of the session (here an eviction past MaxSessions, on the same
// server) while the restart resume is owed submits nothing; the sweep
// records it once; a later reopen records none (FR-6C).
func TestPauseRestartResumeRecordedOnce(t *testing.T) {
	s, seam := owedRestart(t, func(o *IngestOptions) {
		o.pauseTick = time.Hour // the test runs the sweep
		o.maxSessions = 1
	})
	seam.refuse.Store(false) // a submit from here on would be recorded
	before := seam.attempts.Load()
	reopen := func() {
		t.Helper()
		s.hook(t, "session-start.json", map[string]any{"session_id": forgedSession})
		s.waitAgentIn(t, forgedSession, event.MainAgentID, project.AgentRunning)
		if _, live := s.in.pipe.State(context.Background(), fxSession); live {
			t.Fatal("the session was not evicted")
		}
		if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
			t.Fatalf("PreToolUse at reopen = %s", body)
		}
		s.waitLive(t, fxSession)
	}
	reopen()
	if n := seam.attempts.Load(); n != before {
		t.Fatalf("a reopen while the restart resume is owed submitted %d agent.resume", n-before)
	}
	if !s.in.steer.pauses.Has(fxSession, fxSubagent) {
		t.Fatal("the owed restart resume was dropped at reopen")
	}
	if n := s.sweepOnce(); n != 1 {
		t.Fatalf("sweep committed %d, want 1", n)
	}
	s.waitPaused(t, fxSubagent, false)
	if n := s.sweepOnce(); n != 0 {
		t.Fatalf("second sweep committed %d", n)
	}
	before = seam.attempts.Load()
	reopen()
	if n := seam.attempts.Load(); n != before {
		t.Errorf("a reopen after the resume was recorded submitted %d more", n-before)
	}
	got := pauseLines(t, s.logs(t)[fxSession])
	want := []string{"agent.pause " + fxSubagent + " user", "agent.resume " + fxSubagent + " expired"}
	if !equalLines(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
}

// Spec "Pause expires automatically" › "Agent or session ends before the
// restart resume is recorded": the agent's stop or the session's end
// cancels the owed resume; no agent.resume follows and the projection shows
// the agent not paused (FR-6C).
func TestPauseRestartResumeCancelledByEnd(t *testing.T) {
	for _, fixture := range []string{"subagent-stop.json", "session-end.json"} {
		t.Run(fixture, func(t *testing.T) {
			s, seam := owedRestart(t, func(o *IngestOptions) { o.pauseTick = time.Hour })
			if body := s.hook(t, fixture, nil); body != "{}" {
				t.Errorf("%s = %s", fixture, body)
			}
			waitFor(t, "the owed resume cancelled", func() bool { return !s.in.steer.pauses.Has(fxSession, fxSubagent) })
			s.waitPaused(t, fxSubagent, false)
			seam.refuse.Store(false)
			if n := s.sweepOnce(); n != 0 {
				t.Errorf("sweep committed %d after the end", n)
			}
			got := pauseLines(t, s.logs(t)[fxSession])
			want := []string{"agent.pause " + fxSubagent + " user"}
			if !equalLines(got, want) {
				t.Errorf("events %q, want %q", got, want)
			}
		})
	}
}

// Spec "Pause expires automatically" › "Pause again before the restart
// resume is recorded": PUT answers 204 and records agent.pause (user); the
// owed expired resume is replaced, never recorded; the agent's next
// PreToolUse is the pause deny (FR-6C).
func TestPauseRestartResumeReplacedByPause(t *testing.T) {
	s, seam := owedRestart(t, func(o *IngestOptions) { o.pauseTick = time.Hour })
	if code, out := s.pause(t, fxSubagent, true); code != http.StatusNoContent {
		t.Fatalf("PUT while the restart resume is owed = %d %v", code, out)
	}
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != pauseBody {
		t.Errorf("PreToolUse after the new pause = %s, want the pause deny", body)
	}
	seam.refuse.Store(false)
	if n := s.sweepOnce(); n != 0 {
		t.Errorf("sweep committed %d for a replaced restart resume", n)
	}
	s.waitPaused(t, fxSubagent, true)
	got := pauseLines(t, s.logs(t)[fxSession])
	want := []string{"agent.pause " + fxSubagent + " user", "agent.pause " + fxSubagent + " user"}
	if !equalLines(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
}

// Spec "Pause expires automatically" › "Resume request before the restart
// resume is recorded": DELETE answers 204 and records nothing; once the
// queue has room the log holds exactly one agent.resume, reason expired
// (FR-6C).
func TestPauseRestartResumeUserResume(t *testing.T) {
	s, seam := owedRestart(t, func(o *IngestOptions) { o.pauseTick = time.Hour })
	before := seam.attempts.Load()
	if code, out := s.resume(t, fxSubagent, true); code != http.StatusNoContent {
		t.Fatalf("DELETE while the restart resume is owed = %d %v", code, out)
	}
	if n := seam.attempts.Load(); n != before {
		t.Errorf("DELETE submitted %d agent.resume", n-before)
	}
	seam.refuse.Store(false)
	if n := s.sweepOnce(); n != 1 {
		t.Fatalf("sweep committed %d, want 1", n)
	}
	s.waitPaused(t, fxSubagent, false)
	got := pauseLines(t, s.logs(t)[fxSession])
	want := []string{"agent.pause " + fxSubagent + " user", "agent.resume " + fxSubagent + " expired"}
	if !equalLines(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
}

// Stage 5 round 1, spec "Pause expires automatically" › "Agent or session
// ends before the restart resume is recorded" (FR-6C): the end is the first
// hook after the restart, so the recovery it triggers runs after the hook
// path queued the end. The handler records the end before it submits it
// (steering.submitHook), so the recovery neither submits nor holds the
// restart resume, whether the queue is full (refused) or has room: no
// agent.resume follows the end, the sweep commits none, and the projection
// shows the agent not paused.
func TestPauseRestartResumeEndFirst(t *testing.T) {
	for _, refuse := range []bool{true, false} {
		for _, fixture := range []string{"subagent-stop.json", "session-end.json"} {
			name := map[bool]string{true: "refused/", false: "room/"}[refuse] + fixture
			t.Run(name, func(t *testing.T) {
				s1, _ := newPauseT(t, time.Hour)
				s1.start(t)
				if code, _ := s1.pause(t, fxSubagent, true); code != http.StatusNoContent {
					t.Fatalf("PUT = %d", code)
				}
				s1.waitPaused(t, fxSubagent, true)
				s1.close(t)

				seam := &resumeSeam{}
				seam.refuse.Store(refuse)
				s := restartPauseT(t, s1.dir, func(o *IngestOptions) {
					o.steerSubmit = seam.submit
					o.pauseTick = time.Hour // the test runs the sweep
				})
				if body := s.hook(t, fixture, nil); body != "{}" {
					t.Fatalf("%s as the first hook after the restart = %s", fixture, body)
				}
				s.waitPaused(t, fxSubagent, false)
				if n := seam.attempts.Load(); n != 0 {
					t.Errorf("the recovery submitted %d agent.resume after the end was queued", n)
				}
				if s.in.steer.pauses.Has(fxSession, fxSubagent) {
					t.Error("restart resume held after the end was queued")
				}
				if n := s.in.steer.pauses.Ending(); n != 0 {
					t.Errorf("%d ends still recorded in flight after the fold", n)
				}
				seam.refuse.Store(false)
				if n := s.sweepOnce(); n != 0 {
					t.Errorf("sweep committed %d after the end", n)
				}
				evs := s.logs(t)[fxSession]
				ended := false
				for _, e := range evs {
					switch e.Kind {
					case event.KindAgentStop, event.KindSessionEnd:
						ended = true
					case event.KindAgentResume:
						if ended {
							t.Errorf("agent.resume of %s after the end", e.Agent.ID)
						}
					}
				}
				if !ended {
					t.Fatal("the end was not recorded")
				}
				got := pauseLines(t, evs)
				want := []string{"agent.pause " + fxSubagent + " user"}
				if !equalLines(got, want) {
					t.Errorf("events %q, want %q", got, want)
				}
			})
		}
	}
}
