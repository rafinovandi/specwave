# Design

## Context

`add-steering-queue` introduced `internal/steer` and the per-agent lookup on the hook path. ARCHITECTURE §7.5 documents `permissionDecision: "deny"` on `PreToolUse` as the only safe pause primitive; `continue: false` is excluded (ADR-013).

## Goals / Non-Goals

**Goals:**
- Pause is a flag lookup on the existing O(1) path; no extra hooks registered.

**Non-Goals:**
- Hard stop (v0.2, pending R8).
- Pausing the orchestrator's prompt loop; only tool calls are denied.

## Decisions

- **Pause flag stores the expiry time**, checked lazily on each hook plus a single timer wheel that emits `agent.resume expired`. Alternative: one `time.AfterFunc` per agent; acceptable but the wheel keeps events ordered through the pipeline.
- **Pause wins over notes**, so a paused agent does not receive new instructions it cannot act on. Alternative: deliver notes in `PostToolUse` while paused; rejected, no `PostToolUse` occurs after a denied call.
- **Fixed reason string is a constant**, identical across languages, so transcripts are greppable.
- **Pausing an ended agent returns 409**, consistent with notes.

## Flows

### HLD

The parts a pause crosses; new parts are marked NEW. It applies "pause is a flag lookup on the existing O(1) path".

```mermaid
flowchart LR
  ui["Browser"] -->|"PUT or DELETE /v1/agents/:id/pause, token"| pr["pause routes NEW"]
  pr --> fl["internal/steer pause flags NEW"]
  cc["Claude Code agent"] -->|"PreToolUse"| h["hook handler"]
  h -->|"is paused?"| fl
  h -->|"permissionDecision deny"| cc
  fl -->|"agent.pause, agent.resume"| pipe["pipeline: store, projector, hub"]
  tick["expiry ticker NEW"] --> fl
```

### LLD

The PreToolUse branch order. It applies "pause wins over notes" and "pause flag stores the expiry time".

```mermaid
flowchart TD
  h["PreToolUse for agent X"] --> p{"X paused?"}
  p -- no --> n["note lookup from add-steering-queue"]
  p -- yes --> x{"expiry passed?"}
  x -- yes --> c["clear flag, emit agent.resume expired"] --> n
  x -- no --> d["200 permissionDecision deny, reason Paused from Specwave. Wait for the user to resume."]
```

The pause states of one agent. It applies "server restarts while paused" (fail open).

```mermaid
stateDiagram-v2
  [*] --> active
  active --> paused: PUT pause 204, agent.pause user
  paused --> active: DELETE pause 204, agent.resume user
  paused --> active: pause_max_seconds elapsed, agent.resume expired
  paused --> active: server restart clears flags
  active --> ended: agent.stop
  paused --> ended: agent.stop
```

### User flow

What the person pausing an agent experiences.

```mermaid
flowchart TD
  a["Pause agent from its panel"] --> b["Agent's tool calls are refused with the fixed reason"]
  b --> c["Inspect what it did"]
  c --> d{"Resume?"}
  d -- yes --> e["Resume, tool calls flow again"]
  d -- "forgot" --> f["Pause lifts after 10 minutes, card says so"]
```

### System flow

Server calls in order. It applies "pausing an ended agent returns 409".

```mermaid
flowchart LR
  put["PUT /v1/agents/:id/pause"] --> g["token guard, interaction.steer check"]
  g --> s{"agent running?"}
  s -- no --> r409["409"]
  s -- yes --> set["set flag with expiry, emit agent.pause"] --> r204["204"]
  hook["PreToolUse"] --> chk["flag lookup"] --> deny["adapter renders deny"]
```

### Data stores

Where pause state lives.

```mermaid
flowchart LR
  cfg[("config.yaml interaction.pause_max_seconds")] --> fl["pause flags in memory"]
  fl -->|"agent.pause, agent.resume"| log[("events.jsonl")]
  log --> proj["projection Agent.Paused"]
  proj --> bs["browser store"]
```

## Risks / Trade-offs

- [Agent retries the denied tool in a loop, burning context] → reason tells it to wait; auto-expiry bounds the cost.
- [Server restarts while paused] → flags are in memory; restart clears the pause (fail open) and replay shows the last `agent.pause` without a resume, so projection marks it resumed on `session.start` of the new server.
