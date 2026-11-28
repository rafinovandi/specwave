# Proposal

## Why

The dashboard shell (`add-web-ui-shell`) renders static regions, and the server now exposes `/v1/state` and `/v1/stream` (`add-state-stream-api`). The browser needs one client-side state store that folds CrewEvents with the same rules as the Go projector, so live view, replay, and export share one code path (ARCHITECTURE §1 principle 2, §12).

## What Changes

- Add a TypeScript reducer that applies CrewEvents to a `State` mirroring `project.Apply`.
- Add a stream client: `EventSource` on `/v1/stream?token=`, initial snapshot from `/v1/state`, resume with `Last-Event-ID`, resync on drop.
- Add a live connection indicator (connected / reconnecting / offline) with word and icon.
- Run the shared golden sessions in `testdata/sessions` against the TypeScript reducer to prove parity with Go.
- Read the token from the URL fragment, keep it in memory only, and strip it from the address bar.

## Capabilities

### New Capabilities
- `dashboard-live-state`: browser-side state store, event stream connection, resync, and connection status for the dashboard.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 15, wave 2 (M2), capability `dashboard-live-state`.
- **Owner sub-agent:** `specwave-frontend` (parity golden runner reviewed by `specwave-qa-engineer`).
- **Depends on:** `add-web-ui-shell` (not yet archived), `add-state-stream-api` (not yet archived); golden sessions from `add-state-projector` (not yet archived).
- **Covers:** FR-83, G3, NFR-01 (event-to-pixel < 1 s), SEC-02 (token handling in the browser), ARCHITECTURE §12 "One reducer, three drivers" and "Reducer parity".
- **Affected paths:** `web/src/state/types.ts`, `web/src/state/store.ts`, `web/src/state/stream.ts`, `web/src/components/ConnectionIndicator.tsx`, `web/src/i18n/en.json`, `testdata/sessions/*.events.jsonl` (read only), `web/test/parity.test.ts`, `web/e2e/specs/add-ui-live-state.spec.ts`.
- **SEC:** yes — the change handles the session token in the browser (auth, SEC-02). The ROADMAP row does not carry the SEC marker; the docs-keeper should add it.
- **Docs:** ARCHITECTURE §12 (frontend tree: add `state/types.ts` and `components/ConnectionIndicator.tsx`; state the per-frame batching and resync rule); `.claude/skills/specwave-design-system` (add the connection status words `connected`, `reconnecting`, `offline`); `.claude/skills/specwave-event-model` (parity rule, confirm the TS test path). TRD, RESEARCH, LOGO, README, CLAUDE.md: none (to verify by docs-keeper).
- **Non-TRD additions:** none. Stripping the token from the address bar is how this change meets SEC-02.
- **Out of scope:** rendering panels (`add-crew-canvas`, `add-message-stream`, `add-stage-pipeline-ui`), the replay driver (`add-session-replay`), the export bootstrap (`add-html-export`), and i18n `id` strings (`add-ui-i18n`).
