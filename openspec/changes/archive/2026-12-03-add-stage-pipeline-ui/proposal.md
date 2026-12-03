# Proposal

## Why

The projection now carries authoritative per-change stage status and task progress (`add-openspec-reconciler`). Viewers need to see, for the change they are watching, where it is in explore → archive and switch between changes (TRD §1.1, FR-23).

## What Changes

- Add `StagePipeline`: the eight stages (`explore`, `propose`, `specs`, `design`, `tasks`, `apply`, `verify`, `archive`) for the selected change, each with status word + icon, current stage highlighted, and `completedTasks / totalTasks` on `apply`.
- Add `ChangeSwitcher`: list of changes with counts (active, archived) and per-change current stage; selecting one scopes the pipeline, crew canvas, and message stream.
- Show an explanatory notice instead of the pipeline when OpenSpec is unavailable, and a non-blocking notice for unknown OpenSpec versions.

## Capabilities

### New Capabilities
- `stage-pipeline-view`: per-change stage pipeline display and change selection on the dashboard.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 20, wave 3 (M3), capability `stage-pipeline-view`.
- **Owner sub-agent:** `specwave-frontend`.
- **Depends on:** `add-ui-live-state` (not yet archived), `add-openspec-reconciler` (not yet archived); reuses `StatusBadge` from `add-crew-canvas` (not yet archived) or introduces it with the same API.
- **Covers:** FR-23, FR-25 (notice), FR-26 (notice display), FR-80 (pipeline and switcher regions), FR-84, FR-85, NFR-09.
- **Affected paths:** `web/src/components/StagePipeline.tsx`, `web/src/components/ChangeSwitcher.tsx`, `web/src/state/selection.ts`, `web/src/components/OpenSpecNotice.tsx`, `web/src/components/pipeline.css`, `web/src/components/CrewCanvas.tsx`, `web/src/components/MessageStream.tsx`, `web/src/state/messages.ts`, `web/src/i18n/en.json`, `web/src/i18n/id.json`, `web/src/test/stages.ts`, `web/scripts/notice-contrast.test.mjs`, `web/e2e/specs/add-stage-pipeline-ui.spec.ts` (plus its config and setup), the `add-crew-canvas`, `add-message-stream`, and `add-ui-i18n` e2e specs.
- **SEC:** no — read-only rendering of the projection.
- **Docs:** ARCHITECTURE §12 (frontend tree: add `state/selection.ts`; selection model shared by pipeline, canvas, stream). TRD, RESEARCH, LOGO, README, CLAUDE.md, `.claude/skills/specwave-*`: none (to verify by docs-keeper).
- **User decision 2026-12-02 (option a):** agents and messages with no change stay visible under every selected change (frontend only: `scopeToChange`, the stream's `listMessages`). The server gives a change only to the agent that sets off a stage signal (in practice `main`), so a real session's sub-agents and messages are Unassigned and would otherwise show only under "Unassigned". This amends the merged `add-message-stream` scenario "Change selected" (its delta spec now lists the change's messages together with the unassigned ones) and moves the `add-crew-canvas` e2e card count (`AUTH_CARDS` 11 to 12). No projection, Go, or golden change.
- **Non-TRD additions:** none.
- **Out of scope:** the all-changes board (`add-change-board`), stage computation (`add-openspec-reconciler`), `id` translations (`add-ui-i18n`), custom schema stages (v0.3).
