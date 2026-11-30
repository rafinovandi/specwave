package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/enrich/openspec"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
)

const reconWireDir = "/work/demo"

// fixtureRunner answers the three fixed OpenSpec commands from the recorded
// 2.2.0 output (no global openspec is needed) and records every call.
type fixtureRunner struct {
	mu       sync.Mutex
	calls    []string // "<dir> <args>"
	dirs     map[string]bool
	block    chan struct{} // when non-nil every call waits for it or the context
	files    map[string][]byte
	list     []byte       // overrides list.json when set
	inflight atomic.Int32 // calls that have not returned yet
}

func newFixtureRunner(t *testing.T) *fixtureRunner {
	t.Helper()
	r := &fixtureRunner{dirs: map[string]bool{}, files: map[string][]byte{}}
	for _, n := range []string{"version.txt", "status-all.json", "list.json"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "openspec", "2.2.0", "cli", n))
		if err != nil {
			t.Fatal(err)
		}
		r.files[n] = b
	}
	return r
}

func (r *fixtureRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	r.inflight.Add(1)
	defer r.inflight.Add(-1)
	r.mu.Lock()
	r.calls = append(r.calls, dir+" "+strings.Join(args, " "))
	r.dirs[dir] = true
	block, list := r.block, r.list
	r.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	switch strings.Join(args, " ") {
	case "--version":
		return r.files["version.txt"], nil
	case "status --all --json":
		return r.files["status-all.json"], nil
	case "list --json":
		if list != nil {
			return list, nil
		}
		return r.files["list.json"], nil
	}
	return nil, &openspec.ExitError{Code: 2}
}

func (r *fixtureRunner) count(args string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.calls {
		if strings.HasSuffix(c, " "+args) {
			n++
		}
	}
	return n
}

func (r *fixtureRunner) ranIn() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for d := range r.dirs {
		out = append(out, d)
	}
	return out
}

func reconIngest(t *testing.T, r *fixtureRunner, withStage bool) *ingestT {
	t.Helper()
	return newIngestT(t, func(o *IngestOptions) {
		o.OpenSpec = &OpenSpecOptions{
			ProjectDirs:  []string{reconWireDir},
			PollInterval: time.Hour, // only the first cycle and requests run
			Runner:       r,
			ListDirs:     func(string) ([]string, error) { return nil, nil },
		}
		if withStage {
			o.Stage = hermeticStage(t)
		}
	})
}

func waitReconState(t *testing.T, it *ingestT, what string, ok func(project.State) bool) project.State {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		st, live := it.in.Pipeline().State(ctx, stageWireSession)
		cancel()
		if live && ok(st) {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; live=%v state=%+v", what, live, st.OpenSpec)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// add-openspec-reconciler wiring: a session.start hook starts the session's
// poller; the CLI's answer reaches the projection through the pipeline as
// change.sync events, and the hook answer stays {} (NFR-05).
func TestReconcilerWiredIntoIngest_FR22(t *testing.T) {
	r := newFixtureRunner(t)
	it := reconIngest(t, r, false)
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-start.json", func(m map[string]any) {
		m["cwd"] = reconWireDir
	}), nil), "{}")
	st := waitReconState(t, it, "three changes synced", func(s project.State) bool {
		return len(s.Changes) == 3 && s.OpenSpec.State == openspec.StateAvailable
	})
	if st.OpenSpec.Version != "2.2.0" {
		t.Errorf("version %q, want the CLI version 2.2.0", st.OpenSpec.Version)
	}
	if c := st.Changes["add-auth"]; c == nil || c.CompletedTasks != 3 || c.TotalTasks != 8 {
		t.Errorf("add-auth = %+v, want 3 of 8 tasks from the CLI", c)
	}
	if dirs := r.ranIn(); len(dirs) != 1 || dirs[0] != reconWireDir {
		t.Errorf("CLI ran in %v, want only %s", dirs, reconWireDir)
	}
	kinds := map[event.Kind]int{}
	for _, e := range it.logs(t)[stageWireSession] {
		kinds[e.Kind]++
	}
	if kinds[event.KindChangeSync] != 4 { // three changes and the session status
		t.Errorf("%d change.sync events in the log, want 4", kinds[event.KindChangeSync])
	}
}

// A cwd from a hook payload (which needs no token) never chooses where the CLI
// runs: the CLI reads files in its working directory (a bunfig.toml preload),
// so it runs only in the served project, whatever the cwd names, including a
// directory inside the user's home that anyone may write to.
func TestReconcilerIgnoresUntrustedCwd_SEC(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for name, cwd := range map[string]string{
		"outside everything":      "/etc",
		"inside home":             filepath.Join(home, "Public", "Drop Box"),
		"home itself":             home,
		"inside the project":      reconWireDir + "/sub",
		"project prefix sibling":  reconWireDir + "-other",
		"project with dot dot":    reconWireDir + "/../elsewhere",
		"relative":                "relative/dir",
		"unclean project spelled": reconWireDir + "/",
	} {
		t.Run(name, func(t *testing.T) {
			r := newFixtureRunner(t)
			it := reconIngest(t, r, false)
			assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-start.json", func(m map[string]any) {
				m["cwd"] = cwd
			}), nil), "{}")
			waitReconState(t, it, "synced", func(s project.State) bool { return len(s.Changes) == 3 })
			if dirs := r.ranIn(); len(dirs) != 1 || dirs[0] != reconWireDir {
				t.Errorf("CLI ran in %v, want only the project %s", dirs, reconWireDir)
			}
		})
	}
}

// With no project directory there is nowhere safe to run the CLI: no poller.
func TestReconcilerNoProjectNoPoller_SEC(t *testing.T) {
	r := newFixtureRunner(t)
	it := newIngestT(t, func(o *IngestOptions) {
		o.OpenSpec = &OpenSpecOptions{PollInterval: time.Hour, Runner: r,
			ListDirs: func(string) ([]string, error) { return nil, nil }}
	})
	home, _ := os.UserHomeDir()
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-start.json", func(m map[string]any) {
		m["cwd"] = home
	}), nil), "{}")
	waitObserved(t, it, inSession(t, "user-prompt-submit.json", nil), nil)
	if n := r.count("--version"); n != 0 {
		t.Errorf("the CLI ran %d times with no project directory", n)
	}
}

// New pollers start at a bounded rate: each session id in a hook that needs
// no token starts one, and each spawns the CLI. Sessions past the burst get a
// poller on a later event once the bucket has refilled.
func TestReconcilerRateLimitsNewPollers_SEC(t *testing.T) {
	r := newFixtureRunner(t)
	it := newIngestT(t, func(o *IngestOptions) {
		o.OpenSpec = &OpenSpecOptions{ProjectDirs: []string{reconWireDir}, PollInterval: time.Hour,
			Runner: r, ListDirs: func(string) ([]string, error) { return nil, nil },
			StartBurst: 2, StartEvery: time.Minute}
	})
	post := func(sid string) {
		it.post("/v1/hooks/claude-code", recorded(t, "session-start.json", func(m map[string]any) {
			m["session_id"] = sid
			m["cwd"] = reconWireDir
		}), nil)
	}
	waitTicks := func(n uint64) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			it.in.recon.mu.Lock()
			seen := it.in.recon.tick
			it.in.recon.mu.Unlock()
			if seen >= n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("only %d of %d events observed", seen, n)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	live := func() int {
		it.in.recon.mu.Lock()
		defer it.in.recon.mu.Unlock()
		return len(it.in.recon.pollers)
	}
	for _, sid := range []string{"s-1", "s-2", "s-3", "s-4", "s-5"} {
		post(sid)
	}
	waitTicks(5)
	if n := live(); n != 2 {
		t.Fatalf("%d pollers started in a burst of 5 sessions, want the burst limit 2", n)
	}
	// The limited sessions started nothing, so the CLI ran for two only.
	time.Sleep(100 * time.Millisecond)
	if n := r.count("--version"); n != 2 {
		t.Errorf("%d CLI version runs, want 2", n)
	}

	// A minute later one token is back: the next event of a limited session
	// starts its poller.
	it.in.recon.mu.Lock()
	later := time.Now().Add(time.Minute)
	it.in.recon.now = func() time.Time { return later }
	it.in.recon.mu.Unlock()
	// The five start hooks run on separate per-session goroutines in no fixed
	// order, so pick a session that was refused rather than assuming one.
	refused := ""
	it.in.recon.mu.Lock()
	for _, sid := range []string{"s-1", "s-2", "s-3", "s-4", "s-5"} {
		if it.in.recon.pollers[sid] == nil {
			refused = sid
			break
		}
	}
	it.in.recon.mu.Unlock()
	if refused == "" {
		t.Fatal("every session has a poller, want the burst limit to refuse some")
	}
	post(refused)
	waitTicks(6)
	if n := live(); n != 3 {
		t.Errorf("%d pollers after the refill, want 3", n)
	}
}

// The reconciler's Sink reports a dropped event, so the poller can send it
// again; with no pipeline, or a closed one, it is dropped.
func TestReconcilerSinkReportsDrops_FR22(t *testing.T) {
	r := newFixtureRunner(t)
	it := reconIngest(t, r, false)
	e := event.Event{V: event.SchemaVersion, ID: event.NewID(), TS: time.Now().UTC().Truncate(time.Millisecond),
		Harness: "claude-code", SessionID: stageWireSession, Agent: event.Agent{ID: event.MainAgentID},
		Kind: event.KindNote, Payload: json.RawMessage(`{"type":"x"}`)}
	if !it.in.recon.sink(e) {
		t.Error("an open pipeline refused an event")
	}
	it.close(t)
	e.ID = event.NewID()
	if it.in.recon.sink(e) {
		t.Error("a closed pipeline reported the event accepted")
	}
	var bare reconciler
	if bare.sink(e) {
		t.Error("a reconciler with no pipeline reported the event accepted")
	}
}

// Shutdown waits for the pollers no longer than the caller's context allows,
// even when a poller is stuck outside the CLI's own timeout.
func TestReconcilerCloseBoundedByContext(t *testing.T) {
	stuck := make(chan struct{})
	entered := make(chan struct{}, 8)
	run := runnerFunc(func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		entered <- struct{}{}
		<-stuck // ignores ctx: a runner that cannot be interrupted
		return nil, errors.New("released")
	})
	t.Cleanup(func() { close(stuck) })
	r := newReconciler(OpenSpecOptions{ProjectDirs: []string{reconWireDir}, Runner: run, PollInterval: time.Hour},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, sid := range []string{"s-1", "s-2", "s-3"} {
		r.touch(event.Event{SessionID: sid, Harness: "claude-code", Kind: event.KindNote}, "")
	}
	for range 3 {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("a poller never ran the CLI")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() { r.close(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("close ignored its context while pollers were stuck")
	}
}

type runnerFunc func(ctx context.Context, dir string, args ...string) ([]byte, error)

func (f runnerFunc) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return f(ctx, dir, args...)
}

// A session with no session.start in this run (the server restarted
// mid-session) starts its poller on its first event, in the project.
func TestReconcilerStartsOnFirstEvent(t *testing.T) {
	r := newFixtureRunner(t)
	it := reconIngest(t, r, false)
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "user-prompt-submit.json", nil), nil), "{}")
	waitReconState(t, it, "synced", func(s project.State) bool { return len(s.Changes) == 3 })
}

// The stage detector's reconcile request reaches the session's poller: an
// `openspec` Bash command runs another cycle at once, and a changed CLI view
// becomes one more change.sync (diff before emit).
func TestStageRequestTriggersCycle_FR22(t *testing.T) {
	r := newFixtureRunner(t)
	it := reconIngest(t, r, true)
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-start.json", func(m map[string]any) {
		m["cwd"] = reconWireDir
	}), nil), "{}")
	waitReconState(t, it, "first sync", func(s project.State) bool { return len(s.Changes) == 3 })
	if n := r.count("list --json"); n != 1 {
		t.Fatalf("%d list calls before the request, want 1", n)
	}
	r.mu.Lock()
	r.list = []byte(strings.Replace(string(r.files["list.json"]), `"completedTasks": 3`, `"completedTasks": 4`, 1))
	r.mu.Unlock()
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "pre-tool-use-bash-subagent.json", func(m map[string]any) {
		m["tool_use_id"] = "toolu_v"
		m["tool_input"] = map[string]any{"command": "openspec validate add-auth --strict"}
	}), nil), "{}")
	st := waitReconState(t, it, "task count from the second cycle", func(s project.State) bool {
		c := s.Changes["add-auth"]
		return c != nil && c.CompletedTasks == 4
	})
	if n := r.count("list --json"); n != 2 {
		t.Errorf("%d list calls, want 2 (one cycle per request)", n)
	}
	if st.OpenSpec.State != openspec.StateAvailable {
		t.Errorf("status %+v", st.OpenSpec)
	}
}

// session.end stops the poller; Close stops a CLI run in flight and does not
// hang on one that never answers (NFR-05).
func TestReconcilerStopsAndClosesCleanly(t *testing.T) {
	r := newFixtureRunner(t)
	r.block = make(chan struct{}) // never released: only the context ends a call
	it := reconIngest(t, r, false)
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-start.json", func(m map[string]any) {
		m["cwd"] = reconWireDir
	}), nil), "{}")
	deadline := time.Now().Add(5 * time.Second)
	for r.count("--version") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the poller never ran")
		}
		time.Sleep(5 * time.Millisecond)
	}
	done := make(chan struct{})
	go func() { it.close(t); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Close hung on a CLI run in flight")
	}
	// Close returned because the run was cancelled, not because it left the
	// poller running: the hung call has returned (design: Ingest.Close stops
	// every poller, killing its CLI run, before the pipeline closes).
	if n := r.inflight.Load(); n != 0 {
		t.Errorf("NFR-05: %d CLI runs still in flight after Close", n)
	}
}

func TestReconcilerSessionEndStopsPoller(t *testing.T) {
	r := newFixtureRunner(t)
	it := reconIngest(t, r, false)
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-start.json", func(m map[string]any) {
		m["cwd"] = reconWireDir
	}), nil), "{}")
	waitReconState(t, it, "synced", func(s project.State) bool { return len(s.Changes) == 3 })
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-end.json", nil), nil), "{}")
	deadline := time.Now().Add(5 * time.Second)
	for {
		it.in.recon.mu.Lock()
		n := len(it.in.recon.pollers)
		it.in.recon.mu.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d pollers still live after session.end", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitPollers waits for the number of live pollers to reach want.
func waitPollers(t *testing.T, it *ingestT, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		it.in.recon.mu.Lock()
		n := len(it.in.recon.pollers)
		it.in.recon.mu.Unlock()
		if n == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d pollers live, want %d", n, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (it *ingestT) livePollers() int {
	it.in.recon.mu.Lock()
	defer it.in.recon.mu.Unlock()
	return len(it.in.recon.pollers)
}

// ARCHITECTURE §7.1: one poller per live session, and session.end stops it.
// Whatever the session logs afterwards (the context meter's trailing
// usage.tokens, a late Stop hook) must not bring it back; only a new
// session.start does.
func TestReconcilerEndedSessionStaysStopped_FR22(t *testing.T) {
	r := newFixtureRunner(t)
	it := reconIngest(t, r, false)
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-start.json", func(m map[string]any) {
		m["cwd"] = reconWireDir
	}), nil), "{}")
	waitReconState(t, it, "synced", func(s project.State) bool { return len(s.Changes) == 3 })
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-end.json", nil), nil), "{}")
	waitPollers(t, it, 0)
	runs := r.count("status --all --json")
	versions := r.count("--version")

	// Each later event is logged (the cursor moves) before the checks, so
	// the enricher has seen it.
	cursor := func() string {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		st, _ := it.in.Pipeline().State(ctx, stageWireSession)
		return st.Cursor
	}
	logged := func(what string, send func()) {
		t.Helper()
		before := cursor()
		send()
		deadline := time.Now().Add(5 * time.Second)
		for cursor() == before {
			if time.Now().After(deadline) {
				t.Fatalf("%s never reached the log", what)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	logged("usage.tokens", func() {
		it.in.Pipeline().Submit(event.Event{
			Harness: "claude-code", SessionID: stageWireSession, TS: time.Now(),
			Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindUsageTokens,
			Payload: json.RawMessage(`{"unavailable":true,"reason":"missing"}`),
		})
	})
	logged("Stop hook", func() {
		assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "stop.json", nil), nil), "{}")
	})
	if n := it.livePollers(); n != 0 {
		t.Fatalf("%d pollers live after session.end and later events, want 0", n)
	}
	time.Sleep(50 * time.Millisecond) // a revived poller would have started its cycle by now
	if got := r.count("status --all --json"); got != runs {
		t.Errorf("status ran %d times after session.end, want no more than the %d before", got, runs)
	}
	if got := r.count("--version"); got != versions {
		t.Errorf("--version ran %d times after session.end, want the %d before", got, versions)
	}

	// A new session.start of the same id starts it again.
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-start.json", func(m map[string]any) {
		m["cwd"] = reconWireDir
	}), nil), "{}")
	waitPollers(t, it, 1)
	deadline := time.Now().Add(5 * time.Second)
	for r.count("status --all --json") <= runs {
		if time.Now().After(deadline) {
			t.Fatal("a new session.start did not run a cycle")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The context meter's output is not activity (the transcript tailer follows
// the same rule): a usage.tokens event alone starts no poller.
func TestReconcilerUsageTokensIsNotActivity_FR22(t *testing.T) {
	r := newFixtureRunner(t)
	it := reconIngest(t, r, false)
	it.in.Pipeline().Submit(event.Event{
		Harness: "claude-code", SessionID: stageWireSession, TS: time.Now(),
		Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindUsageTokens,
		Payload: json.RawMessage(`{"unavailable":true,"reason":"missing"}`),
	})
	waitReconState(t, it, "logged", func(s project.State) bool { return s.Cursor != "" })
	if n := it.livePollers(); n != 0 {
		t.Fatalf("a lone usage.tokens started %d pollers", n)
	}
}

// The poller's note about an invalid change name is its own output, so it
// is not activity either: it would extend the 60 s window of an idle
// session each time a new bad name appears. A note of the same type from
// any other source is ordinary activity.
func TestReconcilerPollerNoteIsNotActivity_FR22(t *testing.T) {
	r := newFixtureRunner(t)
	it := reconIngest(t, r, false)
	note := func(sid, payload string) {
		it.in.Pipeline().Submit(event.Event{
			Harness: "claude-code", SessionID: sid, TS: time.Now(),
			Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindNote,
			Payload: json.RawMessage(payload),
		})
	}
	note(stageWireSession, `{"type":"invalid_identifier","field":"change_id","source":"openspec","len":3}`)
	waitReconState(t, it, "logged", func(s project.State) bool { return s.Cursor != "" })
	if n := it.livePollers(); n != 0 {
		t.Fatalf("the poller's own note started %d pollers", n)
	}

	// Control: the same type without the openspec source is activity.
	note(stageWireSession, `{"type":"invalid_identifier","field":"agent.id","len":3}`)
	waitPollers(t, it, 1)
}

// At the cap, an event whose own poller start is refused (over the start
// rate) must not stop a live poller to make room.
func TestReconcilerRefusedStartEvictsNothing_SEC(t *testing.T) {
	r := newFixtureRunner(t)
	it := newIngestT(t, func(o *IngestOptions) {
		o.OpenSpec = &OpenSpecOptions{ProjectDirs: []string{reconWireDir}, PollInterval: time.Hour,
			Runner: r, ListDirs: func(string) ([]string, error) { return nil, nil },
			MaxPollers: 2, StartBurst: 2, StartEvery: time.Hour}
	})
	for _, sid := range []string{"s-1", "s-2", "s-3"} {
		it.post("/v1/hooks/claude-code", recorded(t, "session-start.json", func(m map[string]any) {
			m["session_id"] = sid
			m["cwd"] = reconWireDir
		}), nil)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		it.in.recon.mu.Lock()
		seen := it.in.recon.tick
		it.in.recon.mu.Unlock()
		if seen >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d session events reached the reconciler", seen)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Two starts were allowed; the third was refused and must have cost
	// nobody a poller.
	if n := it.livePollers(); n != 2 {
		t.Fatalf("%d pollers live, want 2 (a refused start evicted one)", n)
	}
}

// The reconciler is off unless asked for: no CLI call, no change.sync.
func TestNoReconcilerByDefault(t *testing.T) {
	it := newIngestT(t, nil)
	if it.in.recon != nil {
		t.Fatal("reconciler present without OpenSpecOptions")
	}
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-start.json", nil), nil), "{}")
}

// At the poller cap the least recently active session is stopped, so live
// pollers never exceed MaxPollers.
func TestReconcilerBoundsPollers(t *testing.T) {
	r := newFixtureRunner(t)
	it := newIngestT(t, func(o *IngestOptions) {
		o.OpenSpec = &OpenSpecOptions{ProjectDirs: []string{reconWireDir}, PollInterval: time.Hour,
			Runner: r, ListDirs: func(string) ([]string, error) { return nil, nil }, MaxPollers: 2}
	})
	for _, sid := range []string{"s-1", "s-2", "s-3"} {
		it.post("/v1/hooks/claude-code", recorded(t, "session-start.json", func(m map[string]any) {
			m["session_id"] = sid
			m["cwd"] = reconWireDir
		}), nil)
	}
	// The sessions run on their own goroutines, so which one is least recently
	// active is not fixed; the cap is. Wait until all three have been seen.
	deadline := time.Now().Add(5 * time.Second)
	for {
		it.in.recon.mu.Lock()
		seen := it.in.recon.tick
		it.in.recon.mu.Unlock()
		if seen >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d session events reached the reconciler", seen)
		}
		time.Sleep(5 * time.Millisecond)
	}
	it.in.recon.mu.Lock()
	n := len(it.in.recon.pollers)
	it.in.recon.mu.Unlock()
	if n != 2 {
		t.Fatalf("%d pollers live, want the cap of 2", n)
	}
}

// manualClock is the pollers' clock and ticker, driven by the test.
type manualClock struct {
	mu  sync.Mutex
	now time.Time
	ch  chan time.Time // unbuffered: a send returns once a poller loop took it
}

func newManualClock() *manualClock {
	return &manualClock{now: time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC), ch: make(chan time.Time)}
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) NewTicker(time.Duration) openspec.Ticker { return manualTicker{c.ch} }

func (c *manualClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// tick hands the poller loop n ticks. With n = 2 the second is taken only
// after the loop has finished with the first (its idle check, or the cycle
// it ran), so the caller may count CLI runs right after.
func (c *manualClock) tick(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case c.ch <- c.Now():
		case <-time.After(10 * time.Second):
			t.Fatal("the poller loop took no tick")
		}
	}
}

type manualTicker struct{ ch chan time.Time }

func (t manualTicker) C() <-chan time.Time { return t.ch }
func (manualTicker) Stop()                 {}

// waitObserved posts body and waits until ok holds for the projected state;
// the reconciler is an enricher, which runs before the projector, so it has
// seen the event by then. A nil ok waits for the cursor to move, which
// identifies the posted event only while no poller event is in flight.
func waitObserved(t *testing.T, it *ingestT, body []byte, ok func(project.State) bool) {
	t.Helper()
	if ok == nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		before, _ := it.in.Pipeline().State(ctx, stageWireSession)
		cancel()
		ok = func(s project.State) bool { return s.Cursor != before.Cursor }
	}
	assertHookBody(t, it.post("/v1/hooks/claude-code", body, nil), "{}")
	waitReconState(t, it, "the hook event projected", ok)
}

// FR-22 spec "Manual task edit" and "Idle session", at the wiring level:
// every hook event of the session counts as activity, so a tick polls while
// the last hook is under 60 s old; the poller's own change.sync events do not
// count, so a session whose CLI view changes but which sends no hook goes
// quiet 60 s after its last hook (design: "counting those would keep an idle
// session polling").
func TestReconcilerActivityWindow_FR22(t *testing.T) {
	r := newFixtureRunner(t)
	clk := newManualClock()
	it := newIngestT(t, func(o *IngestOptions) {
		o.OpenSpec = &OpenSpecOptions{ProjectDirs: []string{reconWireDir}, Runner: r, Clock: clk,
			ListDirs: func(string) ([]string, error) { return nil, nil }}
	})
	assertHookBody(t, it.post("/v1/hooks/claude-code", inSession(t, "session-start.json", func(m map[string]any) {
		m["cwd"] = reconWireDir
	}), nil), "{}")
	waitReconState(t, it, "first sync", func(s project.State) bool { return len(s.Changes) == 3 })
	if n := r.count("status --all --json"); n != 1 {
		t.Fatalf("%d status runs after the first cycle, want 1", n)
	}

	// t0+50 s: a hook event is activity.
	clk.advance(50 * time.Second)
	waitObserved(t, it, inSession(t, "user-prompt-submit.json", nil), nil)

	// t0+100 s: 50 s after that hook, a tick polls; the task count changed,
	// so the cycle emits one change.sync, which passes the reconciler.
	clk.advance(50 * time.Second)
	r.mu.Lock()
	r.list = []byte(strings.Replace(string(r.files["list.json"]), `"completedTasks": 3`, `"completedTasks": 4`, 1))
	r.mu.Unlock()
	clk.tick(t, 1)
	waitReconState(t, it, "the tick's cycle (hook events must count as activity)", func(s project.State) bool {
		c := s.Changes["add-auth"]
		return c != nil && c.CompletedTasks == 4
	})
	if n := r.count("status --all --json"); n != 2 {
		t.Fatalf("%d status runs, want 2", n)
	}

	// t0+130 s: 80 s after the last hook, 30 s after the poller's own
	// change.sync. Idle: ticks run nothing.
	clk.advance(30 * time.Second)
	clk.tick(t, 2)
	if n := r.count("status --all --json"); n != 2 {
		t.Fatalf("FR-22: %d status runs in an idle session, want 2 (the poller's own change.sync counted as activity)", n)
	}

	// The next hook event re-arms the timer.
	waitObserved(t, it, inSession(t, "user-prompt-submit.json", nil), nil)
	clk.tick(t, 2)
	if n := r.count("status --all --json"); n < 3 {
		t.Fatalf("%d status runs after a new hook event, want 3", n)
	}
}

// Design (wiring): a session.start naming another spelling of the project
// directory restarts the session's poller there; the same spelling again keeps
// the running poller. The spellings are the only directories the CLI runs in.
func TestReconcilerRestartsOnNewProjectSpelling(t *testing.T) {
	const linked = "/work/demo-link"
	r := newFixtureRunner(t)
	it := newIngestT(t, func(o *IngestOptions) {
		o.OpenSpec = &OpenSpecOptions{
			ProjectDirs:  []string{reconWireDir, linked},
			PollInterval: time.Hour,
			Runner:       r,
			ListDirs:     func(string) ([]string, error) { return nil, nil },
		}
	})
	// Each session.start carries its own permission_mode, so the wait below
	// identifies it even while the poller's events are in flight.
	n := 0
	start := func(cwd string) {
		t.Helper()
		n++
		mode := "mode-" + string(rune('a'+n))
		waitObserved(t, it, inSession(t, "session-start.json", func(m map[string]any) {
			m["cwd"] = cwd
			m["permission_mode"] = mode
		}), func(s project.State) bool { return s.Session.PermissionMode == mode })
	}
	ranIn := func(dir string) bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, c := range r.calls {
			if c == dir+" list --json" {
				return true
			}
		}
		return false
	}
	waitRanIn := func(dir string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !ranIn(dir) {
			if time.Now().After(deadline) {
				t.Fatalf("the CLI never ran in %s; calls %v", dir, r.ranIn())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	poller := func() *openspec.Poller {
		it.in.recon.mu.Lock()
		defer it.in.recon.mu.Unlock()
		if ls := it.in.recon.pollers[stageWireSession]; ls != nil {
			return ls.p
		}
		return nil
	}

	start(reconWireDir)
	waitRanIn(reconWireDir)
	first := poller()

	start(linked)
	waitRanIn(linked)
	second := poller()
	if second == nil || second == first {
		t.Fatal("a session.start with another project spelling did not replace the poller")
	}

	start(linked)
	if poller() != second {
		t.Error("a session.start with the same cwd restarted the poller")
	}
	it.in.recon.mu.Lock()
	live := len(it.in.recon.pollers)
	it.in.recon.mu.Unlock()
	if live != 1 {
		t.Errorf("%d pollers for one session, want 1", live)
	}
}
