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

- **Hook registration: not registered (task 1.2, ADR-030; spec delta reworded by user decision 2026-12-02).** The open question of the proposal was settled before apply: ADR-030 (accepted 2026-11-28, `add-claude-code-plugin`) and TRD FR-75 as amended say the plugin never registers `WorktreeCreate` or `WorktreeRemove`, because a `WorktreeCreate` hook replaces Claude Code's worktree creation and must return the path, and FR-75 labels come from each agent's `cwd`. This is the proposal's "if declined" branch: attribution from `cwd` only, and no branch label for Claude Code agents. `hooks/hooks.json` and TRD FR-10 are unchanged. A `WorktreeCreate`/`WorktreeRemove` payload that does arrive stays an `unknown_event` note with its raw payload (FR-13) and gets `{}`.
- **What Claude Code reports ([verified], RESEARCH §5.1, 2026-12-02, 2.1.334).** `WorktreeCreate` input has only `name` (no path, the hook makes the worktree; no `agent_id` even for a sub-agent's worktree, whose name is `agent-<agentId>`); `WorktreeRemove` only `worktree_path`, and it fires for `ExitWorktree`, not when a sub-agent ends; no hook has a branch field (recorded through a throwaway hook, fixtures `worktree-*.json`). An orchestrator's `EnterWorktree` moves its own `cwd` into `<root>/.claude/worktrees/<name>`, and `ExitWorktree` back to the root. An `isolation: "worktree"` sub-agent's `SubagentStart`, `PreToolUse`, `PostToolUse` and `SubagentStop` carry `cwd` = `<root>/.claude/worktrees/agent-<agentId>`; the orchestrator's stay at the root (fixtures `testdata/hooks/claude-code/2.1.334/`).
- **Adapter:** `cwd` (clean absolute paths only, as for `session.start`) is added to the `tool.pre`, `tool.post`, `tool.fail`, `agent.spawn` and `agent.stop` payloads. Harness field names stay in `internal/adapter/claudecode`.
- **No `git` invocation**: branch comes only from an event's payload. Running git would add process spawns and a new external contract; `cwd` attribution covers the rest.
- **Attribution precedence**: explicit worktree event > `cwd` > none. `worktree.create` (any producer) sets path, branch, source `explicit`; `worktree.remove` marks every agent with that path removed and keeps path and branch. A `cwd` outside the session root (`session.root`: the first non-empty `session.start` `cwd`, never moved, because a resumed or compacted session reports the directory it is in now, a subdirectory or an entered worktree, as its `cwd`) is the worktree; inside the root, only the `<name>` directory below `.worktrees` or `.claude/worktrees` is one (Claude Code's own layout, and the spec's `/repo/.worktrees/task-3` example), so a sub-agent that runs `cd web` is not labelled; the root and other subdirectories clear an inferred worktree. String rule only (`/` and `\` separate), mirrored in `web/src/state/worktree.ts`; exact rule in `testdata/sessions/README.md`.
- **Projection:** `Agent` gains `worktree_source` (`explicit`, `inferred`, `""`) and `worktree_removed` next to the existing `worktree` and `branch`; `Session` gains `root` (stage 5 round 1: `session.cwd` stays the latest `cwd`, so the attribution root needed its own set-once field, in Go, TypeScript and `hydrate`).
- **Shortening rule**: a path of at most 24 code points is shown whole; else `…` + separator + the last path element (cut to its last 40 code points behind `…` when longer). Full path in the `title`, in a visually hidden text node that is part of the card's accessible name, and in the detail panel's Worktree row. Pure helper `web/src/components/worktreePath.ts`.
- **Run groups (FR-32) keep each run's worktree**: Claude Code starts parallel runs of one role as sibling agents, so six `backend-engineer` runs in six worktrees share one run-group card. The grouping rule is unchanged; the card lists one label per distinct worktree of its members (path, branch, removed mark; at most 6, then "+n more worktrees"), and the detail panel's member list shows each run's full worktree instead of a single Worktree row. A group whose runs share one worktree shows it once. `CardWorktrees` in `WorktreeLabel.tsx`.

## Flows

The ingest path and pipeline are drawn in ARCHITECTURE §6; these diagrams show only the worktree additions.

### HLD

Parts this change adds or alters (marked), applying the "never register the worktree hooks, never run git" decisions (ADR-030, user decision 2026-12-02).

```mermaid
flowchart LR
  cc["Claude Code<br/>parallel sub-agents"] -->|"tool, SubagentStart, SubagentStop with cwd"| api["POST /v1/hooks/claude-code"]
  cc -.->|"WorktreeCreate / WorktreeRemove: never registered (ADR-030)"| api
  hj["hooks/hooks.json<br/>(unchanged)"] -.-> cc
  api --> ad["claudecode adapter<br/>(altered: cwd on tool, spawn, stop; worktree payload stays unknown_event)"]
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
  k -->|"worktree.create (any producer)"| w["A.Worktree = path, A.Branch = branch, explicit, Removed = false"]
  k -->|worktree.remove| r["every agent on that path: Removed = true, keep path"]
  k -->|"tool.* / agent.spawn / agent.stop with cwd"| c{"A has explicit worktree?"}
  c -- yes --> keep["keep explicit"]
  c -- no --> o{"cwd outside the root, or below .worktrees/ or .claude/worktrees/?"}
  o -- yes --> cw["A.Worktree = that worktree, inferred, no branch"]
  o -- no --> none["clear an inferred worktree"]
```

Hook round trip for a worktree payload that arrives although the plugin never registers it, applying the observational-response rule (recorded inputs: `WorktreeCreate` has only `name`, `WorktreeRemove` only `worktree_path`).

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant H as /v1/hooks/claude-code
  participant AD as Adapter
  participant P as Pipeline
  CC->>H: POST WorktreeCreate (name only)
  H->>AD: normalize
  AD-->>H: note unknown_event with the raw payload
  H->>P: enqueue
  H-->>CC: 200 with empty JSON object
  P->>P: append, project (notes change no agent), publish
```

### User flow

How a tech lead tells six parallel agents apart, applying the shortening rule and full path on focus.

```mermaid
flowchart TD
  a["Orchestrator runs 6 agents in 6 worktrees"] --> b["Each card shows …/agent-N, and the branch when one was reported"]
  b --> c["Tech lead tabs to a card"]
  c --> d["Screen reader reads full path"]
  d --> e["Enter opens detail with full path"]
  f["Worktree removed after merge"] --> g["Card shows path and the word removed"]
```

### System flow

Order from hook to label, applying parity between Go and TS.

```mermaid
flowchart LR
  hk["PreToolUse hook with cwd"] --> resp["{} response"]
  hk --> norm["adapter: tool.pre with cwd"]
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
  hp["Hook payloads: cwd; worktree events: path, branch"] --> log[(".specwave/sessions/&lt;id&gt;/events.jsonl")]
  log --> proj["Server projection Agents (+ Worktree, Branch, Removed)"]
  proj --> api["/v1/state + /v1/stream"]
  api --> bstore["Browser store (memory)"]
  git[(".git and worktrees")] -.->|never read| proj
  fx[("testdata/hooks/claude-code/2.1.334/*.json")] -.->|adapter tests| hp
  gold[("testdata/sessions/worktree-*.events.jsonl")] -.->|Go + TS parity| proj
```

## Risks / Trade-offs

- [Hook payload fields for worktree events differ from expectation] → Confirmed: `WorktreeCreate` has no path or branch and is not registered (ADR-030); unknown fields still stored raw (FR-13).
- [Sub-agent `cwd` reported as session root even inside a worktree] → Not so on 2.1.334: the recorded sub-agent hooks carry the worktree as `cwd`. A later version that changed this would show no label, never a wrong one.
- [A worktree outside the documented layouts inside the root, such as `/repo/wt/task-3`] → Not labelled (indistinguishable from `cd wt/task-3` without `git`). Worktrees outside the root are labelled.
- [The session root moving with a later `session.start`] → Fixed in stage 5 round 1: a compaction or resume `session.start` reports a subdirectory or an entered worktree as `cwd` (the `session-resume` golden has `/work/demo` then `/work/demo/web`), which made agents in the real root look like worktrees. The root is now `session.root`, set once; `worktree-rules` holds the drift cases.
- [A directory outside the root reached by a plain `cd`, such as an `--add-dir` directory or `/tmp`] → Known limitation: labelled as a worktree, because `cwd` follows `cd` (RESEARCH §5.1) and without `git` such a directory cannot be told from a worktree outside the root. The requirement allows it ("outside the session root"); restricting outside labels to worktree-shaped paths is left to a later change.
- [No branch for Claude Code agents] → The card shows the path only (spec "Branch unknown"); a branch appears only when a `worktree.create` event reports one.
