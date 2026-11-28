# Design

## Context

`WorktreeCreate` / `WorktreeRemove` are listed hook events (RESEARCH §5.1) but are not registered in the illustrative `hooks.json` (ARCHITECTURE §10) nor in FR-10's list. Harness field names stay in `internal/adapter/` (TRD §9). `cwd` is a common input field on every hook.

## Goals / Non-Goals

**Goals:**
- Worktree and branch per agent in the projection and on cards.

**Non-Goals:**
- Creating, switching, or removing worktrees (TRD §1.4).
- Running `git` to discover branches; only harness-reported data is used.

## Decisions

- **Register `WorktreeCreate` and `WorktreeRemove` HTTP hooks** in `hooks/hooks.json` with the 2 s observational timeout. Alternative of `cwd`-only inference misses branch names.
- **No `git` invocation**: branch comes only from the harness payload. Running git would add process spawns and a new external contract; `cwd` attribution covers the rest.
- **Shortening rule**: show the last path segment, prefixed by `…/` when truncated; full path in `title` and `aria-label`. Path shortening is a pure helper tested in TS.
- **Attribution precedence**: explicit worktree event > `cwd` outside session root > none. Latest event wins.
- **Hook registration needs user confirmation** (proposal Impact): FR-10 and ARCHITECTURE §10 do not list the worktree hooks. If declined, only the `cwd` path applies and no branch is shown.

## Flows

The ingest path and pipeline are drawn in ARCHITECTURE §6; these diagrams show only the worktree additions.

### HLD

Parts this change adds or alters (marked), applying the "register the hooks, never run git" decisions.

```mermaid
flowchart LR
  cc["Claude Code<br/>parallel sub-agents"] -->|"WorktreeCreate, WorktreeRemove (new registrations)"| api["POST /v1/hooks/claude-code"]
  cc -->|"PreToolUse / PostToolUse with cwd"| api
  hj["hooks/hooks.json<br/>(altered)"] -.-> cc
  api --> ad["claudecode adapter<br/>(altered: worktree.create / worktree.remove)"]
  ad --> pipe["Pipeline"] --> store["JSONL store"] --> proj["Projector Agent.Worktree, Branch, Removed<br/>(altered)"]
  proj --> hub["SSE hub"] --> ts["TS reducer mirror<br/>(altered)"]
  ts --> card["AgentCard + WorktreeLabel<br/>(new)"]
  ts --> detail["AgentDetail full path<br/>(altered)"]
```

### LLD

Attribution decision per event, applying the precedence rule.

```mermaid
flowchart TD
  e["event for agent A"] --> k{"kind"}
  k -->|worktree.create| w["A.Worktree = path, A.Branch = branch, Removed = false"]
  k -->|worktree.remove| r["A.Removed = true, keep path"]
  k -->|"tool.pre / tool.post"| c{"A has explicit worktree?"}
  c -- yes --> keep["keep explicit"]
  c -- no --> o{"cwd outside session root?"}
  o -- yes --> cw["A.Worktree = cwd, no branch"]
  o -- no --> none["no worktree"]
```

Hook round trip for a worktree event, applying the observational-response rule.

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant H as /v1/hooks/claude-code
  participant AD as Adapter
  participant P as Pipeline
  CC->>H: POST WorktreeCreate path, branch, agent_id
  H->>AD: normalize
  AD-->>H: worktree.create
  H->>P: enqueue
  H-->>CC: 200 with empty JSON object
  P->>P: append, project, publish
```

### User flow

How a tech lead tells six parallel agents apart, applying the shortening rule and full path on focus.

```mermaid
flowchart TD
  a["Orchestrator runs 6 agents in 6 worktrees"] --> b["Each card shows …/add-auth-task-N and branch"]
  b --> c["Tech lead tabs to a card"]
  c --> d["Screen reader reads full path"]
  d --> e["Enter opens detail with full path"]
  f["Worktree removed after merge"] --> g["Card shows path and the word removed"]
```

### System flow

Order from hook to label, applying parity between Go and TS.

```mermaid
flowchart LR
  hk["WorktreeCreate hook"] --> resp["{} response"]
  hk --> norm["adapter: worktree.create"]
  norm --> app["store append"]
  app --> gp["project.Apply attribution"]
  gp --> sse["SSE publish"]
  sse --> ta["TS apply attribution"]
  ta --> short["shortenPath helper"]
  short --> label["WorktreeLabel text nodes"]
```

### Data stores

Where worktree data comes from; Specwave never reads the git repository.

```mermaid
flowchart LR
  hp["Hook payloads: path, branch, cwd"] --> log[(".specwave/sessions/&lt;id&gt;/events.jsonl")]
  log --> proj["Server projection Agents (+ Worktree, Branch, Removed)"]
  proj --> api["/v1/state + /v1/stream"]
  api --> bstore["Browser store (memory)"]
  git[(".git and worktrees")] -.->|never read| proj
  fx[("testdata/hooks/claude-code/&lt;version&gt;/Worktree*.json")] -.->|adapter tests| hp
  gold[("testdata/sessions/worktree-*.events.jsonl")] -.->|Go + TS parity| proj
```

## Risks / Trade-offs

- [Hook payload fields for worktree events differ from expectation] → Record fixtures during implementation from a real session; unknown fields still stored raw (FR-13).
- [Sub-agent `cwd` reported as session root even inside a worktree] → Falls back to explicit worktree events; documented limitation.
