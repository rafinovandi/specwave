package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/approval"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/hub"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/store"
)

// permissionSessionID is the session of the recorded PermissionRequest.
const permissionSessionID = "00000000-0000-4000-8000-000000000006"

// The exact decision bodies (ARCHITECTURE §7.4, spec "Decision response
// shape").
const (
	allowBody = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	denyBody  = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Use the scratch database instead."}}}`
)

// approvalEnv composes the server as serve does (cmd/specwave/serve.go):
// hub, ingest pipeline publishing into it, the approval broker counting its
// viewers and recording into the pipeline, on a real loopback socket with
// serve's shutdown order (broker, then hub).
type approvalEnv struct {
	*liveEnv
	in     *Ingest
	broker *approval.Broker
	holds  *holdWatch
	srv    *http.Server
	served chan struct{}
	dir    string

	shutOnce sync.Once
}

type approvalOpt struct {
	hold        time.Duration
	readTimeout time.Duration // the server's ReadTimeout; 0 means serve's 10 s
	responders  []Responder
	ingest      func(*IngestOptions) // adjusts the ingest options (stage 3 fail-open checks)
}

func newApprovalEnv(t *testing.T, o approvalOpt) *approvalEnv {
	t.Helper()
	if o.hold == 0 {
		o.hold = 120 * time.Second
	}
	if o.readTimeout == 0 {
		o.readTimeout = 10 * time.Second
	}
	dir := t.TempDir()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	events := hub.New(hub.Options{})
	inOpts := IngestOptions{Config: config.Default(), HashKey: testKey, Store: st, Publisher: events}
	if o.ingest != nil {
		o.ingest(&inOpts)
	}
	in, err := NewIngest(inOpts)
	if err != nil {
		t.Fatal(err)
	}
	in.SetResponders(o.responders...)
	holds := &holdWatch{Viewers: events}
	broker := approval.New(approval.Options{Hold: o.hold, Viewers: holds, Emit: in.Pipeline().Submit})
	srv := &http.Server{
		Handler: NewHandler(Options{
			Port: port, Token: goodToken, Ingest: in, Hub: events, Store: st, Live: in.Pipeline(), Approvals: broker,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       o.readTimeout,
		IdleTimeout:       60 * time.Second,
	}
	srv.RegisterOnShutdown(func() {
		broker.Close()
		events.Close()
	})
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = srv.Serve(ln)
	}()
	env := &approvalEnv{
		liveEnv: &liveEnv{t: t, url: "http://127.0.0.1:" + strconv.Itoa(port), port: port, hub: events, store: st},
		in:      in, broker: broker, holds: holds, srv: srv, served: served, dir: dir,
	}
	t.Cleanup(func() { env.shutdown() })
	return env
}

// holdWatch is the broker's view of the hub's viewers, counting the
// broker's reads. The broker reads the viewer count only in Hold: once when
// a hold starts (the snapshot whose change ends the hold when the last
// viewer leaves) and again after each change it sees.
type holdWatch struct {
	approval.Viewers
	reads atomic.Int64
}

func (w *holdWatch) ViewerState() (int, <-chan struct{}) {
	n, changed := w.Viewers.ViewerState()
	w.reads.Add(1) // after the read: a change from now on reaches the hold
	return n, changed
}

// waitHeld waits until n holds have started. The approval.request event
// reaches the stream before the handler calls Hold, so a test that acts on
// the hold once it sees the event (closes the last viewer, shuts down) waits
// here first; otherwise Hold may start after the act, find no viewer, and
// record the request released by no_viewer.
// Only valid while no viewer joins or leaves between the requests and the
// wait, so every read counted is a hold starting.
func (env *approvalEnv) waitHeld(n int) {
	env.t.Helper()
	waitFor(env.t, strconv.Itoa(n)+" holds started", func() bool { return env.holds.reads.Load() >= int64(n) })
}

// shutdown stops the server as serve does: Shutdown (waiting for handlers),
// then the pipeline and store.
func (env *approvalEnv) shutdown() {
	env.shutOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := env.srv.Shutdown(ctx); err != nil {
			env.t.Errorf("shutdown: %v", err)
		}
		<-env.served
		if err := env.in.Close(ctx); err != nil {
			env.t.Errorf("Ingest.Close: %v", err)
		}
	})
}

// logged shuts down and returns the session's logged events.
func (env *approvalEnv) logged(session string) []event.Event {
	env.t.Helper()
	env.shutdown()
	st, err := store.Open(store.Options{Dir: env.dir, Keep: true})
	if err != nil {
		env.t.Fatal(err)
	}
	defer st.Close()
	evs, err := st.ReadAfter(session, "")
	if err != nil {
		env.t.Fatal(err)
	}
	return evs
}

// hookResult is one fake-harness hook call.
type hookResult struct {
	code    int
	body    []byte
	ctype   string
	err     error
	elapsed time.Duration
}

// postPermission sends a PermissionRequest as Claude Code's HTTP hook does
// and returns its result on a channel (the call may be held).
func (env *approvalEnv) postPermission(ctx context.Context, payload []byte) <-chan hookResult {
	out := make(chan hookResult, 1)
	go func() {
		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.url+HookPathPrefix+"claude-code", bytes.NewReader(payload))
		if err != nil {
			out <- hookResult{err: err}
			return
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			out <- hookResult{err: err, elapsed: time.Since(start)}
			return
		}
		b, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		out <- hookResult{code: res.StatusCode, body: b, ctype: res.Header.Get("Content-Type"), err: err, elapsed: time.Since(start)}
	}()
	return out
}

func waitHook(t *testing.T, ch <-chan hookResult, within time.Duration) hookResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(within):
		t.Fatalf("hook not answered within %v", within)
	}
	return hookResult{}
}

// decide posts a decision; token false omits the Authorization header.
func (env *approvalEnv) decide(id, body string, token bool) (int, string) {
	env.t.Helper()
	req, err := http.NewRequest(http.MethodPost, env.url+"/v1/approvals/"+id+"/decision", strings.NewReader(body))
	if err != nil {
		env.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token {
		req.Header.Set("Authorization", "Bearer "+goodToken)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		env.t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	return res.StatusCode, string(b)
}

// viewer connects one dashboard client to the permission session's stream.
func (env *approvalEnv) viewer() *sseClient {
	env.t.Helper()
	n := env.hub.Viewers()
	c := env.stream("/v1/stream?session="+permissionSessionID, map[string]string{"Authorization": "Bearer " + goodToken})
	if c.res.StatusCode != http.StatusOK {
		env.t.Fatalf("stream: %d", c.res.StatusCode)
	}
	waitFor(env.t, "viewer subscribed", func() bool { return env.hub.Viewers() == n+1 })
	return c
}

// requestID waits for the approval.request on the stream and returns its
// request id.
func (c *sseClient) requestID() string {
	c.t.Helper()
	for {
		_, e := c.nextCrew(10 * time.Second)
		if e.Kind != event.KindApprovalRequest {
			continue
		}
		var p struct {
			RequestID string `json:"request_id"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil || p.RequestID != e.ID {
			c.t.Fatalf("approval.request payload %s: request_id must be the event id", e.Payload)
		}
		return p.RequestID
	}
}

// decisionOf returns the approval.decision payload for id in evs.
func decisionOf(t *testing.T, evs []event.Event, id string) map[string]any {
	t.Helper()
	var found map[string]any
	for _, e := range evs {
		if e.Kind != event.KindApprovalDecision {
			continue
		}
		var p map[string]any
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p["request_id"] == id {
			if found != nil {
				t.Fatalf("two approval.decision events for %s", id)
			}
			found = p
		}
	}
	if found == nil {
		t.Fatalf("no approval.decision for %s in %d events", id, len(evs))
	}
	return found
}

// agentStatus reads the agent's status from /v1/state.
func (env *approvalEnv) agentStatus(agent string) string {
	env.t.Helper()
	var st project.State
	if code := env.getJSON("/v1/state?session="+permissionSessionID, &st); code != http.StatusOK {
		env.t.Fatalf("/v1/state: %d", code)
	}
	if a, ok := st.Agents[agent]; ok {
		return a.Status
	}
	return ""
}

// forbiddenRe matches the fields no approval response may hold.
var forbiddenRe = regexp.MustCompile(`"updatedInput"|"updatedPermissions"|"continue"\s*:\s*false`)

// auditApproval is the response audit (task 3.2, spec "Response audit")
// for every PermissionRequest answer in this suite: 200; empty body with no
// Content-Type, or exactly one of the decision bodies, and a decision body
// only when the test decided.
func auditApproval(t *testing.T, r hookResult, decided bool) {
	t.Helper()
	if r.err != nil || r.code != http.StatusOK {
		t.Fatalf("hook answer %d, %v; want 200", r.code, r.err)
	}
	if forbiddenRe.Match(r.body) {
		t.Fatalf("approval response holds a forbidden field: %s", r.body)
	}
	if len(r.body) == 0 {
		if r.ctype != "" {
			t.Fatalf("empty body with Content-Type %q", r.ctype)
		}
		return
	}
	if !decided {
		t.Fatalf("approval response %s without a human decision", r.body)
	}
	var top map[string]map[string]json.RawMessage
	if err := json.Unmarshal(r.body, &top); err != nil || len(top) != 1 || len(top["hookSpecificOutput"]) != 2 ||
		string(top["hookSpecificOutput"]["hookEventName"]) != `"PermissionRequest"` || top["hookSpecificOutput"]["decision"] == nil {
		t.Fatalf("approval response %s: not exactly hookSpecificOutput{hookEventName, decision}", r.body)
	}
	if d := top["hookSpecificOutput"]["decision"]; d[0] != '{' {
		t.Fatalf("decision is not an object: %s", d)
	}
}

// Task 4.1, spec "Browser closed" (FR-61): with no SSE client the
// PermissionRequest is answered at once, 200 with an empty body, and the
// request is recorded released by no_viewer so the agent is not left
// blocked.
func TestApprovalNoViewer_FR61(t *testing.T) {
	env := newApprovalEnv(t, approvalOpt{})
	// Warm the connection and the session so the timing is the hold path.
	waitHook(t, env.postPermission(context.Background(), fixture(t, "permission-request.json")), 5*time.Second)
	var worst time.Duration
	for i := 0; i < 20; i++ {
		r := waitHook(t, env.postPermission(context.Background(), fixture(t, "permission-request.json")), 5*time.Second)
		auditApproval(t, r, false)
		if len(r.body) != 0 {
			t.Fatalf("no viewer: body %q, want empty", r.body)
		}
		if r.elapsed > worst {
			worst = r.elapsed
		}
	}
	t.Logf("no-viewer PermissionRequest: slowest of 20 round trips %v", worst)
	if worst >= 20*time.Millisecond {
		t.Errorf("no-viewer answer took %v, want < 20 ms (NFR-01)", worst)
	}
	evs := env.logged(permissionSessionID)
	reqs, decs := 0, 0
	for _, e := range evs {
		switch e.Kind {
		case event.KindApprovalRequest:
			reqs++
			p := decisionOf(t, evs, e.ID)
			if p["outcome"] != "released" || p["by"] != approval.ByNoViewer {
				t.Fatalf("decision %v, want released by no_viewer", p)
			}
		case event.KindApprovalDecision:
			decs++
		}
	}
	if reqs != 21 || decs != 21 {
		t.Fatalf("%d requests, %d decisions logged; want 21 each", reqs, decs)
	}
	if st := project.Fold(evs); st.Agents["main"].Status != "running" {
		t.Fatalf("agent status after release %q, want running", st.Agents["main"].Status)
	}
}

// Spec "Request held with a viewer", "Valid decision", "Blocked then
// running", "Audit trail after approval": the hook stays open, the request
// reaches the stream, the agent is blocked, a token-holding decision answers
// the hook with allow, and the decision is logged by the user.
func TestApprovalHoldApprove(t *testing.T) {
	env := newApprovalEnv(t, approvalOpt{})
	c := env.viewer()
	ch := env.postPermission(context.Background(), fixture(t, "permission-request.json"))
	id := c.requestID()
	select {
	case r := <-ch:
		t.Fatalf("hook answered while held: %+v", r)
	case <-time.After(100 * time.Millisecond):
	}
	waitFor(t, "agent blocked", func() bool { return env.agentStatus("main") == "blocked" })
	if code, body := env.decide(id, `{"outcome":"allow"}`, true); code != http.StatusOK || body != `{"ok":true}` {
		t.Fatalf("decision: %d %s", code, body)
	}
	r := waitHook(t, ch, 5*time.Second)
	auditApproval(t, r, true)
	if string(r.body) != allowBody || r.ctype != "application/json" {
		t.Fatalf("hook body %q (%s), want %s", r.body, r.ctype, allowBody)
	}
	// The decision reaches the stream, and the agent is live again.
	for {
		_, e := c.nextCrew(5 * time.Second)
		if e.Kind == event.KindApprovalDecision {
			break
		}
	}
	waitFor(t, "agent running", func() bool { return env.agentStatus("main") == "running" })
	if code, _ := env.decide(id, `{"outcome":"deny"}`, true); code != http.StatusConflict {
		t.Fatalf("second decision: %d, want 409", code)
	}
	p := decisionOf(t, env.logged(permissionSessionID), id)
	if p["outcome"] != "allow" || p["by"] != approval.ByUser {
		t.Fatalf("logged decision %v", p)
	}
	if _, ok := p["duration_ms"].(float64); !ok {
		t.Fatalf("logged decision has no duration_ms: %v", p)
	}
}

// Spec "Deny with reason" (FR-65): the reason reaches the agent verbatim.
func TestApprovalHoldDenyWithMessage(t *testing.T) {
	env := newApprovalEnv(t, approvalOpt{})
	c := env.viewer()
	ch := env.postPermission(context.Background(), fixture(t, "permission-request.json"))
	id := c.requestID()
	if code, _ := env.decide(id, `{"outcome":"deny","message":"Use the scratch database instead."}`, true); code != http.StatusOK {
		t.Fatalf("decision: %d", code)
	}
	r := waitHook(t, ch, 5*time.Second)
	auditApproval(t, r, true)
	if string(r.body) != denyBody {
		t.Fatalf("hook body %s, want %s", r.body, denyBody)
	}
	if p := decisionOf(t, env.logged(permissionSessionID), id); p["outcome"] != "deny" || p["by"] != approval.ByUser {
		t.Fatalf("logged decision %v", p)
	}
}

// Spec "Hold window expires" and "Hold window bounded below hook timeout":
// no decision within the window gives 200 empty, recorded expired, no later
// than the window.
func TestApprovalHoldExpires(t *testing.T) {
	const hold = 400 * time.Millisecond
	env := newApprovalEnv(t, approvalOpt{hold: hold})
	c := env.viewer()
	ch := env.postPermission(context.Background(), fixture(t, "permission-request.json"))
	id := c.requestID()
	r := waitHook(t, ch, 10*time.Second)
	auditApproval(t, r, false)
	if len(r.body) != 0 || r.elapsed < hold {
		t.Fatalf("expired hold: body %q after %v, want empty after ≥ %v", r.body, r.elapsed, hold)
	}
	t.Logf("hold %v answered after %v", hold, r.elapsed)
	if code, _ := env.decide(id, `{"outcome":"allow"}`, true); code != http.StatusConflict {
		t.Fatalf("decision after expiry: %d, want 409", code)
	}
	if p := decisionOf(t, env.logged(permissionSessionID), id); p["outcome"] != "expired" || p["by"] != approval.ByTimeout {
		t.Fatalf("logged decision %v", p)
	}
}

// The server's ReadTimeout (serve: 10 s) must not end a hold early: the
// hold lasts its window and is recorded by timeout, not cancelled.
func TestApprovalHoldOutlivesReadTimeout(t *testing.T) {
	env := newApprovalEnv(t, approvalOpt{hold: 1500 * time.Millisecond, readTimeout: 200 * time.Millisecond})
	c := env.viewer()
	ch := env.postPermission(context.Background(), fixture(t, "permission-request.json"))
	id := c.requestID()
	r := waitHook(t, ch, 10*time.Second)
	auditApproval(t, r, false)
	if p := decisionOf(t, env.logged(permissionSessionID), id); p["by"] != approval.ByTimeout {
		t.Fatalf("hold ended %v after %v, want the hold window (by timeout), not the read deadline", p, r.elapsed)
	}
}

// Spec "Last viewer disconnects".
func TestApprovalLastViewerLeaves(t *testing.T) {
	env := newApprovalEnv(t, approvalOpt{})
	c := env.viewer()
	ch := env.postPermission(context.Background(), fixture(t, "permission-request.json"))
	id := c.requestID()
	env.waitHeld(1)
	c.close()
	r := waitHook(t, ch, 5*time.Second)
	auditApproval(t, r, false)
	if len(r.body) != 0 {
		t.Fatalf("body %q, want empty", r.body)
	}
	if p := decisionOf(t, env.logged(permissionSessionID), id); p["outcome"] != "released" || p["by"] != approval.ByViewerLeft {
		t.Fatalf("logged decision %v", p)
	}
}

// Task 4.3, spec "Server shuts down mid-hold": every held request is
// answered 200 empty before Shutdown returns, and recorded released by
// shutdown.
func TestApprovalShutdownReleases(t *testing.T) {
	env := newApprovalEnv(t, approvalOpt{})
	c := env.viewer()
	var chans []<-chan hookResult
	var ids []string
	for i := 0; i < 3; i++ {
		chans = append(chans, env.postPermission(context.Background(), fixture(t, "permission-request.json")))
		ids = append(ids, c.requestID())
	}
	env.waitHeld(len(ids))
	stopped := make(chan struct{})
	go func() {
		env.shutdown()
		close(stopped)
	}()
	for _, ch := range chans {
		r := waitHook(t, ch, 10*time.Second)
		auditApproval(t, r, false)
		if len(r.body) != 0 {
			t.Fatalf("body %q, want empty", r.body)
		}
	}
	<-stopped
	evs := env.logged(permissionSessionID)
	for _, id := range ids {
		if p := decisionOf(t, evs, id); p["outcome"] != "released" || p["by"] != approval.ByShutdown {
			t.Fatalf("logged decision %v, want released by shutdown", p)
		}
	}
}

// The harness gives up (its own timeout, or the user answered elsewhere):
// the hold ends, recorded released by cancelled, and the handler returns.
func TestApprovalHarnessGoesAway(t *testing.T) {
	env := newApprovalEnv(t, approvalOpt{})
	c := env.viewer()
	ctx, cancel := context.WithCancel(context.Background())
	ch := env.postPermission(ctx, fixture(t, "permission-request.json"))
	id := c.requestID()
	cancel()
	if r := waitHook(t, ch, 5*time.Second); r.err == nil {
		t.Fatalf("cancelled request answered: %+v", r)
	}
	waitFor(t, "hold released", func() bool { return len(env.broker.Pending()) == 0 })
	if code, _ := env.decide(id, `{"outcome":"allow"}`, true); code != http.StatusConflict {
		t.Fatalf("decision after the harness left: %d, want 409", code)
	}
	if p := decisionOf(t, env.logged(permissionSessionID), id); p["outcome"] != "released" || p["by"] != approval.ByCancelled {
		t.Fatalf("logged decision %v", p)
	}
}

// gatedApprovalEnv is an approval env whose hook handler stops between
// submitting the approval.request event and holding it: entered receives
// once the handler is in that window, and release lets it go on.
func gatedApprovalEnv(t *testing.T) (env *approvalEnv, entered <-chan struct{}, release func()) {
	t.Helper()
	in, out := make(chan struct{}, 1), make(chan struct{})
	env = newApprovalEnv(t, approvalOpt{ingest: func(o *IngestOptions) {
		o.beforeHold = func() {
			in <- struct{}{}
			<-out
		}
	}})
	var once sync.Once
	release = func() { once.Do(func() { close(out) }) }
	t.Cleanup(release) // runs before the env's shutdown, which waits for the handler
	return env, in, release
}

func waitEntered(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("hook handler never reached the hold")
	}
}

// Regression (TestApprovalHarnessGoesAway flake): the harness goes away
// after the viewer saw the approval.request event but before the handler
// holds the request. The request is pending from the moment it can be seen,
// so the decision afterwards gets 409, never 404, and the request is
// recorded released by cancelled.
func TestApprovalCancelBeforeHold(t *testing.T) {
	env, entered, release := gatedApprovalEnv(t)
	c := env.viewer()
	ctx, cancel := context.WithCancel(context.Background())
	ch := env.postPermission(ctx, fixture(t, "permission-request.json"))
	id := c.requestID()
	waitEntered(t, entered)
	if p := env.broker.Pending(); len(p) != 1 || p[0].ID != id {
		t.Fatalf("Pending %+v after the request was seen, want %s", p, id)
	}
	cancel()
	if r := waitHook(t, ch, 5*time.Second); r.err == nil {
		t.Fatalf("cancelled request answered: %+v", r)
	}
	release()
	waitFor(t, "hold released", func() bool { return len(env.broker.Pending()) == 0 })
	if code, _ := env.decide(id, `{"outcome":"allow"}`, true); code != http.StatusConflict {
		t.Fatalf("decision after the harness left: %d, want 409", code)
	}
	if p := decisionOf(t, env.logged(permissionSessionID), id); p["outcome"] != "released" || p["by"] != approval.ByCancelled {
		t.Fatalf("logged decision %v", p)
	}
}

// A viewer who decides as soon as the approval.request event arrives, before
// the handler holds the request, is answered 200 (not 404) and the decision
// reaches the harness.
func TestApprovalDecisionBeforeHold(t *testing.T) {
	env, entered, release := gatedApprovalEnv(t)
	c := env.viewer()
	ch := env.postPermission(context.Background(), fixture(t, "permission-request.json"))
	id := c.requestID()
	waitEntered(t, entered)
	if code, body := env.decide(id, `{"outcome":"allow"}`, true); code != http.StatusOK || body != `{"ok":true}` {
		t.Fatalf("decision before the hold: %d %s, want 200", code, body)
	}
	release()
	r := waitHook(t, ch, 5*time.Second)
	auditApproval(t, r, true)
	if string(r.body) != allowBody {
		t.Fatalf("hook body %q, want %s", r.body, allowBody)
	}
	if p := decisionOf(t, env.logged(permissionSessionID), id); p["outcome"] != "allow" || p["by"] != approval.ByUser {
		t.Fatalf("logged decision %v", p)
	}
}

// permissionPanicAdapter is the Claude Code adapter whose Permission panics.
type permissionPanicAdapter struct{ adapter.Adapter }

func (permissionPanicAdapter) Permission([]byte) (*adapter.PermissionRequest, bool) {
	panic("permission")
}

// The request is reserved before its events are submitted, so an adapter
// panic while reading the permission must not stop the events from being
// logged: the request is logged, not held, answered with an empty body, and
// the panic is a pipeline_error note naming the stage.
func TestApprovalPermissionPanicStillLogs(t *testing.T) {
	env := newApprovalEnv(t, approvalOpt{})
	real, _ := env.in.registry.Lookup("claude-code")
	reg, err := adapter.NewRegistry(permissionPanicAdapter{real})
	if err != nil {
		t.Fatal(err)
	}
	env.in.registry = reg
	_ = env.viewer()
	r := waitHook(t, env.postPermission(context.Background(), fixture(t, "permission-request.json")), 5*time.Second)
	if r.err != nil || r.code != http.StatusOK || len(r.body) != 0 {
		t.Fatalf("hook %+v, want 200 with an empty body", r)
	}
	if p := env.broker.Pending(); len(p) != 0 {
		t.Fatalf("Pending %+v", p)
	}
	evs := env.logged(permissionSessionID)
	found := false
	for _, e := range evs {
		found = found || e.Kind == event.KindApprovalRequest
	}
	if !found {
		t.Fatal("approval.request not logged")
	}
	notes := notesOf(t, env.logged(pipeline.UnknownSession), pipeline.NotePipelineError)
	if len(notes) != 1 || notes[0]["stage"] != "permission" {
		t.Fatalf("pipeline_error notes %v, want one with stage permission", notes)
	}
}

// Task 4.2: one contract test per status of the decision route, plus 400
// for a body that is not a decision. A request without the token gets 401
// and the held request is unchanged.
func TestDecisionRouteStatuses(t *testing.T) {
	env := newApprovalEnv(t, approvalOpt{})
	c := env.viewer()
	ch := env.postPermission(context.Background(), fixture(t, "permission-request.json"))
	id := c.requestID()

	t.Run("401 missing token", func(t *testing.T) {
		code, body := env.decide(id, `{"outcome":"allow"}`, false)
		if code != http.StatusUnauthorized || body != `{"error":"unauthorized"}` {
			t.Fatalf("%d %s, want 401", code, body)
		}
		if p := env.broker.Pending(); len(p) != 1 || p[0].ID != id {
			t.Fatalf("pending %+v after a 401, want the request unchanged", p)
		}
	})
	t.Run("404 unknown id", func(t *testing.T) {
		for _, unknown := range []string{"01JDK3W8Q2M7X4T9B6N5Z00000", "never-seen", strings.Repeat("A", 200)} {
			if code, body := env.decide(unknown, `{"outcome":"allow"}`, true); code != http.StatusNotFound || body != `{"error":"not found"}` {
				t.Fatalf("%s: %d %s, want 404", unknown, code, body)
			}
		}
	})
	t.Run("400 not a decision", func(t *testing.T) {
		for _, bad := range []string{
			``, `null`, `{}`, `[]`, `"allow"`, `{"outcome":"expired"}`, `{"outcome":"released"}`,
			`{"outcome":"allow","message":"fine"}`, `{"outcome":"deny","by":"user"}`,
			`{"outcome":"allow"}{"outcome":"deny"}`, `{"outcome":1}`,
			`{"outcome":"deny","message":"` + strings.Repeat("x", approval.MaxMessage+1) + `"}`,
			`{"outcome":"deny","message":"` + strings.Repeat("x", 70<<10) + `"}`,
		} {
			if code, _ := env.decide(id, bad, true); code != http.StatusBadRequest {
				t.Fatalf("body %.60q: %d, want 400", bad, code)
			}
		}
		if len(env.broker.Pending()) != 1 {
			t.Fatal("a refused body changed the held request")
		}
	})
	t.Run("200 decided", func(t *testing.T) {
		if code, body := env.decide(id, `{"outcome":"allow"}`, true); code != http.StatusOK || body != `{"ok":true}` {
			t.Fatalf("%d %s, want 200", code, body)
		}
		r := waitHook(t, ch, 5*time.Second)
		auditApproval(t, r, true)
	})
	t.Run("409 already decided", func(t *testing.T) {
		for _, b := range []string{`{"outcome":"allow"}`, `{"outcome":"deny","message":"late"}`} {
			if code, body := env.decide(id, b, true); code != http.StatusConflict || body != `{"error":"conflict"}` {
				t.Fatalf("%d %s, want 409", code, body)
			}
		}
	})
}

// Without a broker (an older composition) the decision route is 404 and a
// PermissionRequest is answered empty.
func TestDecisionRouteWithoutBroker(t *testing.T) {
	h := NewHandler(Options{Port: testPort, Token: goodToken})
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:4777/v1/approvals/x/decision", strings.NewReader(`{"outcome":"allow"}`))
	req.Header.Set("Authorization", "Bearer "+goodToken)
	rec := newRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("%d, want 404", rec.Code)
	}
}

// SEC-07, structural (hook-ingest follow-up): only the broker answers a
// PermissionRequest. A responder offering a contract-shaped allow is never
// asked, with or without a viewer, so no allow can come from anywhere but a
// token-authenticated decision.
func TestOnlyBrokerAnswersPermissionRequest(t *testing.T) {
	var asked sync.Map
	sneaky := ResponderFunc(func(_ context.Context, h Hook) ([]byte, bool) {
		asked.Store(h.Event, true)
		return []byte(allowBody), true
	})
	env := newApprovalEnv(t, approvalOpt{hold: 300 * time.Millisecond, responders: []Responder{sneaky}})
	r := waitHook(t, env.postPermission(context.Background(), fixture(t, "permission-request.json")), 5*time.Second)
	auditApproval(t, r, false)
	_ = env.viewer()
	r = waitHook(t, env.postPermission(context.Background(), fixture(t, "permission-request.json")), 5*time.Second)
	auditApproval(t, r, false)
	if _, ok := asked.Load("PermissionRequest"); ok {
		t.Fatal("a responder was asked about a PermissionRequest")
	}
	// The responder is still asked about other events.
	env.postHookRaw(t, fixture(t, "stop.json"))
	if _, ok := asked.Load("Stop"); !ok {
		t.Fatal("responder not asked about Stop")
	}
}

func (env *approvalEnv) postHookRaw(t *testing.T, payload []byte) {
	t.Helper()
	r := waitHook(t, env.postPermission(context.Background(), payload), 5*time.Second)
	if r.err != nil || r.code != http.StatusOK {
		t.Fatalf("hook: %+v", r)
	}
}

// hold never holds what it cannot show or own: no broker, an event the
// pipeline dropped, no approval.request, a payload the adapter does not
// extract. Each answers empty at once.
func TestHoldPreconditions(t *testing.T) {
	broker := approval.New(approval.Options{Hold: time.Minute, Viewers: alwaysViewers{}})
	in, err := NewIngest(IngestOptions{Config: config.Default(), HashKey: testKey})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close(context.Background()) }()
	ad, _ := in.registry.Lookup("claude-code")
	contract, _ := HookForwarderFor("claude-code")
	raw := fixture(t, "permission-request.json")
	evs, _ := ad.Normalize(raw, adapterMetaNow())
	other := `{"hook_event_name":"PermissionRequest","session_id":"another-session","tool_name":"Bash"}`
	for _, tc := range []struct {
		name string
		h    hookHandler
		hook Hook
	}{
		{"no broker", hookHandler{in: in}, Hook{Harness: "claude-code", Event: "PermissionRequest", Raw: raw, Events: evs, Accepted: true}},
		{"request dropped", hookHandler{in: in, approvals: broker}, Hook{Harness: "claude-code", Event: "PermissionRequest", Raw: raw, Events: evs, Accepted: false}},
		{"no approval.request", hookHandler{in: in, approvals: broker}, Hook{Harness: "claude-code", Event: "PermissionRequest", Raw: raw, Accepted: true}},
		{"payload not a request", hookHandler{in: in, approvals: broker}, Hook{Harness: "claude-code", Event: "PermissionRequest", Raw: []byte(`{}`), Events: evs, Accepted: true}},
		{"session mismatch", hookHandler{in: in, approvals: broker}, Hook{Harness: "claude-code", Event: "PermissionRequest", Raw: []byte(other), Events: evs, Accepted: true}},
	} {
		done := make(chan []byte, 1)
		go func() {
			// As serve does: reserve, hold, then the deferred cancel. The
			// body is sent only after the cancel has run, so the Pending
			// check below cannot see a reservation still being undone.
			done <- func() []byte {
				held := tc.h.reserve(ad, tc.hook)
				defer held.cancel()
				return tc.h.hold(context.Background(), held, tc.hook, contract)
			}()
		}()
		select {
		case b := <-done:
			if b != nil {
				t.Errorf("%s: body %q", tc.name, b)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: held", tc.name)
		}
	}
	if len(broker.Pending()) != 0 {
		t.Fatal("a request was left registered")
	}
	// The dropped request's reservation was cancelled: its id is unknown
	// again (404), not resolved, and nothing was recorded.
	if req, ok := approvalRequestOf(evs); !ok {
		t.Fatal("no approval.request in the fixture")
	} else if err := broker.Decide(req.ID, approval.OutcomeAllow, ""); !errors.Is(err, approval.ErrUnknown) {
		t.Fatalf("Decide on the dropped request: %v, want ErrUnknown", err)
	}
}

type alwaysViewers struct{}

func (alwaysViewers) ViewerState() (int, <-chan struct{}) { return 1, nil }

func newRecorder() *httptest.ResponseRecorder { return httptest.NewRecorder() }

func adapterMetaNow() adapter.Meta { return adapter.Meta{Now: time.Now()} }
