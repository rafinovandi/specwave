package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
	"github.com/santekno/specwave/internal/store"
)

// restartSteerT starts a steering server over the store in dir, as serve
// does after a restart: a new Ingest, so a new, empty steering queue.
func restartSteerT(t *testing.T, dir string) *steerT {
	t.Helper()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	opts := IngestOptions{Config: config.Default(), HashKey: testKey, Store: st}
	opts.Config.Interaction.Steer = true
	opts.Config.Store.CaptureContent = true
	in, err := NewIngest(opts)
	if err != nil {
		t.Fatal(err)
	}
	it := &ingestT{in: in, st: st, dir: dir, h: NewHandler(Options{Port: testPort, Ingest: in})}
	t.Cleanup(func() { it.close(t) })
	return &steerT{ingestT: it, h: NewHandler(Options{Port: testPort, Token: goodToken, Ingest: in})}
}

// waitNote waits until the projection shows the agent's note with status.
func (s *steerT) waitNote(t *testing.T, agent, noteID, status string) project.Note {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		st, ok := s.in.pipe.State(context.Background(), fxSession)
		if ok && st.Agents[agent] != nil {
			for _, n := range st.Agents[agent].Notes {
				if n.ID == noteID && n.Status == status {
					return n
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("note %s of %s never became %s", noteID, agent, status)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// steerLines renders a steer.* event as "kind note_id via".
func steerLines(t *testing.T, evs []event.Event) []string {
	t.Helper()
	var out []string
	for _, e := range steerEvents(t, evs) {
		out = append(out, e["kind"]+" "+e["note_id"]+" "+e["via"])
	}
	return out
}

// Stage 3 defect, spec "Undelivered notes expire" › "Agent finished first"
// (FR-6A, ARCHITECTURE §15): a note queued before a server restart can no
// longer be delivered (design "Data stores": the queue is rebuilt only
// from live API calls), so the reopened session records it as
// steer.expired, without via, before the agent ends. The projection then
// never shows a queued note beside a done agent.
func TestRestartExpiresQueuedNotes(t *testing.T) {
	for _, first := range []string{"pre-tool-use-bash-subagent.json", "subagent-stop.json"} {
		t.Run(strings.TrimSuffix(first, ".json"), func(t *testing.T) {
			s1 := newSteerT(t, true, steer.Direct)
			s1.start(t)
			n1 := s1.mustPost(t, fxSubagent, "Use the scratch database.")
			s1.close(t)

			s2 := restartSteerT(t, s1.dir)
			if body := s2.hook(t, first, nil); body != "{}" {
				t.Fatalf("%s after the restart = %q, want {}", first, body)
			}
			n := s2.waitNote(t, fxSubagent, n1, project.NoteExpired)
			if n.Via != "" || !n.DeliveredAt.IsZero() {
				t.Errorf("expired note = %+v, want no via and no delivery time", n)
			}
			if code, out := s2.api(t, http.MethodDelete, "/v1/agents/"+fxSubagent+"/notes/"+n1, "", true); code != http.StatusConflict || out["error"] != errNotQueued {
				t.Errorf("DELETE expired note = %d %v, want 409 not_queued", code, out)
			}
			if body := s2.hook(t, "subagent-stop.json", nil); body != "{}" {
				t.Fatalf("SubagentStop = %q, want {}", body)
			}
			s2.waitAgent(t, fxSubagent, project.AgentDone)
			if s2.in.steer.q.Len() != 0 {
				t.Error("a note from before the restart was queued again")
			}
			got := steerLines(t, s2.logs(t)[fxSession])
			want := []string{"steer.queued " + n1 + " ", "steer.expired " + n1 + " "}
			if strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("steer events\n got %v\nwant %v", got, want)
			}
			for _, b := range s2.bodies {
				if strings.Contains(b, "scratch database") {
					t.Errorf("a note from before the restart was delivered: %q", b)
				}
			}
		})
	}
}

// Stage 3 defect, spec "One block at SubagentStop" › "Second stop is never
// blocked" (FR-69): an agent blocked at a stop before a restart is not
// blocked again at its next stop when a note is queued after the restart;
// the note expires with via agent.stop instead.
func TestRestartKeepsStopBlockedOnce(t *testing.T) {
	s1 := newSteerT(t, true, steer.Direct)
	s1.start(t)
	n1 := s1.mustPost(t, fxSubagent, "Before you finish, update the README.")
	var v map[string]string
	if body := s1.hook(t, "subagent-stop.json", nil); json.Unmarshal([]byte(body), &v) != nil || v["decision"] != "block" {
		t.Fatalf("first stop = %q, want a block", body)
	}
	s1.waitNote(t, fxSubagent, n1, project.NoteDelivered)
	s1.close(t)

	s2 := restartSteerT(t, s1.dir)
	if body := s2.hook(t, "pre-tool-use-bash-subagent.json", nil); body != "{}" {
		t.Fatalf("PreToolUse after the restart = %q", body)
	}
	s2.waitAgent(t, fxSubagent, project.AgentRunning)
	n2 := s2.mustPost(t, fxSubagent, "Second note after the restart.")
	if body := s2.hook(t, "subagent-stop.json", map[string]any{"stop_hook_active": true}); body != "{}" {
		t.Fatalf("stop after the restart = %q, want {} (blocked once already)", body)
	}
	s2.waitAgent(t, fxSubagent, project.AgentDone)
	got := steerLines(t, s2.logs(t)[fxSession])
	want := []string{
		"steer.queued " + n1 + " ", "steer.delivered " + n1 + " agent.stop",
		"steer.queued " + n2 + " ", "steer.expired " + n2 + " agent.stop",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("steer events\n got %v\nwant %v", got, want)
	}
}

// FR-68, SEC-11: a session reopened with nothing to reconcile (steering
// never used) logs no steer.* event, and a note queued after the restart is
// delivered as usual: the reconciliation never touches notes of this
// server.
func TestRestartWithoutNotes(t *testing.T) {
	s1 := newSteerT(t, true, steer.Direct)
	s1.start(t)
	s1.close(t)

	s2 := restartSteerT(t, s1.dir)
	s2.hook(t, "pre-tool-use-bash-subagent.json", nil)
	s2.waitAgent(t, fxSubagent, project.AgentRunning)
	n := s2.mustPost(t, fxSubagent, "Fresh note.")
	if got := contextOf(t, s2.hook(t, "post-tool-use-bash-subagent.json", nil), "PostToolUse"); !strings.HasSuffix(got, "\nFresh note.") {
		t.Fatalf("delivered %q", got)
	}
	got := steerLines(t, s2.logs(t)[fxSession])
	want := []string{"steer.queued " + n + " ", "steer.delivered " + n + " tool.post"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("steer events\n got %v\nwant %v", got, want)
	}
}
