package project

import (
	"github.com/santekno/specwave/internal/event"
)

// stopFailed lists the agent.stop exit values that mean the agent failed.
// Any other value, or none, means it finished (FR-34).
var stopFailed = map[string]bool{"error": true, "failed": true}

// applySessionStart records cwd and permission mode, keeps the first
// non-empty cwd as the session root (the worktree attribution root, FR-75:
// a resumed or compacted session reports the directory it is in now, a
// subdirectory or a worktree, so a later cwd never moves the root), keeps
// the first start time, reopens an ended session (a resumed or compacted session starts
// again), and marks the event's agent running, or blocked while it has a
// pending request.
func applySessionStart(s *State, e event.Event, p payload, ag *Agent) {
	cwd := p.text("cwd")
	setIf(&s.Session.Cwd, cwd)
	if s.Session.Root == "" {
		s.Session.Root = cwd
	}
	setIf(&s.Session.PermissionMode, p.ident("permission_mode"))
	if s.Session.StartedAt.IsZero() {
		s.Session.StartedAt = Time{e.TS}
	}
	s.Session.EndedAt = Time{}
	s.Session.EndReason = ""
	if ag != nil {
		setLive(s, ag)
		ag.EndedAt = Time{}
	}
}

// applySessionEnd closes the session and its agent: done, unless it already
// failed. Other agents keep their status; the log says nothing about them.
// Every pause of the session lifts: the server drops its pause flags at
// session end without an event (add-soft-pause). Running workflow runs
// become unknown (endWorkflows).
func applySessionEnd(s *State, e event.Event, p payload, ag *Agent) {
	s.Session.EndedAt = Time{e.TS}
	s.Session.EndReason = p.ident("reason")
	for _, a := range s.Agents {
		a.Paused = false
	}
	endWorkflows(s)
	if ag != nil {
		if ag.Status != AgentFailed {
			ag.Status = AgentDone
		}
		clearActivity(ag)
		ag.EndedAt = Time{e.TS}
	}
}

// applyAgentSpawn starts a run: running (blocked while a request is
// pending), one more run, a fresh start time.
func applyAgentSpawn(s *State, e event.Event, p payload, ag *Agent) {
	if ag == nil {
		return
	}
	linkWorkflow(s, p, ag)
	setLive(s, ag)
	ag.Runs++
	ag.StartedAt = Time{e.TS}
	ag.EndedAt = Time{}
	clearActivity(ag)
	attributeCwd(s, p, ag)
}

// applyAgentStop ends a run: failed when exit is "error" or "failed",
// otherwise done. A pause lifts: the server drops the agent's pause flag at
// its stop without an event (add-soft-pause).
func applyAgentStop(s *State, e event.Event, p payload, ag *Agent) {
	if ag == nil {
		return
	}
	linkWorkflow(s, p, ag)
	if stopFailed[p.str("exit")] {
		ag.Status = AgentFailed
	} else {
		ag.Status = AgentDone
	}
	clearActivity(ag)
	ag.EndedAt = Time{e.TS}
	ag.Paused = false
	attributeCwd(s, p, ag)
}

// applyAgentPause pauses a live agent of an open session (FR-6C). A pause
// of an agent that has ended, or in a session that has ended, changes
// nothing: the server refuses those, and one that raced the end was dropped
// by the server at that end (add-soft-pause).
func applyAgentPause(s *State, _ event.Event, _ payload, ag *Agent) {
	if ag == nil || !s.Session.EndedAt.IsZero() {
		return
	}
	switch ag.Status {
	case AgentQueued, AgentRunning, AgentBlocked:
		ag.Paused = true
	}
}

// applyAgentResume lifts a pause, whatever its reason (user or expired).
func applyAgentResume(_ *State, _ event.Event, _ payload, ag *Agent) {
	if ag != nil {
		ag.Paused = false
	}
}

// applyToolPre sets the agent's activity to the call's summary, or the tool
// name when there is no summary (FR-30). A queued agent that runs a tool is
// live (setLive); a blocked one stays blocked.
func applyToolPre(s *State, _ event.Event, p payload, ag *Agent) {
	if ag == nil {
		return
	}
	act := p.text("summary")
	if act == "" {
		act = p.text("tool")
	}
	ag.Activity = act
	ag.ActivityCallID = p.ident("call_id")
	if ag.Status == AgentQueued {
		setLive(s, ag)
	}
	attributeCwd(s, p, ag)
}

// applyToolEnd handles tool.post and tool.fail: it clears the activity when
// the call matches the one that set it. Calls match when their call_id is
// equal or when either side has none. A tool.post also records the file it
// wrote (addFile); a tool.fail wrote none.
func applyToolEnd(s *State, e event.Event, p payload, ag *Agent) {
	if ag == nil {
		return
	}
	if e.Kind == event.KindToolPost {
		addFile(ag, p)
	}
	call := p.ident("call_id")
	if ag.ActivityCallID == "" || call == "" || call == ag.ActivityCallID {
		clearActivity(ag)
	}
	if ag.Status == AgentQueued {
		setLive(s, ag)
	}
	attributeCwd(s, p, ag)
}

// addFile adds the payload's file, else its file_hash (capture off), cut to
// MaxIdentText code points, to ag.Files unless it is empty, already listed
// (exact string), or the list holds MaxFilesPerAgent (FR-30, ADR-077).
// The adapter names the file only for file-writing tools, so the projector
// needs no tool names.
func addFile(ag *Agent, p payload) {
	f := p.ident("file")
	if f == "" {
		f = p.ident("file_hash")
	}
	if f == "" || len(ag.Files) >= MaxFilesPerAgent {
		return
	}
	for _, have := range ag.Files {
		if have == f {
			return
		}
	}
	ag.Files = append(ag.Files, f)
}

// setLive marks an agent that is (again) alive: blocked while it has a
// pending request, running otherwise (FR-34). A request left pending by a
// server restart stays pending until the approval broker logs its
// resolution; Apply has no clock to time it out.
func setLive(s *State, ag *Agent) {
	if hasPending(s, ag.ID) {
		ag.Status = AgentBlocked
	} else {
		ag.Status = AgentRunning
	}
}

// hasPending reports whether agent id has a pending request.
func hasPending(s *State, id string) bool { return s.idx.pending[id] > 0 }

func clearActivity(ag *Agent) {
	ag.Activity = ""
	ag.ActivityCallID = ""
}

// applyApprovalRequest adds a pending request keyed by request_id (the event
// id when there is none) and blocks the requesting agent (FR-34).
//
//   - While a request with that id is pending, the repeat is ignored: the
//     first request wins and the tool, command, and summary shown never change.
//   - A resolved request with that id is replaced by the new one (a repeat
//     after resolution is a new request). Only a resolved request is ever
//     displaced, so no agent's pending count changes.
//   - At MaxPendingRequests pending, the request is refused and counted in
//     Dropped.Requests; its agent is not blocked.
func applyApprovalRequest(s *State, e event.Event, p payload, ag *Agent) {
	id := p.ident("request_id")
	if id == "" {
		id = e.ID
	}
	if old := s.Requests[id]; old != nil {
		if old.Status == RequestPending {
			return
		}
		delete(s.Requests, id)
		s.idx.resolved--
	}
	if s.idx.pendingTotal >= MaxPendingRequests {
		s.Dropped.Requests++
		return
	}
	r := &Request{
		ID:          id,
		ChangeID:    s.changeRef(e.ChangeID),
		Tool:        p.text("tool"),
		Command:     p.text("command"),
		Summary:     p.text("summary"),
		Status:      RequestPending,
		RequestedAt: Time{e.TS},
	}
	if ag != nil {
		r.AgentID = ag.ID
		ag.Status = AgentBlocked
	}
	s.Requests[id] = r
	s.idx.pending[r.AgentID]++
	s.idx.pendingTotal++
}

// applyApprovalDecision resolves the pending request named by request_id. An
// unknown id, or a request already resolved, changes nothing: the first
// decision wins. outcome is kept as text and never interpreted. The agent
// then goes from blocked to live (still blocked while another request is
// pending). Beyond ResolvedRequestCapacity resolved requests, the oldest is
// removed.
func applyApprovalDecision(s *State, e event.Event, p payload, _ *Agent) {
	r := s.Requests[p.ident("request_id")]
	if r == nil || r.Status != RequestPending {
		return
	}
	r.Status = RequestResolved
	r.Outcome = p.ident("outcome")
	r.By = p.ident("by")
	r.DecidedAt = Time{e.TS}
	s.idx.pending[r.AgentID]--
	if s.idx.pending[r.AgentID] <= 0 {
		delete(s.idx.pending, r.AgentID)
	}
	s.idx.pendingTotal--
	s.idx.resolved++
	if s.idx.resolved > ResolvedRequestCapacity {
		s.evictResolved()
	}
	if ag := s.Agents[r.AgentID]; ag != nil && ag.Status == AgentBlocked {
		setLive(s, ag)
	}
}

// evictResolved removes the resolved request with the oldest decided_at,
// breaking ties by the smaller id. The rule uses only what State encodes
// (decided_at in milliseconds), so a reducer resynchronised from /v1/state
// evicts the same request.
func (s *State) evictResolved() {
	var oldest *Request
	key := ""
	for k, r := range s.Requests {
		if r == nil || r.Status == RequestPending {
			continue
		}
		if oldest == nil || r.DecidedAt.Before(oldest.DecidedAt.Time) ||
			(r.DecidedAt.Equal(oldest.DecidedAt.Time) && k < key) {
			oldest, key = r, k
		}
	}
	if oldest != nil {
		delete(s.Requests, key)
		s.idx.resolved--
	}
}

// applyUsageTokens sets the agent's context meter (FR-50, FR-52). With
// unavailable: true the meter is hidden: peak and window both 0. Otherwise
// a peak_context_tokens of at least 1 becomes peak_context, and window
// becomes context_window (0, no denominator, when absent or invalid, FR-51);
// the latest event wins. An event with no valid peak changes nothing, so a
// zero reading never replaces a real one.
func applyUsageTokens(_ *State, _ event.Event, p payload, ag *Agent) {
	if ag == nil {
		return
	}
	if p.flag("unavailable") {
		ag.PeakContext, ag.ContextWindow = 0, 0
		return
	}
	peak := p.count("peak_context_tokens")
	if peak == 0 {
		return
	}
	ag.PeakContext = peak
	ag.ContextWindow = p.count("window")
}

// applyMessage appends a msg.* event to the message ring, its text cut to
// MaxMessageText code points (FR-44).
func applyMessage(s *State, e event.Event, p payload, _ *Agent) {
	text, cut := truncate(p.str("text"), MaxMessageText)
	s.pushMessage(Message{
		ID:        e.ID,
		Kind:      string(e.Kind),
		From:      p.ident("from"),
		To:        p.ident("to"),
		Via:       p.ident("via"),
		ChangeID:  s.changeRef(e.ChangeID),
		Text:      text,
		Truncated: cut,
		TS:        Time{e.TS},
	})
}

// pushMessage appends m and drops the oldest message once MessageCapacity is
// exceeded. Messages is a window into a backing array of up to twice the
// capacity, so dropping is amortized O(1) instead of a copy per message.
func (s *State) pushMessage(m Message) {
	if len(s.Messages) < MessageCapacity {
		s.Messages = append(s.Messages, m)
		return
	}
	rest := s.Messages[len(s.Messages)-MessageCapacity+1:]
	if len(rest) == cap(rest) {
		moved := make([]Message, len(rest), 2*MessageCapacity)
		copy(moved, rest)
		rest = moved
	}
	s.Messages = append(rest, m)
}

// applySteerQueued adds a queued note to the event's agent (FR-6A). A note
// without a note_id, or with one the agent already has, changes nothing
// (first wins). At MaxNotesPerAgent notes the agent's oldest note that is no
// longer queued is removed first; when every note is queued, the new one is
// refused and counted in Dropped.Notes.
func applySteerQueued(s *State, e event.Event, p payload, ag *Agent) {
	id := p.ident("note_id")
	if ag == nil || id == "" || noteIndex(ag, id) >= 0 {
		return
	}
	if len(ag.Notes) >= MaxNotesPerAgent {
		i := 0
		for i < len(ag.Notes) && ag.Notes[i].Status == NoteQueued {
			i++
		}
		if i == len(ag.Notes) {
			s.Dropped.Notes++
			return
		}
		ag.Notes = append(ag.Notes[:i:i], ag.Notes[i+1:]...)
	}
	ag.Notes = append(ag.Notes, Note{
		ID:       id,
		Text:     p.text("text"),
		Status:   NoteQueued,
		QueuedAt: Time{e.TS},
	})
}

// applySteerDelivered marks the agent's queued note delivered, with the
// hook it rode on (via) and the time. A note delivered as a block at
// agent.stop sends the agent back to work: it is live again and its
// ended_at is cleared (FR-69).
func applySteerDelivered(s *State, e event.Event, p payload, ag *Agent) {
	n := queuedNote(ag, p)
	if n == nil {
		return
	}
	n.Status = NoteDelivered
	n.Via = p.ident("via")
	n.DeliveredAt = Time{e.TS}
	if n.Via == string(event.KindAgentStop) {
		setLive(s, ag)
		ag.EndedAt = Time{}
	}
}

// applySteerClosed handles steer.expired and steer.withdrawn: the agent's
// queued note becomes expired (with via, the hook that ended the agent) or
// withdrawn.
func applySteerClosed(_ *State, e event.Event, p payload, ag *Agent) {
	n := queuedNote(ag, p)
	if n == nil {
		return
	}
	if e.Kind == event.KindSteerExpired {
		n.Status = NoteExpired
		n.Via = p.ident("via")
	} else {
		n.Status = NoteWithdrawn
	}
}

// queuedNote returns the agent's note named by payload note_id while it is
// queued, else nil: a note leaves queued once, and the first event wins.
func queuedNote(ag *Agent, p payload) *Note {
	if ag == nil {
		return nil
	}
	i := noteIndex(ag, p.ident("note_id"))
	if i < 0 || ag.Notes[i].Status != NoteQueued {
		return nil
	}
	return &ag.Notes[i]
}

// noteIndex returns the index of note id in ag.Notes, or -1. An empty id
// matches nothing.
func noteIndex(ag *Agent, id string) int {
	if id == "" {
		return -1
	}
	for i := range ag.Notes {
		if ag.Notes[i].ID == id {
			return i
		}
	}
	return -1
}
