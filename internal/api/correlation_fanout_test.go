package api_test

// Correlation fan-out fixtures (add-parent-correlation, FR-31, FR-32, FR-40,
// FR-41, R2). Recorded Claude Code 2.1.332 hook payloads
// (testdata/hooks/claude-code/2.1.332) are re-addressed into multi-agent
// sessions, normalized by the real claudecode adapter, and enriched by the
// correlator, the way the ingest pipeline runs them. The output is the
// golden log testdata/sessions/<name>.events.jsonl (its .state.json is the
// projector's, internal/project) plus testdata/correlate/<name>.tree.json,
// the true tree the correlator must reconstruct. This lives in internal/api
// because only the composition root may import the adapter (ARCHITECTURE §4).
//
// Regenerate: go test ./internal/api -run TestCorrelationFanOut -update-correlation
// then: go test ./internal/project -run TestGoldenSessions -update

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/enrich/correlate"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
)

var updateCorrelation = flag.Bool("update-correlation", false,
	"rewrite the correlation fan-out logs in testdata/sessions and trees in testdata/correlate")

const (
	fixtureVersion = "2.1.332"
	fixtureRoot    = "../../testdata"
	transcriptDir  = "/workspace/.claude/projects/-workspace-project/"
)

// sim plays one session of hook payloads through adapter and correlator.
type sim struct {
	t       *testing.T
	session string
	now     time.Time
	gen     *event.Generator
	ad      *claudecode.Adapter
	cor     *correlate.Correlator
	log     []event.Event
	calls   map[string]simCall
	truth   map[string]string // agent → true parent
	linked  int               // spawns whose parent was right at agent.spawn
	paired  int               // spawns briefed at agent.spawn with their own call's prompt
	spawns  int
}

type simCall struct {
	parent, parentType, childType, prompt, desc string
	background                                  bool
}

type zeroEntropy struct{}

func (zeroEntropy) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func newSim(t *testing.T, n int, capture bool) *sim {
	s := &sim{
		t:       t,
		session: fmt.Sprintf("00000000-0000-4000-8000-0000000000%02x", 0xc0+n),
		now:     time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Hour),
		calls:   map[string]simCall{},
		truth:   map[string]string{},
	}
	s.gen = event.NewGenerator(func() time.Time { return s.now }, zeroEntropy{})
	s.ad = claudecode.New(claudecode.Options{
		CaptureContent: capture,
		HashKey:        []byte("correlation-fixture-hash-key-32b!"),
		NewID:          s.gen.New,
	})
	s.cor = correlate.New(correlate.Options{NewID: s.gen.New})
	return s
}

// template reads one recorded payload as a generic object.
func (s *sim) template(name string) map[string]any {
	s.t.Helper()
	raw, err := os.ReadFile(filepath.Join(fixtureRoot, "hooks", "claude-code", fixtureVersion, name+".json"))
	if err != nil {
		s.t.Fatal(err)
	}
	var m map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&m); err != nil {
		s.t.Fatalf("%s: %v", name, err)
	}
	return m
}

// hook sends one payload built from a recorded template, 100 ms after the
// previous one, and returns the enriched events.
func (s *sim) hook(name string, set func(m map[string]any)) []event.Event {
	s.t.Helper()
	m := s.template(name)
	m["session_id"] = s.session
	m["transcript_path"] = transcriptDir + s.session + ".jsonl"
	if set != nil {
		set(m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		s.t.Fatal(err)
	}
	s.now = s.now.Add(100 * time.Millisecond)
	evs, err := s.ad.Normalize(raw, adapter.Meta{Now: s.now, HarnessVersion: fixtureVersion})
	if err != nil {
		s.t.Fatal(err)
	}
	var out []event.Event
	for _, e := range evs {
		if e.Kind == event.KindNote && strings.Contains(string(e.Payload), `"invalid_`) {
			s.t.Fatalf("%s: adapter rejected the payload: %s", name, e.Payload)
		}
		out = append(out, s.cor.Enrich(e)...)
	}
	s.log = append(s.log, out...)
	return out
}

func (s *sim) wait(d time.Duration) { s.now = s.now.Add(d) }

func as(m map[string]any, agent, typ string) {
	if agent != "" && agent != event.MainAgentID {
		m["agent_id"], m["agent_type"] = agent, typ
	} else {
		delete(m, "agent_id")
		delete(m, "agent_type")
	}
}

func (s *sim) start() {
	s.hook("session-start", nil)
}

func (s *sim) end() {
	s.hook("session-end", nil)
}

// spawnCall is the PreToolUse of an Agent call by parent.
func (s *sim) spawnCall(parent, parentType, call, childType, prompt string, background bool) {
	c := simCall{parent: parent, parentType: parentType, childType: childType, prompt: prompt,
		desc: "Run " + call, background: background}
	s.calls[call] = c
	s.hook("pre-tool-use-agent", func(m map[string]any) {
		as(m, parent, parentType)
		m["tool_use_id"] = call
		m["tool_input"] = c.input()
	})
}

func (c simCall) input() map[string]any {
	in := map[string]any{"description": c.desc, "prompt": c.prompt, "run_in_background": c.background}
	if c.childType != "" {
		in["subagent_type"] = c.childType
	}
	return in
}

// started is the SubagentStart of agent, which the harness started for call
// ("" for an agent no spawn call started, attached to main).
func (s *sim) started(call, agent, typ string) {
	parent := event.MainAgentID
	if call != "" {
		parent = s.calls[call].parent
	}
	s.truth[agent] = parent
	out := s.hook("subagent-start", func(m map[string]any) { as(m, agent, typ) })
	s.spawns++
	if out[0].Kind != event.KindAgentSpawn {
		s.t.Fatalf("SubagentStart gave %s", out[0].Kind)
	}
	if out[0].Agent.ParentID == parent {
		s.linked++
	}
	for _, d := range out[1:] {
		var p struct {
			CallID string `json:"call_id"`
		}
		if json.Unmarshal(d.Payload, &p) == nil && p.CallID == call && call != "" {
			s.paired++
		}
	}
}

// bash is one Bash call (PreToolUse then PostToolUse) by agent.
func (s *sim) bash(agent, typ, call, cmd string) {
	s.hook("pre-tool-use-bash-subagent", func(m map[string]any) {
		as(m, agent, typ)
		m["tool_use_id"] = call
		m["tool_input"] = map[string]any{"command": cmd, "description": "Run " + cmd}
	})
	s.hook("post-tool-use-bash-subagent", func(m map[string]any) {
		as(m, agent, typ)
		m["tool_use_id"] = call
		m["tool_input"] = map[string]any{"command": cmd, "description": "Run " + cmd}
		m["tool_response"] = map[string]any{"stdout": strings.TrimPrefix(cmd, "echo "), "stderr": "",
			"interrupted": false, "isImage": false, "noOutputExpected": false}
	})
}

func (s *sim) stopped(agent, typ, text string) {
	s.hook("subagent-stop", func(m map[string]any) {
		as(m, agent, typ)
		m["agent_transcript_path"] = transcriptDir + s.session + "/subagents/agent-" + agent + ".jsonl"
		m["last_assistant_message"] = text
	})
}

// result is the foreground Agent call's PostToolUse: the child's report.
func (s *sim) result(call, child, text string) {
	c := s.calls[call]
	s.hook("post-tool-use-agent", func(m map[string]any) {
		as(m, c.parent, c.parentType)
		m["tool_use_id"] = call
		m["tool_input"] = c.input()
		r := m["tool_response"].(map[string]any)
		r["prompt"], r["agentId"], r["agentType"] = c.prompt, child, c.childType
		r["content"] = []any{
			map[string]any{"type": "text", "text": "<tools-used-before-summary>Bash</tools-used-before-summary>\n"},
			map[string]any{"type": "text", "text": text},
		}
	})
}

// launched is a background Agent call's immediate PostToolUse.
func (s *sim) launched(call, child string) {
	c := s.calls[call]
	s.hook("post-tool-use-agent-background", func(m map[string]any) {
		as(m, c.parent, c.parentType)
		m["tool_use_id"] = call
		m["tool_input"] = c.input()
		r := m["tool_response"].(map[string]any)
		r["agentId"], r["description"], r["prompt"] = child, c.desc, c.prompt
		r["outputFile"] = "/tmp/claude/-workspace-project/" + s.session + "/tasks/" + child + ".output"
	})
}

// notified is the task-notification UserPromptSubmit with a background
// agent's result.
func (s *sim) notified(call, child, status, text string) {
	c := s.calls[call]
	s.hook("user-prompt-submit-task-notification", func(m map[string]any) {
		m["prompt"] = "<task-notification>\n<task-id>" + child + "</task-id>\n<tool-use-id>" + call +
			"</tool-use-id>\n<output-file>/tmp/claude/-workspace-project/" + s.session + "/tasks/" + child +
			".output</output-file>\n<status>" + status + "</status>\n<summary>Agent \"" + c.desc +
			"\" finished</summary>\n<result>" + text + "</result>\n</task-notification>"
	})
}

// failed is a PostToolUseFailure of an Agent call.
func (s *sim) failed(call, msg string) {
	c := s.calls[call]
	s.hook("post-tool-use-failure", func(m map[string]any) {
		as(m, c.parent, c.parentType)
		m["tool_name"] = "Agent"
		m["tool_use_id"] = call
		m["tool_input"] = c.input()
		m["error"] = msg
	})
}

// fanOut is the foreground fan-out shape: n calls from main, starts in the
// given order, each child running one Bash call, stops and results in
// reverse start order.
func fanOut(s *sim, types []string, startOrder []int, background map[int]bool) {
	s.start()
	for i, typ := range types {
		s.spawnCall("main", "", call(s, i), typ, fmt.Sprintf("Task %d: run `echo %s-%d` with Bash, then report.", i, typ, i), background[i])
	}
	for _, i := range startOrder {
		s.started(call(s, i), agent(s, i), types[i])
		if background[i] {
			s.launched(call(s, i), agent(s, i))
		}
	}
	for _, i := range startOrder {
		s.bash(agent(s, i), types[i], fmt.Sprintf("toolu_bash_%s_%02d", s.session[len(s.session)-2:], i), fmt.Sprintf("echo %s-%d", types[i], i))
	}
	for j := len(startOrder) - 1; j >= 0; j-- {
		i := startOrder[j]
		text := fmt.Sprintf("Agent %d ran `echo %s-%d`; it printed %s-%d.", i, types[i], i, types[i], i)
		s.stopped(agent(s, i), types[i], text)
		if background[i] {
			s.notified(call(s, i), agent(s, i), "completed", text)
		} else {
			s.result(call(s, i), agent(s, i), text)
		}
	}
	s.end()
}

func call(s *sim, i int) string  { return fmt.Sprintf("toolu_%s_%02d", s.session[len(s.session)-2:], i) }
func agent(s *sim, i int) string { return fmt.Sprintf("a%s%014x", s.session[len(s.session)-2:], i+1) }

// permutation returns a deterministic interleaving of 0..n-1.
func permutation(n, step int) []int {
	out := make([]int, 0, n)
	seen := map[int]bool{}
	for i := 0; len(out) < n; i += step {
		if k := i % n; !seen[k] {
			seen[k] = true
			out = append(out, k)
		} else {
			i++
		}
	}
	return out
}

type scenario struct {
	name    string
	capture bool
	run     func(s *sim)
	// linked is how many agents had the right parent at agent.spawn, before
	// any spawn call returned (the R2 measure). Every agent's final parent
	// must be right.
	linked int
}

var report80 = "The schema review found three tables, two indexes, and one missing foreign key on orders.customer_id, which the migration must add first."

func scenarios() []scenario {
	return []scenario{
		{name: "fanout-2", capture: true, linked: 2, run: func(s *sim) {
			fanOut(s, []string{"spike-a", "spike-b"}, []int{0, 1}, nil)
		}},
		{name: "fanout-6", capture: true, linked: 6, run: func(s *sim) {
			fanOut(s, []string{"spike-a", "spike-b", "spike-c", "spike-a", "spike-b", "spike-c"},
				[]int{3, 0, 5, 1, 4, 2}, nil)
		}},
		{name: "fanout-20", capture: false, linked: 20, run: func(s *sim) {
			types := make([]string, 20)
			bg := map[int]bool{}
			for i := range types {
				types[i] = fmt.Sprintf("role-%d", i%5)
				if i%4 == 3 {
					bg[i] = true
				}
			}
			fanOut(s, types, permutation(20, 7), bg)
		}},
		{name: "fanout-nested", capture: true, linked: 3, run: func(s *sim) {
			s.start()
			s.spawnCall("main", "", "toolu_n_lead", "lead", "Lead the change: split the work between a worker and a reviewer.", true)
			s.started("toolu_n_lead", "an00000000000000a", "lead")
			s.launched("toolu_n_lead", "an00000000000000a")
			// main and the lead each ask for a worker; main's call is older,
			// so type order gives the lead's worker to main until the
			// results link them explicitly.
			s.spawnCall("main", "", "toolu_n_side", "worker", "Side task: tidy the changelog.", true)
			s.spawnCall("an00000000000000a", "lead", "toolu_n_work", "worker", "Implement the handler.", false)
			s.spawnCall("an00000000000000a", "lead", "toolu_n_rev", "reviewer", "Review the handler.", false)
			s.started("toolu_n_work", "an00000000000000b", "worker")
			s.started("toolu_n_side", "an00000000000000e", "worker")
			s.launched("toolu_n_side", "an00000000000000e")
			s.started("toolu_n_rev", "an00000000000000c", "reviewer")
			s.spawnCall("an00000000000000b", "worker", "toolu_n_help", "helper", "Look up the error codes.", false)
			s.started("toolu_n_help", "an00000000000000d", "helper")
			s.bash("an00000000000000d", "helper", "toolu_n_b1", "echo codes")
			s.stopped("an00000000000000d", "helper", "Codes: E1, E2.")
			s.result("toolu_n_help", "an00000000000000d", "Codes: E1, E2.")
			s.stopped("an00000000000000b", "worker", "Handler done.")
			s.result("toolu_n_work", "an00000000000000b", "Handler done.")
			s.stopped("an00000000000000c", "reviewer", "Looks good.")
			s.result("toolu_n_rev", "an00000000000000c", "Looks good.")
			s.stopped("an00000000000000e", "worker", "Changelog tidied.")
			s.notified("toolu_n_side", "an00000000000000e", "completed", "Changelog tidied.")
			s.stopped("an00000000000000a", "lead", "Change implemented and reviewed.")
			s.notified("toolu_n_lead", "an00000000000000a", "completed", "Change implemented and reviewed.")
			s.end()
		}},
		{name: "fanout-interleaved", capture: true, linked: 4, run: func(s *sim) {
			s.start()
			s.spawnCall("main", "", "toolu_i_1", "spike-a", "First spike-a task.", false)
			s.spawnCall("main", "", "toolu_i_2", "spike-a", "Second spike-a task.", false)
			s.spawnCall("main", "", "toolu_i_3", "spike-b", "The spike-b task.", false)
			s.spawnCall("main", "", "toolu_i_4", "spike-b", "A background spike-b task.", true)
			// The background call returns before its agent starts.
			s.launched("toolu_i_4", "ai00000000000004")
			s.started("toolu_i_2", "ai00000000000002", "spike-a")
			s.bash("ai00000000000002", "spike-a", "toolu_i_b2", "echo two")
			s.started("toolu_i_3", "ai00000000000003", "spike-b")
			s.started("toolu_i_4", "ai00000000000004", "spike-b")
			s.bash("ai00000000000003", "spike-b", "toolu_i_b3", "echo three")
			s.started("toolu_i_1", "ai00000000000001", "spike-a")
			s.bash("ai00000000000001", "spike-a", "toolu_i_b1", "echo one")
			s.stopped("ai00000000000002", "spike-a", "two")
			s.stopped("ai00000000000003", "spike-b", "three")
			s.stopped("ai00000000000001", "spike-a", "one")
			s.result("toolu_i_1", "ai00000000000001", "one")
			s.result("toolu_i_2", "ai00000000000002", "two")
			s.result("toolu_i_3", "ai00000000000003", "three")
			s.stopped("ai00000000000004", "spike-b", "four")
			s.notified("toolu_i_4", "ai00000000000004", "completed", "four")
			s.end()
		}},
		{name: "correlate-messages", capture: true, linked: 7, run: func(s *sim) {
			s.start()
			// Relay: main passes the analyst's report on to a writer.
			s.spawnCall("main", "", "toolu_m_an", "analyst", "Review the schema and report what is missing.", false)
			s.started("toolu_m_an", "am0000000000000a", "analyst")
			s.stopped("am0000000000000a", "analyst", report80)
			s.result("toolu_m_an", "am0000000000000a", report80)
			s.wait(5 * time.Second)
			s.spawnCall("main", "", "toolu_m_wr", "writer", "Write the migration. The analyst said: "+report80, false)
			s.started("toolu_m_wr", "am0000000000000b", "writer")
			s.stopped("am0000000000000b", "writer", "Migration written.")
			s.result("toolu_m_wr", "am0000000000000b", "Migration written.")
			// Three sequential reviewer runs: brief, follow-up, follow-up.
			for i, id := range []string{"am00000000000r01", "am00000000000r02", "am00000000000r03"} {
				c := fmt.Sprintf("toolu_m_r%d", i)
				s.spawnCall("main", "", c, "reviewer", fmt.Sprintf("Review round %d.", i+1), false)
				s.started(c, id, "reviewer")
				s.stopped(id, "reviewer", fmt.Sprintf("Round %d: ok.", i+1))
				s.result(c, id, fmt.Sprintf("Round %d: ok.", i+1))
			}
			// A failed spawn call: no agent starts.
			s.spawnCall("main", "", "toolu_m_bad", "no-such-agent", "This type does not exist.", false)
			s.failed("toolu_m_bad", "Agent type 'no-such-agent' not found.")
			// Background agents: one completes and is resumed, one is killed.
			s.spawnCall("main", "", "toolu_m_bg", "spike-a", "Background echo.", true)
			s.started("toolu_m_bg", "am00000000000b01", "spike-a")
			s.launched("toolu_m_bg", "am00000000000b01")
			s.stopped("am00000000000b01", "spike-a", "Echoed.")
			s.notified("toolu_m_bg", "am00000000000b01", "completed", "Echoed.")
			s.hook("subagent-start", func(m map[string]any) { as(m, "am00000000000b01", "spike-a") }) // resumed under its id
			s.stopped("am00000000000b01", "spike-a", "Echoed again.")
			s.notified("toolu_m_bg", "am00000000000b01", "completed", "Echoed again.")
			s.spawnCall("main", "", "toolu_m_kill", "spike-b", "Background sleep.", true)
			s.started("toolu_m_kill", "am00000000000b02", "spike-b")
			s.launched("toolu_m_kill", "am00000000000b02")
			s.notified("toolu_m_kill", "am00000000000b02", "killed", "Stopped by the user.")
			s.end()
		}},
		{name: "correlate-unmatched", capture: true, linked: 2, run: func(s *sim) {
			s.start()
			// A sub-agent no spawn call explains: main, unknown.
			s.started("", "au00000000000001", "explorer")
			// An Agent call with no type matches a general-purpose start.
			s.spawnCall("main", "", "toolu_u_any", "", "Any agent will do.", false)
			s.started("toolu_u_any", "au00000000000002", "general-purpose")
			s.stopped("au00000000000002", "general-purpose", "Done.")
			s.result("toolu_u_any", "au00000000000002", "Done.")
			// A call whose agent never starts expires after 60 s.
			s.spawnCall("main", "", "toolu_u_lost", "planner", "Plan the release.", false)
			s.wait(61 * time.Second)
			s.stopped("au00000000000001", "explorer", "Explored.")
			s.end()
		}},
	}
}

type treeFile struct {
	Agents map[string]treeLink `json:"agents"`
	// SpawnLinksCorrect of SpawnLinks agents had the right parent at
	// agent.spawn, before any spawn call returned (R2).
	SpawnLinksCorrect int `json:"spawn_links_correct"`
	SpawnLinks        int `json:"spawn_links"`
	// SpawnBriefsCorrect agents were briefed at agent.spawn with the prompt
	// of their own spawn call (type order can swap two same-type briefs).
	SpawnBriefsCorrect int `json:"spawn_briefs_correct"`
}

type treeLink struct {
	Parent string `json:"parent"`
	Source string `json:"source"`
}

// TestCorrelationFanOut reconstructs 2-, 6-, and 20-agent fan-outs, nested
// spawns, interleaved starts, message classification, and unmatched cases
// from recorded payloads, and checks the projected tree against the truth
// (FR-31 acceptance: a six-way parallel fan-out reconstructs the tree).
func TestCorrelationFanOut(t *testing.T) {
	for i, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			s := newSim(t, i, sc.capture)
			sc.run(s)
			st := project.Fold(s.log)

			tf := treeFile{Agents: map[string]treeLink{}, SpawnLinksCorrect: s.linked, SpawnLinks: s.spawns, SpawnBriefsCorrect: s.paired}
			ids := make([]string, 0, len(s.truth))
			for id := range s.truth {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				a := st.Agents[id]
				if a == nil {
					t.Fatalf("agent %s not projected", id)
				}
				if a.ParentID != s.truth[id] {
					t.Errorf("FR-31: %s parent %q (%s), want %q", id, a.ParentID, a.ParentSource, s.truth[id])
				}
				tf.Agents[id] = treeLink{Parent: a.ParentID, Source: a.ParentSource}
			}
			if s.linked != sc.linked {
				t.Errorf("R2: %d of %d parents right at agent.spawn, want %d", s.linked, s.spawns, sc.linked)
			}
			t.Logf("R2 %s: %d/%d parents right at agent.spawn, %d/%d after the spawn calls returned; %d/%d briefed with their own call's prompt at agent.spawn",
				sc.name, s.linked, s.spawns, countRight(st, s.truth), len(s.truth), s.paired, s.spawns)
			checkLog(t, s.log)
			compareFile(t, filepath.Join(fixtureRoot, "sessions", sc.name+".events.jsonl"), encodeLog(t, s.log), compareLog)
			tj, err := json.MarshalIndent(tf, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			compareFile(t, filepath.Join(fixtureRoot, "correlate", sc.name+".tree.json"), append(tj, '\n'), compareJSON)
		})
	}
}

func countRight(st project.State, truth map[string]string) int {
	n := 0
	for id, p := range truth {
		if a := st.Agents[id]; a != nil && a.ParentID == p {
			n++
		}
	}
	return n
}

// checkLog holds the golden-log rules of testdata/sessions/README.md: valid
// events, strictly increasing ids, ts never going backwards.
func checkLog(t *testing.T, log []event.Event) {
	t.Helper()
	for i, e := range log {
		if err := e.Validate(); err != nil {
			t.Errorf("event %d (%s) invalid: %v", i, e.Kind, err)
		}
		if i > 0 && (e.ID <= log[i-1].ID || e.TS.Before(log[i-1].TS)) {
			t.Errorf("event %d out of order", i)
		}
	}
}

func encodeLog(t *testing.T, log []event.Event) []byte {
	t.Helper()
	var b bytes.Buffer
	for _, e := range log {
		line, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func compareFile(t *testing.T, path string, got []byte, same func(a, b []byte) bool) {
	t.Helper()
	compareFileUpdate(t, path, got, same, *updateCorrelation, "-update-correlation")
}

// compareFileUpdate is compareFile with its own update flag (named in the
// failure message).
func compareFileUpdate(t *testing.T, path string, got []byte, same func(a, b []byte) bool, update bool, flagName string) {
	t.Helper()
	if update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with %s to create it)", err, flagName)
	}
	if !same(got, want) {
		t.Errorf("%s differs from the generated output (rerun with %s after checking the change)", path, flagName)
	}
}

// compareLog compares two JSONL logs line by line as parsed JSON.
func compareLog(a, b []byte) bool {
	la, lb := bytes.Split(bytes.TrimSpace(a), []byte("\n")), bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	if len(la) != len(lb) {
		return false
	}
	for i := range la {
		if !compareJSON(la[i], lb[i]) {
			return false
		}
	}
	return true
}

func compareJSON(a, b []byte) bool {
	var va, vb any
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}
