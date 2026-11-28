# Proposal

## Why

The browser needs a snapshot to start from and a live feed to stay current within 1 s of each event (G3, NFR-01). SSE with `Last-Event-ID` gives one-way streaming with built-in resume (ADR-004), and a slow tab must never stall the pipeline.

## What Changes

- Add `GET /v1/state`: full `State` projection for the current session, `?session=<id>` for another.
- Add `GET /v1/stream`: `text/event-stream`, one `event: crew` message per CrewEvent with `id:` = event ULID, `: ping` every 15 s.
- Resume: on connect with `Last-Event-ID`, replay events after that id from the log, then continue live without gaps or duplicates.
- Add the SSE hub: per-client buffer of 256; a client that falls behind is disconnected and resyncs via `/v1/state`.
- Add `GET /v1/sessions`: recorded sessions with start time, change ids, event counts.
- Track connected viewer count (seam consumed by `add-approval-broker`).
- All three routes require the token (`?token=` accepted on `/v1/stream` only).

## Capabilities

### New Capabilities
- `live-stream-api`: snapshot, live event stream with resume, and session listing for dashboard clients.

### Modified Capabilities

## Impact

- **Owner sub-agent:** `specwave-go-backend`; concurrency and load checks with `specwave-qa-engineer`
- **Depends on:** `add-hook-ingest`, `add-api-auth-guard` (none archived yet)
- **Covers:** G3, NFR-01 (event-to-pixel), NFR-02 (10 SSE clients), NFR-05, FR-83 (server side of resync), SEC-02, TRD §7.2
- **Paths:** `internal/hub/`, `internal/api/`
- **SEC:** no (consumes the guard from `add-api-auth-guard`); high risk for hub concurrency, so the stage 5 security review still runs.
- **Docs:** ARCHITECTURE §8 `GET /v1/stream` (add the `resync` SSE event and the 10,000-event threshold), ARCHITECTURE §6 Concurrency model (hub buffer and eviction: verify), TRD §7.2 (verify the three routes), `.claude/skills/specwave-event-model` Pipeline (verify).
- **Non-TRD additions:** an SSE `event: resync` message sent to clients more than 10,000 events behind, telling them to refetch `/v1/state`; recorded in ARCHITECTURE §8.
- **Out of scope:** client reconnect and resync logic (`add-ui-live-state`), approval hold on viewer count (`add-approval-broker`), export download (`add-html-export`), status endpoint (`add-cli-diagnostics`).
