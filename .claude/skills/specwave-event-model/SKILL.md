---
name: specwave-event-model
description: Specwave CrewEvent schema, event kinds, pipeline concurrency model, projection State, and the Go/TypeScript reducer-parity rule with golden sessions. Load when writing internal/event, store, project, hub, enrichers, the web store reducer, or golden test fixtures.
---

# Event model

Sources: `docs/ARCHITECTURE.md` §5 (schema), §6 (pipeline, projection), §9 (storage), §12 (frontend).

## CrewEvent

Fields: `v` (schema version `0`, additive changes do not bump), `id` (canonical upper-case ULID
from `event.NewID` at ingest, monotonic, total order per session, SSE id; the store seeds the
generator from the last logged id with `event.FloorID` / `(*Generator).Floor`, never backwards; a floor > 24 h ahead
returns `ErrFloorAhead`; ids saturate at the max ULID, never wrap),
`ts` (adapters truncate
to whole ms at ingest), `harness`, `harness_version`, `session_id`, `change_id`, `agent{id,type,
parent_id,parent_source,model}`, `kind`, `stage{id,status}` (both required when present),
`payload` (raw JSON), `raw_ref`, plus Go-only `Extra map[string]json.RawMessage` (`json:"-"`) for
unknown top-level fields. `agent.id == "main"` for the orchestrator. `parent_source` ∈
`explicit | inferred | unknown`. Stage ids `explore propose specs design tasks apply verify
archive`; statuses `queued running done blocked failed`. Identifiers `harness`, `session_id`,
`change_id`, `agent.id`, `agent.parent_id` must pass `event.ValidIdent`:
`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` (`MaxIdentLen` = 128), no `..` (they name paths and CLI args).

Kinds (30, `event.Kinds()`, `event.Known(k)`): `session.start/end`, `stage.enter/exit`,
`change.sync`, `agent.spawn/stop`, `msg.brief/report/relay/followup/resume/error`,
`tool.pre/post/fail`, `task.created/completed`, `approval.request/decision`,
`steer.queued/delivered/expired/withdrawn`, `agent.pause/resume`, `worktree.create/remove`,
`usage.tokens`, `note`. Adding a kind is additive (no `v` bump).

Compatibility (NFR-07, ARCH §5, ADR-020):
- `Decode` (readers): never rejects an unknown kind (consumers use `Known` to treat it as a
  `note`); keeps unknown top-level fields in `Extra`, re-encoded after the known fields sorted by
  key; payload fields survive as raw JSON; unknown fields nested in `agent`/`stage` are dropped.
  Missing `v` reads as `0`; any other `v` on valid JSON gives `ErrUnsupportedVersion` and a zero
  event; a corrupt line is a plain decode error whatever its `v`. Field names match
  case-insensitively (last wins). `Decode` never calls `Validate`. Callers cap line length first
  (1 MiB hook limit plus a margin). `FuzzDecode` covers it.
- `Validate` (producers at ingest): `*ValidationError` listing every failing field by JSON path;
  rejects unknown kinds (send `note`, FR-13), non-canonical ids, identifiers failing
  `ValidIdent`, bad enums, invalid payload or `Extra` JSON, and `Extra` keys that case-fold to a
  known field.
- `payload` and `Extra` values are held compact and HTML-escaped (`json.Marshal` form);
  `MarshalJSON` always writes that form, whatever encoder calls it. Golden and fixture tests
  compare parsed JSON, never raw bytes.

Samples: `testdata/events/kinds.jsonl` (one per kind), `testdata/events/compat/` (old-writer,
new-writer, non-compact, `v1`). OTel GenAI mapping lives in `internal/event/otel.go` only.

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
last line discarded on recovery; lines over 1 MiB plus a margin rejected before `Decode`; id
generator seeded with the last id via `FloorID`) + `meta.json`. `.specwave/run/server.json` holds pid, host, port,
generator seeded with the last id via `FloorID`) + `meta.json`. `.specwave/run/server.json` holds pid, host, port,
`token_hash`, started_at, version (`0600`); `.specwave/run/token` holds this start's token for
`serve --open` (`0600`, removed on stop). Retention 30 days at start. `store.capture_content: false` keeps only
hashes and lengths of prompts and tool I/O.
