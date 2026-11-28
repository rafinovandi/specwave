# Design

## Context

The per-session pipeline goroutine publishes after projecting (`add-hook-ingest`). The store offers read-after-id (`add-event-store`). Auth middleware exists (`add-api-auth-guard`).

## Goals / Non-Goals

**Goals:** gap-free resume, bounded fan-out, viewer count seam.

**Non-Goals:** client reconnect logic (`add-ui-live-state`), WebSocket, multi-session live multiplexing.

## Decisions

- **Hub** holds `map[clientID]chan []byte` (cap 256) per session; publish is a non-blocking send, full → close and remove client. Alternative: block on slow clients — violates principle 1.
- **Gap-free resume:** register the client with the hub first (buffering live events), then read the log after `Last-Event-ID`, send it, then drain the buffer skipping ids ≤ last replayed id. Alternative: replay then subscribe — loses events ingested in between.
- **Pre-serialized frames:** the pipeline marshals each event once; the hub fans out bytes.
- **Snapshot consistency:** `/v1/state` copies state through the session goroutine (request/response channel) so it never reads mid-apply. Alternative: RWMutex around state — adds locking to the single-writer design.
- **Viewer count** as an atomic per session plus a change-notification channel for the approval broker.

## Flows

### HLD

The hub and three read routes are new; they consume the pipeline publish seam and the store's read-after-id (pre-serialized frames decision).

```mermaid
flowchart LR
  sg["session goroutine"] -->|frame bytes| hub["internal/hub<br/>NEW"]
  hub --> s1["GET /v1/stream client 1..10<br/>NEW"]
  st["store read after id"] --> s1
  sg -->|snapshot request| state["GET /v1/state<br/>NEW"]
  st --> sess["GET /v1/sessions<br/>NEW"]
  hub -->|viewer count| broker["approval broker, later"]
```

### LLD

Gap-free resume: subscribe first, replay, then drain with dedupe (resume decision).

```mermaid
sequenceDiagram
  participant B as Browser
  participant API as /v1/stream
  participant H as Hub
  participant S as Store
  B->>API: GET with Last-Event-ID X and token
  API->>H: subscribe, buffer live frames
  API->>S: read events after X
  alt more than 10000 behind
    API-->>B: event resync
  else
    S-->>API: events
    API-->>B: replayed frames
    API->>API: drop buffered ids up to last replayed
    API-->>B: live frames
  end
  loop every 15 s
    API-->>B: ping comment
  end
```

Slow-client eviction (non-blocking publish decision).

```mermaid
flowchart TD
  pub["Publish frame"] --> each["for each client"]
  each --> full{"client buffer 256 full?"}
  full -- no --> send["enqueue frame"]
  full -- yes --> drop["close and remove client"] --> re["client reconnects and refetches /v1/state"]
```

### User flow

A viewer opens a tab, loses the network for a while, and returns to a correct screen (FR-83).

```mermaid
flowchart LR
  o["Viewer opens dashboard"] --> s["snapshot then live updates"] --> d["connection drops"] --> r["reconnect with Last-Event-ID"] --> c["screen catches up with no gaps"]
```

### System flow

Order from hook to pixel for one event (G3).

```mermaid
flowchart LR
  hk["POST /v1/hooks"] --> g["session goroutine"] --> ap["append + Apply"] --> m["marshal frame once"] --> h["hub fan-out"] --> f["flush SSE frame"] --> b["browser"]
```

### Data stores

Sources for each route (snapshot through the session goroutine, no shared lock).

```mermaid
flowchart LR
  mem["State in memory"] --> st["/v1/state"]
  ev[("events.jsonl")] --> stream["/v1/stream replay"]
  ev --> other["/v1/state?session=id, folded on demand"]
  meta[("meta.json")] --> list["/v1/sessions"]
  cnt["viewer count in memory"] --> brk["broker seam"]
```

## Risks / Trade-offs

- [Large replay on reconnect after long absence] → Replay is bounded by the log; clients more than 10,000 events behind are told to resync via `/v1/state` (a `resync` event) instead.
- [Proxy buffering] → Set `Cache-Control: no-store` and `X-Accel-Buffering: no`; flush after each frame.
