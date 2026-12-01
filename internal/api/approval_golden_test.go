package api_test

// Approval golden session (add-approval-broker task 5.1, FR-34, FR-60…FR-65).
// The recorded Claude Code 2.1.332 PermissionRequest is re-addressed to a
// multi-agent session, normalized by the real claudecode adapter, and held
// by the real approval broker, whose decision bodies the adapter renders;
// the log is testdata/sessions/approval-broker.events.jsonl (its .state.json
// is the projector's, internal/project). It covers approve, deny with a
// message, expire, and release (last viewer left, no viewer, shutdown).
//
// Regenerate: go test ./internal/api -run TestApprovalGolden -update-approval
// then: go test ./internal/project -run TestGoldenSessions -update

import (
	"context"
	"encoding/json"
	"flag"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/approval"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
)

var updateApproval = flag.Bool("update-approval", false,
	"rewrite testdata/sessions/approval-broker.events.jsonl")

// goldenViewers is a settable viewer count.
type goldenViewers struct {
	mu sync.Mutex
	n  int
	ch chan struct{}
}

func (v *goldenViewers) ViewerState() (int, <-chan struct{}) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.n, v.ch
}

func (v *goldenViewers) set(n int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.n = n
	close(v.ch)
	v.ch = make(chan struct{})
}

// approvalSim holds the sim's requests through two brokers sharing its log:
// one with the default 120 s window, one whose window ends at once (the
// clock is moved by the window first, so duration_ms reads 120000).
type approvalSim struct {
	*sim
	viewers   *goldenViewers
	long      *approval.Broker
	short     *approval.Broker
	emitMu    sync.Mutex
	requested map[string]string // request id → agent
}

func newApprovalSim(t *testing.T) *approvalSim {
	s := newSim(t, 0x20, false)
	a := &approvalSim{sim: s, viewers: &goldenViewers{ch: make(chan struct{})}, requested: map[string]string{}}
	emit := func(e event.Event) bool {
		a.emitMu.Lock()
		defer a.emitMu.Unlock()
		s.log = append(s.log, s.cor.Enrich(e)...)
		return true
	}
	now := func() time.Time { return s.now }
	a.long = approval.New(approval.Options{Hold: 120 * time.Second, Viewers: a.viewers, Emit: emit, Now: now, NewID: s.gen.New})
	a.short = approval.New(approval.Options{Hold: time.Nanosecond, Viewers: a.viewers, Emit: emit, Now: now, NewID: s.gen.New})
	return a
}

// permission posts a PermissionRequest by agent for cmd and starts its
// hold on b; it returns the request id and the hold's result channel.
func (a *approvalSim) permission(b *approval.Broker, agent, typ, cmd string) (string, <-chan []byte) {
	a.t.Helper()
	out := a.hook("permission-request", func(m map[string]any) {
		as(m, agent, typ)
		m["tool_input"] = map[string]any{"command": cmd, "description": "Run " + cmd}
	})
	if len(out) != 1 || out[0].Kind != event.KindApprovalRequest {
		a.t.Fatalf("PermissionRequest gave %v", out)
	}
	e := out[0]
	raw := a.lastRaw(agent, typ, cmd)
	perm, ok := a.ad.Permission(raw)
	if !ok || perm.AgentID != e.Agent.ID {
		a.t.Fatalf("Permission() = %+v, %v", perm, ok)
	}
	req := approval.Request{ID: e.ID, SessionID: e.SessionID, Harness: e.Harness, AgentID: e.Agent.ID,
		Tool: perm.Tool, Command: perm.Command, Arrived: e.TS}
	a.requested[e.ID] = e.Agent.ID
	ch := make(chan []byte, 1)
	render := func(d approval.Decision) ([]byte, error) {
		return a.ad.Decision(adapter.Decision{Outcome: adapter.Outcome(d.Outcome), Message: d.Message, By: d.By})
	}
	go func() { ch <- b.Hold(context.Background(), req, render) }()
	return e.ID, ch
}

// lastRaw rebuilds the payload permission just sent (Permission reads the
// same bytes the handler would hand it).
func (a *approvalSim) lastRaw(agent, typ, cmd string) []byte {
	m := a.template("permission-request")
	m["session_id"] = a.session
	m["transcript_path"] = transcriptDir + a.session + ".jsonl"
	as(m, agent, typ)
	m["tool_input"] = map[string]any{"command": cmd, "description": "Run " + cmd}
	raw, err := json.Marshal(m)
	if err != nil {
		a.t.Fatal(err)
	}
	return raw
}

func (a *approvalSim) waitPending(b *approval.Broker, id string) {
	a.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, p := range b.Pending() {
			if p.ID == id {
				// The agent is blocked while the request is pending (FR-34).
				if st := project.Fold(a.log); st.Agents[a.requested[id]].Status != "blocked" {
					a.t.Fatalf("agent %s is %q during the hold, want blocked", a.requested[id], st.Agents[a.requested[id]].Status)
				}
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	a.t.Fatalf("request %s never held", id)
}

func (a *approvalSim) answer(ch <-chan []byte) []byte {
	a.t.Helper()
	select {
	case b := <-ch:
		return b
	case <-time.After(5 * time.Second):
		a.t.Fatal("hold did not end")
	}
	return nil
}

func TestApprovalGolden(t *testing.T) {
	a := newApprovalSim(t)
	const (
		backend  = "a0000000000000b1"
		frontend = "a0000000000000f1"
	)
	a.start()
	a.started("", backend, "backend-engineer")
	a.started("", frontend, "frontend-engineer")
	a.viewers.set(1)

	// Approve after 8 s (spec "Audit trail after approval").
	allowID, ch := a.permission(a.long, backend, "backend-engineer", "rm -rf build")
	a.waitPending(a.long, allowID)
	a.wait(8 * time.Second)
	if err := a.long.Decide(allowID, approval.OutcomeAllow, ""); err != nil {
		t.Fatal(err)
	}
	if body := a.answer(ch); string(body) != `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}` {
		t.Fatalf("allow body %s", body)
	}

	// Deny with a reason (spec "Deny with reason").
	denyID, ch := a.permission(a.long, backend, "backend-engineer", "psql prod")
	a.waitPending(a.long, denyID)
	a.wait(3 * time.Second)
	if err := a.long.Decide(denyID, approval.OutcomeDeny, "Use the scratch database instead."); err != nil {
		t.Fatal(err)
	}
	if body := a.answer(ch); string(body) != `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Use the scratch database instead."}}}` {
		t.Fatalf("deny body %s", body)
	}

	// The orchestrator's request expires (spec "Hold window expires").
	expireID, ch := a.permissionAfter(a.short, event.MainAgentID, "", "git push", 120*time.Second)
	if body := a.answer(ch); body != nil {
		t.Fatalf("expired body %s", body)
	}

	// The last viewer leaves (spec "Last viewer disconnects").
	leftID, ch := a.permission(a.long, frontend, "frontend-engineer", "npm publish")
	a.waitPending(a.long, leftID)
	a.wait(2 * time.Second)
	a.viewers.set(0)
	if body := a.answer(ch); body != nil {
		t.Fatalf("viewer-left body %s", body)
	}

	// Nobody watching (spec "Browser closed"): released at once.
	noViewerID, ch := a.permission(a.long, frontend, "frontend-engineer", "curl https://example.com")
	if body := a.answer(ch); body != nil {
		t.Fatalf("no-viewer body %s", body)
	}

	// Shutdown mid-hold (spec "Server shuts down mid-hold").
	a.viewers.set(1)
	shutID, ch := a.permission(a.long, backend, "backend-engineer", "make deploy")
	a.waitPending(a.long, shutID)
	a.wait(500 * time.Millisecond)
	a.long.Close()
	if body := a.answer(ch); body != nil {
		t.Fatalf("shutdown body %s", body)
	}

	a.stopped(backend, "backend-engineer", "Cleaned build/.")
	a.stopped(frontend, "frontend-engineer", "Publish left to the user.")
	a.end()

	st := project.Fold(a.log)
	want := map[string][2]string{
		allowID:    {"allow", approval.ByUser},
		denyID:     {"deny", approval.ByUser},
		expireID:   {"expired", approval.ByTimeout},
		leftID:     {"released", approval.ByViewerLeft},
		noViewerID: {"released", approval.ByNoViewer},
		shutID:     {"released", approval.ByShutdown},
	}
	for id, w := range want {
		r := st.Requests[id]
		if r == nil || r.Status != "resolved" || r.Outcome != w[0] || r.By != w[1] || r.AgentID != a.requested[id] {
			t.Errorf("request %s = %+v, want resolved %s by %s", id, r, w[0], w[1])
		}
	}
	if len(st.Requests) != len(want) {
		t.Errorf("%d requests projected, want %d", len(st.Requests), len(want))
	}
	for id, ag := range st.Agents {
		if ag.Status == "blocked" {
			t.Errorf("agent %s still blocked after every request resolved", id)
		}
	}
	var allowDur float64
	for _, e := range a.log {
		if e.Kind != event.KindApprovalDecision {
			continue
		}
		var p map[string]any
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p["request_id"] == allowID {
			allowDur = p["duration_ms"].(float64)
		}
		if p["request_id"] == expireID && p["duration_ms"].(float64) != 120000 {
			t.Errorf("expired duration_ms %v, want 120000", p["duration_ms"])
		}
	}
	if allowDur != 8000 {
		t.Errorf("approved after 8 s: duration_ms %v, want 8000", allowDur)
	}
	checkLog(t, a.log)
	compareFileUpdate(t, filepath.Join(fixtureRoot, "sessions", "approval-broker.events.jsonl"), encodeLog(t, a.log), compareLog, *updateApproval, "-update-approval")
}

// permissionAfter is permission with the clock moved by d after the request
// arrives and before the hold starts, for the short broker whose window ends
// at once.
func (a *approvalSim) permissionAfter(b *approval.Broker, agent, typ, cmd string, d time.Duration) (string, <-chan []byte) {
	a.t.Helper()
	out := a.hook("permission-request", func(m map[string]any) {
		as(m, agent, typ)
		m["tool_input"] = map[string]any{"command": cmd, "description": "Run " + cmd}
	})
	e := out[0]
	a.requested[e.ID] = e.Agent.ID
	a.wait(d)
	ch := make(chan []byte, 1)
	req := approval.Request{ID: e.ID, SessionID: e.SessionID, Harness: e.Harness, AgentID: e.Agent.ID, Arrived: e.TS}
	render := func(dd approval.Decision) ([]byte, error) {
		return a.ad.Decision(adapter.Decision{Outcome: adapter.Outcome(dd.Outcome), Message: dd.Message, By: dd.By})
	}
	go func() { ch <- b.Hold(context.Background(), req, render) }()
	return e.ID, ch
}
