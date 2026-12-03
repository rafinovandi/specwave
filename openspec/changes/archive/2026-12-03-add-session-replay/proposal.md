# Proposal

## Why

Trainers want to replay a known-good run at their own pace, pause on an interesting hand-off, and scrub back (TRD G5, FR-72). Because the screen is a pure fold over the log (ARCHITECTURE §1 principle 2), replay is a third driver of the same store, not a new renderer.

## What Changes

- Add `web/src/state/replay.ts`: drives the store from a recorded event list at 1×, 2×, 4×, 8×, with play, pause, step, and scrub.
- Add replay controls to the dashboard when the source is a recording.
- Add `specwave replay <events.jsonl> [--speed n]` which serves a recorded session read-only.
- Guarantee the replayed final state equals the live final state for the same log.

## Capabilities

### New Capabilities
- `session-replay`: playing back a recorded event log through the dashboard with speed, pause, and scrub controls.

### Modified Capabilities
- None.

## Impact

- **Owner:** `specwave-frontend`; CLI serve mode with `specwave-go-backend`; Playwright flow with `specwave-qa-engineer`.
- **Depends on:** `add-ui-live-state` (not yet archived).
- **Covers:** FR-72, FR-43 (reduced motion during replay), FR-84, FR-85; TRD §4.5, §7.1 `specwave replay`; ARCHITECTURE §12.
- **Paths:** `web/src/state/replay.ts`, `web/src/components/ReplayControls.tsx`, `web/src/i18n/{en,id}.json`, `cmd/specwave/` (replay command), `internal/api/` (read-only mode), `testdata/sessions/`, `web/e2e/specs/add-session-replay.spec.ts`.
- **SEC:** no — read-only playback; the read-only rejection is checked in stage 5 by `specwave-qa-engineer`.
- **Docs:** TRD §4.5 and §7.1 `specwave replay` (verify), §7.2 (read-only replay note); ARCHITECTURE §8 (replay mode, 409 on mutating routes), §12 replay driver, §16 (ADR-058).
- **User decisions (2026-12-01, recorded at stage 1):** (1) In replay mode `POST /v1/approvals/{id}/decision`, `POST`/`DELETE /v1/agents/{id}/notes…` and `PUT`/`DELETE /v1/agents/{id}/pause` answer 409 with a read-only message (`{"error":"read-only replay"}`, after the token check). (2) The recording reaches the browser through the existing `GET /v1/stream`: in replay mode it sends every event of the file as a `crew` message from the start (no 10,000-event behind limit, no resync) and then closes; no new route; the link printed by `specwave replay` carries `#token=…&replay=<speed>`. Recorded as ADR-058 in ARCHITECTURE §16, with a replay-mode note in TRD §7.2.
- **Out of scope:** export packaging (`add-html-export`); the bundled demo session (`add-demo-session`); editing or trimming recordings; server-side replay into another session's live clients.
