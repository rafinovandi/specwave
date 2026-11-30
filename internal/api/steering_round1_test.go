package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
)

// Stage 5 loop round 1 (add-steering-queue): regression tests for the
// security review findings.

// forgedSession is a session id another local process made up. The hook
// route takes no token (loopback only), so any local process can open a
// session with it and make its orchestrator "main" live.
const forgedSession = "forged-session-0001"

// waitAgentIn waits until the projection of session shows agent with status.
func (s *steerT) waitAgentIn(t *testing.T, session, agent, status string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, ok := s.in.pipe.State(context.Background(), session)
		if ok && st.Agents[agent] != nil && st.Agents[agent].Status == status {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent %s of %s never reached %s", agent, session, status)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// SEC-11, FR-67 (ARCHITECTURE §8 Steering, §11): an agent id that is live
// in more than one session has no single target. With "main" live in the
// real session and in a forged one, the note is refused with 409
// agent_ambiguous, nothing is queued or logged, and the forged session's
// next tool hook gets {}. Before the fix the session with the latest event
// won, so the forged session took the note.
func TestNoteForIdLiveInTwoSessions_SEC11(t *testing.T) {
	s := newSteerT(t, true, steer.Direct)
	s.start(t)
	s.hook(t, "session-start.json", map[string]any{"session_id": forgedSession})
	s.waitAgentIn(t, forgedSession, event.MainAgentID, project.AgentRunning)
	// The forged session moves last, as it would to win a "latest" rule.
	s.hook(t, "pre-tool-use-agent.json", map[string]any{"session_id": forgedSession})

	code, out := s.post(t, event.MainAgentID, "Rotate the staging credentials.")
	if code != http.StatusConflict || out != "" {
		t.Fatalf("POST note for main live in two sessions = %d %q, want 409 and no note id", code, out)
	}
	if _, body := s.api(t, http.MethodPost, "/v1/agents/"+event.MainAgentID+"/notes", `{"text":"again"}`, true); body["error"] != "agent_ambiguous" {
		t.Errorf("error = %q, want agent_ambiguous", body["error"])
	}
	if n := s.in.steer.q.Len(); n != 0 {
		t.Fatalf("queue holds %d notes, want 0", n)
	}
	for _, sid := range []string{forgedSession, fxSession} {
		if body := s.hook(t, "pre-tool-use-agent.json", map[string]any{"session_id": sid}); body != "{}" {
			t.Errorf("%s PreToolUse = %q, want {}", sid, body)
		}
	}
	// A sub-agent id live in one session only still takes notes, and once
	// the forged session ends "main" has one target again.
	sub := s.mustPost(t, fxSubagent, "Only the real sub-agent.")
	s.hook(t, "session-end.json", map[string]any{"session_id": forgedSession})
	s.waitAgentIn(t, forgedSession, event.MainAgentID, project.AgentDone)
	mainID := s.mustPost(t, event.MainAgentID, "For the real orchestrator.")
	if got := contextOf(t, s.hook(t, "pre-tool-use-agent.json", nil), "PreToolUse"); got != steer.Enveloped("For the real orchestrator.") {
		t.Errorf("real main got %q", got)
	}

	logs := s.logs(t)
	if ev := steerEvents(t, logs[forgedSession]); len(ev) != 0 {
		t.Errorf("forged session steer events: %v", ev)
	}
	var got []string
	for _, e := range steerEvents(t, logs[fxSession]) {
		got = append(got, e["kind"]+" "+e["note_id"])
	}
	want := []string{"steer.queued " + sub, "steer.queued " + mainID, "steer.delivered " + mainID}
	if len(got) != len(want) {
		t.Fatalf("real session steer events %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("real session steer event %d = %q, want %q", i, got[i], want[i])
		}
	}
}
