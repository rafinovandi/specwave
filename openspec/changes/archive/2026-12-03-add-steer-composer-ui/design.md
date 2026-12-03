# Design

## Context

The live store mirrors `project.Apply` and already receives `steer.*` and `agent.pause`/`agent.resume` events once the server changes land. The agent detail panel comes from `add-crew-canvas`.

## Goals / Non-Goals

**Goals:**
- State shown only from events, so replay and export render the same note timeline.

**Non-Goals:**
- Rich text or attachments in notes.
- Broadcasting one note to many agents.

## Decisions

- **Event-driven state, no optimistic note rows.** A note appears when `steer.queued` arrives. Alternative: optimistic row; rejected for replay parity.
- **Steering availability from `/v1/state`** (`settings.interaction.steer`), so the UI can disable before the user types. Alternative: discover by a 403; worse UX.
- **Resend opens a pre-filled composer** rather than sending, so SEC-11's "typed by the token holder" holds.
- **No relay-mode label.** ADR-050 removed `steer.delivery`: delivery is hard-wired direct to the target agent, so there is no mode to label. Resend to orchestrator is the only path through the orchestrator, and the user starts it.
- **Keyboard focus is kept or moved on purpose.** A focused control is never disabled or removed without focus going somewhere: Send, Pause and Withdraw stay enabled with `aria-disabled` while their call runs; closing the Resend box focuses that note's Resend button; Dismiss focuses the Pause toggle.
- **A note without text** (`store.capture_content: false` keeps only `text_hash` and `text_len`) says its text was not recorded and offers no Resend.
- **The composer is keyed by the session and the agent**, not the run group, so a draft or an open Resend box never moves to another run or to another session. Every session's orchestrator is `main`, and a new `SessionStart` (which any loopback client can send) moves the live view to that session while the `main` selection stays; without the session in the key, a note typed for session A would be posted with `?session=<new session>` and the UI shows no session id (ARCHITECTURE §11).

## Flows

### HLD

The UI parts the composer touches; new parts are marked NEW. It applies "event-driven state, no optimistic note rows".

```mermaid
flowchart LR
  srv["specwave server"] -->|"SSE steer.*, agent.pause, agent.resume"| st["web store notes, paused"]
  st --> card["AgentCard badges"]
  st --> comp["SteerComposer NEW"]
  comp -->|"POST notes, DELETE note, PUT or DELETE pause, Bearer token"| srv
  snap["GET /v1/state settings.interaction.steer"] --> comp
```

### LLD

Sending a note and following its delivery. It applies "event-driven state".

```mermaid
sequenceDiagram
  participant U as User
  participant C as SteerComposer
  participant S as Server
  participant R as Store
  U->>C: type note, Send
  C->>S: POST /v1/agents/:id/notes text verbatim
  S-->>C: 201 note_id
  S->>R: steer.queued
  R->>C: Queued row
  S->>R: steer.delivered via tool.pre
  R->>C: Delivered with time
```

When the composer is usable and how an expired note is resent. It applies "steering availability from /v1/state" and "resend opens a pre-filled composer".

```mermaid
flowchart TD
  o["Open agent panel"] --> f{"interaction.steer true?"}
  f -- no --> d1["Disabled: how to enable interaction.steer"]
  f -- yes --> c{"connected?"}
  c -- no --> d2["Disabled: server unreachable"]
  c -- yes --> e{"agent ended?"}
  e -- yes --> d3["Disabled: agent has ended"]
  e -- no --> ok["Composer enabled"]
  x["steer.expired arrives"] --> a["aria-live announcement, Resend to orchestrator"]
  a --> p["Orchestrator composer opens pre-filled"] --> s{"user submits?"}
  s -- yes --> post["POST note for main"]
  s -- no --> none["nothing sent"]
```

### User flow

What the person steering an agent does.

```mermaid
flowchart TD
  a["Select agent card"] --> b["Type note in panel"] --> c["See Queued"]
  c --> d["See Delivered or Expired"]
  a --> p["Pause"] --> q["See Paused badge"] --> r["Resume or auto-lift notice"]
```

### System flow

Browser calls in order.

```mermaid
flowchart LR
  es["EventSource /v1/stream"] --> red["reducer steer.*, agent.pause, agent.resume"]
  red --> ui["render composer, note list, card badges"]
  ui --> api["fetch POST notes, DELETE note, PUT or DELETE pause"]
  api --> srv["server"] --> es
```

### Data stores

What the composer reads and holds; draft text stays in component state only.

```mermaid
flowchart LR
  snap["/v1/state"] --> store["browser store notes, paused, steer flags"]
  sse["SSE"] --> store
  draft["draft text in component state"] --> comp["SteerComposer"]
  store --> comp
  i18n[("i18n en.json, id.json")] --> comp
```

## Risks / Trade-offs

- [User expects instant effect] → Queued state with a hint "delivered at the agent's next tool call".
- [Paused agent accumulates notes] → card shows count of queued notes while paused.
