# Proposal

## Why

The browser needs a snapshot to start from and a live feed to stay current within 1 s of each event (G3, NFR-01). SSE with `Last-Event-ID` gives one-way streaming with built-in resume (ADR-004), and a slow tab must never stall the pipeline.

## What Changes

- Add `GET /v1/state`: full `State` projection for the current session, `?session=<id>` for another (404 when unknown), plus a read-only `settings` block carrying the resolved `ui.language` (`en`, `id`, or `""` for `auto`) so the dashboard can apply the configured language (scope addition from `add-ui-i18n` task 2.3, orchestrator decision 2026-11-30).
- Add `GET /v1/stream`: `text/event-stream`, one `event: crew` message per CrewEvent with `id:` = event ULID, `: ping` every 15 s; follows the current session, or `?session=<id>`.
- Resume: on connect with `Last-Event-ID`, replay events after that id from the log, then continue live without gaps or duplicates. An id not in the log, more than 10,000 events to replay, or a change of the followed current session gets an `event: resync` message instead.
- Without `Last-Event-ID` (a client whose snapshot cursor was empty) the stream replays the session from its first event, so nothing published between the snapshot and the stream is lost (contract with `add-ui-live-state`, 2026-11-30).
- Add the SSE hub (`internal/hub`): per-client buffer of 256; a client that falls behind is disconnected and resumes from the log on reconnect. `Publish(event.Event, data []byte)` is the seam the ingest pipeline calls after append and projection.
- Add `GET /v1/sessions`: recorded sessions with start time, change ids, event counts, and which one is current.
- Track connected viewer count (seam consumed by `add-approval-broker`).
- All three routes require the token (`?token=` accepted on `/v1/stream` only).
- Store additions the routes need: `meta.json` lists the session's change ids; `Store.Has(session, id)` tells a resume point from an unknown id.

## Capabilities

### New Capabilities
- `live-stream-api`: snapshot, live event stream with resume, and session listing for dashboard clients.

### Modified Capabilities
- `event-store`: session metadata gains change ids; the ordered read gains an id lookup (`Has`).

## Impact

- **Owner sub-agent:** `specwave-go-backend`; concurrency and load checks with `specwave-qa-engineer`
- **Depends on:** `add-api-auth-guard` (archived 2026-11-28, #8); `add-hook-ingest` (in flight in parallel, accepted by the orchestrator 2026-11-30; merged first, #19, 2026-11-30, so this change does the wiring). This change does not need ingest to build or test: it defines the hub and the routes against `internal/store` and `internal/project` (on main) and tests them with a stand-in pipeline. Wiring is done by whichever of the two merges second: pass the `serve` hub to the pipeline as its `Publisher` (`*hub.Hub` has the method set `Publish(event.Event, []byte)` that `add-hook-ingest`'s `pipeline.Publisher` declares), and pass the store and the pipeline to `api.Options.Store` and `api.Options.Live` (`*pipeline.Pipeline`'s `State(ctx, id)` matches `api.LiveStates`).
- **Covers:** G3, NFR-01 (event-to-pixel), NFR-02 (10 SSE clients), NFR-05, FR-83 (server side of resync), SEC-02, TRD §7.2, TRD §7.3 `ui.language` (read side)
- **Paths:** `internal/hub/`, `internal/api/`, `internal/store/` (`meta.go`, `store.go`, `session.go`), `internal/archtest/` (`internal/hub` joins `EventOnly`), `cmd/specwave/serve.go` (creates the hub, closes it on shutdown)
- **SEC:** no (consumes the guard from `add-api-auth-guard`); high risk for hub concurrency, so the stage 5 security review still runs.
- **Docs:** ARCHITECTURE §8 `GET /v1/state` (current session rule, 404, `settings` block), `GET /v1/stream` (resync event and reasons, 10,000-event threshold, eviction and write timeout, `?session=`), `GET /v1/sessions` row (response shape) and §16 ADR-048, all drafted in this change; ARCHITECTURE §6 Concurrency model hub bullet (an evicted client now resumes from the log, not from `/v1/state`: to update), ARCHITECTURE §9 tree and Metadata bullet (`meta.json` gains `change_ids`: to update), TRD §7.2 (verify the three routes), `.claude/skills/specwave-event-model` Pipeline and Storage (hub resume rules, `change_ids`, `Store.Has`: to update), `.claude/skills/specwave-invariants` Structure (`internal/hub` in `archtest.EventOnly`: to update).
- **Non-TRD additions (recorded in ARCHITECTURE §8 and ADR-048):** the SSE `event: resync` message with reasons `behind` (more than 10,000 events), `unknown_id`, and `session`; `?session=` on `/v1/stream`; the `settings` block of `/v1/state`; `current` in `/v1/sessions`. One deviation from the earlier ARCHITECTURE §8 text: a `Last-Event-ID` the log does not hold now gets `resync`, not a replay of the whole session, because the client would apply those events on top of its state a second time. The store's `ReadAfterFunc` keeps its FR-83 behaviour (all events for an unknown id); only the stream route changes.
- **User decision 2026-12-01 (option a, stage 5 finding Q3):** the spec is amended so that a `Last-Event-ID` equal to the pipeline's live `cursor` of a session held only in memory (degraded store or refused session directory) goes live without a replay instead of `resync: unknown_id`; gap-free because the subscribe precedes the snapshot. Changed requirement text: live-stream-api gains the requirement "Resume of a session held only in memory" (scenario "Session held only in memory"), and "Resync instead of an unsafe replay" (`unknown_id` and its scenario) excludes that cursor; ARCHITECTURE §8, §6 hub bullet, §15 degraded row, and ADR-048 follow.
- **Stage 5 round 2 (G1, G3), no requirement text changed:** a stream without `Last-Event-ID` on a session held only in memory whose log cannot be read goes live when the pipeline holds the session (design.md already said so; the stream closed without a message before), and `/v1/sessions` answers `{"sessions":[]}` for a store unusable since open instead of a 500, never listing a memory-only session (ARCHITECTURE §8 `/v1/sessions` row and §15 degraded row).
- **Out of scope:** client reconnect and resync logic (`add-ui-live-state`), approval hold on viewer count (`add-approval-broker`), export download (`add-html-export`), status endpoint (`add-cli-diagnostics`), the hook route and pipeline (`add-hook-ingest`), applying the language in the UI (`add-ui-i18n`).
