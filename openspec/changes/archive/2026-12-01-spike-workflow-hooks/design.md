# Design

## Context

See proposal.md. Documented (2026-11-30): the tool name `Workflow` and its permission rules; `WorkflowInput` (`script`, `name`, `scriptPath`, `args`, `resumeFromRunId`); `WorkflowOutput` (`status` `async_launched`/`remote_launched`, `taskId`, `taskType`, `workflowName`, `runId`, `summary`, `transcriptDir`, `scriptPath`, `warning`, `error`); sub-agent tool hooks carry `agent_id` and `agent_type`; `Stop` and `SubagentStop` carry `background_tasks` entries with `type` (`workflow` among the values), `status`, `description`, and `name` for workflow tasks. Not documented: whether `PreToolUse`/`PostToolUse` fire for `Workflow` and with which `tool_response`; whether workflow agents fire `SubagentStart`/`SubagentStop`; any field linking an agent to a run, phase or `label`; how a run's end reaches hooks.

## Goals / Non-Goals

**Goals:** a yes/no answer with evidence for each question in Decisions; recorded, anonymised payloads; a recommendation for how `add-workflow-runs` links agents to runs.

**Non-Goals:** any product code; cloud (`remote_launched`) runs; reading run files on disk; other harnesses.

## Decisions

- **Log-only command hooks.** The same rig shape as `spike-hook-response-scope`: a scratch plugin whose command hooks append stdin to a per-run log and print nothing (empty body), registered for `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `SubagentStart`, `SubagentStop`, `Stop`, `Notification`, `TaskCreated`, `TaskCompleted`, `SessionEnd`. Rejected: HTTP hooks into a running Specwave, because `add-hook-ingest` is not merged and the spike must not depend on it.
- **Questions, each with a pass criterion from the logs:**
  - Q1 `Workflow` visibility: a `PreToolUse` and a `PostToolUse` with `tool_name` `Workflow`; record `tool_input` keys and the `tool_response` keys, compared with `WorkflowOutput`.
  - Q2 workflow agents: a `SubagentStart`/`SubagentStop` per agent the script starts; record `agent_type`, `agent_id`, any field naming the run, phase or label, and the delay after the `Workflow` `PostToolUse`.
  - Q3 agent tool calls: `PreToolUse`/`PostToolUse` from inside a workflow agent carry that agent's `agent_id`.
  - Q4 run end: what changes when the run finishes — a `background_tasks` entry with `type` `workflow` disappearing or changing `status` on the next `Stop`/`SubagentStop`, a `<task-notification>` in `UserPromptSubmit`, a `Notification`, or nothing.
  - Q5 failure: a script that fails its syntax check returns `status: "async_launched"` with `error`; record the hook view.
  - Q6 concurrency: a run and a plain `Agent` call at the same time; record whether the two kinds of agent can be told apart from hook fields alone.
- **Decision rule for `add-workflow-runs`:** if Q2 shows a run or task id on workflow agents' hooks, links are `explicit`; if not, links are `inferred` only when exactly one workflow run is in flight in the session and the agent is not explained by a pending `Agent` call, and otherwise not made. Q4 decides whether a run's end is shown as `done` or only as "no longer reported".
- **Fixture naming:** `workflow-pre-tool-use.json`, `workflow-post-tool-use.json`, `workflow-post-tool-use-error.json`, `workflow-subagent-start.json`, `workflow-subagent-stop.json`, `workflow-stop-background-tasks.json`, plus any end signal found, in the recorded version's directory with the existing anonymisation rules (`/workspace/...` paths, fixed session ids).

## Flows

### HLD

The throwaway rig between Claude Code and a log, and where the results go (decision: log-only command hooks).

```mermaid
flowchart LR
  cc["Claude Code: main + Workflow run (2 phases, 3 agents) + 1 Agent call"] -- "all hook events" --> rig["scratch plugin command hooks (new, throwaway, empty body)"]
  rig --> log[("scratch payload log per run")]
  log --> fx[("testdata/hooks/claude-code/version/workflow-*.json")]
  log --> docs["RESEARCH §5.2 §9, TRD §13 risk row"]
  docs --> next["add-workflow-runs spec and design"]
```

### LLD

The run the spike records and the questions each hook answers (decision: questions and pass criteria).

```mermaid
sequenceDiagram
  participant M as Main
  participant CC as Claude Code
  participant H as Rig hook
  participant W as Workflow agents
  M->>CC: Workflow tool call
  CC->>H: PreToolUse tool_name Workflow (Q1)
  CC->>H: PostToolUse tool_response runId taskId (Q1, Q5)
  CC->>W: start agents per phase
  CC->>H: SubagentStart per agent? run id field? (Q2)
  W->>CC: tool calls
  CC->>H: PreToolUse with agent_id (Q3)
  CC->>H: SubagentStop per agent (Q2)
  CC->>H: Stop background_tasks type workflow, then end signal? (Q4)
```

The decision rule applied to the answers (decision: decision rule for `add-workflow-runs`).

```mermaid
flowchart TD
  q2{"Q2: run or task id on workflow agent hooks?"}
  q2 -- yes --> e["links explicit"]
  q2 -- no --> one{"exactly one run in flight and no pending Agent call?"}
  one -- yes --> i["link inferred"]
  one -- no --> n["no link, agent shown outside any run"]
  q4{"Q4: end signal in hooks?"}
  q4 -- yes --> d["run status done or failed"]
  q4 -- no --> g["run shown as no longer reported"]
```

### User flow

What the maintainer does, from rig to recommendation (decision: questions and pass criteria).

```mermaid
flowchart LR
  a["Maintainer loads scratch plugin with --plugin-dir"] --> b["runs the saved two-phase workflow"]
  b --> c["runs the syntax-error workflow"]
  c --> d["runs a workflow next to an Agent call"]
  d --> e["reads logs, answers Q1 to Q6"]
  e --> f["saves anonymised fixtures and writes verified results"]
```

### System flow

The order of events inside one recorded run (decision: log-only command hooks).

```mermaid
flowchart LR
  h1["PreToolUse Workflow"] --> h2["PostToolUse Workflow"] --> h3["SubagentStart x3?"] --> h4["agent PreToolUse/PostToolUse"] --> h5["SubagentStop x3?"] --> h6["Stop with background_tasks"] --> h7["end signal?"]
  h1 & h2 & h3 & h4 & h5 & h6 & h7 --> log[("payload log")]
```

### Data stores

What the spike reads and writes (decision: fixture naming).

```mermaid
flowchart LR
  tr[("Claude Code transcripts, read only for cross-checks")] -.-> notes["spike notes in scratchpad"]
  log[("scratch payload log")] --> anon["anonymise paths and ids"] --> fx[("testdata/hooks/claude-code/version/workflow-*.json")]
  log --> rs[("docs/RESEARCH.md")]
```

Rendering: `npx -y @mermaid-js/mermaid-cli` was not run in the planning session (the command was denied there), and stage 1 (2026-12-01) was denied it again by the session permission check, so the diagrams are unrendered (tasks.md 1.4).

## Risks / Trade-offs

- [Workflow behaviour differs by Claude Code version] → record the version; fixtures go in that version's directory; RESEARCH rows carry the version.
- [Workflow agents fire no hooks at all] → the spike records that as the answer; `add-workflow-runs` then shows only the run card from the `Workflow` tool call and says so.
- [The rig leaks real paths or prompts into fixtures] → anonymise with the existing rules and grep for `/Users/`, `/home/`, `private/tmp`, `scratchpad` before saving.
- [Concurrency results are timing-dependent] → run Q6 at least twice and record both.
