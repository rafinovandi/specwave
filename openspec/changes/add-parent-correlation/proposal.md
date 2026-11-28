# Proposal

## Why

Hooks carry no parent id (RESEARCH §5.2, Claude Code #100198), yet the crew tree and the brief/report flow are the core of the dashboard. The correlator infers who spawned whom and derives the inter-agent messages from spawn tool calls (ARCHITECTURE §7.2).

## What Changes

- Add a correlation enricher that records spawn intents from `tool.pre` of the `Agent`/`Task` tool and matches them to `agent.spawn`.
- Match preference: explicit `tool_use_id` → prompt hash → oldest intent of the same type; mark links `explicit`, `inferred`, or `unknown`.
- Emit `msg.brief` on match and `msg.report` on the spawn tool's `tool.post`; emit `msg.error` on `tool.fail`.
- Classify `msg.relay` (orchestrator brief quoting a recent report), `msg.followup`, and `msg.resume`.
- Drop unmatched intents after 60 s with a `note`; attach unmatched agents to `main` with `parent_source: "unknown"`.
- Group repeated runs of the same role under one projected agent with a run count (FR-32).
- Project parent links and messages in `State`.

## Capabilities

### New Capabilities
- `crew-correlation`: inference of sub-agent parentage and derivation and classification of inter-agent messages from tool and lifecycle events.

### Modified Capabilities

## Impact

- **Owner sub-agent:** `specwave-go-backend`; fan-out fixtures with `specwave-qa-engineer`; Agent/Task payload contract check by `specwave-harness-adapter`
- **Depends on:** `add-state-projector`, `add-hook-ingest` (none archived yet)
- **Covers:** FR-31, FR-32, FR-40, FR-41, R2, ARCHITECTURE §7.2, TRD §11 correlation tests
- **Paths:** `internal/enrich/correlate/`, `internal/project/` (handlers), `testdata/sessions/` (fan-out goldens)
- **SEC:** no.
- **Docs:** ARCHITECTURE §7.2 (match rules, run-grouping key), ARCHITECTURE §5 (msg kinds: verify), RESEARCH §5.2 and §9 (record the fan-out accuracy result with a **[verified]** tag), TRD R2 (update with the measured result), `.claude/skills/specwave-event-model` (verify).
- **Non-TRD additions:** none.
- **Out of scope:** OTel `parent_agent_id` receiver (v0.2), crew wires and dashed links (`add-crew-canvas`), message stream view and animation (`add-message-stream`), TypeScript reducer handlers (`add-ui-live-state` mirrors via golden files).
