# Design

## Context

ARCHITECTURE §10 keeps HTTP hooks as the default (no process per event) and names this command as the fallback. The server already enforces the hook contract (always 2xx, empty or JSON object body).

## Goals / Non-Goals

**Goals:**
- Byte-for-byte pass-through of payloads and responses.
- Zero chance of blocking or erroring an agent session.

**Non-Goals:**
- Becoming the default wiring.
- Buffering or retrying events when the server is down.

## Decisions

- **Separate `hooks.command.json`, opt-in.** Users switch by pointing the plugin at it (or `specwave doctor` suggests it). Alternative: always use command hooks; rejected (process spawn per event costs latency, ARCHITECTURE §3).
- **Event kind detected from `hook_event_name` in the payload** to pick the timeout, without a full decode; only the top-level field is read.
- **Response validated as empty or JSON object before printing.** A non-JSON stdout is a hook error for the harness, so anything else is dropped.
- **Exit 0 always, diagnostics to stderr only with `SPECWAVE_DEBUG=1`.** Harnesses surface non-zero exits and stderr to the user; silence keeps fail-open (NFR-05).
- **Only contract shapes pass, per event.** Beyond "empty or one JSON object", the reply must be a row of the hook contract for the payload's `hook_event_name` (exact key sets, matching `hookEventName`); everything else is dropped, so a wrong or tampered server cannot make the forwarder emit `permissionDecision: "allow"`, `updatedInput`, `continue`, or a decision on the wrong event (FR-6D, SEC-12, ADR-012, ADR-013). Alternative: forbid only `continue: false`, `updatedInput`, `updatedPermissions`; rejected in security review round 2 as a denylist. The shapes live in `internal/adapter/claudecode`.
- **Hold from configuration, defaulting silently.** For `PermissionRequest` only, the forwarder loads `approval.hold_seconds` with `internal/config` (project file, user file, `SPECWAVE_*` from its environment) inside the stdin/runtime-file deadline; the budget is that hold + 5 s. Any load error or warning, or a timeout, keeps the default 120 without output, and the 1..140 clamp stays as a backstop, so the budget is at most 145 s, inside the 160 s harness timeout. Observational events never parse YAML.
- **Keep it in the main binary.** No second binary to ship; startup must stay under NFR-03 so the per-event cost is a fast exec.

## Flows

### HLD

Where the forwarder sits between a command hook and the server; `specwave hook` and `hooks/hooks.command.json` are new (decision: separate opt-in wiring).

```mermaid
flowchart LR
  cc["Claude Code"] -->|"command hook, stdin JSON"| fw["bin/specwave hook NEW"]
  wiring[("hooks/hooks.command.json NEW")] -. "registers" .- cc
  fw --> rt[(".specwave/run/server.json")]
  fw -->|"POST 127.0.0.1:PORT/v1/hooks/claude-code"| api["hook endpoint"]
  api --> pipe["adapter, pipeline, broker, steer queue"]
  api -->|"empty or JSON object"| fw
  fw -->|"stdout unchanged"| cc
```

### LLD

A forwarded `PermissionRequest` and a forwarded observational event (decision: timeout picked from `hook_event_name`).

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant F as specwave hook
  participant R as server.json
  participant S as Server
  CC->>F: stdin payload, at most 1 MiB
  F->>R: read port, ignore any host
  F->>F: read hook_event_name only
  alt PermissionRequest
    F->>S: POST, timeout hold_seconds plus 5 s (max 145 s, harness kills at 160 s)
    S-->>F: decision object or empty body
  else observational
    F->>S: POST, timeout 2 s
    S-->>F: empty object or additionalContext
  end
  F-->>CC: stdout unchanged, exit 0
```

Every fail-open branch ends with empty stdout and exit 0 (decision: exit 0 always).

```mermaid
flowchart TD
  start["specwave hook"] --> size{"stdin over 1 MiB?"}
  size -- yes --> quiet["print nothing, exit 0"]
  size -- no --> rt{"server.json readable?"}
  rt -- no --> quiet
  rt -- yes --> post{"POST answered in time?"}
  post -- no --> quiet
  post -- yes --> body{"empty or JSON object?"}
  body -- no --> quiet
  body -- yes --> pass["print body, exit 0"]
```

### User flow

A user whose setup cannot use the fixed-port HTTP hooks (R1).

```mermaid
flowchart LR
  a["Port 4777 taken or HTTP hooks restricted"] --> b["Start server on another port"]
  b --> c["Point the plugin at hooks.command.json"]
  c --> d["Agent session runs as before"]
  d --> e["Dashboard shows the session; approvals and notes still work"]
```

### System flow

One event through the forwarder path, in order.

```mermaid
flowchart LR
  ev["hook event fires"] --> spawn["harness spawns bin/specwave hook"]
  spawn --> read["read stdin and server.json"]
  read --> http["POST /v1/hooks/claude-code on loopback"]
  http --> handler["server handler responds"]
  handler --> validate["validate body shape"]
  validate --> stdout["write stdout, exit 0"]
```

### Data stores

The forwarder holds no state; it reads the runtime file and passes bytes through (decision: no buffering or retry).

```mermaid
flowchart LR
  stdin["stdin payload"] --> fw["forwarder process"]
  rt[(".specwave/run/server.json")] --> fw
  fw --> srv["server pipeline"]
  srv --> log[(".specwave/sessions/ID/events.jsonl")]
  srv --> fw
  fw --> stdout["stdout"]
```

## Risks / Trade-offs

- [Process spawn per event adds latency] → Measure: forwarder round trip p99 < 50 ms on localhost; documented as the slower path.
- [Stale `server.json` after a crash] → Connection refused falls through to fail-open; `serve` rewrites the file on start.
