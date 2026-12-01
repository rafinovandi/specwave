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
- **The pause reason is structural (stage 1).** `adapter.Adapter` gains `Pause(e event.Event)` (first `Pause(at event.Kind)`; it takes the event since the `SubagentHandback` exemption below), which takes no text and renders only for `tool.pre`; the reason is the constant `adapter.PauseReason`. The responder output guard and the `specwave hook` forwarder (`claudecode.ResponseAllowed`) accept a `PreToolUse` deny only with exactly that reason, so no path can send a deny carrying other text (SEC-11, SEC-12). Alternative: keep accepting any reason string; rejected, the guard would then let a deny with arbitrary text through.
- **A pause never denies `SubagentHandback` (user decision 2026-12-01).** In auto mode (Claude Code 2.1.271+) a sub-agent delivers its report through the `SubagentHandback` tool; a hook that keeps denying it ends the sub-agent without delivering the report (live hooks reference; observed on 2.1.333, RESEARCH §5.8). So the `PreToolUse` of that tool passes with `{}` and no note, the agent stays paused for every other tool, and its notes stay queued. The Claude Code adapter decides it in `Adapter.Pause(e)` from the event's neutral `tool` key (`pauseExempt`, exact match), so the tool name stays in `internal/adapter/claudecode` (harness isolation); `internal/api` only sees that no pause body was rendered. Fixture: `testdata/hooks/claude-code/2.1.333/pre-tool-use-subagent-handback.json`. Alternative: accept the lost report and document it as a risk; rejected by the user.
- **The pause target is found as a note's (stage 1).** `PUT` uses the notes route's lookup: the one session in which the agent id is live, or the session named by the same optional `?session=<session_id>` selector the user approved for notes on 2026-12-01 (`409` `agent_ambiguous` without it when the id may be live in several sessions, `503` `busy` while a session is reopened). `DELETE` needs no lookup: a resume only lifts refusals, so without a selector it lifts the agent's pauses in every session. Pausing an agent already paused keeps its first expiry and logs nothing; resuming one that is not paused answers `204` and logs nothing. Alternative: no selector; rejected, a session that never sent `SessionEnd` would then make `main` unpausable, the defect the notes selector fixed.
- **Pause wins at every hook (stage 1).** A paused agent's `PostToolUse` carries no note, and its `SubagentStop` is never blocked with one: the agent ends, its notes expire, and the pause is dropped. A pause is dropped without an event at the agent's `agent.stop` and its session's `session.end` (only when the pipeline took that event), and the projection lifts it at the same events, so the two never disagree. An `agent.pause` that races an end in the log (an ended agent, or an ended session) changes nothing in the projection.
- **Expiry (stage 1).** Checked at each of the agent's hooks and by a sweep once a second (`pauseSweepEvery`), stopped before the pipeline at shutdown. A resume that could not be submitted at expiry still lifts the pause (fail open) and is retried by the next sweep until logged.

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
- [Server restarts while paused] → flags are in memory; restart clears the pause (fail open). When the session is reopened from its log, the server logs `agent.resume` with `reason` `expired` for each agent the log shows paused that it does not hold (stage 1: an event, not a projection rule on `session.start`, because a server restart produces no `session.start` and the projection cannot see restarts; replay then shows the resume too).
