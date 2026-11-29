# Proposal

## Why

Everything on screen is a pure fold over the event log (ARCHITECTURE §1 principle 2). The projector turns CrewEvents into the `State` that `/v1/state`, SSE clients, replay, and export all share, so it must exist and be deterministic before any view can be built.

## What Changes

- Add `project.Apply(state, event) state`, a pure function, and `Fold(events)`.
- Define `State` with `session`, `changes`, `agents`, `messages`, `requests`, and `cursor` (ARCHITECTURE §6).
- Apply agent status transitions `queued → running → done / failed`, with `blocked` while an approval is pending (FR-34).
- Keep messages in a bounded ring, newest last; truncate bodies to 2,000 characters (FR-44).
- Ignore unknown kinds without error so older and newer logs stay replayable (NFR-07).
- Add golden-file tests: `testdata/sessions/*.events.jsonl` in, projection JSON out. The same set is later consumed by the TypeScript reducer (`add-ui-live-state`).

## Capabilities

### New Capabilities
- `state-projection`: deterministic derivation of dashboard state from an ordered sequence of CrewEvents.

### Modified Capabilities

## Impact

- **Owner sub-agent:** `specwave-go-backend` (golden set with `specwave-qa-engineer`)
- **Depends on:** `add-crewevent-schema` (not yet archived)
- **Covers:** FR-30 (activity), FR-34, FR-44, FR-72 / TRD §11 (deterministic replay), FR-83 (cursor), NFR-07, NFR-11 (≥80% coverage)
- **Paths:** `internal/project/`, `testdata/sessions/`
- **SEC:** no.
- **Docs:** ARCHITECTURE §6 Projection model (add `truncated` on messages and the 1,000-message ring capacity), ARCHITECTURE §12 (reducer parity rule: verify), `testdata/sessions/README.md` (new: golden format and update command), `.claude/skills/specwave-event-model` Projection and Parity sections (verify).
- **Non-TRD additions:** `truncated: true` message field and a 1,000-message projection ring; both refine FR-44/FR-42 and are recorded in ARCHITECTURE §6.
- **Out of scope:** parent inference and message derivation (`add-parent-correlation`), stage status (`add-openspec-reconciler`), steering note state (`add-steering-queue`), pause (`add-soft-pause`), worktree fields (`add-worktree-labels`), TypeScript reducer (`add-ui-live-state`).
- **Seams for later changes:** correlation, stage, metering, approval, steering, and worktree changes each add their kind handling to `Apply` with new golden files.
