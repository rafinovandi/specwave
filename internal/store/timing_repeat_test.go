package store

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Repeat-once rule for the wall-clock NFR-06 checks (harden-ci-timing-flakes,
// TRD R10, release-artifacts "Wall-clock checks repeat a missed run once"):
// a run that misses only its latency bound is logged with its measurements
// and repeated once on a fresh session; the test fails only when the repeat
// also misses. A run that failed any other check (the batching count bound)
// is not repeated. The bounds are the same on both runs.

// forceTimingMiss, when set, makes a run count as a latency miss whatever it
// measured: forceTimingMiss(n) true for run n (1 or 2). It exists only in
// this test file, so the repeat path is tested without a slow host.
var forceTimingMiss func(attempt int) bool

// forceBatchMiss, when set, makes run n of the sustained check fail its
// batching count bound whatever it counted.
var forceBatchMiss func(attempt int) bool

// missText returns "" when run n met its bound (no reasons) and was not
// forced to miss, else what it measured and the bounds it missed. A forced
// run keeps the "[forced by test seam]" marker even when it also really
// missed, so a seam test can always tell its forced run apart.
// forceTimingMiss is called exactly once per run.
func missText(n int, measured string, reasons []string) string {
	forced := forceTimingMiss != nil && forceTimingMiss(n)
	switch {
	case len(reasons) > 0 && forced:
		return measured + "; " + strings.Join(reasons, ", ") + " [forced by test seam]"
	case len(reasons) > 0:
		return measured + "; " + strings.Join(reasons, ", ")
	case forced:
		return measured + "; within the bound [forced by test seam]"
	}
	return ""
}

// repeatOnce runs run(1) and, when it reports a latency miss and tb has not
// failed, logs the miss and runs run(2) on a fresh instance (fresh names it).
// It fails tb only when run(2) misses too, naming both measurements.
func repeatOnce(tb testing.TB, label, fresh string, run func(n int) string) {
	tb.Helper()
	first := run(1)
	if first == "" {
		return
	}
	if tb.Failed() {
		tb.Errorf("%s: %s (not repeated: the run failed a check that is never repeated)", label, first)
		return
	}
	tb.Logf("%s: first run missed (%s); repeating once on a fresh %s", label, first, fresh)
	if second := run(2); second != "" {
		tb.Errorf("%s: missed on both runs: first run %s; repeat %s", label, first, second)
	}
}

// recordingTB is a testing.TB whose Error, Errorf, Fail, and Failed are
// captured instead of failing the real test, so a seam test can check that
// two misses fail. Logs go to the real test as well; Fatal, TempDir, and
// Cleanup reach the real test (a broken store still fails it).
type recordingTB struct {
	testing.TB
	mu     sync.Mutex
	errs   []string
	logs   []string
	failed bool
}

func newRecordingTB(t *testing.T) *recordingTB { return &recordingTB{TB: t} }

func (r *recordingTB) Helper() {}

func (r *recordingTB) Error(args ...any) {
	r.Errorf("%s", strings.TrimSuffix(fmt.Sprintln(args...), "\n"))
}

func (r *recordingTB) Errorf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	r.mu.Lock()
	r.errs, r.failed = append(r.errs, msg), true
	r.mu.Unlock()
	r.TB.Logf("recorded error: %s", msg)
}

func (r *recordingTB) Log(args ...any) { r.Logf("%s", strings.TrimSuffix(fmt.Sprintln(args...), "\n")) }

func (r *recordingTB) Logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	r.mu.Lock()
	r.logs = append(r.logs, msg)
	r.mu.Unlock()
	r.TB.Logf("recorded log: %s", msg)
}

func (r *recordingTB) Fail() {
	r.mu.Lock()
	r.failed = true
	r.mu.Unlock()
}

func (r *recordingTB) Failed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failed
}

func (r *recordingTB) recorded() (errs, logs []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.errs...), append([]string(nil), r.logs...)
}

// countRuns sets forceTimingMiss to miss on the runs listed in miss and
// returns the per-run call counts; the seam is cleared when t ends.
func countRuns(t *testing.T, miss ...int) *[3]int {
	t.Helper()
	var calls [3]int
	forceTimingMiss = func(n int) bool {
		if n >= 1 && n <= 2 {
			calls[n]++
		}
		for _, m := range miss {
			if m == n {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { forceTimingMiss = nil })
	return &calls
}

func containsLine(lines []string, parts ...string) bool {
	for _, l := range lines {
		ok := true
		for _, p := range parts {
			if !strings.Contains(l, p) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// checkRealRepeat accepts errs only when every one is the both-runs failure
// whose repeat part is a real, unforced measurement: run 1 was forced, so the
// verdict rests on run 2 alone, which a loaded host may genuinely miss.
func checkRealRepeat(t *testing.T, errs []string) {
	t.Helper()
	for _, e := range errs {
		_, repeat, ok := strings.Cut(e, "; repeat ")
		if !strings.Contains(e, "missed on both runs") || !ok || strings.Contains(repeat, "forced by test seam") {
			t.Errorf("unexpected failure after a forced first-run miss: %s", e)
			continue
		}
		t.Logf("the real repeat run missed on this host (not a seam fault): %s", e)
	}
}

// TestTimingRepeatOnce covers the repeat-once rule (NFR-06, TRD R10;
// release-artifacts scenarios "One host stall", "A store that really delays
// fsync", "Batching bound missed").
func TestTimingRepeatOnce(t *testing.T) {
	// The decision itself, with scripted runs: deterministic on any host.
	t.Run("decision", func(t *testing.T) {
		tests := []struct {
			name       string
			miss       [3]string // miss text per run, index 1 and 2
			failRun1   bool      // run 1 fails a never-repeated check
			wantRuns   int
			wantFail   bool
			wantRepeat bool
		}{
			{name: "first run within bound", wantRuns: 1},
			{name: "(a) miss on run 1 only passes", miss: [3]string{1: "fsync started 320ms, want before 300ms"}, wantRuns: 2, wantRepeat: true},
			{name: "(b) miss on both runs fails", miss: [3]string{1: "fsync started 320ms", 2: "fsync started 410ms"}, wantRuns: 2, wantFail: true, wantRepeat: true},
			{name: "(c) count bound failed on run 1 is not repeated", miss: [3]string{1: "durable 130ms"}, failRun1: true, wantRuns: 1, wantFail: true},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				rec := newRecordingTB(t)
				runs := 0
				repeatOnce(rec, "NFR-06 (test)", "session", func(n int) string {
					runs++
					if n == 1 && tt.failRun1 {
						rec.Errorf("NFR-06 (test): 30 fsyncs, want <= 13 (batched per window; not repeated)")
					}
					return tt.miss[n]
				})
				errs, logs := rec.recorded()
				if runs != tt.wantRuns {
					t.Errorf("runs = %d, want %d", runs, tt.wantRuns)
				}
				if got := len(errs) > 0; got != tt.wantFail {
					t.Errorf("failed = %v (%q), want %v", got, errs, tt.wantFail)
				}
				if got := containsLine(logs, "NFR-06 (test): first run missed ("+tt.miss[1]+"); repeating once on a fresh session"); got != tt.wantRepeat {
					t.Errorf("repeat logged = %v (%q), want %v", got, logs, tt.wantRepeat)
				}
				if tt.wantFail && tt.wantRepeat && !containsLine(errs, "missed on both runs", tt.miss[1], tt.miss[2]) {
					t.Errorf("failure %q does not name both measurements", errs)
				}
			})
		}
	})

	// A forced run keeps its marker when it also really misses, so the seam
	// subtests below hold when the host stalls during the forced run (review
	// round 1, F1): run 1 forced and really slow, run 2 within the bound.
	t.Run("forced run that really misses keeps the marker", func(t *testing.T) {
		tests := []struct {
			name       string
			reasons    []string
			forced     bool
			want       string
			wantMarker bool
		}{
			{name: "within bound, not forced", want: ""},
			{name: "within bound, forced", forced: true, want: "m; within the bound [forced by test seam]", wantMarker: true},
			{name: "real miss, not forced", reasons: []string{"durable 101.99ms, want within 100ms"}, want: "m; durable 101.99ms, want within 100ms"},
			{name: "real miss, forced", reasons: []string{"durable 101.99ms, want within 100ms"}, forced: true, want: "m; durable 101.99ms, want within 100ms [forced by test seam]", wantMarker: true},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if tt.forced {
					countRuns(t, 1)
				} else {
					countRuns(t)
				}
				if got := missText(1, "m", tt.reasons); got != tt.want {
					t.Errorf("missText = %q, want %q", got, tt.want)
				}
			})
		}
		calls := countRuns(t, 1)
		rec := newRecordingTB(t)
		repeatOnce(rec, "NFR-06 (test)", "session", func(n int) string {
			if n == 1 {
				return missText(n, "a lone event: fsync started 551ms", []string{"durable 101.99ms, want within 100ms"})
			}
			return missText(n, "a lone event: fsync started 3ms", nil)
		})
		errs, logs := rec.recorded()
		if calls[1] != 1 || calls[2] != 1 || len(errs) != 0 {
			t.Errorf("runs: first %d, repeat %d, failures %q; want one each and none", calls[1], calls[2], errs)
		}
		if !containsLine(logs, "NFR-06 (test): first run missed (a lone event: fsync started", "forced by test seam", "repeating once on a fresh session") {
			t.Errorf("no repeat line with the seam marker in %q", logs)
		}
	})

	// The seam reaches the real checks.
	t.Run("time bound, forced miss on run 1 only", func(t *testing.T) {
		calls := countRuns(t, 1)
		rec := newRecordingTB(t)
		repeatOnce(rec, nfr06Label(), "session", func(n int) string { return timeBoundAttempt(rec, n) })
		errs, logs := rec.recorded()
		if calls[1] != 1 || calls[2] != 1 {
			t.Errorf("runs: first %d, repeat %d; want one each", calls[1], calls[2])
		}
		if !containsLine(logs, nfr06Label()+": first run missed (a lone event: fsync started", "forced by test seam", "repeating once on a fresh session") {
			t.Errorf("no repeat line naming the first run's numbers in %q", logs)
		}
		checkRealRepeat(t, errs)
	})
	t.Run("time bound, forced miss on both runs", func(t *testing.T) {
		calls := countRuns(t, 1, 2)
		rec := newRecordingTB(t)
		repeatOnce(rec, nfr06Label(), "session", func(n int) string { return timeBoundAttempt(rec, n) })
		errs, _ := rec.recorded()
		if calls[1] != 1 || calls[2] != 1 {
			t.Errorf("runs: first %d, repeat %d; want one each", calls[1], calls[2])
		}
		if len(errs) != 1 || !containsLine(errs, nfr06Label()+": missed on both runs: first run a lone event: fsync started", "; repeat a lone event: fsync started") {
			t.Errorf("failures %q, want one naming both runs' measurements", errs)
		}
	})
	t.Run("sustained, forced batching miss is not repeated", func(t *testing.T) {
		if testing.Short() {
			t.Skip("one-second real-clock run skipped in -short mode")
		}
		calls := countRuns(t, 1) // a latency miss too: still no repeat
		forceBatchMiss = func(n int) bool { return n == 1 }
		t.Cleanup(func() { forceBatchMiss = nil })
		rec := newRecordingTB(t)
		repeatOnce(rec, nfr06Label(), "session", func(n int) string { return sustainedAttempt(rec, n) })
		errs, logs := rec.recorded()
		if calls[1] != 1 || calls[2] != 0 {
			t.Errorf("runs: first %d, repeat %d; want 1 and 0", calls[1], calls[2])
		}
		if !containsLine(errs, "batched per window; not repeated") {
			t.Errorf("failures %q, want the batching bound", errs)
		}
		if containsLine(logs, "repeating once") {
			t.Errorf("a batching miss was repeated: %q", logs)
		}
	})
	t.Run("sustained, forced miss on both runs", func(t *testing.T) {
		if testing.Short() {
			t.Skip("one-second real-clock runs skipped in -short mode")
		}
		calls := countRuns(t, 1, 2)
		rec := newRecordingTB(t)
		repeatOnce(rec, nfr06Label(), "session", func(n int) string { return sustainedAttempt(rec, n) })
		errs, logs := rec.recorded()
		if calls[1] != 1 || calls[2] != 1 {
			t.Errorf("runs: first %d, repeat %d; want one each", calls[1], calls[2])
		}
		if !containsLine(logs, nfr06Label()+": first run missed (event ", "repeating once on a fresh session") {
			t.Errorf("no repeat line in %q", logs)
		}
		if !containsLine(errs, nfr06Label()+": missed on both runs: first run event ", "; repeat event ") {
			t.Errorf("failures %q, want one naming both runs' measurements", errs)
		}
	})
}
