package openspec

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

type syncBody struct {
	Source         string            `json:"source"`
	Schema         string            `json:"schema"`
	CompletedTasks *int              `json:"completedTasks"`
	TotalTasks     *int              `json:"totalTasks"`
	Status         string            `json:"status"`
	Artifacts      []artifactPayload `json:"artifacts"`
	Stages         map[string]string `json:"stages"`
	Archived       bool              `json:"archived"`
	OpenSpec       *Status           `json:"openspec"`
}

func body(t *testing.T, e event.Event) syncBody {
	t.Helper()
	var b syncBody
	if err := json.Unmarshal(e.Payload, &b); err != nil {
		t.Fatalf("payload %s: %v", e.Payload, err)
	}
	return b
}

func mustValid(t *testing.T, evs []event.Event) {
	t.Helper()
	for _, e := range evs {
		if err := e.Validate(); err != nil {
			t.Errorf("event %s %s invalid: %v", e.Kind, e.ChangeID, err)
		}
		if e.Agent.ID != event.MainAgentID || e.Harness != "claude-code" || e.SessionID != "sess-1" {
			t.Errorf("envelope = %+v", e)
		}
	}
}

// FR-22, FR-23: the first cycle reports every change from the CLI, for every
// recorded CLI version, and the dashboard's counts come from list --json.
func TestFirstCycleFromFixtures_FR22(t *testing.T) {
	for _, v := range versions(t) {
		t.Run(v, func(t *testing.T) {
			p, r, log, _ := testPoller(t, v)
			if !p.RunOnce(context.Background()) {
				t.Fatal("cycle did not run")
			}
			evs := log.all()
			mustValid(t, evs)
			st := statusEvents(evs)
			if len(st) != 1 {
				t.Fatalf("status events = %d, want 1", len(st))
			}
			if o := body(t, st[0]).OpenSpec; o == nil || o.State != StateAvailable || o.Version != v || o.Notice != "" {
				t.Errorf("status = %+v", o)
			}
			by := syncEvents(evs)
			if len(by) != 3 {
				t.Fatalf("changes = %v", by)
			}
			auth := body(t, by["add-auth"][0])
			if auth.Source != "cli" || auth.Schema != "spec-driven" || auth.Archived {
				t.Errorf("add-auth = %+v", auth)
			}
			if auth.CompletedTasks == nil || *auth.CompletedTasks != 3 || *auth.TotalTasks != 8 {
				t.Errorf("tasks = %v/%v", auth.CompletedTasks, auth.TotalTasks)
			}
			// FR-74: the CLI's own status word for the change board travels with the counts.
			if auth.Status != "in-progress" || body(t, by["add-billing"][0]).Status != "no-tasks" {
				t.Errorf("status words = %q, %q", auth.Status, body(t, by["add-billing"][0]).Status)
			}
			wantStages := map[string]string{"propose": "done", "specs": "done", "design": "done", "tasks": "done", "apply": "running"}
			if !reflect.DeepEqual(auth.Stages, wantStages) {
				t.Errorf("stages = %v", auth.Stages)
			}
			if len(auth.Artifacts) != 4 || auth.Artifacts[3].ID != "tasks" || !reflect.DeepEqual(auth.Artifacts[3].Requires, []string{"specs", "design"}) {
				t.Errorf("artifacts = %+v", auth.Artifacts)
			}
			bill := body(t, by["add-billing"][0])
			if bill.Stages["tasks"] != "blocked" || bill.Stages["specs"] != "queued" {
				t.Errorf("add-billing stages = %v", bill.Stages)
			}
			// Fixed argv, run in the session cwd, version asked once.
			wantCalls := [][]string{{"--version"}, {"status", "--all", "--json"}, {"list", "--json"}}
			if !reflect.DeepEqual(r.calls, wantCalls) {
				t.Errorf("calls = %v", r.calls)
			}
			for _, d := range r.dirs {
				if d != "/work/demo" {
					t.Errorf("ran in %q", d)
				}
			}
			// Timestamps are whole milliseconds and ids are ULIDs.
			for _, e := range evs {
				if !e.TS.Equal(e.TS.Truncate(time.Millisecond)) || !event.ValidID(e.ID) {
					t.Errorf("ts/id = %v %q", e.TS, e.ID)
				}
			}
		})
	}
}

// Task 3.3: two identical polls produce one event per change.
func TestDiffBeforeEmit(t *testing.T) {
	p, r, log, _ := testPoller(t, "2.2.0")
	for i := 0; i < 3; i++ {
		p.RunOnce(context.Background())
	}
	if n := len(log.all()); n != 4 { // 1 status + 3 changes
		t.Fatalf("events = %d, want 4", n)
	}
	if r.count("--version") != 1 {
		t.Errorf("--version ran %d times", r.count("--version"))
	}
}

// FR-22: a task ticked by hand is one event for that change only.
func TestTaskCountChangeEmitsOneEvent_FR22(t *testing.T) {
	p, r, log, _ := testPoller(t, "2.2.0")
	p.RunOnce(context.Background())
	log.take()

	list := string(fixture(t, "2.2.0", "list.json"))
	updated := strings.Replace(list, `"completedTasks": 3`, `"completedTasks": 4`, 1)
	if updated == list {
		t.Fatal("fixture edit failed")
	}
	r.set("list --json", reply{out: []byte(updated)})
	p.RunOnce(context.Background())
	evs := log.take()
	if len(evs) != 1 || evs[0].ChangeID != "add-auth" {
		t.Fatalf("events = %+v", evs)
	}
	if b := body(t, evs[0]); *b.CompletedTasks != 4 || b.Stages["apply"] != "running" {
		t.Errorf("body = %+v", b)
	}

	// All tasks done: apply done.
	r.set("list --json", reply{out: []byte(strings.Replace(list, `"completedTasks": 3`, `"completedTasks": 8`, 1))})
	p.RunOnce(context.Background())
	evs = log.take()
	if len(evs) != 1 || body(t, evs[0]).Stages["apply"] != "done" {
		t.Fatalf("events = %+v", evs)
	}
}

// FR-24: a change that leaves the CLI list and whose folder is under
// changes/archive/ is reported archived, once.
func TestArchiveDetection_FR24(t *testing.T) {
	p, r, log, _ := testPoller(t, "2.2.0")
	var listed []string
	var listedDir string
	p.o.ListDirs = func(dir string) ([]string, error) { listedDir = dir; return listed, nil }
	p.RunOnce(context.Background())
	log.take()

	// add-auth leaves both commands' output.
	dropAuth := func(raw []byte, nameKey string) []byte {
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		var keep []any
		for _, c := range m["changes"].([]any) {
			if c.(map[string]any)[nameKey] != "add-auth" {
				keep = append(keep, c)
			}
		}
		m["changes"] = keep
		b, _ := json.Marshal(m)
		return b
	}
	r.set("status --all --json", reply{out: dropAuth(fixture(t, "2.2.0", "status-all.json"), "changeName")})
	r.set("list --json", reply{out: dropAuth(fixture(t, "2.2.0", "list.json"), "name")})

	// Gone, folder not there yet: nothing emitted.
	p.RunOnce(context.Background())
	if evs := log.take(); len(evs) != 0 {
		t.Fatalf("events = %+v", evs)
	}
	if listedDir != "/work/demo/openspec/changes/archive" {
		t.Errorf("listed %q (root comes from the CLI's root.path)", listedDir)
	}

	// The folder appears.
	listed = []string{"2026-11-28-add-auth", "2026-11-01-other"}
	p.RunOnce(context.Background())
	evs := log.take()
	if len(evs) != 1 || evs[0].ChangeID != "add-auth" {
		t.Fatalf("events = %+v", evs)
	}
	b := body(t, evs[0])
	if !b.Archived || b.Stages["archive"] != "done" || b.Stages["apply"] != "running" || *b.CompletedTasks != 3 {
		t.Errorf("archived body = %+v", b)
	}
	mustValid(t, evs)

	// Reported once only.
	p.RunOnce(context.Background())
	if evs := log.take(); len(evs) != 0 {
		t.Fatalf("repeat events = %+v", evs)
	}
}

// A change that vanishes with no archive folder is forgotten quietly.
func TestVanishedWithoutFolderIsForgotten(t *testing.T) {
	p, r, log, _ := testPoller(t, "2.2.0")
	p.RunOnce(context.Background())
	log.take()
	r.set("status --all --json", reply{out: []byte(`{"changes":[]}`)})
	r.set("list --json", reply{out: []byte(`{"changes":[]}`)})
	for i := 0; i < vanishGrace+2; i++ {
		p.RunOnce(context.Background())
	}
	if evs := log.take(); len(evs) != 0 {
		t.Fatalf("events = %+v", evs)
	}
	p.mu.Lock()
	n := len(p.views) + len(p.missing)
	p.mu.Unlock()
	if n != 0 {
		t.Errorf("tracking %d leftovers", n)
	}
	// A change with that name coming back is reported afresh.
	r.set("status --all --json", reply{out: fixture(t, "2.2.0", "status-all.json")})
	r.set("list --json", reply{out: fixture(t, "2.2.0", "list.json")})
	p.RunOnce(context.Background())
	if evs := log.take(); len(evs) != 3 {
		t.Fatalf("events = %d", len(evs))
	}
}

// FR-25: no binary gives one unavailable status, no change events, and the
// poller recovers when the binary appears.
func TestMissingCLI_FR25(t *testing.T) {
	p, r, log, _ := testPoller(t, "2.2.0")
	r.hook = func(context.Context, []string) (reply, bool) {
		return reply{err: ErrNotFound}, true
	}
	for i := 0; i < 3; i++ {
		p.RunOnce(context.Background())
	}
	evs := log.take()
	if len(evs) != 1 {
		t.Fatalf("events = %d, want 1 status", len(evs))
	}
	if o := body(t, evs[0]).OpenSpec; o == nil || o.State != StateUnavailable || o.Reason != ReasonCLIMissing {
		t.Errorf("status = %+v", o)
	}
	if p.Status().Reason != ReasonCLIMissing {
		t.Errorf("Status() = %+v", p.Status())
	}
	r.mu.Lock()
	r.hook = nil
	r.mu.Unlock()
	p.RunOnce(context.Background())
	evs = log.take()
	if len(evs) != 4 || body(t, evs[0]).OpenSpec.State != StateAvailable {
		t.Fatalf("after recovery: %d events", len(evs))
	}
}

// FR-25, NFR-05: every way the CLI can fail is a reason, never an error or a
// change event.
func TestFailureReasons_FR25(t *testing.T) {
	noRoot := fixture(t, "2.2.0", "list-no-root.json")
	tests := []struct {
		name   string
		args   string
		reply  reply
		reason string
	}{
		{"timeout", "status --all --json", reply{err: ErrTimeout}, ReasonTimeout},
		{"deadline", "status --all --json", reply{err: context.DeadlineExceeded}, ReasonTimeout},
		{"exit", "status --all --json", reply{err: &ExitError{Code: 2}}, ReasonExit},
		{"exit on list", "list --json", reply{err: &ExitError{Code: 2}}, ReasonExit},
		{"no root", "list --json", reply{out: noRoot, err: &ExitError{Code: 1}}, ReasonNoRoot},
		{"bad json status", "status --all --json", reply{out: []byte("<html>")}, ReasonBadJSON},
		{"bad json list", "list --json", reply{out: []byte(`{"changes":7}`)}, ReasonBadJSON},
		{"empty output", "list --json", reply{out: nil}, ReasonBadJSON},
		{"too large", "list --json", reply{err: ErrOutputTooLarge}, ReasonTooLarge},
		{"other error", "list --json", reply{err: errors.New("boom")}, ReasonExit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, r, log, _ := testPoller(t, "2.2.0")
			r.set(tt.args, tt.reply)
			p.RunOnce(context.Background())
			evs := log.all()
			if len(evs) != 1 || len(syncEvents(evs)) != 0 {
				t.Fatalf("events = %+v", evs)
			}
			o := body(t, evs[0]).OpenSpec
			if o == nil || o.State != StateUnavailable || o.Reason != tt.reason || o.Version != "2.2.0" {
				t.Errorf("status = %+v, want reason %s", o, tt.reason)
			}
			// Fixed again: the next cycle recovers.
			r.set(tt.args, reply{out: fixture(t, "2.2.0", map[string]string{"status --all --json": "status-all.json", "list --json": "list.json"}[tt.args])})
			p.RunOnce(context.Background())
			if n := len(syncEvents(log.all())); n != 3 {
				t.Errorf("after recovery: %d change events", n)
			}
		})
	}
}

func TestInvalidCwd(t *testing.T) {
	for _, cwd := range []string{"", "relative/dir"} {
		p, r, log, _ := testPoller(t, "2.2.0")
		p.o.Cwd = cwd
		p.RunOnce(context.Background())
		evs := log.all()
		if len(evs) != 1 || body(t, evs[0]).OpenSpec.Reason != ReasonNoCwd || r.total() != 0 {
			t.Errorf("cwd %q: events = %+v, calls = %d", cwd, evs, r.total())
		}
	}
}

// FR-26: any version proceeds; only the notice differs, and unknown fields
// are ignored.
func TestVersionTolerance_FR26(t *testing.T) {
	// version is what the session status carries: the matched number, or
	// none when the output holds no version (spec "Unreadable version").
	tests := []struct{ ver, version, notice string }{
		{"3.0.0\n", "3.0.0", NoticeAboveTested},
		{"2.4.0\n", "2.4.0", NoticeAboveTested},
		{"2.3.7\n", "2.3.7", NoticeNone},
		{"1.10.0\n", "1.10.0", NoticeBelow},
		{"banana\n", "", NoticeUnparseable},
	}
	for _, tt := range tests {
		t.Run(tt.ver, func(t *testing.T) {
			p, r, log, _ := testPoller(t, "2.2.0")
			r.set("--version", reply{out: []byte(tt.ver)})
			future := strings.Replace(string(fixture(t, "2.2.0", "status-all.json")), `"schemaName"`, `"v3Only": {"a": [1]}, "schemaName"`, 1)
			r.set("status --all --json", reply{out: []byte(future)})
			p.RunOnce(context.Background())
			evs := log.all()
			if len(syncEvents(evs)) != 3 {
				t.Fatalf("changes = %d, reconciliation must proceed", len(syncEvents(evs)))
			}
			o := body(t, statusEvents(evs)[0]).OpenSpec
			if o.State != StateAvailable || o.Version != tt.version || o.Notice != tt.notice {
				t.Errorf("status = %+v, want version %q notice %q", o, tt.version, tt.notice)
			}
		})
	}
	// A --version that fails still lets the JSON commands run.
	p, r, log, _ := testPoller(t, "2.2.0")
	r.set("--version", reply{err: &ExitError{Code: 1}})
	p.RunOnce(context.Background())
	if len(syncEvents(log.all())) != 3 {
		t.Error("version failure blocked reconciliation")
	}
	if st := p.Status(); st.Notice != NoticeUnparseable || st.Version != "" {
		t.Errorf("status = %+v", st)
	}
}

// FR-26 spec "Below the floor": a CLI older than the floor is still polled.
// When it cannot answer `status --all --json` (the command the floor exists
// for) the pipeline shows the reason exit_error with the version and its
// notice; nothing else is blocked, and a later cycle that gets an answer reads
// every change with the notice kept and the version not asked again.
func TestBelowFloorStillPolled_FR26(t *testing.T) {
	p, r, log, _ := testPoller(t, "2.2.0")
	r.set("--version", reply{out: []byte("1.10.9\n")})
	r.set("status --all --json", reply{err: &ExitError{Code: 1}})
	if !p.RunOnce(context.Background()) {
		t.Fatal("cycle did not run")
	}
	evs := log.take()
	mustValid(t, evs)
	if len(evs) != 1 || len(syncEvents(evs)) != 0 {
		t.Fatalf("events = %+v, want one status event", evs)
	}
	want := Status{State: StateUnavailable, Reason: ReasonExit, Version: "1.10.9", Notice: NoticeBelow}
	if o := body(t, evs[0]).OpenSpec; o == nil || *o != want {
		t.Errorf("status = %+v, want %+v", o, want)
	}
	if got := p.Status(); got != want {
		t.Errorf("Status() = %+v, want %+v", got, want)
	}

	// The CLI answers on the next cycle: every change is read, the notice stays.
	r.set("status --all --json", reply{out: fixture(t, "2.2.0", "status-all.json")})
	if !p.RunOnce(context.Background()) {
		t.Fatal("second cycle did not run")
	}
	evs = log.take()
	mustValid(t, evs)
	if n := len(syncEvents(evs)); n != 3 {
		t.Errorf("changes after the CLI answered = %d, want 3", n)
	}
	want = Status{State: StateAvailable, Version: "1.10.9", Notice: NoticeBelow}
	st := statusEvents(evs)
	if len(st) != 1 {
		t.Fatalf("status events = %d, want 1", len(st))
	}
	if o := body(t, st[0]).OpenSpec; o == nil || *o != want {
		t.Errorf("status = %+v, want %+v", o, want)
	}
	if n := r.count("--version"); n != 1 {
		t.Errorf("--version asked %d times, want once per session", n)
	}
}

func TestInvalidChangeNamesAreSkipped(t *testing.T) {
	p, r, log, _ := testPoller(t, "2.2.0")
	r.set("status --all --json", reply{out: []byte(`{"changes":[{"changeName":"good-one","artifacts":[]},{"changeName":"-rf","artifacts":[]},{"changeName":"a..b"}]}`)})
	r.set("list --json", reply{out: []byte(`{"changes":[{"name":"good-one","completedTasks":1,"totalTasks":2},{"name":"-rf"}]}`)})
	p.RunOnce(context.Background())
	p.RunOnce(context.Background())
	evs := log.all()
	mustValid(t, evs)
	by := syncEvents(evs)
	if len(by) != 1 || len(by["good-one"]) != 1 {
		t.Errorf("changes = %v", by)
	}
	notes := 0
	for _, e := range evs {
		if e.Kind == event.KindNote {
			notes++
			if strings.Contains(string(e.Payload), "-rf") {
				t.Errorf("note leaks the bad name: %s", e.Payload)
			}
		}
	}
	if notes != 2 { // two bad names, each reported once
		t.Errorf("notes = %d, want 2", notes)
	}
}

// A change only in list (or only in status) is still reported, with what is known.
func TestPartialViews(t *testing.T) {
	p, r, log, _ := testPoller(t, "2.2.0")
	r.set("status --all --json", reply{out: []byte(`{"changes":[{"changeName":"only-status","schemaName":"spec-driven","artifacts":[{"id":"proposal","status":"done"}]}]}`)})
	r.set("list --json", reply{out: []byte(`{"changes":[{"name":"only-list","completedTasks":1,"totalTasks":2}],"root":null}`)})
	p.RunOnce(context.Background())
	by := syncEvents(log.all())
	s := body(t, by["only-status"][0])
	if s.CompletedTasks != nil || s.Stages["apply"] != "" || s.Stages["propose"] != "done" {
		t.Errorf("only-status = %+v", s)
	}
	l := body(t, by["only-list"][0])
	if *l.TotalTasks != 2 || l.Stages["apply"] != "running" || len(l.Artifacts) != 0 {
		t.Errorf("only-list = %+v", l)
	}
}

// Cadence (FR-22): immediate on request, on ticks while active, silent when idle.
func TestCadence_FR22(t *testing.T) {
	p, r, log, clk := testPoller(t, "2.2.0")
	p.Start()
	defer p.Stop()
	p.Start() // second Start is a no-op

	// First cycle runs at once without a tick.
	log.waitFor(t, 4)
	if r.count("status --all --json") != 1 {
		t.Fatalf("first cycle count = %d", r.count("status --all --json"))
	}

	// A tick while active runs a cycle.
	waitRuns := func(want int) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for r.count("status --all --json") < want {
			select {
			case <-deadline:
				t.Fatalf("status runs = %d, want %d", r.count("status --all --json"), want)
			case <-time.After(time.Millisecond):
			}
		}
	}
	// The loop drains a tick that arrives while it finishes the first cycle,
	// so keep offering one until a cycle runs (as the re-arm step does below).
	clk.advance(5 * time.Second)
	tickUntil := func(want int) {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for r.count("status --all --json") < want {
			select {
			case clk.tk.ch <- clk.Now():
			default:
			}
			select {
			case <-deadline:
				t.Fatalf("status runs = %d, want %d", r.count("status --all --json"), want)
			case <-time.After(time.Millisecond):
			}
		}
	}
	tickUntil(2)

	// Idle for more than 60 s: a tick runs nothing.
	clk.advance(61 * time.Second)
	clk.tick()
	clk.tick() // accepted only after the loop took the first one
	time.Sleep(20 * time.Millisecond)
	if n := r.count("status --all --json"); n != 2 {
		t.Fatalf("idle tick ran a cycle: %d", n)
	}

	// A reconcile request runs even when idle.
	p.RequestReconcile()
	waitRuns(3)

	// Activity re-arms the timer.
	// (A tick sent before the loop finished the request's cycle is dropped on
	// purpose, so keep ticking until one lands.)
	p.NoteActivity()
	tickUntil(4)
}

// Task 3.1: a cycle already running makes RunOnce skip, and requests that
// arrive meanwhile coalesce into one more cycle.
func TestSkipWhileRunningAndCoalesce(t *testing.T) {
	p, r, _, _ := testPoller(t, "2.2.0")
	entered := make(chan struct{}, 8)
	release := make(chan struct{})
	r.hook = func(ctx context.Context, args []string) (reply, bool) {
		if len(args) > 0 && args[0] == "status" {
			entered <- struct{}{}
			<-release
		}
		return reply{}, false
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); p.RunOnce(context.Background()) }()
	<-entered
	if p.RunOnce(context.Background()) {
		t.Error("overlapping cycle ran")
	}
	for i := 0; i < 5; i++ {
		p.RequestReconcile()
	}
	if len(p.req) != 1 {
		t.Errorf("pending requests = %d, want 1 (coalesced)", len(p.req))
	}
	close(release)
	wg.Wait()
	if r.count("status --all --json") != 1 {
		t.Errorf("status ran %d times", r.count("status --all --json"))
	}
}

// FR-22 / NFR-05: a hung CLI is bounded by the per-call timeout, recorded as
// failed, and the next cycle runs.
func TestHangingCLITimesOut_FR22(t *testing.T) {
	r := fixtureRunner(t, "2.2.0")
	var hang sync.Once
	r.hook = func(ctx context.Context, args []string) (reply, bool) {
		if args[0] != "status" {
			return reply{}, false
		}
		first := false
		hang.Do(func() { first = true })
		if !first {
			return reply{}, false
		}
		<-ctx.Done() // honours the deadline the poller set
		return reply{err: ctx.Err()}, true
	}
	log := newSinkLog()
	p := New(Options{SessionID: "sess-1", Harness: "claude-code", Cwd: "/work/demo", Sink: log.sink, Runner: r,
		Timeout: 30 * time.Millisecond, ListDirs: func(string) ([]string, error) { return nil, nil }})
	start := time.Now()
	p.RunOnce(context.Background())
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("cycle took %v", d)
	}
	if s := p.Status(); s.State != StateUnavailable || s.Reason != ReasonTimeout {
		t.Fatalf("status = %+v", s)
	}
	p.RunOnce(context.Background())
	if s := p.Status(); s.State != StateAvailable {
		t.Errorf("next cycle did not recover: %+v", s)
	}
}

// Stop cancels a CLI run in flight, returns, records nothing, and is idempotent.
func TestStopCancelsInFlight(t *testing.T) {
	r := fixtureRunner(t, "2.2.0")
	entered := make(chan struct{})
	r.hook = func(ctx context.Context, args []string) (reply, bool) {
		if args[0] == "status" {
			close(entered)
			<-ctx.Done()
			return reply{err: ctx.Err()}, true
		}
		return reply{}, false
	}
	log := newSinkLog()
	p := New(Options{SessionID: "sess-1", Harness: "claude-code", Cwd: "/work/demo", Sink: log.sink, Runner: r,
		Timeout: time.Minute, ListDirs: func(string) ([]string, error) { return nil, nil }})
	p.Stop() // before Start: no-op
	p.Start()
	<-entered
	done := make(chan struct{})
	go func() { p.Stop(); p.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not return")
	}
	for _, e := range log.all() {
		if e.ChangeID != "" || body(t, e).OpenSpec.State != StateAvailable {
			t.Errorf("unexpected event after stop: %s", e.Payload)
		}
	}
	// Restart works.
	r.mu.Lock()
	r.hook = nil
	r.mu.Unlock()
	p.Start()
	log.waitFor(t, 4)
	p.Stop()
}

// A faulty Sink cannot crash the poller, and a Sink may call back in.
func TestSinkPanicAndReentry(t *testing.T) {
	r := fixtureRunner(t, "2.2.0")
	var p *Poller
	calls := 0
	p = New(Options{SessionID: "sess-1", Harness: "claude-code", Cwd: "/work/demo", Runner: r,
		ListDirs: func(string) ([]string, error) { return nil, nil },
		Sink: func(e event.Event) bool {
			calls++
			_ = p.Status() // would deadlock if the sink ran under the poller's lock
			p.NoteActivity()
			p.RequestReconcile()
			if calls == 2 {
				panic("sink bug")
			}
			return true
		}})
	p.RunOnce(context.Background())
	if calls != 4 {
		t.Errorf("sink calls = %d, want 4 (a panic must not stop delivery)", calls)
	}
}

// A panic inside the runner becomes an unavailable status, not a crash.
func TestRunnerPanicContained(t *testing.T) {
	r := fixtureRunner(t, "2.2.0")
	r.hook = func(context.Context, []string) (reply, bool) { panic("runner bug") }
	log := newSinkLog()
	p := New(Options{SessionID: "sess-1", Harness: "claude-code", Cwd: "/work/demo", Sink: log.sink, Runner: r})
	p.RunOnce(context.Background())
	if s := p.Status(); s.State != StateUnavailable || s.Reason != ReasonInternal {
		t.Errorf("status = %+v", s)
	}
	if p.running.Load() {
		t.Error("running flag stuck after panic")
	}
}

// With the real clock and ticker, a short interval polls and Stop is clean
// (checked under -race).
func TestRealClockLoop(t *testing.T) {
	r := fixtureRunner(t, "2.2.0")
	log := newSinkLog()
	p := New(Options{SessionID: "sess-1", Harness: "claude-code", Cwd: "/work/demo", Sink: log.sink, Runner: r,
		PollInterval: 5 * time.Millisecond, ListDirs: func(string) ([]string, error) { return nil, nil }})
	p.Start()
	deadline := time.After(5 * time.Second)
	for r.count("status --all --json") < 3 {
		select {
		case <-deadline:
			t.Fatal("poller did not poll")
		case <-time.After(2 * time.Millisecond):
		}
	}
	p.Stop()
	if n := len(log.all()); n != 4 {
		t.Errorf("events = %d, want 4 (diff suppresses repeats)", n)
	}
}

func TestOptionsDefaults(t *testing.T) {
	p := New(Options{Sink: func(event.Event) bool { return true }})
	if p.o.PollInterval != 5*time.Second || p.o.ActiveWindow != 60*time.Second || p.o.Timeout != 3*time.Second {
		t.Errorf("defaults = %v %v %v", p.o.PollInterval, p.o.ActiveWindow, p.o.Timeout)
	}
	defer func() {
		if recover() == nil {
			t.Error("New without a Sink did not panic")
		}
	}()
	New(Options{})
}

// The detector's reconcile request reaches the poller through Trigger and
// runs a cycle at once, even when the session is idle.
func TestTriggerRunsCycleWhenIdle(t *testing.T) {
	p, r, log, clk := testPoller(t, "2.2.0")
	p.Start()
	defer p.Stop()
	log.waitFor(t, 4)
	clk.advance(10 * time.Minute) // idle
	r.set("list --json", reply{out: []byte(strings.Replace(string(fixture(t, "2.2.0", "list.json")), `"completedTasks": 3`, `"completedTasks": 5`, 1))})
	p.Trigger([]string{"add-auth"})
	log.waitFor(t, 5)
	evs := log.all()
	if last := evs[len(evs)-1]; last.ChangeID != "add-auth" || *body(t, last).CompletedTasks != 5 {
		t.Errorf("last event = %s %s", last.ChangeID, last.Payload)
	}
}

// FR-22, delta spec "Reconcile request from stage detection" › Signal while
// idle: the CLI runs once. A request runs one cycle whatever the idle state,
// but it is not session activity: counting it as activity would make the
// timer poll the idle session for another 60 s.
func TestTriggerWhileIdleRunsOnce_FR22(t *testing.T) {
	p, r, log, clk := testPoller(t, "2.2.0")
	p.Start()
	defer p.Stop()
	log.waitFor(t, 4)
	clk.advance(10 * time.Minute) // idle
	r.set("list --json", reply{out: []byte(strings.Replace(string(fixture(t, "2.2.0", "list.json")), `"completedTasks": 3`, `"completedTasks": 5`, 1))})
	p.Trigger([]string{"add-auth"})
	log.waitFor(t, 5) // the changed count, sent once both commands ran
	if s, l := r.count("status --all --json"), r.count("list --json"); s != 2 || l != 2 {
		t.Fatalf("after the request: %d status and %d list runs, want 2 and 2 (one cycle)", s, l)
	}
	// The clock has not moved since the request, so a request counted as
	// activity would make these ticks run cycles. Each tick blocks until the
	// loop took the one before it.
	for range 3 {
		clk.tick()
	}
	for end := time.Now().Add(200 * time.Millisecond); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if n := r.count("status --all --json"); n != 2 {
			t.Fatalf("a tick after the request ran a cycle in an idle session: %d status runs, want 2", n)
		}
	}
	if n := r.count("--version"); n != 1 {
		t.Errorf("--version ran %d times, want once per session (ADR-047)", n)
	}
}

// A finished archive listing must be released before its result is handed
// over: the next cycle, started right after, may not find it still running,
// or that cycle skips counting a vanished change (CI flake of
// TestVanishedWithoutFolderIsForgotten).
func TestArchiveListingReleasedBeforeResult(t *testing.T) {
	p, _, _, _ := testPoller(t, "2.2.0")
	for i := 0; i < 5000; i++ {
		if _, ok := p.listArchive(context.Background(), "/work/demo", false); !ok {
			t.Fatalf("cycle %d: listing still marked running after its result", i)
		}
	}
}
