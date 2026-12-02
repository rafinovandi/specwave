// Package demo holds the bundled demo session (FR-73, TRD §11 release gate):
// one OpenSpec change taken from explore to archive by an orchestrator and
// five sub-agents, with three of them working in parallel, a relayed report,
// and one approval decided from the dashboard. `specwave demo` serves it
// read-only through the replay path (FR-72, ADR-058), so it needs no agent,
// no OpenSpec CLI, and no network.
//
// The log is testdata/sessions/demo.events.jsonl, which the golden tests fold
// in Go and TypeScript; go:embed cannot reach outside this directory, so the
// file here is a copy, and a test keeps the two byte-identical. Both are
// written by `go test ./internal/api -run TestDemoSession -update-demo`.
package demo

import (
	"bytes"
	_ "embed"
)

// MaxLogBytes is the size budget of the embedded log (add-demo-session
// design: at most 500 KB, so the demo never bloats the binary).
const MaxLogBytes = 500_000

//go:embed demo.events.jsonl
var events []byte

// Log returns a reader over the embedded log, one CrewEvent per line. Every
// call gets its own reader; the bytes are shared and never written.
func Log() *bytes.Reader { return bytes.NewReader(events) }

// Size is the length of the embedded log in bytes.
func Size() int64 { return int64(len(events)) }
