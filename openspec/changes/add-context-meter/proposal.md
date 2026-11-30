# Proposal

## Why

Users cannot see how much context each sub-agent consumes (Claude Code #22625). Transcripts already hold per-turn usage, so a tailer can report peak context per agent (ARCHITECTURE §7.3) without any new hook.

## What Changes

- Tail the orchestrator transcript (`transcript_path`) and each sub-agent transcript (`…/subagents/agent-<id>.jsonl`, or the path the adapter reports).
- Compute context per assistant turn as `input_tokens + cache_read_input_tokens + cache_creation_input_tokens`, de-duplicated by message id.
- Emit `usage.tokens` with `context_tokens`, `peak_context_tokens`, and `window` when the peak changes, at most once per second per agent.
- Ship a model → context-window table; unknown models omit `window`.
- On read errors, disable the meter for that agent and mark it unavailable instead of reporting zero (FR-52): a `usage.tokens` with `unavailable: true` and a `reason`, no numbers.
- Confine every transcript read to the harness's transcript root (`~/.claude/projects` for Claude Code): no symlink below the root, regular files owned by the user only, non-blocking open, bounded reads (ARCHITECTURE §7.3 Confinement).
- Project `PeakContext` and `ContextWindow` per agent (fields exist since `add-state-projector`; this change adds the `usage.tokens` rule).

## Capabilities

### New Capabilities
- `context-metering`: per-agent peak context measurement from harness transcripts.

### Modified Capabilities

## Impact

- **Owner sub-agent:** `specwave-go-backend`; transcript usage parser in `internal/adapter/claudecode` by `specwave-harness-adapter`
- **Depends on:** `add-hook-ingest` (merged, #19; built in parallel and accepted in flight by the orchestrator 2026-11-30). After the rebase onto it, this change also wires the tailer into the ingest pipeline: `api.IngestOptions.Transcripts`, `Observe` from the publish step, `Emit` = `pipeline.Submit`, `serve` passing `api.TranscriptFormats` (design.md, Wiring).
- **Covers:** FR-50, FR-52 (FR-51 thresholds are rendered in `add-crew-canvas`), TRD §9 minimum Claude Code 2.1.307
- **Paths:** `internal/enrich/transcript/`, `internal/adapter/claudecode/transcript.go` (usage parser), `internal/api/meter.go` (format injection), `internal/api/ingest.go` and `cmd/specwave/{ingest,serve}.go` (pipeline wiring), `internal/archtest/fields.go` (transcript field names), `internal/project/` (handler), `testdata/transcripts/`, `testdata/sessions/` (new `context-meter` golden; `single-agent`, `tool-activity-order`, `common-fields` states and README rule table)
- **SEC:** no.
- **Docs:** ARCHITECTURE §7.3 (polling tailer, injected parser, confinement as built), ARCHITECTURE §5 (`usage.tokens` payload adds `unavailable`, `reason`), ARCHITECTURE §6 (golden count 26 → 27 after `add-parent-correlation`), ARCHITECTURE §16 (ADR-044: meter unavailability as a `usage.tokens` payload), `testdata/sessions/README.md` (done in stage 1), `.claude/skills/specwave-event-model` (`usage.tokens` rule, 18 sessions), ARCHITECTURE §4 repository layout (add `testdata/transcripts/`), RESEARCH §5.3 (verify transcript path and dedupe claim against fixtures), TRD §9 (verify minimum version), `.claude/skills/specwave-hook-contract` (`agent_transcript_path`: verify).
- **Non-TRD additions:** `testdata/transcripts/` fixture directory, not in ARCHITECTURE §4; added there by the docs task.
- **Harness isolation:** transcript path resolution goes through the adapter's `TranscriptPath`; the record format parser lives behind the adapter boundary.
- **Out of scope:** meter rendering and 80%/95% thresholds (`add-crew-canvas`), cost or spend (TRD §1.4 non-goal), OTel usage (v0.2).
