package api

import (
	"context"
	"slices"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
)

// steering is the hook-side half of the steering queue (add-steering-queue,
// ARCHITECTURE §7.5): a Settler that delivers queued notes in hook
// responses and tracks agent lifecycles for expiry. It exists only while
// interaction.steer is true. It reads only the normalized events of a hook,
// never the raw body, so no hook can enqueue or alter a note (SEC-11).
type steering struct {
	q *steer.Queue
	// pauses holds the soft-pause flags (add-soft-pause, FR-6C).
	pauses *steer.Pauses
	rec    steer.Recorder
	// holders records the open sessions and the agent ids that may be live
	// in each, for the notes route's count of a session no longer in
	// memory (liveAgent).
	holders *steer.Holders
	in      *Ingest
	// submit is a test seam (IngestOptions.steerSubmit) for every
	// agent.resume commit made through resumed: the user resume of the
	// DELETE route, a pause expiring on the hook path (Check) or in the
	// sweep, and the restart resume of a reopened session. nil means
	// in.pipe.Submit, as in production.
	submit func(e event.Event, submit func(event.Event) bool) bool
}

// publisher records each folded event in s.holders, then hands it to next.
// A folded agent.stop or session.end also ends its in-flight record in the
// pause table and cancels the owed resumes it lifts (Pauses.EndFolded,
// fix-pause-resume-retry). Both are short and never block on I/O, and
// neither panics out (the pipeline recovers a publisher panic anyway).
func (s *steering) publisher(next pipeline.Publisher) pipeline.Publisher {
	return pipeline.PublisherFunc(func(e event.Event, data []byte) {
		s.holders.Observe(e)
		switch e.Kind {
		case event.KindAgentStop:
			s.pauses.EndFolded(e.SessionID, e.Agent.ID)
		case event.KindSessionEnd:
			s.pauses.EndFolded(e.SessionID, "")
		}
		if next != nil {
			next.Publish(e, data)
		}
	})
}

var _ Settler = (*steering)(nil)

// Respond is RespondSettle with the delivery confirmed at once. The hook
// handler never calls it (it asks a Settler through RespondSettle).
func (s *steering) Respond(ctx context.Context, h Hook) ([]byte, bool) {
	body, settle, ok := s.RespondSettle(ctx, h)
	if ok && settle != nil {
		settle(true)
	}
	return body, ok
}

// RespondSettle answers one hook (O(1), no I/O; NFR-01):
//
//   - tool.pre of a paused agent: the pause refusal, rendered by the
//     harness adapter with its fixed reason (FR-6C); a tool the harness
//     exempts (Claude Code's SubagentHandback, which delivers a sub-agent's
//     report) passes with no body, and the adapter reads the event's
//     payload once to decide. Pause wins over notes: they stay queued, and
//     a paused agent's tool.post carries none either. A pause past its
//     expiry lifts here instead (agent.resume, expired).
//   - tool.pre, tool.post: the oldest note queued for the hook's agent (in
//     Relay mode, for any agent of the session at the orchestrator's hook),
//     rendered by the harness adapter as context (FR-68).
//   - agent.stop: the oldest note as a block, once per agent (FR-69);
//     otherwise the agent ends and its queued notes expire (FR-6A). A paused
//     agent is never blocked (it is sent no new instruction): it ends. Its
//     pause is dropped either way; the projection lifts it at agent.stop.
//   - session.end: every note of the session expires, and every pause of
//     the session is dropped (the projection lifts them at session.end).
//   - session.start, agent.spawn: the session or agent takes notes again.
//
// It passes on every other hook, and delivers nothing when the pipeline
// refused one of the hook's events (a full queue would drop the delivery
// event too, and every delivery must be logged, SEC-11); a pause still
// denies then, and is dropped at a stop or session end only when the
// pipeline took that event, so the projection drops it too. settle(true)
// submits steer.delivered; settle(false) returns the note to the head of
// its queue.
func (s *steering) RespondSettle(_ context.Context, h Hook) ([]byte, func(bool), bool) {
	e, ok := lifecycleEvent(h.Events)
	if !ok {
		return nil, nil, false
	}
	switch e.Kind {
	case event.KindSessionStart:
		s.q.StartSession(e.SessionID)
	case event.KindAgentSpawn:
		s.q.Spawn(e.SessionID, e.Agent.ID)
	case event.KindSessionEnd:
		s.expire(s.q.EndSession(e.SessionID), steer.ViaSessionEnd)
		if h.Accepted {
			s.pauses.DropSession(e.SessionID)
		}
	case event.KindToolPre, event.KindToolPost:
		if s.paused(e) {
			if e.Kind == event.KindToolPre {
				return s.renderPause(h.Harness, e)
			}
			return nil, nil, false // notes wait for the resume
		}
		if !h.Accepted {
			return nil, nil, false
		}
		d, ok := s.q.Take(e.SessionID, e.Agent.ID, string(e.Kind))
		if !ok {
			return nil, nil, false
		}
		return s.render(h.Harness, e.Kind, d)
	case event.KindAgentStop:
		if !h.Accepted {
			// Not answered, so not ended either: the agent's notes stay
			// queued for its next hook or stop.
			return nil, nil, false
		}
		if s.paused(e) {
			s.pauses.Drop(e.SessionID, e.Agent.ID)
			s.expire(s.q.EndAgent(e.SessionID, e.Agent.ID), steer.ViaAgentStop)
			return nil, nil, false
		}
		s.pauses.Drop(e.SessionID, e.Agent.ID) // an owed resume: agent.stop lifts it
		d, block, expired := s.q.Stop(e.SessionID, e.Agent.ID)
		s.expire(expired, steer.ViaAgentStop)
		if !block {
			return nil, nil, false
		}
		return s.render(h.Harness, e.Kind, d)
	}
	return nil, nil, false
}

// submitHook submits one normalized event of a hook (the hook handler's
// pipeline.Submit). An agent.stop or session.end is recorded in the pause
// table as an end in flight before it is submitted, and the record is
// removed again when the ingest queue refuses it (Pauses.BeginEnd,
// CancelEnd; the publisher removes it once the end is folded). A restart
// resume for that agent is then neither submitted nor held by the
// session's recovery, and the sweep commits no resume for it, so no
// agent.resume follows the end in the log, even when the end is the first
// hook that reopens the session (fix-pause-resume-retry). O(1), no I/O.
func (s *steering) submitHook(e event.Event) bool {
	agent := ""
	switch e.Kind {
	case event.KindAgentStop:
		agent = e.Agent.ID
	case event.KindSessionEnd:
	default:
		return s.in.pipe.Submit(e)
	}
	recorded := s.pauses.BeginEnd(e.SessionID, agent)
	ok := s.in.pipe.Submit(e)
	if !ok && recorded {
		s.pauses.CancelEnd(e.SessionID, agent)
	}
	return ok
}

// paused reports whether the agent of e is paused now. A pause past its
// expiry lifts here, logging agent.resume with reason expired.
func (s *steering) paused(e event.Event) bool {
	return s.pauses.Check(e.SessionID, e.Agent.ID, s.in.now(), s.resumed(steer.ReasonExpired))
}

// resumed returns the commit that submits agent.resume with reason.
func (s *steering) resumed(reason string) func(steer.Pause) bool {
	return func(p steer.Pause) bool {
		e := s.rec.Resumed(p, reason)
		if s.submit != nil {
			return s.submit(e, s.in.pipe.Submit)
		}
		return s.in.pipe.Submit(e)
	}
}

// renderPause asks the harness adapter for the pause refusal of the
// PreToolUse behind e. Nothing is logged for a refusal: the pause's
// agent.pause event already says the agent's tool calls are refused. A
// harness that cannot render it, or a tool call the harness exempts from
// the pause (Claude Code's SubagentHandback, which carries a sub-agent's
// report; user decision 2026-12-01), gets no answer and no note: the call
// passes and the notes wait for the resume.
func (s *steering) renderPause(harness string, e event.Event) ([]byte, func(bool), bool) {
	ad, ok := s.in.registry.Lookup(harness)
	if !ok {
		return nil, nil, false
	}
	body, ok := ad.Pause(e)
	if !ok {
		return nil, nil, false
	}
	return body, nil, true
}

// sweep lifts the expired pauses every tick until ctx ends, logging
// agent.resume with reason expired for each (interaction.pause_max_seconds,
// FR-6C), and retries the resumes that could not be submitted before: those
// of expired pauses and the restart resumes of reopened sessions (recovered,
// fix-pause-resume-retry). It runs on its own goroutine, off the hook path.
func (s *steering) sweep(ctx context.Context, every time.Duration, done chan<- struct{}) {
	defer close(done)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			func() {
				defer func() {
					if v := recover(); v != nil {
						s.in.log.Warn("pause sweep panicked")
					}
				}()
				s.pauses.Expire(s.in.now(), s.resumed(steer.ReasonExpired))
			}()
		}
	}
}

// render asks the harness adapter for the note body. A harness that cannot
// render it gets the note back in the queue.
func (s *steering) render(harness string, at event.Kind, d steer.Delivery) ([]byte, func(bool), bool) {
	ad, ok := s.in.registry.Lookup(harness)
	var body []byte
	if ok {
		body, ok = ad.Note(at, d.Text)
	}
	if !ok {
		s.q.Return(d)
		return nil, nil, false
	}
	return body, func(sent bool) {
		if !sent {
			s.q.Return(d)
			return
		}
		// Best effort after the write: the harness may have the note even
		// if the write failed, so it is logged as delivered (design).
		s.in.pipe.Submit(s.rec.Delivered(d))
	}, true
}

// expire records steer.expired for each note.
func (s *steering) expire(notes []steer.Note, via string) {
	for _, n := range notes {
		s.in.pipe.Submit(s.rec.Expired(n, via))
	}
}

// recovered reconciles the queue with a session reopened from its log
// (pipeline.Options.Recovered: on the session goroutine, off the hook path,
// NFR-01). The queue lives in memory and is rebuilt only from live API
// calls, so a note the log shows queued from before a restart can never be
// delivered: it is recorded as steer.expired without via (FR-6A), which
// also ends the 409 a withdrawal of it would get. An agent the log shows
// blocked at a stop keeps its once-only flag, so it is never blocked again
// (FR-69). The projection keeps an agent's last project.MaxNotesPerAgent
// notes; an agent whose stop-block note was pushed out of them is not
// marked.
//
// It also records the session's live agents in s.holders (or forgets the
// session when it has ended), since the publisher never sees recovered
// events.
func (s *steering) recovered(sessionID string, st project.State) {
	ids := make([]string, 0, len(st.Agents))
	for id := range st.Agents {
		ids = append(ids, id)
	}
	slices.Sort(ids) // expire in a stable order
	var live []string
	for _, id := range ids {
		if liveStatus(st.Agents[id].Status) {
			live = append(live, id)
		}
	}
	s.holders.Reset(sessionID, !st.Session.EndedAt.IsZero(), live)
	harness := st.Session.Harness
	if !event.ValidIdent(harness) {
		harness = ""
	}
	// A pause the log shows that this server does not hold (a restart
	// cleared it, fail open) has ended: log it as expired so the
	// projection, and a replay, show the agent resumed (add-soft-pause).
	// When the ingest queue refuses it, the pause table holds it as an
	// owed resume that the sweep retries (fix-pause-resume-retry); a
	// resume already owed from an earlier reopen is not submitted again,
	// and none is submitted or held for an agent whose agent.stop, or whose
	// session's session.end, the hook path has already queued (submitHook):
	// that end lifts the pause. Only at the table's cap is it lost (one
	// warning, no ids).
	full := false
	for _, id := range ids {
		if !st.Agents[id].Paused {
			continue
		}
		p := steer.Pause{SessionID: sessionID, AgentID: id, Harness: harness}
		if _, err := s.pauses.ResumeUnheld(p, s.resumed(steer.ReasonExpired)); err == steer.ErrFull {
			full = true
		}
	}
	if full {
		s.in.log.Warn("restart resume not retried: pause table full")
	}
	var agents []steer.RecoveredAgent
	for _, id := range ids {
		ag := st.Agents[id]
		ra := steer.RecoveredAgent{AgentID: id, AgentType: ag.Type,
			Ended: !liveStatus(ag.Status) || !st.Session.EndedAt.IsZero()}
		for _, n := range ag.Notes {
			switch {
			case n.Status == project.NoteQueued:
				ra.Queued = append(ra.Queued, n.ID)
			case n.Status == project.NoteDelivered && n.Via == steer.ViaAgentStop:
				ra.StopBlocked = true
			}
		}
		if ra.StopBlocked || len(ra.Queued) > 0 {
			agents = append(agents, ra)
		}
	}
	if len(agents) == 0 {
		return
	}
	s.expire(s.q.Recover(sessionID, harness, agents), "")
}

// lifecycleEvent returns the first of a hook's events whose kind steering
// acts on. A hook the adapter turned into a note (an invalid identifier, a
// decode error) has none.
func lifecycleEvent(evs []event.Event) (event.Event, bool) {
	for _, e := range evs {
		switch e.Kind {
		case event.KindToolPre, event.KindToolPost, event.KindAgentStop,
			event.KindAgentSpawn, event.KindSessionStart, event.KindSessionEnd:
			return e, true
		}
	}
	return event.Event{}, false
}
