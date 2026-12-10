package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// TestHookLoadAdopt_NFR01 is show-agent-models task 7.2 (NFR-01, NFR-05,
// FR-11, FR-30, FR-50; design D1, D2, D3): the load of
// TestHookLoadMeter_NFR01 for a server that never saw SessionStart, as when
// the plugin is installed mid-session. No SessionStart is in the mix, and
// every agent posts a recorded UserPromptSubmit, Stop, or task-notification
// UserPromptSubmit after every three other hooks, so the orchestrator's tail
// in each session can only be adopted from the transcript_path the adapter
// puts on its user_prompt, turn_end, and task_notification notes, and it is
// adopted again after each SessionEnd releases it. The orchestrator's
// transcripts are the recorded main.jsonl, growing every 100 ms with its own
// turns, whose model switches between Opus and Sonnet every second, and with
// a sidechain Haiku record it must ignore. The bounds of TestHookLoad_NFR01
// hold, every hook answers 200 {}, every session's orchestrator is metered,
// and every reading names its agent's model: Opus or Sonnet for the
// orchestrator (never the sidechain's Haiku), Opus for the sub-agents, none
// on an unavailable reading. The spec length:
//
//	go test -count=1 -v -run 'TestHookLoadAdopt_NFR01$' ./internal/api -args -hook-load=60s
func TestHookLoadAdopt_NFR01(t *testing.T) { runHookLoad(t, loadMode{meter: true, adopt: true}) }

// adoptBodies are the recorded hooks whose notes name the orchestrator's
// transcript (show-agent-models D3), in the order adoptMix posts them.
var adoptBodies = []string{"user-prompt-submit.json", "stop.json", "user-prompt-submit-task-notification.json"}

// adoptMix turns each agent's load bodies into the adopt run's: every
// SessionStart is dropped, and one of adoptBodies, in turn and keyed to the
// agent's session, follows every three remaining bodies.
func adoptMix(t *testing.T, bodies [][][]byte) [][][]byte {
	t.Helper()
	var notes []map[string]any
	for _, name := range adoptBodies {
		var m map[string]any
		if err := json.Unmarshal(fixture(t, name), &m); err != nil {
			t.Fatal(err)
		}
		if _, ok := m["agent_id"]; ok {
			t.Fatalf("%s names an agent: the adopt mix needs the orchestrator's hooks", name)
		}
		if _, ok := m["transcript_path"].(string); !ok {
			t.Fatalf("%s has no transcript_path", name)
		}
		notes = append(notes, m)
	}
	out := make([][][]byte, len(bodies))
	for a, list := range bodies {
		session := ""
		kept, n := 0, 0
		for _, b := range list {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			session, _ = m["session_id"].(string)
			if m["hook_event_name"] == "SessionStart" {
				continue
			}
			out[a] = append(out[a], b)
			if kept++; kept%3 != 0 {
				continue
			}
			c := map[string]any{}
			for k, v := range notes[n%len(notes)] {
				c[k] = v
			}
			c["session_id"] = session
			n++
			nb, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			out[a] = append(out[a], nb)
		}
		if session == "" || n == 0 {
			t.Fatalf("agent %d: session %q, %d adopting hooks", a, session, n)
		}
	}
	return out
}

// Models the adopt run's transcripts name (show-agent-models D1).
const (
	loadOpus   = "claude-opus-4-5-20251101"
	loadSonnet = "claude-sonnet-4-5-20250929"
	loadHaiku  = "claude-haiku-4-5-20251001"
)

// growAdoptTranscripts replaces each orchestrator transcript in files (the
// ones not under subagents/) with the recorded main.jsonl, then every 100 ms
// appends to it one of the orchestrator's own turns, whose model is Opus
// and Sonnet in alternate seconds, and one sidechain Haiku turn with a
// larger context, which the orchestrator's meter must ignore; every
// sub-agent transcript gets one sidechain Opus turn, as growTranscripts
// writes. The returned stop is idempotent.
func growAdoptTranscripts(t *testing.T, files []string) (stop func()) {
	t.Helper()
	var mains, subs []string
	for _, p := range files {
		if strings.Contains(p, string(filepath.Separator)+"subagents"+string(filepath.Separator)) {
			subs = append(subs, p)
			continue
		}
		copyFixture(t, "main.jsonl", p)
		mains = append(mains, p)
	}
	if len(mains) == 0 || len(subs) == 0 {
		t.Fatalf("adopt run: %d orchestrator and %d sub-agent transcripts", len(mains), len(subs))
	}
	appendTo := func(paths []string, text string) {
		for _, p := range paths {
			f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o600)
			if err != nil {
				continue
			}
			_, _ = f.WriteString(text)
			_ = f.Close()
		}
	}
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for i := int64(0); ; i++ {
			select {
			case <-quit:
				return
			case <-tick.C:
			}
			n := 80_000 + 10*i
			model := loadOpus
			if (i/10)%2 == 1 {
				model = loadSonnet
			}
			appendTo(mains, fmt.Sprintf(`{"type":"assistant","isSidechain":false,"message":{"id":"msg_main_%d","model":%q,`+
				`"usage":{"input_tokens":%d,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n", i, model, n)+
				fmt.Sprintf(`{"type":"assistant","isSidechain":true,"message":{"id":"msg_side_%d","model":%q,`+
					`"usage":{"input_tokens":%d,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n", i, loadHaiku, n+100_000))
			appendTo(subs, fmt.Sprintf(`{"type":"assistant","isSidechain":true,"message":{"id":"msg_load_%d","model":%q,`+
				`"usage":{"input_tokens":%d,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n", n, loadOpus, n))
		}
	}()
	return sync.OnceFunc(func() { close(quit); <-done })
}

// checkLoadReadingModels checks the agent.model of the meter's readings in
// a load run (show-agent-models D1, D3; FR-30, FR-50). models counts the
// readings with numbers by "<who> <agent.model>". Every sub-agent
// transcript holds only Opus turns (the recorded subagent.jsonl, whose
// <synthetic> zero-usage record never names the model, and the growth), so
// every sub-agent reading names Opus. In the meter run the orchestrator's
// transcripts hold only sidechain records, which its meter ignores, so it
// has no reading at all. In the adopt run no session.start was logged, so
// each orchestrator tail was adopted from a note, every load session's
// orchestrator has a reading, and each names Opus or Sonnet, never the
// sidechain Haiku; a run of at least 10 s must show both.
func checkLoadReadingModels(t *testing.T, mode loadMode, models, mainReadings map[string]int, sessionStarts uint64) {
	t.Helper()
	t.Logf("readings with numbers by agent and model: %v; orchestrator readings per session: %v; session.start logged: %d",
		models, mainReadings, sessionStarts)
	for k, n := range models {
		who, model, _ := strings.Cut(k, " ")
		ok := model == loadOpus
		if who == event.MainAgentID {
			ok = mode.adopt && (model == loadOpus || model == loadSonnet)
		}
		if !ok {
			t.Errorf("FR-30: %d readings for %s name model %q", n, who, model)
		}
	}
	if !mode.adopt {
		return
	}
	if sessionStarts != 0 {
		t.Errorf("adopt run: %d session.start logged, want none (the mix has no SessionStart)", sessionStarts)
	}
	for s := 0; s < 4; s++ { // loadBodiesWith spreads the agents over load-0..load-3
		if id := fmt.Sprintf("load-%d", s); mainReadings[id] == 0 {
			t.Errorf("FR-50, D3: session %s: no reading for the orchestrator, so no tail was adopted from its notes", id)
		}
	}
	opus, sonnet := models[event.MainAgentID+" "+loadOpus], models[event.MainAgentID+" "+loadSonnet]
	if *hookLoad >= 10*time.Second && (opus == 0 || sonnet == 0) {
		t.Errorf("FR-30, D2: orchestrator readings name Opus %d and Sonnet %d times over %s, want both (the model switches every second)",
			opus, sonnet, *hookLoad)
	}
}

// TestAdoptMixShape keeps the adopt run honest (show-agent-models task 7.2):
// no SessionStart is left in any agent's bodies, every one of adoptBodies
// is posted early enough for a 3 s run (30 posts per agent), keyed to the
// agent's own session and naming no agent.
func TestAdoptMixShape(t *testing.T) {
	const agents, reach = 20, 30
	bodies := adoptMix(t, loadBodiesWith(t, agents, false))
	want := map[string]bool{}
	for _, name := range adoptBodies {
		var m map[string]any
		if err := json.Unmarshal(fixture(t, name), &m); err != nil {
			t.Fatal(err)
		}
		want[m["hook_event_name"].(string)+" "+fmt.Sprint(strings.Contains(fmt.Sprint(m["prompt"]), "<task-notification>"))] = true
	}
	for a, list := range bodies {
		seen := map[string]bool{}
		for i, b := range list {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			ev, _ := m["hook_event_name"].(string)
			if ev == "SessionStart" {
				t.Errorf("agent %d: a SessionStart is in the adopt mix", a)
			}
			if s := fmt.Sprintf("load-%d", a%4); m["session_id"] != s {
				t.Errorf("agent %d body %d: session %v, want %s", a, i, m["session_id"], s)
			}
			key := ev + " " + fmt.Sprint(strings.Contains(fmt.Sprint(m["prompt"]), "<task-notification>"))
			if want[key] && i < reach {
				if _, named := m["agent_id"]; named {
					t.Errorf("agent %d: adopting hook %s names an agent", a, ev)
				}
				seen[key] = true
			}
		}
		for k := range want {
			if !seen[k] {
				t.Errorf("agent %d: no %s in its first %d bodies", a, k, reach)
			}
		}
	}
}
