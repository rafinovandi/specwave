package openspec

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// fixturesRoot is testdata/openspec: one directory per recorded OpenSpec CLI
// version, each with a cli/ folder of real command output.
var fixturesRoot = filepath.Join("..", "..", "..", "testdata", "openspec")

// versions returns the recorded CLI versions. FR-26 requires at least 1.17.x
// and 2.2.x; the policy table adds 2.3.x (ADR-082).
func versions(t *testing.T) []string {
	t.Helper()
	ents, err := os.ReadDir(fixturesRoot)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		// Other directories under testdata/openspec (skills layouts,
		// stage-detection runs) are not recorded CLI versions.
		if _, err := os.Stat(filepath.Join(fixturesRoot, e.Name(), "cli")); e.IsDir() && err == nil {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	have := map[string]bool{}
	for _, v := range out {
		have[v] = true
	}
	var has17, has22, has23 bool
	for _, v := range out {
		has17 = has17 || strings.HasPrefix(v, "1.17.")
		has22 = has22 || strings.HasPrefix(v, "2.2.")
		has23 = has23 || strings.HasPrefix(v, "2.3.")
	}
	if !has17 || !has22 || !has23 {
		t.Fatalf("fixtures %v must include 1.17.x, 2.2.x and 2.3.x (FR-26)", out)
	}
	return out
}

func fixture(t *testing.T, version, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixturesRoot, version, "cli", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// reply is one canned CLI answer.
type reply struct {
	out []byte
	err error
}

// fakeRunner answers by the joined argument list and records every call.
type fakeRunner struct {
	mu      sync.Mutex
	replies map[string]reply
	calls   [][]string
	dirs    []string
	hook    func(ctx context.Context, args []string) (reply, bool) // runs first when set
}

func (f *fakeRunner) set(args string, r reply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.replies == nil {
		f.replies = map[string]reply{}
	}
	f.replies[args] = r
}

func (f *fakeRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), args...))
	f.dirs = append(f.dirs, dir)
	hook := f.hook
	r, ok := f.replies[strings.Join(args, " ")]
	f.mu.Unlock()
	if hook != nil {
		if hr, handled := hook(ctx, args); handled {
			return hr.out, hr.err
		}
	}
	if !ok {
		return nil, &ExitError{Code: 127}
	}
	return r.out, r.err
}

func (f *fakeRunner) count(args string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.Join(c, " ") == args {
			n++
		}
	}
	return n
}

func (f *fakeRunner) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// fixtureRunner answers like the recorded CLI of one version.
func fixtureRunner(t *testing.T, version string) *fakeRunner {
	t.Helper()
	f := &fakeRunner{}
	f.set("--version", reply{out: fixture(t, version, "version.txt")})
	f.set("status --all --json", reply{out: fixture(t, version, "status-all.json")})
	f.set("list --json", reply{out: fixture(t, version, "list.json")})
	return f
}

// sinkLog collects emitted events.
type sinkLog struct {
	mu     sync.Mutex
	events []event.Event
	notify chan struct{}
}

func newSinkLog() *sinkLog { return &sinkLog{notify: make(chan struct{}, 1024)} }

func (s *sinkLog) sink(e event.Event) bool {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
	return true
}

func (s *sinkLog) all() []event.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]event.Event(nil), s.events...)
}

// take returns the events collected so far and forgets them.
func (s *sinkLog) take() []event.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.events
	s.events = nil
	return out
}

// waitFor blocks until at least n events are collected.
func (s *sinkLog) waitFor(t *testing.T, n int) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		if len(s.all()) >= n {
			return
		}
		select {
		case <-s.notify:
		case <-deadline:
			t.Fatalf("timed out waiting for %d events, have %d", n, len(s.all()))
		}
	}
}

// syncEvents returns the per-change change.sync events by change id.
func syncEvents(evs []event.Event) map[string][]event.Event {
	out := map[string][]event.Event{}
	for _, e := range evs {
		if e.Kind == event.KindChangeSync && e.ChangeID != "" {
			out[e.ChangeID] = append(out[e.ChangeID], e)
		}
	}
	return out
}

// statusEvents returns the session-level change.sync events (no change id).
func statusEvents(evs []event.Event) []event.Event {
	var out []event.Event
	for _, e := range evs {
		if e.Kind == event.KindChangeSync && e.ChangeID == "" {
			out = append(out, e)
		}
	}
	return out
}

// fakeClock is a manual clock. Ticks are delivered by tick().
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
	tk  *fakeTicker
}

type fakeTicker struct{ ch chan time.Time }

func (t *fakeTicker) C() <-chan time.Time { return t.ch }
func (t *fakeTicker) Stop()               {}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC), tk: &fakeTicker{ch: make(chan time.Time, 1)}}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}
func (c *fakeClock) NewTicker(time.Duration) Ticker { return c.tk }
func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// tick delivers one timer tick. It blocks until the poller took it, so a test
// can follow it with a check that does not race the loop.
func (c *fakeClock) tick() { c.tk.ch <- c.Now() }

// testPoller builds a Poller with a fixture runner and a collecting sink.
func testPoller(t *testing.T, version string) (*Poller, *fakeRunner, *sinkLog, *fakeClock) {
	t.Helper()
	r := fixtureRunner(t, version)
	log := newSinkLog()
	clk := newFakeClock()
	p := New(Options{
		SessionID: "sess-1",
		Harness:   "claude-code",
		Cwd:       "/work/demo",
		Sink:      log.sink,
		Runner:    r,
		Clock:     clk,
		ListDirs:  func(string) ([]string, error) { return nil, nil },
	})
	return p, r, log, clk
}
