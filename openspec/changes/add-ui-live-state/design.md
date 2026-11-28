# Design

## Context

ARCHITECTURE §12 requires one reducer feeding live, replay, and export. The Go projector (`add-state-projector`) is the reference; golden sessions live in `testdata/sessions`. EventSource cannot set headers, so the stream takes `?token=` (ARCHITECTURE §8).

## Goals / Non-Goals

**Goals:**
- A pure `apply(state, event)` in TypeScript plus a small store with subscribe.
- Stream lifecycle: snapshot, live, reconnect, resync.

**Non-Goals:**
- Rendering any panel beyond the connection indicator (later changes).
- Replay driver (`add-session-replay`) and export bootstrapping (`add-html-export`); they reuse this store.

## Decisions

- **Hand-written reducer mirrored from Go, verified by goldens** over generating TS from Go types. Generation tools add a build dependency and still would not cover fold logic; goldens test behaviour, not shape.
- **Immutable updates with structural sharing** (plain spread) over a state library. Preact signals or a tiny subscribe set are enough; no extra runtime keeps the bundle small (ARCHITECTURE §3).
- **Batch renders per animation frame**: events apply immediately, subscribers are notified once per `requestAnimationFrame`. Keeps 200 events/s cheap while staying under the 1 s budget.
- **Resync rule**: on reconnect, if the first event id after the cursor is missing (server sends a `resync` signal or the stream restarts with a lower id), fetch `/v1/state`. Alternative of always refetching was rejected: it doubles load on every blip.
- **Token**: parse `location.hash`, then `history.replaceState` to drop it. Memory only.

## Flows

The server-side half of these flows (hub, `/v1/state`, `/v1/stream`) is drawn in ARCHITECTURE §6 and owned by `add-state-stream-api`; the diagrams below show it only as far as the browser touches it.

### HLD

What this change adds (marked new) between the existing server API and the dashboard panels, applying the "one reducer, three drivers" decision.

```mermaid
flowchart LR
  subgraph server["specwave server (existing)"]
    st["GET /v1/state"]
    ss["GET /v1/stream (SSE)"]
  end
  subgraph browser["Browser dashboard"]
    tok["Token reader<br/>(new)"]
    stream["stream.ts<br/>(new)"]
    store["store.ts reducer<br/>(new)"]
    ind["ConnectionIndicator<br/>(new)"]
    panels["Panels<br/>(later changes)"]
  end
  replay["replay.ts<br/>(add-session-replay)"]
  tok --> stream
  st --> stream
  ss --> stream
  stream --> store
  replay -.-> store
  store --> ind
  store --> panels
```

### LLD

Connection lifecycle as a state machine, applying the resync rule and the 3-failure offline threshold.

```mermaid
stateDiagram-v2
  [*] --> loading
  loading --> connected: GET /v1/state ok and EventSource open
  loading --> reconnecting: snapshot or stream error
  connected --> reconnecting: EventSource error
  reconnecting --> connected: reopened with Last-Event-ID and no gap
  reconnecting --> resyncing: gap detected
  resyncing --> connected: fresh /v1/state applied
  reconnecting --> offline: 3 consecutive failures
  offline --> reconnecting: backoff timer, capped at 10 s
```

Snapshot-then-stream sequence, applying cursor filtering and per-frame batching.

```mermaid
sequenceDiagram
  participant P as Page load
  participant S as stream.ts
  participant API as specwave server
  participant R as store.ts
  participant UI as Subscribers
  P->>S: start, token read from fragment
  S->>S: history.replaceState removes fragment
  S->>API: GET /v1/state with Bearer token
  API-->>S: State with cursor C
  S->>R: replace state
  S->>API: EventSource /v1/stream?token
  API-->>S: event id less or equal C
  S->>S: drop, already in snapshot
  API-->>S: event id after C
  S->>R: apply(state, event)
  R->>UI: notify once per animation frame
```

### User flow

What a presenter sees from opening the URL to watching live updates, applying the connection indicator decision.

```mermaid
flowchart TD
  a["Presenter opens URL printed by serve --open"] --> b["Dashboard loads snapshot"]
  b --> c["Indicator shows Connected"]
  c --> d["Agents act in terminal"]
  d --> e["Panels update within 1 s"]
  e --> f{"Server restarted?"}
  f -- yes --> g["Indicator shows Reconnecting"]
  g --> h["State resumes, no reload"]
  h --> c
  f -- no --> d
```

### System flow

Order of calls from a hook event to pixels, applying the snapshot cursor and batching decisions.

```mermaid
flowchart LR
  hk["POST /v1/hooks/claude-code"] --> pipe["Pipeline goroutine<br/>enrich, append, project"]
  pipe --> hub["SSE hub publish"]
  hub --> es["EventSource message<br/>id = ULID"]
  es --> filt{"id after cursor?"}
  filt -- no --> drop["drop"]
  filt -- yes --> apply["apply(state, event)"]
  apply --> raf["requestAnimationFrame batch"]
  raf --> render["Preact render"]
```

### Data stores

Where state lives and how it moves into the browser, applying the token-in-memory decision.

```mermaid
flowchart LR
  log[(".specwave/sessions/&lt;id&gt;/events.jsonl")] --> proj["Server in-memory projection"]
  proj --> stateapi["/v1/state JSON"]
  log --> sse["/v1/stream replay after Last-Event-ID"]
  stateapi --> bstore["Browser store (memory)"]
  sse --> bstore
  frag["URL fragment token"] --> mem["Token in memory only"]
  mem -.->|Bearer / ?token| stateapi
  gold[("testdata/sessions/*.events.jsonl + golden state")] --> parity["parity.test.ts"]
  bstore -.->|same fold rules| parity
```

## Risks / Trade-offs

- [Go and TS reducers drift] → Parity test runs in CI on the same golden files; a projector change without a TS change fails the build.
- [EventSource auto-retry hides long outages] → Track consecutive failures; after 3 show `offline` and keep retrying with backoff capped at 10 s.
- [Token lost on reload because it is stripped] → Expected; `/specwave` and `serve --open` print the URL again (FR-91).
