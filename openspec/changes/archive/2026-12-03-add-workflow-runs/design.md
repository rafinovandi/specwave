# Design

## Context

See proposal.md. Today the adapter maps every tool hook to `tool.pre`/`tool.post`/`tool.fail` and treats only `Agent` and `Task` as spawn tools (`internal/adapter/claudecode/normalize.go`, `isAgentTool`); the correlator links sub-agents through pending spawn calls (`internal/enrich/correlate`, `DefaultSpawnTools`), and the projector groups repeated runs of one role (`internal/project/groups.go`, `add-parent-correlation`). The documented `Workflow` output (`runId`, `taskId`, `workflowName`, `status`, `error`, `scriptPath`, `transcriptDir`) and the `background_tasks` entries on `Stop`/`SubagentStop` (`type` `workflow`, `status`, `name`) are the only harness signals. Which of them reach hooks, and whether workflow agents fire `SubagentStart`, is settled by `spike-workflow-hooks` before stage 1 starts; this design states the default and the points the spike can change.

## Goals / Non-Goals

**Goals:** a run card per workflow run with name, status and members; links to runs that never claim more than the evidence; one fold shared by live view, replay, export and the TypeScript reducer.

**Non-Goals:** phases; controlling runs; reading run files; cloud runs beyond "launched".

## Decisions

- **New kind `workflow.run` (working name; final shape after the spike, ADR planned for ARCHITECTURE §16).** Payload: `run_id`, `task_id`, `name`, `status` (`launched`, `running`, `done`, `failed`, `unknown`), `error` (cut like other content), `script_path` (kept as metadata, never read). The adapter emits it beside the ordinary `tool.post` for a `Workflow` call, and again when a `background_tasks` entry of type `workflow` changes status. Rejected: projecting runs from `tool.post` payloads alone, because a run's later status comes from different hooks (`Stop`, `SubagentStop`, task notifications) and one kind keeps the projection rule and the TypeScript port simple. Rejected: an enricher reading `transcriptDir`, because the format is undocumented and the CLI/hook-only rule forbids it.
- **Harness isolation.** `Workflow`, `runId`, `taskId`, `workflowName`, `background_tasks` stay in `internal/adapter/claudecode`; the event and projector see only the neutral keys above (`internal/archtest`).
- **Link rule, default pending the spike.** `explicit` if the spike finds a run or task id on workflow agents' hooks; otherwise `inferred` when exactly one run is `running` in the session and no pending `Agent` call explains the agent (the correlator's existing pending-call match wins first); otherwise no link. Rejected: time-window matching across several runs, because two concurrent runs make it guess, and the TRD R2 rule is to mark rather than guess.
- **Where the link is made.** In the correlator, as a new match step after the pending-call rules, so ordering and `parent_source` stay in one place; it writes a neutral `workflow_run_id` and `workflow_link` (`explicit`/`inferred`) on `agent.spawn`. The projector only folds them. Rejected: linking in the projector, because it would need session-level "in flight" state that the correlator already keeps.
- **Projection.** `State.workflows`: map run id to `{run_id, name, status, started_at, ended_at, error, members, latest}`; `Agent.workflow_run` holds the run id. Status moves only on a `workflow.run` event; `session.end` turns a `running` run into `unknown`. Bounded like other maps (cap and `dropped` counter). Golden sessions: one run, a failed run, two concurrent runs, a run beside an `Agent` call; the README rule table gains the rule for the TypeScript port.
- **Canvas.** A group card per run above its members, reusing `StatusBadge` and the canvas wire rules (dashed for `inferred`). Members stay ordinary `AgentCard`s. Motion uses the canvas's existing transitions and none under `prefers-reduced-motion`. No new UI dependency.

## Spike result applied (stage 1, 2026-12-01)

`spike-workflow-hooks` (archived 2026-12-01, Claude Code 2.1.332, tasks 3.1–3.7) changed three points of the defaults above; the spec text did not need to change (its requirements already name tool results, background-task entries and task notifications as the signals, and an explicit link as "the harness names the run on the agent's hooks").

- **Kind: final name `workflow.run`, ADR-059.** Payload `run_id` and `status` are required and checked by `event.Validate`; `task_id`, `call_id`, `name`, `summary` (capture on only), `error` (content: `error_hash`/`error_len` with capture off), `script_path` are optional. The adapter emits it only from the `Workflow` `PostToolUse` (`runId`, `taskId`, `workflowName`, `summary`, `scriptPath`, `status`, `error`); `PreToolUse` and `PostToolUseFailure` carry no run id. A script that fails its syntax check never reaches the hooks (spike 3.5), so no fixture exists for `error`; the mapping is tested on a variant of the recorded payload.
- **Link rule.** Explicit links come from the adapter at `agent.stop`: the transcript path `<session>/subagents/workflows/<runId>/agent-<id>.jsonl` (now accepted as a transcript path) names the run, giving `workflow_run_id` and `workflow_link: explicit`. The correlator's step (rule 6, after rules 1–5) gives `inferred` at `agent.spawn` only when no spawn call explains the agent and exactly one run is running; `agent_type: workflow-subagent` is not used (a script can set any type, spike 3.6).
- **End signal.** `background_tasks` entries only ever showed `running`, so the end comes from the `<task-notification>` (already a `task_notification` note): the correlator matches its `child_id` to the run's task id or its `call_id` to the `Workflow` call and derives `workflow.run` `done` (`completed`) or `failed` (`failed`, `killed`, `cancelled`). The adapter lists workflow task ids on `Stop`/`SubagentStop` as `workflow_task_ids`; a running run missing from the orchestrator's `turn_end` list becomes `unknown` ("no longer reported", spike 3.7) and a later notification still settles it. Derived events are emitted once per change and `done`/`failed` are final in the correlator.
- **Projection fields.** `State.workflows[run_id]` = `{run_id, task_id, name, summary, status, error, agent_id, members, started_at, ended_at}` (no `latest`: a run card shows the run, not one member; `agent_id` is the launcher, which the card hangs under). `unknown` may later become `done` or `failed`. `dropped.workflows` counts runs refused at the cap (256).
- **Canvas.** A run card (`wf:<run id>`) hangs under the launching agent's card; members hang under the run card instead of their parent and never join an FR-32 run group card. Enter, Space or a click toggles the members (view state only); `unknown` gets a badge word and icon (`status.unknown`).

## Flows

### HLD

The parts this change touches and what is new (decisions: new kind, harness isolation, where the link is made).

```mermaid
flowchart LR
  cc["Claude Code: Workflow tool + workflow agents"] -- "PreToolUse/PostToolUse Workflow, SubagentStart/Stop, Stop background_tasks" --> hk["POST /v1/hooks/claude-code"]
  hk --> ad["adapter: Workflow mapping (new)"]
  ad -- "tool.post + workflow.run (new kind)" --> co["correlator: workflow link step (new)"]
  co --> st[("events.jsonl")]
  st --> pj["projector: State.workflows (new)"]
  pj --> hub["SSE hub"] --> br["browser: reducer + workflow group card (new)"]
```

### LLD

One run from launch to end, with the default link rule (decisions: new kind, link rule).

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant AD as Adapter
  participant CO as Correlator
  participant PJ as Projector
  CC->>AD: PostToolUse Workflow runId wf_1 name review-changes
  AD->>CO: tool.post, workflow.run status launched
  CO->>PJ: workflow.run (run wf_1 running)
  CC->>AD: SubagentStart a1
  AD->>CO: agent.spawn a1
  CO->>CO: no pending Agent call, one run in flight
  CO->>PJ: agent.spawn a1 workflow_run_id wf_1 workflow_link inferred
  CC->>AD: Stop background_tasks wf_1 completed
  AD->>CO: workflow.run status done
  CO->>PJ: workflow.run (run wf_1 done)
```

The link decision for a starting sub-agent (decision: link rule).

```mermaid
flowchart TD
  s["agent.spawn"] --> p{"pending Agent call explains it?"}
  p -- yes --> a["link to Agent parent (existing rule)"]
  p -- no --> h{"harness names a run?"}
  h -- yes --> e["workflow_link explicit"]
  h -- no --> one{"exactly one run running in session?"}
  one -- yes --> i["workflow_link inferred"]
  one -- no --> n["no workflow link"]
```

The run status machine (decision: projection).

```mermaid
stateDiagram-v2
  [*] --> running: workflow.run launched
  [*] --> failed: workflow.run launched with error
  running --> done: workflow.run done
  running --> failed: workflow.run failed
  running --> unknown: session.end without end signal
```

### User flow

An engineer watching a workflow run on the dashboard (decision: canvas).

```mermaid
flowchart LR
  a["Engineer runs a workflow in Claude Code"] --> b["dashboard shows group card: name, Running"]
  b --> c["member agent cards appear under it"]
  c --> d["Enter on the card collapses or expands members"]
  d --> e["card shows Done or Unknown when the run ends"]
```

### System flow

Order of work for one `Workflow` PostToolUse (decisions: new kind, where the link is made).

```mermaid
flowchart LR
  h["PostToolUse Workflow"] --> r["POST /v1/hooks/claude-code, 200 {} written"] --> q["ingest queue"] --> s["session goroutine: adapter events, correlator, redact"] --> l[("append events.jsonl")] --> p["projector Apply"] --> e["SSE event to browser"]
```

### Data stores

What the change reads and writes (decisions: new kind, projection).

```mermaid
flowchart LR
  hook["hook payloads"] --> log[("events.jsonl: workflow.run, agent.spawn with workflow_run_id")]
  log --> mem[("in-memory State.workflows")]
  mem --> api["GET /v1/state, /v1/stream"]
  api --> bs[("browser store: workflows")]
  log -.-> gold[("testdata/sessions workflow goldens")]
```

Rendering: `npx -y @mermaid-js/mermaid-cli` was not run in this planning session (denied earlier in the session); stage 1 renders the diagrams before implementation starts.

## Risks / Trade-offs

- [Workflow agents fire no `SubagentStart` (spike Q2 negative)] → show the run card from the tool call and `background_tasks` only, with "members not reported"; amend the spec before stage 1.
- [Inferred links wrong when a run and an `Agent` call overlap] → the pending-call rule wins first; two runs in flight never link; links are drawn dashed.
- [No end signal (spike Q4 negative)] → status `unknown` at session end; never `done` from time.
- [New kind breaks replay of older logs] → older logs contain no `workflow.run`, so they fold unchanged; NFR-07 golden check.
- [Hook-path cost] → the adapter mapping is one more field lookup on `Workflow` hooks and `background_tasks`; NFR-01 load test reruns.

## Open Questions

- Whether `remote_launched` runs should show anything beyond "launched": **answered 2026-12-01** (stage 2). The Agent SDK reference says `runId` is absent for a cloud run, so the adapter, which needs `runId`, records only the `tool.post` and shows no run card (RESEARCH §5.2, **[reported]**). No spec change for local runs.
