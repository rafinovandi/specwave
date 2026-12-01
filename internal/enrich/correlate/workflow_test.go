package correlate

import (
	"reflect"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// launch feeds the adapter's workflow.run for a Workflow tool result.
func (r *rig) launch(run, task, call, status string) []event.Event {
	return r.feed(event.KindWorkflowRun, "main", map[string]any{
		"run_id": run, "task_id": task, "call_id": call, "name": "wf-" + run, "status": status,
	})
}

// turnEnd feeds the orchestrator's turn_end note with its background task
// list (workflow_task_ids, absent when no workflow entry).
func (r *rig) turnEnd(tasks ...string) []event.Event {
	p := map[string]any{"type": "turn_end", "background_count": len(tasks)}
	if len(tasks) > 0 {
		p["workflow_task_ids"] = tasks
	}
	return r.feed(event.KindNote, "main", p)
}

// linkOf returns the workflow link written on an agent.spawn.
func linkOf(t *testing.T, e event.Event) (string, string) {
	t.Helper()
	p := payloadOf(t, e)
	run, _ := p[KeyWorkflowRunID].(string)
	link, _ := p[KeyWorkflowLink].(string)
	return run, link
}

// runStatuses returns (run_id, status) of each derived workflow.run in evs.
func runStatuses(t *testing.T, evs []event.Event) [][2]string {
	t.Helper()
	var out [][2]string
	for _, e := range evs {
		if e.Kind != event.KindWorkflowRun || len(e.RawRef) == 0 || e.RawRef[:len(DerivedRefPrefix)] != DerivedRefPrefix {
			continue
		}
		p := payloadOf(t, e)
		out = append(out, [2]string{p["run_id"].(string), p["status"].(string)})
	}
	return out
}

// Spec "Agents linked to a run only on evidence" (FR-37, TRD R2).
func TestWorkflowLinkRule(t *testing.T) {
	t.Run("one run in flight: inferred", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		out := r.spawn("a1:workflow-subagent")
		if run, link := linkOf(t, out[0]); run != "wf_1" || link != "inferred" {
			t.Errorf("link %q %q, want wf_1 inferred", run, link)
		}
		wantParent(t, r.all, "a1", "main", "unknown")
	})
	t.Run("two runs in flight: no link", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		r.launch("wf_2", "w2", "toolu_wf2", "launched")
		out := r.spawn("a1:workflow-subagent")
		if run, link := linkOf(t, out[0]); run != "" || link != "" {
			t.Errorf("link %q %q, want none", run, link)
		}
	})
	t.Run("agent call during a run: Agent parent, no link", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		r.pre("main", "toolu_ag", "general-purpose", "review the diff")
		out := r.spawn("a2:general-purpose")
		if run, link := linkOf(t, out[0]); run != "" || link != "" {
			t.Errorf("link %q %q, want none", run, link)
		}
		wantParent(t, r.all, "a2", "main", "inferred")
		// The next agent with no pending call is the run's.
		out = r.spawn("a3:workflow-subagent")
		if run, link := linkOf(t, out[0]); run != "wf_1" || link != "inferred" {
			t.Errorf("a3 link %q %q, want wf_1 inferred", run, link)
		}
	})
	t.Run("untyped Agent call wins over the run", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		r.pre("main", "toolu_ag", "", "anything")
		out := r.spawn("a1:workflow-subagent")
		if run, _ := linkOf(t, out[0]); run != "" {
			t.Errorf("linked to %q although a pending Agent call explains it", run)
		}
	})
	t.Run("no run: no link", func(t *testing.T) {
		r := newRig(t)
		out := r.spawn("a1:workflow-subagent")
		if run, _ := linkOf(t, out[0]); run != "" {
			t.Errorf("linked to %q", run)
		}
	})
	t.Run("finished run: no link", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		r.notify("toolu_wf1", "w1", "completed", "")
		out := r.spawn("a1:workflow-subagent")
		if run, _ := linkOf(t, out[0]); run != "" {
			t.Errorf("linked to finished run %q", run)
		}
	})
	t.Run("failed at launch: no link", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "failed")
		out := r.spawn("a1:workflow-subagent")
		if run, _ := linkOf(t, out[0]); run != "" {
			t.Errorf("linked to failed run %q", run)
		}
	})
	t.Run("harness-named parent: no link", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		e := event.Event{V: 0, ID: r.gen.New(), TS: r.now, Harness: "claude-code", SessionID: "s1",
			Agent: event.Agent{ID: "a1", Type: "x", ParentID: "main", ParentSource: "explicit"}, Kind: event.KindAgentSpawn, Payload: []byte(`{}`)}
		out := r.c.Enrich(e)
		if run, _ := linkOf(t, out[0]); run != "" {
			t.Errorf("linked to %q", run)
		}
	})
	t.Run("spawn already naming a run keeps it", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		out := r.feed(event.KindAgentSpawn, "a1:x", map[string]any{KeyWorkflowRunID: "wf_9", KeyWorkflowLink: "explicit"})
		if run, link := linkOf(t, out[0]); run != "wf_9" || link != "explicit" {
			t.Errorf("link %q %q, want wf_9 explicit kept", run, link)
		}
	})
	t.Run("respawn: no new link", func(t *testing.T) {
		r := newRig(t)
		r.spawn("a1:workflow-subagent")
		r.stop("a1:workflow-subagent", "")
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		out := r.spawn("a1:workflow-subagent")
		if run, _ := linkOf(t, out[0]); run != "" {
			t.Errorf("resumed agent linked to %q", run)
		}
	})
	t.Run("payload kept", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		out := r.feed(event.KindAgentSpawn, "a1:workflow-subagent", map[string]any{"transcript_path": "/p/s1/subagents/agent-a1.jsonl"})
		if p := payloadOf(t, out[0]); p["transcript_path"] != "/p/s1/subagents/agent-a1.jsonl" || p[KeyWorkflowLink] != "inferred" {
			t.Errorf("payload %s", out[0].Payload)
		}
	})
}

// Spec "Run status follows harness signals only" (FR-36).
func TestWorkflowRunStatus(t *testing.T) {
	t.Run("completed notification by task id: done", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		out := r.notify("", "w1", "completed", "ok")
		if got := runStatuses(t, out); !reflect.DeepEqual(got, [][2]string{{"wf_1", "done"}}) {
			t.Errorf("got %v", got)
		}
		// Derived from the note, on the launching agent, with the run's ids.
		for _, e := range out {
			if e.Kind == event.KindWorkflowRun {
				p := payloadOf(t, e)
				if e.Agent.ID != "main" || p["task_id"] != "w1" || p["call_id"] != "toolu_wf1" || e.RawRef != DerivedRefPrefix+out[0].ID {
					t.Errorf("derived %+v %s", e.Agent, e.Payload)
				}
			}
		}
	})
	t.Run("failed notification by call id: failed", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		out := r.notify("toolu_wf1", "", "failed", "")
		if got := runStatuses(t, out); !reflect.DeepEqual(got, [][2]string{{"wf_1", "failed"}}) {
			t.Errorf("got %v", got)
		}
	})
	t.Run("notification for another task: nothing", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		if got := runStatuses(t, r.notify("toolu_ag", "a9", "completed", "")); got != nil {
			t.Errorf("got %v", got)
		}
	})
	t.Run("non-final status: nothing", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		if got := runStatuses(t, r.notify("toolu_wf1", "w1", "running", "")); got != nil {
			t.Errorf("got %v", got)
		}
	})
	t.Run("once per change", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		r.notify("toolu_wf1", "w1", "completed", "")
		if got := runStatuses(t, r.notify("toolu_wf1", "w1", "completed", "")); got != nil {
			t.Errorf("repeat emitted %v", got)
		}
		// A finished run never changes again.
		if got := runStatuses(t, r.notify("toolu_wf1", "w1", "failed", "")); got != nil {
			t.Errorf("done run changed: %v", got)
		}
		if got := runStatuses(t, r.turnEnd()); got != nil {
			t.Errorf("done run marked unknown: %v", got)
		}
	})
	t.Run("still listed: nothing", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		if got := runStatuses(t, r.turnEnd("w1")); got != nil {
			t.Errorf("got %v", got)
		}
	})
	t.Run("no longer listed: unknown, then the notification decides", func(t *testing.T) {
		// Spike run 04: the main Stop had background_tasks: [] before the
		// failed notification arrived.
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		r.launch("wf_2", "w2", "toolu_wf2", "launched")
		r.at(time.Second)
		if got := runStatuses(t, r.turnEnd("w2")); !reflect.DeepEqual(got, [][2]string{{"wf_1", "unknown"}}) {
			t.Errorf("turn_end: %v", got)
		}
		if got := runStatuses(t, r.turnEnd("w2")); got != nil {
			t.Errorf("repeat: %v", got)
		}
		if got := runStatuses(t, r.notify("toolu_wf1", "w1", "failed", "")); !reflect.DeepEqual(got, [][2]string{{"wf_1", "failed"}}) {
			t.Errorf("notification: %v", got)
		}
		// An unknown run is not in flight: the one running run links.
		if run, _ := linkOf(t, r.spawn("a1:workflow-subagent")[0]); run != "wf_2" {
			t.Errorf("link %q, want wf_2", run)
		}
	})
	t.Run("sub-agent stop list or no list: nothing", func(t *testing.T) {
		r := newRig(t)
		r.launch("wf_1", "w1", "toolu_wf1", "launched")
		if got := runStatuses(t, r.feed(event.KindNote, "a1:x", map[string]any{"type": "turn_end", "background_count": 0})); got != nil {
			t.Errorf("sub-agent turn_end: %v", got)
		}
		if got := runStatuses(t, r.feed(event.KindNote, "main", map[string]any{"type": "turn_end"})); got != nil {
			t.Errorf("turn_end without a list: %v", got)
		}
	})
	t.Run("run without a task id is never marked unknown", func(t *testing.T) {
		r := newRig(t)
		r.feed(event.KindWorkflowRun, "main", map[string]any{"run_id": "wf_1", "status": "launched"})
		if got := runStatuses(t, r.turnEnd()); got != nil {
			t.Errorf("got %v", got)
		}
	})
}

func TestWorkflowRunsCapped(t *testing.T) {
	r := newRig(t)
	for i := 0; i < MaxWorkflowRuns+10; i++ {
		r.feed(event.KindWorkflowRun, "main", map[string]any{"run_id": "wf_" + string(rune('a'+i%26)) + string(rune('a'+i/26)), "status": "done"})
	}
	if n := r.c.runs.len(); n != MaxWorkflowRuns {
		t.Errorf("%d runs kept, want %d", n, MaxWorkflowRuns)
	}
}

func TestWithKeys(t *testing.T) {
	tests := []struct {
		in, want string
		ok       bool
	}{
		{``, `{"k":"v"}`, true},
		{`{}`, `{"k":"v"}`, true},
		{`{"a":1,"k":"old"}`, `{"a":1,"k":"v"}`, true},
		{`null`, `null`, false},
		{`[1]`, `[1]`, false},
	}
	for _, tt := range tests {
		got, ok := withKeys([]byte(tt.in), map[string]string{"k": "v"})
		if string(got) != tt.want || ok != tt.ok {
			t.Errorf("withKeys(%s) = %s, %v; want %s, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}
