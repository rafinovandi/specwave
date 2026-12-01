package correlate

import (
	"encoding/json"

	"github.com/santekno/specwave/internal/event"
)

// Workflow runs (add-workflow-runs, FR-36, FR-37, ADR-059; ARCHITECTURE
// §7.2). The adapter reports a run's launch as a workflow.run event; the
// correlator keeps the session's runs so it can
//
//   - link a starting sub-agent to the one run in flight (inferred), when no
//     pending spawn call explains it;
//   - turn the run's end, reported as a task_notification note whose
//     child_id is the run's task id or whose call_id is its Workflow call,
//     into a workflow.run status event (done or failed);
//   - mark a running run "unknown" once the orchestrator's turn_end lists
//     background tasks without it (no longer reported, and no end signal).
//
// Every status event it derives is written to the log, so replay and the
// TypeScript reducer fold the same runs without these rules.

// Payload keys of the workflow link (ARCHITECTURE §5).
const (
	KeyWorkflowRunID   = "workflow_run_id"
	KeyWorkflowLink    = "workflow_link"
	KeyWorkflowTaskIDs = "workflow_task_ids"
)

// MaxWorkflowRuns caps the workflow runs remembered per session; the oldest
// launch goes first.
const MaxWorkflowRuns = 256

// notificationStatus maps a task_notification status to a run status. Any
// other value says nothing about the run's end.
var notificationStatus = map[string]string{
	"completed": event.WorkflowDone,
	"failed":    event.WorkflowFailed,
	"killed":    event.WorkflowFailed,
	"cancelled": event.WorkflowFailed,
}

// wfRun is one workflow run of the session.
type wfRun struct {
	id     string
	task   string // background task id, "" when the harness sent none
	call   string // the Workflow tool call id, "" when none
	by     string // the agent that launched it
	status string // running | done | failed | unknown (launched reads as running)
}

// workflowRun records a run from an adapter's workflow.run event.
func (c *Correlator) workflowRun(e event.Event) {
	p := readPayload(e.Payload)
	id := p.ident("run_id")
	if id == "" {
		return
	}
	r, ok := c.runs.get(id)
	if !ok {
		r = &wfRun{id: id, by: e.Agent.ID}
		c.runs.put(id, r)
	}
	setIf(&r.task, p.ident("task_id"))
	setIf(&r.call, p.ident("call_id"))
	if s := p.str("status"); s == event.WorkflowLaunched {
		r.status = event.WorkflowRunning
	} else if s != "" {
		r.status = s
	}
}

// inFlight returns the only running run of the session, or nil when none
// or more than one is running.
func (c *Correlator) inFlight() *wfRun {
	var one *wfRun
	for _, en := range c.runs.m {
		if en.v.status != event.WorkflowRunning {
			continue
		}
		if one != nil {
			return nil
		}
		one = en.v
	}
	return one
}

// workflowLink is the link step for a new sub-agent that no spawn call
// explains (ARCHITECTURE §7.2 rule 6): with exactly one run in flight, the
// agent.spawn gains workflow_run_id and workflow_link "inferred". A spawn
// whose payload already names a run keeps it. With two or more runs in
// flight, or none, no link is made (TRD R2: mark, never guess).
func (c *Correlator) workflowLink(e event.Event) event.Event {
	p := readPayload(e.Payload)
	if p.str(KeyWorkflowRunID) != "" {
		return e
	}
	r := c.inFlight()
	if r == nil {
		return e
	}
	if data, ok := withKeys(e.Payload, map[string]string{
		KeyWorkflowRunID: r.id,
		KeyWorkflowLink:  event.ParentInferred,
	}); ok {
		e.Payload = data
	}
	return e
}

// workflowNote handles the notes that tell a run's status.
func (c *Correlator) workflowNote(e event.Event) {
	p := readPayload(e.Payload)
	switch p.str("type") {
	case "task_notification":
		status, ok := notificationStatus[p.str("status")]
		if !ok {
			return
		}
		if r := c.runFor(p.ident("child_id"), p.ident("call_id")); r != nil {
			c.setRunStatus(e, r, status)
		}
	case "turn_end":
		if e.Agent.ID != event.MainAgentID {
			return
		}
		if _, listed := p.number("background_count"); !listed {
			return // the harness sent no background task list
		}
		var ids []string
		if raw, ok := p[KeyWorkflowTaskIDs]; ok {
			_ = json.Unmarshal(raw, &ids)
		}
		reported := make(map[string]bool, len(ids))
		for _, id := range ids {
			reported[id] = true
		}
		// Log order, oldest launch first, so derived events are stable.
		for _, o := range c.runs.order {
			en, ok := c.runs.m[o.k]
			if !ok || en.seq != o.seq {
				continue
			}
			r := en.v
			if r.status == event.WorkflowRunning && r.task != "" && !reported[r.task] {
				c.setRunStatus(e, r, event.WorkflowUnknown)
			}
		}
	}
}

// runFor returns the run whose task id is task or whose Workflow call is
// call, or nil.
func (c *Correlator) runFor(task, call string) *wfRun {
	for _, o := range c.runs.order {
		en, ok := c.runs.m[o.k]
		if !ok || en.seq != o.seq {
			continue
		}
		if (task != "" && en.v.task == task) || (call != "" && en.v.call == call) {
			return en.v
		}
	}
	return nil
}

// setRunStatus emits a workflow.run with the run's new status, once per
// change. A run that is done or failed does not change again.
func (c *Correlator) setRunStatus(trigger event.Event, r *wfRun, status string) {
	if r.status == status || r.status == event.WorkflowDone || r.status == event.WorkflowFailed {
		return
	}
	r.status = status
	m := map[string]any{"run_id": r.id, "status": status}
	putStr(m, "task_id", r.task)
	putStr(m, "call_id", r.call)
	by := r.by
	if by == "" {
		by = trigger.Agent.ID
	}
	c.emit(trigger, event.KindWorkflowRun, event.Agent{ID: by}, "", m)
}

// withKeys returns raw (a JSON object, or empty) with the string members kv
// set, in json.Marshal form. It reports false when raw is not an object.
func withKeys(raw json.RawMessage, kv map[string]string) (json.RawMessage, bool) {
	m := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil || m == nil {
			return raw, false
		}
	}
	for k, v := range kv {
		b, err := json.Marshal(v)
		if err != nil {
			return raw, false
		}
		m[k] = b
	}
	out, err := json.Marshal(m)
	if err != nil {
		return raw, false
	}
	return out, true
}
