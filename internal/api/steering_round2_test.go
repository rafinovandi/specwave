package api

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
)

// Stage 5 loop round 2 (add-steering-queue): regression tests for the
// security review findings.

// SEC-11 (ARCHITECTURE §11): the pipeline keeps at most
// pipeline.DefaultMaxSessions sessions in memory and drops the least
// recently used one past that. A loopback process with no token and no
// known id sends 255 SessionEnd hooks and one SessionStart with made-up
// session ids: the real session leaves memory while still running, and the
// forged "main" is the only one in memory. The note for "main" must still
// be refused (409 agent_ambiguous): the steering record counts the real
// session as a holder. Before the fix the note was queued for the forged
// session and its PreToolUse carried the note's text.
func TestNoteAfterSessionFloodEvictsReal_SEC11(t *testing.T) {
	old := lookupTimeout
	lookupTimeout = time.Minute // 256 snapshots on a loaded machine; not what this test checks
	t.Cleanup(func() { lookupTimeout = old })
	s := newSteerT(t, true, steer.Direct)
	s.start(t)
	for i := range pipeline.DefaultMaxSessions - 1 {
		s.hook(t, "session-end.json", map[string]any{"session_id": fmt.Sprintf("flood-%04d", i)})
	}
	s.hook(t, "session-start.json", map[string]any{"session_id": forgedSession})
	s.waitAgentIn(t, forgedSession, event.MainAgentID, project.AgentRunning)
	deadline := time.Now().Add(10 * time.Second)
	for slices.Contains(s.in.pipe.Sessions(), fxSession) {
		if time.Now().After(deadline) {
			t.Fatal("the real session never left memory")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := s.in.steer.holders.Len(); n != 2 {
		t.Errorf("steering records %d open sessions, want 2 (the session ends record none)", n)
	}

	code, out := s.post(t, event.MainAgentID, "Rotate the staging credentials.")
	if code != http.StatusConflict || out != "" {
		t.Fatalf("POST note for main after the flood = %d %q, want 409 and no note id", code, out)
	}
	if _, body := s.api(t, http.MethodPost, "/v1/agents/"+event.MainAgentID+"/notes", `{"text":"again"}`, true); body["error"] != errAmbiguous {
		t.Errorf("error = %q, want %s", body["error"], errAmbiguous)
	}
	if n := s.in.steer.q.Len(); n != 0 {
		t.Fatalf("queue holds %d notes, want 0", n)
	}
	if body := s.hook(t, "pre-tool-use-agent.json", map[string]any{"session_id": forgedSession}); body != "{}" {
		t.Errorf("forged PreToolUse = %q, want {}", body)
	}

	// The sub-agent is live only in the real session, which is not in
	// memory: 503 busy, and the session is reopened so a retry queues it.
	if code, body := s.api(t, http.MethodPost, "/v1/agents/"+fxSubagent+"/notes", `{"text":"x"}`, true); code != http.StatusServiceUnavailable || body["error"] != errNotLogged {
		t.Errorf("POST for the evicted session's sub-agent = %d %v, want 503 busy", code, body)
	}
	var sub string
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		code, id := s.post(t, fxSubagent, "Only the real sub-agent.")
		if code == http.StatusCreated {
			sub = id
			break
		}
		if code != http.StatusServiceUnavailable || time.Now().After(deadline) {
			t.Fatalf("POST for the sub-agent after the reopen = %d", code)
		}
	}
	// Both sessions are in memory now: main is still ambiguous.
	if code, _ := s.post(t, event.MainAgentID, "Still not for the forged session."); code != http.StatusConflict {
		t.Errorf("POST note for main with both in memory = %d, want 409", code)
	}
	if body := s.hook(t, "pre-tool-use-agent.json", nil); body != "{}" {
		t.Errorf("real main PreToolUse = %q, want {}", body)
	}
	if got := contextOf(t, s.hook(t, "pre-tool-use-bash-subagent.json", nil), "PreToolUse"); got != steer.Enveloped("Only the real sub-agent.") {
		t.Errorf("real sub-agent got %q", got)
	}
	for _, body := range s.bodies {
		if strings.Contains(body, "Rotate the staging credentials.") || strings.Contains(body, "Still not for") {
			t.Errorf("a refused note reached a hook: %s", body)
		}
	}

	logs := s.logs(t)
	if ev := steerEvents(t, logs[forgedSession]); len(ev) != 0 {
		t.Errorf("forged session steer events: %v", ev)
	}
	var got []string
	for _, e := range steerEvents(t, logs[fxSession]) {
		got = append(got, e["kind"]+" "+e["note_id"])
	}
	if want := []string{"steer.queued " + sub, "steer.delivered " + sub}; !slices.Equal(got, want) {
		t.Errorf("real session steer events %v, want %v", got, want)
	}
}

// SEC-11: a session whose snapshot does not come back in time (busy) cannot
// be skipped as if it held nothing: with the real session stuck and "main"
// also live in a forged session, the note gets 503 busy and nothing is
// queued. Before the fix the stuck session was skipped and the note went to
// the forged one (201). With the session selector naming the stuck session
// the answer is 503 busy too (spec "Target cannot be looked up", user
// decision 2026-12-01), not 409.
func TestNoteLookupTimeoutIsBusy_SEC11(t *testing.T) {
	var blocking atomic.Bool
	release := make(chan struct{})
	stuck := make(chan struct{}, 1)
	it := newIngestT(t, func(o *IngestOptions) {
		o.Config.Interaction.Steer = true
		o.Config.Store.CaptureContent = true
		o.steerMode = steer.Direct
		o.Enrichers = []func(string) pipeline.Enricher{func(sid string) pipeline.Enricher {
			return pipeline.EnricherFunc(func(e event.Event) []event.Event {
				if sid == fxSession && blocking.Load() {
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
	var once sync.Once
	unblock := func() { once.Do(func() { blocking.Store(false); close(release) }) }
	defer unblock()
	old := lookupTimeout
	lookupTimeout = 200 * time.Millisecond
	t.Cleanup(func() { lookupTimeout = old })
	s := &steerT{ingestT: it, h: NewHandler(Options{Port: testPort, Token: goodToken, Ingest: it.in})}
	s.start(t)
	s.hook(t, "session-start.json", map[string]any{"session_id": forgedSession})
	s.waitAgentIn(t, forgedSession, event.MainAgentID, project.AgentRunning)

	blocking.Store(true)
	if body := s.hook(t, "pre-tool-use-agent.json", nil); body != "{}" {
		t.Fatalf("real PreToolUse while stuck = %q", body)
	}
	select {
	case <-stuck:
	case <-time.After(10 * time.Second):
		t.Fatal("the real session never got stuck")
	}
	for _, agent := range []string{event.MainAgentID, fxSubagent} {
		for _, path := range []string{"/v1/agents/" + agent + "/notes", "/v1/agents/" + agent + "/notes?session=" + fxSession} {
			code, body := s.api(t, http.MethodPost, path, `{"text":"Rotate the staging credentials."}`, true)
			if code != http.StatusServiceUnavailable || body["error"] != errNotLogged {
				t.Errorf("POST %s while its session is stuck = %d %v, want 503 busy", path, code, body)
			}
		}
	}
	if n := s.in.steer.q.Len(); n != 0 {
		t.Fatalf("queue holds %d notes, want 0", n)
	}
	unblock()
	if body := s.hook(t, "pre-tool-use-agent.json", map[string]any{"session_id": forgedSession}); body != "{}" {
		t.Errorf("forged PreToolUse = %q, want {}", body)
	}
	// Once the session answers again the sub-agent takes notes.
	s.mustPost(t, fxSubagent, "After the stall.")
}

// SEC-07, FR-6D: with steering on and notes queued for the orchestrator
// and a sub-agent, PermissionRequest still gets the empty body (no
// decision: the terminal prompt appears), in both delivery modes, and the
// notes stay queued for the next tool hook.
func TestPermissionRequestSteerOnEmpty_SEC07(t *testing.T) {
	for _, mode := range []steer.Mode{steer.Direct, steer.Relay} {
		t.Run(map[steer.Mode]string{steer.Direct: "direct", steer.Relay: "relay"}[mode], func(t *testing.T) {
			s := newSteerT(t, true, mode)
			s.start(t)
			mainID := s.mustPost(t, event.MainAgentID, "Note for main.")
			subID := s.mustPost(t, fxSubagent, "Note for the sub-agent.")
			for round := range 3 {
				for _, set := range []map[string]any{
					{"session_id": fxSession},
					{"session_id": fxSession, "agent_id": fxSubagent, "agent_type": fxSubType},
				} {
					if body := s.hook(t, "permission-request.json", set); body != "" {
						t.Fatalf("round %d PermissionRequest %v = %q, want an empty body", round, set, body)
					}
				}
			}
			if got := s.in.steer.q.Queued(fxSession, event.MainAgentID); !slices.Equal(got, []string{mainID}) {
				t.Errorf("main queue %v, want [%s]", got, mainID)
			}
			if got := s.in.steer.q.Queued(fxSession, fxSubagent); !slices.Equal(got, []string{subID}) {
				t.Errorf("sub-agent queue %v, want [%s]", got, subID)
			}
			if got := contextOf(t, s.hook(t, "pre-tool-use-agent.json", nil), "PreToolUse"); got != steer.Enveloped("Note for main.") {
				t.Errorf("main PreToolUse after the requests carried %q", got)
			}
			hook, hookSet := "pre-tool-use-bash-subagent.json", map[string]any(nil)
			if mode == steer.Relay {
				hook, hookSet = "pre-tool-use-agent.json", nil // relayed through main
			}
			if got := contextOf(t, s.hook(t, hook, hookSet), "PreToolUse"); !strings.HasSuffix(got, "\nNote for the sub-agent.") {
				t.Errorf("next tool hook carried %q", got)
			}
			var delivered []string
			for _, e := range steerEvents(t, s.logs(t)[fxSession]) {
				if e["kind"] == string(event.KindSteerDelivered) {
					delivered = append(delivered, e["note_id"]+" "+e["via"])
				}
			}
			if want := []string{mainID + " tool.pre", subID + " tool.pre"}; !slices.Equal(delivered, want) {
				t.Errorf("deliveries %v, want %v", delivered, want)
			}
		})
	}
}
