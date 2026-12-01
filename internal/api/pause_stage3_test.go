package api

import (
	"bytes"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
)

// Stage 3 (add-soft-pause): cases the stage 1 suite left open. Each test
// names the requirement it checks.

// Task 5.3 (NFR-05, FR-6C): the fake harness gets 200 and one JSON object for
// every hook while agents are paused, for malformed hooks and while the
// ingest queue is full. Server down is the forwarder's case
// (cmd/specwave TestBinaryPauseServerDownFailsOpen_NFR05).
func TestPauseFailOpen_NFR05(t *testing.T) {
	t.Run("malformed hook JSON while paused", func(t *testing.T) {
		s, _ := newPauseT(t, time.Hour)
		s.start(t)
		for _, ag := range []string{fxSubagent, event.MainAgentID} {
			if code, _ := s.pause(t, ag, true); code != http.StatusNoContent {
				t.Fatalf("PUT %s = %d", ag, code)
			}
		}
		for _, raw := range [][]byte{
			[]byte(`{"session_id":`), []byte(`[1,2]`), nil, []byte("not json"), []byte(`null`),
			// A PreToolUse of the paused sub-agent, cut short: a decode_error note.
			[]byte(`{"session_id":"` + fxSession + `","agent_id":"` + fxSubagent + `","hook_event_name":"PreToolUse","tool_name":"Bash"`),
			// A PreToolUse naming no valid agent: an invalid_identifier note on
			// the paused orchestrator, not a tool call.
			[]byte(`{"session_id":"` + fxSession + `","agent_id":"../x","hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"t1","tool_input":{}}`),
			[]byte(`{"session_id":"` + fxSession + `","agent_id":"` + fxSubagent + `","hook_event_name":"FutureEvent"}`),
			bytes.Repeat([]byte("a"), 2<<20),
		} {
			if body := s.raw(t, raw); body != "{}" {
				t.Errorf("hook %.60q while paused = %q, want {}", raw, body)
			}
		}
		// The malformed hooks changed nothing: both pauses hold.
		if n := s.in.steer.pauses.Len(); n != 2 {
			t.Fatalf("%d pauses held after malformed hooks, want 2", n)
		}
		if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != pauseBody {
			t.Errorf("next valid sub-agent PreToolUse = %s", body)
		}
		if body := s.hook(t, "pre-tool-use-agent.json", nil); body != pauseBody {
			t.Errorf("next valid orchestrator PreToolUse = %s", body)
		}
	})

	t.Run("full ingest queue while paused", func(t *testing.T) {
		var blocking atomic.Bool
		release := make(chan struct{})
		stuck := make(chan struct{}, 1)
		clock := &fakeClock{t: time.Now().UTC().Truncate(time.Millisecond)}
		it := newIngestT(t, func(o *IngestOptions) {
			o.Config.Interaction.Steer = true
			o.Config.Store.CaptureContent = true
			o.steerMode = steer.Direct
			o.now = clock.Now
			o.pauseTick = 5 * time.Millisecond
			o.queueSize, o.sessionQueue = 4, 1
			o.Enrichers = []func(string) pipeline.Enricher{func(sid string) pipeline.Enricher {
				return pipeline.EnricherFunc(func(e event.Event) []event.Event {
					if sid == forgedSession && blocking.Load() {
						select {
						case stuck <- struct{}{}:
						default:
						}
						<-release
					}
					return []event.Event{e}
				})
			}}
		})
		unblock := sync.OnceFunc(func() { blocking.Store(false); close(release) })
		defer unblock()
		s := &steerT{ingestT: it, h: NewHandler(Options{Port: testPort, Token: goodToken, Ingest: it.in})}
		s.start(t)
		if code, _ := s.pause(t, fxSubagent, true); code != http.StatusNoContent {
			t.Fatalf("PUT = %d", code)
		}
		s.waitPaused(t, fxSubagent, true)
		// Another session stuck in its enricher holds the pipeline, so the
		// target session still answers its snapshot (as in
		// TestNotesBusyWhenEventNotRecorded_FR67_FR6A).
		s.hook(t, "session-start.json", map[string]any{"session_id": forgedSession})
		s.waitAgentIn(t, forgedSession, event.MainAgentID, project.AgentRunning)
		stats := it.in.Pipeline().Stats
		filler := func() {
			t.Helper()
			if body := s.hook(t, "stop.json", map[string]any{"session_id": forgedSession}); body != "{}" {
				t.Fatalf("filler hook = %q", body)
			}
		}
		blocking.Store(true)
		filler()
		select {
		case <-stuck:
		case <-time.After(10 * time.Second):
			t.Fatal("the other session never got stuck in its enricher")
		}
		// Full only when a filler sent after a settle is dropped as well.
		for i := 0; ; i++ {
			if i == 50 {
				t.Fatal("the ingest queue never filled")
			}
			before := stats().Dropped
			filler()
			if stats().Dropped == before {
				continue
			}
			time.Sleep(100 * time.Millisecond)
			before = stats().Dropped
			filler()
			if stats().Dropped > before {
				break
			}
		}

		// The paused agent's PreToolUse is still the pause deny, at once; its
		// PostToolUse and the unpaused orchestrator's PreToolUse are {}.
		for i := 0; i < 3; i++ {
			before := stats().Dropped
			begin := time.Now()
			if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != pauseBody {
				t.Errorf("paused PreToolUse with the queue full = %q, want the pause deny", body)
			}
			if d := time.Since(begin); d > 500*time.Millisecond {
				t.Errorf("paused PreToolUse waited %s on a full queue", d)
			}
			if stats().Dropped == before {
				t.Error("the paused PreToolUse was not dropped: the queue was not full")
			}
			if body := s.hook(t, "post-tool-use-bash-subagent.json", nil); body != "{}" {
				t.Errorf("paused PostToolUse with the queue full = %q", body)
			}
			if body := s.hook(t, "pre-tool-use-agent.json", nil); body != "{}" {
				t.Errorf("orchestrator PreToolUse with the queue full = %q", body)
			}
		}
		// agent.pause cannot be recorded: 503 busy and nothing paused.
		if code, out := s.api(t, http.MethodPut, "/v1/agents/"+event.MainAgentID+"/pause?session="+fxSession, "", true); code != http.StatusServiceUnavailable || out["error"] != errNotLogged {
			t.Errorf("PUT while agent.pause cannot be recorded = %d %v, want 503 %s", code, out, errNotLogged)
		}
		if s.in.steer.pauses.Has(fxSession, event.MainAgentID) {
			t.Error("a pause whose agent.pause was not recorded is held")
		}
		if body := s.hook(t, "pre-tool-use-agent.json", nil); body != "{}" {
			t.Errorf("orchestrator PreToolUse after the refused PUT = %q", body)
		}
		// agent.resume cannot be recorded: 503 busy and the pause holds.
		if code, out := s.resume(t, fxSubagent, true); code != http.StatusServiceUnavailable || out["error"] != errNotLogged {
			t.Errorf("DELETE while agent.resume cannot be recorded = %d %v, want 503 %s", code, out, errNotLogged)
		}
		if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != pauseBody {
			t.Errorf("PreToolUse after the refused DELETE = %q, want the pause deny", body)
		}
		// Expiry with the queue full: the pause lifts at once (fail open)
		// although its agent.resume cannot be recorded yet.
		clock.Add(steer.DefaultPauseMax)
		for i := 0; i < 2; i++ {
			if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
				t.Errorf("expired pause with the queue full = %q, want {}", body)
			}
		}
		// Once the pipeline drains, the sweep records the owed resume.
		unblock()
		deadline := time.Now().Add(10 * time.Second)
		for s.in.steer.pauses.Len() != 0 {
			if time.Now().After(deadline) {
				t.Fatal("the owed agent.resume was never recorded after the drain")
			}
			time.Sleep(10 * time.Millisecond)
		}
		s.waitPaused(t, fxSubagent, false)
		got := pauseLines(t, s.logs(t)[fxSession])
		want := []string{"agent.pause " + fxSubagent + " user", "agent.resume " + fxSubagent + " expired"}
		if !equalLines(got, want) {
			t.Errorf("events %q, want %q (nothing recorded for the refused PUT and DELETE)", got, want)
		}
	})
}

// Spec "Paused agents have tool calls denied" › "Other agents unaffected"
// (FR-6C, FR-68), with a note queued for each agent: while the sub-agent is
// paused, the orchestrator's PreToolUse carries the orchestrator's note, the
// sub-agent's PreToolUse is the pause deny, and the sub-agent's note stays
// queued.
func TestPauseOtherAgentStillGetsNotes_FR6C(t *testing.T) {
	s, _ := newPauseT(t, time.Hour)
	s.start(t)
	mainNote := s.mustPost(t, event.MainAgentID, "Orchestrator, carry on.")
	subNote := s.mustPost(t, fxSubagent, "Sub-agent, wait for me.")
	if code, _ := s.pause(t, fxSubagent, true); code != http.StatusNoContent {
		t.Fatalf("PUT = %d", code)
	}
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != pauseBody {
		t.Errorf("paused sub-agent PreToolUse = %s", body)
	}
	if got := contextOf(t, s.hook(t, "pre-tool-use-agent.json", nil), "PreToolUse"); got != steer.Enveloped("Orchestrator, carry on.") {
		t.Errorf("orchestrator PreToolUse while the sub-agent is paused carried %q", got)
	}
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != pauseBody {
		t.Errorf("paused sub-agent PreToolUse after the orchestrator's note = %s", body)
	}
	if q := s.in.steer.q.Queued(fxSession, fxSubagent); len(q) != 1 || q[0] != subNote {
		t.Errorf("sub-agent queue %v, want [%s]", q, subNote)
	}
	s.waitNote(t, event.MainAgentID, mainNote, project.NoteDelivered)
	s.waitNote(t, fxSubagent, subNote, project.NoteQueued)
}

// Spec "Pause expires automatically" (FR-6C, TRD §7.3
// interaction.pause_max_seconds): a pause lasts the configured maximum, not
// the 600 s default. With 30 s configured it still denies at 29.999 s and
// lifts at 30 s with agent.resume (expired), at the agent's own hook.
func TestPauseLastsConfiguredMax_FR6C(t *testing.T) {
	clock := &fakeClock{t: time.Now().UTC().Truncate(time.Millisecond)}
	it := newIngestT(t, func(o *IngestOptions) {
		o.Config.Interaction.Steer = true
		o.Config.Interaction.PauseMaxSeconds = 30
		o.Config.Store.CaptureContent = true
		o.now = clock.Now
		o.pauseTick = time.Hour // only the agent's own hook lifts it
	})
	s := &steerT{ingestT: it, h: NewHandler(Options{Port: testPort, Token: goodToken, Ingest: it.in})}
	s.start(t)
	if code, _ := s.pause(t, fxSubagent, true); code != http.StatusNoContent {
		t.Fatalf("PUT = %d", code)
	}
	clock.Add(30*time.Second - time.Millisecond)
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != pauseBody {
		t.Errorf("at 29.999 s of 30 s: %s", body)
	}
	clock.Add(time.Millisecond)
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Errorf("at 30 s of 30 s: %s", body)
	}
	s.waitPaused(t, fxSubagent, false)
	got := pauseLines(t, s.logs(t)[fxSession])
	want := []string{"agent.pause " + fxSubagent + " user", "agent.resume " + fxSubagent + " expired"}
	if !equalLines(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
}
