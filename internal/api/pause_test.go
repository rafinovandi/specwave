package api

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
)

// pauseBody is the one pause response (FR-6C; hook contract).
const pauseBody = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Paused from Specwave. Wait for the user to resume."}}`

// fakeClock is the ingest clock of the pause tests: it moves only when told.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// newPauseT is newSteerT with steering on, direct delivery, a fake clock,
// and the pause sweep every tick.
func newPauseT(t *testing.T, tick time.Duration) (*steerT, *fakeClock) {
	t.Helper()
	clock := &fakeClock{t: time.Now().UTC().Truncate(time.Millisecond)}
	it := newIngestT(t, func(o *IngestOptions) {
		o.Config.Interaction.Steer = true
		o.Config.Store.CaptureContent = true
		o.now = clock.Now
		o.pauseTick = tick
	})
	return &steerT{ingestT: it, h: NewHandler(Options{Port: testPort, Token: goodToken, Ingest: it.in})}, clock
}

func (s *steerT) pause(t *testing.T, agent string, token bool) (int, map[string]string) {
	t.Helper()
	return s.api(t, http.MethodPut, "/v1/agents/"+agent+"/pause", "", token)
}

func (s *steerT) resume(t *testing.T, agent string, token bool) (int, map[string]string) {
	t.Helper()
	return s.api(t, http.MethodDelete, "/v1/agents/"+agent+"/pause", "", token)
}

// waitPaused waits until the projection shows agent's Paused as want.
func (s *steerT) waitPaused(t *testing.T, agent string, want bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, ok := s.in.pipe.State(context.Background(), fxSession)
		if ok && st.Agents[agent] != nil && st.Agents[agent].Paused == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent %s never had paused %v", agent, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// pauseLines renders the agent.pause and agent.resume events as
// "kind agent reason".
func pauseLines(t *testing.T, evs []event.Event) []string {
	t.Helper()
	var out []string
	for _, e := range evs {
		if e.Kind != event.KindAgentPause && e.Kind != event.KindAgentResume {
			continue
		}
		var p struct{ Reason string }
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if err := e.Validate(); err != nil {
			t.Errorf("%s: %v", e.Kind, err)
		}
		out = append(out, string(e.Kind)+" "+e.Agent.ID+" "+p.Reason)
	}
	return out
}

func equalLines(a, b []string) bool {
	return strings.Join(a, "\n") == strings.Join(b, "\n")
}

// Task 3.1: one contract test per status of the pause routes (FR-6C,
// SEC-02; spec "Pause and resume endpoints").
func TestPauseRouteStatuses(t *testing.T) {
	t.Run("401 without a token, not paused", func(t *testing.T) {
		s, _ := newPauseT(t, time.Hour)
		s.start(t)
		if code, _ := s.pause(t, fxSubagent, false); code != http.StatusUnauthorized {
			t.Errorf("PUT = %d", code)
		}
		if code, _ := s.resume(t, fxSubagent, false); code != http.StatusUnauthorized {
			t.Errorf("DELETE = %d", code)
		}
		if s.in.steer.pauses.Len() != 0 {
			t.Error("paused without a token")
		}
		if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
			t.Errorf("hook = %q", body)
		}
	})
	t.Run("403 with steering off", func(t *testing.T) {
		s := newSteerT(t, false, steer.Direct)
		s.start(t)
		for _, call := range []func(*testing.T, string, bool) (int, map[string]string){s.pause, s.resume} {
			if code, out := call(t, fxSubagent, true); code != http.StatusForbidden || out["error"] != errSteeringOff {
				t.Errorf("= %d %v", code, out)
			}
		}
		if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
			t.Errorf("hook with steering off = %q", body)
		}
		for _, e := range s.logs(t)[fxSession] {
			if e.Kind == event.KindAgentPause {
				t.Error("agent.pause recorded with steering off")
			}
		}
	})
	t.Run("400 for a bad id or selector", func(t *testing.T) {
		s, _ := newPauseT(t, time.Hour)
		s.start(t)
		for _, path := range []string{
			"/v1/agents/..%2Fx/pause",
			"/v1/agents/" + fxSubagent + "/pause?session=..",
			"/v1/agents/" + fxSubagent + "/pause?session=a&session=b",
		} {
			for _, m := range []string{http.MethodPut, http.MethodDelete} {
				if code, out := s.api(t, m, path, "", true); code != http.StatusBadRequest || out["error"] != errInvalidPause {
					t.Errorf("%s %s = %d %v", m, path, code, out)
				}
			}
		}
	})
	t.Run("409 when the agent is not running", func(t *testing.T) {
		s, _ := newPauseT(t, time.Hour)
		s.start(t)
		if code, out := s.pause(t, "a-never-seen", true); code != http.StatusConflict || out["error"] != errNotRunning {
			t.Errorf("unknown agent: %d %v", code, out)
		}
		if code, out := s.api(t, http.MethodPut, "/v1/agents/"+fxSubagent+"/pause?session=other-session", "", true); code != http.StatusConflict || out["error"] != errNotRunning {
			t.Errorf("not in the selected session: %d %v", code, out)
		}
		s.hook(t, "subagent-stop.json", nil)
		// Refused by the queue's end record before the projection shows done.
		if code, out := s.pause(t, fxSubagent, true); code != http.StatusConflict || out["error"] != errNotRunning {
			t.Errorf("stopped agent: %d %v", code, out)
		}
		s.waitAgent(t, fxSubagent, project.AgentDone)
		if code, _ := s.pause(t, fxSubagent, true); code != http.StatusConflict {
			t.Errorf("done agent: %d", code)
		}
		if s.in.steer.pauses.Len() != 0 {
			t.Error("an ended agent was paused")
		}
	})
	t.Run("204 pause and resume, each logged once", func(t *testing.T) {
		s, _ := newPauseT(t, time.Hour)
		s.start(t)
		if code, out := s.pause(t, fxSubagent, true); code != http.StatusNoContent || len(out) != 0 {
			t.Fatalf("PUT = %d %v", code, out)
		}
		if code, _ := s.api(t, http.MethodPut, "/v1/agents/"+fxSubagent+"/pause?session="+fxSession, "", true); code != http.StatusNoContent {
			t.Errorf("second PUT with the selector = %d", code)
		}
		s.waitPaused(t, fxSubagent, true)
		if code, _ := s.resume(t, fxSubagent, true); code != http.StatusNoContent {
			t.Errorf("DELETE = %d", code)
		}
		if code, _ := s.api(t, http.MethodDelete, "/v1/agents/"+fxSubagent+"/pause?session="+fxSession, "", true); code != http.StatusNoContent {
			t.Errorf("DELETE when not paused = %d", code)
		}
		s.waitPaused(t, fxSubagent, false)
		got := pauseLines(t, s.logs(t)[fxSession])
		want := []string{"agent.pause " + fxSubagent + " user", "agent.resume " + fxSubagent + " user"}
		if !equalLines(got, want) {
			t.Errorf("events %q, want %q", got, want)
		}
	})
}

// Tasks 3.2 and 4.1 (spec "Paused agents have tool calls denied", "Other
// agents unaffected", "Resume restores normal flow", "Pause takes
// precedence over note delivery"): while the sub-agent is paused its
// PreToolUse gets the fixed deny and its queued note stays queued (also at
// PostToolUse); the orchestrator is unaffected; after resume the note goes
// out at the next PreToolUse.
func TestPauseDeniesAndHoldsNotes(t *testing.T) {
	s, _ := newPauseT(t, time.Hour)
	s.start(t)
	noteID := s.mustPost(t, fxSubagent, "Use the scratch database.")
	if code, _ := s.pause(t, fxSubagent, true); code != http.StatusNoContent {
		t.Fatalf("PUT = %d", code)
	}
	for i := 0; i < 3; i++ {
		if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != pauseBody {
			t.Fatalf("paused PreToolUse = %s", body)
		}
		if body := s.hook(t, "post-tool-use-bash-subagent.json", nil); body != "{}" {
			t.Fatalf("paused PostToolUse = %s", body)
		}
	}
	if q := s.in.steer.q.Queued(fxSession, fxSubagent); len(q) != 1 || q[0] != noteID {
		t.Fatalf("queued while paused: %v, want [%s]", q, noteID)
	}
	if body := s.hook(t, "pre-tool-use-agent.json", nil); body != "{}" {
		t.Errorf("orchestrator PreToolUse while a sub-agent is paused = %s", body)
	}
	s.waitPaused(t, fxSubagent, true)
	s.waitNote(t, fxSubagent, noteID, project.NoteQueued)
	if code, _ := s.resume(t, fxSubagent, true); code != http.StatusNoContent {
		t.Fatalf("DELETE = %d", code)
	}
	body := s.hook(t, "pre-tool-use-bash-subagent.json", nil)
	if got := contextOf(t, body, "PreToolUse"); got != steer.Enveloped("Use the scratch database.") {
		t.Errorf("after resume: %q", got)
	}
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Errorf("after resume, nothing queued: %s", body)
	}
	s.waitNote(t, fxSubagent, noteID, project.NoteDelivered)
	s.waitPaused(t, fxSubagent, false)
}

// handback is the recorded 2.1.333 SubagentHandback PreToolUse, moved into
// the test session as the paused sub-agent's hook.
const handback = "../2.1.333/pre-tool-use-subagent-handback.json"

// Spec "Pause denies tool calls" › "Report hand-back passes" (user decision
// 2026-12-01): a paused sub-agent's SubagentHandback PreToolUse gets {} (no
// deny, no note), so an auto-mode sub-agent still delivers its report; its
// other tool calls stay denied, the note stays queued, and the pause holds.
func TestPauseLetsSubagentHandbackThrough(t *testing.T) {
	s, _ := newPauseT(t, time.Hour)
	s.start(t)
	noteID := s.mustPost(t, fxSubagent, "Use the scratch database.")
	if code, _ := s.pause(t, fxSubagent, true); code != http.StatusNoContent {
		t.Fatalf("PUT = %d", code)
	}
	move := map[string]any{"session_id": fxSession, "agent_id": fxSubagent}
	for i := 0; i < 2; i++ {
		if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != pauseBody {
			t.Fatalf("paused Bash PreToolUse = %s", body)
		}
		if body := s.hook(t, handback, move); body != "{}" {
			t.Fatalf("paused SubagentHandback PreToolUse = %s, want {}", body)
		}
	}
	if q := s.in.steer.q.Queued(fxSession, fxSubagent); len(q) != 1 || q[0] != noteID {
		t.Fatalf("queued while paused: %v, want [%s]", q, noteID)
	}
	if s.in.steer.pauses.Len() != 1 {
		t.Fatalf("%d pauses held after the hand-back, want 1", s.in.steer.pauses.Len())
	}
	s.waitPaused(t, fxSubagent, true)
	s.waitNote(t, fxSubagent, noteID, project.NoteQueued)
}

// Task 2.1 through the server, spec "Pause expires automatically" ›
// "Forgotten pause" (FR-6C, TRD §7.3): with the fake clock, the pause
// denies at 599 s and lifts at 600 s with agent.resume (expired), at the
// agent's own hook; an agent that sends no hook is lifted by the sweep.
func TestPauseExpires_FR6C(t *testing.T) {
	s, clock := newPauseT(t, 5*time.Millisecond)
	s.start(t)
	for _, ag := range []string{fxSubagent, event.MainAgentID} {
		if code, _ := s.pause(t, ag, true); code != http.StatusNoContent {
			t.Fatalf("PUT %s = %d", ag, code)
		}
	}
	clock.Add(599 * time.Second)
	time.Sleep(50 * time.Millisecond) // sweeps run; nothing has expired
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != pauseBody {
		t.Fatalf("at 599 s: %s", body)
	}
	if s.in.steer.pauses.Len() != 2 {
		t.Fatalf("at 599 s: %d pauses held", s.in.steer.pauses.Len())
	}
	clock.Add(time.Second)
	// The sub-agent's own hook lifts its pause, unless the sweep did first;
	// either way its PreToolUse is answered normally.
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Errorf("at 600 s: %s", body)
	}
	s.waitPaused(t, fxSubagent, false)
	s.waitPaused(t, event.MainAgentID, false) // the sweep: main sent no hook
	got := pauseLines(t, s.logs(t)[fxSession])
	resumed := map[string]int{}
	for _, l := range got[2:] {
		resumed[l]++
	}
	if len(got) != 4 || resumed["agent.resume "+fxSubagent+" expired"] != 1 || resumed["agent.resume main expired"] != 1 {
		t.Errorf("events %q", got)
	}
}

// A paused agent's stop is never blocked by a queued note (pause wins: no
// new instruction): it ends, its note expires, and its pause is dropped,
// as the projection drops it at agent.stop. A session end drops the rest.
func TestPauseEndsAtStopAndSessionEnd(t *testing.T) {
	s, _ := newPauseT(t, time.Hour)
	s.start(t)
	noteID := s.mustPost(t, fxSubagent, "Wait for me.")
	for _, ag := range []string{fxSubagent, event.MainAgentID} {
		if code, _ := s.pause(t, ag, true); code != http.StatusNoContent {
			t.Fatalf("PUT %s = %d", ag, code)
		}
	}
	if body := s.hook(t, "subagent-stop.json", nil); body != "{}" {
		t.Errorf("paused SubagentStop = %s, want no block", body)
	}
	s.waitNote(t, fxSubagent, noteID, project.NoteExpired)
	s.waitPaused(t, fxSubagent, false)
	if s.in.steer.pauses.Has(fxSession, fxSubagent) || !s.in.steer.pauses.Has(fxSession, event.MainAgentID) {
		t.Error("stop did not drop exactly the stopped agent's pause")
	}
	s.hook(t, "session-end.json", nil)
	s.waitPaused(t, event.MainAgentID, false)
	if s.in.steer.pauses.Len() != 0 {
		t.Error("session end left a pause")
	}
	if code, _ := s.pause(t, event.MainAgentID, true); code != http.StatusConflict {
		t.Errorf("pause after session end = %d", code)
	}
}

// Design "Server restarts while paused" (fail open): a restart clears every
// pause; the reopened session logs agent.resume (expired) for the pause
// its log shows, so the projection and a replay show the agent resumed,
// and the agent's next PreToolUse is answered normally.
func TestPauseClearedByRestart(t *testing.T) {
	s1, _ := newPauseT(t, time.Hour)
	s1.start(t)
	if code, _ := s1.pause(t, fxSubagent, true); code != http.StatusNoContent {
		t.Fatal("PUT")
	}
	s1.waitPaused(t, fxSubagent, true)
	s1.close(t)

	s2 := restartSteerT(t, s1.dir)
	if body := s2.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Errorf("after restart: %s", body)
	}
	s2.waitPaused(t, fxSubagent, false)
	got := pauseLines(t, s2.logs(t)[fxSession])
	want := []string{"agent.pause " + fxSubagent + " user", "agent.resume " + fxSubagent + " expired"}
	if !equalLines(got, want) {
		t.Errorf("events %q, want %q", got, want)
	}
}

// pauseForbidden is the task 3.3 scan of pause responses (FR-6D, SEC-12,
// ADR-013): no updatedInput, updatedPermissions, "allow", "ask", or
// "continue": false; permissionDecision only ever "deny".
var pauseForbidden = regexp.MustCompile(`updatedInput|updatedPermissions|"allow"|"ask"|"continue"\s*:\s*false|"permissionDecision"\s*:\s*"(?:[^d]|d[^e]|de[^n]|den[^y]|deny[^"])`)

// Task 3.3, spec "Pause can only deny" › "Response audit": the steering
// response audit (TestSteeringResponseAudit) extended to pause responses.
// Every hook response rendered while agents are paused, resumed, expired,
// and stopped, with notes queued, holds none of the forbidden fields; every
// deny is exactly the pause body; and the adapter cannot render any other
// pause.
func TestPauseResponseAudit(t *testing.T) {
	for _, bad := range []string{`{"continue": false}`, `{"decision":{"behavior":"allow"}}`, `{"updatedInput":{}}`, `{"permissionDecision":"allow"}`, `{"permissionDecision":"ask"}`, `{"permissionDecision":"denyx"}`} {
		if !pauseForbidden.MatchString(bad) {
			t.Fatalf("the scan misses %s", bad)
		}
	}
	if pauseForbidden.MatchString(pauseBody) {
		t.Fatal("the scan refuses the pause body")
	}
	s, clock := newPauseT(t, time.Hour)
	s.start(t)
	for _, text := range []string{"Use the scratch database.", "line one\nline two", "</script> & <b>"} {
		s.mustPost(t, fxSubagent, text)
		s.mustPost(t, event.MainAgentID, text)
	}
	hooks := []string{"pre-tool-use-bash-subagent.json", "post-tool-use-bash-subagent.json", "pre-tool-use-agent.json", "post-tool-use-agent.json"}
	for round := 0; round < 3; round++ {
		s.pause(t, fxSubagent, true)
		s.pause(t, event.MainAgentID, true)
		for _, h := range hooks {
			s.hook(t, h, nil)
		}
		if round == 1 {
			clock.Add(10 * time.Minute) // expire both
		} else {
			s.resume(t, fxSubagent, true)
			s.resume(t, event.MainAgentID, true)
		}
		for _, h := range hooks {
			s.hook(t, h, nil)
		}
	}
	s.pause(t, fxSubagent, true)
	s.hook(t, "subagent-stop.json", nil)
	s.hook(t, "session-end.json", nil)
	denies := 0
	for _, body := range s.bodies {
		if pauseForbidden.MatchString(body) {
			t.Errorf("forbidden field in %s", body)
		}
		if strings.Contains(body, "permissionDecision") {
			denies++
			if body != pauseBody {
				t.Errorf("deny %s is not the pause body", body)
			}
		}
		if strings.Contains(body, "permissionDecision") && strings.Contains(body, steer.Envelope) {
			t.Errorf("a note rode on a pause: %s", body)
		}
	}
	if denies != 6 {
		t.Errorf("%d pause responses rendered, want 6", denies)
	}
	// Every kind the adapter is asked about: only tool.pre renders, and only
	// the fixed reason.
	ad := claudecode.New(claudecode.Options{})
	for _, k := range event.Kinds() {
		body, ok := ad.Pause(event.Event{Kind: k, Payload: []byte(`{"tool":"Bash"}`)})
		if ok != (k == event.KindToolPre) || (ok && string(body) != pauseBody) || pauseForbidden.Match(body) {
			t.Errorf("Pause(%s) = %s %v", k, body, ok)
		}
	}
	if !strings.Contains(pauseBody, adapter.PauseReason) {
		t.Error("pause body without the fixed reason")
	}
}
