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
- **Affected paths:** `web/src/components/StagePipeline.tsx`, `web/src/components/ChangeSwitcher.tsx`, `web/src/state/selection.ts`, `web/src/i18n/en.json`, `web/test/`, `web/e2e/specs/add-stage-pipeline-ui.spec.ts`.
- **SEC:** no — read-only rendering of the projection.
- **Docs:** ARCHITECTURE §12 (frontend tree: add `state/selection.ts`; selection model shared by pipeline, canvas, stream). TRD, RESEARCH, LOGO, README, CLAUDE.md, `.claude/skills/specwave-*`: none (to verify by docs-keeper).
- **Non-TRD additions:** none.
- **Out of scope:** the all-changes board (`add-change-board`), stage computation (`add-openspec-reconciler`), `id` translations (`add-ui-i18n`), custom schema stages (v0.3).
