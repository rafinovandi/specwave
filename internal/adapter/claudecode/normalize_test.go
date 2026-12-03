package claudecode

import (
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/event"
)

// TestKindMapping is the "Event kind mapping" requirement over the recorded
// fixtures: kinds, note types, and attribution.
func TestKindMapping(t *testing.T) {
	tests := []struct {
		fixture string
		kinds   []event.Kind
		note    string // payload type of the first event, for notes
		agent   string
		typ     string
	}{
		{"session-start.json", []event.Kind{event.KindSessionStart}, "", "main", ""},
		{"session-start-interactive.json", []event.Kind{event.KindSessionStart}, "", "main", ""},
		{"session-end.json", []event.Kind{event.KindSessionEnd}, "", "main", ""},
		{"user-prompt-submit.json", []event.Kind{event.KindNote}, NoteUserPrompt, "main", ""},
		{"user-prompt-submit-task-notification.json", []event.Kind{event.KindNote}, NoteTaskNotification, "main", ""},
		{"user-prompt-expansion.json", []event.Kind{event.KindNote}, NoteSkill, "main", ""},
		{"pre-tool-use-agent.json", []event.Kind{event.KindToolPre}, "", "main", ""},
		{"pre-tool-use-bash-subagent.json", []event.Kind{event.KindToolPre}, "", "a66ac15846127ede3", "spike-a"},
		{"pre-tool-use-tool-search.json", []event.Kind{event.KindToolPre}, "", "main", ""},
		{"post-tool-use-agent.json", []event.Kind{event.KindToolPost}, "", "main", ""},
		{"post-tool-use-bash-subagent.json", []event.Kind{event.KindToolPost}, "", "a66ac15846127ede3", "spike-a"},
		{"post-tool-use-failure.json", []event.Kind{event.KindToolFail}, "", "main", ""},
		{"subagent-start.json", []event.Kind{event.KindAgentSpawn}, "", "a66ac15846127ede3", "spike-a"},
		{"subagent-stop.json", []event.Kind{event.KindAgentStop}, "", "a66ac15846127ede3", "spike-a"},
		{"task-created.json", []event.Kind{event.KindTaskCreated}, "", "main", ""},
		{"task-completed.json", []event.Kind{event.KindTaskCompleted}, "", "main", ""},
		{"permission-request.json", []event.Kind{event.KindApprovalRequest}, "", "main", ""},
		{"stop.json", []event.Kind{event.KindNote}, NoteTurnEnd, "main", ""},
		{"notification.json", []event.Kind{event.KindNote}, NoteNotification, "main", ""},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			evs := mustNormalize(t, newTest(true), readFixture(t, tt.fixture), meta)
			var kinds []event.Kind
			for _, e := range evs {
				kinds = append(kinds, e.Kind)
				if e.Harness != Harness || e.HarnessVersion != "2.1.332" {
					t.Errorf("harness = %q %q", e.Harness, e.HarnessVersion)
				}
				if e.Agent.ID != tt.agent || e.Agent.Type != tt.typ {
					t.Errorf("agent = %+v, want id %q type %q", e.Agent, tt.agent, tt.typ)
				}
				if e.Agent.ParentID != "" || e.Agent.ParentSource != "" {
					t.Errorf("adapter set a parent: %+v (correlator's job)", e.Agent)
				}
			}
			if !reflect.DeepEqual(kinds, tt.kinds) {
				t.Errorf("kinds = %v, want %v", kinds, tt.kinds)
			}
			if tt.note != "" {
				if got := payloadOf(t, evs[0])["type"]; got != tt.note {
					t.Errorf("note type = %v, want %s", got, tt.note)
				}
			}
		})
	}
}

// Spec scenario "Sub-agent start".
func TestSubagentStartScenario(t *testing.T) {
	evs := mustNormalize(t, newTest(true), readFixture(t, "subagent-start.json"), meta)
	if len(evs) != 1 || evs[0].Kind != event.KindAgentSpawn {
		t.Fatalf("got %v", evs)
	}
	if evs[0].Agent.ID != "a66ac15846127ede3" || evs[0].Agent.Type != "spike-a" {
		t.Errorf("agent = %+v", evs[0].Agent)
	}
	want := "/workspace/.claude/projects/-workspace-project/00000000-0000-4000-8000-000000000001/subagents/agent-a66ac15846127ede3.jsonl"
	if got := payloadOf(t, evs[0])["transcript_path"]; got != want {
		t.Errorf("transcript_path = %v, want %s", got, want)
	}
}

// Spec scenarios "Tool call inside a sub-agent" and "Tool call in the
// orchestrator" (FR-30).
func TestAgentAttribution(t *testing.T) {
	const pre = `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"ls"},"tool_use_id":"toolu_1"`
	tests := []struct {
		name, raw, id, typ string
	}{
		{"sub-agent", pre + `,"agent_id":"a1","agent_type":"backend-engineer"}`, "a1", "backend-engineer"},
		{"orchestrator", pre + `}`, "main", ""},
		{"orchestrator, agent_id null", pre + `,"agent_id":null}`, "main", ""},
		{"orchestrator started with --agent", pre + `,"agent_type":"planner"}`, "main", "planner"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, capture := range []bool{true, false} {
				evs := mustNormalize(t, newTest(capture), []byte(tt.raw), meta)
				if len(evs) != 1 || evs[0].Kind != event.KindToolPre {
					t.Fatalf("got %v", evs)
				}
				if evs[0].Agent.ID != tt.id || evs[0].Agent.Type != tt.typ {
					t.Errorf("agent = %+v, want %q %q", evs[0].Agent, tt.id, tt.typ)
				}
			}
		})
	}
}

// Spec scenario "Unknown event name" (FR-13), at adapter level.
func TestUnknownEvent(t *testing.T) {
	raw := []byte(`{"session_id":"s1","hook_event_name":"FutureEvent","cwd":"/w","novel":{"x":[1,2]}}`)
	evs, err := newTest(true).Normalize(raw, meta)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 || evs[0].Kind != event.KindNote {
		t.Fatalf("got %v", evs)
	}
	if err := evs[0].Validate(); err != nil {
		t.Fatal(err)
	}
	p := payloadOf(t, evs[0])
	if p["type"] != NoteUnknownEvent || p["event"] != "FutureEvent" {
		t.Errorf("payload = %v", p)
	}
	var want, got any
	_ = json.Unmarshal(raw, &want)
	b, _ := json.Marshal(p["raw"])
	_ = json.Unmarshal(b, &got)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("raw = %v, want the payload %v", got, want)
	}
	if evs[0].SessionID != "s1" || evs[0].Agent.ID != "main" || evs[0].RawRef[:len("hook:FutureEvent#")] != "hook:FutureEvent#" {
		t.Errorf("event = %+v", evs[0])
	}

	// Capture off: hash, length, and key names, no values.
	off := mustNormalize(t, newTest(false), raw, meta)
	p = payloadOf(t, off[0])
	if _, ok := p["raw"]; ok {
		t.Errorf("capture off kept raw: %v", p)
	}
	if p["raw_hash"] == nil || p["raw_len"] == nil || !reflect.DeepEqual(p["keys"], []any{"cwd", "hook_event_name", "novel", "session_id"}) {
		t.Errorf("payload = %v", p)
	}
	if strings.Contains(string(off[0].Payload), `"/w"`) {
		t.Errorf("capture off leaked a value: %s", off[0].Payload)
	}

	// Worktree events are not mapped yet (add-worktree-labels): notes too.
	for _, name := range []string{"WorktreeCreate", "WorktreeRemove", "PreCompact", "", "pre_tool_use", "preToolUse"} {
		raw := withFields(t, raw, map[string]any{"hook_event_name": name})
		evs := mustNormalize(t, newTest(true), raw, meta)
		if len(evs) != 1 || evs[0].Kind != event.KindNote || payloadOf(t, evs[0])["type"] != NoteUnknownEvent {
			t.Errorf("%q: got %v", name, evs)
		}
	}
	// A hook_event_name that is not a string, and a hostile name.
	for _, raw := range []string{
		`{"session_id":"s1","hook_event_name":7}`,
		`{"session_id":"s1"}`,
		`{"session_id":"s1","hook_event_name":"Evil\nName\u2028` + strings.Repeat("x", 300) + `"}`,
	} {
		evs := mustNormalize(t, newTest(true), []byte(raw), meta)
		p := payloadOf(t, evs[0])
		if p["type"] != NoteUnknownEvent {
			t.Errorf("%s: %v", raw, p)
		}
		if name, _ := p["event"].(string); strings.ContainsAny(name, "\n\u2028") || len(name) > event.MaxIdentLen {
			t.Errorf("event name not sanitised: %q", name)
		}
		if !strings.HasPrefix(evs[0].RawRef, "hook:unknown#") {
			t.Errorf("raw_ref = %q", evs[0].RawRef)
		}
	}
}

// Spec scenario "Extra fields": unknown fields change nothing but raw_ref.
func TestExtraFields(t *testing.T) {
	extra := map[string]any{
		"future_field":    map[string]any{"nested": []int{1, 2}},
		"another_one":     "value",
		"effort":          map[string]any{"level": "max", "new": true},
		"scratchpad_dir":  "/tmp/x",
		"background_more": nil,
	}
	for _, f := range versionFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			for _, capture := range []bool{true, false} {
				base := mustNormalize(t, newTest(capture), f.data, meta)
				more := mustNormalize(t, newTest(capture), withFields(t, f.data, extra), meta)
				if len(base) != len(more) {
					t.Fatalf("event count %d vs %d", len(base), len(more))
				}
				for i := range base {
					b, m := base[i], more[i]
					if m.RawRef == b.RawRef {
						t.Errorf("raw_ref should reference the new body")
					}
					b.RawRef, m.RawRef = "", ""
					if b.Kind == event.KindNote && (payloadOf(t, b)["raw"] != nil || payloadOf(t, b)["raw_hash"] != nil) {
						continue // notes that carry the raw body differ by design
					}
					if !reflect.DeepEqual(b, m) {
						t.Errorf("event %d changed:\n%s\n%s", i, encode(t, []event.Event{b}), encode(t, []event.Event{m}))
					}
				}
			}
		})
	}
}

// Spec scenario "Truncated body" and other malformed input.
func TestMalformed(t *testing.T) {
	tests := []struct {
		name, raw, reason string
	}{
		{"truncated", `{"hook_event_name":`, "invalid JSON"},
		{"empty", ``, "invalid JSON"},
		{"not JSON", `hello`, "invalid JSON"},
		{"trailing garbage", `{"hook_event_name":"Stop"} x`, "invalid JSON"},
		{"null", `null`, "not a JSON object"},
		{"array", `[{"hook_event_name":"Stop"}]`, "not a JSON object"},
		{"number", `42`, "not a JSON object"},
		{"string", `"x"`, "not a JSON object"},
		{"invalid UTF-8", "{\"a\":\"\xff\"", "invalid JSON"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, capture := range []bool{true, false} {
				evs := mustNormalize(t, newTest(capture), []byte(tt.raw), meta)
				if len(evs) != 1 || evs[0].Kind != event.KindNote {
					t.Fatalf("got %v", evs)
				}
				p := payloadOf(t, evs[0])
				if p["type"] != NoteDecodeError || p["error"] != tt.reason {
					t.Errorf("payload = %v", p)
				}
				if p["raw_len"] != float64(len(tt.raw)) || p["raw_hash"] != testMAC(tt.raw) {
					t.Errorf("raw_len/raw_hash = %v %v", p["raw_len"], p["raw_hash"])
				}
				_, hasText := p["raw_text"]
				if hasText != (capture && tt.raw != "") {
					t.Errorf("capture %v: raw_text present = %v", capture, hasText)
				}
				if evs[0].SessionID != UnknownSession || evs[0].Agent.ID != "main" || !strings.HasPrefix(evs[0].RawRef, "hook:unknown#") {
					t.Errorf("event = %+v", evs[0])
				}
			}
		})
	}

	// A huge malformed body keeps a bounded raw_text.
	big := append([]byte(`{"x":"`), make([]byte, 3*MaxContent)...)
	evs := mustNormalize(t, newTest(true), big, meta)
	p := payloadOf(t, evs[0])
	enc, _ := json.Marshal(p["raw_text"])
	if p["raw_truncated"] != true || len(enc)-2 > MaxContent || len(enc)-2 < MaxContent-6 {
		t.Errorf("raw_truncated = %v, raw_text encoded len %d", p["raw_truncated"], len(enc)-2)
	}
}

// TestInvalidIdentifiers: ids that cannot name a path become notes, never
// events attributed to the wrong agent or session.
func TestInvalidIdentifiers(t *testing.T) {
	tests := []struct {
		name, raw, field, session string
	}{
		{"no session_id", `{"hook_event_name":"Stop"}`, "session_id", UnknownSession},
		{"traversal session_id", `{"session_id":"../../etc","hook_event_name":"Stop"}`, "session_id", UnknownSession},
		{"flag session_id", `{"session_id":"-rf","hook_event_name":"Stop"}`, "session_id", UnknownSession},
		{"numeric session_id", `{"session_id":7,"hook_event_name":"Stop"}`, "session_id", UnknownSession},
		{"long session_id", `{"session_id":"` + strings.Repeat("a", 129) + `","hook_event_name":"Stop"}`, "session_id", UnknownSession},
		{"agent_id main", `{"session_id":"s1","agent_id":"main","agent_type":"x","hook_event_name":"PreToolUse"}`, "agent_id", "s1"},
		{"agent_id traversal", `{"session_id":"s1","agent_id":"../a","hook_event_name":"PreToolUse"}`, "agent_id", "s1"},
		{"agent_id number", `{"session_id":"s1","agent_id":12,"hook_event_name":"PreToolUse"}`, "agent_id", "s1"},
		{"agent_id empty", `{"session_id":"s1","agent_id":"","hook_event_name":"PreToolUse"}`, "agent_id", "s1"},
		{"SubagentStart without agent_id", `{"session_id":"s1","hook_event_name":"SubagentStart"}`, "agent_id", "s1"},
		{"SubagentStop without agent_id", `{"session_id":"s1","hook_event_name":"SubagentStop"}`, "agent_id", "s1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, capture := range []bool{true, false} {
				evs := mustNormalize(t, newTest(capture), []byte(tt.raw), meta)
				if len(evs) != 1 || evs[0].Kind != event.KindNote {
					t.Fatalf("got %v", evs)
				}
				p := payloadOf(t, evs[0])
				if p["type"] != NoteInvalidIdentifier || p["field"] != tt.field {
					t.Errorf("payload = %v", p)
				}
				if evs[0].SessionID != tt.session || evs[0].Agent != (event.Agent{ID: "main"}) {
					t.Errorf("event = %+v", evs[0])
				}
				if capture && p["raw"] == nil || !capture && p["raw_hash"] == nil {
					t.Errorf("capture %v: payload = %v", capture, p)
				}
			}
		})
	}
}

// Spec scenario "Old harness" (FR-14) and the boundary.
func TestHarnessVersion(t *testing.T) {
	start := readFixture(t, "session-start.json")
	tests := []struct {
		hint, want string
		warn       bool
	}{
		{"2.1.300", "2.1.300", true},
		{"2.1.306", "2.1.306", true},
		{"2.0.999", "2.0.999", true},
		{"1.9.400", "1.9.400", true},
		{"2.1.307", "2.1.307", false},
		{"2.1.332", "2.1.332", false},
		{"2.2.0", "2.2.0", false},
		{"3.0.0", "3.0.0", false},
		{"2.1.332 (Claude Code)", "2.1.332", false},
		{"2.1.300 (Claude Code)", "2.1.300", true},
		{"", "", false},
		{"garbage", "", false},
		{"2.1", "", false},
		{"2.1.x", "", false},
		{"2.1.3000000", "", false},
		{"v2.1.332", "", false},
		{"2.1.-1", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.hint, func(t *testing.T) {
			evs := mustNormalize(t, newTest(true), start, adapter.Meta{Now: fixedNow, HarnessVersion: tt.hint})
			if evs[0].Kind != event.KindSessionStart || evs[0].HarnessVersion != tt.want {
				t.Errorf("first event %s version %q, want session.start %q", evs[0].Kind, evs[0].HarnessVersion, tt.want)
			}
			if got := len(evs) == 2; got != tt.warn {
				t.Fatalf("warning = %v, want %v: %v", got, tt.warn, evs)
			}
			if tt.warn {
				p := payloadOf(t, evs[1])
				if evs[1].Kind != event.KindNote || p["type"] != NoteVersionWarning || p["min_version"] != "2.1.307" || p["harness_version"] != tt.want {
					t.Errorf("warning = %v", p)
				}
				if evs[1].ID <= evs[0].ID || !evs[1].TS.Equal(evs[0].TS) {
					t.Errorf("warning id/ts not after the start: %s %s", evs[0].ID, evs[1].ID)
				}
			}
		})
	}
	// Only SessionStart warns; other events carry the version they are given.
	evs := mustNormalize(t, newTest(true), readFixture(t, "stop.json"), adapter.Meta{Now: fixedNow, HarnessVersion: "2.1.300"})
	if len(evs) != 1 || evs[0].HarnessVersion != "2.1.300" {
		t.Errorf("stop: %v", evs)
	}
}

func TestVersionFromAgentEnv(t *testing.T) {
	tests := map[string]string{
		"claude-code_2-1-332_harness": "2.1.332",
		"claude-code_2-1-332_agent":   "2.1.332",
		"claude-code_2-1-300":         "2.1.300",
		"claude-code_2-1_harness":     "",
		"claude-code_2-1-x_harness":   "",
		"claude-code_":                "",
		"codex_1-2-3_harness":         "",
		"":                            "",
		"claude-code_2-1-332 2_x":     "",
	}
	for in, want := range tests {
		if got := VersionFromAgentEnv(in); got != want {
			t.Errorf("VersionFromAgentEnv(%q) = %q, want %q", in, got, want)
		}
	}
}

// Spec scenario "Capture disabled".
func TestCaptureDisabledAgentPrompt(t *testing.T) {
	raw := readFixture(t, "pre-tool-use-agent.json")
	const prompt = "Run `echo alpha-1`, then `echo alpha-2`, with Bash, one call at a time, then report."
	evs := mustNormalize(t, newTest(false), raw, meta)
	p := payloadOf(t, evs[0])
	if p["prompt_hash"] != testMAC(prompt) || p["prompt_len"] != float64(len(prompt)) {
		t.Errorf("prompt_hash/len = %v %v", p["prompt_hash"], p["prompt_len"])
	}
	if strings.Contains(string(evs[0].Payload), "alpha") || p["prompt"] != nil || p["input"] != nil {
		t.Errorf("prompt text kept: %s", evs[0].Payload)
	}
	if p["tool"] != "Agent" || p["summary"] != "Agent" || p["child_type"] != "spike-a" || p["call_id"] != "toolu_013bzrgzm9zGTTQLdZrtHkid" {
		t.Errorf("metadata lost: %v", p)
	}
	// Capture on keeps the same hash, so correlation works in both modes.
	on := payloadOf(t, mustNormalize(t, newTest(true), raw, meta)[0])
	if on["prompt_hash"] != p["prompt_hash"] || on["summary"] != "Spike A echo run" {
		t.Errorf("capture on: %v", on)
	}
}

// contentKeys are the payload subtrees that hold user, model, or tool
// content in Claude Code hook input.
var contentKeys = []string{"prompt", "tool_input", "tool_response", "last_assistant_message", "error", "task_subject", "task_description", "message", "command_args"}

// keptKeys are content-tree keys whose values are metadata the adapter keeps
// with capture off.
// The Workflow keys (runId, taskId, workflowName, scriptPath, and the
// Workflow tool_input name, which is the workflow's name) are run metadata
// (add-workflow-runs, workflow.go).
var keptKeys = map[string]bool{"subagent_type": true, "agentId": true, "agentType": true, "status": true, "run_in_background": true,
	"runId": true, "taskId": true, "workflowName": true, "scriptPath": true, "name": true}

// TestCaptureOffLeaksNothing: with capture off, no content string of any
// fixture appears anywhere in the encoded events.
func TestCaptureOffLeaksNothing(t *testing.T) {
	for _, f := range versionFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			var top map[string]any
			if err := json.Unmarshal(f.data, &top); err != nil {
				t.Fatal(err)
			}
			var leaves []string
			for _, k := range contentKeys {
				collect(top[k], "", &leaves)
			}
			out := encode(t, mustNormalize(t, newTest(false), f.data, meta))
			cwd, _ := top["cwd"].(string)
			for _, s := range leaves {
				// cwd is metadata kept with capture off (FR-75); a tool
				// output that only repeats it (pwd) leaks nothing new.
				if len(s) < 6 || strings.TrimSpace(s) == cwd {
					continue
				}
				js, _ := json.Marshal(s)
				if strings.Contains(out, string(js[1:len(js)-1])) {
					t.Errorf("content %q leaked:\n%s", s, out)
				}
			}
			for _, marker := range []string{"alpha-1", "SPIKE-", "probe task", "fixture probe", "touch probe", "Exit code", "needs your permission", "/rec:probe"} {
				if strings.Contains(out, marker) {
					t.Errorf("marker %q leaked:\n%s", marker, out)
				}
			}
		})
	}
}

func collect(v any, key string, out *[]string) {
	switch x := v.(type) {
	case string:
		if !keptKeys[key] {
			*out = append(*out, x)
		}
	case map[string]any:
		for k, y := range x {
			collect(y, k, out)
		}
	case []any:
		for _, y := range x {
			collect(y, key, out)
		}
	}
}

// TestTaskNotification: a background agent's result arrives as a
// UserPromptSubmit; it is not user input (RESEARCH §5.8).
func TestTaskNotification(t *testing.T) {
	raw := readFixture(t, "user-prompt-submit-task-notification.json")
	p := payloadOf(t, mustNormalize(t, newTest(true), raw, meta)[0])
	if p["type"] != NoteTaskNotification || p["child_id"] != "a0e627dedb25ceb01" || p["call_id"] != "toolu_014ySvM2jt6GPn31J6Aefe6z" || p["status"] != "completed" {
		t.Errorf("payload = %v", p)
	}
	if p["summary"] != `Agent "Spike agent A echo task" finished` || !strings.HasPrefix(p["text"].(string), "Hook notes, quoted verbatim") || strings.Contains(p["text"].(string), "</result>") {
		t.Errorf("summary/text = %q / %.80q", p["summary"], p["text"])
	}
	if p["prompt"] != nil || p["prompt_hash"] != nil {
		t.Errorf("task notification treated as a prompt: %v", p)
	}
	off := payloadOf(t, mustNormalize(t, newTest(false), raw, meta)[0])
	if off["summary"] != nil || off["text"] != nil || off["text_hash"] == nil || off["child_id"] != "a0e627dedb25ceb01" {
		t.Errorf("capture off: %v", off)
	}

	parse := []struct {
		in string
		ok bool
		tn taskNotification
	}{
		{"<task-notification><task-id>a1</task-id><status>failed</status></task-notification>", true, taskNotification{taskID: "a1", status: "failed"}},
		{"  <task-notification>\n<tool-use-id> t1 </tool-use-id><result>x</result><result>y</result></task-notification>\n", true, taskNotification{callID: "t1", result: "x</result><result>y"}},
		{"<task-notification><result>has <status>fake</status></result><status>completed</status></task-notification>", true, taskNotification{status: "completed", result: "has <status>fake</status>"}},
		{"<task-notification><task-id>unterminated</task-notification>", true, taskNotification{}},
		{"<task-notification></task-notification>", true, taskNotification{}},
		{"please read <task-notification></task-notification>", false, taskNotification{}},
		{"<task-notification>no close<status>failed</status>", true, taskNotification{status: "failed"}},
		{"<task-notification>", true, taskNotification{}},
		{"<task-notification><status>completed</status><result>quoted </task-notification> and <task-notification><status>fake</status></result></task-notification>", true, taskNotification{status: "completed", result: "quoted </task-notification> and <task-notification><status>fake</status>"}},
		{"<task-notification><status>completed</status></task-notification><task-notification><status>failed</status></task-notification>", true, taskNotification{}},
		{"", false, taskNotification{}},
	}
	for _, tt := range parse {
		tn, ok := parseTaskNotification(tt.in)
		if ok != tt.ok || tn != tt.tn {
			t.Errorf("parse(%q) = %+v %v, want %+v %v", tt.in, tn, ok, tt.tn, tt.ok)
		}
	}
	// A typed prompt that only mentions the tag stays a user prompt.
	user := withFields(t, raw, map[string]any{"prompt": "what is a <task-notification>?"})
	if p := payloadOf(t, mustNormalize(t, newTest(true), user, meta)[0]); p["type"] != NoteUserPrompt {
		t.Errorf("got %v", p)
	}
	// An invalid task id is dropped, not passed on as an agent id.
	bad := withFields(t, raw, map[string]any{"prompt": "<task-notification><task-id>../x</task-id></task-notification>"})
	if p := payloadOf(t, mustNormalize(t, newTest(true), bad, meta)[0]); p["child_id"] != nil {
		t.Errorf("got %v", p)
	}
}

// TestBackgroundAgentPost: the Agent tool.post of a background agent arrives
// at launch with status async_launched.
func TestBackgroundAgentPost(t *testing.T) {
	p := payloadOf(t, mustNormalize(t, newTest(false), readFixture(t, "post-tool-use-agent-background.json"), meta)[0])
	if p["status"] != "async_launched" || p["background"] != true || p["child_id"] != "a0e627dedb25ceb01" || p["child_type"] != "spike-a" || p["duration_ms"] != float64(7) {
		t.Errorf("payload = %v", p)
	}
	fg := payloadOf(t, mustNormalize(t, newTest(false), readFixture(t, "post-tool-use-agent.json"), meta)[0])
	if fg["status"] != "completed" || fg["background"] != false || fg["child_id"] != "a66ac15846127ede3" || fg["output_hash"] == nil {
		t.Errorf("foreground payload = %v", fg)
	}
}

func TestPermissionRequest(t *testing.T) {
	raw := readFixture(t, "permission-request.json")
	e := mustNormalize(t, newTest(true), raw, meta)[0]
	p := payloadOf(t, e)
	if e.Kind != event.KindApprovalRequest || p["request_id"] != e.ID || p["tool"] != "Bash" || p["command"] != "touch probe.txt" || p["summary"] != "touch probe.txt" {
		t.Errorf("event %s payload %v", e.Kind, p)
	}
	if p["call_id"] != nil || p["input"] == nil {
		t.Errorf("payload = %v (PermissionRequest has no tool_use_id)", p)
	}
	off := mustNormalize(t, newTest(false), raw, meta)[0]
	p = payloadOf(t, off)
	if p["command"] != nil || p["command_hash"] != testMAC("touch probe.txt") || p["input_hash"] == nil || p["summary"] != "Bash" {
		t.Errorf("capture off payload %v", p)
	}
	if strings.Contains(string(off.Payload), "/workspace/project") {
		t.Errorf("permission suggestions leaked: %s", off.Payload)
	}
}

func TestToolFailure(t *testing.T) {
	p := payloadOf(t, mustNormalize(t, newTest(true), readFixture(t, "post-tool-use-failure.json"), meta)[0])
	if p["error"] != "Exit code 1" || p["interrupted"] != false || p["duration_ms"] != float64(660) || p["summary"] != "false" {
		t.Errorf("payload = %v", p)
	}
}

func TestSummary(t *testing.T) {
	a := newTest(true)
	tests := []struct {
		tool, input, want string
	}{
		{"Bash", `{"command":"  \n go test ./...\n echo done","description":"Run tests"}`, "go test ./..."},
		{"Edit", `{"file_path":"/w/main.go","old_string":"a","new_string":"b"}`, "/w/main.go"},
		{"Grep", `{"pattern":"TODO","path":"/w"}`, "TODO"},
		{"LS", `{"path":"/w"}`, "/w"},
		{"WebFetch", `{"url":"https://example.com","prompt":"x"}`, "https://example.com"},
		{"ToolSearch", `{"query":"select:TaskCreate"}`, "select:TaskCreate"},
		{"Agent", `{"description":"Write tests","prompt":"p","subagent_type":"qa"}`, "Write tests"},
		{"Agent", `{"prompt":"p","subagent_type":"qa"}`, "qa"},
		{"TaskCreate", `{"subject":"s"}`, "TaskCreate"},
		{"Bash", `{"command":7}`, "Bash"},
		{"Bash", `"not an object"`, "Bash"},
		{"Bash", `{"command":"a\u0007b\u001b[31m\u2028c"}`, "ab[31mc"},
		{"Bash", `{"command":"` + strings.Repeat("é", 300) + `"}`, strings.Repeat("é", maxSummary)},
		{"", `{}`, ""},
	}
	for _, tt := range tests {
		raw := `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"` + tt.tool + `","tool_input":` + tt.input + `}`
		p := payloadOf(t, mustNormalize(t, a, []byte(raw), meta)[0])
		got, _ := p["summary"].(string)
		if got != tt.want {
			t.Errorf("%s %s: summary = %q, want %q", tt.tool, tt.input, got, tt.want)
		}
	}
}

func TestTimestampAndIDs(t *testing.T) {
	raw := readFixture(t, "stop.json")
	e := mustNormalize(t, newTest(true), raw, meta)[0]
	if want := fixedNow.Truncate(time.Millisecond); !e.TS.Equal(want) || e.TS.Location() != time.UTC || e.TS.Nanosecond()%int(time.Millisecond) != 0 {
		t.Errorf("ts = %v, want %v in UTC", e.TS, want)
	}
	local := time.Date(2026, 11, 28, 10, 0, 0, 123456789, time.FixedZone("WIB", 7*3600))
	e = mustNormalize(t, newTest(true), raw, adapter.Meta{Now: local})[0]
	if e.TS.Location() != time.UTC || !e.TS.Equal(local.Truncate(time.Millisecond)) {
		t.Errorf("ts = %v", e.TS)
	}
	before := time.Now().Add(-time.Second)
	a := New(Options{CaptureContent: true, HashKey: testKey})
	e1 := mustNormalize(t, a, raw, adapter.Meta{})[0]
	e2 := mustNormalize(t, a, raw, adapter.Meta{})[0]
	if e1.TS.Before(before) || e1.TS.After(time.Now()) || !event.ValidID(e1.ID) || e2.ID <= e1.ID {
		t.Errorf("zero Now / default ids: %v %s %s", e1.TS, e1.ID, e2.ID)
	}
	if e1.HarnessVersion != "" {
		t.Errorf("version without a hint: %q", e1.HarnessVersion)
	}
	if !strings.HasPrefix(e1.RawRef, "hook:Stop#") || len(e1.RawRef) != len("hook:Stop#")+16 || e1.RawRef[len("hook:Stop#"):] != testMAC(string(raw))[:16] {
		t.Errorf("raw_ref = %q", e1.RawRef)
	}
}

// TestInvalidEventGuard: if an event would fail Validate (here a broken id
// generator), it becomes a valid note instead.
func TestInvalidEventGuard(t *testing.T) {
	a := New(Options{CaptureContent: true, NewID: func() string { return "not-a-ulid" }})
	evs := mustNormalize(t, a, readFixture(t, "subagent-start.json"), meta)
	p := payloadOf(t, evs[0])
	if evs[0].Kind != event.KindNote || p["type"] != "invalid_event" || !strings.Contains(p["error"].(string), "id") {
		t.Errorf("got %s %v", evs[0].Kind, p)
	}
	if evs[0].Agent != (event.Agent{ID: "main"}) || evs[0].SessionID != "00000000-0000-4000-8000-000000000001" {
		t.Errorf("event = %+v", evs[0])
	}
}

func TestTranscriptPath(t *testing.T) {
	a := New(Options{})
	var stop map[string]any
	if err := json.Unmarshal(readFixture(t, "subagent-stop.json"), &stop); err != nil {
		t.Fatal(err)
	}
	sid, aid, hint := stop["session_id"].(string), stop["agent_id"].(string), stop["transcript_path"].(string)
	if got := a.TranscriptPath(sid, aid, hint); got != stop["agent_transcript_path"] {
		t.Errorf("TranscriptPath = %q, recorded %q", got, stop["agent_transcript_path"])
	}
	tests := []struct {
		sid, aid, hint, want string
	}{
		{sid, "main", hint, hint},
		{sid, "", hint, hint},
		{sid, "../x", hint, ""},
		{"../s", aid, hint, ""},
		{"other-session", aid, hint, ""},
		{sid, aid, "relative/" + sid + ".jsonl", ""},
		{sid, aid, "/w/" + sid + ".json", ""},
		{sid, aid, "", ""},
	}
	for _, tt := range tests {
		if got := a.TranscriptPath(tt.sid, tt.aid, tt.hint); got != tt.want {
			t.Errorf("TranscriptPath(%q, %q, %q) = %q, want %q", tt.sid, tt.aid, tt.hint, got, tt.want)
		}
	}
}

func TestFieldAccessors(t *testing.T) {
	f, ok := decodeObject([]byte(`{"s":"x","n":12,"f":12.9,"big":1e300,"neg":-3,"b":true,"nb":null,"arr":[1,2],"o":{"k":"v"},"bad":"x"}`))
	if !ok {
		t.Fatal("decode")
	}
	if f.str("s") != "x" || f.str("n") != "" || f.str("missing") != "" {
		t.Error("str")
	}
	if *f.int64p("n") != 12 || *f.int64p("f") != 12 || *f.int64p("neg") != -3 || f.int64p("big") != nil || f.int64p("s") != nil || f.int64p("missing") != nil {
		t.Error("int64p")
	}
	if *f.boolp("b") != true || f.boolp("nb") != nil || f.boolp("s") != nil || f.boolp("missing") != nil {
		t.Error("boolp")
	}
	if *f.count("arr") != 2 || f.count("o") != nil || f.count("nb") != nil || f.count("missing") != nil {
		t.Error("count")
	}
	if f.obj("o").str("k") != "v" || f.obj("arr") != nil || f.obj("missing") != nil {
		t.Error("obj")
	}
	if f.present("nb") || !f.present("s") || f.raw("nb") != nil || f.raw("missing") != nil {
		t.Error("present/raw")
	}
	if _, ok := decodeObject([]byte(`null`)); ok {
		t.Error("null decoded as an object")
	}
}

// TestConcurrentNormalize runs one adapter from many goroutines (the
// handler calls it concurrently); -race checks it.
func TestConcurrentNormalize(t *testing.T) {
	a := New(Options{CaptureContent: true, HashKey: testKey})
	fs := versionFixtures(t)
	var wg sync.WaitGroup
	ids := make(chan string, 16*len(fs))
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, f := range fs {
				evs, err := a.Normalize(f.data, adapter.Meta{})
				if err != nil {
					t.Error(err)
					return
				}
				ids <- evs[0].ID
			}
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[string]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate id %s", id)
		}
		seen[id] = true
	}
}
