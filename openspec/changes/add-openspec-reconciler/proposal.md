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

## Capabilities

### New Capabilities
- `openspec-reconciliation`: authoritative per-change stage status, task progress, and archive state read from the OpenSpec CLI.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 19, wave 3 (M3), capability `openspec-reconciliation`.
- **Owner sub-agent:** `specwave-openspec-integration`; `specwave-go-backend` owns the `change.sync` fold in `internal/project/`; `specwave-frontend` mirrors it in `web/src/state/store.ts`.
- **Depends on:** `add-stage-detection` (not yet archived); `add-config-loading` (not yet archived) for `openspec.poll_seconds`.
- **Covers:** FR-22, FR-23 (data), FR-24, FR-25 (data), FR-26, G2, ADR-009, ARCHITECTURE §7.1 (priorities 1 and 4), §15 failure modes.
- **Affected paths:** `internal/enrich/openspec/`, `internal/project/` (change.sync fold), `web/src/state/store.ts` (mirror), `testdata/openspec/<version>/cli/*.json` (1.17.x and 2.2.x), `testdata/sessions/reconcile-*.events.jsonl` + golden state.
- **SEC:** no — spawns only the user's own `openspec` binary with fixed arguments in the session `cwd`; no hook response, auth, or interaction path changes.
- **Docs:** ARCHITECTURE §7.1 (diff-before-emit, archive detection by directory listing, `openspec --version` check), §15 (OpenSpec missing, error, unknown-version rows match), §6 projection (session OpenSpec notice fields); RESEARCH §2 (observed 2.2.0 JSON shapes → **[verified]** with date) and §4.4 lesson; TRD FR-26 (notice wording); `.claude/skills/specwave-openspec-contract` (add `openspec --version`, fixture path `testdata/openspec/<version>/cli/`). LOGO, README, CLAUDE.md: none (to verify by docs-keeper).
- **Non-TRD additions — needs user confirmation:** the version check runs `openspec --version`, which is plain-text CLI output, not `--json`. ADR-009 says state is read only through `--json`; FR-26 needs the version. Pending the user's answer, the plan treats the version string as metadata (not OpenSpec state) and records an ADR-009 clarification row in ARCHITECTURE §16. Also adds OpenSpec-unavailable reason and version-notice fields to the session projection (additive).
- **Out of scope:** skill and Bash stage signals (`add-stage-detection`), pipeline and notice display (`add-stage-pipeline-ui`), board lanes (`add-change-board`), custom schemas and `--store` (v0.3).
