# Proposal

## Why

The headline view of Specwave is the crew: the orchestrator and every sub-agent, who spawned whom, what each is doing, and how much context it has used (TRD §1.1, G3). The projection now carries agents with parents (`add-parent-correlation`) and peak context (`add-context-meter`); the dashboard must draw them.

## What Changes

- Add `CrewCanvas`: orchestrator card at the root, sub-agent cards beneath their parents, SVG wires between them; inferred links dashed.
- Add `AgentCard` with type, model when known, status (word + icon), current activity, and run count for grouped runs.
- Add `StatusBadge` used by every status in the UI.
- Add a peak-context meter on each card against the model's window, with warning at 80% and critical at 95%; hidden when unknown.
- Add an agent detail panel opened from a card: role, parent, timing, tasks, token usage, last messages.
- Group agents with no determinable change under "Unassigned".

## Capabilities

### New Capabilities
- `crew-canvas`: visual tree of the crew with per-agent status, activity, context meter, and detail panel.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 16, wave 2 (M2), capability `crew-canvas`.
- **Owner sub-agent:** `specwave-frontend`.
- **Depends on:** `add-parent-correlation` (not yet archived), `add-context-meter` (not yet archived), `add-ui-live-state` (not yet archived).
- **Covers:** FR-30, FR-32 (display), FR-33, FR-34 (display), FR-35, FR-51, FR-84, FR-85, SEC-09, NFR-09.
- **Affected paths:** `web/src/components/CrewCanvas.tsx`, `AgentCard.tsx`, `StatusBadge.tsx`, `AgentDetail.tsx`, `ContextMeter.tsx`, `web/src/i18n/en.json`, `web/test/`, `web/e2e/specs/add-crew-canvas.spec.ts`.
- **SEC:** no — read-only rendering of the projection; SEC-09 text-only rendering is covered by the spec and the stage 5 gate.
- **Docs:** ARCHITECTURE §12 (frontend tree: add `AgentDetail.tsx`, `ContextMeter.tsx`; tree semantics for the canvas); `.claude/skills/specwave-design-system` (agent status vocabulary includes the `paused` badge used later by `add-soft-pause`; meter levels `warning`/`critical`). TRD, RESEARCH, LOGO, README, CLAUDE.md: none (to verify by docs-keeper).
- **Non-TRD additions:** a `paused` badge state in `StatusBadge`, anticipating FR-6C; no new endpoint, config key, or event kind.
- **Out of scope:** hand-off animation (`add-message-stream`), note composer and pause toggle (`add-steer-composer-ui`), worktree labels (`add-worktree-labels`), stage pipeline (`add-stage-pipeline-ui`).
