// Package openspec reconciles Specwave's view of OpenSpec changes with the
// OpenSpec CLI (ARCHITECTURE §7.1, priority 1 and 4; ADR-009).
//
// State comes only from `openspec status --all --json` and
// `openspec list --json`; no OpenSpec markdown is read. The one other thing
// read from the CLI is its version string (`openspec --version`, plain text),
// which is metadata for a notice and never state (ADR-047). The only thing
// read from the file system is the directory names under
// <root>/openspec/changes/archive/, to see that a change was archived.
//
// The package is an I/O enricher: a Poller runs in its own goroutine, off the
// hook path, and hands ordinary CrewEvents (change.sync) to a Sink. It
// imports internal/event only. Its lifecycle (Start, Stop) belongs to serve;
// the pipeline owns the Sink. Nothing here ever blocks or fails a session: a
// missing, slow, failing or unreadable CLI becomes an "unavailable" status
// with a reason, never an error.
//
// The files: decode.go (lenient JSON decoders), stages.go (artifact graph to
// stage status), version.go (tested range and notice), runner.go (bounded,
// shell-free CLI runner), archive.go (archive directory names), poller.go
// (cadence, diff, emission).
package openspec
