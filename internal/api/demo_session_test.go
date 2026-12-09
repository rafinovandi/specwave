package api_test

// Bundled demo session (add-demo-session; FR-73, TRD §11 release gate, G5).
// One OpenSpec change, add-dark-mode, goes from explore to archive in a small
// notes app: the orchestrator surveys the code with an Explore agent, writes
// the four planning artifacts, launches three apply agents in parallel, one
// of which asks to run its browser checks (approved by the user from the
// dashboard), relays the backend agent's report to a docs agent, verifies,
// and archives.
//
// Every hook payload is a recorded Claude Code 2.1.332 payload
// (testdata/hooks/claude-code/2.1.332) re-addressed to the demo session,
// trimmed, and given synthetic content, with every path under /home/demo.
// Its events are what the server's own stages make of them, in the order the
// session pipeline runs them (ARCHITECTURE §6): the claudecode adapter, the
// stage detector, the parent correlator, and the redactor; plus the OpenSpec
// poller, whose CLI answers in the shapes recorded for 2.2.0
// (testdata/openspec/2.2.0/cli), the approval broker, and context readings in
// the context meter's usage.tokens form. A fixed clock and zero-entropy ULIDs
// make every run write the same bytes, so the timestamps and ids in the file
// are fixed and replay never re-stamps them.
//
// Outputs: testdata/sessions/demo.events.jsonl (the golden log),
// internal/demo/demo.events.jsonl (the copy the binary embeds; go:embed
// cannot reach testdata), testdata/sessions/demo.expected.json (its fold,
// which the install matrix compares with what `specwave demo` serves), and
// testdata/sessions/raw/demo.hooks.jsonl (the hook payloads as sent, one per
// line). Without the flag the test fails when any of them differs from what
// it generates.
//
// Regenerate: go test ./internal/api -run TestDemoSession -update-demo

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/approval"
	"github.com/santekno/specwave/internal/enrich/correlate"
	"github.com/santekno/specwave/internal/enrich/openspec"
	"github.com/santekno/specwave/internal/enrich/stage"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/redact"
)

var updateDemo = flag.Bool("update-demo", false,
	"rewrite the bundled demo session: testdata/sessions/demo.events.jsonl, demo.expected.json, "+
		"raw/demo.hooks.jsonl, and internal/demo/demo.events.jsonl")

const (
	demoSessionID = "d3e00000-0000-4000-8000-000000000073"
	demoCwd       = "/home/demo/notes-app"
	demoProjects  = "/home/demo/.claude/projects/-home-demo-notes-app"
	demoTmp       = "/tmp/claude/-home-demo-notes-app"
	demoChange    = "add-dark-mode"
	demoModel     = "claude-opus-5-5"
	// The sub-agents' models (show-agent-models, design D5): the card shows
	// a family label for each, so the demo shows three families.
	demoSonnet = "claude-sonnet-4-5-20250929"
	demoHaiku  = "claude-haiku-4-5-20251001"
	demoWindow = 200_000
	demoTasks  = 10
	// demoHashKey keys the adapter's HMACs (prompt_hash, raw_ref) and the
	// redactor's fail-closed hashes, as a store's hash key would.
	demoHashKey = "demo-session-fixture-hash-key-32b"
)

// The demo's sub-agents. Claude Code agent ids are "a" and 16 hex digits.
const (
	demoExplorer = "ad3e0000000000e01"
	demoBackend  = "ad3e0000000000b01"
	demoFrontend = "ad3e0000000000f01"
	demoTester   = "ad3e0000000000c01"
	demoDocs     = "ad3e0000000000d01"
)

// demoAgentModel is each agent's model: what its transcript names, so what
// the context meter reports on usage.tokens and what Claude Code reports as
// the Agent call's resolvedModel.
var demoAgentModel = map[string]string{
	event.MainAgentID: demoModel,
	demoExplorer:      demoSonnet,
	demoBackend:       demoSonnet,
	demoFrontend:      demoSonnet,
	demoTester:        demoSonnet,
	demoDocs:          demoHaiku,
}

// demoFiles are the generated files, relative to internal/api.
var demoFiles = struct{ log, expected, raw, embedded string }{
	log:      filepath.Join(fixtureRoot, "sessions", "demo.events.jsonl"),
	expected: filepath.Join(fixtureRoot, "sessions", "demo.expected.json"),
	raw:      filepath.Join(fixtureRoot, "sessions", "raw", "demo.hooks.jsonl"),
	embedded: filepath.Join("..", "demo", "demo.events.jsonl"),
}

// Briefs and reports. The docs brief quotes the backend's report word for
// word, so the correlator records it as a relay (ARCHITECTURE §7.2: main
// sends it within 30 s of the report and they share at least 80 code points).
const (
	briefExplore  = "Survey the notes app for theming. Find where the colours are defined and how user settings are stored, then report the files a dark mode would touch, in under 100 words."
	reportExplore = "Colours are hard-coded in src/styles/theme.css (14 values, no variables). User settings are one JSON document per user in server/settings.go, so a theme field needs no migration. The header in src/components/Header.tsx has room for a toggle."

	briefBackend  = "Implement tasks 1.1 to 1.3 of add-dark-mode: add a theme field (light, dark, or system) to the user settings in server/settings.go, return it from GET /api/settings, accept it in PUT /api/settings, and keep the default at system. Run the server tests, tick your tasks in tasks.md, and report what changed."
	reportBackend = "Settings now carry a theme of light, dark, or system, with system as the default. GET /api/settings returns it, and PUT /api/settings checks it and answers 400 for any other value. Server tests pass, 12 of 12."

	briefFrontend  = "Implement tasks 2.1 to 2.3 of add-dark-mode: move the colours in src/styles/theme.css to CSS variables with a dark set, add a ThemeToggle to the header, and follow the system setting until the user picks a theme. Tick your tasks in tasks.md and report the files you changed."
	reportFrontend = "All 14 colours are CSS variables now, with a dark set under [data-theme=dark]. ThemeToggle sits in the header and follows prefers-color-scheme until the user picks a theme. Changed src/styles/theme.css and src/components/Header.tsx, added src/components/ThemeToggle.tsx."

	briefTester  = "Implement tasks 3.1 to 3.3 of add-dark-mode: write Playwright checks in tests/theme.spec.ts for the toggle, for the choice surviving a reload, and for a new user following the system setting. Run them in Chromium, tick your tasks in tasks.md, and report the results."
	reportTester = "Added three Playwright checks in tests/theme.spec.ts: the toggle switches the theme, the choice survives a reload, and a new user follows the system setting. All three pass in Chromium."

	briefDocs  = "Document the theme setting in docs/settings.md and tick task 4.1. The backend engineer reported: " + reportBackend + " Keep it to one short section."
	reportDocs = "docs/settings.md has a new Theme section with the three values, the default, and an example PUT request. Task 4.1 is ticked."
)

// demoCall is one Agent tool call of the demo.
type demoCall struct {
	id, caller, callerType, child, childType, desc, prompt string
}

func (c demoCall) input() map[string]any {
	return map[string]any{"description": c.desc, "prompt": c.prompt, "subagent_type": c.childType, "run_in_background": false}
}

// demoSim plays the demo through the server's stages.
type demoSim struct {
	t *testing.T

	clockMu sync.Mutex
	now     time.Time

	gen     *event.Generator
	ad      *claudecode.Adapter
	det     *stage.Detector
	cor     *correlate.Correlator
	red     *redact.Redactor
	poll    *openspec.Poller
	cli     *demoCLI
	viewers *goldenViewers
	broker  *approval.Broker

	calls map[string]demoCall
	seq   int // tool call ids
	turn  int // prompt ids

	mu    sync.Mutex // the log: the broker emits from its hold goroutine
	log   []event.Event
	hooks [][]byte
}

func newDemoSim(t *testing.T) *demoSim {
	d := &demoSim{t: t, now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), calls: map[string]demoCall{}}
	d.gen = event.NewGenerator(d.clock, zeroEntropy{})
	key := []byte(demoHashKey)
	d.ad = claudecode.New(claudecode.Options{CaptureContent: true, HashKey: key, NewID: d.gen.New})
	d.det = stage.New(stage.Options{NewID: d.gen.New, ReadDir: demoSkills(t), Home: "/home/demo", ProjectDirs: []string{demoCwd}})
	// As internal/api wires it: a change id the redactor would mask is no change.
	d.det.SetSecret(func(s string) bool { _, n := redact.Text(s); return n > 0 })
	d.cor = correlate.New(correlate.Options{NewID: d.gen.New})
	d.red = redact.New(redact.Options{HashKey: key})
	d.cli = newDemoCLI(t, d.clock)
	d.poll = openspec.New(openspec.Options{
		SessionID: demoSessionID, Harness: claudecode.Harness, Cwd: demoCwd,
		Sink:   func(e event.Event) bool { d.process(e); return true },
		Runner: d.cli, Clock: demoClock{d}, ListDirs: d.cli.listDirs, NewID: d.gen.New,
	})
	d.viewers = &goldenViewers{ch: make(chan struct{})}
	d.broker = approval.New(approval.Options{Hold: 120 * time.Second, Viewers: d.viewers,
		Emit: func(e event.Event) bool { d.process(e); return true }, Now: d.clock, NewID: d.gen.New})
	return d
}

func (d *demoSim) clock() time.Time {
	d.clockMu.Lock()
	defer d.clockMu.Unlock()
	return d.now
}

// wait moves the clock: the gaps set the pace of the demo at 1x.
func (d *demoSim) wait(ms int) {
	d.clockMu.Lock()
	defer d.clockMu.Unlock()
	d.now = d.now.Add(time.Duration(ms) * time.Millisecond)
}

// demoClock is the poller's clock; the demo drives its cycles itself.
type demoClock struct{ d *demoSim }

func (c demoClock) Now() time.Time { return c.d.clock() }
func (demoClock) NewTicker(time.Duration) openspec.Ticker {
	return demoTicker{}
}

type demoTicker struct{}

func (demoTicker) C() <-chan time.Time { return nil }
func (demoTicker) Stop()               {}

// process runs one event through the session pipeline's stages in order
// (internal/pipeline session.process and commit): the stage detector, the
// correlator, then redaction before the append. The demo must hold nothing
// the redactor masks.
func (d *demoSim) process(e event.Event) {
	d.mu.Lock()
	defer d.mu.Unlock()
	evs := []event.Event{e}
	evs = demoEnrich(evs, func(x event.Event) []event.Event { return append([]event.Event{x}, d.det.Observe(x)...) })
	evs = demoEnrich(evs, d.cor.Enrich)
	for _, x := range evs {
		out, res := d.red.Event(x)
		if res.Failed || res.Spans != 0 {
			d.t.Errorf("redaction masked %d span(s) of a %s event (failed: %v): the demo must hold nothing secret-shaped",
				res.Spans, x.Kind, res.Failed)
		}
		if err := out.Validate(); err != nil {
			d.t.Errorf("%s event %s: %v", out.Kind, out.ID, err)
		}
		if n := len(d.log); n > 0 && out.ID <= d.log[n-1].ID {
			d.t.Errorf("event id %s does not follow %s", out.ID, d.log[n-1].ID)
		}
		d.log = append(d.log, out)
	}
}

func demoEnrich(in []event.Event, f func(event.Event) []event.Event) []event.Event {
	out := make([]event.Event, 0, len(in))
	for _, e := range in {
		out = append(out, f(e)...)
	}
	return out
}

// template reads a recorded payload with every recorded path moved under
// /home/demo.
func (d *demoSim) template(name string) map[string]any {
	d.t.Helper()
	raw, err := os.ReadFile(filepath.Join(fixtureRoot, "hooks", "claude-code", fixtureVersion, name+".json"))
	if err != nil {
		d.t.Fatal(err)
	}
	text := strings.NewReplacer(
		"/workspace/.claude/projects/-workspace-project", demoProjects,
		"/tmp/claude/-workspace-project", demoTmp,
		"/workspace/project", demoCwd,
	).Replace(string(raw))
	var m map[string]any
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		d.t.Fatalf("%s: %v", name, err)
	}
	return m
}

// hook sends one payload built from a recorded template through the adapter
// and the pipeline's stages, and returns the adapter's events.
func (d *demoSim) hook(name string, set func(m map[string]any)) []event.Event {
	d.t.Helper()
	m := d.template(name)
	m["session_id"] = demoSessionID
	m["transcript_path"] = demoProjects + "/" + demoSessionID + ".jsonl"
	m["cwd"] = demoCwd
	if _, ok := m["prompt_id"]; ok {
		m["prompt_id"] = fmt.Sprintf("00000000-0000-4000-8000-0000000d3e%02x", d.turn)
	}
	if _, ok := m["permission_mode"]; ok {
		m["permission_mode"] = "default"
	}
	if _, ok := m["scratchpad_dir"]; ok {
		m["scratchpad_dir"] = demoTmp + "/" + demoSessionID + "/scratchpad"
	}
	for _, k := range []string{"background_tasks", "session_crons"} {
		if _, ok := m[k]; ok {
			m[k] = []any{}
		}
	}
	if set != nil {
		set(m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		d.t.Fatal(err)
	}
	d.hooks = append(d.hooks, raw)
	evs, err := d.ad.Normalize(raw, adapter.Meta{Now: d.clock(), HarnessVersion: fixtureVersion})
	if err != nil {
		d.t.Fatal(err)
	}
	for _, e := range evs {
		if e.Kind == event.KindNote && strings.Contains(string(e.Payload), `"invalid_`) {
			d.t.Fatalf("%s: the adapter rejected the payload: %s", name, e.Payload)
		}
		d.process(e)
	}
	return evs
}

func (d *demoSim) callID() string {
	d.seq++
	return fmt.Sprintf("toolu_demo_%03d", d.seq)
}

func (d *demoSim) sessionStart() {
	d.hook("session-start-interactive", func(m map[string]any) {
		m["source"] = "startup"
		m["model"] = demoModel
	})
	d.det.Wait() // skill discovery runs in its own goroutine
}

func (d *demoSim) sessionEnd(reason string) {
	d.hook("session-end", func(m map[string]any) { m["reason"] = reason })
}

// userPrompt is a typed prompt: a new turn.
func (d *demoSim) userPrompt(text string) {
	d.turn++
	d.hook("user-prompt-submit", func(m map[string]any) { m["prompt"] = text })
}

// slash is a typed slash command for a skill: a new turn. Its command_source
// is left out: the recording has only a plugin command's value.
func (d *demoSim) slash(skill, args string) {
	d.turn++
	d.hook("user-prompt-expansion", func(m map[string]any) {
		m["expansion_type"] = "slash_command"
		m["command_name"] = skill
		m["command_args"] = args
		m["prompt"] = "/" + skill + " " + args
		delete(m, "command_source")
	})
}

// turnEnd is the orchestrator's Stop at the end of a turn.
func (d *demoSim) turnEnd(text string) {
	d.hook("stop", func(m map[string]any) {
		m["stop_hook_active"] = false
		m["last_assistant_message"] = text
	})
}

// toolPre and toolPost are one tool call by agent ("main" or a sub-agent).
func (d *demoSim) toolPre(agent, typ, tool string, input map[string]any) string {
	call := d.callID()
	d.hook("pre-tool-use-bash-subagent", func(m map[string]any) {
		as(m, agent, typ)
		m["tool_name"], m["tool_use_id"], m["tool_input"] = tool, call, input
	})
	return call
}

func (d *demoSim) toolPost(agent, typ, call, tool string, input, response map[string]any, ms int) {
	d.hook("post-tool-use-bash-subagent", func(m map[string]any) {
		as(m, agent, typ)
		m["tool_name"], m["tool_use_id"], m["tool_input"], m["tool_response"] = tool, call, input, response
		m["duration_ms"] = ms
	})
}

// tool is a call that runs for ms milliseconds.
func (d *demoSim) tool(agent, typ, tool string, input, response map[string]any, ms int) {
	call := d.toolPre(agent, typ, tool, input)
	d.wait(ms)
	d.toolPost(agent, typ, call, tool, input, response, ms)
}

func (d *demoSim) bash(agent, typ, cmd, desc, stdout string, ms int) {
	d.tool(agent, typ, "Bash", map[string]any{"command": cmd, "description": desc},
		map[string]any{"stdout": stdout, "stderr": "", "interrupted": false, "isImage": false, "noOutputExpected": false}, ms)
}

func (d *demoSim) read(agent, typ, path string, lines int) {
	p := demoCwd + "/" + path
	d.tool(agent, typ, "Read", map[string]any{"file_path": p},
		map[string]any{"type": "text", "file": map[string]any{"filePath": p, "numLines": lines, "startLine": 1, "totalLines": lines}}, 40)
}

func (d *demoSim) edit(agent, typ, path, old, updated string) {
	p := demoCwd + "/" + path
	d.tool(agent, typ, "Edit", map[string]any{"file_path": p, "old_string": old, "new_string": updated},
		map[string]any{"filePath": p, "oldString": old, "newString": updated, "userModified": false, "replaceAll": false}, 60)
}

func (d *demoSim) write(agent, typ, path, content string) {
	p := demoCwd + "/" + path
	d.tool(agent, typ, "Write", map[string]any{"file_path": p, "content": content},
		map[string]any{"type": "create", "filePath": p}, 50)
}

// spawn is the caller's Agent call (PreToolUse) for a foreground child.
func (d *demoSim) spawn(caller, callerType, child, childType, desc, prompt string) string {
	c := demoCall{id: d.callID(), caller: caller, callerType: callerType, child: child, childType: childType, desc: desc, prompt: prompt}
	d.calls[c.id] = c
	d.hook("pre-tool-use-agent", func(m map[string]any) {
		as(m, caller, callerType)
		m["tool_use_id"], m["tool_input"] = c.id, c.input()
	})
	return c.id
}

// started is the child's SubagentStart.
func (d *demoSim) started(call string) {
	c := d.calls[call]
	out := d.hook("subagent-start", func(m map[string]any) { as(m, c.child, c.childType) })
	if len(out) == 0 || out[0].Kind != event.KindAgentSpawn {
		d.t.Fatalf("SubagentStart of %s gave %v", c.child, out)
	}
}

// stopped is the child's SubagentStop with its final message.
func (d *demoSim) stopped(call, text string) {
	c := d.calls[call]
	d.hook("subagent-stop", func(m map[string]any) {
		as(m, c.child, c.childType)
		m["stop_hook_active"] = false
		m["agent_transcript_path"] = demoProjects + "/" + demoSessionID + "/subagents/agent-" + c.child + ".jsonl"
		m["last_assistant_message"] = text
	})
}

// result is the caller's PostToolUse of a foreground Agent call: the
// child's report.
func (d *demoSim) result(call, text string, tools []string, ms, tokens int) {
	c := d.calls[call]
	d.hook("post-tool-use-agent", func(m map[string]any) {
		as(m, c.caller, c.callerType)
		m["tool_use_id"], m["tool_input"] = c.id, c.input()
		m["tool_response"] = map[string]any{
			"status": "completed", "prompt": c.prompt, "agentId": c.child, "agentType": c.childType,
			"content": []any{
				map[string]any{"type": "text", "text": "<tools-used-before-summary>" + strings.Join(tools, ", ") + "</tools-used-before-summary>\n"},
				map[string]any{"type": "text", "text": text},
			},
			"resolvedModel": demoAgentModel[c.child], "totalDurationMs": ms, "totalTokens": tokens, "totalToolUseCount": len(tools) + 2,
		}
		m["duration_ms"] = ms
	})
}

// usage is a context reading for agent, as the context meter reports it from
// the agent's transcript (internal/enrich/transcript, usage.tokens): the
// numbers in the payload, and the model of the agent's latest turn in the
// envelope agent.model.
func (d *demoSim) usage(agent, model string, tokens int) {
	p, err := json.Marshal(map[string]int{"context_tokens": tokens, "peak_context_tokens": tokens, "window": demoWindow})
	if err != nil {
		d.t.Fatal(err)
	}
	d.process(event.Event{
		V: event.SchemaVersion, ID: d.gen.New(), TS: d.clock().UTC().Truncate(time.Millisecond),
		Harness: claudecode.Harness, SessionID: demoSessionID, Agent: event.Agent{ID: agent, Model: model},
		Kind: event.KindUsageTokens, Payload: p,
	})
}

// reconcile is one cycle of the session's OpenSpec poller.
func (d *demoSim) reconcile() {
	d.t.Helper()
	if !d.poll.RunOnce(context.Background()) {
		d.t.Fatal("the OpenSpec poller did not run")
	}
}

// permission is a PermissionRequest by agent for cmd, held by the broker
// while a dashboard viewer is connected (ARCHITECTURE §7.4). It returns the
// request id and the hold's answer.
func (d *demoSim) permission(agent, typ, cmd, desc string) (string, <-chan []byte) {
	d.t.Helper()
	set := func(m map[string]any) {
		as(m, agent, typ)
		m["tool_name"] = "Bash"
		m["tool_input"] = map[string]any{"command": cmd, "description": desc}
	}
	out := d.hook("permission-request", set)
	if len(out) != 1 || out[0].Kind != event.KindApprovalRequest {
		d.t.Fatalf("PermissionRequest gave %v", out)
	}
	perm, ok := d.ad.Permission(d.hooks[len(d.hooks)-1])
	if !ok || perm.AgentID != agent {
		d.t.Fatalf("Permission() = %+v, %v", perm, ok)
	}
	e := out[0]
	req := approval.Request{ID: e.ID, SessionID: e.SessionID, Harness: e.Harness, AgentID: e.Agent.ID,
		Tool: perm.Tool, Command: perm.Command, Arrived: e.TS}
	render := func(dec approval.Decision) ([]byte, error) {
		return d.ad.Decision(adapter.Decision{Outcome: adapter.Outcome(dec.Outcome), Message: dec.Message, By: dec.By})
	}
	ch := make(chan []byte, 1)
	go func() { ch <- d.broker.Hold(context.Background(), req, render) }()
	deadline := time.Now().Add(10 * time.Second)
	for !d.pending(e.ID) {
		if time.Now().After(deadline) {
			d.t.Fatalf("request %s was never held", e.ID)
		}
		time.Sleep(time.Millisecond)
	}
	return e.ID, ch
}

func (d *demoSim) pending(id string) bool {
	for _, p := range d.broker.Pending() {
		if p.ID == id {
			return true
		}
	}
	return false
}

// approve is the user's decision from the dashboard (POST
// /v1/approvals/{id}/decision): the broker answers the held hook with allow.
func (d *demoSim) approve(id string, ch <-chan []byte) {
	d.t.Helper()
	if err := d.broker.Decide(id, approval.OutcomeAllow, ""); err != nil {
		d.t.Fatal(err)
	}
	select {
	case body := <-ch:
		if want := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`; string(body) != want {
			d.t.Fatalf("hold answered %s, want %s", body, want)
		}
	case <-time.After(10 * time.Second):
		d.t.Fatal("the hold did not end after the decision")
	}
}

// playDemo is the session. The gaps (ms) are the pace at 1x; replay waits at
// most 5 s between two events whatever the gap.
func playDemo(d *demoSim) {
	const main = event.MainAgentID
	tasksMD := "openspec/changes/" + demoChange + "/tasks.md"

	// Turn 1: explore.
	d.viewers.set(1) // the presenter's dashboard is open
	d.sessionStart()
	d.reconcile() // the poller's first cycle: OpenSpec 2.2.0, no change yet
	d.usage(main, demoModel, 9_400)
	d.wait(1800)
	d.userPrompt("We want a dark mode for the notes app. Explore what it takes first, then take it through OpenSpec as add-dark-mode.")
	d.wait(1400)
	d.slash("openspec-explore", demoChange)
	d.wait(1600)
	explore := d.spawn(main, "", demoExplorer, "Explore", "Survey theming", briefExplore)
	d.wait(400)
	d.started(explore)
	d.wait(1100)
	d.tool(demoExplorer, "Explore", "Grep", map[string]any{"pattern": "#[0-9a-f]{6}", "path": demoCwd + "/src", "output_mode": "files_with_matches"},
		map[string]any{"mode": "files_with_matches", "numFiles": 2,
			"filenames": []any{demoCwd + "/src/styles/theme.css", demoCwd + "/src/components/Header.tsx"}}, 300)
	d.usage(demoExplorer, demoSonnet, 8_200)
	d.wait(900)
	d.read(demoExplorer, "Explore", "src/styles/theme.css", 61)
	d.wait(800)
	d.read(demoExplorer, "Explore", "server/settings.go", 88)
	d.wait(700)
	d.read(demoExplorer, "Explore", "src/components/Header.tsx", 42)
	d.usage(demoExplorer, demoSonnet, 21_600)
	d.wait(2400)
	d.stopped(explore, reportExplore)
	d.wait(300)
	d.result(explore, reportExplore, []string{"Grep", "Read"}, 9_800, 21_600)
	d.usage(main, demoModel, 24_100)
	d.wait(2200)
	d.turnEnd("The colours live in one stylesheet and the settings are a JSON document per user, so dark mode needs no migration. Next: /openspec-propose add-dark-mode.")

	// Turn 2: propose, specs, design, tasks.
	d.wait(4000)
	d.slash("openspec-propose", demoChange)
	d.wait(1500)
	d.bash(main, "", "openspec new change "+demoChange, "Create the change",
		"Created change '"+demoChange+"' at openspec/changes/"+demoChange+"/", 700)
	d.cli.phase(1)
	d.reconcile()
	d.wait(1200)
	d.bash(main, "", "openspec instructions proposal --change "+demoChange+" --json", "Read the proposal instructions",
		`{"changeName":"add-dark-mode","artifactId":"proposal","outputPath":"proposal.md"}`, 500)
	d.wait(2600)
	d.write(main, "", "openspec/changes/"+demoChange+"/proposal.md",
		"# Add dark mode\n\n## Why\n\nUsers read notes at night and ask for a darker theme.\n\n## What Changes\n\n- A theme setting: light, dark, or system.\n- A toggle in the header.\n")
	d.cli.phase(2)
	d.reconcile()
	d.usage(main, demoModel, 31_800)
	d.wait(1500)
	d.bash(main, "", "openspec instructions specs --change "+demoChange+" --json", "Read the specs instructions",
		`{"changeName":"add-dark-mode","artifactId":"specs","outputPath":"specs/**/*.md"}`, 500)
	d.wait(2800)
	d.write(main, "", "openspec/changes/"+demoChange+"/specs/theme/spec.md",
		"## ADDED Requirements\n\n### Requirement: Theme setting\nThe app SHALL offer a light, a dark, and a system theme, and SHALL remember the user's choice.\n")
	d.cli.phase(3)
	d.reconcile()
	d.wait(1400)
	d.bash(main, "", "openspec instructions design --change "+demoChange+" --json", "Read the design instructions",
		`{"changeName":"add-dark-mode","artifactId":"design","outputPath":"design.md"}`, 500)
	d.wait(2600)
	d.write(main, "", "openspec/changes/"+demoChange+"/design.md",
		"# Design\n\nColours become CSS variables with a dark set. The theme is stored with the user settings; system follows prefers-color-scheme.\n")
	d.cli.phase(4)
	d.reconcile()
	d.usage(main, demoModel, 39_500)
	d.wait(1400)
	d.bash(main, "", "openspec instructions tasks --change "+demoChange+" --json", "Read the tasks instructions",
		`{"changeName":"add-dark-mode","artifactId":"tasks","outputPath":"tasks.md"}`, 500)
	d.wait(2400)
	d.write(main, "", tasksMD,
		"## 1. Settings API\n- [ ] 1.1 Theme field\n- [ ] 1.2 GET and PUT\n- [ ] 1.3 Server tests\n"+
			"## 2. Interface\n- [ ] 2.1 CSS variables\n- [ ] 2.2 ThemeToggle\n- [ ] 2.3 System default\n"+
			"## 3. Checks\n- [ ] 3.1 Toggle\n- [ ] 3.2 Reload\n- [ ] 3.3 New user\n"+
			"## 4. Docs\n- [ ] 4.1 Theme section\n")
	d.cli.phase(5)
	d.reconcile()
	d.wait(1200)
	d.bash(main, "", "openspec status --change "+demoChange+" --json", "Check the change",
		`{"changeName":"add-dark-mode","isComplete":true}`, 400)
	d.wait(1800)
	d.turnEnd("add-dark-mode has a proposal, one spec, a design, and 10 tasks. Next: /openspec-apply-change add-dark-mode.")

	// Turn 3: apply, three agents in parallel, one approval, one relay.
	d.wait(4000)
	d.slash("openspec-apply-change", demoChange)
	d.wait(1400)
	d.bash(main, "", "openspec instructions apply --change "+demoChange+" --json", "Read the apply instructions",
		`{"changeName":"add-dark-mode","progress":{"total":10,"complete":0,"remaining":10}}`, 500)
	d.usage(main, demoModel, 44_300)
	d.wait(1800)
	backend := d.spawn(main, "", demoBackend, "backend-engineer", "Theme setting in the API", briefBackend)
	d.wait(150)
	frontend := d.spawn(main, "", demoFrontend, "frontend-engineer", "Dark palette and toggle", briefFrontend)
	d.wait(150)
	tester := d.spawn(main, "", demoTester, "test-engineer", "Browser checks for the theme", briefTester)
	d.wait(500)
	d.started(backend)
	d.wait(200)
	d.started(frontend)
	d.wait(200)
	d.started(tester)
	d.wait(1100)
	d.read(demoBackend, "backend-engineer", "server/settings.go", 88)
	d.wait(300)
	d.read(demoFrontend, "frontend-engineer", "src/styles/theme.css", 61)
	d.wait(300)
	d.read(demoTester, "test-engineer", "src/components/Header.tsx", 42)
	d.usage(demoBackend, demoSonnet, 9_800)
	d.usage(demoFrontend, demoSonnet, 11_200)
	d.usage(demoTester, demoSonnet, 8_900)
	d.wait(1500)
	d.edit(demoBackend, "backend-engineer", "server/settings.go",
		"\tFontSize int `json:\"font_size\"`\n", "\tFontSize int `json:\"font_size\"`\n\tTheme    string `json:\"theme\"`\n")
	d.wait(700)
	d.edit(demoFrontend, "frontend-engineer", "src/styles/theme.css",
		"body { background: #ffffff; color: #1d1d1f; }", "body { background: var(--bg); color: var(--fg); }")
	d.wait(900)
	d.write(demoTester, "test-engineer", "tests/theme.spec.ts",
		"import { test, expect } from '@playwright/test';\n\ntest('the toggle switches the theme', async ({ page }) => {\n  await page.goto('/');\n  await page.getByRole('button', { name: 'Theme' }).click();\n  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');\n});\n")
	d.wait(1200)
	d.edit(demoBackend, "backend-engineer", "server/settings_test.go",
		"func TestSettingsDefaults(t *testing.T) {", "func TestSettingsTheme(t *testing.T) {")
	d.wait(600)
	d.write(demoFrontend, "frontend-engineer", "src/components/ThemeToggle.tsx",
		"export function ThemeToggle() {\n  return <button type=\"button\" aria-label=\"Theme\" onClick={toggleTheme}>Theme</button>;\n}\n")
	d.usage(demoBackend, demoSonnet, 21_400)
	d.usage(demoFrontend, demoSonnet, 24_700)

	// The test engineer asks to run its checks; the user approves from the
	// dashboard 7.5 s later and the command runs.
	checks := map[string]any{"command": "pnpm exec playwright test tests/theme.spec.ts", "description": "Run the theme checks in Chromium"}
	d.wait(1000)
	run := d.toolPre(demoTester, "test-engineer", "Bash", checks)
	d.wait(200)
	reqID, held := d.permission(demoTester, "test-engineer", checks["command"].(string), checks["description"].(string))
	d.wait(1400)
	d.bash(demoBackend, "backend-engineer", "go test ./server/...", "Run the server tests", "ok  \tnotes/server\t0.412s", 2100)
	d.wait(900)
	d.edit(demoFrontend, "frontend-engineer", "src/components/Header.tsx",
		"<nav className=\"header-nav\">", "<nav className=\"header-nav\">\n        <ThemeToggle />")
	d.wait(3100)
	d.approve(reqID, held)
	d.wait(4100)
	d.toolPost(demoTester, "test-engineer", run, "Bash", checks,
		map[string]any{"stdout": "Running 3 tests using 3 workers\n  3 passed (4.1s)", "stderr": "", "interrupted": false, "isImage": false, "noOutputExpected": false}, 4100)
	d.usage(demoTester, demoSonnet, 17_600)

	// Each agent ticks its tasks; the poller sees the progress.
	d.wait(800)
	d.edit(demoFrontend, "frontend-engineer", tasksMD,
		"- [ ] 2.1 CSS variables\n- [ ] 2.2 ThemeToggle\n- [ ] 2.3 System default", "- [x] 2.1 CSS variables\n- [x] 2.2 ThemeToggle\n- [x] 2.3 System default")
	d.cli.progress(3)
	d.reconcile()
	d.usage(demoFrontend, demoSonnet, 29_300)
	d.wait(1200)
	d.stopped(frontend, reportFrontend)
	d.wait(300)
	d.result(frontend, reportFrontend, []string{"Read", "Edit", "Write"}, 21_900, 29_300)
	d.wait(1500)
	d.edit(demoTester, "test-engineer", tasksMD,
		"- [ ] 3.1 Toggle\n- [ ] 3.2 Reload\n- [ ] 3.3 New user", "- [x] 3.1 Toggle\n- [x] 3.2 Reload\n- [x] 3.3 New user")
	d.cli.progress(6)
	d.reconcile()
	d.usage(demoTester, demoSonnet, 19_800)
	d.wait(1100)
	d.stopped(tester, reportTester)
	d.wait(300)
	d.result(tester, reportTester, []string{"Read", "Write", "Bash"}, 24_400, 19_800)
	d.wait(1300)
	d.edit(demoBackend, "backend-engineer", tasksMD,
		"- [ ] 1.1 Theme field\n- [ ] 1.2 GET and PUT\n- [ ] 1.3 Server tests", "- [x] 1.1 Theme field\n- [x] 1.2 GET and PUT\n- [x] 1.3 Server tests")
	d.cli.progress(9)
	d.reconcile()
	d.usage(demoBackend, demoSonnet, 27_900)
	d.wait(1200)
	d.stopped(backend, reportBackend)
	d.wait(300)
	d.result(backend, reportBackend, []string{"Read", "Edit", "Bash"}, 29_100, 27_900)
	d.usage(main, demoModel, 52_600)

	// The orchestrator relays the backend's report to a docs agent.
	d.wait(3200)
	docs := d.spawn(main, "", demoDocs, "docs-writer", "Document the theme setting", briefDocs)
	d.wait(400)
	d.started(docs)
	d.wait(1000)
	d.read(demoDocs, "docs-writer", "docs/settings.md", 35)
	d.usage(demoDocs, demoHaiku, 7_300)
	d.wait(1800)
	d.edit(demoDocs, "docs-writer", "docs/settings.md",
		"## Font size\n", "## Theme\n\nlight, dark, or system (the default). Set it with PUT /api/settings.\n\n## Font size\n")
	d.wait(800)
	d.edit(demoDocs, "docs-writer", tasksMD, "- [ ] 4.1 Theme section", "- [x] 4.1 Theme section")
	d.cli.progress(10)
	d.reconcile()
	d.usage(demoDocs, demoHaiku, 12_100)
	d.wait(1500)
	d.stopped(docs, reportDocs)
	d.wait(300)
	d.result(docs, reportDocs, []string{"Read", "Edit"}, 6_600, 12_100)
	d.usage(main, demoModel, 57_400)
	d.wait(2000)
	d.turnEnd("All 10 tasks of add-dark-mode are done: the theme setting, the toggle, three browser checks, and the docs. Next: /openspec-verify-change add-dark-mode.")

	// Turn 4: verify.
	d.wait(4000)
	d.slash("openspec-verify-change", demoChange)
	d.wait(1500)
	d.bash(main, "", "openspec validate "+demoChange+" --strict", "Validate the change",
		"Change '"+demoChange+"' is valid", 600)
	d.reconcile()
	d.wait(1200)
	d.bash(main, "", "pnpm test", "Run the unit tests", "Test Files  9 passed (9)\n     Tests  41 passed (41)", 3800)
	d.usage(main, demoModel, 61_900)
	d.wait(1800)
	d.turnEnd("add-dark-mode verifies: the change is valid, its 10 tasks are done, and all 41 tests pass. Next: /openspec-archive-change add-dark-mode.")

	// Turn 5: archive.
	d.wait(4000)
	d.slash("openspec-archive-change", demoChange)
	d.wait(1500)
	d.bash(main, "", "openspec archive "+demoChange+" --yes", "Archive the change",
		"Change '"+demoChange+"' archived as '2026-12-01-"+demoChange+"'.", 900)
	d.cli.archive()
	d.reconcile()
	d.usage(main, demoModel, 64_200)
	d.wait(1600)
	d.turnEnd("add-dark-mode is archived; its spec now lives in openspec/specs/theme/spec.md.")
	d.wait(3000)
	d.sessionEnd("prompt_input_exit")
}

// demoOutputs encodes the generated files.
func demoOutputs(t *testing.T, d *demoSim) map[string][]byte {
	t.Helper()
	var logBuf, rawBuf bytes.Buffer
	for _, e := range d.log {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		logBuf.Write(b)
		logBuf.WriteByte('\n')
	}
	for _, h := range d.hooks {
		rawBuf.Write(h)
		rawBuf.WriteByte('\n')
	}
	st, err := json.MarshalIndent(project.Fold(d.log), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{
		demoFiles.log:      logBuf.Bytes(),
		demoFiles.embedded: logBuf.Bytes(),
		demoFiles.expected: append(st, '\n'),
		demoFiles.raw:      rawBuf.Bytes(),
	}
}

func TestDemoSession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the demo is recorded with POSIX paths, which the adapter keeps only where they are absolute; " +
			"internal/project and internal/demo check its log and fold on every OS")
	}
	d := newDemoSim(t)
	playDemo(d)
	d.broker.Close()
	files := demoOutputs(t, d)

	// Synthetic content only: nothing from the recordings it was built from,
	// and no path outside /home/demo and /tmp/claude/-home-demo-notes-app.
	for path, b := range files {
		for _, bad := range []string{"/workspace", "spike", "Spike", "rec:probe", "/Users/", "C:\\\\"} {
			if bytes.Contains(b, []byte(bad)) {
				t.Errorf("%s holds %q", path, bad)
			}
		}
	}

	if *updateDemo {
		for path, b := range files {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("wrote %d events, %d hook payloads", len(d.log), len(d.hooks))
		return
	}
	for path, want := range files {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (go test ./internal/api -run TestDemoSession -update-demo writes it)", err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from what the demo generates; regenerate with -update-demo and review the diff", path)
		}
	}
}

// demoSkills lists, for the demo project's .claude/skills, the skills
// OpenSpec 2.2.0 installs (testdata/openspec/2.2.0/skills/layout.json), and
// nothing anywhere else.
func demoSkills(t *testing.T) stage.ReadDirFunc {
	raw, err := os.ReadFile(filepath.Join(fixtureRoot, "openspec", "2.2.0", "skills", "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	var layout struct {
		Roots map[string][]string `json:"roots"`
	}
	if err := json.Unmarshal(raw, &layout); err != nil {
		t.Fatal(err)
	}
	names := layout.Roots[".claude/skills"]
	if len(names) == 0 {
		t.Fatal("layout.json lists no .claude/skills")
	}
	return func(dir string) ([]fs.DirEntry, error) {
		if filepath.ToSlash(dir) != demoCwd+"/.claude/skills" {
			return nil, fs.ErrNotExist
		}
		out := make([]fs.DirEntry, 0, len(names))
		for _, n := range names {
			out = append(out, demoDirEntry(n))
		}
		return out, nil
	}
}

type demoDirEntry string

func (e demoDirEntry) Name() string             { return string(e) }
func (demoDirEntry) IsDir() bool                { return true }
func (demoDirEntry) Type() fs.FileMode          { return fs.ModeDir }
func (demoDirEntry) Info() (fs.FileInfo, error) { return nil, fs.ErrNotExist }

// demoCLI answers the OpenSpec poller as OpenSpec 2.2.0 does for the demo
// project at each point of the session, in the shapes recorded in
// testdata/openspec/2.2.0/cli (`--version`, `status --all --json`,
// `list --json`, and the archive directory's names).
type demoCLI struct {
	t        *testing.T
	now      func() time.Time
	change   map[string]any // the recorded add-auth entry of status-all.json, re-addressed
	stage    int            // 0: no change; 1..5: planning (see phase)
	done     int            // ticked tasks
	archived bool
}

func newDemoCLI(t *testing.T, now func() time.Time) *demoCLI {
	raw, err := os.ReadFile(filepath.Join(fixtureRoot, "openspec", "2.2.0", "cli", "status-all.json"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.NewReplacer("add-auth", demoChange, "/work/demo", demoCwd).Replace(string(raw))
	var all struct {
		Changes []map[string]any `json:"changes"`
	}
	if err := json.Unmarshal([]byte(text), &all); err != nil {
		t.Fatal(err)
	}
	for _, c := range all.Changes {
		if c["changeName"] == demoChange {
			return &demoCLI{t: t, now: now, change: c}
		}
	}
	t.Fatal("status-all.json has no add-auth entry")
	return nil
}

// phase sets the planning artifacts, as the CLI reports them: 1 just
// created, 2 proposal written, 3 specs written, 4 design written, 5 all four
// done. Phases 2, 3 and 5 are the recorded add-billing, add-search, and
// add-auth entries.
func (c *demoCLI) phase(n int) { c.stage = n }

// progress sets the ticked tasks of tasks.md.
func (c *demoCLI) progress(n int) { c.done = n }

// archive moves the change to openspec/changes/archive.
func (c *demoCLI) archive() { c.archived = true }

func artifact(id, path, status string, requires, missing []string) map[string]any {
	a := map[string]any{"id": id, "outputPath": path, "status": status, "requires": strs(requires)}
	if len(missing) > 0 {
		a["missingDeps"] = strs(missing)
	}
	return a
}

func strs(s []string) []any {
	out := make([]any, 0, len(s))
	for _, v := range s {
		out = append(out, v)
	}
	return out
}

func (c *demoCLI) status() map[string]any {
	prop, specs, design, tasks := "ready", "blocked", "blocked", "blocked"
	missingSpecs, missingDesign, missingTasks := []string{"proposal"}, []string{"proposal"}, []string{"specs", "design"}
	next := "proposal"
	switch c.stage {
	case 2:
		prop, specs, design = "done", "ready", "ready"
		missingSpecs, missingDesign, next = nil, nil, "specs"
	case 3:
		prop, specs, design = "done", "done", "ready"
		missingSpecs, missingDesign, missingTasks, next = nil, nil, []string{"design"}, "design"
	case 4:
		prop, specs, design, tasks = "done", "done", "done", "ready"
		missingSpecs, missingDesign, missingTasks, next = nil, nil, nil, "tasks"
	case 5:
		prop, specs, design, tasks = "done", "done", "done", "done"
		missingSpecs, missingDesign, missingTasks, next = nil, nil, nil, ""
	}
	ch := map[string]any{}
	for k, v := range c.change {
		ch[k] = v
	}
	ch["artifacts"] = []any{
		artifact("proposal", "proposal.md", prop, nil, nil),
		artifact("specs", "specs/**/*.md", specs, []string{"proposal"}, missingSpecs),
		artifact("design", "design.md", design, []string{"proposal"}, missingDesign),
		artifact("tasks", "tasks.md", tasks, []string{"specs", "design"}, missingTasks),
	}
	ch["isPlanningComplete"], ch["isComplete"] = c.stage == 5, c.stage == 5
	if next == "" {
		ch["nextSteps"] = []any{"All planning artifacts are complete. Run openspec instructions apply --change \"" + demoChange + "\" --json to inspect implementation progress."}
	} else {
		ch["nextSteps"] = []any{"Run openspec instructions " + next + " --change \"" + demoChange + "\" --json before writing that artifact."}
	}
	return ch
}

func (c *demoCLI) root() map[string]any { return map[string]any{"path": demoCwd, "source": "nearest"} }

func (c *demoCLI) Run(_ context.Context, dir string, args ...string) ([]byte, error) {
	if dir != demoCwd {
		c.t.Errorf("openspec ran in %q, want %q", dir, demoCwd)
	}
	active := c.stage > 0 && !c.archived
	switch strings.Join(args, " ") {
	case "--version":
		return []byte("2.2.0\n"), nil
	case "status --all --json":
		out := map[string]any{"changes": []any{}, "message": "No active changes.", "root": c.root()}
		if active {
			out = map[string]any{"changes": []any{c.status()}, "root": c.root()}
		}
		return json.MarshalIndent(out, "", "  ")
	case "list --json":
		changes := []any{}
		if active {
			total := 0
			if c.stage == 5 {
				total = demoTasks
			}
			// The CLI's own word; it does not reach the change.sync event.
			word := "no-tasks"
			switch {
			case total > 0 && c.done >= total:
				word = "complete"
			case total > 0:
				word = "in-progress"
			}
			changes = append(changes, map[string]any{"name": demoChange, "completedTasks": c.done, "totalTasks": total,
				"lastModified": c.now().UTC().Format("2006-01-02T15:04:05.000Z"), "status": word})
		}
		return json.MarshalIndent(map[string]any{"changes": changes, "root": c.root()}, "", "  ")
	}
	c.t.Errorf("unexpected openspec %q", args)
	return nil, &openspec.ExitError{Code: 1}
}

// listDirs lists the archive directory: the change once archived.
func (c *demoCLI) listDirs(dir string) ([]string, error) {
	if filepath.ToSlash(dir) != demoCwd+"/openspec/changes/archive" {
		c.t.Errorf("archive listing of %q", dir)
	}
	if c.archived {
		return []string{"2026-12-01-" + demoChange}, nil
	}
	return nil, nil
}
