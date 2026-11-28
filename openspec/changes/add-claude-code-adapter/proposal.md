# Proposal

## Why

Claude Code hook payloads are the only v0.1 input (TRD §3.1). They must become `CrewEvent`s at the edge so nothing downstream knows harness field names (ARCHITECTURE principle 4, TRD §9 harness independence). Unknown events and fields must never cause an error (FR-13).

## What Changes

- `internal/adapter/adapter.go`: the `Adapter` interface from ARCHITECTURE §13 and a registry.
- `internal/adapter/claudecode`: normalization of every FR-10 event to one or more CrewEvents, `agent.id = "main"` for the orchestrator, `agent_id`/`agent_type` for sub-agents.
- Harness version detection on `SessionStart` and a `note` event flagging versions below 2.1.307 (FR-14, TRD §9).
- Content capture: when `store.capture_content` is false, prompt and tool I/O text replaced by hash + length before the event leaves the adapter (ARCHITECTURE §9).
- Recorded fixtures per Claude Code version in `testdata/hooks/claude-code/<version>/`, starting from the payloads captured by the M0 spike.
- `Permission()` and `Decision()` methods are declared but only stubbed here; the approval broker change implements them.

## Capabilities

### New Capabilities
- `claude-code-adapter`: conversion of Claude Code hook payloads into CrewEvents, including version detection, unknown-input handling, and content capture rules.

### Modified Capabilities
<!-- none -->

## Impact

- **Owner sub-agent:** `specwave-harness-adapter`; config wiring reads `store.capture_content` from `add-config-loading`
- **Depends on:** `add-crewevent-schema` (not yet archived); payload samples from `spike-hook-response-scope` (not yet archived); `add-config-loading` for the capture flag (not yet archived)
- **SEC:** no (not SEC-marked in ROADMAP), but risk is high: content capture is a privacy control and the decision stub is a hook-response seam; the security reviewer joins the gate
- **Covers:** FR-10, FR-13, FR-14, NFR-11, TRD §9 harness independence, ARCHITECTURE §9 content capture, §13
- **Affected paths:** `internal/adapter/adapter.go`, `internal/adapter/claudecode/`, `testdata/hooks/claude-code/`
- **Docs:** ARCHITECTURE §13 (interface as shipped, stub behaviour), §9 (capture-off hashing happens in the adapter), §5 (neutral payload keys `tool`, `call_id`, `input`, `output`, `summary`, `prompt_hash`, `prompt_len`); RESEARCH §5.1 (re-verified common fields, dated); TRD §9 (minimum version 2.1.307 enforced as a warning note); new `testdata/hooks/README.md`; `.claude/skills/specwave-hook-contract` (per-event fields as shipped).
- **Non-TRD additions (flagged):** neutral payload key names, `raw_ref` format `hook:<event>#<sha256-prefix>`, the 200-character tool summary, and `testdata/hooks/README.md`. None changes TRD behaviour; ARCHITECTURE §5 must list the keys.
- **Out of scope:** parent inference and brief/report messages (`add-parent-correlation`), stage detection (`add-stage-detection`), approval hold and decision rendering (`add-approval-broker`), steering responses (`add-steering-queue`), worktree mapping (`add-worktree-labels`), the HTTP endpoint (`add-hook-ingest`), secret masking (`add-secret-redaction`).
