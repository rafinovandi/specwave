// Package correlate infers the parent of each sub-agent and derives the
// messages between agents (ARCHITECTURE §7.2; FR-31, FR-32, FR-40, FR-41).
//
// Hooks carry no parent id, so the correlator pairs the spawn tool calls an
// agent makes with the sub-agents that start. It reads only the neutral
// CrewEvent payload keys of ARCHITECTURE §5 (tool, call_id, child_type,
// child_id, background, status, prompt, prompt_hash, text, error, type) and
// imports only internal/event.
//
// # Pipeline contract
//
// One Correlator serves one session and runs in that session's pipeline
// goroutine, before the store: enrich → append → project → publish
// (ARCHITECTURE §6). The pipeline calls
//
//	out := c.Enrich(e) // out[0] is e, then derived events
//
// and appends every returned event in order. Because the results are written
// into the log (agent.spawn gains its parent; msg.* and note events are
// added), replay, export, and the TypeScript reducer reproduce the same tree
// without running the heuristics again (ADR-043). Time comes only from event
// ts, never a clock. Derived events take their id from Options.NewID, their
// ts, session, and harness from the event that caused them, and raw_ref
// "event:<that event's id>".
//
// # Spawn intents
//
// A tool.pre whose tool is a spawn tool (Agent or Task by default) or whose
// payload names a child_type records a pending intent under the calling
// agent: call_id, child_type, the brief (prompt, or with capture off only
// prompt_hash and prompt_len), and ts. An intent not matched within 60 s
// (IntentTTL) is dropped with a note of type spawn_unmatched.
//
// # Match rules, in order of preference
//
// On agent.spawn of a new agent S of type T, among all pending intents of
// every agent:
//
//  1. the intent whose call_id equals the spawn payload's call_id: parent
//     source "explicit";
//  2. the oldest intent whose prompt hash equals the spawn payload's
//     prompt_hash, of type T or untyped: "inferred";
//  3. the oldest intent of type T: "inferred";
//  4. the oldest untyped intent (an Agent call with no sub-agent type):
//     "inferred";
//  5. none: parent "main", source "unknown".
//
// Then, only for an agent that rule 5 left unmatched (no harness-named
// parent, no spawn call result naming it):
//
//  6. workflow run: with exactly one workflow run in flight in the session,
//     the agent.spawn payload gains workflow_run_id and workflow_link
//     "inferred"; with none or several, no link (workflow.go, FR-37, TRD
//     R2). The explicit link comes from the adapter at agent.stop, where
//     the harness names the run in the agent's transcript path.
//
// Claude Code 2.1.332 puts neither call_id nor prompt_hash on SubagentStart,
// so links start as rule 3 or 4. The spawn call's tool.post then carries
// child_id, the harness's own call → agent link, and the link becomes
// "explicit" with the correct parent: the msg.report (or msg.error) that
// follows carries agent.parent_id and parent_source "explicit". A background
// call's tool.post (status async_launched) links at once; its report is the
// later note of type task_notification with the same call_id and child_id.
// An agent.spawn that already names a parent (an explicit id from the
// adapter) is not inferred; only that parent's own call is paired for the
// brief.
//
// Type order can pair two parallel calls of the same type with each other's
// agents. When a result links an agent to a call that was still pending,
// that call's brief is sent and the call the agent had taken goes back to
// the pending intents, for its own agent. A brief already sent stays in the
// log.
//
// # Workflow runs
//
// The correlator keeps the session's workflow runs from the adapter's
// workflow.run events and derives a workflow.run status event when a
// task_notification note names a run (by task id or Workflow call id):
// completed gives done; failed, killed and cancelled give failed. A
// running run that the orchestrator's turn_end no longer lists among its
// background tasks becomes unknown. Each status is emitted once per
// change, and a done or failed run never changes again. Runs are capped at
// MaxWorkflowRuns.
//
// # Provenance
//
// agent.parent_source is "explicit" when a harness id tied the agent to its
// spawn call, "inferred" when type order or a prompt hash did, and
// "unknown" when nothing matched (the agent is then attached to "main").
//
// # Messages
//
// On a match: a brief-class message from the caller to S with the intent's
// prompt. On the spawn call's result: msg.report from S to the caller with
// S's last agent.stop text (Claude Code's report body), or for a background
// agent the task_notification text; msg.error for a failed status
// (failed, killed, cancelled) and for tool.fail (its error). Each message
// payload has from, to, call_id, and text (or text_hash and text_len with
// capture off). The event's agent is the child, with its current parent
// link.
//
// A brief is classified (FR-41), in this order:
//
//   - msg.relay, via A: sent by "main" at most 30 s (RelayWindow) after a
//     report from another agent A to "main", sharing a run of at least 80
//     code points (RelayMinOverlap) with that report. Needs captured text;
//     with capture off no brief is a relay.
//   - msg.resume: S was started and stopped before under the same id.
//   - msg.followup: an earlier run of S's run group has reported. The
//     run-grouping key (FR-32) is (parent id, agent type, change id).
//   - msg.brief otherwise.
//
// # Limits
//
// Pending intents, remembered calls, agents, run groups, and recent reports
// are capped (MaxIntents, MaxCalls, MaxAgents, MaxGroups, MaxReports); the
// oldest entry goes first. Texts are held only until a message carries
// them: a call's brief until the call is both briefed and reported, an
// agent's last agent.stop text until a report from the call the harness
// named it for. A finished run keeps only its link record. The text still
// waiting is capped at MaxHeldText bytes (each text charged with a small
// per-record overhead); past it the oldest waiting text is dropped and its
// message carries text_truncated and text_len instead of text.
package correlate
