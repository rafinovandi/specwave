package steer

import (
	"sync"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Pause reasons: the payload reason of agent.pause and agent.resume
// (ARCHITECTURE §5).
const (
	// ReasonUser: the token holder paused or resumed the agent.
	ReasonUser = "user"
	// ReasonExpired: the pause lifted by itself after its maximum duration
	// (interaction.pause_max_seconds), or it was found in the log of a
	// session reopened after a server restart, whose pause flags are gone.
	ReasonExpired = "expired"
)

// MaxPaused is the most agents paused at once across all sessions. A pause
// beyond it is refused with ErrFull.
const MaxPaused = 4096

// MaxEnding is the most ends in flight Pauses records (BeginEnd). An end
// beyond it is not recorded: the resume of its agent is then best effort
// about the order, as before the record existed.
const MaxEnding = 4096

// DefaultPauseMax is the pause duration when none is configured
// (interaction.pause_max_seconds, TRD §7.3).
const DefaultPauseMax = 600 * time.Second

// Pause is one paused agent.
type Pause struct {
	SessionID string
	AgentID   string
	// Harness is the session's harness, for the pause's events.
	Harness string
	// Until is when the pause lifts by itself.
	Until time.Time
}

// Pauses holds the soft-pause flags (FR-6C, add-soft-pause). A flag lives
// in memory only: a server restart clears every pause (fail open). Each flag
// stores its expiry and is checked lazily on the hook path (Check) and by a
// periodic sweep (Expire), so a forgotten pause always lifts. The methods
// the hook path calls (Check, Drop, DropSession, BeginEnd, CancelEnd) are
// O(1); ResumeAgent and Expire walk the table (at most MaxPaused). None blocks on I/O, and all are
// safe for concurrent use. Times come from the caller, so tests drive the clock.
//
// Every change that is logged goes through a commit callback that runs
// under the lock (it submits the agent.pause or agent.resume event), so the
// events of one agent are submitted in the order the flag changed. A pause
// whose resume could not be submitted is lifted at once all the same (it
// stops denying) and its resume is retried by the next Expire, so the log
// catches up; a pause that could not be submitted is not set. The same
// owed resume is held for a pause the log of a reopened session shows but
// the table does not hold (ResumeUnheld) when its agent.resume could not be
// submitted at reopen (fix-pause-resume-retry). An owed resume is
// committed at most once: the commit that succeeds removes it in the same
// locked step; Drop and DropSession cancel it, and a new Pause replaces it.
//
// An agent's end that the hook path is submitting (BeginEnd: its
// agent.stop, or its session's session.end) is recorded until the end is
// folded (EndFolded) or refused (CancelEnd). While it is, no resume of that
// agent is committed or held by ResumeUnheld or committed by Expire: the
// ingest queue already holds the end, so an agent.resume submitted then
// would follow it in the log. Each end is recorded before it is submitted,
// under the same lock as those commits, so the order is exact.
type Pauses struct {
	max time.Duration

	mu     sync.Mutex
	m      map[string]map[string]*pauseEntry // session id → agent id → pause
	n      int                               // pauses held
	ending map[endKey]int                    // ends in flight (BeginEnd)
	ne     int                               // ends in flight, all keys
}

// endKey names an end in flight: an agent's agent.stop, or with agent ""
// its session's session.end.
type endKey struct{ session, agent string }

type pauseEntry struct {
	Pause
	// lifted: the pause no longer denies, but its agent.resume (expired)
	// is still owed to the log (an expired pause, or a pause a reopened log
	// shows; Until is then zero).
	lifted bool
}

// NewPauses returns an empty table whose pauses last max; max <= 0 means
// DefaultPauseMax.
func NewPauses(max time.Duration) *Pauses {
	if max <= 0 {
		max = DefaultPauseMax
	}
	return &Pauses{max: max, m: map[string]map[string]*pauseEntry{}, ending: map[endKey]int{}}
}

// Max returns how long a pause lasts.
func (ps *Pauses) Max() time.Duration { return ps.max }

// Pause pauses agentID in sessionID until now plus the maximum duration.
// commit runs under the lock with the new pause; false undoes it and Pause
// returns ErrNotLogged. ended, when not nil, runs under the lock too and
// refuses the pause with ErrEnded when it reports true (the steering queue
// knows the agent or its session ended). An agent already paused stays
// paused with its first expiry and added is false (nothing is logged).
// Invalid ids give ErrTarget, MaxPaused agents paused give ErrFull.
func (ps *Pauses) Pause(sessionID, agentID, harness string, now time.Time, ended func() bool, commit func(Pause) bool) (p Pause, added bool, err error) {
	if !event.ValidIdent(sessionID) || !event.ValidIdent(agentID) {
		return Pause{}, false, ErrTarget
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ended != nil && ended() {
		return Pause{}, false, ErrEnded
	}
	old := ps.get(sessionID, agentID)
	if old != nil && !old.lifted {
		return old.Pause, false, nil
	}
	if old == nil && ps.n >= MaxPaused {
		return Pause{}, false, ErrFull
	}
	p = Pause{SessionID: sessionID, AgentID: agentID, Harness: harness, Until: now.Add(ps.max)}
	if commit != nil && !commit(p) {
		return Pause{}, false, ErrNotLogged
	}
	// A lifted entry's owed resume is dropped: the new pause follows it in
	// the log, and the projection only needs the latest flag.
	if old != nil {
		old.Pause, old.lifted = p, false
		return p, true, nil
	}
	sm := ps.m[sessionID]
	if sm == nil {
		sm = map[string]*pauseEntry{}
		ps.m[sessionID] = sm
	}
	sm[agentID] = &pauseEntry{Pause: p}
	ps.n++
	return p, true, nil
}

// Resume lifts the pause of agentID in sessionID on the user's request.
// commit runs under the lock; false keeps the pause and gives ErrNotLogged.
// It reports false, with no commit, when the agent is not paused (a pause
// already lifted whose resume is owed counts as not paused: Expire logs
// it).
func (ps *Pauses) Resume(sessionID, agentID string, commit func(Pause) bool) (bool, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.resumeLocked(ps.get(sessionID, agentID), commit)
}

// ResumeAgent lifts the pauses of agentID in every session, as Resume does
// for each. It returns how many were lifted, and ErrNotLogged when any
// commit failed (those stay paused).
func (ps *Pauses) ResumeAgent(agentID string, commit func(Pause) bool) (int, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	n := 0
	var err error
	for _, sm := range ps.m {
		e := sm[agentID]
		if e == nil {
			continue
		}
		ok, e2 := ps.resumeLocked(e, commit)
		if ok {
			n++
		}
		if e2 != nil {
			err = e2
		}
	}
	return n, err
}

// resumeLocked lifts e on the user's request. Callers hold ps.mu.
func (ps *Pauses) resumeLocked(e *pauseEntry, commit func(Pause) bool) (bool, error) {
	if e == nil || e.lifted {
		return false, nil
	}
	if commit != nil && !commit(e.Pause) {
		return false, ErrNotLogged
	}
	ps.remove(e)
	return true, nil
}

// Check reports whether agentID in sessionID is paused at now: the hook
// path's O(1) lookup. A pause that has reached its expiry lifts here: commit
// runs under the lock to log its agent.resume (expired), and Check reports
// false whether or not the commit succeeded (a failed one is retried by
// Expire).
func (ps *Pauses) Check(sessionID, agentID string, now time.Time, commit func(Pause) bool) bool {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	e := ps.get(sessionID, agentID)
	if e == nil || e.lifted {
		return false
	}
	if now.Before(e.Until) {
		return true
	}
	ps.expireLocked(e, commit)
	return false
}

// Expire lifts every pause that has reached its expiry at now and retries
// the owed resumes (of an expired pause, or of a pause a reopened log shows,
// ResumeUnheld), committing an agent.resume (expired) for each. An owed
// resume whose commit succeeds is removed at once, so it is never committed
// again. A pause whose agent's end is in flight (BeginEnd) is skipped: the
// end lifts it. It returns how many resumes were committed.
func (ps *Pauses) Expire(now time.Time, commit func(Pause) bool) int {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	n := 0
	for _, sm := range ps.m {
		for _, e := range sm {
			if !e.lifted && now.Before(e.Until) {
				continue
			}
			if ps.endingLocked(e.SessionID, e.AgentID) {
				continue // its end is queued: a resume now would follow it
			}
			if ps.expireLocked(e, commit) {
				n++
			}
		}
	}
	return n
}

// expireLocked logs the expiry of e and removes it, or marks it lifted with
// its resume owed when the commit fails. Callers hold ps.mu.
func (ps *Pauses) expireLocked(e *pauseEntry, commit func(Pause) bool) bool {
	if commit != nil && !commit(e.Pause) {
		e.lifted = true
		return false
	}
	ps.remove(e)
	return true
}

// get returns the pause of agentID in sessionID, or nil. Callers hold ps.mu.
func (ps *Pauses) get(sessionID, agentID string) *pauseEntry {
	return ps.m[sessionID][agentID]
}

// remove deletes e, and its session's map when that empties. Removing
// entries while ranging over the maps is safe in Go. Callers hold ps.mu.
func (ps *Pauses) remove(e *pauseEntry) {
	sm := ps.m[e.SessionID]
	if sm == nil || sm[e.AgentID] != e {
		return
	}
	delete(sm, e.AgentID)
	ps.n--
	if len(sm) == 0 {
		delete(ps.m, e.SessionID)
	}
}

// Drop removes the pause of agentID in sessionID without logging anything:
// the agent stopped, and the projection lifts its pause at agent.stop.
func (ps *Pauses) Drop(sessionID, agentID string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if e := ps.get(sessionID, agentID); e != nil {
		ps.remove(e)
	}
}

// DropSession removes every pause of sessionID without logging anything:
// the session ended, and the projection lifts its pauses at session.end.
func (ps *Pauses) DropSession(sessionID string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.n -= len(ps.m[sessionID])
	delete(ps.m, sessionID)
}

// ResumeUnheld commits the end of a pause the log shows but the table does
// not hold (a session reopened from its log after a server restart, whose
// flags are gone; p names the session, the agent, and the harness, and its
// Until is ignored): commit runs under the lock with p only when the table
// holds no pause of the agent in the session, so a pause set at the same
// time is never followed by this resume in the log, and a resume still owed
// from an earlier reopen is not committed twice. When the agent's
// agent.stop or its session's session.end is in flight (BeginEnd), commit
// does not run and nothing is held: the end is already queued and lifts the
// pause in the projection, so no agent.resume follows it in the log. It
// reports whether commit ran and succeeded.
//
// When commit fails (a full ingest queue), the resume becomes owed in the
// same locked step: an entry that never denies (Check reports false), counts
// in Len and Has, is retried by every Expire until a commit succeeds, and is
// cancelled by Drop or DropSession or replaced by Pause, exactly as the owed
// resume of an expired pause. With MaxPaused entries held nothing is stored
// and the error is ErrFull; with an invalid id it is ErrTarget. Either way
// the resume is then lost, as before this table held it (best effort).
func (ps *Pauses) ResumeUnheld(p Pause, commit func(Pause) bool) (bool, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.get(p.SessionID, p.AgentID) != nil || ps.endingLocked(p.SessionID, p.AgentID) {
		return false, nil
	}
	p.Until = time.Time{}
	if commit == nil || commit(p) {
		return true, nil
	}
	if !event.ValidIdent(p.SessionID) || !event.ValidIdent(p.AgentID) {
		return false, ErrTarget
	}
	if ps.n >= MaxPaused {
		return false, ErrFull
	}
	sm := ps.m[p.SessionID]
	if sm == nil {
		sm = map[string]*pauseEntry{}
		ps.m[p.SessionID] = sm
	}
	sm[p.AgentID] = &pauseEntry{Pause: p, lifted: true}
	ps.n++
	return false, nil
}

// BeginEnd records that the hook path is about to submit an end: the
// agent.stop of agentID in sessionID, or, with agentID "", the session's
// session.end. It runs before the end is submitted, so a resume that
// ResumeUnheld or Expire commits for the agent after it (they skip the
// agent while the end is recorded) can never be logged after the end. The
// caller removes it with CancelEnd when the ingest queue refuses the end;
// EndFolded removes it once the end is folded. It reports false, recording
// nothing, for an invalid id or past MaxEnding ends in flight. O(1).
func (ps *Pauses) BeginEnd(sessionID, agentID string) bool {
	if !event.ValidIdent(sessionID) || (agentID != "" && !event.ValidIdent(agentID)) {
		return false
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.ne >= MaxEnding {
		return false
	}
	ps.ending[endKey{sessionID, agentID}]++
	ps.ne++
	return true
}

// CancelEnd removes one end BeginEnd recorded whose event the ingest queue
// refused. O(1).
func (ps *Pauses) CancelEnd(sessionID, agentID string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.unendLocked(endKey{sessionID, agentID})
}

// EndFolded records that an end is in the projection (the pipeline's
// publisher, on the session goroutine, for every agent.stop and
// session.end folded): it removes one end BeginEnd recorded for it, if any,
// and cancels the owed resume of agentID in sessionID, or with agentID ""
// every owed resume of the session, since the projection lifts the pause
// there. A pause that still denies is left to Drop or DropSession, which
// the hook answer calls (a paused agent's stop is never blocked, so its
// hook must still see the pause). O(1) for an agent, O(agents paused in
// the session) for a session.
func (ps *Pauses) EndFolded(sessionID, agentID string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.unendLocked(endKey{sessionID, agentID})
	if agentID != "" {
		if e := ps.get(sessionID, agentID); e != nil && e.lifted {
			ps.remove(e)
		}
		return
	}
	for _, e := range ps.m[sessionID] {
		if e.lifted {
			ps.remove(e)
		}
	}
}

// unendLocked removes one end of k, if any. Callers hold ps.mu.
func (ps *Pauses) unendLocked(k endKey) {
	c := ps.ending[k]
	if c <= 0 {
		return
	}
	if c == 1 {
		delete(ps.ending, k)
	} else {
		ps.ending[k] = c - 1
	}
	ps.ne--
}

// endingLocked reports whether the agent.stop of agentID in sessionID, or
// the session's session.end, is in flight. Callers hold ps.mu.
func (ps *Pauses) endingLocked(sessionID, agentID string) bool {
	return ps.ending[endKey{sessionID, agentID}] > 0 || ps.ending[endKey{sessionID, ""}] > 0
}

// Ending returns the number of ends in flight (BeginEnd).
func (ps *Pauses) Ending() int {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.ne
}

// Has reports whether the table holds a pause of agentID in sessionID,
// denying or with its resume still owed: either way the log will show the
// pause's end without help.
func (ps *Pauses) Has(sessionID, agentID string) bool {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.get(sessionID, agentID) != nil
}

// Len returns the number of pauses held, owed resumes included (those of
// expired pauses and those ResumeUnheld could not commit): each takes one of
// the MaxPaused slots.
func (ps *Pauses) Len() int {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.n
}
