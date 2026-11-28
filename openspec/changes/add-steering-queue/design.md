# Design

## Context

Hook responses are the only channel back to an agent (ARCHITECTURE §7.5). `spike-hook-response-scope` records whether `additionalContext` returned to a sub-agent's `PreToolUse`/`PostToolUse` reaches that sub-agent (TRD R7). The hook handler must stay under 20 ms p99 (NFR-01).

## Goals / Non-Goals

**Goals:**
- O(1) non-blocking lookup on the hook path.
- Log every queue, delivery, expiry, and withdrawal so replay shows the same timeline.

**Non-Goals:**
- Soft pause (`add-soft-pause`).
- Composer UI (`add-steer-composer-ui`).
- Hard stop with `continue: false` (ADR-013, v0.2).

## Decisions

- **Queue is `map[agentID]*fifo` behind a mutex, read on the handler path.** Pop is constant-time. Alternative: route through the pipeline goroutine; rejected because the hook response must be computed synchronously.
- **Delivery mode is a server setting derived from the spike result**, `steer.delivery: direct | relay`, defaulting to whatever the spike recorded. Alternative: auto-detect per session; rejected, no reliable signal.
- **Envelope is a constant in `internal/steer`.** The adapter places the string; it never builds text.
- **Per-agent `stopBlocked` flag** set atomically before rendering the block, so concurrent stop hooks cannot block twice.
- **Delivery event is emitted after the response is written** (best-effort); if the write fails the event says `delivered` anyway because the harness may have received it. Alternative: re-queue on write error; rejected, risks double delivery.
- **Response rendering lives in the adapter** (`hookSpecificOutput.additionalContext`, top-level `decision`/`reason`) to keep Claude Code field names inside `internal/adapter/`.

## Flows

### HLD

The parts a note crosses; new parts are marked NEW. It applies "queue read on the handler path" and "response rendering lives in the adapter".

```mermaid
flowchart LR
  ui["Browser"] -->|"POST /v1/agents/:id/notes, token"| nr["notes route NEW"]
  nr --> q["internal/steer queue NEW"]
  cc["Claude Code agent"] -->|"PreToolUse, PostToolUse, SubagentStop"| h["hook handler"]
  h -->|"pop oldest"| q
  h -->|"render"| ad["claudecode adapter"]
  h -->|"additionalContext or decision block"| cc
  q -->|"steer.queued, delivered, expired, withdrawn"| pipe["pipeline: store, projector, hub"]
  pipe --> ui
```

### LLD

Delivery at a tool hook, extending ARCHITECTURE §7.5 with the delivery mode chosen from the spike. It applies "delivery mode is a server setting" and "delivery event emitted after the response is written".

```mermaid
sequenceDiagram
  participant A as Agent
  participant CC as Claude Code
  participant H as Hook handler
  participant Q as Steer queue
  A->>CC: next tool call
  CC->>H: POST PreToolUse with agent_id
  alt steer.delivery direct
    H->>Q: pop oldest for agent_id
  else steer.delivery relay
    H->>Q: pop oldest for any sub-agent when agent_id is main
  end
  alt note found
    H-->>CC: 200 additionalContext with envelope
    H->>Q: emit steer.delivered via tool.pre
  else nothing queued
    H-->>CC: 200 empty object
  end
```

The block-once rule at SubagentStop. It applies "per-agent stopBlocked flag".

```mermaid
flowchart TD
  s["SubagentStop for agent X"] --> n{"notes queued for X?"}
  n -- no --> e["200 empty object"]
  n -- yes --> f{"stopBlocked already set?"}
  f -- no --> b["set stopBlocked, 200 decision block, reason = enveloped oldest note"] --> d["emit steer.delivered via agent.stop"]
  f -- yes --> x["200 empty object"] --> ex["emit steer.expired for remaining notes"]
```

The lifecycle of one note.

```mermaid
stateDiagram-v2
  [*] --> queued: POST notes 201
  queued --> delivered: tool hook or first SubagentStop
  queued --> withdrawn: DELETE 204
  queued --> expired: agent ended
  delivered --> [*]
  withdrawn --> [*]
  expired --> [*]
```

### User flow

What the person steering a sub-agent does and sees. It applies "notes come only from the API".

```mermaid
flowchart TD
  a["Type a note for one agent"] --> b["Card shows Queued"]
  b --> c{"What happens next?"}
  c -- "agent calls a tool" --> d["Delivered with time"]
  c -- "agent is finishing" --> e["One more turn to handle it, then Delivered"]
  c -- "agent ended first" --> f["Expired, user is told"]
  c -- "user changes mind" --> g["Withdrawn"]
```

### System flow

Server calls in order for queueing and delivery. It applies "steering is behind a flag".

```mermaid
flowchart TD
  p["POST /v1/agents/:id/notes"] --> t{"token valid?"}
  t -- no --> r401["401"]
  t -- yes --> f{"interaction.steer true?"}
  f -- no --> r403["403"]
  f -- yes --> v{"agent running, 1 to 2000 chars?"}
  v -- "ended" --> r409["409"]
  v -- "bad length" --> r400["400"]
  v -- ok --> enq["queue.push, emit steer.queued, 201 note_id"]
  enq --> hook["later: tool hook pops note"] --> rend["adapter renders response"] --> w["write 200"] --> dl["emit steer.delivered"]
```

### Data stores

Where steering state lives. It applies the log as truth: the queue is rebuilt only from live API calls, never from hooks.

```mermaid
flowchart LR
  cfg[("config.yaml interaction.steer, steer.delivery")] --> q["queue map in memory"]
  spike[("RESEARCH.md spike outcome")] -.->|"sets default"| cfg
  q -->|"steer.* events"| log[("events.jsonl")]
  log --> proj["projection Agent.Notes"]
  proj --> bs["browser store"]
```

## Risks / Trade-offs

- [Spike fails, relay mode reaches the wrong agent] → note names the target explicitly; UI labels relay mode on the card.
- [Note injection used for prompt injection by another local process] → token-gated API only; hooks cannot enqueue (SEC-11).
- [Lock contention at 50 agents] → per-agent queues; benchmark the handler path at 200 events/s.
