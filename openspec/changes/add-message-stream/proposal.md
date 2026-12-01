# Proposal

## Why

Viewers cannot see what the orchestrator and sub-agents told each other (TRD §1.1). The projection now holds classified messages (`brief`, `report`, `relay`, `followup`, `resume`, `error`) from `add-parent-correlation`; the dashboard needs a readable stream and a visual hand-off on the crew wires.

## What Changes

- Add `MessageStream`: per-change list, newest first, at most 150 messages in the DOM.
- Each message shows kind (word + icon), sender, receiver, time, and the truncated body as text.
- Animate a spark along the wire from sender to receiver when a message arrives; clicking a message replays it.
- Queue simultaneous hand-offs so they play in sequence; honour `prefers-reduced-motion` by skipping motion and announcing via `aria-live`.

## Capabilities

### New Capabilities
- `message-stream`: per-change list of inter-agent messages and the hand-off animation on the crew canvas.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 17, wave 2 (M2), capability `message-stream`.
- **Owner sub-agent:** `specwave-frontend`.
- **Depends on:** `add-parent-correlation` (not yet archived), `add-ui-live-state` (not yet archived); uses the crew wires from `add-crew-canvas` (not yet archived) when present.
- **Covers:** FR-42, FR-43, FR-44 (display of truncated body), FR-85, SEC-09, NFR-09.
- **Affected paths:** `web/src/components/MessageStream.tsx`, `web/src/components/HandoffSpark.tsx`, `web/src/components/stream.css`, `web/src/components/messageIcons.tsx`, `web/src/components/messageText.ts`, `web/src/state/handoffQueue.ts`, `web/src/state/messages.ts`, `web/src/state/wireGeometry.ts`, `web/src/i18n/{en,id}.json`, `web/src/test/messages.ts`, component tests beside the sources, `web/e2e/specs/add-message-stream.spec.ts` with its `web/e2e/playwright.add-message-stream.config.ts` and `web/e2e/add-message-stream.setup.ts`.
- **SEC:** no — read-only rendering; SEC-09 text-only rendering is covered by the spec and the stage 5 gate.
- **Docs:** ARCHITECTURE §12 (frontend tree: add `HandoffSpark.tsx`, `state/handoffQueue.ts`; Motion bullet: pending hand-off cap of 20). TRD, RESEARCH, LOGO, README, CLAUDE.md, `.claude/skills/specwave-*`: none (to verify by docs-keeper).
- **Non-TRD additions:** none. The 20-item pending cap refines FR-43 and is recorded in ARCHITECTURE §12.
- **Out of scope:** message classification (`add-parent-correlation`), the crew wires and card layout (`add-crew-canvas`), search and agent filters (v0.3), full bodies from the log (never in the projection, FR-44).
