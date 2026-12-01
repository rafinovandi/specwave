package claudecode

import (
	"path/filepath"

	"github.com/santekno/specwave/internal/event"
)

// Workflow runs (add-workflow-runs, FR-36, FR-37, ADR-059). Recorded on
// 2.1.332 by spike-workflow-hooks (fixtures workflow-*.json):
//
//   - The Workflow tool's PostToolUse carries tool_response.runId, taskId,
//     workflowName, status (async_launched), summary and scriptPath. The
//     adapter emits a workflow.run event beside the ordinary tool.post.
//   - A workflow agent's SubagentStop names its run only in the path
//     agent_transcript_path = <session>/subagents/workflows/<runId>/
//     agent-<agent_id>.jsonl. The adapter keeps that path and writes the run
//     id as workflow_run_id with workflow_link "explicit".
//   - Stop and SubagentStop list running background tasks; an entry of type
//     workflow has id = taskId. The adapter writes their ids as
//     workflow_task_ids, so the correlator can tell when a run is no longer
//     reported. A run's end (completed or failed) arrives as a
//     task_notification note, which the correlator matches to the run.
//
// The adapter is stateless: it maps each payload alone, and the correlator
// (internal/enrich/correlate) does the matching that needs session state.

// workflowTool is the Claude Code tool that starts a workflow run.
const workflowTool = "Workflow"

// Workflow launch statuses in tool_response.status. async_launched is
// recorded on 2.1.332; remote_launched is documented for cloud runs, which
// v0.1 shows only as launched.
var workflowLaunched = map[string]bool{"async_launched": true, "remote_launched": true}

// maxWorkflowTasks caps the background task entries read from one payload.
const maxWorkflowTasks = 64

// background task entry type of a workflow run.
const backgroundWorkflow = "workflow"

// Neutral payload keys this file writes (ARCHITECTURE §5).
const (
	keyWorkflowRunID   = "workflow_run_id"
	keyWorkflowLink    = "workflow_link"
	keyWorkflowTaskIDs = "workflow_task_ids"
)

// workflowRun maps a Workflow tool result to a workflow.run event, or
// reports false when the result names no usable run id (the run cannot be
// keyed, so only the tool.post is logged).
//
// Status: a non-empty error gives failed; async_launched or
// remote_launched gives launched; anything else gives unknown. The run's
// name and ids are metadata and kept with capture off; error is content
// (error_hash and error_len with capture off); summary is kept with capture
// on only, like a tool summary.
func (b *builder) workflowRun(f fields) (obj, bool) {
	out := f.obj("tool_response")
	runID := out.str("runId")
	if !event.ValidIdent(runID) {
		return nil, false
	}
	p := obj{"run_id": runID}
	if id := out.str("taskId"); event.ValidIdent(id) {
		p["task_id"] = id
	}
	p.put("call_id", short(f.str("tool_use_id")))
	p.put("name", short(out.str("workflowName")))
	if b.a.capture {
		p.put("summary", oneLine(out.str("summary")))
	}
	if path := out.str("scriptPath"); path != "" && cleanAbs(path) {
		p["script_path"] = path
	}
	errText := out.str("error")
	switch {
	case errText != "":
		p["status"] = event.WorkflowFailed
	case workflowLaunched[out.str("status")]:
		p["status"] = event.WorkflowLaunched
	default:
		p["status"] = event.WorkflowUnknown
	}
	b.text(p, "error", errText)
	return p, true
}

// workflowTranscript reports whether p has the recorded workflow agent
// shape .../<session>/subagents/workflows/<runId>/agent-<id>.jsonl, and
// returns the run id.
func workflowTranscript(p, session, agentID string) (string, bool) {
	if !transcriptOK(p) || filepath.Base(p) != "agent-"+agentID+".jsonl" {
		return "", false
	}
	runDir := filepath.Dir(p)
	runID := filepath.Base(runDir)
	wf := filepath.Dir(runDir)
	sub := filepath.Dir(wf)
	if !event.ValidIdent(runID) || filepath.Base(wf) != "workflows" ||
		filepath.Base(sub) != "subagents" || filepath.Base(filepath.Dir(sub)) != session {
		return "", false
	}
	return runID, true
}

// workflowTaskIDs puts workflow_task_ids: the ids of the background task
// entries of type workflow, in payload order, when background_tasks is an
// array. An entry whose id is not a safe identifier is skipped. With no
// workflow entry the key is absent; background_count (0 or more) then tells
// a reader that the list was sent.
func workflowTaskIDs(p obj, f fields) {
	raw, ok := f["background_tasks"]
	if !ok {
		return
	}
	var ids []string
	arrayElems(raw, func(elem []byte) bool {
		entry, ok := splitObject(elem)
		if ok && entry.str("type") == backgroundWorkflow {
			if id := entry.str("id"); event.ValidIdent(id) {
				ids = append(ids, id)
			}
		}
		return len(ids) < maxWorkflowTasks
	})
	if len(ids) > 0 {
		p[keyWorkflowTaskIDs] = ids
	}
}
