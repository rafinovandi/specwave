package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/approval"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/forward"
	"github.com/santekno/specwave/internal/pipeline"
)

// MaxHookBody is the largest hook body ingested (SEC-04). A larger body is
// read to its end (up to hookDrainLimit), discarded, and answered {}.
const MaxHookBody = 1 << 20

// hookDrainLimit bounds how much of an oversized body is read and thrown
// away, so the harness gets its answer on an intact connection.
const hookDrainLimit = 16 << 20

// maxVersionHeader bounds the harness version header.
const maxVersionHeader = 64

// Note payload "type" values recorded by the hook handler (ARCHITECTURE §5).
const (
	NoteHookOversize     = "hook_oversize"     // body over MaxHookBody; limit
	NoteUnknownHarness   = "unknown_harness"   // no adapter for {harness}; raw_len
	NoteResponseRejected = "response_rejected" // a responder's body was not a contract shape; event, responder
)

// Hook is what a Responder learns about one hook request.
type Hook struct {
	// Harness is the {harness} path segment, an adapter name.
	Harness string
	// Event is the harness's own hook event name, or "" when the body names
	// none.
	Event string
	// Raw is the request body (at most MaxHookBody). Responders must not
	// modify it.
	//
	// Raw and Events hold content before redaction (secrets are masked
	// later, on the session goroutine): a responder must never log,
	// publish, store, or return them, and records anything it wants kept
	// only as events through Pipeline.Submit, which runs them through the
	// redaction stage like every other event.
	Raw []byte
	// Events are the normalized events, in order, as submitted to the
	// pipeline. Responders must not modify them (see Raw for the
	// pre-redaction rule).
	Events []event.Event
	// Accepted is true when every event was enqueued (none dropped).
	Accepted bool
}

// Responder may contribute the body of a hook response (FR-68 notes, FR-6C
// pause). Respond returns the body and true to answer, or false to pass.
// Responders are asked in order and the first that answers wins. Respond
// runs on the hook's request goroutine before the response is written, so it
// must return in O(1) without I/O (NFR-01). The body must be one JSON object
// that is a contract shape for the hook's event (specwave-hook-contract);
// anything else is discarded and the default answer sent (the responder
// output guard, FR-6D, SEC-07, SEC-12).
//
// Responders are never asked about a held event (PermissionRequest): only
// the approval broker answers those, and only with a human decision from the
// token-gated decision route (SEC-07, made structural by
// add-approval-broker; see hookHandler.hold).
type Responder interface {
	Respond(ctx context.Context, h Hook) (body []byte, ok bool)
}

// Settler is a Responder whose contribution must be confirmed: the hook
// handler asks it through RespondSettle instead of Respond and then calls
// settle exactly once, with true after the response carrying body was
// written, or with false when body was not sent (the output guard refused
// it, or the handler failed open). The steering queue uses it to log a
// delivery only for a note that went out and to put back one that did not
// (ARCHITECTURE §7.5). settle runs on the hook's goroutine and must not
// block; a nil settle means nothing to confirm.
type Settler interface {
	Responder
	RespondSettle(ctx context.Context, h Hook) (body []byte, settle func(sent bool), ok bool)
}

// ResponderFunc adapts a function to Responder.
type ResponderFunc func(ctx context.Context, h Hook) ([]byte, bool)

// Respond calls f.
func (f ResponderFunc) Respond(ctx context.Context, h Hook) ([]byte, bool) { return f(ctx, h) }

var emptyObject = []byte("{}")

// hookHandler is POST /v1/hooks/{harness}. in may be nil: the route then
// answers like an idle server, recording nothing. approvals may be nil: a
// held event is then answered at once with an empty body.
type hookHandler struct {
	in        *Ingest
	approvals *approval.Broker
}

// ServeHTTP answers every request that reached it with 200 and an empty
// body or one JSON object, except a non-loopback peer, which gets 403
// (NFR-05, SEC-04; ARCHITECTURE §8). It never waits on the pipeline.
func (h hookHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !loopbackPeer(r.RemoteAddr) {
		reject(w, http.StatusForbidden, "remote")
		return
	}
	harness := r.PathValue("harness")
	body := emptyObject
	st := &hookState{fallback: emptyObject}
	defer func() {
		// Fail open: whatever went wrong, the harness gets a body it reads
		// as "no decision" (NFR-05): the event's default answer, so a
		// PermissionRequest still gets an empty body and the terminal
		// prompt appears (SEC-07).
		sent := true
		if v := recover(); v != nil {
			h.note(pipeline.UnknownSession, harness, map[string]any{"type": pipeline.NotePipelineError, "stage": "hook"})
			body = st.fallback
			sent = false
		}
		writeHook(w, body)
		h.settle(st, harness, sent)
	}()
	body = h.serve(r, harness, st)
}

// hookState carries what ServeHTTP's recover needs to answer: the default
// answer for the hook's event, once the event is known, and the settle
// function of the Settler whose body is being sent.
type hookState struct {
	fallback []byte
	settle   func(sent bool)
}

// settle confirms a Settler's body after the response was written (sent)
// or after the handler failed open (!sent), under recover.
func (h hookHandler) settle(st *hookState, harness string, sent bool) {
	f := st.settle
	if f == nil {
		return
	}
	st.settle = nil
	defer func() {
		if v := recover(); v != nil {
			h.note(pipeline.UnknownSession, harness, map[string]any{"type": pipeline.NotePipelineError, "stage": "settle"})
		}
	}()
	f(sent)
}

// serve does the work of ServeHTTP and returns the response body. It sets
// st.fallback as soon as the hook's event is known.
func (h hookHandler) serve(r *http.Request, harness string, st *hookState) []byte {
	raw, over, err := readHookBody(r.Body)
	if err != nil {
		return emptyObject // the client went away mid-body
	}
	if over {
		h.note(pipeline.UnknownSession, harness, map[string]any{"type": NoteHookOversize, "limit": MaxHookBody})
		return emptyObject
	}
	contract, known := HookForwarderFor(harness)
	var ad adapter.Adapter
	if known && h.in != nil {
		ad, known = h.in.registry.Lookup(harness)
	}
	if !known {
		h.note(pipeline.UnknownSession, harness, map[string]any{"type": NoteUnknownHarness, "raw_len": len(raw)})
		return emptyObject
	}
	hook := Hook{Harness: harness, Raw: raw, Event: contract.Event(raw)}
	fallback := emptyObject
	if contract.Held(hook.Event) {
		fallback = nil // a held event with no decision gets an empty body (§8)
	}
	st.fallback = fallback
	if h.in == nil {
		return fallback
	}

	evs, ok := h.normalize(ad, raw, r.Header.Get(forward.HarnessVersionHeader))
	if !ok {
		return fallback // adapter panic or error: still no decision
	}
	hook.Events, hook.Accepted = evs, true
	var held *heldRequest
	if contract.Held(hook.Event) {
		// Registered with the broker before the approval.request event is
		// submitted: the pipeline publishes it to the viewers, and a
		// decision posted as soon as it is seen must find the request
		// pending, never unknown (404).
		held = h.reserve(ad, hook)
		defer held.cancel() // no-op once held; the event was not accepted, or a panic
	}
	for _, e := range evs {
		if !h.in.pipe.Submit(e) {
			hook.Accepted = false
		}
	}
	if held != nil {
		// Only the approval broker answers a held event; the responders are
		// never asked (SEC-07).
		return h.hold(r.Context(), held, hook, contract)
	}
	return h.respond(r.Context(), hook, contract, fallback, st)
}

// errRendered is the render failure for a decision body the adapter could
// not produce or the output guard refused.
var errRendered = errors.New("api: decision body refused")

// heldRequest is a held event's approval request, registered with the broker
// (reserved) before its approval.request event is submitted. res is nil when
// the event is not one the broker holds (no broker, no approval.request
// event, or the adapter's permission view does not match it).
type heldRequest struct {
	ad  adapter.Adapter
	req approval.Request
	res *approval.Reservation
}

// reserve extracts the broker request for a held event and registers it as
// pending. It always returns a heldRequest; its res is nil when nothing is
// to be held. It runs before the events are submitted, so an adapter panic
// is recovered here (a note, nothing held) and the events are still logged.
func (h hookHandler) reserve(ad adapter.Adapter, hook Hook) (held *heldRequest) {
	held = &heldRequest{ad: ad}
	if h.approvals == nil {
		return held
	}
	req, ok := approvalRequestOf(hook.Events)
	if !ok {
		return held
	}
	defer func() {
		if v := recover(); v != nil {
			h.note(pipeline.UnknownSession, hook.Harness, map[string]any{"type": pipeline.NotePipelineError, "stage": "permission"})
			held = &heldRequest{ad: ad}
		}
	}()
	perm, ok := ad.Permission(hook.Raw)
	if !ok || perm.SessionID != req.SessionID {
		return held
	}
	req.Tool, req.Command = perm.Tool, perm.Command
	held.req, held.res = req, h.approvals.Reserve(req)
	return held
}

// cancel forgets the reservation unless it was held: its approval.request
// event was not accepted, so no viewer saw it and nothing is recorded.
func (held *heldRequest) cancel() {
	if held != nil && held.res != nil {
		held.res.Cancel()
	}
}

// hold answers a held event (PermissionRequest) through the approval
// broker (ARCHITECTURE §7.4, FR-60…FR-62, SEC-07). It returns the decision
// body only when a human decided on the token-gated route and the decision
// was recorded; every other path, including any problem here, is an empty
// body so the harness shows its own prompt. A request is held only when the
// adapter made an approval.request event for it and that event was
// accepted by the pipeline, so the dashboard can see it; otherwise its
// reservation is cancelled (by serve's deferred cancel) and nothing is
// recorded.
//
// The server's ReadTimeout does not cut a hold short: net/http lifts the
// read deadline once the body is read (startBackgroundRead), so the request
// context ends only when the harness goes away
// (TestApprovalHoldOutlivesReadTimeout).
func (h hookHandler) hold(ctx context.Context, held *heldRequest, hook Hook, contract HookForwarder) []byte {
	if held.res == nil || !hook.Accepted {
		return nil
	}
	if h.in.beforeHold != nil {
		h.in.beforeHold()
	}
	ad, req := held.ad, held.req
	render := func(d approval.Decision) ([]byte, error) {
		body, err := ad.Decision(adapter.Decision{Outcome: adapter.Outcome(d.Outcome), Message: d.Message, By: d.By})
		if err != nil {
			return nil, err
		}
		if len(body) == 0 || !allowedHookBody(contract, hook.Event, body) {
			h.note(req.SessionID, hook.Harness, map[string]any{"type": NoteResponseRejected, "event": printableName(hook.Event), "responder": "approval"})
			return nil, errRendered
		}
		return body, nil
	}
	return held.res.Hold(ctx, render)
}

// approvalRequestOf returns the broker request for the approval.request
// event among evs: its request_id (the event id when absent), session,
// harness, agent, and time.
func approvalRequestOf(evs []event.Event) (approval.Request, bool) {
	for _, e := range evs {
		if e.Kind != event.KindApprovalRequest {
			continue
		}
		var p struct {
			RequestID string `json:"request_id"`
		}
		_ = json.Unmarshal(e.Payload, &p)
		id := p.RequestID
		if id == "" {
			id = e.ID
		}
		return approval.Request{
			ID: id, SessionID: e.SessionID, Harness: e.Harness, AgentID: e.Agent.ID, Arrived: e.TS,
		}, true
	}
	return approval.Request{}, false
}

// normalize runs the adapter under recover; a panic is a note and !ok.
func (h hookHandler) normalize(ad adapter.Adapter, raw []byte, version string) (evs []event.Event, ok bool) {
	defer func() {
		if v := recover(); v != nil {
			h.note(pipeline.UnknownSession, ad.Name(), map[string]any{"type": pipeline.NotePipelineError, "stage": "normalize"})
			evs, ok = nil, false
		}
	}()
	if len(version) > maxVersionHeader {
		version = ""
	}
	evs, err := ad.Normalize(raw, adapter.Meta{Now: h.in.now(), HarnessVersion: version})
	if err != nil {
		h.note(pipeline.UnknownSession, ad.Name(), map[string]any{"type": pipeline.NotePipelineError, "stage": "normalize"})
		return nil, false
	}
	return evs, true
}

// respond asks the responders in order and returns the first contribution
// that passes the output guard, else fallback. A Settler's settle is kept
// in st for after the write; one whose body the guard refused is settled
// at once as not sent.
func (h hookHandler) respond(ctx context.Context, hook Hook, contract HookForwarder, fallback []byte, st *hookState) []byte {
	for i, rs := range h.in.responderList() {
		body, settle, ok := h.ask(ctx, i, rs, hook)
		if !ok {
			continue
		}
		st.settle = settle
		if allowedHookBody(contract, hook.Event, body) {
			return body
		}
		h.settle(st, hook.Harness, false)
		sid := pipeline.UnknownSession
		if len(hook.Events) > 0 {
			sid = hook.Events[0].SessionID
		}
		h.note(sid, hook.Harness, map[string]any{"type": NoteResponseRejected, "event": printableName(hook.Event), "responder": i})
		return fallback
	}
	return fallback
}

// ask calls one responder under recover; a panic passes. A Settler is
// asked through RespondSettle; settle is nil unless ok.
func (h hookHandler) ask(ctx context.Context, i int, rs Responder, hook Hook) (body []byte, settle func(bool), ok bool) {
	defer func() {
		if v := recover(); v != nil {
			h.note(pipeline.UnknownSession, hook.Harness, map[string]any{"type": pipeline.NotePipelineError, "stage": "respond", "responder": i})
			body, settle, ok = nil, nil, false
		}
	}()
	if sr, is := rs.(Settler); is {
		body, settle, ok = sr.RespondSettle(ctx, hook)
		if !ok {
			settle = nil
		}
		return body, settle, ok
	}
	body, ok = rs.Respond(ctx, hook)
	return body, nil, ok
}

// allowedHookBody is the responder output guard: an empty body passes; a
// non-empty one must be exactly one JSON object that the harness contract
// accepts for event (claudecode.ResponseAllowed: no updatedInput, no
// continue, no updatedPermissions, no permissionDecision allow or ask, no
// extra keys, matching hookEventName).
func allowedHookBody(contract HookForwarder, event string, body []byte) bool {
	if len(body) == 0 {
		return true
	}
	if print, err := forward.Classify(body); err != nil || !print {
		return false
	}
	return contract.Allowed != nil && contract.Allowed(event, bytes.TrimSpace(body))
}

// note records a handler note through the pipeline (dropped like any event
// when the queue is full).
func (h hookHandler) note(sessionID, harness string, payload map[string]any) {
	if h.in == nil {
		return
	}
	defer func() { _ = recover() }() // a failing note must not undo fail-open
	h.in.pipe.Submit(pipeline.Note(sessionID, harness, h.in.now(), payload))
}

// readHookBody reads at most MaxHookBody bytes. A longer body is drained (up
// to hookDrainLimit) and reported as over, with no data.
func readHookBody(r io.Reader) (data []byte, over bool, err error) {
	data, err = io.ReadAll(io.LimitReader(r, MaxHookBody+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > MaxHookBody {
		_, _ = io.Copy(io.Discard, io.LimitReader(r, hookDrainLimit))
		return nil, true, nil
	}
	return data, false, nil
}

// writeHook writes a 200 hook answer: an empty body, or one JSON object.
func writeHook(w http.ResponseWriter, body []byte) {
	hd := w.Header()
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	if len(body) > 0 {
		hd.Set("Content-Type", "application/json")
	}
	w.WriteHeader(http.StatusOK)
	if len(body) > 0 {
		_, _ = w.Write(body) // a failed write means the harness went away
	}
}

// loopbackPeer reports whether addr (RemoteAddr) is a loopback IP. The
// check is independent of the bind address, so --unsafe-bind does not open
// the hook endpoint to the network (SEC-04).
func loopbackPeer(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// printableName returns s when it is a short ASCII identifier-like name
// (hook event names are letters), else "".
func printableName(s string) string {
	if len(s) > 64 {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return ""
		}
	}
	return s
}
