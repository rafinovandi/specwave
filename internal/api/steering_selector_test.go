package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
)

// The notes route's session selector (user decision 2026-12-01,
// ARCHITECTURE §7.5 "One target session", §8): POST
// /v1/agents/{id}/notes?session=<session_id>.

// otherSession is a second session that never sends SessionEnd (a crashed
// session, or one open in another project).
const otherSession = "other-session-0001"

// postIn queues text for agent in the selected session and returns the
// status and body.
func (s *steerT) postIn(t *testing.T, session, agent, text string) (int, map[string]string) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"text": text})
	return s.api(t, http.MethodPost, "/v1/agents/"+agent+"/notes?session="+url.QueryEscape(session), string(b), true)
}

// FR-67, SEC-11: with main live in the real session and in another one that
// never ended, a note for main without a selector is ambiguous (409), but
// with ?session= it is queued for the selected session only and delivered
// there; the other session's hooks get {}. A selector that names a session
// where the agent is not live, an ended session, or a session the server
// has never seen gets 409 agent_not_running and opens nothing; a malformed
// selector gets 400 invalid_note. Nothing refused is queued or logged.
func TestNoteSessionSelector_FR67_SEC11(t *testing.T) {
	s := newSteerT(t, true, steer.Direct)
	s.start(t)
	s.hook(t, "session-start.json", map[string]any{"session_id": otherSession})
	s.waitAgentIn(t, otherSession, event.MainAgentID, project.AgentRunning)

	if code, body := s.api(t, http.MethodPost, "/v1/agents/"+event.MainAgentID+"/notes", `{"text":"No selector."}`, true); code != http.StatusConflict || body["error"] != errAmbiguous {
		t.Fatalf("POST main without a selector = %d %v, want 409 %s", code, body, errAmbiguous)
	}

	code, body := s.postIn(t, fxSession, event.MainAgentID, "For the selected session.")
	if code != http.StatusCreated || !event.ValidID(body["note_id"]) {
		t.Fatalf("POST main?session=real = %d %v, want 201 with a note id", code, body)
	}
	mainID := body["note_id"]
	if got := s.hook(t, "pre-tool-use-agent.json", map[string]any{"session_id": otherSession}); got != "{}" {
		t.Errorf("other session's PreToolUse = %q, want {}", got)
	}
	if got := contextOf(t, s.hook(t, "pre-tool-use-agent.json", nil), "PreToolUse"); got != steer.Enveloped("For the selected session.") {
		t.Errorf("selected session's main got %q", got)
	}

	// The same selector also works for an id live in one session only.
	code, body = s.postIn(t, fxSession, fxSubagent, "Sub-agent, selected.")
	if code != http.StatusCreated {
		t.Fatalf("POST sub-agent?session=real = %d %v, want 201", code, body)
	}
	subID := body["note_id"]

	refused := []struct {
		name, session, agent string
		code                 int
		err                  string
	}{
		{"agent not live in the selected session", otherSession, fxSubagent, http.StatusConflict, errNotRunning},
		{"session never seen", "never-seen-0001", event.MainAgentID, http.StatusConflict, errNotRunning},
	}
	for _, tt := range refused {
		if code, body := s.postIn(t, tt.session, tt.agent, "Refused."); code != tt.code || body["error"] != tt.err {
			t.Errorf("%s: POST = %d %v, want %d %s", tt.name, code, body, tt.code, tt.err)
		}
	}
	if slices.Contains(s.in.pipe.Sessions(), "never-seen-0001") {
		t.Error("a selector for a session never seen opened it")
	}
	for _, q := range []string{"session=", "session=..%2Fx", "session=a&session=b", "session=" + strings.Repeat("s", event.MaxIdentLen+1)} {
		if code, body := s.api(t, http.MethodPost, "/v1/agents/"+event.MainAgentID+"/notes?"+q, `{"text":"Bad selector."}`, true); code != http.StatusBadRequest || body["error"] != errInvalidNote {
			t.Errorf("POST ?%s = %d %v, want 400 %s", q, code, body, errInvalidNote)
		}
	}
	// No token: 401 before the selector is read.
	if code, _ := s.api(t, http.MethodPost, "/v1/agents/main/notes?session="+fxSession, `{"text":"x"}`, false); code != http.StatusUnauthorized {
		t.Errorf("POST with a selector and no token = %d, want 401", code)
	}

	// Once the other session ends, its main is no target either.
	s.hook(t, "session-end.json", map[string]any{"session_id": otherSession})
	s.waitAgentIn(t, otherSession, event.MainAgentID, project.AgentDone)
	if code, body := s.postIn(t, otherSession, event.MainAgentID, "Too late."); code != http.StatusConflict || body["error"] != errNotRunning {
		t.Errorf("POST main?session=ended = %d %v, want 409 %s", code, body, errNotRunning)
	}
	if n := s.in.steer.q.Len(); n != 1 {
		t.Errorf("queue holds %d notes, want 1 (the sub-agent's)", n)
	}

	logs := s.logs(t)
	if ev := steerEvents(t, logs[otherSession]); len(ev) != 0 {
		t.Errorf("other session steer events: %v", ev)
	}
	var got []string
	for _, e := range steerEvents(t, logs[fxSession]) {
		got = append(got, e["kind"]+" "+e["note_id"])
	}
	if want := []string{"steer.queued " + mainID, "steer.delivered " + mainID, "steer.queued " + subID}; !slices.Equal(got, want) {
		t.Errorf("real session steer events %v, want %v", got, want)
	}
}

// SEC-11: a selected session that the steering record shows open with the
// agent but that is not in memory (evicted as least recently used) gets
// 503 busy and is reopened, so a retry is decided by its projection; a
// selected session the record does not show open is never opened (409).
// The record is filled directly, as in TestNoteRefusedAfterHoldersOverflow_SEC11;
// the eviction itself is covered by TestNoteAfterSessionFloodEvictsReal_SEC11.
func TestNoteSessionSelectorNotInMemory_SEC11(t *testing.T) {
	s := newSteerT(t, true, steer.Direct)
	s.start(t)
	const parked = "parked-session-0001"
	s.in.steer.holders.Observe(event.Event{SessionID: parked, Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindSessionStart})
	if slices.Contains(s.in.pipe.Sessions(), parked) {
		t.Fatal("the parked session is in memory")
	}
	if code, body := s.postIn(t, parked, event.MainAgentID, "Parked."); code != http.StatusServiceUnavailable || body["error"] != errNotLogged {
		t.Fatalf("POST main?session=parked = %d %v, want 503 %s", code, body, errNotLogged)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !slices.Contains(s.in.pipe.Sessions(), parked) {
		if time.Now().After(deadline) {
			t.Fatal("the parked session was never reopened")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Reopened from an empty log: main is not live there, so the retry is
	// refused, and nothing was queued.
	if code, body := s.postIn(t, parked, event.MainAgentID, "Parked."); code != http.StatusConflict || body["error"] != errNotRunning {
		t.Errorf("retry = %d %v, want 409 %s", code, body, errNotRunning)
	}
	// The sub-agent is not recorded in the parked session: 409, not 503.
	const parked2 = "parked-session-0002"
	s.in.steer.holders.Observe(event.Event{SessionID: parked2, Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindSessionStart})
	if code, body := s.postIn(t, parked2, fxSubagent, "Wrong session."); code != http.StatusConflict || body["error"] != errNotRunning {
		t.Errorf("POST sub-agent?session=parked2 = %d %v, want 409 %s", code, body, errNotRunning)
	}
	if slices.Contains(s.in.pipe.Sessions(), parked2) {
		t.Error("a session that cannot hold the agent was reopened")
	}
	if n := s.in.steer.q.Len(); n != 0 {
		t.Errorf("queue holds %d notes, want 0", n)
	}
}

// SEC-11: after the steering record overflowed, a note without a selector
// is refused (TestNoteRefusedAfterHoldersOverflow_SEC11), but a selected
// session in memory is asked alone, so its live agent still takes a note.
func TestNoteSessionSelectorAfterOverflow_SEC11(t *testing.T) {
	s := newSteerT(t, true, steer.Direct)
	s.start(t)
	for i := 0; i <= steer.MaxOpenSessions; i++ {
		s.in.steer.holders.Observe(event.Event{
			SessionID: fmt.Sprintf("made-up-%05d", i), Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindSessionStart,
		})
	}
	if _, overflow := s.in.steer.holders.Find(event.MainAgentID, nil); !overflow {
		t.Fatal("the steering record did not overflow")
	}
	if code, body := s.postIn(t, fxSession, fxSubagent, "Selected after the overflow."); code != http.StatusCreated {
		t.Fatalf("POST sub-agent?session=real after the overflow = %d %v, want 201", code, body)
	}
	if got := contextOf(t, s.hook(t, "pre-tool-use-bash-subagent.json", nil), "PreToolUse"); got != steer.Enveloped("Selected after the overflow.") {
		t.Errorf("sub-agent got %q", got)
	}
}
