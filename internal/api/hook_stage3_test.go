package api

// Stage 3 cases for change add-hook-ingest (specwave-qa-engineer): spec
// scenarios whose THEN was only partly checked through the real handler.
// Each test names the scenario and the TRD ids it checks.

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/store"
)

// Session and agent ids of the 2.1.332 fixtures used below.
const (
	sidMain    = "00000000-0000-4000-8000-000000000001" // session-start, *-bash-subagent, subagent-*
	sidPermReq = "00000000-0000-4000-8000-000000000006" // permission-request.json
	agentSpike = "a66ac15846127ede3"
)

// notesOf returns the payloads of the notes of type typ in evs.
func notesOf(t *testing.T, evs []event.Event, typ string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, e := range evs {
		if e.Kind != event.KindNote {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(e.Payload, &m); err != nil {
			t.Fatal(err)
		}
		if m["type"] == typ {
			out = append(out, m)
		}
	}
	return out
}

// waitState polls the pipeline snapshot of sid until cond holds.
func waitState(t *testing.T, p *pipeline.Pipeline, sid, what string, cond func(project.State) bool) project.State {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		s, ok := p.State(context.Background(), sid)
		if ok && cond(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s (live %v, state %+v)", what, ok, s.Session)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// Spec "Queue full" through the real handler (NFR-05, FR-12, SEC-07): with
// the queue at capacity a PostToolUse answers 200 {} at once and a
// PermissionRequest an empty body (no decision, so the terminal prompt
// appears; ARCHITECTURE §8 full-queue row), each dropped post adds exactly one
// to the drop counter, and queue_full notes with dropped and dropped_total
// account for every drop, in the dropped event's own session.
func TestHookQueueFullHeldEventStaysEmpty_NFR05_SEC07(t *testing.T) {
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var once sync.Once // shared by every session: all of them stall
	it := newIngestT(t, func(o *IngestOptions) {
		o.queueSize, o.sessionQueue = 1, 1
		o.Enrichers = []func(string) pipeline.Enricher{func(string) pipeline.Enricher {
			return pipeline.EnricherFunc(func(e event.Event) []event.Event {
				once.Do(func() { <-release })
				return []event.Event{e}
			})
		}}
	})
	stats := func() pipeline.Stats { return it.in.Pipeline().Stats() }

	// Post one fixture until a post of it is dropped; every answer, accepted
	// or dropped, must be the event's default answer at once.
	untilDropped := func(name, want string) {
		t.Helper()
		body := fixture(t, name)
		deadline := time.Now().Add(10 * time.Second)
		for {
			before := stats().Dropped
			start := time.Now()
			rec := it.post("/v1/hooks/claude-code", body, nil)
			took := time.Since(start)
			assertHookBody(t, rec, want)
			if took > 500*time.Millisecond {
				t.Errorf("NFR-05: %s waited %s on a full queue", name, took)
			}
			switch delta := stats().Dropped - before; delta {
			case 0:
			case 1:
				if want == "" && rec.Header().Get("Content-Type") != "" {
					t.Errorf("empty answer carries Content-Type %q", rec.Header().Get("Content-Type"))
				}
				return
			default:
				t.Fatalf("one %s post added %d drops, want 1", name, delta)
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s post was dropped: the queue never filled (%+v)", name, stats())
			}
			time.Sleep(time.Millisecond)
		}
	}
	untilDropped("post-tool-use-bash-subagent.json", "{}")
	untilDropped("permission-request.json", "")

	unblock()
	logs := it.logs(t)
	final := stats()
	var sum, maxTotal float64
	for sid, evs := range logs {
		for _, e := range evs {
			if e.Kind == event.KindNote {
				if err := e.Validate(); err != nil {
					t.Errorf("%s: %v", sid, err)
				}
			}
		}
		perSession := 0.0
		for _, n := range notesOf(t, evs, pipeline.NoteQueueFull) {
			d, _ := n["dropped"].(float64)
			total, _ := n["dropped_total"].(float64)
			if d < 1 || total < d {
				t.Errorf("%s: queue_full note %v", sid, n)
			}
			perSession += d
			sum += d
			maxTotal = max(maxTotal, total)
		}
		if sid == sidPermReq && perSession != 1 {
			t.Errorf("PermissionRequest session: queue_full notes count %v drops, want 1", perSession)
		}
	}
	if final.Dropped < 2 || sum != float64(final.Dropped) || maxTotal != float64(final.Dropped) {
		t.Errorf("queue_full notes: sum(dropped) %v, max(dropped_total) %v, want both = Stats.Dropped %d", sum, maxTotal, final.Dropped)
	}
}

// Spec "First event is a tool call" through the real handler (ARCHITECTURE §6
// cold start): a session whose first hook is a PreToolUse exists in the
// projection with that agent running, and nothing else was assumed.
func TestHookColdStartToolCall(t *testing.T) {
	it := newIngestT(t, nil)
	assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "pre-tool-use-bash-subagent.json"), nil), "{}")
	s := waitState(t, it.in.Pipeline(), sidMain, "the tool call in the projection", func(s project.State) bool { return s.Cursor != "" })
	ag := s.Agents[agentSpike]
	if s.Session.ID != sidMain || ag == nil || ag.Status != project.AgentRunning {
		t.Fatalf("session %q, agent %+v: want the session with %s running", s.Session.ID, ag, agentSpike)
	}
	evs := it.logs(t)[sidMain]
	if len(evs) != 1 || evs[0].Kind != event.KindToolPre || evs[0].ID != s.Cursor {
		t.Errorf("log %v, want the one tool.pre the projection holds", evs)
	}
}

// Spec "Restart mid-session" through the real handler (ARCHITECTURE §6
// "Recovery at start", FR-11, NFR-06): after the ingest and store are closed
// and reopened over the same store.dir, a session's next hook (no Warm)
// finds the agents of its earlier hooks in the projection, and the new
// event is applied after them with a larger id.
func TestHookRestartMidSession(t *testing.T) {
	dir := t.TempDir()
	start := func() *ingestT {
		t.Helper()
		st, err := store.Open(store.Options{Dir: dir, Keep: true})
		if err != nil {
			t.Fatal(err)
		}
		in, err := NewIngest(IngestOptions{Config: config.Default(), HashKey: testKey, Store: st})
		if err != nil {
			t.Fatal(err)
		}
		it := &ingestT{in: in, st: st, dir: dir, h: NewHandler(Options{Port: testPort, Ingest: in})}
		t.Cleanup(func() { it.close(t) })
		return it
	}

	first := start()
	for _, name := range []string{"session-start.json", "subagent-start.json"} {
		assertHookBody(t, first.post("/v1/hooks/claude-code", fixture(t, name), nil), "{}")
	}
	before := first.logs(t)[sidMain] // closes the first ingest and its store
	if len(before) != 2 {
		t.Fatalf("first run logged %d events, want 2", len(before))
	}

	second := start()
	assertHookBody(t, second.post("/v1/hooks/claude-code", fixture(t, "subagent-stop.json"), nil), "{}")
	s := waitState(t, second.in.Pipeline(), sidMain, "the stop after recovery", func(s project.State) bool {
		return s.Cursor > before[len(before)-1].ID
	})
	ag := s.Agents[agentSpike]
	if ag == nil || ag.Runs != 1 || ag.Status != project.AgentDone {
		t.Errorf("agent %+v: want the recovered spawn (runs 1) stopped by the new hook (done)", ag)
	}
	if s.Agents[event.MainAgentID] == nil || s.Session.ID != sidMain {
		t.Errorf("recovered session %q lacks the orchestrator from session.start: %v", s.Session.ID, s.Agents)
	}
	after := second.logs(t)[sidMain]
	if len(after) != 3 || after[0].ID != before[0].ID || after[2].ID != s.Cursor || after[2].Kind != event.KindAgentStop {
		t.Errorf("log after restart %v, want the 2 recovered events then the agent.stop", after)
	}
}
