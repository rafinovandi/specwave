package doctor

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func fake(status Status, reason, fix string) func(context.Context) Result {
	return func(context.Context) Result { return Result{Status: status, Reason: reason, Fix: fix} }
}

// TestRunAndExitCode covers task 3.1: fail is non-zero with one fix
// (FR-05), warn is 0 (FR-26).
func TestRunAndExitCode(t *testing.T) {
	tests := []struct {
		name     string
		checks   []Check
		wantCode int
		wantOut  []string
		notOut   []string
	}{
		{
			name:     "all pass",
			checks:   []Check{{"a", fake(Pass, "fine", "ignored fix")}, {"b", fake(Pass, "also fine", "")}},
			wantCode: 0,
			wantOut:  []string{"ok    a: fine\n", "ok    b: also fine\n", "all 2 checks passed\n"},
			notOut:   []string{"fix:", "ignored fix"},
		},
		{
			name:     "warning does not fail",
			checks:   []Check{{"a", fake(Pass, "fine", "")}, {"w", fake(Warn, "odd", "do x")}},
			wantCode: 0,
			wantOut:  []string{"warn  w: odd\n      fix: do x\n", "all 2 checks passed, 1 with a warning\n"},
		},
		{
			name:     "failure is non-zero with its one fix",
			checks:   []Check{{"a", fake(Pass, "fine", "")}, {"f", fake(Fail, "broken", "repair it")}},
			wantCode: 1,
			wantOut:  []string{"FAIL  f: broken\n      fix: repair it\n", "1 of 2 checks failed\n"},
		},
		{
			name:     "failure without a fix gets the generic one",
			checks:   []Check{{"f", fake(Fail, "broken", "")}},
			wantCode: 1,
			wantOut:  []string{"fix: " + ReportFix + "\n"},
		},
		{
			name: "panicking check fails, run continues",
			checks: []Check{{"p", func(context.Context) Result { panic("boom") }},
				{"after", fake(Pass, "ran", "")}},
			wantCode: 1,
			wantOut:  []string{"FAIL  p: the check itself failed: boom\n", "ok    after: ran\n"},
		},
		{
			name:     "unknown status fails",
			checks:   []Check{{"u", fake(Status(9), "?", "")}},
			wantCode: 1,
			wantOut:  []string{"FAIL  u: the check returned an unknown status\n"},
		},
		{
			name:     "probe output cannot forge lines",
			checks:   []Check{{"m", fake(Fail, "first\nok    forged: line", "cmd\rx\nsecond")}},
			wantCode: 1,
			wantOut:  []string{"FAIL  m: first\n      fix: cmd x\n"},
			notOut:   []string{"forged", "second"},
		},
		{
			// SEC-09 spirit for the CLI: C1 controls, bidi overrides and
			// isolates, zero-width and line separators in a repository
			// file name or a process name cannot reorder or hide text.
			name:     "C1, format, and separator characters are replaced",
			checks:   []Check{{"c", fake(Fail, "a\u0085b\u009bc\u202ed\u2066e\u200bf\u2028g", "rm\u202e -f x")}},
			wantCode: 1,
			wantOut:  []string{"FAIL  c: a b c d e f g\n      fix: rm  -f x\n"},
			notOut:   []string{"\u0085", "\u009b", "\u202e", "\u2066", "\u200b", "\u2028"},
		},
		{
			name:     "name comes from the table",
			checks:   []Check{{"table", func(context.Context) Result { return Result{Name: "other", Status: Pass, Reason: "r"} }}},
			wantCode: 0,
			wantOut:  []string{"ok    table: r\n"},
			notOut:   []string{"other"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := Run(context.Background(), tt.checks)
			if len(res) != len(tt.checks) {
				t.Fatalf("got %d results for %d checks", len(res), len(tt.checks))
			}
			if got := ExitCode(res); got != tt.wantCode {
				t.Errorf("ExitCode = %d, want %d", got, tt.wantCode)
			}
			if got := Failed(res); got != (tt.wantCode != 0) {
				t.Errorf("Failed = %v", got)
			}
			var b bytes.Buffer
			if err := Write(&b, res); err != nil {
				t.Fatal(err)
			}
			out := b.String()
			for _, w := range tt.wantOut {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
			for _, w := range tt.notOut {
				if strings.Contains(out, w) {
					t.Errorf("output has %q:\n%s", w, out)
				}
			}
			for _, r := range res {
				if r.Status == Fail && strings.Count(r.Fix, "\n") != 0 {
					t.Errorf("fix of %s spans lines: %q", r.Name, r.Fix)
				}
			}
		})
	}
}

// TestStatusString: every check line starts with a word (FR-05).
func TestStatusString(t *testing.T) {
	for s, want := range map[Status]string{Pass: "ok", Warn: "warn", Fail: "FAIL", Status(7): "unknown"} {
		if got := s.String(); got != want {
			t.Errorf("%d: %q, want %q", s, got, want)
		}
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errWrite }

var errWrite = &writeErr{}

type writeErr struct{}

func (*writeErr) Error() string { return "write failed" }

// TestWriteError: a failed write of the FR-05 report is returned.
func TestWriteError(t *testing.T) {
	if err := Write(failWriter{}, []Result{{Name: "a"}}); err == nil {
		t.Error("Write to a failing writer returned nil")
	}
}
