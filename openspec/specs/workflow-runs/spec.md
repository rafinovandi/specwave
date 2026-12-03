# workflow-runs Specification

## Purpose

Shows each Claude Code workflow run as one group with its name, status and member agents, so a viewer can see which background agents belong to which run and whether the run has finished.

## Requirements

### Requirement: Workflow run recognised from the tool call
The system SHALL record a workflow run when the harness reports a `Workflow` tool call, with the run's name, run id, task id and launch status as the harness supplies them, and SHALL keep harness field names inside the adapter (FR-36, TRD §9 harness isolation).

#### Scenario: Run launched
- **WHEN** Claude Code reports a `Workflow` tool call whose result has status `async_launched`, run id `wf_abc123` and workflow name `review-changes`
- **THEN** the event log holds a workflow run event with run id `wf_abc123`, name `review-changes` and status `launched`, and `GET /v1/state` lists one workflow run with that name and status `running`

#### Scenario: Script fails its check
- **WHEN** the `Workflow` tool result has status `async_launched` and a non-empty `error`
- **THEN** the projection shows that run with status `failed` and no member agents

#### Scenario: Unknown harness fields
- **WHEN** the `Workflow` tool result carries fields the adapter does not know
- **THEN** the run is still recorded from the known fields and the hook response is unchanged

### Requirement: Run status follows harness signals only
A workflow run's status SHALL change only on a harness signal (a later tool result, a background-task entry, or a task notification) and SHALL be `unknown` rather than guessed when no signal arrives; Specwave MUST NOT mark a run `done` from elapsed time alone (FR-36, FR-34).

#### Scenario: Run reported finished
- **WHEN** a later hook reports the run's background task as completed
- **THEN** the run's status becomes `done` and its end time is set

#### Scenario: No end signal
- **WHEN** the session ends while the run is still `running` and no end signal arrived
- **THEN** the run's status becomes `unknown`, not `done`

### Requirement: Agents linked to a run only on evidence
An agent SHALL be linked to a workflow run as `explicit` when the harness names the run on the agent's hooks, as `inferred` only under the rule recorded from `spike-workflow-hooks` (by default: exactly one run is in flight in the session and no pending `Agent` call explains the agent), and SHALL NOT be linked otherwise (FR-37, FR-31, TRD R2).

#### Scenario: One run in flight
- **WHEN** one workflow run is `running` in the session, no `Agent` call is pending, and a sub-agent starts
- **THEN** the projection lists that agent as a member of the run with link source `inferred`

#### Scenario: Two runs in flight
- **WHEN** two workflow runs are `running` in the same session and a sub-agent starts with no field naming either run
- **THEN** the agent is not linked to either run and appears as an ordinary sub-agent

#### Scenario: Agent spawned by an Agent call during a run
- **WHEN** a workflow run is `running` and the orchestrator's pending `Agent` call explains the next sub-agent
- **THEN** that agent is linked to its `Agent` call's parent, not to the run

### Requirement: Replay produces the same runs
Folding the same event log SHALL produce the same workflow runs, members and statuses in the live view, in replay, in the HTML export, and in the TypeScript reducer, checked by shared golden sessions (FR-37, FR-72, NFR-07).

#### Scenario: Golden session folds identically
- **WHEN** the golden session with two workflow runs is folded by the Go projector and by the TypeScript reducer
- **THEN** both produce the expected state file byte for byte after canonical encoding

### Requirement: Workflow run shown as a group card
The crew canvas SHALL show each workflow run as a group card with its name, status shown as a word and an icon, member count, and member agent cards beneath it; inferred member links SHALL be drawn dashed (FR-36, FR-37, FR-30, FR-85).

#### Scenario: Running run with three members
- **WHEN** the projection holds a `running` workflow run `review-changes` with three member agents
- **THEN** the canvas shows a group card reading `review-changes`, the word "Running" with its icon, "3 agents", and three agent cards under it

#### Scenario: Failed run
- **WHEN** a workflow run's status is `failed`
- **THEN** its group card shows the word "Failed" with its icon, never colour alone

### Requirement: Keyboard and motion
Group cards SHALL be reachable and expandable with the keyboard, and their appearance and member animation SHALL be replaced by an instant change when `prefers-reduced-motion` is set (FR-84, NFR-09).

#### Scenario: Keyboard expand
- **WHEN** a viewer tabs to a workflow group card and presses Enter
- **THEN** the card toggles between showing and hiding its member cards, and focus stays on the card

#### Scenario: Reduced motion
- **WHEN** `prefers-reduced-motion: reduce` is set and a new member agent joins a run
- **THEN** the member card appears without animation

### Requirement: Workflow text rendered as text
Workflow names, summaries and error messages SHALL be rendered as text nodes only, never as HTML (SEC-09).

#### Scenario: Markup in a workflow name
- **WHEN** a workflow run's name is `<img src=x onerror=alert(1)>`
- **THEN** the group card shows those characters literally and no element is created

### Requirement: No hook response change
Recognising workflow runs MUST NOT change any hook response: the hook endpoint MUST answer a `Workflow` tool hook exactly as it answers any other tool hook, and MUST NOT emit `updatedInput`, `continue`, or a permission decision because of a workflow (FR-12, NFR-05).

#### Scenario: Workflow PreToolUse
- **WHEN** Claude Code posts a `PreToolUse` hook with `tool_name` `Workflow`
- **THEN** the response is `200` with body `{}`, the same as for a `Bash` tool hook
