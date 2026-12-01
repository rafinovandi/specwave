package claudecode

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// workflowPost returns the recorded Workflow PostToolUse fixture with its
// tool_response changed by set.
func workflowPost(t *testing.T, set func(resp map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(readFixture(t, "workflow-post-tool-use.json"), &m); err != nil {
		t.Fatal(err)
	}
	if set != nil {
		set(m["tool_response"].(map[string]any))
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// TestWorkflowRunFromToolResult covers spec "Workflow run recognised from the
// tool call" (FR-36): the Workflow PostToolUse gives a tool.post and a
// workflow.run with the run's ids, name and launch status.
func TestWorkflowRunFromToolResult(t *testing.T) {
	const errText = "Script check failed: unknown phase"
	tests := []struct {
		name    string
		capture bool
		set     func(resp map[string]any)
		want    map[string]any // nil: no workflow.run
	}{
		{name: "run launched (recorded)", capture: true, want: map[string]any{
			"run_id": "wf_db8d1c8f-5be", "task_id": "w3291yoy5", "name": "wf-two-phase", "status": "launched",
			"call_id": "toolu_013Vc58Fwu8hN95wZ1GcQMAu", "summary": "Spike: two phases, three agents, one parallel and one pipeline",
			"script_path": "/workspace/.claude/projects/-workspace-project/00000000-0000-4000-8000-000000000008/workflows/scripts/wf-two-phase-wf_db8d1c8f-5be.js",
		}},
		{name: "capture off keeps metadata, drops summary", capture: false, want: map[string]any{
			"run_id": "wf_db8d1c8f-5be", "task_id": "w3291yoy5", "name": "wf-two-phase", "status": "launched",
			"call_id":     "toolu_013Vc58Fwu8hN95wZ1GcQMAu",
			"script_path": "/workspace/.claude/projects/-workspace-project/00000000-0000-4000-8000-000000000008/workflows/scripts/wf-two-phase-wf_db8d1c8f-5be.js",
		}},
		{name: "script fails its check", capture: true, set: func(r map[string]any) { r["error"] = errText }, want: map[string]any{
			"status": "failed", "error": errText,
		}},
		{name: "error with capture off", capture: false, set: func(r map[string]any) { r["error"] = errText }, want: map[string]any{
			"status": "failed", "error_hash": testMAC(errText), "error_len": float64(len(errText)),
		}},
		{name: "remote launch", capture: true, set: func(r map[string]any) { r["status"] = "remote_launched" }, want: map[string]any{"status": "launched"}},
		{name: "unrecognised status", capture: true, set: func(r map[string]any) { r["status"] = "queued_somewhere" }, want: map[string]any{"status": "unknown"}},
		{name: "no status", capture: true, set: func(r map[string]any) { delete(r, "status") }, want: map[string]any{"status": "unknown"}},
		{name: "unknown harness fields", capture: true, set: func(r map[string]any) {
			r["phaseCount"] = 3
			r["labels"] = []any{"scout"}
		}, want: map[string]any{"run_id": "wf_db8d1c8f-5be", "status": "launched"}},
		{name: "relative script path dropped", capture: true, set: func(r map[string]any) { r["scriptPath"] = "scripts/x.js" }, want: map[string]any{"script_path": nil}},
		{name: "bad task id dropped", capture: true, set: func(r map[string]any) { r["taskId"] = "../t" }, want: map[string]any{"task_id": nil, "run_id": "wf_db8d1c8f-5be"}},
		{name: "no run id", capture: true, set: func(r map[string]any) { delete(r, "runId") }},
		{name: "unsafe run id", capture: true, set: func(r map[string]any) { r["runId"] = "../../etc" }},
		{name: "run id not a string", capture: true, set: func(r map[string]any) { r["runId"] = 7 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			evs := mustNormalize(t, newTest(tt.capture), workflowPost(t, tt.set), meta)
			if evs[0].Kind != event.KindToolPost {
				t.Fatalf("first event %s, want tool.post", evs[0].Kind)
			}
			if tt.want == nil {
				if len(evs) != 1 {
					t.Fatalf("got %d events, want only the tool.post: %s", len(evs), encode(t, evs))
				}
				return
			}
			if len(evs) != 2 || evs[1].Kind != event.KindWorkflowRun {
				t.Fatalf("want tool.post + workflow.run, got %s", encode(t, evs))
			}
			if err := evs[1].Validate(); err != nil {
				t.Fatal(err)
			}
			if evs[1].Agent.ID != event.MainAgentID || evs[1].RawRef != evs[0].RawRef {
				t.Errorf("workflow.run agent %q raw_ref %q, want main and the tool.post's", evs[1].Agent.ID, evs[1].RawRef)
			}
			p := payloadOf(t, evs[1])
			for k, v := range tt.want {
				if !reflect.DeepEqual(p[k], v) {
					t.Errorf("payload[%q] = %v, want %v (payload %s)", k, p[k], v, evs[1].Payload)
				}
			}
			if !tt.capture && p["summary"] != nil {
				t.Errorf("summary kept with capture off: %s", evs[1].Payload)
			}
			for _, k := range []string{"transcriptDir", "runId", "workflowName", "taskId"} {
				if strings.Contains(string(evs[1].Payload), `"`+k+`"`) {
					t.Errorf("harness key %q in payload %s", k, evs[1].Payload)
				}
			}
		})
	}
}

// A Workflow PreToolUse and PostToolUseFailure carry no run id: only the
// ordinary tool event.
func TestWorkflowOtherToolEvents(t *testing.T) {
	evs := mustNormalize(t, newTest(true), readFixture(t, "workflow-pre-tool-use.json"), meta)
	if len(evs) != 1 || evs[0].Kind != event.KindToolPre {
		t.Fatalf("pre: %s", encode(t, evs))
	}
	var m map[string]any
	if err := json.Unmarshal(workflowPost(t, nil), &m); err != nil {
		t.Fatal(err)
	}
	m["hook_event_name"] = "PostToolUseFailure"
	m["error"] = "interrupted"
	raw, _ := json.Marshal(m)
	evs = mustNormalize(t, newTest(true), raw, meta)
	if len(evs) != 1 || evs[0].Kind != event.KindToolFail {
		t.Fatalf("fail: %s", encode(t, evs))
	}
}

// TestWorkflowAgentStopExplicitLink: the workflow transcript path names the
// run (spike 3.2), so the stop carries workflow_run_id with an explicit
// link and keeps the path (FR-37).
func TestWorkflowAgentStopExplicitLink(t *testing.T) {
	for _, name := range []string{"workflow-subagent-stop.json", "workflow-subagent-stop-typed.json"} {
		t.Run(name, func(t *testing.T) {
			evs := mustNormalize(t, newTest(false), readFixture(t, name), meta)
			if len(evs) != 1 || evs[0].Kind != event.KindAgentStop {
				t.Fatalf("got %s", encode(t, evs))
			}
			p := payloadOf(t, evs[0])
			if p["workflow_link"] != "explicit" || p["workflow_run_id"] == nil || p["transcript_path"] == nil || p["transcript_rejected"] != nil {
				t.Errorf("payload %s", evs[0].Payload)
			}
		})
	}
	// A plain sub-agent's stop has no workflow keys.
	evs := mustNormalize(t, newTest(false), readFixture(t, "subagent-stop.json"), meta)
	if p := payloadOf(t, evs[0]); p["workflow_run_id"] != nil || p["workflow_link"] != nil {
		t.Errorf("plain stop: %s", evs[0].Payload)
	}
}

func TestWorkflowTranscript(t *testing.T) {
	const s, a = "sess-1", "a1"
	tests := []struct {
		path string
		run  string
		ok   bool
	}{
		{"/p/sess-1/subagents/workflows/wf_1/agent-a1.jsonl", "wf_1", true},
		{"/p/sess-1/subagents/agent-a1.jsonl", "", false},
		{"/p/sess-1/subagents/workflows/wf_1/agent-a2.jsonl", "", false},
		{"/p/sess-2/subagents/workflows/wf_1/agent-a1.jsonl", "", false},
		{"/p/sess-1/other/workflows/wf_1/agent-a1.jsonl", "", false},
		{"/p/sess-1/subagents/flows/wf_1/agent-a1.jsonl", "", false},
		{"/p/sess-1/subagents/workflows/../agent-a1.jsonl", "", false},
		{"/p/sess-1/subagents/workflows/wf_1/agent-a1.json", "", false},
		{"p/sess-1/subagents/workflows/wf_1/agent-a1.jsonl", "", false},
		{"/p/sess-1/subagents/workflows/.x/agent-a1.jsonl", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		run, ok := workflowTranscript(tt.path, s, a)
		if run != tt.run || ok != tt.ok {
			t.Errorf("workflowTranscript(%q) = %q, %v; want %q, %v", tt.path, run, ok, tt.run, tt.ok)
		}
	}
}

// TestWorkflowTaskIDs covers the background_tasks mapping (task 2.2): only
// entries of type workflow with a safe id, in order, capped.
func TestWorkflowTaskIDs(t *testing.T) {
	many := make([]string, 0, maxWorkflowTasks+5)
	for i := 0; i < maxWorkflowTasks+5; i++ {
		many = append(many, `{"id":"w`+strings.Repeat("x", i%5+1)+`","type":"workflow"}`)
	}
	tests := []struct {
		name string
		body string
		want []string // nil: key absent
		n    int      // with want nil and n > 0: only the length is checked
	}{
		{"absent", `{}`, nil, 0},
		{"empty", `{"background_tasks":[]}`, nil, 0},
		{"not an array", `{"background_tasks":{"id":"w1","type":"workflow"}}`, nil, 0},
		{"mixed", `{"background_tasks":[{"id":"a1","type":"subagent"},{"id":"w1","type":"workflow","status":"running"},7,"x",{"id":"w2","type":"workflow"}]}`, []string{"w1", "w2"}, 0},
		{"unsafe id", `{"background_tasks":[{"id":"../w","type":"workflow"},{"id":7,"type":"workflow"},{"type":"workflow"}]}`, nil, 0},
		{"capped", `{"background_tasks":[` + strings.Join(many, ",") + `]}`, nil, maxWorkflowTasks},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, ok := splitObject([]byte(tt.body))
			if !ok {
				t.Fatal("bad test body")
			}
			p := obj{}
			workflowTaskIDs(p, f)
			got, has := p[keyWorkflowTaskIDs].([]string)
			switch {
			case tt.n > 0:
				if len(got) != tt.n {
					t.Errorf("%d ids, want %d", len(got), tt.n)
				}
			case tt.want == nil:
				if has {
					t.Errorf("got %v, want no key", got)
				}
			default:
				if !reflect.DeepEqual(got, tt.want) {
					t.Errorf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestArrayElems(t *testing.T) {
	var got []string
	if !arrayElems([]byte(` [ 1 , "a" ,{"b":[2]} ] `), func(e []byte) bool { got = append(got, string(e)); return true }) {
		t.Fatal("not an array")
	}
	if want := []string{"1", `"a"`, `{"b":[2]}`}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if arrayElems([]byte(`{}`), func([]byte) bool { return true }) {
		t.Error("object read as array")
	}
	n := 0
	arrayElems([]byte(`[1,2,3]`), func([]byte) bool { n++; return n < 2 })
	if n != 2 {
		t.Errorf("stop: %d calls", n)
	}
}
