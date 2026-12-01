package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/steer"
)

// Pause routes (ARCHITECTURE §8 Steering, add-soft-pause), both
// token-required.
const (
	pausePattern  = "PUT /v1/agents/{id}/pause"
	resumePattern = "DELETE /v1/agents/{id}/pause"
)

// Error bodies of the pause routes, beside those of the note routes.
const (
	errInvalidPause = "invalid_pause" // 400: an id that is not an identifier, or a bad session selector
	errPauseFull    = "pause_full"    // 409: steer.MaxPaused agents are paused
)

// pauseHandler serves PUT /v1/agents/{id}/pause: pause one running agent
// (FR-6C). While it is paused, each of its PreToolUse hooks is denied with
// the fixed reason, until DELETE or interaction.pause_max_seconds.
type pauseHandler struct{ in *Ingest }

// ServeHTTP answers 204 and records agent.pause (reason user) when the
// agent was not paused (204 with nothing recorded when it already was;
// its first expiry stands), 400 for an id or session selector that is not
// an identifier, 403 while interaction.steer is false, 409
// agent_not_running when the agent is not live (unknown, done, failed, or
// its session ended; with a selector: not live in that session), 409
// agent_ambiguous when no session is selected and the id may be live in
// more than one session, 409 pause_full at steer.MaxPaused, and 503 busy
// when the target could not be looked up in time or the agent.pause event
// could not be submitted (nothing is paused then). The target is found as
// for a note (notes.go: liveAgent, liveAgentIn), with the same optional
// session selector. The request body is not read. 401 comes from the token
// guard first.
func (h pauseHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	st := h.in.steering()
	if st == nil {
		writeAPIError(w, http.StatusForbidden, errSteeringOff)
		return
	}
	agentID := r.PathValue("id")
	sessionID, selected, okSel := noteSession(r)
	if !okSel || !event.ValidIdent(agentID) {
		writeAPIError(w, http.StatusBadRequest, errInvalidPause)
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
	_, _, err := st.pauses.Pause(target.SessionID, target.AgentID, target.Harness, h.in.now(),
		func() bool { return st.q.Ended(target.SessionID, target.AgentID) },
		func(p steer.Pause) bool { return h.in.pipe.Submit(st.rec.Paused(p)) })
	switch {
	case err == nil:
		writeNoContent(w)
	case errors.Is(err, steer.ErrEnded), errors.Is(err, steer.ErrTarget):
		writeAPIError(w, http.StatusConflict, errNotRunning)
	case errors.Is(err, steer.ErrFull):
		writeAPIError(w, http.StatusConflict, errPauseFull)
	default:
		writeAPIError(w, http.StatusServiceUnavailable, errNotLogged)
	}
}

// resumeHandler serves DELETE /v1/agents/{id}/pause: resume a paused agent
// (FR-6C).
type resumeHandler struct{ in *Ingest }

// ServeHTTP answers 204 and records agent.resume (reason user) for each
// pause it lifts: the agent's pause in the selected session, or without a
// selector its pauses in every session (resuming only ever lifts a
// refusal, so no target lookup is needed). An agent that is not paused
// also gets 204, with nothing recorded. 400 for an id or session selector
// that is not an identifier, 403 while interaction.steer is false, 503
// busy when an agent.resume event could not be submitted (that pause stays
// until a retry or its expiry). 401 comes from the token guard first.
func (h resumeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	st := h.in.steering()
	if st == nil {
		writeAPIError(w, http.StatusForbidden, errSteeringOff)
		return
	}
	agentID := r.PathValue("id")
	sessionID, selected, okSel := noteSession(r)
	if !okSel || !event.ValidIdent(agentID) {
		writeAPIError(w, http.StatusBadRequest, errInvalidPause)
		return
	}
	commit := st.resumed(steer.ReasonUser)
	var err error
	if selected {
		_, err = st.pauses.Resume(sessionID, agentID, commit)
	} else {
		_, err = st.pauses.ResumeAgent(agentID, commit)
	}
	if err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, errNotLogged)
		return
	}
	writeNoContent(w)
}

// writeNoContent writes 204 with the API's cache and sniffing headers.
func writeNoContent(w http.ResponseWriter) {
	hd := w.Header()
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNoContent)
}
