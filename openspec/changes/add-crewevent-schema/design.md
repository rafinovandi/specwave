# Design

## Context

See proposal.md. ARCHITECTURE §5 gives the Go types. The dependency rule says `enrich`, `project`, `store` depend on `event` only, so this package must import nothing from the repo.

## Goals / Non-Goals

**Goals:** a leaf package with types, kinds, ids, validation, and compatibility.

**Non-Goals:** payload structs for every kind (each producing change adds its own), persistence, redaction.

## Decisions

- **ULID in-package** (~60 lines: 48-bit ms time + 80-bit randomness, monotonic increment within the same ms, Crockford base32). Alternative: `oklog/ulid` (Apache-2.0). Either is allowed; in-package keeps zero deps and lets the generator take an injectable clock for golden tests. `(*Generator).Floor(id)` / `FloorID(id)` let the store seed the generator from the last id of a recovered log so ids stay ordered after a restart with the clock behind; a floor never moves the generator backwards.
- **Unknown-field preservation** via an `Extra map[string]json.RawMessage` captured in custom `UnmarshalJSON`/`MarshalJSON`. `Payload` stays `json.RawMessage`, which already preserves payload fields. After decode, `Payload` and each `Extra` value are held in the form `json.Marshal` writes (compact, HTML-escaped), so decode, encode, decode is stable for any writer whitespace; tests compare parsed JSON. Nested unknown fields inside `agent`/`stage` are not kept (the spec asks for top-level and payload only).
- **Kinds as typed constants** plus `Known(k) bool`; validation rejects unknown kinds so producers are forced through the `note` fallback, while `Decode` keeps unknown kinds as they are (consumers such as the projector use `Known` to treat them as `note`).
- **`Validate()` returns a typed error listing all failing fields**, not only the first, for useful adapter test output. It also rejects `Extra` keys that case-fold to a known field (a case-insensitive reader would merge them) and `Extra` values that are not valid JSON.
- **Identifiers are restricted** (`ValidIdent`, `MaxIdentLen` = 128): `harness`, `session_id`, `change_id`, `agent.id`, `agent.parent_id` must match `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` with no `..`, because they become path segments and `openspec` CLI arguments (no traversal, no leading `-` read as a flag).
- **`MarshalJSON` always writes the canonical form** (compact, HTML-escaped) whichever encoder calls it. `Decode` reads its whole input, so log readers cap line length (1 MiB hook limit plus a margin); a corrupt line is a decode error whatever its `v`, and `ErrUnsupportedVersion` is reserved for valid JSON. `FuzzDecode` exercises `Decode`.

## Flows

### HLD

`internal/event` (new) as the leaf every producer and consumer depends on; only the adapter knows harness fields (decision: leaf package, kinds as typed constants).

```mermaid
flowchart LR
  ad["internal/adapter/claudecode"] -- "builds" --> ev["internal/event: Event, Agent, Stage, Kind, ULID, Validate (new)"]
  en["internal/enrich/*"] -- "builds" --> ev
  ev --> st["internal/store"]
  ev --> pj["internal/project"]
  ev --> hub["internal/hub, SSE"]
  ev --> otel["internal/event/otel.go mapping (new)"]
  ev --> web["web store via JSON"]
```

### LLD

Decode path for one log line, including unknown fields and versions (decisions: `Extra` map for unknown fields, unsupported major version reported).

```mermaid
flowchart TD
  a["JSON line"] --> b["UnmarshalJSON"]
  b --> c{"valid JSON and v equals 0?"}
  c -- "not valid JSON" --> x["decode error"]
  c -- "valid JSON, v not 0" --> u["ErrUnsupportedVersion"]
  c -- yes --> d["known fields into struct, unknown top-level into Extra, payload and Extra held in json.Marshal form, unknown kind kept"]
  d -- "replay (Decode never calls Validate)" --> h["Event ready; MarshalJSON re-emits Extra sorted by key"]
  d -- "producer at ingest" --> e["Validate"]
  e --> f{"canonical ULID, required fields, identifiers pass ValidIdent, known kind, parent_source and stage enums, valid payload and Extra, no case-folded Extra key?"}
  f -- no --> g["ValidationError listing every failing field"]
  f -- yes --> h
```

How ids are generated so events in the same millisecond stay ordered (decision: in-package monotonic ULID with injectable clock).

```mermaid
stateDiagram-v2
  [*] --> Read
  Read --> NewMs: clock ms greater than last ms
  Read --> SameMs: clock ms equals last ms
  NewMs --> Emit: fresh 80-bit random
  SameMs --> Emit: previous random plus one
  Emit --> Read: store last ms and random
```

### User flow

No end-user flow changes; the people who meet this schema are implementers and anyone replaying an old log (decision: additive compatibility).

```mermaid
flowchart LR
  a["Presenter replays an older events.jsonl"] --> b["reader decodes v0 events"]
  b --> c["unknown kinds kept as is (consumers treat them as note via Known), extra fields kept"]
  c --> d["replay completes"]
  a2["Log from a v1 writer"] --> e["reader reports unsupported version"]
```

### System flow

Where the schema sits in the event pipeline of ARCHITECTURE §6 (decision: ids assigned at ingest).

```mermaid
flowchart LR
  hook["POST /v1/hooks/claude-code"] --> norm["adapter Normalize"]
  norm --> id["event.NewID at ingest"]
  id --> val["event.Validate"]
  val --> q["pipeline channel"]
  q --> app["store append, project.Apply, hub publish"]
```

### Data stores

The schema owns no store; it defines the line format of the event log and of schema samples (decision: JSON names per ARCHITECTURE §5).

```mermaid
flowchart LR
  ev["event.Event in memory"] -- "MarshalJSON one line" --> log[(".specwave/sessions/id/events.jsonl")]
  log -- "UnmarshalJSON" --> ev
  smp[("testdata/events/kinds.jsonl and compat/*.jsonl samples (new)")] -- "round-trip tests, compared as parsed JSON" --> ev
  ev -- "JSON over SSE" --> br["browser store"]
```

## Risks / Trade-offs

- [Custom marshalling slows the hot path] → benchmark encode/decode. Budget (user decision 2026-11-28, task 3.3): < 5 µs per typical event (compact line, known fields only) for encode and decode; ≤ 8 µs for an event with unknown fields or a non-compact input line, which take the `Extra` and compaction paths. Local numbers after loop round 2 (Apple M2 Pro, go1.24.1): typical decode 4.6–4.8 µs, encode 3.4–4.2 µs; unknown-field decode 5.2–5.7 µs; non-compact decode ~7 µs. CI numbers are logged when `add-release-pipeline` adds benchmarks to CI.
- [Kind list grows] → adding a kind is additive (no `v` bump); documented in the package comment and ARCHITECTURE §5.
