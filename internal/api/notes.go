package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
)

// Note routes (ARCHITECTURE §8 Steering), both token-required.
const (
	notesPattern      = "POST /v1/agents/{id}/notes"
	noteDeletePattern = "DELETE /v1/agents/{id}/notes/{note_id}"
)

// maxNoteBody bounds a notes request body: 2,000 code points written as
// \uXXXX escapes (surrogate pairs for astral characters) fit with room.
const maxNoteBody = 64 << 10

// lookupTimeout bounds the wait for the session snapshots a note's target
// is looked up in. A variable for tests.
var lookupTimeout = 2 * time.Second

// Error bodies of the note routes.
const (
	errSteeringOff = "steering_disabled" // 403: interaction.steer is false
	errInvalidNote = "invalid_note"      // 400: body, text, or session selector not acceptable
	errNotRunning  = "agent_not_running" // 409: no live agent with that id, or it ended
	errAmbiguous   = "agent_ambiguous"   // 409: no session selected and the id may be live in more than one session
	errQueueFull   = "queue_full"        // 409: too many notes queued
	errNotQueued   = "not_queued"        // 409: the note was delivered, expired, withdrawn, or never queued
	errNotLogged   = "busy"              // 503: the note's event could not be submitted, or the target could not be looked up
)

// notesHandler serves POST /v1/agents/{id}/notes: queue a note for one
// running agent (FR-67). in is nil without hook ingest.
type notesHandler struct{ in *Ingest }

// ServeHTTP answers 201 {"note_id":…}, 400 for a bad body or text (not 1 to
// 2,000 characters) or a bad session selector, 403 while interaction.steer
// is false, 409 when the agent is not running (unknown, done, failed, or
// its session ended; with a selector: not live in the selected session),
// when no session is selected and the id may be live in more than one
// session, or when its queue is full, and 503 when the target could not be
// looked up in time or its session is not in memory (reopened for a retry),
// or when the steer.queued event could not be submitted (nothing is queued
// then). 401 comes from the token guard first.
//
// The optional query parameter session=<session_id> selects the session the
// note is for (user decision 2026-12-01): the note is queued only for the
// agent live in that session, and other sessions holding the same id
// (main of a session that never sent SessionEnd) do not make it ambiguous.
// The selector is token-gated like the route, so a session forged through
// the tokenless hook route can take a note only if the token holder selects
// it.
func (h notesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	st := h.in.steering()
	if st == nil {
		writeAPIError(w, http.StatusForbidden, errSteeringOff)
		return
	}
	agentID := r.PathValue("id")
	text, ok := readNoteText(r.Body)
	sessionID, selected, okSel := noteSession(r)
	if !ok || !okSel || !event.ValidIdent(agentID) || !steer.ValidText(text) {
		writeAPIError(w, http.StatusBadRequest, errInvalidNote)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), lookupTimeout)
	defer cancel()
	var target steer.Note
	var found lookup
	if selected {
		target, found = h.in.liveAgentIn(ctx, sessionID, agentID)
	} else {
		target, found = h.in.liveAgent(ctx, agentID)
	}
	switch found {
	case lookupNone:
		writeAPIError(w, http.StatusConflict, errNotRunning)
		return
	case lookupAmbiguous:
		writeAPIError(w, http.StatusConflict, errAmbiguous)
		return
	case lookupBusy:
		writeAPIError(w, http.StatusServiceUnavailable, errNotLogged)
		return
	}
	target.Text = text
	n, err := st.q.Push(target, func(n steer.Note) bool {
		return h.in.pipe.Submit(st.rec.Queued(n))
	})
	switch {
	case err == nil:
	case errors.Is(err, steer.ErrEnded), errors.Is(err, steer.ErrTarget):
		writeAPIError(w, http.StatusConflict, errNotRunning)
		return
	case errors.Is(err, steer.ErrFull):
		writeAPIError(w, http.StatusConflict, errQueueFull)
		return
	case errors.Is(err, steer.ErrText):
		writeAPIError(w, http.StatusBadRequest, errInvalidNote)
		return
	default:
		writeAPIError(w, http.StatusServiceUnavailable, errNotLogged)
		return
	}
	body, _ := json.Marshal(struct {
		NoteID string `json:"note_id"`
	}{n.ID})
	writeAPIJSON(w, http.StatusCreated, body)
}

// noteDeleteHandler serves DELETE /v1/agents/{id}/notes/{note_id}: withdraw
// a queued note (FR-6A).
type noteDeleteHandler struct{ in *Ingest }

// ServeHTTP answers 204 and records steer.withdrawn when the note was still
// queued for that agent, 409 otherwise (delivered, expired, withdrawn,
// unknown), 403 while interaction.steer is false, and 503 when the event
// could not be submitted (the note stays queued).
func (h noteDeleteHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	st := h.in.steering()
	if st == nil {
		writeAPIError(w, http.StatusForbidden, errSteeringOff)
		return
	}
	_, err := st.q.Withdraw(r.PathValue("id"), r.PathValue("note_id"), func(n steer.Note) bool {
		return h.in.pipe.Submit(st.rec.Withdrawn(n))
	})
	switch {
	case err == nil:
		hd := w.Header()
		hd.Set("Cache-Control", "no-store")
		hd.Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, steer.ErrNotLogged):
		writeAPIError(w, http.StatusServiceUnavailable, errNotLogged)
	default:
		writeAPIError(w, http.StatusConflict, errNotQueued)
	}
}

// noteSessionParam is the notes route's session selector.
const noteSessionParam = "session"

// noteSession reads the optional session selector: selected is false when
// the parameter is absent; ok is false when it is given more than once or
// is not a valid identifier (event.ValidIdent).
func noteSession(r *http.Request) (sessionID string, selected, ok bool) {
	vals, has := r.URL.Query()[noteSessionParam]
	if !has {
		return "", false, true
	}
	if len(vals) != 1 || !event.ValidIdent(vals[0]) {
		return "", true, false
	}
	return vals[0], true, true
}

// readNoteText decodes {"text": "<string>"}: one JSON object with exactly
// that member and nothing after it, at most maxNoteBody bytes.
func readNoteText(r io.Reader) (string, bool) {
	data, err := io.ReadAll(io.LimitReader(r, maxNoteBody+1))
	if err != nil || len(data) > maxNoteBody {
		return "", false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var body struct {
		Text *string `json:"text"`
	}
	if err := dec.Decode(&body); err != nil || body.Text == nil {
		return "", false
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", false // trailing data
	}
	return *body.Text, true
}

// writeAPIError writes {"error":code} with status.
func writeAPIError(w http.ResponseWriter, status int, code string) {
	body, _ := json.Marshal(struct {
		Error string `json:"error"`
	}{code})
	writeAPIJSON(w, status, body)
}

// writeAPIJSON writes a JSON body with status.
func writeAPIJSON(w http.ResponseWriter, status int, body []byte) {
	hd := w.Header()
	hd.Set("Content-Type", "application/json")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write(body) // a failed write means the client went away
}

// steering returns the steering responder, or nil when steering is off or
// there is no ingest.
func (in *Ingest) steering() *steering {
	if in == nil {
		return nil
	}
	return in.steer
}

// lookup is the outcome of liveAgent.
type lookup int

const (
	lookupNone      lookup = iota // no session may hold the id live
	lookupOne                     // exactly one, in memory: the target
	lookupAmbiguous               // more than one session may hold it
	lookupBusy                    // a snapshot timed out, or the only holder is not in memory
)

// liveAgent finds the one session in which agentID is a live agent (queued,
// running, or blocked) and returns the note target for it. It fails closed
// (ARCHITECTURE §11): the hook route takes no token, so another local
// process can make "main" live in a made-up session, and the note must
// never go there while the real session may hold the id too. The holders
// counted are
//
//   - each session in memory whose projection shows the id live;
//   - each session the steering record shows open and possibly holding
//     the id that is not in memory (steer.Holders: evicted as least
//     recently used, which made-up sessions can force) or left memory
//     during the lookup, or every session when that record overflowed.
//
// A snapshot that does not come back within ctx (a busy or stuck session)
// answers lookupBusy: that session may hold the id.
//
// One holder in memory is the target (lookupOne); one holder not in memory
// is reopened for a retry (lookupBusy); more than one is lookupAmbiguous.
func (in *Ingest) liveAgent(ctx context.Context, agentID string) (steer.Note, lookup) {
	sessions := in.pipe.Sessions()
	probes := make([]holderProbe, len(sessions))
	var wg sync.WaitGroup
	sem := make(chan struct{}, lookupWorkers)
	for i, sid := range sessions {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			probes[i] = in.probe(ctx, sid, agentID)
		}()
	}
	wg.Wait()
	var target steer.Note
	live := 0
	inMemory := make(map[string]bool, len(sessions))
	for i, sid := range sessions {
		p := probes[i]
		if p.timedOut {
			return steer.Note{}, lookupBusy // it did not answer and may hold the id
		}
		if !p.ok {
			// Left memory since Sessions: it was recorded before it went,
			// so the steering record below decides for it.
			continue
		}
		inMemory[sid] = true
		if p.live {
			live++
			target = steer.Note{SessionID: sid, AgentID: agentID, AgentType: p.agentType, Harness: p.harness}
		}
	}
	away, overflow := in.steer.holders.Find(agentID, func(sid string) bool { return inMemory[sid] })
	switch {
	case overflow:
		return steer.Note{}, lookupAmbiguous
	case live+len(away) == 0:
		return steer.Note{}, lookupNone
	case live+len(away) > 1:
		return steer.Note{}, lookupAmbiguous
	case len(away) == 1:
		in.pipe.Warm(away[0]) // a retry finds it in memory
		return steer.Note{}, lookupBusy
	}
	return target, lookupOne
}

// liveAgentIn returns the note target for agentID in the selected session
// sessionID (the session selector). Only that session is asked, so no other
// session can make the note ambiguous: lookupOne when the agent is live
// there; lookupNone when it is not, or when the session is neither in
// memory nor recorded open with that agent (no session is opened for an id
// the server has not seen); lookupBusy when the snapshot timed out, or the
// session is recorded open with that agent but not in memory (reopened for
// a retry).
func (in *Ingest) liveAgentIn(ctx context.Context, sessionID, agentID string) (steer.Note, lookup) {
	p := in.probe(ctx, sessionID, agentID)
	switch {
	case p.timedOut:
		return steer.Note{}, lookupBusy
	case p.live:
		return steer.Note{SessionID: sessionID, AgentID: agentID, AgentType: p.agentType, Harness: p.harness}, lookupOne
	case p.ok:
		return steer.Note{}, lookupNone
	}
	if in.steer.holders.MayHold(sessionID, agentID) {
		in.pipe.Warm(sessionID) // a retry finds it in memory
		return steer.Note{}, lookupBusy
	}
	return steer.Note{}, lookupNone
}

// lookupWorkers is how many session snapshots liveAgent takes at once.
const lookupWorkers = 8

// holderProbe is what liveAgent keeps of one session's snapshot.
type holderProbe struct {
	timedOut  bool // ctx ran out before the snapshot came back
	ok        bool // the snapshot came back
	live      bool // agentID is live there, under a usable harness
	agentType string
	harness   string
}

// probe snapshots sessionID and reports whether agentID is live in it.
func (in *Ingest) probe(ctx context.Context, sessionID, agentID string) holderProbe {
	s, ok := in.pipe.State(ctx, sessionID)
	if !ok {
		return holderProbe{timedOut: ctx.Err() != nil}
	}
	ag := s.Agents[agentID]
	if ag == nil || !liveStatus(ag.Status) || !event.ValidIdent(s.Session.Harness) {
		return holderProbe{ok: true}
	}
	return holderProbe{ok: true, live: true, agentType: ag.Type, harness: s.Session.Harness}
}

// liveStatus reports whether an agent with status st can still take a note.
func liveStatus(st string) bool {
	switch st {
	case project.AgentQueued, project.AgentRunning, project.AgentBlocked:
		return true
	}
	return false
}
