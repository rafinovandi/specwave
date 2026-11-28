# Design

## Context

The crew canvas owns the wire SVG and card positions (`add-crew-canvas`). The projection's `Messages` is a ring buffer, newest last, with bodies already truncated to 2,000 characters (FR-44, ARCHITECTURE §6).

## Goals / Non-Goals

**Goals:**
- Readable stream that stays cheap at 200 events/s.
- Animation that never blocks state updates.

**Non-Goals:**
- Fetching full message bodies from the log (stays in the event log only).
- Search or filtering by agent (v0.3).

## Decisions

- **Hand-off queue as a small FIFO module** (`handoffQueue.ts`) fed by the store's message additions; the spark component pulls one item at a time. Driving animation from component effects was rejected: concurrent effects overlap and are hard to test.
- **Spark path from the canvas's wire geometry** exposed through a context; if the sender or receiver card is not rendered, the hand-off is skipped silently.
- **CSS motion via Web Animations API**, cancelled when reduced motion is preferred. No animation library.
- **Windowing by slicing** the newest 150 rather than a virtual list library: 150 is small enough and keeps keyboard navigation natural.

## Flows

Brief, report, and relay classification are drawn in ARCHITECTURE §7.2 and owned by `add-parent-correlation`; these diagrams start when a classified `msg.*` event reaches the browser.

### HLD

Parts this change adds (marked new) and the canvas geometry it borrows, applying the FIFO queue and wire-geometry context decisions.

```mermaid
flowchart LR
  store["store.ts Messages<br/>(add-ui-live-state)"]
  list["MessageStream<br/>(new)"]
  q["handoffQueue.ts FIFO, cap 20<br/>(new)"]
  spark["HandoffSpark<br/>(new)"]
  geo["Wire geometry context<br/>(add-crew-canvas)"]
  live["aria-live region"]
  store --> list
  store -->|new message| q
  list -->|Enter or click replay| q
  q --> spark
  geo --> spark
  q -->|reduced motion| live
```

### LLD

Hand-off queue processing, applying the sequential-play, cap, and reduced-motion decisions.

```mermaid
sequenceDiagram
  participant S as store.ts
  participant Q as handoffQueue
  participant H as HandoffSpark
  participant G as Wire geometry
  participant A as aria-live
  S->>Q: push msg.brief and msg.report, same frame
  Q->>Q: drop oldest pending if more than 20
  H->>Q: pull next
  alt prefers-reduced-motion
    H->>A: announce sender, receiver, kind
  else motion allowed
    H->>G: path from sender card to receiver card
    alt card not rendered
      H->>H: skip silently
    else
      H->>H: Web Animations API, await finish
    end
  end
  H->>Q: pull next, msg.report plays after msg.brief
```

### User flow

How a presenter shows a room what the agents said, applying replay-by-click and reduced-motion decisions.

```mermaid
flowchart TD
  a["Presenter selects change"] --> b["Message list shows newest first"]
  b --> c["Brief travels down a wire"]
  c --> d["Report travels back"]
  d --> e["Presenter clicks a relay message"]
  e --> f["Hand-off plays again"]
  b --> g{"Reduced motion on?"}
  g -- yes --> h["No spark; screen reader hears sender, receiver, kind"]
```

### System flow

Order from a classified event to list item and animation, applying per-frame batching.

```mermaid
flowchart LR
  ev["SSE msg.brief / msg.report / msg.relay / msg.followup / msg.resume / msg.error"] --> apply["apply(state, event)"]
  apply --> ring["Messages ring, body already truncated to 2,000"]
  ring --> slice["filter by change_id, newest 150"]
  slice --> list["MessageStream text nodes"]
  apply --> push["handoffQueue.push"]
  push --> spark["HandoffSpark"]
```

### Data stores

Where message data comes from; full bodies stay in the log and never reach the browser.

```mermaid
flowchart LR
  log[(".specwave/sessions/&lt;id&gt;/events.jsonl<br/>full text")] --> proj["Server projection<br/>body truncated to 2,000"]
  proj --> api["/v1/state + /v1/stream"]
  api --> bstore["Browser store Messages (memory)"]
  bstore --> dom["DOM, at most 150 items"]
  bstore --> queue["handoffQueue (memory, at most 20 pending)"]
```

## Risks / Trade-offs

- [Queue grows without bound during bursts] → Cap at 20 pending hand-offs; older pending sparks are dropped, the list still shows every message.
- [Kind colours from `--kind-*` tokens fail contrast in dark theme] → Word and icon carry meaning; axe scan in both themes gates the change.
