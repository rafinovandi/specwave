# Proposal

## Why

Presenters and trainers need to share a run with people who were not watching, and replay it offline (TRD G5, persona "Presenter / trainer"). A share must not leak prompts or tool output by accident, so exports are redacted by default (FR-71, ADR-008).

## What Changes

- Add `specwave export [--session <id|latest>] [-o file] [--include-content]`.
- Add `GET /v1/export?session=&content=0|1` (token-gated).
- Produce one self-contained HTML file (UI bundle + inlined events) plus an `events.jsonl` next to it.
- Default export keeps tool names, paths, stages, timings, and token counts only; prompts, tool input, tool output, and message bodies require `--include-content`.
- The exported page opens from `file://` with no network and drives the shared store through the replay driver.

## Capabilities

### New Capabilities
- `session-export`: turning a recorded session into a portable, redacted-by-default HTML file and event log.

### Modified Capabilities
- None.

## Impact

- **Owner:** `specwave-go-backend` (export assembly) with `specwave-frontend` (export entry of the UI bundle); offline Playwright check with `specwave-qa-engineer`.
- **Depends on:** `add-ui-live-state` (merged, not yet archived), `add-secret-redaction` (archived). Uses the replay driver from `add-session-replay` (merged #45, not yet archived), which is present, so the export opens at the final state with the replay controls.
- **Covers:** FR-70, FR-71, SEC-06, SEC-08, NFR-10; TRD §4.5, §7.1, §7.3 `export.redact`; ARCHITECTURE §8 Others, §12, ADR-008.
- **Paths:** `internal/export/`, `cmd/specwave/` (export command), `internal/api/` (`/v1/export`), `web/` (export build entry), `testdata/sessions/`, `web/e2e/specs/add-html-export.spec.ts`.
- **SEC:** yes — export and redaction. Stage 5 gate by `specwave-qa-engineer` and `specwave-security-reviewer`.
- **Docs:** TRD §4.5, §7.1 `specwave export`, §7.2 `/v1/export`, §7.3 `export.redact` (verify); ARCHITECTURE §8 Others, §11 CSP row, §12 export driver, §16 (new ADR row); README "Replay and export" bullet (verify); `.claude/skills/specwave-design-system` (CSP note for exports).
- **User decision 2026-12-02 (approved; config rule: differs from ARCHITECTURE §11):** the exported page cannot receive HTTP headers from `file://`, so its CSP is a `<meta http-equiv="Content-Security-Policy">` tag that allows exactly one bootstrap script by hash (no `'unsafe-inline'`, no other script source); the served UI keeps `script-src 'self'`. Recorded in ARCHITECTURE §11 (CSP row) and §16 as ADR-061 "Export CSP via meta tag with a script hash", and in the `specwave-design-system` skill.
- **Out of scope:** secret masking itself (`add-secret-redaction`); playback controls (`add-session-replay`); video or GIF export; uploading or hosting exports (NFR-10).
