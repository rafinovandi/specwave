package project

import (
	"time"
)

// MessageCapacity is the number of messages State keeps (the ring size). The
// UI shows at most 150 of them (FR-42); the rest are there so a filter by
// change or agent still finds recent history. Older messages stay in the log.
const MessageCapacity = 1000

// MaxMessageText is the projected length limit of a message body, counted in
// Unicode code points (FR-44). The full text stays in the event log. The same
// limit applies to every other content string (cwd, activity, tool, command).
const MaxMessageText = 2000

// MaxIdentText is the projected length limit, in code points, of every
// identifier-like string: event, session, change, agent, request and call
// ids, agent type, model and parent fields, harness and its version,
// permission mode, end reason, message from/to/via, request outcome and by.
// A longer value is cut, and the cut value is what keys a map.
const MaxIdentText = 256

// Caps on what State holds, so a hostile or corrupt log cannot grow it
// without bound. An event that would add an agent, a change or a pending
// request beyond its cap adds nothing and is counted in State.Dropped.
//
// MaxAgents does not apply to the orchestrator (event.MainAgentID), which is
// always admitted: at most MaxAgents + 1 agents.
const (
	MaxAgents          = 512
	MaxChanges         = 256
	MaxPendingRequests = 256
	// MaxNotesPerAgent is the number of steering notes kept per agent. A new
	// note beyond it removes the agent's oldest note that is no longer
	// queued; when all are queued it is refused (Dropped.Notes + 1).
	MaxNotesPerAgent = 20
	// MaxWorkflows caps the workflow runs State holds (FR-36).
	MaxWorkflows = 256
	// MaxFilesPerAgent caps Agent.Files (FR-30, ADR-077). A file beyond it
	// is not added and nothing is counted: the UI reads a full list as
	// "at least MaxFilesPerAgent files".
	MaxFilesPerAgent = 64
	// ResolvedRequestCapacity is the number of resolved requests kept. Beyond
	// it the resolved request with the oldest decided_at (then the smallest
	// id) is removed, a rule that needs nothing but State itself.
	ResolvedRequestCapacity = 1000
)

// Agent.Status values (FR-34). They match the event package's stage statuses.
const (
	AgentQueued  = "queued"
	AgentRunning = "running"
	AgentBlocked = "blocked"
	AgentDone    = "done"
	AgentFailed  = "failed"
)

// Note.Status values (FR-6A).
const (
	NoteQueued    = "queued"
	NoteDelivered = "delivered"
	NoteExpired   = "expired"
	NoteWithdrawn = "withdrawn"
)

// Request.Status values.
const (
	RequestPending  = "pending"
	RequestResolved = "resolved"
)

// State is the dashboard projection of one session (ARCHITECTURE §6).
//
// Every field is always present in its JSON form: maps encode as {} and
// slices as [] (never null), so the Go and TypeScript reducers produce the
// same document. Map keys are sorted by encoding/json.
type State struct {
	Session Session            `json:"session"`
	Changes map[string]*Change `json:"changes"`
	Agents  map[string]*Agent  `json:"agents"`
	Groups  map[string]*Group  `json:"groups"` // run groups by id (FR-32)
	// Workflows holds the harness's workflow runs by run id (FR-36, FR-37).
	Workflows map[string]*WorkflowRun `json:"workflows"`
	Messages  []Message               `json:"messages"` // ring of MessageCapacity, oldest first, newest last
	Requests  map[string]*Request     `json:"requests"`
	Cursor    string                  `json:"cursor"` // id of the last applied event (FR-83)
	Dropped   Dropped                 `json:"dropped"`
	OpenSpec  OpenSpecStatus          `json:"openspec"` // OpenSpec availability and version notice (FR-25, FR-26)

	// idx counts pending and resolved requests so status rules are O(1). It
	// is derived from Requests, never encoded, and rebuilt by Apply when it
	// is missing (a decoded or hand-built State).
	idx *requestIndex
}

// Dropped counts events whose new agent, change, pending request, note or
// workflow run was refused because its cap was reached. It counts events, not distinct
// ids.
type Dropped struct {
	Agents    int `json:"agents"`
	Changes   int `json:"changes"`
	Requests  int `json:"requests"`
	Notes     int `json:"notes"`
	Workflows int `json:"workflows"`
}

// requestIndex is derived from State.Requests.
type requestIndex struct {
	pending      map[string]int // agent id ("" for none) → pending requests
	pendingTotal int
	resolved     int
}

// buildIndex derives the index from requests.
func buildIndex(requests map[string]*Request) *requestIndex {
	x := &requestIndex{pending: map[string]int{}}
	for _, r := range requests {
		switch {
		case r == nil:
		case r.Status == RequestPending:
			x.pending[r.AgentID]++
			x.pendingTotal++
		default:
			x.resolved++
		}
	}
	return x
}

// Session describes the harness session the log belongs to.
type Session struct {
	ID             string `json:"id"`
	Harness        string `json:"harness"`
	HarnessVersion string `json:"harness_version"`
	Cwd            string `json:"cwd"`
	Root           string `json:"root"` // first non-empty session.start cwd, never changed: the worktree attribution root (FR-75)
	PermissionMode string `json:"permission_mode"`
	StartedAt      Time   `json:"started_at"`
	EndedAt        Time   `json:"ended_at"` // null while the session runs
	EndReason      string `json:"end_reason"`
}

// StageStatus is one of the event package's stage statuses (queued, running,
// done, blocked, failed). change.sync fills Change.Stages (sync.go).
type StageStatus string

// Change is one OpenSpec change seen in the session.
type Change struct {
	ID             string                 `json:"id"`
	Title          string                 `json:"title"`
	Order          int                    `json:"order"` // 0-based, in order of first appearance
	Stages         map[string]StageStatus `json:"stages"`
	CompletedTasks int                    `json:"completed_tasks"`
	TotalTasks     int                    `json:"total_tasks"`
	Archived       bool                   `json:"archived"`
	// Status is the word `openspec list --json` gives the change (in-progress,
	// no-tasks, complete, ...), from change.sync; "" until one carries it. It is
	// shown and used only as a fallback by the change board (FR-74): counts and
	// Archived come first, and the projector never interprets the word.
	Status string `json:"status"`
}

// Agent is the orchestrator (ID "main") or one sub-agent.
type Agent struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	Model        string `json:"model"`
	ParentID     string `json:"parent_id"`
	ParentSource string `json:"parent_source"`
	ChangeID     string `json:"change_id"` // "" means Unassigned (FR-33)
	Status       string `json:"status"`    // queued | running | blocked | done | failed
	Activity     string `json:"activity"`  // summary of the tool call in flight (FR-30)
	// ActivityCallID is the call_id of the tool.pre that set Activity, so
	// only its own tool.post or tool.fail clears it.
	ActivityCallID string `json:"activity_call_id"`
	PeakContext    int    `json:"peak_context"`
	ContextWindow  int    `json:"context_window"`
	// Worktree is the git worktree the agent works in, "" for none; Branch
	// its branch, "" when not reported; WorktreeSource how it was found:
	// explicit (a worktree event) or inferred (the agent's cwd), "" for
	// none; WorktreeRemoved is set by worktree.remove, which keeps the path
	// (FR-75, worktree.go).
	Worktree        string `json:"worktree"`
	Branch          string `json:"branch"`
	WorktreeSource  string `json:"worktree_source"`
	WorktreeRemoved bool   `json:"worktree_removed"`
	Paused          bool   `json:"paused"`
	Notes           []Note `json:"notes"`
	// Files are the distinct files the agent has written, in order of first
	// write: the payload file (else file_hash) of its tool.post events, cut
	// to MaxIdentText code points, at most MaxFilesPerAgent (FR-30, ADR-077).
	Files []string `json:"files"`
	Runs  int      `json:"runs"`  // number of agent.spawn events
	Group string   `json:"group"` // id of its run group, "" for none (FR-32)
	// WorkflowRun is the run id of the workflow run the agent belongs to, ""
	// for none; WorkflowLink is how it was linked: explicit (the harness
	// named the run) or inferred (one run in flight), "" for none (FR-37).
	WorkflowRun  string `json:"workflow_run"`
	WorkflowLink string `json:"workflow_link"`
	StartedAt    Time   `json:"started_at"`
	EndedAt      Time   `json:"ended_at"` // null until agent.stop or session.end
}

// Workflow run statuses in the projection (FR-36). A launch is shown as
// running.
const (
	WorkflowRunning = "running"
	WorkflowDone    = "done"
	WorkflowFailed  = "failed"
	WorkflowUnknown = "unknown"
)

// WorkflowRun is one harness workflow run (FR-36): a group of background
// agents started by one workflow tool call.
type WorkflowRun struct {
	RunID   string `json:"run_id"`
	TaskID  string `json:"task_id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Status  string `json:"status"` // running | done | failed | unknown
	Error   string `json:"error"`
	// AgentID is the agent that launched the run.
	AgentID string `json:"agent_id"`
	// Members are the ids of the agents linked to the run, in order of
	// linking (FR-37).
	Members   []string `json:"members"`
	StartedAt Time     `json:"started_at"`
	EndedAt   Time     `json:"ended_at"` // set on done or failed; null otherwise
}

// Note is a steering note addressed to an agent (steer.* events, FR-6A),
// oldest first in Agent.Notes.
type Note struct {
	ID          string `json:"id"`     // payload note_id
	Text        string `json:"text"`   // at most MaxMessageText code points; "" with capture off
	Status      string `json:"status"` // queued | delivered | expired | withdrawn
	Via         string `json:"via"`    // the hook that delivered or expired it: tool.pre, tool.post, agent.stop, session.end
	QueuedAt    Time   `json:"queued_at"`
	DeliveredAt Time   `json:"delivered_at"` // null unless delivered
}

// Message is one inter-agent message (msg.* kinds).
type Message struct {
	ID        string `json:"id"`   // event id
	Kind      string `json:"kind"` // the event kind, e.g. "msg.brief"
	From      string `json:"from"`
	To        string `json:"to"`
	Via       string `json:"via"`
	ChangeID  string `json:"change_id"`
	Text      string `json:"text"`      // at most MaxMessageText code points
	Truncated bool   `json:"truncated"` // Text was cut to MaxMessageText
	TS        Time   `json:"ts"`
}

// Request is one approval request (approval.request, approval.decision).
type Request struct {
	ID          string `json:"id"`
	AgentID     string `json:"agent_id"`
	ChangeID    string `json:"change_id"`
	Tool        string `json:"tool"`
	Command     string `json:"command"`
	Summary     string `json:"summary"` // payload summary: the arguments of a tool with no command (FR-63)
	Status      string `json:"status"`  // pending | resolved
	Outcome     string `json:"outcome"` // set on resolve: allow, deny, expired, released
	By          string `json:"by"`
	RequestedAt Time   `json:"requested_at"`
	DecidedAt   Time   `json:"decided_at"` // null while pending
}

// New returns an empty State with its maps and slices allocated, so its JSON
// form has {} and [] rather than null.
func New() State {
	return State{
		Changes:   map[string]*Change{},
		Agents:    map[string]*Agent{},
		Groups:    map[string]*Group{},
		Workflows: map[string]*WorkflowRun{},
		Messages:  []Message{},
		Requests:  map[string]*Request{},
		idx:       &requestIndex{pending: map[string]int{}},
	}
}

// Clone returns a deep copy of s. Apply may modify the maps and slices
// reachable from the state it is given; a caller that must keep a snapshot
// (for example to serve /v1/state while the pipeline folds on) clones first.
func (s State) Clone() State {
	out := s
	out.Changes = make(map[string]*Change, len(s.Changes))
	for k, c := range s.Changes {
		if c == nil {
			out.Changes[k] = nil
			continue
		}
		cc := *c
		cc.Stages = make(map[string]StageStatus, len(c.Stages))
		for sk, sv := range c.Stages {
			cc.Stages[sk] = sv
		}
		out.Changes[k] = &cc
	}
	out.Agents = make(map[string]*Agent, len(s.Agents))
	for k, a := range s.Agents {
		if a == nil {
			out.Agents[k] = nil
			continue
		}
		ac := *a
		ac.Notes = append(make([]Note, 0, len(a.Notes)), a.Notes...)
		ac.Files = append(make([]string, 0, len(a.Files)), a.Files...)
		out.Agents[k] = &ac
	}
	out.Groups = make(map[string]*Group, len(s.Groups))
	for k, g := range s.Groups {
		if g == nil {
			out.Groups[k] = nil
			continue
		}
		gc := *g
		gc.Agents = append(make([]string, 0, len(g.Agents)), g.Agents...)
		out.Groups[k] = &gc
	}
	out.Workflows = make(map[string]*WorkflowRun, len(s.Workflows))
	for k, w := range s.Workflows {
		if w == nil {
			out.Workflows[k] = nil
			continue
		}
		wc := *w
		wc.Members = append(make([]string, 0, len(w.Members)), w.Members...)
		out.Workflows[k] = &wc
	}
	out.Messages = append(make([]Message, 0, len(s.Messages)), s.Messages...)
	out.Requests = make(map[string]*Request, len(s.Requests))
	for k, r := range s.Requests {
		if r == nil {
			out.Requests[k] = nil
			continue
		}
		rc := *r
		out.Requests[k] = &rc
	}
	if s.idx != nil {
		x := *s.idx
		x.pending = make(map[string]int, len(s.idx.pending))
		for k, v := range s.idx.pending {
			x.pending[k] = v
		}
		out.idx = &x
	}
	return out
}

// normalize allocates any nil map or slice, so a zero State works with
// Apply and encodes like New().
func (s *State) normalize() {
	if s.Changes == nil {
		s.Changes = map[string]*Change{}
	}
	if s.Agents == nil {
		s.Agents = map[string]*Agent{}
	}
	if s.Groups == nil {
		s.Groups = map[string]*Group{}
	}
	if s.Workflows == nil {
		s.Workflows = map[string]*WorkflowRun{}
	}
	if s.Messages == nil {
		s.Messages = []Message{}
	}
	if s.Requests == nil {
		s.Requests = map[string]*Request{}
	}
	if s.idx == nil {
		s.idx = buildIndex(s.Requests)
	}
}

// timeLayout is the form JavaScript's Date.prototype.toISOString writes: UTC
// with exactly three fractional digits.
const timeLayout = "2006-01-02T15:04:05.000Z"

// Time is an event timestamp in the projection. It encodes as RFC 3339 in UTC
// with exactly millisecond precision (sub-millisecond digits are dropped,
// as adapters already do at ingest), the string JavaScript's toISOString
// produces, so both reducers write the same bytes. The zero Time, and a time
// whose UTC year is outside 0000–9999 (which RFC 3339 and toISOString cannot
// write alike), encode as null. Decoding uses time.Time's RFC 3339 parser;
// null leaves it zero.
type Time struct {
	time.Time
}

// MarshalJSON implements json.Marshaler.
func (t Time) MarshalJSON() ([]byte, error) {
	if !inRange(t.Time) {
		return []byte("null"), nil
	}
	b := make([]byte, 0, len(timeLayout)+2)
	b = append(b, '"')
	b = t.UTC().Truncate(time.Millisecond).AppendFormat(b, timeLayout)
	b = append(b, '"')
	return b, nil
}

// inRange reports whether t is set and its UTC year is within 0000–9999.
func inRange(t time.Time) bool {
	if t.IsZero() {
		return false
	}
	y := t.UTC().Year()
	return y >= 0 && y <= 9999
}

// stamp is the projected form of an event time: whole milliseconds in UTC,
// or zero when it cannot be encoded (see Time). Comparing stamps therefore
// matches comparing their JSON strings.
func stamp(t time.Time) time.Time {
	if !inRange(t) {
		return time.Time{}
	}
	return t.UTC().Truncate(time.Millisecond)
}
