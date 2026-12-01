package event

// Kind names what happened. The v0 set is closed for producers (Validate
// rejects anything else) but open for readers (Decode keeps any string), see
// the package comment. Adding a kind is additive and does not bump
// SchemaVersion.
type Kind string

// The v0 kinds, in ARCHITECTURE §5 table order.
const (
	KindSessionStart Kind = "session.start"
	KindSessionEnd   Kind = "session.end"

	KindStageEnter Kind = "stage.enter"
	KindStageExit  Kind = "stage.exit"

	KindChangeSync Kind = "change.sync"

	KindAgentSpawn Kind = "agent.spawn"
	KindAgentStop  Kind = "agent.stop"

	KindMsgBrief    Kind = "msg.brief"
	KindMsgReport   Kind = "msg.report"
	KindMsgRelay    Kind = "msg.relay"
	KindMsgFollowup Kind = "msg.followup"
	KindMsgResume   Kind = "msg.resume"
	KindMsgError    Kind = "msg.error"

	KindToolPre  Kind = "tool.pre"
	KindToolPost Kind = "tool.post"
	KindToolFail Kind = "tool.fail"

	KindTaskCreated   Kind = "task.created"
	KindTaskCompleted Kind = "task.completed"

	KindApprovalRequest  Kind = "approval.request"
	KindApprovalDecision Kind = "approval.decision"

	KindSteerQueued    Kind = "steer.queued"
	KindSteerDelivered Kind = "steer.delivered"
	KindSteerExpired   Kind = "steer.expired"
	KindSteerWithdrawn Kind = "steer.withdrawn"

	KindAgentPause  Kind = "agent.pause"
	KindAgentResume Kind = "agent.resume"

	KindWorktreeCreate Kind = "worktree.create"
	KindWorktreeRemove Kind = "worktree.remove"

	KindUsageTokens Kind = "usage.tokens"

	// KindWorkflowRun records a harness workflow run's lifecycle: its launch
	// and each later status signal (FR-36, ADR-059). The payload always
	// names run_id and status (WorkflowStatuses).
	KindWorkflowRun Kind = "workflow.run"

	// KindNote carries unknown or unsupported harness events with the raw
	// input in its payload (FR-13), and other informational records.
	KindNote Kind = "note"
)

var kinds = [...]Kind{
	KindSessionStart, KindSessionEnd,
	KindStageEnter, KindStageExit,
	KindChangeSync,
	KindAgentSpawn, KindAgentStop,
	KindMsgBrief, KindMsgReport, KindMsgRelay, KindMsgFollowup, KindMsgResume, KindMsgError,
	KindToolPre, KindToolPost, KindToolFail,
	KindTaskCreated, KindTaskCompleted,
	KindApprovalRequest, KindApprovalDecision,
	KindSteerQueued, KindSteerDelivered, KindSteerExpired, KindSteerWithdrawn,
	KindAgentPause, KindAgentResume,
	KindWorktreeCreate, KindWorktreeRemove,
	KindUsageTokens,
	KindWorkflowRun,
	KindNote,
}

var knownKinds = func() map[Kind]struct{} {
	m := make(map[Kind]struct{}, len(kinds))
	for _, k := range kinds {
		m[k] = struct{}{}
	}
	return m
}()

// Kinds returns every v0 kind in ARCHITECTURE §5 table order. The slice is a
// fresh copy.
func Kinds() []Kind {
	out := make([]Kind, len(kinds))
	copy(out, kinds[:])
	return out
}

// Known reports whether k is one of the v0 kinds.
func Known(k Kind) bool {
	_, ok := knownKinds[k]
	return ok
}
