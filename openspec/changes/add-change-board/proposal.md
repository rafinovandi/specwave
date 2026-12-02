# Proposal

## Why

A tech lead running several changes needs one overview of every change and its progress before drilling into a crew (TRD §1.5). RESEARCH §4.5 adopts OpenSpecUI's change board for v0.1 because the data already arrives through `openspec list --json`.

## What Changes

- Add an "All changes" view with four lanes: **No tasks**, **In progress**, **Complete**, **Archived**.
- Each change card shows id, title when known, current stage, task progress bar with `completedTasks / totalTasks`, and the number of active agents.
- Lane counts and progress come only from the reconciled CLI data in the projection.
- Selecting a change card opens that change's crew view (pipeline, canvas, stream).

## Capabilities

### New Capabilities
- `change-board`: overview of all OpenSpec changes grouped by phase with task progress, and navigation into a change's crew view.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 21, wave 3 (M3), capability `change-board`.
- **Owner sub-agent:** `specwave-frontend`; `specwave-go-backend` owns the additive `status` field on `Change` in `internal/project/`.
- **Depends on:** `add-stage-pipeline-ui` (not yet archived) for the selection model and switcher; `add-openspec-reconciler` (not yet archived) for `change.sync`.
- **Covers:** FR-74, FR-76, FR-80 (board region), FR-84, FR-85, SEC-09, ADR-014.
- **Affected paths:** `web/src/components/ChangeBoard.tsx`, `web/src/components/ChangeCard.tsx`, `web/src/state/lanes.ts`, `web/src/state/store.ts` (mirror `status`), `web/src/i18n/en.json`, `web/test/`, `web/e2e/specs/add-change-board.spec.ts`, `internal/project/` (additive `Change.Status` from `change.sync`), `internal/enrich/openspec/poller.go` (the poller writes the list entry's `status` word into the per-change `change.sync` payload; it was decoded but never emitted), golden files in `testdata/sessions/` (`reconcile-basic`, `reconcile-hazards`, and a `status` field in every expected state), `testdata/sessions/README.md` rule table, `web/src/state/lanes.ts`, `web/src/state/view.ts`, `web/src/components/ViewToggle.tsx`, `web/src/components/board.css`, `web/src/components/App.tsx` and `Header.tsx` (view toggle and the two views), `web/src/keyboard.test.tsx` and `web/e2e/specs/add-web-ui-shell.spec.ts` (one more tab stop, after the theme toggle).
- **SEC:** no — read-only rendering plus an additive projection field.
- **Docs:** ARCHITECTURE §6 projection model (`Change` gains `Status`), §12 frontend tree (`ChangeCard.tsx`, `state/lanes.ts`; board and crew as two views of one page); `.claude/skills/specwave-event-model` (projection `Change` fields). TRD, RESEARCH, LOGO, README, CLAUDE.md: none (to verify by docs-keeper).
- **Non-TRD additions:** additive `Change.Status` in the projection (from `openspec list --json` `status`) and the matching additive `status` member of the per-change `change.sync` payload (ARCHITECTURE §5 and §7.1 to say so in the Documentation group). No new endpoint, config key, event kind, or CLI command.
- **Out of scope:** stage pipeline and switcher (`add-stage-pipeline-ui`), worktree labels (`add-worktree-labels`), editing changes or running OpenSpec actions (TRD §1.4), multi-repo boards and search (v0.3).
