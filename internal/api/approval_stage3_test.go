package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
)

// add-approval-broker stage 3 (specwave-qa-engineer): the fail-open checks
// of task 6.4 with the approval broker composed as serve composes it and a
// dashboard viewer connected, so a request that should not be held would
// show as a held hook.

// notHeld bounds a hook answer that must come at once: far below the 120 s
// hold window, generous for a loaded machine.
const notHeld = 2 * time.Second

// Task 6.4, malformed PermissionRequest JSON (NFR-05, SEC-07, FR-62): with a
// viewer connected, a PermissionRequest that is not valid JSON or that names
// no valid session or agent is never held. Each is answered at once with 200
// and an empty body (a body that does not name the event at all gets {}),
// never a decision, and nothing is left pending or decided.
func TestApprovalMalformedNeverHeld_NFR05_SEC07(t *testing.T) {
	env := newApprovalEnv(t, approvalOpt{})
	_ = env.viewer()
	good := fixture(t, "permission-request.json")
	with := func(key string, value any) []byte { // the recorded request with one field changed
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(good, &m); err != nil {
			t.Fatal(err)
		}
		if value == nil {
			delete(m, key)
		} else {
			m[key] = value
		}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	compact := with("session_id", permissionSessionID)
	cases := []struct {
		name string
		body []byte
		want string
	}{
		{"truncated object", []byte(`{"session_id":"` + permissionSessionID + `","hook_event_name":"PermissionRequest","tool_name":"Bash"`), ""},
		{"trailing data after the object", append(append([]byte(nil), compact...), `{"x":1}`...), ""},
		{"session_id missing", with("session_id", nil), ""},
		{"session_id not a string", with("session_id", 42), ""},
		{"session_id a path", with("session_id", "../../etc"), ""},
		{"agent_id main", with("agent_id", "main"), ""},
		{"agent_id a path", with("agent_id", "a/../b"), ""},
		{"JSON array", []byte(`[{"hook_event_name":"PermissionRequest"}]`), "{}"},
		{"empty body", nil, "{}"},
		{"over 1 MiB", append([]byte(`{"hook_event_name":"PermissionRequest","pad":"`+strings.Repeat("x", MaxHookBody)), `"}`...), "{}"},
	}
	for _, tc := range cases {
		r := waitHook(t, env.postPermission(context.Background(), tc.body), 10*time.Second)
		if tc.want == "" {
			auditApproval(t, r, false) // a PermissionRequest answer: empty, never a decision
		} else if r.err != nil || r.code != http.StatusOK {
			t.Fatalf("%s: %d %v, want 200", tc.name, r.code, r.err)
		}
		if string(r.body) != tc.want {
			t.Errorf("%s: body %q, want %q", tc.name, r.body, tc.want)
		}
		if r.elapsed > notHeld {
			t.Errorf("%s: answered after %v with a viewer connected, want at once (not held)", tc.name, r.elapsed)
		}
		if p := env.broker.Pending(); len(p) != 0 {
			t.Fatalf("%s: %d requests pending, want none", tc.name, len(p))
		}
	}
	// The broker recorded nothing for them: no request was held.
	for _, e := range env.logged(permissionSessionID) {
		if e.Kind == event.KindApprovalRequest || e.Kind == event.KindApprovalDecision {
			t.Errorf("logged %s %s for a malformed PermissionRequest", e.Kind, e.Payload)
		}
	}
}

// Task 6.4, full queue (NFR-05, FR-12, SEC-07; spec "Internal error"): with
// a viewer connected and the ingest queue full,
//   - a PermissionRequest whose approval.request is dropped is answered at
//     once with an empty body and is not held (the dashboard never saw it);
//   - a held request decided while the queue is full cannot record its
//     approval.decision, so the allow is never sent: the hook gets 200 with
//     an empty body and the terminal prompt appears.
func TestApprovalFullQueue_NFR05_SEC07(t *testing.T) {
	var stall atomic.Bool
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	const queueSize, sessionQueue = 4, 1
	env := newApprovalEnv(t, approvalOpt{ingest: func(o *IngestOptions) {
		o.queueSize, o.sessionQueue = queueSize, sessionQueue
		// No queue_full note while the test runs: the dispatcher routes one
		// straight into a session inbox, where it would take a place the
		// fill below counts (the notes are still written at Close).
		o.noteInterval = time.Hour
		o.Enrichers = append(o.Enrichers, func(string) pipeline.Enricher {
			return pipeline.EnricherFunc(func(e event.Event) []event.Event {
				if stall.Load() {
					<-release
				}
				return []event.Event{e}
			})
		})
	}})
	stats := func() pipeline.Stats { return env.in.Pipeline().Stats() }
	c := env.viewer()
	held := env.postPermission(context.Background(), fixture(t, "permission-request.json"))
	id := c.requestID()

	// Stall the session goroutines and fill the pipeline with observational
	// hooks of another session (stop.json); each answer is {} at once.
	//
	// A first drop does not prove the queue full for good: the session
	// goroutine may still be opening its log with its first Stop in the
	// inbox, or the dispatcher may not yet have moved the queued Stops on,
	// and either frees a slot later, so the PermissionRequest or the
	// decision below would be accepted. Only the Stops the pipeline accepted
	// are counted instead: past the stalled goroutine, its inbox, the event
	// the dispatcher holds while it waits on that inbox, and the global
	// queue, none can move, so once that many are in, the queue stays full
	// until release. Nothing else submits meanwhile (steering is off; the
	// broker emits only a decision or a release).
	stall.Store(true)
	stop := fixture(t, "stop.json")
	postStop := func() {
		t.Helper()
		r := waitHook(t, env.postPermission(context.Background(), stop), 10*time.Second)
		if r.err != nil || r.code != http.StatusOK || string(r.body) != "{}" || r.elapsed > notHeld {
			t.Fatalf("Stop on a filling queue: %d %q after %v (%v), want 200 {} at once", r.code, r.body, r.elapsed, r.err)
		}
	}
	const capacity = 1 + sessionQueue + 1 + queueSize // goroutine, inbox, dispatcher, queue
	base := stats().Accepted
	deadline := time.Now().Add(10 * time.Second)
	for stats().Accepted-base < capacity {
		postStop()
		if time.Now().After(deadline) {
			t.Fatalf("the queue never filled: %+v", stats())
		}
	}
	// The queue is full now: the next Stop is dropped, still answered {} at
	// once.
	full := stats()
	postStop()
	if stats().Dropped == full.Dropped {
		t.Fatalf("a Stop past capacity was accepted: %+v, then %+v", full, stats())
	}

	// A new request is dropped with its approval.request: not held.
	before := stats().Dropped
	r := waitHook(t, env.postPermission(context.Background(), fixture(t, "permission-request.json")), 10*time.Second)
	auditApproval(t, r, false)
	if len(r.body) != 0 || r.elapsed > notHeld {
		t.Fatalf("PermissionRequest on a full queue: %q after %v, want empty at once", r.body, r.elapsed)
	}
	if stats().Dropped == before {
		t.Fatal("the PermissionRequest's approval.request was not dropped: the queue is not full")
	}
	if p := env.broker.Pending(); len(p) != 1 || p[0].ID != id {
		t.Fatalf("pending %+v, want only the first request", p)
	}

	// The first request is decided while its decision cannot be recorded.
	if code, body := env.decide(id, `{"outcome":"allow"}`, true); code != http.StatusOK {
		t.Fatalf("decision: %d %s, want 200 (the request was pending)", code, body)
	}
	r = waitHook(t, held, 10*time.Second)
	auditApproval(t, r, false) // fails on any decision body: none may be sent
	if len(r.body) != 0 {
		t.Fatalf("hook body %q after an unrecorded decision, want empty", r.body)
	}
	if code, _ := env.decide(id, `{"outcome":"allow"}`, true); code != http.StatusConflict {
		t.Fatalf("second decision: %d, want 409", code)
	}

	unblock()
	requests := 0
	for _, e := range env.logged(permissionSessionID) {
		switch e.Kind {
		case event.KindApprovalRequest:
			requests++
		case event.KindApprovalDecision:
			var p struct{ Outcome string }
			_ = json.Unmarshal(e.Payload, &p)
			if p.Outcome == "allow" || p.Outcome == "deny" {
				t.Errorf("logged %s decision %s: the allow was never sent", p.Outcome, e.Payload)
			}
		}
	}
	if requests != 1 {
		t.Errorf("%d approval.request logged, want 1 (the second was dropped)", requests)
	}
}
