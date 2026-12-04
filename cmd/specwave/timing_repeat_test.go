package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// Repeat-once rule for the forwarder round-trip check (NFR-01 design measure;
// harden-ci-timing-flakes, release-artifacts "Wall-clock checks repeat a
// missed run once"): a run whose p99 misses its budget is logged with its
// measurement and repeated once with a new fake server and runtime dir; the
// test fails only when the repeat also misses. A run that failed any other
// check (exit code, stdout, stderr) is not repeated. The budget is the same
// on both runs. internal/store holds the same helpers for NFR-06.

// forceTimingMiss, when set, makes a run count as a latency miss whatever it
// measured: forceTimingMiss(n) true for run n (1 or 2). It exists only in
// this test file, so the repeat path is tested without a slow host.
var forceTimingMiss func(attempt int) bool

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
// Cleanup reach the real test (a broken forwarder still fails it).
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

// TestTimingRepeatOnce covers the repeat-once rule for the forwarder (NFR-01
// design measure; release-artifacts scenario "Forwarder slow twice").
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
			{name: "first run within budget", wantRuns: 1},
			{name: "(a) miss on run 1 only passes", miss: [3]string{1: "forwarder p99 = 89ms, want < 50ms"}, wantRuns: 2, wantRepeat: true},
			{name: "(b) miss on both runs fails", miss: [3]string{1: "forwarder p99 = 89ms, want < 50ms", 2: "forwarder p99 = 93ms, want < 50ms"}, wantRuns: 2, wantFail: true, wantRepeat: true},
			{name: "(c) exit code failed on run 1 is not repeated", miss: [3]string{1: "forwarder p99 = 89ms, want < 50ms"}, failRun1: true, wantRuns: 1, wantFail: true},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				rec := newRecordingTB(t)
				runs := 0
				repeatOnce(rec, "NFR-01 (test)", "fake server and runtime dir", func(n int) string {
					runs++
					if n == 1 && tt.failRun1 {
						rec.Errorf("NFR-05: exit = 1, want 0")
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
				if got := containsLine(logs, "NFR-01 (test): first run missed ("+tt.miss[1]+"); repeating once on a fresh fake server and runtime dir"); got != tt.wantRepeat {
					t.Errorf("repeat logged = %v (%q), want %v", got, logs, tt.wantRepeat)
				}
				if tt.wantFail && tt.wantRepeat && !containsLine(errs, "missed on both runs", tt.miss[1], tt.miss[2]) {
					t.Errorf("failure %q does not name both p99 values", errs)
				}
			})
		}
	})

	// A forced run keeps its marker when it also really misses, so the seam
	// subtests below hold when the host stalls during the forced run (review
	// round 1, F1): run 1 forced and really slow, run 2 within the budget.
	t.Run("forced run that really misses keeps the marker", func(t *testing.T) {
		const budget = 50 * time.Millisecond
		tests := []struct {
			name   string
			p99    time.Duration
			forced bool
			want   string
		}{
			{name: "within budget, not forced", p99: 9 * time.Millisecond, want: ""},
			{name: "within budget, forced", p99: 9 * time.Millisecond, forced: true, want: "forwarder p99 = 9ms, want < 50ms; within the budget [forced by test seam]"},
			{name: "real miss, not forced", p99: 89 * time.Millisecond, want: "forwarder p99 = 89ms, want < 50ms"},
			{name: "real miss, forced", p99: 89 * time.Millisecond, forced: true, want: "forwarder p99 = 89ms, want < 50ms [forced by test seam]"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if tt.forced {
					countRuns(t, 1)
				} else {
					countRuns(t)
				}
				if got := forwarderMiss(1, tt.p99, budget); got != tt.want {
					t.Errorf("forwarderMiss = %q, want %q", got, tt.want)
				}
			})
		}
		calls := countRuns(t, 1)
		rec := newRecordingTB(t)
		repeatOnce(rec, "NFR-01 (test)", "fake server and runtime dir", func(n int) string {
			if n == 1 {
				return forwarderMiss(n, 250*time.Millisecond, budget)
			}
			return forwarderMiss(n, 9*time.Millisecond, budget)
		})
		errs, logs := rec.recorded()
		if calls[1] != 1 || calls[2] != 1 || len(errs) != 0 {
			t.Errorf("runs: first %d, repeat %d, failures %q; want one each and none", calls[1], calls[2], errs)
		}
		if !containsLine(logs, "NFR-01 (test): first run missed (forwarder p99 = ", "forced by test seam", "repeating once on a fresh fake server and runtime dir") {
			t.Errorf("no repeat line with the seam marker in %q", logs)
		}
	})

	// The seam reaches the real check (two rounds over every fixture per run).
	if testing.Short() {
		t.Skip("forwarder runs skipped in -short mode")
	}
	t.Setenv(hookDebugEnv, "")
	fixtures := loadHookFixtures(t)
	run := func(rec *recordingTB) {
		repeatOnce(rec, nfr01Label(), "fake server and runtime dir", func(n int) string {
			return forwarderAttempt(rec, n, fixtures, 2)
		})
	}
	t.Run("forwarder, forced miss on run 1 only", func(t *testing.T) {
		calls := countRuns(t, 1)
		rec := newRecordingTB(t)
		run(rec)
		errs, logs := rec.recorded()
		if calls[1] != 1 || calls[2] != 1 {
			t.Errorf("runs: first %d, repeat %d; want one each", calls[1], calls[2])
		}
		if !containsLine(logs, nfr01Label()+": first run missed (forwarder p99 = ", "forced by test seam", "repeating once on a fresh fake server and runtime dir") {
			t.Errorf("no repeat line naming the first run's p99 in %q", logs)
		}
		checkRealRepeat(t, errs)
	})
	t.Run("forwarder, forced miss on both runs", func(t *testing.T) {
		calls := countRuns(t, 1, 2)
		rec := newRecordingTB(t)
		run(rec)
		errs, _ := rec.recorded()
		if calls[1] != 1 || calls[2] != 1 {
			t.Errorf("runs: first %d, repeat %d; want one each", calls[1], calls[2])
		}
		budget := "want < " + forwarderBudget().String()
		if len(errs) != 1 || !containsLine(errs, nfr01Label()+": missed on both runs: first run forwarder p99 = ", "; repeat forwarder p99 = ", budget) {
			t.Errorf("failures %q, want one naming both p99 values and the budget", errs)
		}
	})
}
