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
- **Delivery mode is hard-wired from the spike result: direct** (ADR-016; user decision 2026-12-01, no `steer.delivery` config key). `internal/steer` keeps a `Relay` mode reachable only from tests, for the spec's relay scenario. Alternatives: a `steer.delivery: direct | relay` key, rejected by the user (not in TRD §7.3); auto-detect per session, rejected, no reliable signal.
- **Envelope is a constant in `internal/steer`.** The adapter places the string; it never builds text.
- **A note targets one session.** The token holder names the session with the route's selector `?session=<session_id>` (user decision 2026-12-01): only that session is asked, so a session that never ended no longer makes `main` ambiguous; a selected session not in memory is reopened (`503` `busy`) only when the steering record shows it open with that agent, so no session is opened for an id the server never saw. A query parameter, not a body member, matches `GET /v1/state?session=`. Without a selector the notes route queues a note for the one session in which the agent id is live and answers `409` `agent_ambiguous` when the id is live in several (`main` with two sessions open). Alternative: the session with the latest event wins; rejected in stage 5 loop round 1, because a forged session can always be the latest and would receive the note (ARCHITECTURE §11). Stage 5 loop round 2 made the count fail closed: a session no longer in memory (the pipeline keeps 256, so made-up sessions can push the real one out) counts when the steering record `steer.Holders` shows it open with that agent id; a session whose snapshot does not come back within 2 s gives `503` `busy`; one holder out of memory gives `503` `busy` and is reopened for a retry; past 4,096 open sessions every note is refused until restart. Alternative: look sessions up in the store's `meta.json`; rejected, it does not record whether a session ended or which agents are live. Events the server makes for itself after a hook (`usage.tokens`, `change.sync` from the OpenSpec poller, `approval.decision`, `steer.*`) only update a session already recorded, so a poller cycle that reports after `session.end` cannot reopen the session in the record.
- **Per-agent `stopBlocked` flag** set atomically before rendering the block, so concurrent stop hooks cannot block twice. A stop hook never evicts a tracked agent, and eviction never drops a live agent whose stop block is used.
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

Delivery at a tool hook, extending ARCHITECTURE §7.5 with the delivery mode chosen from the spike. It applies "delivery mode is hard-wired from the spike result" and "delivery event emitted after the response is written".

```mermaid
sequenceDiagram
  participant A as Agent
  participant CC as Claude Code
  participant H as Hook handler
  participant Q as Steer queue
  A->>CC: next tool call
  CC->>H: POST PreToolUse with agent_id
  alt direct (the server's mode)
    H->>Q: pop oldest for agent_id
  else relay (tests only)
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
  p["POST /v1/agents/:id/notes, optional ?session="] --> t{"token valid?"}
  t -- no --> r401["401"]
  t -- yes --> f{"interaction.steer true?"}
  f -- no --> r403["403"]
  f -- yes --> v{"agent running, 1 to 2000 chars?"}
  v -- "ended" --> r409["409"]
  v -- "no session selected and live, or may be live, in several sessions" --> r409
  v -- "session selected, agent not live there" --> r409
  v -- "lookup timed out, or the only or selected holder out of memory" --> r503["503 busy"]
  v -- "bad length or selector" --> r400["400"]
  v -- ok --> enq["queue.push, emit steer.queued, 201 note_id"]
  enq --> hook["later: tool hook pops note"] --> rend["adapter renders response"] --> w["write 200"] --> dl["emit steer.delivered"]
```

### Data stores

Where steering state lives. It applies the log as truth: the queue is rebuilt only from live API calls, never from hooks. After a server restart (or a session reopened after eviction) the recovered projection only reconciles it, on the session goroutine before the session's first snapshot, off the hook path (NFR-01): a note the log still shows queued that this server never queued can no longer be delivered, so it is logged `steer.expired` without `via` (FR-6A); and an agent the log shows blocked at a stop keeps its once-only flag (FR-69). No note from the log is ever queued again (SEC-11). The flag is restored only while the stop-block note is among the agent's last 20 projected notes. A flag restored for an agent the log shows ended (done, failed, or its session ended) ranks for eviction like that of an agent this queue saw end, so finished agents never pin the 4,096-agent bound; it refuses no note (the projection does), since a respawn may already be on its way (stage 5 loop round 3).

```mermaid
flowchart LR
  cfg[("config.yaml interaction.steer")] --> q["queue map in memory"]
  spike[("RESEARCH.md spike outcome, ADR-016")] -.->|"hard-wires direct"| q
  q -->|"steer.* events"| log[("events.jsonl")]
  log --> proj["projection Agent.Notes"]
  proj -.->|"on reopen: expire stale queued notes, restore stop-block flag"| q
  proj --> bs["browser store"]
```

## Risks / Trade-offs

- [Spike fails, relay mode reaches the wrong agent] → note names the target explicitly; UI labels relay mode on the card. Relay is reachable from tests only; its target line uses the hook's `agent_type`, which a loopback client can forge, so enabling relay must name the target by agent id only (ADR-050).
- [Note injection used for prompt injection by another local process] → token-gated API only; hooks cannot enqueue (SEC-11).
- [Lock contention at 50 agents] → per-agent queues; benchmark the handler path at 200 events/s.
- [A forged session takes a note meant for the real one] → the hook route takes no token, so any loopback client can make `main` live in a made-up session. A note is queued for the session the token holder selects, or, without a selector, only when its agent id is live in exactly one session; otherwise `409` `agent_ambiguous` and nothing is queued (ARCHITECTURE §8, §11). The count fails closed: sessions out of memory that have not ended count through `steer.Holders`, so flooding the pipeline with made-up sessions to evict the real one does not leave the forged one as the only holder; a snapshot that times out gives `503` `busy`. Residual: past 4,096 open sessions every note is refused until restart (a denial of steering any local process can force), and a real session that has sent no hook since the server started (and was not warmed) is unknown to the server.
- [Forged hooks that carry the target's session and agent ids] → accepted for v0.1: on the hook path the ids are the only protection for note text. Such a `PreToolUse`/`PostToolUse` receives and uses up the agent's queued note, a forged `SubagentStop` uses up its one stop block or expires its notes, and a forged `SessionEnd` expires the session's notes. The ids are random and not exposed without the token; every delivery and expiry is logged (ARCHITECTURE §11).
- [Forged stop hooks with made-up ids fill the tracked-agent cap] → a stop hook never evicts, and eviction never drops a live agent whose stop block is used, so no agent is blocked twice (FR-69).
- [`steer.delivered` dropped by a full ingest queue after the response is written] → accepted for v0.1, a partial exception to SEC-11's "every delivery is logged": the drop is counted in the session's `queue_full` note, the projection keeps the note `queued` until the agent ends, and after a restart it is logged `steer.expired` (ARCHITECTURE §15).
