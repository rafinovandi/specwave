# Design

## Context

See proposal.md. Hooks run inside sub-agents and carry `agent_id` (verified). What is unknown is where returned text is inserted and how far `continue: false` reaches.

## Goals / Non-Goals

**Goals:** a yes/no answer with evidence for each question; recorded payloads; a delivery decision.

**Non-Goals:** building the steer queue; testing other harnesses.

## Decisions

- **Command hooks, not HTTP, for the spike.** A shell script appending stdin to a log and echoing a canned JSON response is the smallest reproducible rig. The response JSON is identical for HTTP hooks (verified), so the result transfers.
- **Marker-based detection.** R7: return `additionalContext` containing a unique token (e.g. `SPIKE-7F3A`) only for a chosen sub-agent's `agent_id`; ask that sub-agent to report any system reminders it saw; then grep the sub-agent transcript and the main transcript for the token. Direct delivery is confirmed only if the token appears in the sub-agent transcript and not in the orchestrator's.
- **R8 in an isolated session.** Return `continue: false` from one sub-agent's `PreToolUse` while a sibling sub-agent runs in parallel; observe whether the sibling and the orchestrator keep working.
- **Also probe:** `decision: "block"` on `SubagentStop` (does the sub-agent resume, does a second stop succeed) and `permissionDecision: "deny"` reason visibility inside a sub-agent.
- **Decision rule:** if R7 passes, steering delivers directly (ARCH §7.5 as written). If it fails, ARCH §7.5 fallback becomes the plan: deliver to the orchestrator with the target named.

## Flows

### HLD

The throwaway rig (new, not shipped) between Claude Code and a log, and the documents the results feed (decision: command hooks, not HTTP, for the spike).

```mermaid
flowchart LR
  cc["Claude Code: orchestrator + 2 sub-agents"] -- "PreToolUse, PostToolUse, SubagentStart, SubagentStop" --> rig["scratch plugin command hook (new, throwaway)"]
  rig -- "canned JSON response chosen by env var" --> cc
  rig --> log[("scratch payload log")]
  cc --> tr[("~/.claude/projects/.../session.jsonl and subagents/agent-id.jsonl")]
  log --> fx[("testdata/hooks/claude-code/version/*.json")]
  tr --> docs["RESEARCH §5.8, TRD R7 R8, ARCH §7.5, ADR-012 013"]
```

### LLD

The R7 experiment: where a marker returned in `additionalContext` lands (decision: marker-based detection, transcript evidence as pass criterion).

```mermaid
sequenceDiagram
  participant O as Orchestrator
  participant A as Sub-agent A
  participant CC as Claude Code
  participant H as Rig hook
  O->>CC: Agent tool, spawn A
  A->>CC: tool call
  CC->>H: PreToolUse with agent_id of A
  H-->>CC: additionalContext SPIKE-7F3A
  CC->>A: tool result plus reminder?
  Note over A,O: grep A transcript and main transcript for SPIKE-7F3A
```

The R8 experiment and the decision rule that follows from both results (decision: `continue: false` tested in an isolated session; delivery rule).

```mermaid
flowchart TD
  r8["return continue false from sub-agent A PreToolUse while sibling B runs"] --> obs{"what stops?"}
  obs -- "only A" --> s1["record: scoped to sub-agent"]
  obs -- "A, B and orchestrator" --> s2["record: whole session, keep ADR-013"]
  r7{"R7 marker found only in A transcript?"}
  r7 -- yes --> d1["steering delivers direct, ARCH §7.5 as written"]
  r7 -- no --> d2["steering relays via orchestrator with target named"]
```

### User flow

What the maintainer does in the spike, from rig to decision (decision: decision rule).

```mermaid
flowchart LR
  a["Maintainer installs scratch plugin"] --> b["runs a session with 2 parallel sub-agents"]
  b --> c["switches canned response per experiment"]
  c --> d["greps transcripts and logs"]
  d --> e["writes verified results into docs"]
  e --> f["states one-sentence delivery decision for add-steering-queue"]
```

### System flow

Order of hook calls and responses observed during one experiment run (decision: probe block and deny too).

```mermaid
flowchart LR
  ss["SubagentStart"] --> pre["PreToolUse: additionalContext or deny or continue false"]
  pre --> post["PostToolUse: additionalContext"]
  post --> stop1["SubagentStop: decision block with reason"]
  stop1 --> stop2["second SubagentStop: empty object, agent ends"]
```

### Data stores

Where evidence is read and written; nothing touches `.specwave/` (decision: anonymised fixtures only are committed).

```mermaid
flowchart LR
  rig["rig hook"] -- append stdin --> log[("scratch log, not committed")]
  cc["Claude Code"] -- writes --> tr[("transcripts under ~/.claude/projects, read only")]
  log -- "anonymise, strip home paths and secrets" --> fx[("testdata/hooks/claude-code/version/")]
  tr -- "grep markers" --> res["results"]
  res --> docs[("docs/RESEARCH.md, TRD.md, ARCHITECTURE.md")]
```

## Risks / Trade-offs

- [Behaviour differs across Claude Code versions] → record the exact version; add it to TRD §9 tested column.
- [Model ignores injected text even when delivered] → use transcript evidence, not model behaviour, as the pass criterion.
- [`continue: false` stops the whole session mid-experiment] → run in a disposable directory with no valuable state.
