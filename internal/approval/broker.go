package approval

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Outcome is how a request was resolved: the payload "outcome" of
// approval.decision (ARCHITECTURE §5, §6 Request.outcome).
type Outcome string

// Outcomes. Only OutcomeAllow and OutcomeDeny come from a human and only
// they are ever rendered into a harness response.
const (
	OutcomeAllow    Outcome = "allow"
	OutcomeDeny     Outcome = "deny"
	OutcomeExpired  Outcome = "expired"
	OutcomeReleased Outcome = "released"
)

// Human reports whether o is a human decision (allow or deny).
func (o Outcome) Human() bool { return o == OutcomeAllow || o == OutcomeDeny }

// Payload "by" values of approval.decision: who or what resolved the
// request. ByUser is the token-holding dashboard user; the others name the
// non-human path, each of which answers with an empty body.
const (
	ByUser       = "user"
	ByTimeout    = "timeout"
	ByNoViewer   = "no_viewer"
	ByViewerLeft = "viewer_left"
	ByCancelled  = "cancelled"
	ByShutdown   = "shutdown"
	ByError      = "error"
)

// ResolvedCapacity is how many resolved request ids the broker remembers, so
// that a decision posted after resolution is told apart from an unknown id.
// It matches the projector's resolved-request capacity.
const ResolvedCapacity = 1000

// MaxMessage is the longest deny message Decide accepts, in Unicode code
// points (the projector's content limit, ARCHITECTURE §6).
const MaxMessage = 2000

// Errors returned by Decide.
var (
	// ErrUnknown: no request with that id was ever held, or it was
	// forgotten (beyond ResolvedCapacity). HTTP 404.
	ErrUnknown = errors.New("approval: unknown request")
	// ErrResolved: the request is no longer pending (decided, expired, or
	// released). HTTP 409.
	ErrResolved = errors.New("approval: request already resolved")
	// ErrInvalid: the decision is not allow or deny, or its message is not
	// acceptable (allow with a message, too long, invalid UTF-8). HTTP 400.
	ErrInvalid = errors.New("approval: invalid decision")
)

// Request is one permission request, in neutral terms.
type Request struct {
	// ID is the request id: the approval.request event id (ARCHITECTURE §5
	// request_id).
	ID string
	// SessionID, Harness and AgentID attribute the approval.decision event.
	SessionID string
	Harness   string
	AgentID   string
	// Tool and Command are what the harness asks to run, kept in memory
	// only for the live card (ARCHITECTURE §7.4: with capture off the
	// logged request holds no command text). They are never logged.
	Tool    string
	Command string
	// Arrived is when the request arrived (the approval.request event ts);
	// duration_ms is measured from it.
	Arrived time.Time
}

// Decision is a human decision handed to Hold's render function.
type Decision struct {
	Outcome Outcome // OutcomeAllow or OutcomeDeny
	Message string  // deny reason, "" for allow
	By      string  // always ByUser
}

// RenderFunc turns a human decision into the harness response body. It must
// return a non-empty body, or an error; either an error or an empty body
// makes Hold answer with an empty body and record the request released by
// error.
type RenderFunc func(Decision) ([]byte, error)

// Viewers is the seam to the SSE hub (*hub.Hub implements it): the number
// of connected dashboard clients and a channel closed at its next change.
type Viewers interface {
	ViewerState() (int, <-chan struct{})
}

// Options configures New.
type Options struct {
	// Hold is the hold window, the validated approval.hold_seconds. It is
	// used as given; a value ≤ 0 holds nothing (every request expires at
	// once, still with an empty body).
	Hold time.Duration
	// Viewers reports the connected dashboard clients. Nil means none: no
	// request is ever held.
	Viewers Viewers
	// Emit records an approval.decision event (Pipeline.Submit) and reports
	// whether it was accepted. Nil records nothing and counts every human
	// decision as not recorded.
	Emit func(event.Event) bool
	// Now is the clock for decision times and duration_ms; nil means
	// time.Now. NewID returns decision event ids; nil means event.NewID.
	// Golden generators set both for deterministic output.
	Now   func() time.Time
	NewID func() string

	// Test seam.
	newTimer func(time.Duration) (<-chan time.Time, func() bool)
}

// Broker is the request registry and the hold loop. It is safe for
// concurrent use.
type Broker struct {
	hold     time.Duration
	viewers  Viewers
	emit     func(event.Event) bool
	now      func() time.Time
	newTimer func(time.Duration) (<-chan time.Time, func() bool)
	newID    func() string

	mu       sync.Mutex
	pending  map[string]*entry
	resolved map[string]struct{}
	order    []string // resolved ids, oldest first (ring of ResolvedCapacity)
	closed   bool
	done     chan struct{} // closed by Close
}

// entry is a pending request.
type entry struct {
	req      Request
	decision chan Decision // buffered 1; written once by Decide
}

// New returns a broker.
func New(opts Options) *Broker {
	b := &Broker{
		hold:     opts.Hold,
		viewers:  opts.Viewers,
		emit:     opts.Emit,
		now:      opts.Now,
		newTimer: opts.newTimer,
		newID:    opts.NewID,
		pending:  make(map[string]*entry),
		resolved: make(map[string]struct{}),
		done:     make(chan struct{}),
	}
	if b.now == nil {
		b.now = time.Now
	}
	if b.newTimer == nil {
		b.newTimer = func(d time.Duration) (<-chan time.Time, func() bool) {
			t := time.NewTimer(d)
			return t.C, t.Stop
		}
	}
	if b.newID == nil {
		b.newID = event.NewID
	}
	return b
}

// HoldWindow returns the configured hold window.
func (b *Broker) HoldWindow() time.Duration { return b.hold }

// Hold holds req until a human decides, the hold window ends, the last
// viewer leaves, ctx ends, or Close is called, and returns the hook response
// body: render's body for a human decision that was recorded, else nil (an
// empty body: the harness shows its own prompt). It records one
// approval.decision event for every request it resolves. Hold never panics
// out of render.
//
// Hold registers req itself, so it suits a caller whose approval.request
// event is not yet visible to any viewer. A caller that submits the event
// first uses Reserve before submitting, then Reservation.Hold.
func (b *Broker) Hold(ctx context.Context, req Request, render RenderFunc) []byte {
	return b.Reserve(req).Hold(ctx, render)
}

// Reservation is a request registered as pending by Reserve before its
// approval.request event is submitted. The caller ends it exactly once:
// Hold when the event was accepted, Cancel when it was not. It is not safe
// for concurrent use.
type Reservation struct {
	b    *Broker
	req  Request
	e    *entry // nil when Reserve could not register req
	err  error  // why Reserve could not register req
	used bool
}

// Reserve registers req as pending, so that a decision posted by a viewer
// who saw its approval.request event finds it (never ErrUnknown) however
// soon after the event the decision arrives. Call it before the event is
// submitted, then Hold or Cancel. A request that cannot be registered (the
// broker is closed, or its id is already known) gives a reservation whose
// Hold holds nothing.
func (b *Broker) Reserve(req Request) *Reservation {
	e, err := b.add(req)
	return &Reservation{b: b, req: req, e: e, err: err}
}

// Cancel forgets a reservation whose approval.request event was not
// accepted: nobody saw the request, so nothing is recorded, a decision
// already given to it is never sent, and its id becomes unknown again. It
// does nothing after Hold or a previous Cancel.
func (r *Reservation) Cancel() {
	if r.used {
		return
	}
	r.used = true
	if r.e == nil {
		return
	}
	b := r.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pending[r.req.ID] == r.e {
		delete(b.pending, r.req.ID)
	}
}

// Hold is Broker.Hold for a reserved request whose approval.request event
// was accepted. A second call, or a call after Cancel, holds nothing and
// returns nil.
func (r *Reservation) Hold(ctx context.Context, render RenderFunc) []byte {
	if r.used {
		return nil
	}
	r.used = true
	b, req, e := r.b, r.req, r.e
	if e == nil {
		// Closed, or a duplicate id (never two holds for one request): no
		// hold and nothing recorded for a request this call does not own.
		if errors.Is(r.err, errClosed) {
			b.record(req, OutcomeReleased, ByShutdown)
		}
		return nil
	}
	n := 0
	var changed <-chan struct{}
	if b.viewers != nil {
		n, changed = b.viewers.ViewerState()
	}
	if n == 0 {
		if b.finish(req.ID) {
			b.record(req, OutcomeReleased, ByNoViewer)
			return nil
		}
		// A viewer decided while the request was reserved and has gone
		// since: the decision still answers the request.
		return b.decidedFor(ctx, req, <-e.decision, render)
	}
	timer, stop := b.newTimer(b.hold)
	defer stop()
	for {
		select {
		case d := <-e.decision:
			return b.decidedFor(ctx, req, d, render)
		case <-timer:
			if b.finish(req.ID) {
				b.record(req, OutcomeExpired, ByTimeout)
				return nil
			}
			return b.decidedFor(ctx, req, <-e.decision, render)
		case <-changed:
			n, changed = b.viewers.ViewerState()
			if n > 0 {
				continue
			}
			if b.finish(req.ID) {
				// serve closes the broker before the hub, so a shutdown
				// that also drops every viewer is recorded as shutdown.
				by := ByViewerLeft
				if b.isClosed() {
					by = ByShutdown
				}
				b.record(req, OutcomeReleased, by)
				return nil
			}
			return b.decidedFor(ctx, req, <-e.decision, render)
		case <-ctx.Done():
			if b.finish(req.ID) {
				b.record(req, OutcomeReleased, ByCancelled)
			} else {
				// Decided just now, but the harness has gone: nobody
				// receives the decision. Record what happened to it.
				<-e.decision
				b.record(req, OutcomeReleased, ByCancelled)
			}
			return nil
		case <-b.done:
			if b.finish(req.ID) {
				b.record(req, OutcomeReleased, ByShutdown)
				return nil
			}
			return b.decidedFor(ctx, req, <-e.decision, render)
		}
	}
}

// decidedFor is decided, unless the harness has already gone (ctx ended):
// then nobody receives the decision, so it is not sent and the request is
// recorded released by cancelled.
func (b *Broker) decidedFor(ctx context.Context, req Request, d Decision, render RenderFunc) []byte {
	if ctx.Err() != nil {
		b.record(req, OutcomeReleased, ByCancelled)
		return nil
	}
	return b.decided(req, d, render)
}

// decided renders and records a human decision. Any failure answers with an
// empty body and records the request released by error (spec "Internal
// error").
func (b *Broker) decided(req Request, d Decision, render RenderFunc) []byte {
	body, err := safeRender(render, d)
	if err != nil || len(body) == 0 {
		b.record(req, OutcomeReleased, ByError)
		return nil
	}
	if !b.record(req, d.Outcome, d.By) {
		// The decision could not be recorded (queue full or closed): an
		// unrecorded allow or deny is never sent. Try to record why.
		b.record(req, OutcomeReleased, ByError)
		return nil
	}
	return body
}

// safeRender calls render under recover.
func safeRender(render RenderFunc, d Decision) (body []byte, err error) {
	if render == nil {
		return nil, errors.New("approval: no renderer")
	}
	defer func() {
		if r := recover(); r != nil {
			body, err = nil, errors.New("approval: renderer panicked")
		}
	}()
	return render(d)
}

// Decide resolves the pending request id with a human decision from the
// token-gated API. Exactly one Decide (or other resolution) wins for a
// request; the rest get ErrResolved. It never blocks.
func (b *Broker) Decide(id string, outcome Outcome, message string) error {
	if err := validDecision(outcome, message); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.pending[id]
	if !ok {
		if _, done := b.resolved[id]; done {
			return ErrResolved
		}
		return ErrUnknown
	}
	b.resolveLocked(id)
	e.decision <- Decision{Outcome: outcome, Message: message, By: ByUser}
	return nil
}

// Pending returns the pending requests, oldest first. The live approval
// inbox reads the in-memory tool and command from it.
func (b *Broker) Pending() []Request {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Request, 0, len(b.pending))
	for _, e := range b.pending {
		out = append(out, e.req)
	}
	sortRequests(out)
	return out
}

// Close releases every held request (each Hold returns an empty body,
// recorded released by shutdown) and makes later Holds return at once. It
// is idempotent and does not wait for the Holds to return; the HTTP server's
// Shutdown waits for their handlers.
func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return
	}
	b.closed = true
	close(b.done)
}

var errClosed = errors.New("approval: broker closed")

func (b *Broker) isClosed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.closed
}

// add registers req as pending.
func (b *Broker) add(req Request) (*entry, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, errClosed
	}
	if _, dup := b.pending[req.ID]; dup {
		return nil, errors.New("approval: duplicate request id")
	}
	if _, dup := b.resolved[req.ID]; dup {
		return nil, errors.New("approval: duplicate request id")
	}
	e := &entry{req: req, decision: make(chan Decision, 1)}
	b.pending[req.ID] = e
	return e, nil
}

// finish resolves id without a decision and reports whether it was still
// pending (the compare-and-set: false means a decision won).
func (b *Broker) finish(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.pending[id]; !ok {
		return false
	}
	b.resolveLocked(id)
	return true
}

// resolveLocked moves id from pending to resolved; b.mu is held.
func (b *Broker) resolveLocked(id string) {
	delete(b.pending, id)
	if len(b.order) >= ResolvedCapacity {
		delete(b.resolved, b.order[0])
		b.order = b.order[1:]
	}
	b.resolved[id] = struct{}{}
	b.order = append(b.order, id)
}

// decisionPayload is the approval.decision payload (ARCHITECTURE §5).
type decisionPayload struct {
	RequestID  string `json:"request_id"`
	Outcome    string `json:"outcome"`
	By         string `json:"by"`
	DurationMS int64  `json:"duration_ms"`
}

// record emits the approval.decision event for req and reports whether the
// pipeline accepted it.
func (b *Broker) record(req Request, outcome Outcome, by string) bool {
	if b.emit == nil {
		return false
	}
	now := b.now().UTC().Truncate(time.Millisecond)
	dur := now.Sub(req.Arrived).Milliseconds()
	if req.Arrived.IsZero() || dur < 0 {
		dur = 0
	}
	data, err := json.Marshal(decisionPayload{RequestID: req.ID, Outcome: string(outcome), By: by, DurationMS: dur})
	if err != nil {
		return false
	}
	agent := req.AgentID
	if agent == "" {
		agent = event.MainAgentID
	}
	e := event.Event{
		V:         event.SchemaVersion,
		ID:        b.newID(),
		TS:        now,
		Harness:   req.Harness,
		SessionID: req.SessionID,
		Agent:     event.Agent{ID: agent},
		Kind:      event.KindApprovalDecision,
		Payload:   data,
	}
	if e.Validate() != nil {
		return false
	}
	return b.emit(e)
}
