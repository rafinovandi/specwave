// Package doctor runs the installation checks behind `specwave doctor`
// (FR-05, TRD §7.1) and holds the harness-neutral parts of each check.
//
// A check is a small function that returns one Result. Run executes a
// table of checks, Write prints them, and ExitCode derives the exit code
// from the table, so every check can be tested with fake probes. Checks
// only read: they never start a process other than a version or port-owner
// query, never write a file, and never change configuration (design.md).
//
// Harness-specific knowledge (the harness CLI, its minimum version, where
// its hooks are registered) reaches this package as plain values and
// functions from internal/api; this package imports no adapter.
package doctor

import (
	"context"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/santekno/specwave/internal/brand"
)

// Status is the outcome of one check.
type Status int

// Check outcomes. A warning is printed but never fails doctor (FR-26).
const (
	Pass Status = iota
	Warn
	Fail
)

// String returns the word printed for s; status is never shown by a
// symbol alone (FR-85 applies to the dashboard, the CLI follows it).
func (s Status) String() string {
	switch s {
	case Pass:
		return "ok"
	case Warn:
		return "warn"
	case Fail:
		return "FAIL"
	}
	return "unknown"
}

// Result is what one check found. Fix is exactly one command for a failed
// check, optional for a warning, and empty for a pass.
type Result struct {
	Name   string
	Status Status
	Reason string // one line: what was found
	Fix    string // one remediation command
}

// Check is one named entry of the check table.
type Check struct {
	Name string
	Run  func(ctx context.Context) Result
}

// Run executes checks in order and returns one Result per check. A check
// that panics, or returns a failure without a fix, is reported as failed
// with a generic reason instead of ending the run.
func Run(ctx context.Context, checks []Check) []Result {
	out := make([]Result, 0, len(checks))
	for _, c := range checks {
		out = append(out, runOne(ctx, c))
	}
	return out
}

func runOne(ctx context.Context, c Check) (r Result) {
	defer func() {
		if p := recover(); p != nil {
			r = Result{Name: c.Name, Status: Fail, Reason: squeezeSpaces(oneLine(fmt.Sprintf("the check itself failed: %v", p))), Fix: ReportFix}
		}
	}()
	r = c.Run(ctx)
	r.Name = c.Name
	r.Reason = squeezeSpaces(oneLine(r.Reason))
	r.Fix = oneLine(r.Fix)
	switch r.Status {
	case Pass:
		r.Fix = ""
	case Warn:
	case Fail:
		if r.Fix == "" {
			r.Fix = ReportFix
		}
	default:
		r = Result{Name: c.Name, Status: Fail, Reason: "the check returned an unknown status", Fix: ReportFix}
	}
	return r
}

// ReportFix is the remediation printed when a check cannot name a better
// one: run doctor again once the probe's cause is gone.
const ReportFix = brand.Name + " doctor"

// oneLine keeps the first line of s, trimmed, with control characters (C0,
// DEL, C1), format characters (bidi overrides and isolates, zero-width
// marks), and line or paragraph separators replaced by a space, so a
// probe's output or a file name can never forge extra result lines or
// visually reorder a fix.
func oneLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return ' '
		}
		return r
	}, s))
}

// Failed reports whether any result is a failure.
func Failed(results []Result) bool {
	for _, r := range results {
		if r.Status == Fail {
			return true
		}
	}
	return false
}

// ExitCode is 1 when any check failed and 0 otherwise; warnings never fail.
func ExitCode(results []Result) int {
	if Failed(results) {
		return 1
	}
	return 0
}

// Write prints one line per result, "<status>  <name>: <reason>", and for a
// failure or a warning with a fix an indented "fix: <command>" line, then a
// summary line.
func Write(w io.Writer, results []Result) error {
	var b strings.Builder
	fails, warns := 0, 0
	for _, r := range results {
		fmt.Fprintf(&b, "%-4s  %s: %s\n", r.Status, r.Name, r.Reason)
		if r.Fix != "" && r.Status != Pass {
			fmt.Fprintf(&b, "      fix: %s\n", r.Fix)
		}
		switch r.Status {
		case Fail:
			fails++
		case Warn:
			warns++
		}
	}
	switch {
	case fails > 0:
		fmt.Fprintf(&b, "\n%d of %d checks failed", fails, len(results))
	default:
		fmt.Fprintf(&b, "\nall %d checks passed", len(results))
	}
	if warns > 0 {
		fmt.Fprintf(&b, ", %d with a warning", warns)
	}
	b.WriteString("\n")
	_, err := io.WriteString(w, b.String())
	return err
}
