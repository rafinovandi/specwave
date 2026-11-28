# Design

## Context

ARCHITECTURE §7.2 gives the algorithm. The enricher runs inside the per-session pipeline goroutine, so its state needs no locks. Explicit parent ids (OTel, v0.2) bypass it via the adapter.

## Goals / Non-Goals

**Goals:** correct trees for 2, 6, 20 agent fan-outs, nested spawns, interleaved starts; deterministic replay.

**Non-Goals:** OTel receiver (v0.2), UI wires (`add-crew-canvas`), message stream view (`add-message-stream`).

## Decisions

- **Enricher emits derived events into the log** (`msg.*`, parent fields on `agent.spawn`) rather than deriving in the projector. Replay then reproduces the same tree without rerunning heuristics, keeping `Apply` simple and the TS reducer small. Alternative: infer in the projector — duplicates heuristics in Go and TS.
- **Pending intents** kept as a FIFO per agent plus a global index by sub-agent type; prompt hash is SHA-256 of the normalized prompt so `store.capture_content: false` still correlates.
- **Relay check** keeps the last report per agent for 30 s and uses a rolling-hash substring search (80-char windows). Alternative: full LCS — too slow for 2,000-character bodies at fan-out.
- **Time source** is event `ts`, not wall clock, so expiry is replay-safe.
- **Run grouping** key = (parent id, agent type, change id); a new spawn on a done card increments `runs`.

## Flows

### HLD

The correlator is a new enricher inside the session pipeline; it writes derived events into the log so replay needs no heuristics (derived-events decision). ARCHITECTURE §7.2 holds the algorithm.

```mermaid
flowchart LR
  ad["adapter events"] --> cor["internal/enrich/correlate<br/>NEW"]
  cor -->|agent.spawn with parent, msg.*| st["store"]
  st --> pj["projector handlers<br/>NEW: parent links, runs"]
  pj --> ui["crew canvas, later"]
```

### LLD

Matching one sub-agent start to a spawn intent (preference order decision).

```mermaid
sequenceDiagram
  participant X as Agent X
  participant C as Correlator
  participant S as Sub-agent S
  X->>C: tool.pre Agent tool, type T, prompt
  C->>C: push intent with tool_use_id and prompt hash
  S->>C: agent.spawn type T
  alt tool_use_id matches
    C->>C: parent X, explicit
  else prompt hash matches
    C->>C: oldest hash match, inferred
  else type matches
    C->>C: oldest intent of T, inferred
  else none
    C->>C: parent main, unknown
  end
  C-->>C: emit msg.brief X to S
  X->>C: tool.post for that tool_use_id
  C-->>C: emit msg.report S to X
```

Classification of an orchestrator brief (relay check decision).

```mermaid
flowchart TD
  b["brief from main to B"] --> w{"report from A within 30 s?"}
  w -- no --> fu{"B already ran before?"}
  w -- yes --> ov{"brief contains 80 or more chars of the report?"}
  ov -- yes --> rel["msg.relay via A"]
  ov -- no --> fu
  fu -- yes, resumed --> res["msg.resume"]
  fu -- yes, new brief --> fol["msg.followup"]
  fu -- no --> br["msg.brief"]
```

### User flow

A tech lead watches six parallel agents and can tell who spawned whom (FR-31).

```mermaid
flowchart LR
  t["Tech lead asks for parallel apply"] --> o["orchestrator spawns 6 agents"] --> tree["tree shows 6 children of main"] --> m["briefs and reports listed per agent"]
```

### System flow

Events in and out of the correlator for one spawn.

```mermaid
flowchart LR
  p["PreToolUse Agent"] --> i["intent"]
  s["SubagentStart"] --> mt["match"] --> sp["agent.spawn with parent"] --> mb["msg.brief"]
  q["PostToolUse Agent"] --> mr["msg.report"]
  f["PostToolUseFailure Agent"] --> me["msg.error"]
  i --> exp["60 s expiry, note"]
```

### Data stores

Correlator state lives in memory and is rebuilt only from live events; replay reads the derived events (replay-safe decision).

```mermaid
flowchart LR
  pend["pending intents in memory"] <--> cor["correlator"]
  last["last report per agent, 30 s, in memory"] <--> cor
  cor --> ev[("events.jsonl")]
  ev --> st["State: parent_id, runs, messages"]
  ev --> gold[("testdata/sessions fan-out goldens")]
```

## Risks / Trade-offs

- [Wrong match under same-type parallel fan-out with no ids] → Links marked `inferred` and drawn dashed; fixtures cover interleaved starts; R2 tracked.
- [Run grouping hides per-run detail] → Detail panel lists runs; card shows the latest.
