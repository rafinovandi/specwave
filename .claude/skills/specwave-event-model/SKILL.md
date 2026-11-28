---
name: specwave-event-model
description: Specwave CrewEvent schema, event kinds, pipeline concurrency model, projection State, and the Go/TypeScript reducer-parity rule with golden sessions. Load when writing internal/event, store, project, hub, enrichers, the web store reducer, or golden test fixtures.
---

# Event model

Sources: `docs/ARCHITECTURE.md` §5 (schema), §6 (pipeline, projection), §9 (storage), §12 (frontend).

## CrewEvent

Fields: `v` (schema version, additive changes do not bump), `id` (ULID at ingest, total order per
session, SSE id), `ts`, `harness`, `harness_version`, `session_id`, `change_id`, `agent{id,type,
parent_id,parent_source,model}`, `kind`, `stage{id,status}`, `payload` (raw JSON), `raw_ref`.
`agent.id == "main"` for the orchestrator. `parent_source` ∈ `explicit | inferred | unknown`.

Kinds: `session.start/end`, `stage.enter/exit`, `change.sync`, `agent.spawn/stop`,
`msg.brief/report/relay/followup/resume/error`, `tool.pre/post/fail`, `task.created/completed`,
`approval.request/decision`, `steer.queued/delivered/expired/withdrawn`, `agent.pause/resume`,
`worktree.create/remove`, `usage.tokens`, `note`.

Unknown kinds in an old or new log MUST replay without error (NFR-07). OTel GenAI mapping lives in
`internal/event/otel.go` only.

## Pipeline

Handler: decode → normalize → push to bounded channel (4096) → respond. One pipeline goroutine per
session: enrich → append → project → publish. Store fsync every 100 ms or 256 events. Hub client
buffer 256; slow client dropped and resyncs from `/v1/state`. Full channel: still 200, count drop
in a `note`. I/O enrichers (transcript tailer, OpenSpec poller) run in own goroutines and emit
ordinary events back into the pipeline.

## Projection

`State{Session, Changes, Agents, Messages(ring, newest last), Requests, Cursor}`.
Agent status: `queued → running → done | failed`, plus `blocked` while an approval is pending.
Message text truncated to 2,000 chars in projection; full text stays in the log (FR-44).

`project.Apply(state, event) state` is pure: no clock, no I/O, no randomness. Everything time-based
comes from `event.ts`.

## Parity rule

- `web/src/state/store.ts` applies events with the same rules as `project.Apply`.
- Golden set: `testdata/sessions/<name>.events.jsonl` + `<name>.state.json`.
- Go test and TS test both fold the same events and compare to the same expected JSON.
- Any projection change updates both reducers and the golden files in the same change.

## Storage

`.specwave/sessions/<session_id>/events.jsonl` (append-only, `O_APPEND`, one object per line, torn
last line discarded on recovery) + `meta.json`. `.specwave/run/server.json` holds pid, host, port,
`token_hash`, started_at, version (`0600`). Retention 30 days at start. `store.capture_content: false` keeps only
hashes and lengths of prompts and tool I/O.
