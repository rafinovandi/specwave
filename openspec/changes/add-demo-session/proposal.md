# Proposal

## Why

The presenter persona needs a known-good run to show without a live agent, and the release gate requires the demo to replay identically on all five platforms (TRD §11, G5). FR-73 makes a bundled demo session a P0 requirement.

## What Changes

- Add a curated demo session (`testdata/sessions/demo.events.jsonl`), assembled from recorded Claude Code hook payloads (user decision 2026-12-02, Impact), with an orchestrator, a parallel fan-out of sub-agents, briefs, reports, a relay, stage transitions from explore to archive, context usage, and one approval request with its decision.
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
- **Depends on:** `add-approval-broker` (archived 2026-12-01), `add-session-replay` (merged #45, not archived; taken as in flight by the workflow that applies this change)
- **Covers:** FR-73, G5, TRD §11 release gate (demo replays identically), and step 6 of `scripts/install-test.sh` with the release-tag `SPECWAVE_REQUIRE_DEMO=1` check, moved here from `add-release-pipeline` (user decision 2026-11-30, ROADMAP row 31)
- **User decision (2026-12-02, option (a)):** the demo session is assembled from the recorded Claude Code 2.1.332 hook payloads with synthetic content and run through the real adapter, enrichers, OpenSpec poller, approval broker, and redactor (`TestDemoSession`), instead of a live recording, which the apply workflow cannot make. A real recording can later replace the payload sequence without changing the conversion, the embedding, the tests, or the install check. Design decision 1 and task 2.1 are amended to match.
- **Affected paths:** `testdata/sessions/demo.events.jsonl`, `testdata/sessions/demo.expected.json`, `testdata/sessions/raw/demo.hooks.jsonl`, `internal/api/demo_session_test.go` (the generator), `internal/demo/` (new: the `go:embed` copy of the log), `cmd/specwave/` (`demo` command, `--demo`, `serve --demo`, the shared `serveRecording`), the golden loaders in `internal/project` and `web/src/test/goldens.ts`, `scripts/demo-check.sh` (new), `scripts/install-test.sh` step 6, `scripts/npm-install-test.sh` step 7, `.github/workflows/ci.yml` (`demo-fold` job), `.gitattributes`; `web/src/state/replay.ts` is a consumer only
- **Dependencies:** none new.
- **SEC:** no. The demo serves the API in read-only mode; mutating routes answer `409` like any replay (`add-session-replay`).
- **Docs:** TRD §4.1 (`npx specwave --demo`), TRD §7.1 (`specwave demo`), TRD §11 (the install row's "lands with `add-demo-session`"), ARCHITECTURE §4 (new `internal/demo`), ARCHITECTURE §8 (decision, note and pause return `409` in demo and replay mode), ARCHITECTURE §12 (demo as a replay driver input), ARCHITECTURE §14 (the install matrix's demo step), `docs/RELEASING.md` (release gate step 4: "fails until `add-demo-session` lands"), README install section, CLAUDE.md (current state: the `demo` command and `internal/demo`). `.claude/skills/specwave-event-model` (demo joins the golden set).
- **Out of scope:** the replay engine and its controls (`add-session-replay`), the install matrix itself (`add-release-pipeline`; this change wires only its step 6 and the `SPECWAVE_REQUIRE_DEMO=1` check), the HTML export (`add-html-export`).
