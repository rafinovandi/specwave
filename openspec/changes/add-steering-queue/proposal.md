# Proposal

## Why

Specwave's differentiator is real-time interaction with the crew (TRD §1.2, G7). A person should be able to send a short note to one running sub-agent and see it delivered, without touching the terminal and without Specwave owning the terminal (ADR-011, ADR-012).

## What Changes

- Add a per-agent note queue on the server, gated by `interaction.steer` (default `false`).
- Add token-gated `POST /v1/agents/{id}/notes` and `DELETE /v1/agents/{id}/notes/{note_id}`.
- Deliver the oldest queued note in the response to that agent's next `PreToolUse` or `PostToolUse` hook as `hookSpecificOutput.additionalContext`, inside a fixed envelope.
- At `SubagentStop` with notes still queued, answer `decision: "block"` with the note as `reason`, at most once per agent.
- When an agent ends, mark its undelivered notes `steer.expired`.
- Emit `steer.queued`, `steer.delivered`, `steer.expired`, `steer.withdrawn` events.
- Delivery target follows the `spike-hook-response-scope` outcome: direct to the sub-agent if the spike confirms `additionalContext` reaches it, otherwise relayed through the orchestrator with the target agent named.

## Capabilities

### New Capabilities
- `agent-steering`: queuing user-typed notes for one agent and delivering them through documented hook responses only.

### Modified Capabilities
- None.

## Impact

- **Owner:** `specwave-go-backend`; hook response rendering with `specwave-harness-adapter`; load test and fake-harness suite with `specwave-qa-engineer`.
- **Depends on:** `spike-hook-response-scope` (not yet archived; its recorded outcome sets the delivery mode), `add-hook-ingest` (not yet archived), `add-api-auth-guard` (not yet archived).
- **Covers:** FR-67, FR-68, FR-69, FR-6A (server side), FR-6B, FR-6D, SEC-11, NFR-01; ARCHITECTURE §7.5, §8 Steering, ADR-012; TRD R7.
- **Paths:** `internal/steer/`, `internal/api/` (notes routes, hook handler lookup), `internal/adapter/claudecode/` (response rendering), `internal/project/` (agent notes), `internal/config/` (`steer.delivery`), `testdata/hooks/claude-code/`, `testdata/sessions/`.
- **SEC:** yes — steering and hook responses. Stage 5 gate by `specwave-qa-engineer` and `specwave-security-reviewer`.
- **Docs:** TRD §5.8 (verify), §7.3 (new `steer.delivery` key), §13 R7 (resolution); ARCHITECTURE §7.5 (delivery mode, open point resolved), §8 Steering (verify), §16 ADR-012 status and a new ADR row; RESEARCH.md §5.8, §9 (read the spike outcome; keep tags); CLAUDE.md steering line; `.claude/skills/specwave-hook-contract` (open points), `.claude/skills/specwave-invariants` (steering gated line).
- **Pending user decision (config rule: non-TRD addition):** new config key `steer.delivery: direct | relay`, default taken from the `spike-hook-response-scope` result. TRD §7.3 has no such key; ARCHITECTURE §7.5 describes relay only as a fallback. Planned ADR row in ARCHITECTURE §16: "ADR-0xx Steering delivery mode set from the M0 spike".
- **Out of scope:** soft pause (`add-soft-pause`); composer UI (`add-steer-composer-ui`); hard stop with `continue: false` (ADR-013, v0.2); secret masking of note text (`add-secret-redaction`).
