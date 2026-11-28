# Proposal

## Why

The steering queue and soft pause (`add-steering-queue`, `add-soft-pause`) exist on the server, but a person needs to type a note, see whether it reached the agent, and pause or resume from the agent's detail panel (TRD §4.4, G7).

## What Changes

- Add `SteerComposer` to the agent detail panel: a note box (≤2,000 chars) and a pause/resume toggle.
- Show each note's state on the card and in the panel: queued, delivered with time, expired, withdrawn.
- Allow withdrawing a still-queued note.
- When a note expires, tell the user and offer to resend it to the orchestrator as a new note they confirm.
- When `interaction.steer` is off or the server is unreachable, disable the composer and say why.
- Label relay delivery mode when notes go through the orchestrator.

## Capabilities

### New Capabilities
- `steer-composer`: the dashboard surface for writing, tracking, and withdrawing notes and for pausing one agent.

### Modified Capabilities
- None.

## Impact

- **Owner:** `specwave-frontend`; Playwright + axe flow with `specwave-qa-engineer`.
- **Depends on:** `add-crew-canvas` (not yet archived), `add-steering-queue` (not yet archived), `add-soft-pause` (not yet archived).
- **Covers:** FR-6A, FR-80 (composer), FR-84, FR-85, NFR-09, SEC-09, SEC-11 (UI side); ARCHITECTURE §12, §15.
- **Paths:** `web/src/components/SteerComposer.tsx`, `web/src/components/AgentCard.tsx` (note and pause badges), `web/src/state/store.ts` (notes, paused), `web/src/i18n/{en,id}.json`, `testdata/sessions/` (parity), `web/e2e/specs/add-steer-composer-ui.spec.ts`.
- **SEC:** no — UI only; the notes and pause routes are SEC-reviewed in `add-steering-queue` and `add-soft-pause`. The SEC-11 "only what the user typed" rule is checked in stage 5 by `specwave-qa-engineer`.
- **Docs:** TRD §4.4 step 4 contradicts ARCHITECTURE §7.5/§15 ("returned to the orchestrator's queue" vs "UI offers to resend"); this change resolves it in favour of the user-confirmed resend (SEC-11) and amends TRD §4.4. ARCHITECTURE §12 (`SteerComposer.tsx`, verify).
- **Out of scope:** server queue, delivery and pause logic (`add-steering-queue`, `add-soft-pause`); rich text or attachments; broadcasting one note to many agents.
