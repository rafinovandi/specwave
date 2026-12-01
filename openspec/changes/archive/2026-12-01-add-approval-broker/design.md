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
- **SEC-07 is structural (stage 1, hook-ingest follow-up recorded 2026-11-30).** The hook handler never asks the `api.Responder` list about a held event (`PermissionRequest`): only `hookHandler.hold` answers it, through `approval.Broker.Hold`. The broker produces a body only after `Broker.Decide`, whose sole caller is the token-gated decision route; the adapter's `Decision` refuses a decision with an empty `By` or an outcome other than allow/deny; the rendered body still passes the responder output guard (`claudecode.ResponseAllowed`), else the request is released by `error`. `TestOnlyBrokerAnswersPermissionRequest` posts with a responder offering a contract-shaped allow and fails if it is asked (mutation-checked).
- **`internal/approval` imports only `internal/event`** (added to `archtest.EventOnly`). It sees viewers through a one-method `Viewers` interface (`*hub.Hub` satisfies it), records through `Emit` (`Pipeline.Submit`), and gets the rendered body from a render function `internal/api` builds with the adapter.
- **Decision event.** The broker writes one `approval.decision` per request it resolves, attributed to the requesting agent, payload `request_id`, `outcome`, `by`, `duration_ms` (from the `approval.request` ts). `by` is `user` for a dashboard decision and names the path otherwise: `timeout`, `no_viewer`, `viewer_left`, `cancelled` (the harness closed the connection), `shutdown`, `error`. The deny message and the command are not logged by the broker (the command stays in `Broker.Pending()` memory only, §7.4).
- **Hold only what the dashboard can see.** A request is held only when the adapter made an `approval.request` for it, the pipeline accepted that event (a full queue answers empty at once), and `Adapter.Permission` extracts the same session. "Recording a decision fails" means `Pipeline.Submit` refused the `approval.decision`: the allow or deny is then not sent (empty body) and a `released`/`error` decision is attempted.
- **Shutdown order.** `serve` registers one shutdown function that closes the broker, then the hub, so held requests are recorded `released` by `shutdown` (not `viewer_left`) and answered before `Shutdown` returns; the pipeline is closed after `Shutdown`, so those decisions reach the log.
- **Decision route body.** `{"outcome":"allow"}` or `{"outcome":"deny","message":"…"}` (message optional, at most 2,000 code points, valid UTF-8), no other field, at most 64 KiB; anything else gets `400 {"error":"bad request"}` before the id is looked up. Success is `200 {"ok":true}`; `404 {"error":"not found"}`, `409 {"error":"conflict"}`. The 400 case is not in ARCHITECTURE §8 (spec gap reported, not a spec change).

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
- [The viewer count drops to zero for a moment: a slow tab evicted by the hub, or every client closed with `SessionChanged` when another session starts] → a held request is released (empty body, terminal prompt). This errs toward the terminal, never toward a decision; a reconnect grace period would need a spec change.
- [Crash mid-hold] → the hook connection drops and the harness fails open; the logged request stays `pending` and its agent `blocked` in the projection (ARCHITECTURE §15), because the broker does not release orphaned requests at start and a decision posted for one gets 404.
- [Server ReadTimeout 10 s vs a 120 s hold] → net/http lifts the read deadline once the body is read, so the request context is not cancelled; `TestApprovalHoldOutlivesReadTimeout` holds 1.5 s under a 200 ms ReadTimeout.
