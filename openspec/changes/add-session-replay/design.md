# Design

## Context

The TS store applies events with the same rules as `project.Apply` (`add-ui-live-state`). Live SSE and export both feed it; replay is the third driver (ARCHITECTURE §12).

## Goals / Non-Goals

**Goals:**
- Replay identical on all platforms (TRD §11 release gate).

**Non-Goals:**
- Editing or trimming recordings.
- Server-side replay into live clients of another session.

## Decisions

- **Driver owns a cursor and a timer; the store stays pure.** Scrub = reset store and fold to index. Alternative: keep snapshots every N events; add later only if scrubbing 100k events exceeds 200 ms.
- **Gap cap at 5 s** so idle minutes do not stall a demo.
- **Replay server mode** reuses `/v1/state` and serves events from the file with `Last-Event-ID` semantics; mutating routes return 409 "read-only replay". Alternative: browser loads the file directly; still supported by export.
- **Timestamps from events, not arrival order.** Events are already ULID-ordered; ties keep file order.

## Flows

### HLD

The parts replay uses; new parts are marked NEW. It applies "driver owns a cursor and a timer; the store stays pure" and "replay server mode".

```mermaid
flowchart LR
  cli["specwave replay file NEW"] --> rs["read-only server mode NEW"]
  rs -->|"read"| f[("recorded events.jsonl")]
  rs -->|"/v1/state, /v1/stream"| br["Browser"]
  br --> drv["replay.ts driver NEW"] --> st["web store, same reducer"]
  st --> comps["dashboard components"]
  ctl["ReplayControls NEW"] --> drv
```

### LLD

The driver states. It applies "scrub = reset store and fold to index" and "gap cap at 5 s".

```mermaid
stateDiagram-v2
  [*] --> Paused: load events
  Paused --> Playing: play
  Playing --> Paused: pause
  Playing --> Playing: apply next event after gap / speed, max 5 s
  Paused --> Paused: step applies one event
  Playing --> Ended: last event applied
  Ended --> Paused: scrub back
  Paused --> Paused: scrub resets store and folds to position
```

A mutating request in replay mode. It applies "mutating routes return 409".

```mermaid
sequenceDiagram
  participant B as Browser or local process
  participant R as Replay server
  B->>R: POST /v1/approvals/:id/decision
  R-->>B: 409 read-only replay
  B->>R: PUT /v1/agents/:id/pause
  R-->>B: 409 read-only replay
```

### User flow

How a trainer replays a run.

```mermaid
flowchart TD
  a["Run specwave replay run.events.jsonl --speed 4"] --> b["Dashboard plays at 4x"]
  b --> c["Pause on a hand-off"]
  c --> d["Scrub back, step"]
  d --> e["Play to end, same final state as live"]
```

### System flow

Calls in order.

```mermaid
flowchart LR
  cmd["specwave replay"] --> ld["load and validate file"] --> srv["serve loopback read-only"]
  srv --> st["GET /v1/state"] --> drv["driver folds per speed"]
  srv --> mut["mutating routes"] --> r409["409"]
```

### Data stores

What replay reads; nothing is written.

```mermaid
flowchart LR
  f[("recorded events.jsonl")] --> srv["replay server memory"]
  srv --> bs["browser store"]
  cur["driver cursor and timer"] --> bs
```

## Risks / Trade-offs

- [Scrub slow on very large logs] → measure with a 100k-event fixture; add snapshotting if > 200 ms.
- [Logs from older schema versions] → reducer tolerates unknown kinds (NFR-07); unknown kinds are skipped, not fatal.
