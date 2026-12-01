package steer

import (
	"errors"
	"sync"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

// Envelope is the fixed first line of every delivered note (FR-6B). The
// delivered text is Envelope, a newline, and the note exactly as typed.
const Envelope = "Note from the user, sent through Specwave:"

// MaxTextLen is the longest note, in Unicode code points (FR-67).
const MaxTextLen = 2000

// Bounds on what the queue holds.
const (
	// MaxQueuedPerAgent is the most notes queued for one agent at once.
	MaxQueuedPerAgent = 20
	// MaxTrackedAgents is the most agents tracked across all sessions. A
	// push or a recovery evicts an agent with nothing queued to make room,
	// never a live agent already blocked at a stop (see evictIdle); when
	// none can go, Push refuses with ErrFull. A stop hook never evicts.
	MaxTrackedAgents = 4096
)

// Via values: the hook that delivered or expired a note (ARCHITECTURE §5).
const (
	ViaToolPre    = string(event.KindToolPre)
	ViaToolPost   = string(event.KindToolPost)
	ViaAgentStop  = string(event.KindAgentStop)
	ViaSessionEnd = string(event.KindSessionEnd)
)

// Mode is the delivery mode (see the package doc).
type Mode int

const (
	// Direct delivers each note at its target agent's own next hook.
	Direct Mode = iota
	// Relay delivers every note of a session at the orchestrator's next
	// tool hook, naming the target agent.
	Relay
)

// Errors returned by Push and Withdraw.
var (
	// ErrText: the text is empty, longer than MaxTextLen code points, or
	// not valid UTF-8.
	ErrText = errors.New("steer: note text must be 1 to 2000 characters")
	// ErrTarget: the session or agent id is not a valid identifier.
	ErrTarget = errors.New("steer: invalid session or agent id")
	// ErrEnded: the target agent or its session has ended.
	ErrEnded = errors.New("steer: agent has ended")
	// ErrFull: MaxQueuedPerAgent or MaxTrackedAgents is reached.
	ErrFull = errors.New("steer: note queue is full")
	// ErrNotQueued: no queued note has that id for that agent.
	ErrNotQueued = errors.New("steer: note is not queued")
	// ErrNotLogged: the commit callback refused, so nothing changed.
	ErrNotLogged = errors.New("steer: note event could not be recorded")
)

// Note is one queued note.
type Note struct {
	ID        string // event.NewID, set by Push
	SessionID string
	AgentID   string
	// AgentType is the target's type when known ("" otherwise); Relay
	// names the target with it.
	AgentType string
	// Harness is the session's harness, for the note's events.
	Harness string
	// Text is the note exactly as typed.
	Text string
}

// Delivery is a note taken for one hook response.
type Delivery struct {
	Note
	// Via is ViaToolPre, ViaToolPost, or ViaAgentStop.
	Via string
	// To is the agent whose hook carries the note: the target in Direct
	// mode, event.MainAgentID in Relay mode.
	To string
	// Text is the delivered string: the Envelope, a newline, and the note
	// (Enveloped), or RelayText in Relay mode for another agent's note.
	Text string
}

// Enveloped returns the delivered form of a note: Envelope, a newline, and
// text verbatim (FR-6B).
func Enveloped(text string) string { return Envelope + "\n" + text }

// RelayText is the delivered form of a note relayed through the
// orchestrator: the Envelope, a line naming the target agent, and text
// verbatim. The target is "<type>#<id>", or "<id>" without a type, as the
// spec's relay scenario names it. Relay is reachable from tests only. The
// type comes from the hook's agent type, which any loopback client can
// forge, so enabling relay must first name the target by agent id only:
// no text the user did not write may appear inside the note (SEC-11,
// FR-6B, ADR-050).
func RelayText(agentType, agentID, text string) string {
	target := agentID
	if agentType != "" {
		target = agentType + "#" + agentID
	}
	return Envelope + "\n" + "For " + target + ":\n" + text
}

// ValidText reports whether text is 1 to MaxTextLen code points of valid
// UTF-8 (FR-67). It does not trim or otherwise judge the text.
func ValidText(text string) bool {
	if text == "" || len(text) > 4*MaxTextLen || !utf8.ValidString(text) {
		return false
	}
	return utf8.RuneCountInString(text) <= MaxTextLen
}

// Queue is the steering queue. Its methods are safe for concurrent use.
type Queue struct {
	mode  Mode
	newID func() string

	mu       sync.Mutex
	sessions map[string]*sessionQ
	byID     map[string]*Note // queued notes by id
	tracked  int              // agent entries across sessions
	firstID  string           // the first note id this queue issued ("" before any)
	// endedEmpty holds, oldest first, the ids of the sessions EndSession
	// created with no agent entry, so that at the session bound the oldest
	// of them can make room (dropEndedEmpty). An id whose session has since
	// gained an agent, restarted, or gone is stale and skipped.
	endedEmpty []string
}

type sessionQ struct {
	ended  bool
	agents map[string]*agentQ
	// firstID is the first note id issued for this session by this queue.
	// Ids only increase, so a note of the session with a smaller id was
	// queued by an earlier server (Recover).
	firstID string
}

type agentQ struct {
	notes       []*Note // oldest first
	ended       bool
	stopBlocked bool // a stop was already blocked for this agent (FR-69)
	// endedInLog: Recover found the agent ended in the log. It ranks the
	// entry for eviction as an ended one but refuses no push (a respawn
	// may already be on its way to the projection, which decides).
	endedInLog bool
}

// New returns an empty queue delivering in mode.
func New(mode Mode) *Queue {
	return &Queue{
		mode:     mode,
		newID:    event.NewID,
		sessions: map[string]*sessionQ{},
		byID:     map[string]*Note{},
	}
}

// Mode returns the delivery mode.
func (q *Queue) Mode() Mode { return q.mode }

// Push queues n for n.SessionID and n.AgentID with a fresh id. commit runs
// under the queue lock with the queued note (its steer.queued event is
// submitted there, so no hook can take the note first); when it returns
// false the push is undone and Push returns ErrNotLogged. A nil commit
// always succeeds.
func (q *Queue) Push(n Note, commit func(Note) bool) (Note, error) {
	if !ValidText(n.Text) {
		return Note{}, ErrText
	}
	if !event.ValidIdent(n.SessionID) || !event.ValidIdent(n.AgentID) {
		return Note{}, ErrTarget
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if s := q.sessions[n.SessionID]; s != nil {
		if s.ended {
			return Note{}, ErrEnded
		}
		if a := s.agents[n.AgentID]; a != nil {
			if a.ended {
				return Note{}, ErrEnded
			}
			if len(a.notes) >= MaxQueuedPerAgent {
				return Note{}, ErrFull
			}
		}
	}
	a := q.entry(n.SessionID, n.AgentID, true)
	if a == nil {
		return Note{}, ErrFull
	}
	a.endedInLog = false // the projection shows it live
	n.ID = q.newID()
	if q.firstID == "" {
		q.firstID = n.ID
	}
	if s := q.sessions[n.SessionID]; s.firstID == "" {
		s.firstID = n.ID
	}
	np := &n
	a.notes = append(a.notes, np)
	q.byID[n.ID] = np
	if commit != nil && !commit(n) {
		a.notes = a.notes[:len(a.notes)-1]
		delete(q.byID, n.ID)
		return Note{}, ErrNotLogged
	}
	return n, nil
}

// Withdraw removes the queued note noteID of agentID. commit runs under the
// lock with the note before it is removed; false keeps the note queued and
// returns ErrNotLogged. A note that was delivered, expired, withdrawn, or
// never queued for agentID gives ErrNotQueued.
func (q *Queue) Withdraw(agentID, noteID string, commit func(Note) bool) (Note, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	np := q.byID[noteID]
	if np == nil || np.AgentID != agentID {
		return Note{}, ErrNotQueued
	}
	n := *np
	if commit != nil && !commit(n) {
		return Note{}, ErrNotLogged
	}
	q.remove(np)
	return n, nil
}

// Take pops the note to deliver in the response to a tool hook (tool.pre or
// tool.post, given as via) of agentID in sessionID. In Direct mode that is
// the agent's own oldest note; in Relay mode the orchestrator takes the
// oldest note of any agent in the session, and other agents take nothing.
func (q *Queue) Take(sessionID, agentID, via string) (Delivery, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	s := q.sessions[sessionID]
	if s == nil {
		return Delivery{}, false
	}
	if q.mode == Relay {
		if agentID != event.MainAgentID {
			return Delivery{}, false
		}
		var oldest *agentQ
		for _, a := range s.agents {
			if len(a.notes) > 0 && (oldest == nil || a.notes[0].ID < oldest.notes[0].ID) {
				oldest = a
			}
		}
		if oldest == nil {
			return Delivery{}, false
		}
		return q.pop(oldest, via, event.MainAgentID), true
	}
	a := s.agents[agentID]
	if a == nil || len(a.notes) == 0 {
		return Delivery{}, false
	}
	return q.pop(a, via, agentID), true
}

// Stop answers the stop hook of agentID (a sub-agent's SubagentStop). The
// first stop that finds notes queued sets the agent's stopBlocked flag and
// returns the oldest note with block true (FR-69). Any other stop ends the
// agent: it returns the notes that were still queued, now expired, and
// further pushes for the agent fail with ErrEnded until Spawn.
func (q *Queue) Stop(sessionID, agentID string) (d Delivery, block bool, expired []Note) {
	q.mu.Lock()
	defer q.mu.Unlock()
	s := q.sessions[sessionID]
	var a *agentQ
	if s != nil {
		a = s.agents[agentID]
	}
	if a != nil && len(a.notes) > 0 && !a.stopBlocked {
		a.stopBlocked = true
		return q.pop(a, ViaAgentStop, agentID), true, nil
	}
	if a == nil {
		// Track the end so a note posted before the projection catches up
		// is refused. It never evicts: any loopback client can send stop
		// hooks with made-up ids, and evicting for them could drop a live
		// agent's stopBlocked flag (FR-69). No room is not an error: the
		// projection refuses the note.
		if a = q.entry(sessionID, agentID, false); a == nil {
			return Delivery{}, false, nil
		}
	}
	a.ended = true
	return Delivery{}, false, q.drain(a)
}

// Spawn reopens agentID after it (re)starts: pushes are accepted again. The
// stopBlocked flag is kept, so an agent is blocked at most once (FR-69).
func (q *Queue) Spawn(sessionID, agentID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if s := q.sessions[sessionID]; s != nil {
		if a := s.agents[agentID]; a != nil {
			a.ended, a.endedInLog = false, false
		}
	}
}

// StartSession reopens sessionID and its orchestrator (a resumed session).
// A session with no agent entry is forgotten instead: an open session the
// queue holds nothing for is the same as one it never saw.
func (q *Queue) StartSession(sessionID string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if s := q.sessions[sessionID]; s != nil {
		if len(s.agents) == 0 {
			delete(q.sessions, sessionID)
			return
		}
		s.ended = false
		if a := s.agents[event.MainAgentID]; a != nil {
			a.ended = false
		}
	}
}

// EndSession ends sessionID: every note still queued in it expires and is
// returned, oldest first per agent, and pushes fail with ErrEnded until
// StartSession. A session the queue did not hold is recorded as ended with
// no agent, so a note posted before the projection shows the end is
// refused; at MaxTrackedAgents sessions the oldest such entry makes room,
// so session ends with made-up ids (any loopback client can send them)
// never fill the queue for good.
func (q *Queue) EndSession(sessionID string) []Note {
	q.mu.Lock()
	defer q.mu.Unlock()
	s := q.sessions[sessionID]
	if s == nil {
		if !event.ValidIdent(sessionID) {
			return nil
		}
		if len(q.sessions) >= MaxTrackedAgents && !q.dropEndedEmpty() {
			return nil
		}
		s = &sessionQ{agents: map[string]*agentQ{}}
		q.sessions[sessionID] = s
		q.endedEmpty = append(q.endedEmpty, sessionID)
		if len(q.endedEmpty) > 2*MaxTrackedAgents {
			q.compactEndedEmpty()
		}
	}
	s.ended = true
	var out []Note
	for _, a := range s.agents {
		out = append(out, q.drain(a)...)
	}
	return out
}

// RecoveredAgent is what a reopened session's log shows about one agent's
// notes (see Recover).
type RecoveredAgent struct {
	AgentID   string
	AgentType string
	// Queued holds the ids of the notes the log still shows queued, oldest
	// first.
	Queued []string
	// StopBlocked is true when the log shows a note delivered as a stop
	// block (via ViaAgentStop) to this agent.
	StopBlocked bool
	// Ended is true when the log shows the agent ended (done or failed, or
	// its session ended). A restored stop block of an ended agent is then
	// evicted like that of an agent this queue saw end; pushes are not
	// refused for it (the projection refuses notes for an ended agent).
	Ended bool
}

// Recover reconciles the queue with the projection of a session reopened
// from its log (a server restart, or a session evicted and reopened). The
// queue is rebuilt only from live API calls, never from the log (SEC-11),
// so Recover never queues a note. It restores each agent's stopBlocked flag
// (FR-69: a stop blocked before the restart is not blocked again), marks
// the entry of an agent the log shows ended as evictable like an ended one
// (so restored flags of finished agents never pin the MaxTrackedAgents
// bound), and
// returns the notes the log shows queued that this queue never issued: no
// hook can deliver them, so the caller records each as expired (FR-6A).
// Notes this queue issued are left alone, whether still queued or settled
// with their event not yet logged. harness and the agent's type name the
// returned notes.
func (q *Queue) Recover(sessionID, harness string, agents []RecoveredAgent) []Note {
	if !event.ValidIdent(sessionID) {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []Note
	for _, ra := range agents {
		if !event.ValidIdent(ra.AgentID) {
			continue
		}
		if ra.StopBlocked {
			s := q.sessions[sessionID]
			known := s != nil && s.agents[ra.AgentID] != nil
			if a := q.entry(sessionID, ra.AgentID, true); a != nil {
				a.stopBlocked = true
				if ra.Ended && !known { // an entry held already is newer than the log
					a.endedInLog = true
				}
			}
		}
		for _, id := range ra.Queued {
			if !event.ValidID(id) || q.byID[id] != nil || q.issued(sessionID, id) {
				continue
			}
			out = append(out, Note{ID: id, SessionID: sessionID, AgentID: ra.AgentID, AgentType: ra.AgentType, Harness: harness})
		}
	}
	return out
}

// issued reports whether note id of sessionID was issued by this queue. Ids
// only increase and a note is pushed only for a session that has been
// recovered, so the session's notes from an earlier server have smaller ids
// than its first note here. A session entry evicted since falls back to the
// first id this queue issued at all. Callers hold q.mu.
func (q *Queue) issued(sessionID, id string) bool {
	if s := q.sessions[sessionID]; s != nil && s.firstID != "" {
		return id >= s.firstID
	}
	return q.firstID != "" && id >= q.firstID
}

// Return puts d back at the head of its agent's queue, because its response
// was never sent. A returned stop delivery also clears the stopBlocked flag.
// Nothing happens when the agent's entry is gone or the note is queued
// again already.
func (q *Queue) Return(d Delivery) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.byID[d.ID] != nil {
		return
	}
	s := q.sessions[d.SessionID]
	if s == nil {
		return
	}
	a := s.agents[d.AgentID]
	if a == nil {
		return
	}
	if d.Via == ViaAgentStop {
		a.stopBlocked = false
	}
	if a.ended || s.ended || len(a.notes) >= MaxQueuedPerAgent {
		return
	}
	n := d.Note
	a.notes = append([]*Note{&n}, a.notes...)
	q.byID[n.ID] = &n
}

// Ended reports whether the queue knows agentID or its session in
// sessionID to have ended (a stop or session end it answered, and no spawn
// or session start since). A pause is refused for it (add-soft-pause).
func (q *Queue) Ended(sessionID, agentID string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	s := q.sessions[sessionID]
	if s == nil {
		return false
	}
	if s.ended {
		return true
	}
	a := s.agents[agentID]
	return a != nil && a.ended
}

// EndAgent ends agentID without blocking its stop: the notes still queued
// expire and are returned, as from a Stop that does not block. The stop of
// a paused agent ends it this way, since a paused agent is sent no new
// instruction (add-soft-pause).
func (q *Queue) EndAgent(sessionID, agentID string) []Note {
	q.mu.Lock()
	defer q.mu.Unlock()
	a := q.sessions[sessionID].agentOrNil(agentID)
	if a == nil {
		if a = q.entry(sessionID, agentID, false); a == nil {
			return nil
		}
	}
	a.ended = true
	return q.drain(a)
}

// agentOrNil returns the entry of agentID, or nil (also for a nil s).
func (s *sessionQ) agentOrNil(agentID string) *agentQ {
	if s == nil {
		return nil
	}
	return s.agents[agentID]
}

// Queued returns the ids of the notes queued for agentID, oldest first.
func (q *Queue) Queued(sessionID, agentID string) []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	s := q.sessions[sessionID]
	if s == nil || s.agents[agentID] == nil {
		return nil
	}
	var out []string
	for _, n := range s.agents[agentID].notes {
		out = append(out, n.ID)
	}
	return out
}

// Len returns the number of queued notes.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.byID)
}

// pop removes and returns the oldest note of a. Callers hold q.mu.
func (q *Queue) pop(a *agentQ, via, to string) Delivery {
	n := a.notes[0]
	a.notes[0] = nil
	a.notes = a.notes[1:]
	if len(a.notes) == 0 {
		a.notes = nil // release the backing array
	}
	delete(q.byID, n.ID)
	text := Enveloped(n.Text)
	if to != n.AgentID {
		text = RelayText(n.AgentType, n.AgentID, n.Text)
	}
	return Delivery{Note: *n, Via: via, To: to, Text: text}
}

// drain removes and returns every note of a. Callers hold q.mu.
func (q *Queue) drain(a *agentQ) []Note {
	out := make([]Note, 0, len(a.notes))
	for _, n := range a.notes {
		delete(q.byID, n.ID)
		out = append(out, *n)
	}
	a.notes = nil
	return out
}

// remove deletes a queued note. Callers hold q.mu.
func (q *Queue) remove(np *Note) {
	delete(q.byID, np.ID)
	s := q.sessions[np.SessionID]
	if s == nil {
		return
	}
	a := s.agents[np.AgentID]
	if a == nil {
		return
	}
	for i, n := range a.notes {
		if n == np {
			a.notes = append(a.notes[:i:i], a.notes[i+1:]...)
			break
		}
	}
	if len(a.notes) == 0 {
		a.notes = nil
	}
}

// entry returns the entry of agentID in sessionID, creating it (and the
// session) when absent. At MaxTrackedAgents it first evicts an entry (see
// evictIdle) when evict is true; it returns nil when there is no room.
// Callers hold q.mu.
func (q *Queue) entry(sessionID, agentID string, evict bool) *agentQ {
	s := q.sessions[sessionID]
	if s != nil {
		if a := s.agents[agentID]; a != nil {
			return a
		}
	}
	if !event.ValidIdent(sessionID) || !event.ValidIdent(agentID) {
		return nil
	}
	if q.tracked >= MaxTrackedAgents {
		if !evict || !q.evictIdle() {
			return nil
		}
		s = q.sessions[sessionID] // the eviction may have removed it
	}
	if s == nil {
		s = &sessionQ{agents: map[string]*agentQ{}}
		q.sessions[sessionID] = s
	}
	a := &agentQ{}
	s.agents[agentID] = a
	q.tracked++
	return a
}

// dropEndedEmpty forgets the oldest session EndSession created that is
// still ended with no agent entry, skipping stale ids. It reports whether
// one went. Callers hold q.mu.
func (q *Queue) dropEndedEmpty() bool {
	for len(q.endedEmpty) > 0 {
		id := q.endedEmpty[0]
		q.endedEmpty[0] = ""
		q.endedEmpty = q.endedEmpty[1:]
		if s := q.sessions[id]; s != nil && s.ended && len(s.agents) == 0 {
			delete(q.sessions, id)
			return true
		}
	}
	return false
}

// compactEndedEmpty removes the stale ids from endedEmpty, keeping the
// order, so it never holds more than about twice the session bound. Callers
// hold q.mu.
func (q *Queue) compactEndedEmpty() {
	keep := make([]string, 0, len(q.sessions))
	seen := make(map[string]bool, len(q.sessions))
	for _, id := range q.endedEmpty {
		if s := q.sessions[id]; s != nil && s.ended && len(s.agents) == 0 && !seen[id] {
			seen[id] = true
			keep = append(keep, id)
		}
	}
	q.endedEmpty = keep
}

// Eviction ranks, best candidate first (evictIdle).
const (
	evictEnded   = iota // ended, nothing queued, never blocked
	evictIdleRun        // live, nothing queued, never blocked
	evictBlocked        // ended after its stop block: the flag matters only on a respawn
	evictNever          // has notes, or live with its stop block used
)

// evictRank ranks a for eviction.
func evictRank(a *agentQ) int {
	switch {
	case len(a.notes) > 0:
		return evictNever
	case !a.stopBlocked && a.ended:
		return evictEnded
	case !a.stopBlocked:
		return evictIdleRun
	case a.ended, a.endedInLog:
		return evictBlocked
	}
	return evictNever
}

// evictIdle removes one agent entry with no queued notes, and its session
// when that leaves the session empty. It takes an ended agent that was
// never blocked first, then a live one that was never blocked, then an
// ended agent that was blocked at a stop; it never evicts a live agent
// whose stop block is used, so that agent is never blocked twice (FR-69).
// An evicted entry forgets its ended flag; the projection still refuses
// notes for an agent it shows as ended. Callers hold q.mu.
func (q *Queue) evictIdle() bool {
	var bestS string
	var bestA string
	best := evictNever
	for sid, s := range q.sessions {
		for aid, a := range s.agents {
			if r := evictRank(a); r < best {
				best, bestS, bestA = r, sid, aid
				if r == evictEnded {
					break
				}
			}
		}
		if best == evictEnded {
			break
		}
	}
	if best == evictNever {
		return false
	}
	s := q.sessions[bestS]
	delete(s.agents, bestA)
	q.tracked--
	if len(s.agents) == 0 {
		delete(q.sessions, bestS)
	}
	return true
}
