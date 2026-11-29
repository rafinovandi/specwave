# Proposal

## Why

The event log is Specwave's system of record (ARCHITECTURE §1 principle 2). Live view, replay, and export all fold the same append-only log, so it must exist, survive crashes, and be recoverable before ingest (change `add-hook-ingest`) can acknowledge hooks (FR-11).

## What Changes

- Add a per-session append-only JSONL store at `<store.dir>/sessions/<session_id>/events.jsonl`, one `CrewEvent` per line.
- Batch fsync every 100 ms or 256 events, whichever comes first (NFR-06).
- Recover on start: replay the log in order and discard a torn final line.
- Maintain `meta.json` per session (harness, versions, first/last timestamp, event count).
- Prune sessions older than 30 days at start unless `store.keep` is set.
- Create directories `0700` and files `0600` (SEC-05).
- Expose session listing and ordered read-after-id for later SSE resume.

## Capabilities

### New Capabilities
- `event-store`: durable, append-only, per-session storage of CrewEvents with recovery, retention, and ordered reads.

### Modified Capabilities

## Impact

- **Owner sub-agent:** `specwave-go-backend`; golden fixtures with `specwave-qa-engineer`
- **Depends on:** `add-crewevent-schema` (not yet archived)
- **Covers:** FR-11, NFR-06, NFR-02 (100k events per session), NFR-05 (degraded mode), SEC-05, TRD §8 retention, TRD §7.2 session listing
- **Paths:** `internal/store/`, `testdata/sessions/`
- **SEC:** no (not in the SEC list of the proposal rule); SEC-05 file modes are still checked by the stage 5 security review because the change is high risk.
- **Docs:** ARCHITECTURE §9 (on-disk layout, recovery, retention: verify matches), ARCHITECTURE §15 (event log unwritable: degraded flag), TRD §8 (retention), TRD §7.3 (config table lacks `store.keep`, which TRD §8 already names: add the row), `.claude/skills/specwave-event-model` Storage section (verify).
- **Non-TRD additions:** none. `store.keep` is named in TRD §8 but missing from TRD §7.3; the docs task closes the gap.
- **Out of scope:** writing from hooks (`add-hook-ingest`), SSE resume endpoint (`add-state-stream-api`), content masking (`add-secret-redaction`), export (`add-html-export`), SQLite index (v0.3).
- **Downstream:** `add-hook-ingest` writes through it; `add-state-stream-api` reads after an id; `add-html-export` reads whole sessions.
