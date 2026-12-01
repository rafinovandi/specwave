package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
)

// TestWorkflowHookIngest runs the recorded workflow payloads through the real
// hook handler and pipeline (add-workflow-runs, FR-36, FR-37). Spec "No hook
// response change": a Workflow PreToolUse and PostToolUse get 200 with {},
// the same as a Bash hook, and nothing else (no updatedInput, continue or
// permission decision). The workflow.run event reaches the log and the
// projection lists the run.
func TestWorkflowHookIngest(t *testing.T) {
	it := newIngestT(t, nil)
	assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "pre-tool-use-bash-subagent.json"), nil), "{}")
	for _, name := range []string{
		"workflow-pre-tool-use.json", "workflow-post-tool-use.json", "workflow-stop-background-tasks.json",
		"workflow-subagent-start.json", "workflow-pre-tool-use-bash-agent.json", "workflow-subagent-stop.json",
		"workflow-user-prompt-submit-task-notification.json",
	} {
		assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, name), nil), "{}")
	}
	evs := it.logs(t)["00000000-0000-4000-8000-000000000008"]
	var runs []map[string]any
	for _, e := range evs {
		if e.Kind != event.KindWorkflowRun {
			continue
		}
		if err := e.Validate(); err != nil {
			t.Errorf("logged workflow.run invalid: %v", err)
		}
		var p map[string]any
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatal(err)
		}
		runs = append(runs, p)
	}
	if len(runs) != 2 || runs[0]["status"] != "launched" || runs[1]["status"] != "done" || runs[0]["run_id"] != "wf_db8d1c8f-5be" {
		t.Fatalf("workflow.run events %v, want launched then done for wf_db8d1c8f-5be", runs)
	}
	st := project.Fold(evs)
	w := st.Workflows["wf_db8d1c8f-5be"]
	if w == nil || w.Status != project.WorkflowDone || w.Name != "wf-two-phase" {
		t.Fatalf("projected run %+v", w)
	}
	a := st.Agents["a94394f3f79d9babe"]
	if a == nil || a.WorkflowRun != "wf_db8d1c8f-5be" || a.WorkflowLink != "explicit" {
		t.Fatalf("agent link %+v", a)
	}
}

// TestWorkflowHookFailOpen_NFR05 is the fake harness for the fields the
// workflow mapping reads (add-workflow-runs stage 3, NFR-05, FR-12): recorded
// Workflow, Stop and SubagentStop payloads with those fields malformed, and a
// truncated Workflow PostToolUse, each get 200 with {} from the real handler.
// No malformed result becomes a run, no malformed transcript path becomes a
// run link, no malformed background task becomes a workflow task id, and
// every logged event is valid.
func TestWorkflowHookFailOpen_NFR05(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000008"
	const recorded = "a94394f3f79d9babe" // the recorded workflow agent; its transcript path names wf_db8d1c8f-5be
	edit := func(name string, set func(m map[string]any)) []byte {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(fixture(t, name), &m); err != nil {
			t.Fatal(err)
		}
		set(m)
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	resp := func(set func(r map[string]any)) func(m map[string]any) {
		return func(m map[string]any) { set(m["tool_response"].(map[string]any)) }
	}
	// A SubagentStop of agent id whose transcript path is dir + "/agent-<id>.jsonl".
	stopAt := func(id, dir string) []byte {
		return edit("workflow-subagent-stop.json", func(m map[string]any) {
			m["agent_id"] = id
			m["agent_transcript_path"] = dir + "/agent-" + id + ".jsonl"
		})
	}
	base := "/workspace/.claude/projects/-workspace-project/"
	post := fixture(t, "workflow-post-tool-use.json")
	cases := []struct {
		name string
		body []byte
	}{
		{"tool_response not an object", edit("workflow-post-tool-use.json", func(m map[string]any) { m["tool_response"] = "async_launched" })},
		{"tool_response fields of the wrong type", edit("workflow-post-tool-use.json", resp(func(r map[string]any) {
			r["runId"], r["taskId"], r["workflowName"], r["status"], r["error"], r["scriptPath"], r["summary"] = 7, []any{}, map[string]any{"a": 1}, false, 3, 9, nil
		}))},
		{"unsafe run id", edit("workflow-post-tool-use.json", resp(func(r map[string]any) { r["runId"] = "../../etc/passwd" }))},
		{"run id too long", edit("workflow-post-tool-use.json", resp(func(r map[string]any) { r["runId"] = strings.Repeat("w", 200) }))},
		{"truncated Workflow PostToolUse", post[:len(post)/2]},
		{"background_tasks not an array", edit("workflow-stop-background-tasks.json", func(m map[string]any) { m["background_tasks"] = "workflow" })},
		{"background_tasks entries of the wrong type", edit("workflow-subagent-stop.json", func(m map[string]any) {
			m["background_tasks"] = []any{map[string]any{"type": "workflow", "id": map[string]any{}}, 7, nil, map[string]any{"type": 5, "id": "w1"}}
		})},
		{"workflow transcript path leaving the session", stopAt("abadpath0001", base+session+"/subagents/workflows/../../../../etc")},
		{"workflow transcript path naming another session", stopAt("abadpath0002", base+"other-session/subagents/workflows/wf_other")},
		{"workflow transcript path with an unsafe run id", stopAt("abadpath0003", base+session+"/subagents/workflows/-rf")},
	}
	it := newIngestT(t, nil)
	for _, c := range cases {
		assertHookBody(t, it.post("/v1/hooks/claude-code", c.body, nil), "{}")
		if t.Failed() {
			t.Fatalf("case %q", c.name)
		}
	}
	var all []event.Event
	for _, evs := range it.logs(t) {
		all = append(all, evs...)
	}
	if !hasNote(t, all, claudecode.NoteDecodeError) {
		t.Errorf("no decode_error note for the truncated body in %v", noteTypes(t, all))
	}
	stops := map[string]map[string]any{}
	for _, e := range all {
		if err := e.Validate(); err != nil {
			t.Errorf("logged %s invalid: %v", e.Kind, err)
		}
		var p map[string]any
		_ = json.Unmarshal(e.Payload, &p)
		switch e.Kind {
		case event.KindWorkflowRun:
			t.Errorf("malformed result became a run: %v", p)
		case event.KindAgentStop:
			stops[e.Agent.ID] = p
		case event.KindNote:
			// The only Stop posted has background_tasks that is not an array.
			if ids, ok := p["workflow_task_ids"]; ok && p["type"] == "turn_end" {
				t.Errorf("turn_end lists workflow tasks %v from a malformed list", ids)
			}
		}
	}
	if ids, ok := stops[recorded]["workflow_task_ids"]; ok {
		t.Errorf("agent.stop lists workflow tasks %v from entries of the wrong type", ids)
	}
	for _, id := range []string{"abadpath0001", "abadpath0002", "abadpath0003"} {
		p, ok := stops[id]
		if !ok {
			t.Errorf("no agent.stop for %s", id)
			continue
		}
		if run, linked := p["workflow_run_id"]; linked {
			t.Errorf("%s linked to run %v by a malformed transcript path", id, run)
		}
	}
	// The control: the recorded path still links its agent (only background_tasks was malformed).
	if p := stops[recorded]; p["workflow_run_id"] != "wf_db8d1c8f-5be" || p["workflow_link"] != "explicit" {
		t.Errorf("recorded workflow agent stop %v, want an explicit link to wf_db8d1c8f-5be", p)
	}
}
