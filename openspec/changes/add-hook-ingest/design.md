# Design

## Context

ARCHITECTURE §6 fixes the pipeline and concurrency model. The adapter interface (§13) and store/projector exist from earlier changes. Approvals (`add-approval-broker`) and steering (`add-steering-queue`) need to answer through this same handler later.

## Goals / Non-Goals

**Goals:** fail-open handler, bounded queue, single writer per session, publish hook for SSE.

**Non-Goals:** SSE endpoints (`add-state-stream-api`), token auth (hooks carry none), permission holds, steering lookups, redaction.

## Decisions

- **Handler flow:** limit reader (1 MiB) → loopback check → adapter `Normalize` → non-blocking send to ingest channel → ask responders → write body. A deferred `recover()` writes `{}`. Alternative: synchronous append before responding — violates NFR-01; FR-11 durability is met by the 100 ms fsync batch plus OS page cache on process crash.
- **One global bounded channel (4,096) feeding a dispatcher that fans out to per-session goroutines**, each with its own small buffer. Keeps a single writer per session while bounding total memory. Alternative: one channel per session at the handler — unbounded session count.
- **Responder interface** `Respond(ctx, hook HookInfo) (json.RawMessage, bool)`; first contributor wins in registration order. Approvals and steering register in their own changes. Alternative: hard-code branches in the handler — couples the handler to every feature.
- **Drop accounting** via an atomic counter; a `note` event is emitted at most once per second with the running total to avoid feeding a full queue.
- **Responder output guard:** before writing a contributed body the handler checks it is a JSON object without `updatedInput` or `continue: false`; a violating body is discarded, `{}` is returned, and a `note` is recorded (spec: Ingest never decides for the agent). The broker's own `allow` passes only because it is produced from a token-authenticated decision, which the broker change asserts. Alternative: trust responders — one bad responder could alter an agent session, breaking NFR-05 and FR-6D.
- **Loopback check** uses `RemoteAddr` IP `IsLoopback()`, independent of bind address.

## Flows

### HLD

The hook endpoint and pipeline wiring are new; adapter, store and projector come from earlier changes (responder seam and global-channel decisions).

```mermaid
flowchart LR
  cc["Claude Code hooks"] -->|HTTP POST| h["POST /v1/hooks/harness<br/>NEW"]
  h --> ad["adapter Normalize"]
  h --> rs["responder seam<br/>NEW, empty in this change"]
  ad --> ch["bounded channel 4096<br/>NEW"]
  ch --> dp["dispatcher<br/>NEW"] --> sg["session goroutine<br/>NEW"]
  sg --> en["enrichers"] --> st["store"] --> pj["projector"] --> hub["hub publish seam"]
```

### LLD

Handler path for one hook, including the fail-open branches and the responder output guard.

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant H as Hook handler
  participant A as Adapter
  participant Q as Ingest channel
  participant R as Responders
  CC->>H: POST /v1/hooks/claude-code
  alt not loopback or body over 1 MiB
    H-->>CC: 200 empty object, note recorded when possible
  else decode fails
    H->>Q: note event
    H-->>CC: 200 empty object
  else ok
    H->>A: Normalize(raw)
    A-->>H: events
    alt channel full
      H->>H: drop counter plus one
    else space
      H->>Q: non-blocking send
    end
    H->>R: Respond(hook)
    alt body has updatedInput or continue false
      H-->>CC: 200 empty object, note recorded
    else
      H-->>CC: 200 responder body or empty object
    end
  end
```

Per-session pipeline goroutine with recover around each stage.

```mermaid
flowchart TD
  in["event from dispatcher"] --> e["enrich"]
  e -->|panic| n1["note, continue"]
  e --> a["store.Append"] --> p["project.Apply"] --> pub["hub.Publish"]
  a -->|degraded| n2["continue in memory"]
```

### User flow

An engineer keeps working even when Specwave is slow or down (FR-06, NFR-05).

```mermaid
flowchart LR
  e["Engineer prompts Claude Code"] --> t["tool calls fire hooks"]
  t --> up{"Specwave up?"}
  up -- yes --> ack["200 within 20 ms, session continues"]
  up -- no --> fo["hook fails open, session continues"]
```

### System flow

Order of work from hook to published event (respond-before-append decision).

```mermaid
flowchart LR
  p["POST"] --> l["1 MiB limit"] --> lb["loopback check"] --> n["Normalize"] --> q["enqueue"] --> r["respond 200"]
  q --> d["dispatcher"] --> g["session goroutine"] --> s["append"] --> j["project"] --> h["publish"]
```

### Data stores

What ingest writes and keeps in memory (drop counter is in memory, reported as note events).

```mermaid
flowchart LR
  hk["hook payload"] --> ev[("events.jsonl")]
  hk --> cnt["drop counter in memory"] --> note["note event"] --> ev
  ev --> st["State in memory"]
```

## Risks / Trade-offs

- [Up to 100 ms of acknowledged events lost on power failure] → Accepted per NFR-06.
- [Responder that blocks would break NFR-01] → Responders other than the approval broker must be O(1); documented in the interface comment and enforced by the load test.
- [Panic in an enrich step kills a session goroutine] → Each stage wrapped with recover; failure recorded as a `note`, goroutine continues.
