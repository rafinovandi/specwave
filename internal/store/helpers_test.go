package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

var baseTS = time.Date(2026, 11, 28, 3, 14, 15, 0, time.UTC)

// idGen returns a deterministic, strictly increasing id generator.
func idGen() *event.Generator {
	return event.NewGenerator(func() time.Time { return baseTS }, bytes.NewReader(make([]byte, 1<<16)))
}

// mkEvent builds a valid event for session sid.
func mkEvent(t testing.TB, g *event.Generator, sid string, i int) event.Event {
	t.Helper()
	e := event.Event{
		V:              event.SchemaVersion,
		ID:             g.New(),
		TS:             baseTS.Add(time.Duration(i) * time.Millisecond),
		Harness:        "claude-code",
		HarnessVersion: "2.1.332",
		SessionID:      sid,
		Agent:          event.Agent{ID: event.MainAgentID},
		Kind:           event.KindNote,
		Payload:        json.RawMessage(`{"n":` + itoa(i) + `}`),
	}
	if err := e.Validate(); err != nil {
		t.Fatalf("test event invalid: %v", err)
	}
	return e
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// fakeClock records AfterFunc calls and fires them on demand.
type fakeClock struct {
	mu     sync.Mutex
	timers []*fakeTimer
}

type fakeTimer struct {
	c       *fakeClock
	d       time.Duration
	f       func()
	stopped bool
	fired   bool
}

func (t *fakeTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	wasActive := !t.stopped && !t.fired
	t.stopped = true
	return wasActive
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) stopper {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{c: c, d: d, f: f}
	c.timers = append(c.timers, t)
	return t
}

// fireAll runs every armed timer.
func (c *fakeClock) fireAll() int {
	c.mu.Lock()
	var due []*fakeTimer
	for _, t := range c.timers {
		if !t.stopped && !t.fired {
			t.fired = true
			due = append(due, t)
		}
	}
	c.mu.Unlock()
	for _, t := range due {
		t.f()
	}
	return len(due)
}

func (c *fakeClock) firedCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if t.fired {
			n++
		}
	}
	return n
}

func (c *fakeClock) armed() []*fakeTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*fakeTimer
	for _, t := range c.timers {
		if !t.stopped && !t.fired {
			out = append(out, t)
		}
	}
	return out
}

// syncCounter counts fsync calls and signals each one.
type syncCounter struct {
	mu sync.Mutex
	n  int
	ch chan struct{}
}

func newSyncCounter() *syncCounter { return &syncCounter{ch: make(chan struct{}, 1024)} }

func (c *syncCounter) sync(f *os.File) error {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	c.ch <- struct{}{}
	return f.Sync()
}

func (c *syncCounter) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// wait blocks until one more sync happened or the timeout passes.
func (c *syncCounter) wait(t *testing.T, timeout time.Duration) bool {
	t.Helper()
	select {
	case <-c.ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

// testLogger returns a logger writing into buf.
func testLogger(buf *syncBuffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, nil))
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// openStore opens a store in a fresh temp dir with a fake clock unless
// opts already sets one. It closes the store at cleanup.
func openStore(t *testing.T, opts Options) (*Store, *fakeClock) {
	t.Helper()
	if opts.Dir == "" {
		opts.Dir = filepath.Join(t.TempDir(), "store")
	}
	clk := &fakeClock{}
	if opts.afterFunc == nil {
		opts.afterFunc = clk.AfterFunc
	}
	if opts.floor == nil {
		opts.floor = func(string) error { return nil }
	}
	st, err := Open(opts)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, clk
}

func mustOpenSession(t *testing.T, st *Store, id string) (*Session, Recovery) {
	t.Helper()
	sess, rec, err := st.OpenSession(id)
	if err != nil {
		t.Fatalf("OpenSession(%q): %v", id, err)
	}
	return sess, rec
}

func mustAppend(t *testing.T, sess *Session, evs ...event.Event) {
	t.Helper()
	for _, e := range evs {
		if err := sess.Append(e); err != nil {
			t.Fatalf("Append(%s): %v", e.ID, err)
		}
	}
}

// readLines returns the lines of path, without newlines.
func readLines(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	if err := sc.Err(); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	return out
}

func ids(evs []event.Event) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.ID
	}
	return out
}

func logPath(st *Store, id string) string { return filepath.Join(st.SessionsDir(), id, logName) }
