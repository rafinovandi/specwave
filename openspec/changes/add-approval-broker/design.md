# Design

## Context

The hook endpoint (`add-hook-ingest`) answers observational hooks immediately. `PermissionRequest` is the only hook allowed to block, and only while a human is watching (ARCHITECTURE §1 principle 1, §7.4). The registered hook timeout is 150 s (ARCHITECTURE §10), so the hold window must stay under it.

## Goals / Non-Goals

**Goals:**
- One in-memory broker keyed by request id, safe under concurrent holds from many sub-agents.
- Every non-human path ends in an empty 200 body.

**Non-Goals:**
- Semantic approvals through MCP `request_approval` (v0.2).
- Inbox UI (`add-approval-inbox-ui`).
- Persisting holds across restarts: a restart drops the connection and the hook fails open.

## Decisions

- **Hold as a goroutine-blocked handler with a per-request result channel.** The handler selects on decision, timer, viewer-count-zero signal, request context cancel, and server shutdown. Alternative: respond immediately and use a callback; rejected because the hook contract requires the decision in the response.
- **Viewer count comes from the SSE hub.** The hub exposes a count and a "dropped to zero" broadcast. Alternative: track heartbeats from the UI; rejected as extra traffic and a second source of truth.
- **Request id = event ULID of the `approval.request` event.** It is already unique and ordered, and the UI receives it on the stream.
- **Rendering in the adapter.** `Adapter.Decision` produces the harness body so `internal/approval` holds no Claude Code field names (harness isolation).
- **Outcome values** `allow`, `deny`, `expired`, `released` (viewer gone, shutdown, error). Only `allow`/`deny` produce a non-empty body.
- **Decision endpoint uses compare-and-set** on request state; the loser of a race gets 409.

## Flows

### HLD

The parts a permission request crosses; new parts are marked NEW. It applies the decisions "viewer count comes from the SSE hub" and "rendering in the adapter".

```mermaid
flowchart LR
  cc["Claude Code sub-agent"] -->|"POST PermissionRequest"| api["internal/api hook handler"]
  api -->|"Permission()"| ad["claudecode adapter"]
  api --> br["internal/approval broker NEW"]
  br -->|"viewer count, dropped-to-zero"| hub["SSE hub"]
  br -->|"approval.request, approval.decision"| pipe["pipeline: store, projector"]
  pipe --> hub --> ui["Browser dashboard"]
  ui -->|"POST /v1/approvals/:id/decision with token"| dr["decision route NEW"]
  dr --> br
  br -->|"Decision()"| ad
  api -->|"200 decision object or empty body"| cc
```

### LLD

The hold as ARCHITECTURE §7.4 draws it, with the two release paths this change adds (last viewer gone, shutdown or internal error). It applies "hold as a goroutine-blocked handler" and "outcome values".

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant H as Hook handler
  participant B as Broker
  participant UI as Dashboard
  CC->>H: POST /v1/hooks/claude-code PermissionRequest
  H->>B: hold(request)
  alt no viewer connected
    B-->>H: released
    H-->>CC: 200 empty body
  else viewer connected
    B->>UI: approval.request via SSE
    alt user decides in time
      UI->>B: POST decision allow or deny
      B-->>H: decided
      H-->>CC: 200 hookSpecificOutput.decision object
    else hold window ends
      B-->>H: expired
      H-->>CC: 200 empty body
    else last viewer leaves, shutdown, or error
      B-->>H: released
      H-->>CC: 200 empty body
    end
  end
```

The request lifecycle in the registry and the status codes of the decision route. It applies "decision endpoint uses compare-and-set".

```mermaid
stateDiagram-v2
  [*] --> pending: approval.request
  pending --> decided: token-holder POST allow or deny, 200
  pending --> expired: hold_seconds elapsed
  pending --> released: last viewer left, shutdown, error
  decided --> [*]
  expired --> [*]
  released --> [*]
  note right of decided
    A second POST on any final state returns 409.
    Unknown id returns 404, missing token 401.
  end note
```

### User flow

What the tech lead sees and does when a sub-agent asks for permission. It applies "fall back immediately when nobody is watching".

```mermaid
flowchart TD
  a["Sub-agent needs permission"] --> b{"Dashboard open?"}
  b -- no --> t["Terminal prompt appears"]
  b -- yes --> c["Card in Needs your permission"]
  c --> d{"Decided within hold window?"}
  d -- "approve" --> e["Agent continues"]
  d -- "deny with reason" --> f["Agent receives the reason"]
  d -- "no answer" --> t
```

### System flow

The order of calls inside the server for one PermissionRequest. It applies "every non-human path ends in an empty 200 body".

```mermaid
flowchart TD
  h["POST /v1/hooks/claude-code"] --> p["adapter.Permission parses request"]
  p --> v{"hub viewer count > 0?"}
  v -- no --> r0["emit approval.decision released"] --> e0["200 empty"]
  v -- yes --> q["registry.add pending, emit approval.request"]
  q --> s["select: decision, timer, viewers zero, ctx done, shutdown"]
  s -- decision --> d["adapter.Decision renders object"] --> ev["emit approval.decision allow or deny"] --> b1["200 decision body"]
  s -- "timer" --> x["emit approval.decision expired"] --> e1["200 empty"]
  s -- "other" --> y["emit approval.decision released"] --> e2["200 empty"]
```

### Data stores

Where approval state lives and how it moves. It applies "hold window bounded below hook timeout" and the event log as truth.

```mermaid
flowchart LR
  cfg[("config.yaml approval.hold_seconds, validated at most 140")] --> reg["registry in memory"]
  reg -->|"approval.request, approval.decision"| log[("events.jsonl")]
  log --> proj["projection: Requests, Agent.Status blocked"]
  proj -->|"/v1/state, SSE"| bs["browser store"]
```

## Risks / Trade-offs

- [Two tabs decide at once] → compare-and-set; second gets 409 and the UI refreshes.
- [Hold window configured above hook timeout] → config validation in `add-config-loading` rejects `approval.hold_seconds` above 140 at start; the broker never clamps.
- [Goroutine leak on abandoned hooks] → handler always observes `r.Context()`; integration test checks goroutine count returns to baseline.
- [Message text carries a secret] → message is user-typed; still passed through `internal/redact` before reaching the hub once `add-secret-redaction` lands.
