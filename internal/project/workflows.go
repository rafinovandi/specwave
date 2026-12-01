package project

import (
	"github.com/santekno/specwave/internal/event"
)

// Workflow runs (add-workflow-runs, FR-36, FR-37, ADR-059).
//
//   - workflow.run creates the run named by run_id (unless MaxWorkflows is
//     reached: Dropped.Workflows + 1) with started_at = ts and agent_id =
//     the event's agent, then sets its status: launched and running give
//     running (ended_at null), done and failed set ended_at = ts, unknown
//     keeps ended_at. task_id, name, summary and error follow the latest
//     event that sets them. An event without a run id or with a status
//     outside event.WorkflowStatuses changes nothing.
//   - session.end turns every running run into unknown: no end signal
//     arrived, so the run is never shown done from time alone.
//   - agent.spawn and agent.stop link their agent to the run named by
//     workflow_run_id when that run is in State and workflow_link is
//     explicit or inferred: the agent's workflow_run and workflow_link are
//     set and its id joins the run's members. An explicit link is never
//     replaced by an inferred one; a link to another run moves the agent.

// workflowStatus maps a workflow.run payload status to a projected status.
var workflowStatus = map[string]string{
	event.WorkflowLaunched: WorkflowRunning,
	event.WorkflowRunning:  WorkflowRunning,
	event.WorkflowDone:     WorkflowDone,
	event.WorkflowFailed:   WorkflowFailed,
	event.WorkflowUnknown:  WorkflowUnknown,
}

// applyWorkflowRun is the workflow.run rule.
func applyWorkflowRun(s *State, e event.Event, p payload, ag *Agent) {
	id := p.ident("run_id")
	status, ok := workflowStatus[p.str("status")]
	if id == "" || !ok {
		return
	}
	w := s.Workflows[id]
	if w == nil {
		if len(s.Workflows) >= MaxWorkflows {
			s.Dropped.Workflows++
			return
		}
		w = &WorkflowRun{RunID: id, Members: []string{}, StartedAt: Time{e.TS}}
		if ag != nil {
			w.AgentID = ag.ID
		}
		s.Workflows[id] = w
	}
	setIf(&w.TaskID, p.ident("task_id"))
	setIf(&w.Name, p.ident("name"))
	setIf(&w.Summary, p.text("summary"))
	setIf(&w.Error, p.text("error"))
	w.Status = status
	switch status {
	case WorkflowRunning:
		w.EndedAt = Time{}
	case WorkflowDone, WorkflowFailed:
		w.EndedAt = Time{e.TS}
	}
}

// endWorkflows is the session.end step: running runs become unknown.
func endWorkflows(s *State) {
	for _, w := range s.Workflows {
		if w != nil && w.Status == WorkflowRunning {
			w.Status = WorkflowUnknown
		}
	}
}

// linkWorkflow is the agent.spawn and agent.stop link step.
func linkWorkflow(s *State, p payload, ag *Agent) {
	if ag == nil {
		return
	}
	id := p.ident("workflow_run_id")
	link := p.str("workflow_link")
	w := s.Workflows[id]
	if w == nil || (link != event.ParentExplicit && link != event.ParentInferred) {
		return
	}
	if ag.WorkflowLink == event.ParentExplicit && link == event.ParentInferred {
		return
	}
	if ag.WorkflowRun != id {
		if old := s.Workflows[ag.WorkflowRun]; old != nil {
			old.Members = without(old.Members, ag.ID)
		}
		if !contains(w.Members, ag.ID) {
			w.Members = append(w.Members, ag.ID)
		}
	}
	ag.WorkflowRun, ag.WorkflowLink = id, link
}

func contains(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// without returns ids with every id removed, in a new slice.
func without(ids []string, id string) []string {
	out := make([]string, 0, len(ids))
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}
