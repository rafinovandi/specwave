package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

func TestAppendThreeOrderedLines(t *testing.T) {
	st, _ := openStore(t, Options{})
	sess, rec := mustOpenSession(t, st, "s1")
	if len(rec.Events) != 0 {
		t.Fatalf("new session recovered %d events", len(rec.Events))
	}
	g := idGen()
	evs := []event.Event{mkEvent(t, g, "s1", 0), mkEvent(t, g, "s1", 1), mkEvent(t, g, "s1", 2)}
	mustAppend(t, sess, evs...)

	lines := readLines(t, logPath(st, "s1"))
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3", len(lines))
	}
	for i, line := range lines {
		got, err := event.Decode([]byte(line))
		if err != nil {
			t.Fatalf("line %d: %v", i, err)
		}
		if got.ID != evs[i].ID {
			t.Errorf("line %d id %s, want %s", i, got.ID, evs[i].ID)
		}
		want, _ := json.Marshal(evs[i])
		if line != string(want) {
			t.Errorf("line %d is not the canonical encoding:\n got %s\nwant %s", i, line, want)
		}
	}
}

func TestSeparateSessionsSeparateFiles(t *testing.T) {
	st, _ := openStore(t, Options{})
	s1, _ := mustOpenSession(t, st, "s1")
	s2, _ := mustOpenSession(t, st, "s2")
	g := idGen()
	mustAppend(t, s1, mkEvent(t, g, "s1", 0))
	mustAppend(t, s2, mkEvent(t, g, "s2", 1))
	mustAppend(t, s1, mkEvent(t, g, "s1", 2))

	for id, want := range map[string]int{"s1": 2, "s2": 1} {
		lines := readLines(t, logPath(st, id))
		if len(lines) != want {
			t.Errorf("%s: %d lines, want %d", id, len(lines), want)
		}
		for _, l := range lines {
			if !strings.Contains(l, `"session_id":"`+id+`"`) {
				t.Errorf("%s holds a line of another session: %s", id, l)
			}
		}
	}
}

func TestAppendRejectsWrongEvents(t *testing.T) {
	st, _ := openStore(t, Options{})
	sess, _ := mustOpenSession(t, st, "s1")
	g := idGen()

	other := mkEvent(t, g, "s2", 0)
	noID := mkEvent(t, g, "s1", 1)
	noID.ID = ""
	lower := mkEvent(t, g, "s1", 2)
	lower.ID = strings.ToLower(lower.ID)
	huge := mkEvent(t, g, "s1", 3)
	huge.Payload = json.RawMessage(`"` + strings.Repeat("x", MaxLineBytes) + `"`)
	badPayload := mkEvent(t, g, "s1", 4)
	badPayload.Payload = json.RawMessage(`{`)

	tests := []struct {
		name string
		e    event.Event
		want error
	}{
		{"other session", other, ErrInvalidEvent},
		{"missing id", noID, ErrInvalidEvent},
		{"non-canonical id", lower, ErrInvalidEvent},
		{"over MaxLineBytes", huge, ErrEventTooLarge},
		{"unencodable payload", badPayload, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := sess.Append(tt.e)
			if err == nil {
				t.Fatal("Append succeeded, want error")
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("err %v, want %v", err, tt.want)
			}
		})
	}
	if sess.Degraded() || st.Degraded() {
		t.Error("refused events must not degrade the session")
	}
	if lines := readLines(t, logPath(st, "s1")); len(lines) != 0 {
		t.Errorf("refused events were written: %d lines", len(lines))
	}
}

func TestTimeBasedFlush(t *testing.T) {
	sc := newSyncCounter()
	st, clk := openStore(t, Options{syncFile: sc.sync})
	sess, _ := mustOpenSession(t, st, "s1")
	g := idGen()

	mustAppend(t, sess, mkEvent(t, g, "s1", 0))
	armed := clk.armed()
	if want := flushDelayFor(DefaultFlushInterval, 0); len(armed) != 1 || armed[0].d != want {
		t.Fatalf("after one append: armed timers %v, want one of %v", len(armed), want)
	}
	if sc.count() != 0 {
		t.Fatalf("synced before the timer fired")
	}
	// More appends inside the window reuse the armed timer.
	mustAppend(t, sess, mkEvent(t, g, "s1", 1), mkEvent(t, g, "s1", 2))
	if n := len(clk.armed()); n != 1 {
		t.Fatalf("armed timers %d, want 1", n)
	}
	clk.fireAll()
	if !sc.wait(t, 5*time.Second) {
		t.Fatal("timer fired but no sync happened")
	}
	if got := sc.count(); got != 1 {
		t.Errorf("syncs %d, want 1", got)
	}
	// The next append arms a fresh timer.
	mustAppend(t, sess, mkEvent(t, g, "s1", 3))
	if n := len(clk.armed()); n != 1 {
		t.Fatalf("after sync, armed timers %d, want 1", n)
	}
}

func TestCountBasedFlush(t *testing.T) {
	sc := newSyncCounter()
	st, clk := openStore(t, Options{syncFile: sc.sync})
	sess, _ := mustOpenSession(t, st, "s1")
	g := idGen()

	for i := 0; i < DefaultFlushEvents-1; i++ {
		mustAppend(t, sess, mkEvent(t, g, "s1", i))
	}
	select {
	case <-sc.ch:
		t.Fatal("synced before 256 events were pending")
	case <-time.After(20 * time.Millisecond):
	}
	mustAppend(t, sess, mkEvent(t, g, "s1", DefaultFlushEvents))
	if !sc.wait(t, 5*time.Second) {
		t.Fatal("256 pending events did not trigger a sync")
	}
	if clk.firedCount() != 0 {
		t.Fatal("the timer fired; the count path must not wait for it")
	}
	// The sync cancelled the pending timer.
	deadline := time.Now().Add(5 * time.Second)
	for len(clk.armed()) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if n := len(clk.armed()); n != 0 {
		t.Errorf("armed timers after count sync: %d, want 0", n)
	}
}

func TestFlushOptions(t *testing.T) {
	sc := newSyncCounter()
	st, clk := openStore(t, Options{syncFile: sc.sync, FlushEvents: 2, FlushInterval: 7 * time.Millisecond})
	sess, _ := mustOpenSession(t, st, "s1")
	g := idGen()
	mustAppend(t, sess, mkEvent(t, g, "s1", 0))
	if a := clk.armed(); len(a) != 1 || a[0].d != flushDelayFor(7*time.Millisecond, 0) {
		t.Fatalf("custom interval not used")
	}
	mustAppend(t, sess, mkEvent(t, g, "s1", 1))
	if !sc.wait(t, 5*time.Second) {
		t.Fatal("custom FlushEvents did not trigger a sync")
	}
}

// TestRealClockFlush uses the real timer: one event and nothing after it is
// synced without any further call.
func TestRealClockFlush(t *testing.T) {
	sc := newSyncCounter()
	dir := filepath.Join(t.TempDir(), "store")
	st, err := Open(Options{Dir: dir, syncFile: sc.sync, floor: func(string) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sess, _ := mustOpenSession(t, st, "s1")
	start := time.Now()
	mustAppend(t, sess, mkEvent(t, idGen(), "s1", 0))
	if !sc.wait(t, 5*time.Second) {
		t.Fatal("no sync after one append")
	}
	if d := time.Since(start); d < DefaultFlushInterval/2 {
		t.Errorf("synced after %v, earlier than the batch window", d)
	}
}

func TestFlushAndCloseSyncPending(t *testing.T) {
	sc := newSyncCounter()
	st, _ := openStore(t, Options{syncFile: sc.sync})
	sess, _ := mustOpenSession(t, st, "s1")
	g := idGen()
	if err := sess.Flush(); err != nil {
		t.Fatal(err)
	}
	if sc.count() != 0 {
		t.Fatal("Flush with nothing pending must not fsync")
	}
	mustAppend(t, sess, mkEvent(t, g, "s1", 0))
	if err := sess.Flush(); err != nil {
		t.Fatal(err)
	}
	if sc.count() != 1 {
		t.Fatalf("Flush: syncs %d, want 1", sc.count())
	}
	mustAppend(t, sess, mkEvent(t, g, "s1", 1))
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	if sc.count() != 2 {
		t.Fatalf("Close: syncs %d, want 2", sc.count())
	}
	if err := sess.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
	if err := sess.Append(mkEvent(t, g, "s1", 2)); !errors.Is(err, ErrClosed) {
		t.Errorf("Append after Close: %v, want ErrClosed", err)
	}
	if err := sess.Flush(); !errors.Is(err, ErrClosed) {
		t.Errorf("Flush after Close: %v, want ErrClosed", err)
	}
	if _, err := sess.ReadAfter(""); !errors.Is(err, ErrClosed) {
		t.Errorf("ReadAfter after Close: %v, want ErrClosed", err)
	}
	m, err := readMeta(filepath.Join(st.SessionsDir(), "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if m.Events != 2 {
		t.Errorf("meta events %d after Close, want 2", m.Events)
	}
}

func TestOpenSessionIdentity(t *testing.T) {
	st, _ := openStore(t, Options{})
	sess, _ := mustOpenSession(t, st, "Abc")
	if sess.ID() != "Abc" {
		t.Fatalf("ID %q", sess.ID())
	}
	tests := []struct {
		id   string
		want error
	}{
		{"", ErrInvalidSessionID},
		{"../x", ErrInvalidSessionID},
		{"-flag", ErrInvalidSessionID},
		{"a..b", ErrInvalidSessionID},
		{strings.Repeat("a", event.MaxIdentLen+1), ErrInvalidSessionID},
		{"Abc", ErrSessionOpen},
		{"abc", ErrCaseConflict},
		{"ABC", ErrCaseConflict},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			got, _, err := st.OpenSession(tt.id)
			if !errors.Is(err, tt.want) || got != nil {
				t.Fatalf("OpenSession(%q) = %v, %v; want nil, %v", tt.id, got, err, tt.want)
			}
		})
	}
	// After Close the id can be opened again; a case variant still cannot,
	// because its directory exists.
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.OpenSession("abc"); !errors.Is(err, ErrCaseConflict) {
		t.Fatalf("case variant of an existing directory: %v, want ErrCaseConflict", err)
	}
	again, _ := mustOpenSession(t, st, "Abc")
	_ = again.Close()
	entries, err := filepathGlob(st.SessionsDir())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(entries, []string{"Abc"}) {
		t.Errorf("session dirs %v, want [Abc]", entries)
	}
}

func filepathGlob(dir string) ([]string, error) {
	m, err := filepath.Glob(filepath.Join(dir, "*"))
	for i := range m {
		m[i] = filepath.Base(m[i])
	}
	return m, err
}
