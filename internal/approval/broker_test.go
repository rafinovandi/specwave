package approval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// fakeViewers is a controllable viewer count.
type fakeViewers struct {
	mu sync.Mutex
	n  int
	ch chan struct{}
}

func newViewers(n int) *fakeViewers { return &fakeViewers{n: n, ch: make(chan struct{})} }

func (f *fakeViewers) ViewerState() (int, <-chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n, f.ch
}

func (f *fakeViewers) set(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n = n
	close(f.ch)
	f.ch = make(chan struct{})
}

// recorder collects emitted events; refuse makes Emit report a drop.
type recorder struct {
	mu     sync.Mutex
	events []event.Event
	refuse func(event.Event) bool
}

func (r *recorder) emit(e event.Event) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.refuse != nil && r.refuse(e) {
		return false
	}
	r.events = append(r.events, e)
	return true
}

func (r *recorder) all() []event.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]event.Event(nil), r.events...)
}

// fakeTimer hands out timer channels the test fires and records the
// requested durations.
type fakeTimer struct {
	mu    sync.Mutex
	asked []time.Duration
	ch    chan time.Time
}

func newFakeTimer() *fakeTimer { return &fakeTimer{ch: make(chan time.Time, 1)} }

func (f *fakeTimer) new(d time.Duration) (<-chan time.Time, func() bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, d)
	return f.ch, func() bool { return true }
}

func (f *fakeTimer) durations() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Duration(nil), f.asked...)
}

var t0 = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

func testRequest(id string) Request {
	return Request{ID: id, SessionID: "s-1", Harness: "claude-code", AgentID: "a1", Tool: "Bash", Command: "rm -rf build", Arrived: t0}
}

type rig struct {
	b       *Broker
	viewers *fakeViewers
	rec     *recorder
	timer   *fakeTimer
	clock   *clock
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

func newRig(viewers int, hold time.Duration) *rig {
	r := &rig{viewers: newViewers(viewers), rec: &recorder{}, timer: newFakeTimer(), clock: &clock{t: t0}}
	gen := event.NewGenerator(func() time.Time { return t0 }, nil)
	r.b = New(Options{
		Hold: hold, Viewers: r.viewers, Emit: r.rec.emit,
		Now: r.clock.now, newTimer: r.timer.new, NewID: gen.New,
	})
	return r
}

func okRender(d Decision) ([]byte, error) {
	return []byte(`{"behavior":"` + string(d.Outcome) + `"}`), nil
}

// hold runs Hold in a goroutine and returns its result channel.
func (r *rig) hold(ctx context.Context, req Request, render RenderFunc) <-chan []byte {
	out := make(chan []byte, 1)
	go func() { out <- r.b.Hold(ctx, req, render) }()
	return out
}

func waitPending(t *testing.T, b *Broker, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, p := range b.Pending() {
			if p.ID == id {
				return
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("request %s never pending", id)
}

func result(t *testing.T, ch <-chan []byte) []byte {
	t.Helper()
	select {
	case b := <-ch:
		return b
	case <-time.After(5 * time.Second):
		t.Fatal("Hold did not return")
	}
	return nil
}

type decisionView struct {
	RequestID  string `json:"request_id"`
	Outcome    string `json:"outcome"`
	By         string `json:"by"`
	DurationMS int64  `json:"duration_ms"`
}

func decisions(t *testing.T, evs []event.Event) []decisionView {
	t.Helper()
	var out []decisionView
	for _, e := range evs {
		if e.Kind != event.KindApprovalDecision {
			t.Fatalf("emitted kind %s, want only approval.decision", e.Kind)
		}
		if err := e.Validate(); err != nil {
			t.Fatalf("emitted event invalid: %v", err)
		}
		var d decisionView
		if err := json.Unmarshal(e.Payload, &d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

// Task 2.1: concurrent resolve has exactly one winner; the rest conflict.
func TestDecideConcurrentOneWinner(t *testing.T) {
	r := newRig(1, time.Minute)
	ch := r.hold(context.Background(), testRequest("req-1"), okRender)
	waitPending(t, r.b, "req-1")

	const n = 64
	var wg sync.WaitGroup
	errs := make([]error, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			out := OutcomeAllow
			msg := ""
			if i%2 == 1 {
				out, msg = OutcomeDeny, "no"
			}
			errs[i] = r.b.Decide("req-1", out, msg)
		}(i)
	}
	close(start)
	wg.Wait()
	wins := 0
	for _, err := range errs {
		switch {
		case err == nil:
			wins++
		case errors.Is(err, ErrResolved):
		default:
			t.Fatalf("Decide error %v, want nil or ErrResolved", err)
		}
	}
	if wins != 1 {
		t.Fatalf("%d winners, want exactly 1", wins)
	}
	if body := result(t, ch); len(body) == 0 {
		t.Fatal("decided request answered with an empty body")
	}
	ds := decisions(t, r.rec.all())
	if len(ds) != 1 || (ds[0].Outcome != "allow" && ds[0].Outcome != "deny") || ds[0].By != ByUser {
		t.Fatalf("decision events %+v, want one human decision", ds)
	}
}

// Task 2.1: the timer racing a decision still leaves one resolution.
func TestResolveRaceTimerVersusDecide(t *testing.T) {
	for i := 0; i < 200; i++ {
		r := newRig(1, time.Minute)
		ch := r.hold(context.Background(), testRequest("req-1"), okRender)
		waitPending(t, r.b, "req-1")
		go func() { r.timer.ch <- t0 }()
		err := r.b.Decide("req-1", OutcomeAllow, "")
		body := result(t, ch)
		ds := decisions(t, r.rec.all())
		if len(ds) != 1 {
			t.Fatalf("run %d: %d decision events, want 1", i, len(ds))
		}
		switch {
		case err == nil:
			if string(body) != `{"behavior":"allow"}` || ds[0].Outcome != "allow" {
				t.Fatalf("run %d: decide won but body %q, event %+v", i, body, ds[0])
			}
		case errors.Is(err, ErrResolved):
			if body != nil || ds[0].Outcome != "expired" || ds[0].By != ByTimeout {
				t.Fatalf("run %d: timer won but body %q, event %+v", i, body, ds[0])
			}
		default:
			t.Fatalf("run %d: Decide error %v", i, err)
		}
	}
}

func TestDecideErrors(t *testing.T) {
	r := newRig(1, time.Minute)
	if err := r.b.Decide("never", OutcomeAllow, ""); !errors.Is(err, ErrUnknown) {
		t.Fatalf("unknown id: %v, want ErrUnknown", err)
	}
	ch := r.hold(context.Background(), testRequest("req-1"), okRender)
	waitPending(t, r.b, "req-1")
	for _, tc := range []struct {
		name    string
		outcome Outcome
		msg     string
	}{
		{"expired is not a human outcome", OutcomeExpired, ""},
		{"released is not a human outcome", OutcomeReleased, ""},
		{"empty outcome", "", ""},
		{"case differs", "Allow", ""},
		{"allow with a message", OutcomeAllow, "sure"},
		{"deny message too long", OutcomeDeny, strings.Repeat("é", MaxMessage+1)},
		{"deny message invalid UTF-8", OutcomeDeny, "\xff"},
	} {
		if err := r.b.Decide("req-1", tc.outcome, tc.msg); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", tc.name, err)
		}
	}
	if len(r.b.Pending()) != 1 {
		t.Fatal("an invalid decision changed the pending request")
	}
	if err := r.b.Decide("req-1", OutcomeDeny, strings.Repeat("é", MaxMessage)); err != nil {
		t.Fatalf("deny at the message limit: %v", err)
	}
	result(t, ch)
	for _, o := range []Outcome{OutcomeAllow, OutcomeDeny} {
		if err := r.b.Decide("req-1", o, ""); !errors.Is(err, ErrResolved) {
			t.Fatalf("second decision: %v, want ErrResolved", err)
		}
	}
}

// Task 2.2: every non-decision path returns an empty body and records the
// request as expired or released; only allow and deny render a body.
func TestHoldPaths(t *testing.T) {
	renderErr := func(Decision) ([]byte, error) { return nil, errors.New("boom") }
	renderEmpty := func(Decision) ([]byte, error) { return nil, nil }
	renderPanic := func(Decision) ([]byte, error) { panic("boom") }
	refuseHuman := func(e event.Event) bool {
		var d decisionView
		_ = json.Unmarshal(e.Payload, &d)
		return d.By == ByUser
	}
	cases := []struct {
		name     string
		viewers  int
		render   RenderFunc
		refuse   func(event.Event) bool
		act      func(r *rig, cancel context.CancelFunc)
		wantBody string
		want     []decisionView // outcome, by
	}{
		{name: "no viewer", viewers: 0, render: okRender,
			want: []decisionView{{Outcome: "released", By: ByNoViewer}}},
		{name: "hold window elapses", viewers: 1, render: okRender,
			act:  func(r *rig, _ context.CancelFunc) { r.timer.ch <- t0 },
			want: []decisionView{{Outcome: "expired", By: ByTimeout}}},
		{name: "last viewer leaves", viewers: 1, render: okRender,
			act:  func(r *rig, _ context.CancelFunc) { r.viewers.set(0) },
			want: []decisionView{{Outcome: "released", By: ByViewerLeft}}},
		{name: "harness goes away", viewers: 1, render: okRender,
			act:  func(_ *rig, cancel context.CancelFunc) { cancel() },
			want: []decisionView{{Outcome: "released", By: ByCancelled}}},
		{name: "shutdown", viewers: 1, render: okRender,
			act:  func(r *rig, _ context.CancelFunc) { r.b.Close() },
			want: []decisionView{{Outcome: "released", By: ByShutdown}}},
		{name: "render error", viewers: 1, render: renderErr,
			act:  func(r *rig, _ context.CancelFunc) { _ = r.b.Decide("req-1", OutcomeAllow, "") },
			want: []decisionView{{Outcome: "released", By: ByError}}},
		{name: "render empty", viewers: 1, render: renderEmpty,
			act:  func(r *rig, _ context.CancelFunc) { _ = r.b.Decide("req-1", OutcomeAllow, "") },
			want: []decisionView{{Outcome: "released", By: ByError}}},
		{name: "render panic", viewers: 1, render: renderPanic,
			act:  func(r *rig, _ context.CancelFunc) { _ = r.b.Decide("req-1", OutcomeDeny, "x") },
			want: []decisionView{{Outcome: "released", By: ByError}}},
		{name: "nil render", viewers: 1, render: nil,
			act:  func(r *rig, _ context.CancelFunc) { _ = r.b.Decide("req-1", OutcomeAllow, "") },
			want: []decisionView{{Outcome: "released", By: ByError}}},
		{name: "decision not recorded", viewers: 1, render: okRender, refuse: refuseHuman,
			act:  func(r *rig, _ context.CancelFunc) { _ = r.b.Decide("req-1", OutcomeAllow, "") },
			want: []decisionView{{Outcome: "released", By: ByError}}},
		{name: "viewer count changes but stays above zero", viewers: 2, render: okRender,
			act: func(r *rig, _ context.CancelFunc) {
				r.viewers.set(1)
				r.viewers.set(3)
				r.timer.ch <- t0
			},
			want: []decisionView{{Outcome: "expired", By: ByTimeout}}},
		{name: "allow", viewers: 1, render: okRender,
			act:      func(r *rig, _ context.CancelFunc) { _ = r.b.Decide("req-1", OutcomeAllow, "") },
			wantBody: `{"behavior":"allow"}`,
			want:     []decisionView{{Outcome: "allow", By: ByUser}}},
		{name: "deny", viewers: 1, render: okRender,
			act:      func(r *rig, _ context.CancelFunc) { _ = r.b.Decide("req-1", OutcomeDeny, "no") },
			wantBody: `{"behavior":"deny"}`,
			want:     []decisionView{{Outcome: "deny", By: ByUser}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(tc.viewers, time.Minute)
			r.rec.refuse = tc.refuse
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			ch := r.hold(ctx, testRequest("req-1"), tc.render)
			if tc.act != nil {
				waitPending(t, r.b, "req-1")
				tc.act(r, cancel)
			}
			body := result(t, ch)
			if string(body) != tc.wantBody {
				t.Fatalf("body %q, want %q", body, tc.wantBody)
			}
			got := decisions(t, r.rec.all())
			if len(got) != len(tc.want) {
				t.Fatalf("decision events %+v, want %+v", got, tc.want)
			}
			for i := range got {
				if got[i].Outcome != tc.want[i].Outcome || got[i].By != tc.want[i].By || got[i].RequestID != "req-1" {
					t.Fatalf("decision event %+v, want %+v", got[i], tc.want[i])
				}
			}
			if len(r.b.Pending()) != 0 {
				t.Fatal("request still pending after Hold returned")
			}
			if err := r.b.Decide("req-1", OutcomeAllow, ""); !errors.Is(err, ErrResolved) {
				t.Fatalf("decision after resolution: %v, want ErrResolved (409)", err)
			}
		})
	}
}

// A decision that wins while the harness has already gone is not sent and
// is recorded released (nobody received it).
func TestHoldDecisionAfterCancel(t *testing.T) {
	r := newRig(1, time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	waitDone := make(chan []byte, 1)
	go func() { waitDone <- r.b.Hold(ctx, testRequest("req-1"), okRender) }()
	waitPending(t, r.b, "req-1")
	if err := r.b.Decide("req-1", OutcomeAllow, ""); err != nil {
		t.Fatal(err)
	}
	cancel()
	body := result(t, waitDone)
	ds := decisions(t, r.rec.all())
	if len(ds) != 1 {
		t.Fatalf("events %+v", ds)
	}
	// Either the decision was taken first (allow sent) or cancel was seen
	// first (released, nothing sent); never an unrecorded allow.
	switch ds[0].Outcome {
	case "allow":
		if string(body) != `{"behavior":"allow"}` {
			t.Fatalf("allow recorded but body %q", body)
		}
	case "released":
		if body != nil || ds[0].By != ByCancelled {
			t.Fatalf("released but body %q by %s", body, ds[0].By)
		}
	default:
		t.Fatalf("outcome %s", ds[0].Outcome)
	}
}

// Task 2.3: the hold window is the validated approval.hold_seconds, used as
// given: 140 s holds 140 s (the timer is asked for exactly 140 s and the
// request stays pending until it fires), and nothing in the package clamps
// it.
func TestHoldWindowUsedAsGiven(t *testing.T) {
	for _, secs := range []int{1, 120, 140} {
		hold := time.Duration(secs) * time.Second
		r := newRig(1, hold)
		if got := r.b.HoldWindow(); got != hold {
			t.Fatalf("HoldWindow %v, want %v", got, hold)
		}
		ch := r.hold(context.Background(), testRequest("req-1"), okRender)
		waitPending(t, r.b, "req-1")
		if d := r.timer.durations(); len(d) != 1 || d[0] != hold {
			t.Fatalf("hold_seconds %d: timer asked for %v, want [%v]", secs, d, hold)
		}
		select {
		case <-ch:
			t.Fatalf("hold_seconds %d: returned before the window ended", secs)
		case <-time.After(20 * time.Millisecond):
		}
		r.clock.set(t0.Add(hold))
		r.timer.ch <- t0.Add(hold)
		if body := result(t, ch); body != nil {
			t.Fatalf("expired hold answered %q", body)
		}
		ds := decisions(t, r.rec.all())
		if len(ds) != 1 || ds[0].Outcome != "expired" || ds[0].DurationMS != hold.Milliseconds() {
			t.Fatalf("hold_seconds %d: events %+v, want expired after %d ms", secs, ds, hold.Milliseconds())
		}
	}
}

// Task 2.3 verify, as a test: no clamp code in internal/approval. The
// package never reads the config limits and never compares the window.
func TestNoClampInPackage(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(data)
		for _, bad := range []string{"MaxHoldSeconds", "internal/config", "clamp(", "min(b.hold", "max(b.hold", "b.hold >", "b.hold <", "opts.Hold >", "opts.Hold <"} {
			if strings.Contains(src, bad) {
				t.Errorf("%s contains %q: the broker must use the validated window as given", f, bad)
			}
		}
	}
}

// Spec "Audit trail after approval": approved after 8 seconds records
// outcome allow, by the dashboard user, duration about 8000 ms.
func TestAuditTrailAfterApproval(t *testing.T) {
	r := newRig(1, 120*time.Second)
	ch := r.hold(context.Background(), testRequest("req-1"), okRender)
	waitPending(t, r.b, "req-1")
	r.clock.set(t0.Add(8 * time.Second))
	if err := r.b.Decide("req-1", OutcomeAllow, ""); err != nil {
		t.Fatal(err)
	}
	result(t, ch)
	evs := r.rec.all()
	ds := decisions(t, evs)
	if len(ds) != 1 || ds[0] != (decisionView{RequestID: "req-1", Outcome: "allow", By: ByUser, DurationMS: 8000}) {
		t.Fatalf("decision %+v", ds)
	}
	e := evs[0]
	if e.SessionID != "s-1" || e.Harness != "claude-code" || e.Agent.ID != "a1" || !e.TS.Equal(t0.Add(8*time.Second)) {
		t.Fatalf("attribution %+v", e)
	}
	// The logged decision carries no command text (it never leaves memory).
	if strings.Contains(string(e.Payload), "rm -rf") {
		t.Fatalf("decision payload holds the command: %s", e.Payload)
	}
}

func TestPendingAndClose(t *testing.T) {
	r := newRig(1, time.Minute)
	ch1 := r.hold(context.Background(), testRequest("req-1"), okRender)
	waitPending(t, r.b, "req-1")
	req2 := testRequest("req-2")
	req2.Arrived = t0.Add(time.Second)
	ch2 := r.hold(context.Background(), req2, okRender)
	waitPending(t, r.b, "req-2")
	p := r.b.Pending()
	if len(p) != 2 || p[0].ID != "req-1" || p[1].ID != "req-2" || p[0].Command != "rm -rf build" {
		t.Fatalf("Pending %+v", p)
	}
	// A duplicate id is never held twice.
	if body := r.b.Hold(context.Background(), testRequest("req-1"), okRender); body != nil {
		t.Fatal("duplicate hold answered")
	}
	r.b.Close()
	r.b.Close() // idempotent
	if result(t, ch1) != nil || result(t, ch2) != nil {
		t.Fatal("shutdown answered with a body")
	}
	if body := r.b.Hold(context.Background(), testRequest("req-3"), okRender); body != nil {
		t.Fatal("hold after Close answered")
	}
	ds := decisions(t, r.rec.all())
	if len(ds) != 3 {
		t.Fatalf("events %+v, want three shutdown releases", ds)
	}
	for _, d := range ds {
		if d.Outcome != "released" || d.By != ByShutdown {
			t.Fatalf("event %+v", d)
		}
	}
}

func TestResolvedCapacity(t *testing.T) {
	r := newRig(0, time.Minute) // no viewer: each request resolves at once
	for i := 0; i < ResolvedCapacity+1; i++ {
		r.b.Hold(context.Background(), testRequest(fmt.Sprintf("req-%d", i)), okRender)
	}
	first := "req-0"
	if err := r.b.Decide(first, OutcomeAllow, ""); !errors.Is(err, ErrUnknown) {
		t.Fatalf("oldest forgotten id: %v, want ErrUnknown", err)
	}
	last := fmt.Sprintf("req-%d", ResolvedCapacity)
	if err := r.b.Decide(last, OutcomeAllow, ""); !errors.Is(err, ErrResolved) {
		t.Fatalf("recent id: %v, want ErrResolved", err)
	}
}

// Without viewers or an emitter the broker still answers empty.
func TestNilSeams(t *testing.T) {
	b := New(Options{Hold: time.Second})
	if body := b.Hold(context.Background(), testRequest("req-1"), okRender); body != nil {
		t.Fatalf("body %q", body)
	}
	if !OutcomeAllow.Human() || !OutcomeDeny.Human() || OutcomeExpired.Human() || OutcomeReleased.Human() {
		t.Fatal("Human()")
	}
}

// A reserved request is pending before its Hold starts, so a decision that
// arrives in between finds it; each way of ending the reservation records
// exactly what happened to it, and only a decision the harness can still
// receive is sent.
func TestReservation(t *testing.T) {
	cancelled := func() context.Context {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		return ctx
	}
	for _, tc := range []struct {
		name    string
		viewers int
		decide  Outcome // "" decides nothing before Hold
		ctx     func() context.Context
		cancel  bool // the event was not accepted: Cancel, not Hold
		body    string
		want    []decisionView // nil: nothing recorded
		after   error          // Decide on the id afterwards
	}{
		{name: "cancelled before hold", viewers: 1, ctx: cancelled,
			want: []decisionView{{RequestID: "req-1", Outcome: "released", By: ByCancelled}}, after: ErrResolved},
		{name: "decided before hold", viewers: 1, decide: OutcomeAllow, ctx: context.Background,
			body: `{"behavior":"allow"}`, want: []decisionView{{RequestID: "req-1", Outcome: "allow", By: ByUser}}, after: ErrResolved},
		{name: "decided, then the harness left", viewers: 1, decide: OutcomeAllow, ctx: cancelled,
			want: []decisionView{{RequestID: "req-1", Outcome: "released", By: ByCancelled}}, after: ErrResolved},
		{name: "decided, then the last viewer left", viewers: 0, decide: OutcomeDeny, ctx: context.Background,
			body: `{"behavior":"deny"}`, want: []decisionView{{RequestID: "req-1", Outcome: "deny", By: ByUser}}, after: ErrResolved},
		{name: "no viewer", viewers: 0, ctx: context.Background,
			want: []decisionView{{RequestID: "req-1", Outcome: "released", By: ByNoViewer}}, after: ErrResolved},
		{name: "event not accepted", viewers: 1, ctx: context.Background, cancel: true, after: ErrUnknown},
		{name: "decided, event not accepted", viewers: 1, decide: OutcomeAllow, ctx: context.Background, cancel: true, after: ErrResolved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(tc.viewers, time.Minute)
			res := r.b.Reserve(testRequest("req-1"))
			if p := r.b.Pending(); len(p) != 1 || p[0].ID != "req-1" {
				t.Fatalf("Pending after Reserve %+v", p)
			}
			if tc.decide != "" {
				if err := r.b.Decide("req-1", tc.decide, ""); err != nil {
					t.Fatalf("Decide while reserved: %v", err)
				}
			}
			var body []byte
			if tc.cancel {
				res.Cancel()
				res.Cancel() // idempotent
				if b := res.Hold(context.Background(), okRender); b != nil {
					t.Fatalf("Hold after Cancel answered %q", b)
				}
			} else {
				body = res.Hold(tc.ctx(), okRender)
				if b := res.Hold(context.Background(), okRender); b != nil {
					t.Fatalf("second Hold answered %q", b)
				}
				res.Cancel() // no-op after Hold
			}
			if string(body) != tc.body {
				t.Fatalf("body %q, want %q", body, tc.body)
			}
			ds := decisions(t, r.rec.all())
			if len(ds) != len(tc.want) {
				t.Fatalf("recorded %+v, want %+v", ds, tc.want)
			}
			for i := range ds {
				if ds[i].RequestID != tc.want[i].RequestID || ds[i].Outcome != tc.want[i].Outcome || ds[i].By != tc.want[i].By {
					t.Fatalf("recorded %+v, want %+v", ds, tc.want)
				}
			}
			if len(r.b.Pending()) != 0 {
				t.Fatalf("still pending: %+v", r.b.Pending())
			}
			if err := r.b.Decide("req-1", OutcomeAllow, ""); !errors.Is(err, tc.after) {
				t.Fatalf("Decide afterwards: %v, want %v", err, tc.after)
			}
		})
	}
}

// A reservation that could not register its request holds nothing; only one
// refused because the broker closed is recorded (released by shutdown, as
// Hold always did), and a duplicate is never recorded.
func TestReservationNotRegistered(t *testing.T) {
	r := newRig(1, time.Minute)
	first := r.b.Reserve(testRequest("req-1"))
	if b := r.b.Reserve(testRequest("req-1")).Hold(context.Background(), okRender); b != nil {
		t.Fatalf("duplicate held: %q", b)
	}
	dup := r.b.Reserve(testRequest("req-1"))
	dup.Cancel() // must not forget the first reservation
	if p := r.b.Pending(); len(p) != 1 {
		t.Fatalf("Pending %+v, want the first reservation", p)
	}
	r.b.Close()
	if b := first.Hold(context.Background(), okRender); b != nil {
		t.Fatalf("hold after Close answered %q", b)
	}
	if b := r.b.Reserve(testRequest("req-2")).Hold(context.Background(), okRender); b != nil {
		t.Fatalf("hold after Close answered %q", b)
	}
	r.b.Reserve(testRequest("req-3")).Cancel()
	ds := decisions(t, r.rec.all())
	if len(ds) != 2 || ds[0].RequestID != "req-1" || ds[1].RequestID != "req-2" {
		t.Fatalf("recorded %+v, want req-1 and req-2 released by shutdown", ds)
	}
	for _, d := range ds {
		if d.Outcome != "released" || d.By != ByShutdown {
			t.Fatalf("recorded %+v", d)
		}
	}
}
