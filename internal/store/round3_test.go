package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// TestFlushWaitsForInFlightBatch: the flusher has taken a batch and is in
// fsync; Flush must not return before that fsync finishes, and must report
// its error.
func TestFlushWaitsForInFlightBatch(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("fsync fails=%v", fail), func(t *testing.T) {
			entered := make(chan struct{}, 4)
			release := make(chan struct{})
			var calls atomic.Int32
			syncf := func(f *os.File) error {
				if calls.Add(1) == 1 {
					entered <- struct{}{}
					<-release
					if fail {
						return syscall.EIO
					}
				}
				return f.Sync()
			}
			st, clk := openStore(t, Options{syncFile: syncf})
			sess, _ := mustOpenSession(t, st, "s1")
			mustAppend(t, sess, mkEvent(t, idGen(), "s1", 0))
			clk.fireAll() // the flusher takes the batch
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("flusher did not start its fsync")
			}
			done := make(chan error, 1)
			go func() { done <- sess.Flush() }()
			select {
			case err := <-done:
				t.Fatalf("Flush returned %v while the batch's fsync was still running", err)
			case <-time.After(50 * time.Millisecond):
			}
			close(release)
			var err error
			select {
			case err = <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("Flush did not return after the fsync finished")
			}
			if fail {
				if !errors.Is(err, ErrDegraded) || !errors.Is(err, syscall.EIO) {
					t.Fatalf("Flush = %v, want ErrDegraded wrapping EIO", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Flush = %v", err)
			}
			if n := calls.Load(); n != 1 {
				t.Errorf("fsyncs %d, want 1 (Flush found nothing more to sync)", n)
			}
		})
	}
}

// TestFlushSerialisesMeta: concurrent Flush calls never write meta.json at
// the same time (the temporary file is created with O_EXCL, so overlapping
// writers would fail and log).
func TestFlushSerialisesMeta(t *testing.T) {
	logs := &syncBuffer{}
	st, _ := openStore(t, Options{Logger: testLogger(logs)})
	sess, _ := mustOpenSession(t, st, "s1")
	g := idGen()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				mu.Lock() // Append has a single writer; Flush may race
				err := sess.Append(mkEvent(t, g, "s1", i))
				mu.Unlock()
				if err != nil {
					t.Error(err)
					return
				}
				if err := sess.Flush(); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if strings.Contains(logs.String(), "meta.json not updated") {
		t.Errorf("concurrent meta.json writes collided:\n%s", logs.String())
	}
	if m := st.mustMeta(t, "s1"); m.Events != 100 {
		t.Errorf("meta events %d, want 100", m.Events)
	}
}

func TestSessionNameAliases(t *testing.T) {
	st, _ := openStore(t, Options{})
	refused := []string{"abc.", "a.b.", "CON", "con", "Con", "PRN", "aux", "NUL", "nul.txt", "Nul.tar.gz",
		"COM1", "com9", "Com0", "COM1.log", "LPT1", "lpt9.x", "LPT0"}
	for _, id := range refused {
		if sess, _, err := st.OpenSession(id); !errors.Is(err, ErrInvalidSessionID) || sess != nil {
			t.Errorf("OpenSession(%q) = %v, %v; want ErrInvalidSessionID", id, sess, err)
		}
		if err := st.ReadAfterFunc(id, "", func(event.Event) error { return nil }); !errors.Is(err, ErrInvalidSessionID) {
			t.Errorf("ReadAfterFunc(%q) = %v", id, err)
		}
	}
	allowed := []string{"CONX", "COM10", "console", "lpt", "a.b", "nul-1", "COMA", "auxiliary"}
	for _, id := range allowed {
		sess, _, err := st.OpenSession(id)
		if err != nil {
			t.Errorf("OpenSession(%q): %v", id, err)
			continue
		}
		_ = sess.Close()
	}
	// Directories with such names (copied in from elsewhere) are neither
	// listed nor pruned.
	for _, name := range []string{"nul.txt", "x."} {
		dir := filepath.Join(st.SessionsDir(), name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-90 * 24 * time.Hour)
		_ = os.Chtimes(dir, old, old)
	}
	list, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		if m.SessionID == "nul.txt" || m.SessionID == "x." {
			t.Errorf("List returned alias name %q", m.SessionID)
		}
	}
	if removed, _ := st.Prune(); len(removed) != 0 {
		t.Errorf("Prune removed %v", removed)
	}
}

// TestPruneDuringOpenSession races Prune against opening, appending to and
// closing a session whose directory is old enough to prune: every append
// that returned nil must be in the log afterwards.
func TestPruneDuringOpenSession(t *testing.T) {
	now := time.Now()
	for round := 0; round < 40; round++ {
		dir := filepath.Join(t.TempDir(), "store")
		sdir := filepath.Join(dir, sessionsDir, "old")
		if err := os.MkdirAll(sdir, 0o700); err != nil {
			t.Fatal(err)
		}
		m := newMeta("old")
		m.LastTS = now.Add(-60 * 24 * time.Hour)
		if err := writeMeta(sdir, m); err != nil {
			t.Fatal(err)
		}
		st, _ := openStore(t, Options{Dir: dir, Keep: true, Now: func() time.Time { return now }})
		g := idGen()
		var appended []string
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = st.Prune()
		}()
		go func() {
			defer wg.Done()
			sess, _, err := st.OpenSession("old")
			if err != nil {
				t.Error(err)
				return
			}
			for i := 0; i < 5; i++ {
				e := mkEvent(t, g, "old", i)
				e.TS = now // recent, so a later Prune keeps it
				if err := sess.Append(e); err == nil {
					appended = append(appended, e.ID)
				}
			}
			if err := sess.Close(); err != nil {
				t.Error(err)
			}
		}()
		wg.Wait()
		got, err := st.ReadAfter("old", "")
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if !reflect.DeepEqual(ids(got), appended) || len(appended) != 5 {
			t.Fatalf("round %d: log holds %v, appended %v", round, ids(got), appended)
		}
	}
}

// TestReplayByteBudget replays a log of lines near MaxLineBytes with eight
// decoders and checks the heap stays bounded by the in-flight budget, not
// by the 24 batches the decoders could otherwise hold.
func TestReplayByteBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("80 MB log skipped in -short mode")
	}
	setDecoders(t, 8)
	const lines = 40
	dir := filepath.Join(t.TempDir(), "store")
	sdir := filepath.Join(dir, sessionsDir, "big")
	if err := os.MkdirAll(sdir, 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(sdir, logName), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	g := idGen()
	payload := json.RawMessage(`"` + strings.Repeat("q", MaxLineBytes-1024) + `"`)
	for i := 0; i < lines; i++ {
		e := mkEvent(t, g, "big", i)
		e.Payload = payload
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) > MaxLineBytes {
			t.Fatalf("line %d is %d bytes, over the cap", i, len(b))
		}
		if _, err := f.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	payload = nil

	st, _ := openStore(t, Options{Dir: dir})
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var peak atomic.Uint64
	stop := make(chan struct{})
	sampled := make(chan struct{})
	go func() {
		defer close(sampled)
		var ms runtime.MemStats
		for {
			select {
			case <-stop:
				return
			default:
			}
			runtime.ReadMemStats(&ms)
			if ms.HeapInuse > peak.Load() {
				peak.Store(ms.HeapInuse)
			}
			time.Sleep(200 * time.Microsecond)
		}
	}()
	n := 0
	sess, rec, err := st.OpenSessionFunc("big", func(e event.Event) error {
		n++
		return nil
	})
	close(stop)
	<-sampled
	if err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()
	if n != lines || rec.Skipped.Total() != 0 {
		t.Fatalf("recovered %d, skipped %+v", n, rec.Skipped)
	}
	grew := int64(peak.Load()) - int64(base.HeapInuse)
	// Budget 16 MiB in flight, plus the batch being filled, the 1 MiB scan
	// buffer, one assembled 2 MiB line and decode garbage between GCs.
	// Without the budget, 24 batches of 2 MiB lines and their decoded
	// payloads approach 100 MiB.
	const bound = 64 << 20
	t.Logf("replay of %d lines of %d KiB: heap in use grew by %.1f MiB (bound %d MiB)",
		lines, MaxLineBytes>>10, float64(grew)/(1<<20), bound>>20)
	if grew > bound {
		t.Errorf("heap grew by %.1f MiB during replay, want <= %d MiB", float64(grew)/(1<<20), bound>>20)
	}
}

func TestByteBudget(t *testing.T) {
	b := newByteBudget(10)
	if !b.acquire(25) {
		t.Fatal("an oversized request must be admitted when nothing is in flight")
	}
	got := make(chan bool, 1)
	go func() { got <- b.acquire(1) }()
	select {
	case <-got:
		t.Fatal("acquire did not wait while over budget")
	case <-time.After(20 * time.Millisecond):
	}
	b.release(25)
	if !<-got {
		t.Fatal("acquire after release failed")
	}
	go func() { got <- b.acquire(10) }()
	time.Sleep(10 * time.Millisecond)
	b.stop()
	if <-got {
		t.Fatal("acquire must fail once stopped")
	}
}

func TestReadAfterFunc(t *testing.T) {
	g := idGen()
	a, b, c := mkEvent(t, g, "s1", 0), mkEvent(t, g, "s1", 1), mkEvent(t, g, "s1", 2)
	// b's payload mentions c's id, so the closed-path byte filter sees a
	// candidate line that is not c.
	b.Payload = json.RawMessage(`{"see":"` + c.ID + `"}`)
	st, _ := openStore(t, Options{})
	sess, _ := mustOpenSession(t, st, "s1")
	mustAppend(t, sess, a, b, c)

	collect := func(read func(string, func(event.Event) error) error, after string) []string {
		t.Helper()
		var got []string
		if err := read(after, func(e event.Event) error { got = append(got, e.ID); return nil }); err != nil {
			t.Fatal(err)
		}
		return got
	}
	viaStore := func(after string, fn func(event.Event) error) error { return st.ReadAfterFunc("s1", after, fn) }
	cases := []struct {
		after string
		want  []string
	}{
		{"", []string{a.ID, b.ID, c.ID}},
		{a.ID, []string{b.ID, c.ID}},
		{b.ID, []string{c.ID}},
		{c.ID, nil},
		{"01JDK3W8Q2M7X4T9B6N5R0ZZZZ", []string{a.ID, b.ID, c.ID}},
		{"garbage", []string{a.ID, b.ID, c.ID}},
	}
	check := func(name string, read func(string, func(event.Event) error) error) {
		for _, tc := range cases {
			if got := collect(read, tc.after); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("%s after %q: %v, want %v", name, tc.after, got, tc.want)
			}
		}
	}
	check("open session", sess.ReadAfterFunc)
	check("open via store", viaStore)
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	check("closed via store", viaStore)

	// An error from fn stops the read and is returned.
	boom := errors.New("client gone")
	seen := 0
	err := st.ReadAfterFunc("s1", "", func(event.Event) error { seen++; return boom })
	if !errors.Is(err, boom) || seen != 1 {
		t.Errorf("stop: err %v after %d events", err, seen)
	}
	if err := st.ReadAfterFunc("nope", "", func(event.Event) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing session: %v", err)
	}
}
