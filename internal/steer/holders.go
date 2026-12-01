package steer

import (
	"sync"

	"github.com/santekno/specwave/internal/event"
)

// Bounds on Holders.
const (
	// MaxOpenSessions is the most open sessions Holders records. One more
	// sets the overflow flag for the life of the server (fail closed: a
	// session it could not record may still hold any agent id).
	MaxOpenSessions = 4096
	// MaxHolderAgents is the most agent ids recorded for one session.
	// Beyond it, or beyond MaxHolderIDs in all, the session counts as a
	// holder of every agent id.
	MaxHolderAgents = 64
	// MaxHolderIDs is the most agent ids recorded across all sessions.
	MaxHolderIDs = 65536
)

// Holders records the sessions the server has seen that have not ended, and
// the agent ids that may be live in each, so the notes route can count a
// session the pipeline no longer holds in memory (evicted as least recently
// used, ARCHITECTURE §6) as a possible holder of an agent id. Without it a
// loopback process could open enough made-up sessions to push the real one
// out of memory and leave a forged session as the only live holder of
// "main" (SEC-11, ARCHITECTURE §11). Every error is on the side of more
// holders: an id stays recorded until its agent stops or its session ends,
// and a session or id that does not fit is counted as a holder of every id.
// Its methods are safe for concurrent use and O(1) except Find.
type Holders struct {
	mu       sync.Mutex
	sessions map[string]*holderSession
	ids      int  // agent ids recorded across sessions
	overflow bool // a session could not be recorded
}

type holderSession struct {
	agents map[string]struct{}
	any    bool // too many ids: holder of every agent id
}

// NewHolders returns an empty record.
func NewHolders() *Holders {
	return &Holders{sessions: map[string]*holderSession{}}
}

// Observe records one event folded into a session's projection (the
// pipeline's publisher, on the session goroutine). session.end forgets the
// session (a note to an ended session is refused, FR-67); agent.stop
// forgets the agent; any other known kind records its agent, as the
// projection makes an agent it has not seen live. note and unknown kinds
// record nothing (the projection skips them). The events the server makes
// for itself after a hook (steer.*, usage.tokens) record their agent only
// in a session already recorded, so the steer.expired that follows a
// session.end does not reopen the session.
func (h *Holders) Observe(e event.Event) {
	switch {
	case e.Kind == event.KindSessionEnd:
		h.forget(e.SessionID)
	case e.Kind == event.KindAgentStop:
		h.drop(e.SessionID, e.Agent.ID)
	case e.Kind == event.KindNote, !event.Known(e.Kind):
	case afterTheFact[e.Kind]:
		h.seen(e.SessionID, e.Agent.ID, false)
	default:
		h.seen(e.SessionID, e.Agent.ID, true)
	}
}

// afterTheFact are the kinds the server makes for itself after a hook, or
// on its own goroutines, so they may follow a session.end: the context
// meter's usage.tokens, the OpenSpec poller's change.sync (its poller stops
// after the session ends, a cycle in flight may still report), the approval
// broker's approval.decision (a request released after its session ended),
// the steering queue's steer.* events, and the pause events (agent.pause,
// and agent.resume from the expiry sweep, which may run after the end).
var afterTheFact = map[event.Kind]bool{
	event.KindUsageTokens:      true,
	event.KindChangeSync:       true,
	event.KindApprovalDecision: true,
	event.KindSteerQueued:      true,
	event.KindSteerDelivered:   true,
	event.KindSteerExpired:     true,
	event.KindSteerWithdrawn:   true,
	event.KindAgentPause:       true,
	event.KindAgentResume:      true,
}

// Reset replaces what is recorded for sessionID with what its recovered
// projection shows (a session reopened from its log): forgotten when ended,
// else the live agents.
func (h *Holders) Reset(sessionID string, ended bool, live []string) {
	h.forget(sessionID)
	if ended {
		return
	}
	for _, id := range live {
		h.seen(sessionID, id, true)
	}
}

// Find returns up to two of the recorded sessions, other than those skip
// reports true for, that may hold agentID live, and whether the record
// overflowed (then any session may hold it).
func (h *Holders) Find(agentID string, skip func(sessionID string) bool) (ids []string, overflow bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.overflow {
		return nil, true
	}
	for sid, s := range h.sessions {
		if skip != nil && skip(sid) {
			continue
		}
		if _, ok := s.agents[agentID]; ok || s.any {
			ids = append(ids, sid)
			if len(ids) == 2 {
				break
			}
		}
	}
	return ids, false
}

// MayHold reports whether the record shows sessionID open and possibly
// holding agentID live (the notes route's session selector, for a selected
// session that is not in memory). An overflowed record answers only for the
// sessions recorded before it overflowed.
func (h *Holders) MayHold(sessionID, agentID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[sessionID]
	if s == nil {
		return false
	}
	_, ok := s.agents[agentID]
	return ok || s.any
}

// Len returns the number of recorded sessions.
func (h *Holders) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sessions)
}

// seen records agentID in sessionID, creating the session's record only
// when open is true.
func (h *Holders) seen(sessionID, agentID string, open bool) {
	if !event.ValidIdent(sessionID) || !event.ValidIdent(agentID) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[sessionID]
	if s == nil {
		if !open {
			return
		}
		if len(h.sessions) >= MaxOpenSessions {
			h.overflow = true
			return
		}
		s = &holderSession{agents: map[string]struct{}{}}
		h.sessions[sessionID] = s
	}
	if s.any {
		return
	}
	if _, ok := s.agents[agentID]; ok {
		return
	}
	if len(s.agents) >= MaxHolderAgents || h.ids >= MaxHolderIDs {
		h.ids -= len(s.agents)
		s.agents, s.any = nil, true
		return
	}
	s.agents[agentID] = struct{}{}
	h.ids++
}

func (h *Holders) drop(sessionID, agentID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[sessionID]
	if s == nil {
		return
	}
	if _, ok := s.agents[agentID]; ok {
		delete(s.agents, agentID)
		h.ids--
	}
}

func (h *Holders) forget(sessionID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.sessions[sessionID]; s != nil {
		h.ids -= len(s.agents)
		delete(h.sessions, sessionID)
	}
}
