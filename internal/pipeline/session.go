package pipeline

import (
	"context"
	"errors"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/store"
)

// session is one live session: its goroutine owns log, state, enrichers,
// and lastID; nothing else touches them.
type session struct {
	p    *Pipeline
	id   string
	in   chan event.Event // closed by the dispatcher only
	snap chan chan project.State
	done chan struct{} // closed when the goroutine has exited
	used uint64        // dispatcher-only LRU stamp

	log       *store.Session // nil: memory only
	state     project.State
	enrichers []Enricher
	lastID    string

	// pending holds pipeline_error notes of stage panics, committed after
	// the event being processed (process) or after open: a note made in
	// the middle of an event's commit (an append panic) must not take an id
	// slot before that event, and one made while open recovers the log must
	// neither precede the recovered events nor miss the log.
	pending []pendingNote
	// inNote is set while a pipeline_error note is committed: a panic in
	// the note's own processing is counted and logged only, never noted
	// again, so a stage that fails on every event cannot recurse.
	inNote bool
}

// pendingNote is a pipeline_error note not yet committed: the stage it
// reports (the stage the note must skip), its payload, and how many panics
// of that stage it stands for since the last flush.
type pendingNote struct {
	stage   string
	payload map[string]any
	count   int
}

func newSession(p *Pipeline, id string) *session {
	return &session{
		p:    p,
		id:   id,
		in:   make(chan event.Event, p.opts.SessionQueue),
		snap: make(chan chan project.State),
		done: make(chan struct{}),
	}
}

// run opens and recovers the session, then processes events until the
// dispatcher closes the inbox.
func (s *session) run() {
	defer s.p.wg.Done()
	defer close(s.done)
	defer s.p.alive.Add(-1) // before done closes: an evict waiting on done sees it
	s.open()
	for {
		select {
		case e, ok := <-s.in:
			if !ok {
				s.close()
				return
			}
			s.process(e)
		case reply := <-s.snap:
			reply <- s.state.Clone()
		}
	}
}

// snapshot asks the goroutine for a copy of the state.
func (s *session) snapshot(ctx context.Context) (project.State, bool) {
	reply := make(chan project.State, 1)
	select {
	case s.snap <- reply:
	case <-s.done:
		return project.State{}, false
	case <-ctx.Done():
		return project.State{}, false
	}
	select {
	case st := <-reply:
		return st, true
	case <-ctx.Done():
		return project.State{}, false
	}
}

// open recovers the session's log into the projection and builds its
// enrichers. Any failure leaves a working in-memory session.
func (s *session) open() {
	defer s.flushNotes()
	s.state = project.New()
	s.enrichers = make([]Enricher, 0, len(s.p.opts.Enrichers))
	for i, mk := range s.p.opts.Enrichers {
		if en := s.build(i, mk); en != nil {
			s.enrichers = append(s.enrichers, en)
		}
	}
	st := s.p.opts.Store
	if st == nil {
		return
	}
	fold := func(e event.Event) error {
		s.apply(e)
		return nil
	}
	log, rec, err := st.OpenSessionFunc(s.id, fold)
	s.log = log
	if rec.LastID != "" {
		s.lastID = rec.LastID
	}
	if err != nil {
		// A refused id (case conflict, Windows device name) gives no log; an
		// I/O failure gives a degraded one. Both keep going in memory.
		s.p.log.Warn("pipeline: session log not usable; continuing in memory",
			"session", s.id, "err", err)
	}
	if rec.Skipped.Total() > 0 || rec.TornBytes > 0 {
		s.p.log.Warn("pipeline: session recovered with skipped lines",
			"session", s.id, "recovered", rec.Recovered, "skipped", rec.Skipped.Total(), "torn_bytes", rec.TornBytes)
	}
	if rec.Recovered > 0 {
		s.recovered()
	}
}

// recovered hands a copy of the recovered State to Options.Recovered. A
// panic is counted and logged only: it is not an event-path stage, and the
// session keeps its State.
func (s *session) recovered() {
	f := s.p.opts.Recovered
	if f == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			s.p.panics.Add(1)
			s.p.log.Warn("pipeline: recovered callback panicked", "session", s.id)
		}
	}()
	f(s.id, s.state.Clone())
}

// build calls one enricher factory under recover. A panic leaves that
// enricher out of this session and records a pipeline_error note (stage
// enrich, with the enricher's index and factory: true).
func (s *session) build(i int, mk func(string) Enricher) (en Enricher) {
	defer func() {
		if r := recover(); r != nil {
			s.panicked("enrich", map[string]any{"enricher": i, "factory": true})
			en = nil
		}
	}()
	return mk(s.id)
}

func (s *session) close() {
	if s.log == nil {
		return
	}
	if err := s.log.Close(); err != nil {
		s.p.log.Warn("pipeline: session log close failed", "session", s.id, "err", err)
	}
	s.log = nil
}

// process runs one event through every stage, then commits the notes of
// any stage that panicked on it.
func (s *session) process(e event.Event) {
	defer s.flushNotes()
	// Order the id before the enrichers see e: an enricher that derives
	// events names e by its id (the correlator's raw_ref "event:<id>", the
	// stage detector's trigger_id) and takes later ids for them, so e must
	// already hold the id it is logged under. commit checks again for what
	// the enrichers return.
	s.order(&e)
	evs := []event.Event{e}
	for i, en := range s.enrichers {
		next := make([]event.Event, 0, len(evs))
		for _, x := range evs {
			out, ok := s.enrich(i, en, x)
			if !ok {
				next = append(next, x) // the enricher is skipped for this event
				continue
			}
			next = append(next, out...)
		}
		evs = next
	}
	for _, x := range evs {
		s.commit(x)
	}
}

// enrich runs one enricher under recover. ok is false after a panic, which
// is also recorded as a note.
func (s *session) enrich(i int, en Enricher, e event.Event) (out []event.Event, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			s.panicked("enrich", map[string]any{"enricher": i})
			out, ok = nil, false
		}
	}()
	return en.Enrich(e), true
}

// commit redacts, orders, fits, appends, projects, and publishes one event.
func (s *session) commit(e event.Event) {
	if e.SessionID != s.id {
		// An enricher must not move events between sessions.
		e.SessionID = s.id
	}
	e = s.redact(e)
	s.order(&e)
	e, data, changed := Fit(e, MaxLine)
	if changed {
		s.p.truncated.Add(1)
	}
	if !s.appendLog(e) {
		return
	}
	s.lastID = e.ID
	s.apply(e)
	s.publish(e, data)
}

// order gives e a fresh event.NewID when its id is not a canonical id
// greater than the last one appended, so log order, the projection cursor,
// and SSE ids increase together.
func (s *session) order(e *event.Event) {
	if e.ID <= s.lastID || !event.ValidID(e.ID) {
		e.ID = event.NewID()
		s.p.reassigned.Add(1)
	}
}

// redact masks e. A panic in the redactor (it should never) fails closed:
// the payload is replaced, Extra dropped, and a pipeline_error note (stage
// redact) is recorded.
func (s *session) redact(e event.Event) (out event.Event) {
	rf := s.p.opts.Redact
	if rf == nil {
		return e
	}
	defer func() {
		if r := recover(); r != nil {
			s.p.redactFailed.Add(1)
			out = e
			out.Payload = []byte(`{"redaction_failed":true}`)
			out.Extra = nil
			s.panicked("redact", nil)
		}
	}()
	out, failed := rf(e)
	if failed {
		s.p.redactFailed.Add(1)
	}
	return out
}

// appendLog writes e and reports whether it should be projected: after a
// successful write, and also when the session runs in memory (no log, or a
// degraded store), so the live view keeps working (ARCHITECTURE §15).
func (s *session) appendLog(e event.Event) (project bool) {
	if s.log == nil {
		s.p.appendFailed.Add(1)
		return true
	}
	err := s.safeAppend(e)
	switch {
	case err == nil:
		s.p.appended.Add(1)
		return true
	case errors.Is(err, store.ErrDegraded), errors.Is(err, store.ErrClosed):
		s.p.appendFailed.Add(1)
		return true
	default:
		// ErrInvalidEvent or ErrEventTooLarge: cannot happen after commit's
		// checks and Fit. Projecting an event the log does not hold would
		// make replay differ, so it is dropped.
		s.p.appendFailed.Add(1)
		s.p.log.Warn("pipeline: event refused by the store", "session", s.id, "kind", string(e.Kind), "err", err)
		return false
	}
}

// safeAppend appends e under recover. A panic counts as a degraded write
// (the event stays in memory, ARCHITECTURE §15) and records a
// pipeline_error note (stage append).
func (s *session) safeAppend(e event.Event) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = store.ErrDegraded
			s.panicked("append", nil)
		}
	}()
	if f := s.p.opts.appendFn; f != nil {
		return f(s.log, e)
	}
	return s.log.Append(e)
}

// apply folds e into the state. Apply never fails by contract; a panic is
// recorded as a pipeline_error note (stage project) and the event is
// skipped in the projection only (it stays in the log).
func (s *session) apply(e event.Event) {
	defer func() {
		if r := recover(); r != nil {
			s.p.log.Warn("pipeline: projector panicked", "session", s.id, "kind", string(e.Kind))
			s.panicked("project", nil)
		}
	}()
	if f := s.p.opts.applyFn; f != nil {
		s.state = f(s.state, e)
		return
	}
	s.state = project.Apply(s.state, e)
}

func (s *session) publish(e event.Event, data []byte) {
	pub := s.p.opts.Publisher
	if pub == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			s.panicked("publish", nil)
		}
	}()
	pub.Publish(e, data)
}

// panicked counts a stage panic and records it as a pipeline_error note in
// this session naming the stage (enrich, redact, append, project, publish).
// Panics of one stage between two flushes (one event with what enrichers
// derived from it, or one open with its recovered log) share one note whose
// count says how many there were, so a log whose recovery panics on every
// line gains one note per open, not one per line (which the next open
// would recover, and panic on, again).
// The note carries the stage only, never the panic value, which could hold
// event content. It is queued and committed by commitNote (flushNotes,
// after the event or after open), which skips the failing stage; a panic while a note is being committed is counted and logged
// only (inNote), so a stage that fails on every event gives one note per
// event and never recurses.
func (s *session) panicked(stage string, extra map[string]any) {
	s.p.panics.Add(1)
	s.p.log.Warn("pipeline: stage panicked", "session", s.id, "stage", stage)
	if s.inNote {
		return
	}
	for i := range s.pending {
		if s.pending[i].stage == stage {
			s.pending[i].count++ // one note per stage per event or open
			return
		}
	}
	payload := map[string]any{"type": NotePipelineError, "stage": stage}
	for k, v := range extra {
		payload[k] = v
	}
	s.pending = append(s.pending, pendingNote{stage: stage, payload: payload, count: 1})
}

// flushNotes commits the queued pipeline_error notes in order.
func (s *session) flushNotes() {
	for len(s.pending) > 0 {
		pn := s.pending[0]
		s.pending = s.pending[1:]
		pn.payload["count"] = pn.count
		s.commitNote(s.p.note(s.id, s.state.Session.Harness, pn.payload), pn.stage)
	}
	s.pending = nil
}

// commitNote orders, fits, appends, projects, and publishes a note made by
// this package, skipping the stage that failed (failed): a note after an
// append panic stays in memory as a degraded write would; one after a
// projector panic is logged and published but not projected; one after a
// publisher panic is not published. Enrichers and the redactor never see
// these notes: they hold a stage name and counters, no content.
func (s *session) commitNote(n event.Event, failed string) {
	s.inNote = true
	defer func() { s.inNote = false }()
	if n.ID <= s.lastID || !event.ValidID(n.ID) {
		n.ID = event.NewID()
		s.p.reassigned.Add(1)
	}
	n, data, _ := Fit(n, MaxLine)
	if failed == "append" {
		s.p.appendFailed.Add(1)
	} else if !s.appendLog(n) {
		return
	}
	s.lastID = n.ID
	if failed != "project" {
		s.apply(n)
	}
	if failed != "publish" {
		s.publish(n, data)
	}
}
