# Proposal

## Why

Inferred stage signals (`add-stage-detection`) are fast but can be wrong. TRD G2 requires stage status to come from OpenSpec's own CLI output; FR-22 makes the CLI the source of truth whenever it disagrees with inference. Archive completion and task progress also only come reliably from the CLI and the archive folder.

## What Changes

- Add an OpenSpec poller that runs `openspec status --all --json` and `openspec list --json` and emits `change.sync` events with the artifact graph and `completedTasks` / `totalTasks`.
- Run it immediately on reconcile requests and every `openspec.poll_seconds` (default 5) while the session had activity in the last 60 s; 3 s timeout; skip a cycle while one is running.
- Detect a change folder appearing under `openspec/changes/archive/` and mark the change archived.
- Compute per-stage status from the artifact graph (`done`, `running`, `blocked`, `queued`, `failed`).
- When OpenSpec is missing or errors, record why and keep the rest of the dashboard working.
- Accept any OpenSpec version from 1.11 through 2.x; unknown versions proceed with a notice.
- Fold `change.sync` and `stage.enter` / `stage.exit` in the projector (Go; the TypeScript mirror is task 2.4 of `add-ui-live-state`): CLI status wins over inferred stage events (moved here from `add-stage-detection` by the orchestrator, 2026-11-30), and add the session `openspec` status (availability reason, version, notice) to the projection.

## Capabilities

### New Capabilities
- `openspec-reconciliation`: authoritative per-change stage status, task progress, and archive state read from the OpenSpec CLI.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 19, wave 3 (M3), capability `openspec-reconciliation`.
- **Owner sub-agent:** `specwave-openspec-integration`; `specwave-go-backend` owns the `change.sync` fold in `internal/project/`; `specwave-frontend` mirrors it in `web/src/state/store.ts`.
- **Depends on:** `add-stage-detection` (in flight; stage 1 and 2 done, contract agreed 2026-11-30, see design); `add-config-loading` (archived) for `openspec.poll_seconds`; `add-state-projector` (archived) for the fold; `add-hook-ingest` (merged) owns the pipeline; this change wires the poller into it (`internal/api/openspec.go`, `serve`).
- **Covers:** FR-22, FR-23 (data), FR-24, FR-25 (data), FR-26, G2, ADR-009, ARCHITECTURE §7.1 (priorities 1 and 4), §15 failure modes.
- **Affected paths:** `internal/enrich/openspec/`, `internal/api/openspec.go`, `internal/api/ingest.go`, `internal/api/load_test.go`, `cmd/specwave/ingest.go`, `internal/project/` (change.sync and stage.* folds, `openspec` status), `web/src/state/store.ts` (the mirror is `add-ui-live-state`'s, not this change's), `testdata/openspec/<version>/cli/` (recorded from the real CLI: 1.11.0, 1.17.0, 2.2.0), `testdata/sessions/reconcile-*.events.jsonl` + golden state (and the existing goldens, which gain the `openspec` field), `testdata/sessions/README.md` rule table.
- **SEC:** no — spawns only the user's own `openspec` binary with fixed arguments in the session `cwd`; no hook response, auth, or interaction path changes.
- **Docs:** ARCHITECTURE §5 (`change.sync` payload keys), §7.1 (diff-before-emit, archive detection by directory listing, `openspec --version` check, priority 4 produces `change.sync` rather than `stage.exit`), §6 projection (`openspec` status, `change.sync` and `stage.*` folds, golden count), §15 (OpenSpec missing, error, unknown-version rows match), §16 ADR-047 (version string as metadata); RESEARCH §2 (observed 2.2.0 JSON shapes → **[verified]** with date) and §4.4 lesson; TRD FR-26 (notice wording); `.claude/skills/specwave-openspec-contract` (add `openspec --version`, fixture path `testdata/openspec/<version>/cli/`). LOGO, README, CLAUDE.md: none (to verify by docs-keeper).
- **Non-TRD additions — confirmed by the user 2026-12-01:** the version check runs `openspec --version`, which is plain-text CLI output, not `--json`. ADR-009 says state is read only through `--json`; FR-26 needs the version. The user accepted treating the version string as metadata (not OpenSpec state) with an ADR-009 clarification row in ARCHITECTURE §16 (ADR-047). Also adds the `openspec` object (state, reason, version, notice) to the session projection: additive in meaning but every `State` JSON document gains the field, so all golden states change and the TypeScript reducer must add it. The user also accepted the FR-22, FR-24, FR-25 and FR-26 wording, TRD R12 and the FR-22 "5 s plus about 0.1 s" note on 2026-12-01.
- **Out of scope:** skill and Bash stage signals (`add-stage-detection`), pipeline and notice display (`add-stage-pipeline-ui`), board lanes (`add-change-board`), custom schemas and `--store` (v0.3).
