package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
)

// Stage 5 loop round 3 (add-steering-queue): tests for the gaps the stage 5
// mutation run found in the notes route's fail-closed lookup.

// SEC-11 (ARCHITECTURE §7.5 "One target session", §11): once the steering
// record overflowed (more than steer.MaxOpenSessions open sessions seen),
// any session may hold any agent id, so a note is refused with 409
// agent_ambiguous even for an id live in exactly one session in memory,
// and nothing is queued. The record is filled directly: 4,096 sessions
// through the hook route would take minutes under -race, and the publisher
// that feeds it is covered by TestNoteAfterSessionFloodEvictsReal_SEC11.
func TestNoteRefusedAfterHoldersOverflow_SEC11(t *testing.T) {
	s := newSteerT(t, true, steer.Direct)
	s.start(t)
	before := s.mustPost(t, fxSubagent, "Before the overflow.")
	if got := contextOf(t, s.hook(t, "pre-tool-use-bash-subagent.json", nil), "PreToolUse"); got != steer.Enveloped("Before the overflow.") {
		t.Fatalf("note %s before the overflow delivered as %q", before, got)
	}
	for i := 0; i <= steer.MaxOpenSessions; i++ {
		s.in.steer.holders.Observe(event.Event{
			SessionID: fmt.Sprintf("made-up-%05d", i), Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindSessionStart,
		})
	}
	if _, overflow := s.in.steer.holders.Find(fxSubagent, nil); !overflow {
		t.Fatal("the steering record did not overflow")
	}
	for _, agent := range []string{event.MainAgentID, fxSubagent} {
		code, body := s.api(t, http.MethodPost, "/v1/agents/"+agent+"/notes", `{"text":"After the overflow."}`, true)
		if code != http.StatusConflict || body["error"] != errAmbiguous {
			t.Errorf("POST for %s after the overflow = %d %v, want 409 %s", agent, code, body, errAmbiguous)
		}
	}
	if n := s.in.steer.q.Len(); n != 0 {
		t.Fatalf("queue holds %d notes, want 0", n)
	}
	for _, name := range []string{"pre-tool-use-bash-subagent.json", "pre-tool-use-agent.json"} {
		if body := s.hook(t, name, nil); body != "{}" {
			t.Errorf("%s after the overflow = %q, want {}", name, body)
		}
	}
}

// SEC-11 (ARCHITECTURE §7.5 "One target session", §11), the recovered
// path: after a restart the steering record is empty, and a reopened
// session's agents that send no hook of their own are recorded only from
// its recovered projection (steering.recovered → Holders.Reset). Here the
// real session reopens on a hook of main only, so its sub-agent is live
// only in the log; a forged session makes the same sub-agent id live and
// a flood pushes the real session out of memory. The note for the
// sub-agent must still be refused (409 agent_ambiguous). Without the reset
// the real session would be recorded with main only, the forged session
// would be the only holder, and the note would go to it (201).
func TestNoteAfterRestartFloodCountsRecovered_SEC11(t *testing.T) {
	old := lookupTimeout
	lookupTimeout = time.Minute // 256 snapshots on a loaded machine; not what this test checks
	t.Cleanup(func() { lookupTimeout = old })
	s1 := newSteerT(t, true, steer.Direct)
	s1.start(t)
	s1.close(t)

	s := restartSteerT(t, s1.dir)
	if body := s.hook(t, "pre-tool-use-agent.json", nil); body != "{}" {
		t.Fatalf("real main PreToolUse after the restart = %q", body)
	}
	s.waitAgent(t, fxSubagent, project.AgentRunning) // recovered from the log
	for i := range pipeline.DefaultMaxSessions - 1 {
		s.hook(t, "session-end.json", map[string]any{"session_id": fmt.Sprintf("flood-%04d", i)})
	}
	s.hook(t, "session-start.json", map[string]any{"session_id": forgedSession})
	s.waitAgentIn(t, forgedSession, event.MainAgentID, project.AgentRunning)
	s.hook(t, "subagent-start.json", map[string]any{"session_id": forgedSession})
	s.waitAgentIn(t, forgedSession, fxSubagent, project.AgentRunning)
	deadline := time.Now().Add(10 * time.Second)
	for slices.Contains(s.in.pipe.Sessions(), fxSession) {
		if time.Now().After(deadline) {
			t.Fatal("the real session never left memory")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := s.in.steer.holders.Len(); n != 2 {
		t.Errorf("steering records %d open sessions, want 2", n)
	}

	code, body := s.api(t, http.MethodPost, "/v1/agents/"+fxSubagent+"/notes", `{"text":"Rotate the staging credentials."}`, true)
	if code != http.StatusConflict || body["error"] != errAmbiguous {
		t.Fatalf("POST for the sub-agent after the restart and the flood = %d %v, want 409 %s", code, body, errAmbiguous)
	}
	if n := s.in.steer.q.Len(); n != 0 {
		t.Fatalf("queue holds %d notes, want 0", n)
	}
	if body := s.hook(t, "pre-tool-use-bash-subagent.json", map[string]any{"session_id": forgedSession}); body != "{}" {
		t.Errorf("forged sub-agent PreToolUse = %q, want {}", body)
	}
	for _, b := range s.bodies {
		if strings.Contains(b, "Rotate the staging credentials.") {
			t.Errorf("a refused note reached a hook: %s", b)
		}
	}
	if ev := steerEvents(t, s.logs(t)[forgedSession]); len(ev) != 0 {
		t.Errorf("forged session steer events: %v", ev)
	}
}

// FR-69 and the steer.MaxTrackedAgents bound (stage 5 follow-up): the
// recovered projection tells the queue which stop-blocked agents have
// ended, so their restored flags rank for eviction like those of agents
// this queue saw end and never pin the bound. A live, stop-blocked agent
// is still never evicted.
func TestRecoveredEndedAgentEvictable_FR69(t *testing.T) {
	s := newSteerT(t, true, steer.Direct)
	const sid = "restored-session-0001"
	blockNote := func() []project.Note {
		return []project.Note{{ID: event.NewID(), Status: project.NoteDelivered, Via: steer.ViaAgentStop}}
	}
	st := project.New()
	st.Session.Harness = claudecode.Harness
	st.Agents["done-agent"] = &project.Agent{ID: "done-agent", Status: project.AgentDone, Notes: blockNote()}
	st.Agents["live-agent"] = &project.Agent{ID: "live-agent", Status: project.AgentRunning, Notes: blockNote()}
	s.in.steer.recovered(sid, st)

	q := s.in.steer.q
	push := func(agent string) error {
		_, err := q.Push(steer.Note{SessionID: sid, AgentID: agent, Harness: claudecode.Harness, Text: "x"}, nil)
		return err
	}
	// Fill the bound with live agents whose stop block is used.
	for i := 0; i < steer.MaxTrackedAgents-2; i++ {
		id := fmt.Sprintf("blocked-%d", i)
		if err := push(id); err != nil {
			t.Fatalf("push %s: %v", id, err)
		}
		if _, block, _ := q.Stop(sid, id); !block {
			t.Fatalf("%s not blocked", id)
		}
	}
	if err := push("new-agent"); err != nil {
		t.Fatalf("push at the bound = %v, want the ended agent's restored entry evicted", err)
	}
	if err := push("another-agent"); !errors.Is(err, steer.ErrFull) {
		t.Errorf("second push at the bound = %v, want ErrFull (the live, stop-blocked agent stays)", err)
	}
	// The live agent kept its flag: its next stop is not blocked again.
	if err := push("live-agent"); err != nil {
		t.Fatalf("push for the live agent: %v", err)
	}
	if _, block, _ := q.Stop(sid, "live-agent"); block {
		t.Error("the live agent was blocked a second time")
	}
}
