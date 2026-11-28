# Design

## Context

See proposal.md. ARCHITECTURE §5 gives the Go types. The dependency rule says `enrich`, `project`, `store` depend on `event` only, so this package must import nothing from the repo.

## Goals / Non-Goals

**Goals:** a leaf package with types, kinds, ids, validation, and compatibility.

**Non-Goals:** payload structs for every kind (each producing change adds its own), persistence, redaction.

## Decisions

- **ULID in-package** (~60 lines: 48-bit ms time + 80-bit randomness, monotonic increment within the same ms, Crockford base32). Alternative: `oklog/ulid` (Apache-2.0). Either is allowed; in-package keeps zero deps and lets the generator take an injectable clock for golden tests.
- **Unknown-field preservation** via an `Extra map[string]json.RawMessage` captured in custom `UnmarshalJSON`/`MarshalJSON`. `Payload` stays `json.RawMessage`, which already preserves payload fields.
- **Kinds as typed constants** plus `Known(k) bool`; validation rejects unknown kinds so producers are forced through the `note` fallback.
- **`Validate()` returns a typed error listing all failing fields**, not only the first, for useful adapter test output.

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
  b --> c{"v equals 0?"}
  c -- no --> u["ErrUnsupportedVersion"]
  c -- yes --> d["known fields into struct, unknown top-level into Extra, payload kept raw"]
  d --> e["Validate"]
  e --> f{"all required fields, known kind, parent_source and stage enums?"}
  f -- no --> g["ValidationError listing every failing field"]
  f -- yes --> h["Event ready; MarshalJSON re-emits Extra"]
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
  b --> c["unknown kinds become note, extra fields kept"]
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
  smp[("testdata/events/*.json samples (new)")] -- "round-trip tests" --> ev
  ev -- "JSON over SSE" --> br["browser store"]
```

## Risks / Trade-offs

- [Custom marshalling slows the hot path] → benchmark encode/decode; budget < 5 µs per event.
- [Kind list grows] → adding a kind is additive (no `v` bump); documented in the package comment and ARCHITECTURE §5.
