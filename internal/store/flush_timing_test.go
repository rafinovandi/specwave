package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Real-clock fsync batching checks (event-store "Bounded fsync batching",
// NFR-06: fsync within 100 ms of the append or after 256 pending events).
// The fake-clock tests in writer_test.go prove the timer and counter logic;
// these measure the wall-clock bound the requirement states.

// syncRecord is one fsync: when it started and ended, and how many bytes the
// log held when it started (the bytes it makes durable).
type syncRecord struct {
	start, end time.Time
	size       int64
}

// syncRecorder wraps the real fsync and records every call.
type syncRecorder struct {
	mu   sync.Mutex
	recs []syncRecord
	ch   chan struct{}
}

func newSyncRecorder() *syncRecorder { return &syncRecorder{ch: make(chan struct{}, 4096)} }

func (r *syncRecorder) sync(f *os.File) error {
	start := time.Now()
	fi, statErr := f.Stat()
	err := f.Sync()
	end := time.Now()
	var size int64 = -1
	if statErr == nil {
		size = fi.Size()
	}
	r.mu.Lock()
	r.recs = append(r.recs, syncRecord{start: start, end: end, size: size})
	r.mu.Unlock()
	r.ch <- struct{}{}
	return err
}

func (r *syncRecorder) snapshot() []syncRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]syncRecord(nil), r.recs...)
}

func (r *syncRecorder) await(t *testing.T, timeout time.Duration) {
	t.Helper()
	select {
	case <-r.ch:
	case <-time.After(timeout):
		t.Fatalf("no fsync within %v", timeout)
	}
}

// openRealClock opens a store with the real timer and the recorder as fsync.
func openRealClock(t *testing.T, rec *syncRecorder) (*Store, *Session) {
	t.Helper()
	st, err := Open(Options{Dir: filepath.Join(t.TempDir(), "store"), Keep: true,
		syncFile: rec.sync, floor: func(string) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	sess, _ := mustOpenSession(t, st, "timing")
	return st, sess
}

// coveringSync returns the first fsync that started with at least end bytes
// in the log, i.e. the one that made a line ending at end durable.
func coveringSync(recs []syncRecord, end int64) (syncRecord, bool) {
	for _, r := range recs {
		if r.size >= end {
			return r, true
		}
	}
	return syncRecord{}, false
}

// strictTiming reports whether the wall-clock NFR-06 bounds are asserted
// as the spec states them (durable <= FlushInterval, the count bound per
// 100 ms window). That holds for local runs without -race. Under -race or
// on CI (CI set, shared runners) the tests assert only properties that
// survive a slow or noisy host: fsync started within tolerantStart, durable
// within tolerantDurable, and fsyncs <= span/(FlushInterval/2) + 3; the
// strict measurement is still logged (orchestrator decision, loop round 3;
// TRD R10). The tolerant bounds catch a dead or late-armed timer (a timer
// that never fires leaves a lone event pending for seconds) without failing
// on the 100-200 ms scheduler stalls seen on shared GitHub runners under
// -race (PR #15 CI: fsync start 133 ms, durable 213 ms).
func strictTiming() bool { return !raceEnabled && os.Getenv("CI") == "" }

const (
	tolerantStart   = 3 * DefaultFlushInterval
	tolerantDurable = 5 * DefaultFlushInterval
)

// TestFsyncTimeBound_NFR06 is the "Time-based flush" scenario on the real
// clock: one event appended and nothing after it is durable within 100 ms.
func TestFsyncTimeBound_NFR06(t *testing.T) {
	rec := newSyncRecorder()
	_, sess := openRealClock(t, rec)
	g := idGen()
	var worstStart, worstEnd time.Duration
	for i := 0; i < 5; i++ {
		e := mkEvent(t, g, "timing", i)
		t0 := time.Now()
		mustAppend(t, sess, e)
		rec.await(t, 5*time.Second)
		r := rec.snapshot()[i]
		worstStart = max(worstStart, r.start.Sub(t0))
		worstEnd = max(worstEnd, r.end.Sub(t0))
	}
	t.Logf("NFR-06 time flush, 5 single appends: fsync started <= %v, durable <= %v after Append (strict=%v)",
		worstStart, worstEnd, strictTiming())
	if strictTiming() {
		if worstEnd > DefaultFlushInterval {
			t.Errorf("NFR-06: a lone event became durable %v after Append, want <= %v (fsync started %v after)",
				worstEnd, DefaultFlushInterval, worstStart)
		}
		return
	}
	if worstStart >= tolerantStart {
		t.Errorf("NFR-06 (tolerant): fsync started %v after Append, want before %v", worstStart, tolerantStart)
	}
	if worstEnd > tolerantDurable {
		t.Errorf("NFR-06 (tolerant): a lone event became durable %v after Append, want <= %v", worstEnd, tolerantDurable)
	}
}

// TestFsyncCountBound_NFR06 is the "Count-based flush" scenario on the real
// clock: 256 events appended within 10 ms are fsynced without waiting for
// the 100 ms timer, by one fsync that covers all of them.
func TestFsyncCountBound_NFR06(t *testing.T) {
	rec := newSyncRecorder()
	_, sess := openRealClock(t, rec)
	g := idGen()
	evs := make([]eventLine, DefaultFlushEvents)
	var total int64
	for i := range evs {
		e := mkEvent(t, g, "timing", i)
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		total += int64(len(b) + 1)
		evs[i] = eventLine{e: e, end: total}
	}
	t0 := time.Now()
	for _, el := range evs {
		mustAppend(t, sess, el.e)
	}
	appendTime := time.Since(t0)
	// The scenario's "within 10 ms" precondition holds without -race; the
	// race detector may stretch it, and the bound checked below (fsync
	// before the 100 ms timer) is the requirement itself.
	if strictTiming() && appendTime >= 10*time.Millisecond {
		t.Fatalf("precondition: 256 appends took %v, scenario needs < 10ms", appendTime)
	}
	rec.await(t, 5*time.Second)
	first := rec.snapshot()[0]
	t.Logf("NFR-06 count flush: 256 appends in %v, fsync started %v and durable %v after the first append (strict=%v)",
		appendTime, first.start.Sub(t0), first.end.Sub(t0), strictTiming())
	if !strictTiming() {
		// A slow host may let the timer fire before the 256th append; the
		// robust property is that the 256th event's fsync starts at once,
		// not several intervals later, and the batch is durable in tolerantDurable.
		tLast := t0.Add(appendTime)
		deadline := time.Now().Add(5 * time.Second)
		var cover syncRecord
		for {
			var ok bool
			if cover, ok = coveringSync(rec.snapshot(), total); ok || time.Now().After(deadline) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		if d := cover.start.Sub(tLast); cover.end.IsZero() || d >= tolerantStart {
			t.Errorf("NFR-06 (tolerant): fsync covering the 256th event started %v after it, want before %v", d, tolerantStart)
		}
		if d := cover.end.Sub(t0); d > tolerantDurable+appendTime {
			t.Errorf("NFR-06 (tolerant): 256 events durable %v after the first append, want <= %v after the last", d, tolerantDurable)
		}
		return
	}
	if d := first.start.Sub(t0); d >= DefaultFlushInterval {
		t.Errorf("NFR-06: count-triggered fsync started %v after the first append, want before the %v timer", d, DefaultFlushInterval)
	}
	if first.size < total {
		t.Errorf("NFR-06: first fsync covered %d of %d bytes; the 256th event waited for another sync", first.size, total)
	}
	// The count sync cancelled the timer: no further fsync for nothing.
	time.Sleep(2 * DefaultFlushInterval)
	if n := len(rec.snapshot()); n != 1 {
		t.Errorf("fsyncs after the count flush: %d, want 1", n)
	}
}

// eventLine is an event and the log offset just past its line.
type eventLine struct {
	e   event.Event
	end int64
}

// TestFsyncSustained200PerSecond_NFR06 appends at the NFR-01 load (200
// events/s, one every 5 ms) for one second and checks, for every event,
// when the fsync covering its line finished (<= 100 ms, strict). It also
// checks that fsync is batched: about one per 100 ms window, not one per
// event.
//
// In the tolerant mode (CI, -race) a shared runner can stall the whole
// process for a few hundred milliseconds, which no store can prevent. A run
// that exceeds only the tolerant latency bounds is repeated once on a fresh
// session; the test fails when the second run also exceeds them, so a store
// that really delays fsync still fails. The batching bound is never retried,
// and the strict mode (local, no -race) never retries.
func TestFsyncSustained200PerSecond_NFR06(t *testing.T) {
	if testing.Short() {
		t.Skip("one-second real-clock run skipped in -short mode")
	}
	if sustainedAttempt(t, !strictTiming()) {
		t.Log("NFR-06 (tolerant): the host stalled the first run; repeating once on a fresh session")
		sustainedAttempt(t, false)
	}
}

// sustainedAttempt is one second of load. With retry set, exceeding the
// tolerant latency bounds is logged and reported by the return value instead
// of failing the test.
func sustainedAttempt(t *testing.T, retry bool) (stalled bool) {
	t.Helper()
	rec := newSyncRecorder()
	_, sess := openRealClock(t, rec)
	g := idGen()
	const n = 200
	at := make([]time.Time, n)
	ends := make([]int64, n)
	var total int64
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for i := 0; i < n; i++ {
		<-tick.C
		e := mkEvent(t, g, "timing", i)
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		total += int64(len(b) + 1)
		ends[i] = total
		at[i] = time.Now()
		mustAppend(t, sess, e)
	}
	span := time.Since(at[0])
	// Wait for the last window's fsync.
	deadline := time.Now().Add(5 * time.Second)
	for {
		recs := rec.snapshot()
		if len(recs) > 0 && recs[len(recs)-1].size >= total {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("last event not fsynced within 5s")
		}
		time.Sleep(5 * time.Millisecond)
	}
	recs := rec.snapshot()
	var worst, worstStart time.Duration
	worstAt := -1
	for i := range at {
		r, ok := coveringSync(recs, ends[i])
		if !ok {
			t.Fatalf("event %d never fsynced", i)
		}
		if d := r.end.Sub(at[i]); d > worst {
			worst, worstAt = d, i
		}
		worstStart = max(worstStart, r.start.Sub(at[i]))
	}
	// The fsync count is a batching-efficiency check, not a number from the
	// spec (the spec bounds latency, asserted strictly below). The adaptive
	// flush timer arms a little before 100 ms to leave room for the fsync
	// itself, so windows are slightly shorter than 100 ms: allow one window
	// per 100 ms plus three (12 over a ~1 s run; was plus two, 11, before the
	// adaptive timer; orchestrator decision, loop round 1). One fsync per
	// event would be 200.
	maxSyncs := int(span/DefaultFlushInterval) + 3
	t.Logf("NFR-06 sustained: %d events over %v, %d fsyncs (max %d), worst append-to-durable %v (event %d), worst append-to-fsync-start %v (strict=%v)",
		n, span.Round(time.Millisecond), len(recs), maxSyncs, worst, worstAt, worstStart, strictTiming())
	if !strictTiming() {
		if tolerant := int(span/(DefaultFlushInterval/2)) + 3; len(recs) > tolerant {
			t.Errorf("NFR-06 (tolerant): %d fsyncs for %d events over %v, want <= %d", len(recs), n, span, tolerant)
		}
		report := t.Errorf
		if retry {
			report = t.Logf
		}
		if worstStart >= tolerantStart {
			report("NFR-06 (tolerant): an fsync started %v after its event, want before %v", worstStart, tolerantStart)
			stalled = true
		}
		if worst > tolerantDurable {
			report("NFR-06 (tolerant): event %d became durable %v after Append, want <= %v", worstAt, worst, tolerantDurable)
			stalled = true
		}
		return stalled
	}
	if len(recs) > maxSyncs {
		t.Errorf("NFR-06: %d fsyncs for %d events over %v, want <= %d (batched per 100 ms window)", len(recs), n, span, maxSyncs)
	}
	if worst > DefaultFlushInterval {
		t.Errorf("NFR-06: event %d became durable %v after Append, want <= %v", worstAt, worst, DefaultFlushInterval)
	}
	return false
}
