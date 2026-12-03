# Proposal

## Why

The dashboard shell (`add-web-ui-shell`) renders static regions, and the server now exposes `/v1/state` and `/v1/stream` (`add-state-stream-api`). The browser needs one client-side state store that folds CrewEvents with the same rules as the Go projector, so live view, replay, and export share one code path (ARCHITECTURE §1 principle 2, §12).

## What Changes

- Add a TypeScript reducer that applies CrewEvents to a `State` mirroring `project.Apply`.
- Add a stream client: initial snapshot from `/v1/state`, then `/v1/stream` read with `fetch` (bearer header, `Last-Event-ID` set to the snapshot's cursor; not `EventSource`, see design and ADR-052), reconnect with backoff, resync on a `resync` event or a gap.
- Add a live connection indicator (connected / reconnecting / offline) with word and icon.
- Run the shared golden sessions in `testdata/sessions` against the TypeScript reducer to prove parity with Go, and add one golden, `utf8-replacement`, for lone surrogates and invalid UTF-8 (hand-written log, state written by the projector's `-update`).
- Read the token from the URL fragment, keep it in memory only, and strip it from the address bar.

## Capabilities

### New Capabilities
- `dashboard-live-state`: browser-side state store, event stream connection, resync, and connection status for the dashboard.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 15, wave 2 (M2), capability `dashboard-live-state`.
- **Owner sub-agent:** `specwave-frontend` (parity golden runner reviewed by `specwave-qa-engineer`).
- **Depends on:** `add-web-ui-shell` and `add-state-projector` (merged; the golden sessions and their README rule table come from it), `add-state-stream-api` (built in parallel; this client is tested against a fake server and the real routes are an open seam check).
- **Covers:** FR-83, G3, NFR-01 (event-to-pixel < 1 s), SEC-02 (token handling in the browser), ARCHITECTURE §12 "One reducer, three drivers" and "Reducer parity".
- **Affected paths:** `web/src/state/` (`types.ts`, `text.ts`, `store.ts`, `sse.ts`, `stream.ts`, `token.ts`, `observable.ts`, `hooks.ts`, `live.ts`, tests and `fake-server.ts`), `web/src/components/ConnectionIndicator.tsx` and `connection.css`, `Header.tsx`, `main.tsx`, `web/src/i18n/{en,id}.json`, `testdata/sessions/utf8-replacement.*` (new golden), `testdata/sessions/*` (otherwise read only), `web/src/state/parity.test.ts` (under `src/` because Vitest's `include` is `src/**`), `web/e2e/specs/add-ui-live-state.spec.ts`, and the shell's keyboard tests, whose first Tab stop is now the indicator.
- **SEC:** yes — the change handles the session token in the browser (auth, SEC-02). The ROADMAP row does not carry the SEC marker; the docs-keeper should add it.
- **Docs:** ARCHITECTURE §12 (frontend tree: add `state/types.ts` and `components/ConnectionIndicator.tsx`; state the per-frame batching and resync rule), §6 golden count, §16 ADR-052; `.claude/skills/specwave-design-system` (add the connection status words `connected`, `reconnecting`, `offline`); `.claude/skills/specwave-event-model` (parity rule, confirm the TS test path). TRD, RESEARCH, LOGO, README, CLAUDE.md: none (to verify by docs-keeper).
- **Non-TRD additions:** none. Stripping the token from the address bar is how this change meets SEC-02.
- **Out of scope:** rendering panels (`add-crew-canvas`, `add-message-stream`, `add-stage-pipeline-ui`), the replay driver (`add-session-replay`), the export bootstrap (`add-html-export`), and i18n `id` strings (`add-ui-i18n`).
