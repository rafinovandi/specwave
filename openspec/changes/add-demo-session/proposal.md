# Proposal

## Why

The presenter persona needs a known-good run to show without a live agent, and the release gate requires the demo to replay identically on all five platforms (TRD §11, G5). FR-73 makes a bundled demo session a P0 requirement.

## What Changes

- Add a recorded, curated demo session (`testdata/sessions/demo.events.jsonl`) with an orchestrator, a parallel fan-out of sub-agents, briefs, reports, a relay, stage transitions from explore to archive, context usage, and one approval request with its decision.
- Embed the demo log in the binary.
- Add `specwave demo` and `specwave serve --demo` (also reached through `npx specwave --demo`), which serve the dashboard driven by the replay engine from the embedded log, with no agent, hooks, OpenSpec CLI, or network.
- Use the demo session as the shared golden input for reducer-parity and Playwright tests.

## Capabilities

### New Capabilities
- `demo-session`: the bundled, offline demo session and the commands that serve it.

### Modified Capabilities
- None.

## Impact

- **Owner sub-agent:** `specwave-qa-engineer`
- **Depends on:** `add-approval-broker`, `add-session-replay` (neither archived yet)
- **Covers:** FR-73, G5, TRD §11 release gate (demo replays identically)
- **Affected paths:** `testdata/sessions/demo.events.jsonl`, `testdata/sessions/demo.expected.json`, `cmd/specwave/` (`demo` command, `--demo` flag), `internal/web/` or a new embed in `internal/export/` for the bundled log, `web/src/state/replay.ts` (consumer only)
- **Dependencies:** none new.
- **SEC:** no. The demo serves the API in read-only mode; mutating routes answer `409` like any replay (`add-session-replay`).
- **Docs:** TRD §4.1 (`npx specwave --demo`), TRD §7.1 (`specwave demo`), ARCHITECTURE §8 (decision, note and pause return `409` in demo and replay mode), ARCHITECTURE §12 (demo as a replay driver input), README install section. `.claude/skills/specwave-event-model` (demo joins the golden set).
- **Out of scope:** the replay engine and its controls (`add-session-replay`), the cross-platform install matrix that runs the demo (`add-release-pipeline`), the HTML export (`add-html-export`).
