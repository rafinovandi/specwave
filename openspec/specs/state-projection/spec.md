# state-projection Specification

## Purpose

Deterministically derive the dashboard state (session, changes, agents, messages, requests) from an ordered sequence of CrewEvents, so live view, replay, and export always agree.

## Requirements

### Requirement: Deterministic fold
Folding the same ordered event sequence SHALL always produce byte-identical serialized state, independent of wall-clock time or process (FR-72, TRD §11).

#### Scenario: Repeat fold
- **WHEN** a recorded session log is folded twice
- **THEN** both serialized states are identical

#### Scenario: Golden match
- **WHEN** each `testdata/sessions/*.events.jsonl` is folded
- **THEN** the result equals its committed expected projection JSON

### Requirement: Cursor tracks last applied event
The state SHALL record the id of the last applied event as `cursor` (FR-83).

#### Scenario: Cursor after fold
- **WHEN** events with ids A then B are applied
- **THEN** `cursor` is B

### Requirement: Agent lifecycle status
Agent status SHALL follow `queued → running → done` or `failed`, and SHALL be `blocked` while an approval request for that agent is pending (FR-34). The orchestrator is the agent with id `main`.

#### Scenario: Spawn and stop
- **WHEN** `agent.spawn` then `agent.stop` with a successful exit are applied for agent X
- **THEN** X is `running` after the spawn and `done` after the stop

#### Scenario: Failed stop
- **WHEN** `agent.stop` with a failure exit is applied
- **THEN** the agent is `failed`

#### Scenario: Blocked on approval
- **WHEN** `approval.request` for agent X is applied and no decision has followed
- **THEN** X is `blocked`, and returns to `running` after the matching `approval.decision`

### Requirement: Current activity
An agent's `activity` SHALL reflect the summary of its most recent `tool.pre` until the matching `tool.post` or `tool.fail` (FR-30).

#### Scenario: Tool in flight
- **WHEN** `tool.pre` with summary `Bash: go test` is applied for X
- **THEN** X's activity is `Bash: go test`

### Requirement: Bounded message history
The state SHALL keep inter-agent messages in order, newest last, bounded to a fixed capacity, and SHALL truncate each message body to 2,000 characters (FR-44).

#### Scenario: Long body
- **WHEN** a `msg.brief` with a 5,000-character text is applied
- **THEN** the projected message body has 2,000 characters and is marked truncated

#### Scenario: Capacity reached
- **WHEN** more messages than the capacity are applied
- **THEN** the oldest messages are dropped and the newest are kept

### Requirement: Change association
An event carrying `change_id` SHALL create the change in state if absent and associate the event's agent with it; agents without a determinable change SHALL have an empty change id (shown as Unassigned, FR-33).

#### Scenario: First event for a change
- **WHEN** an event with `change_id: add-auth` is applied
- **THEN** `changes["add-auth"]` exists and the event's agent has change id `add-auth`

### Requirement: Tolerance of unknown kinds
Applying an event whose kind the projector does not recognise SHALL leave state unchanged except for `cursor`, and MUST NOT fail (NFR-07).

#### Scenario: Future kind
- **WHEN** an event with kind `future.kind` is applied
- **THEN** only `cursor` changes and no error is returned

### Requirement: Agent model follows the latest event that names one
An agent's projected `model` SHALL be the `agent.model` of the latest applied event for that agent that has a non-empty one, whatever its kind (`session.start`, `usage.tokens`, or any other kind applied to agents; a `note`, `change.sync`, or an unknown kind leaves it unchanged), and an event without one MUST leave it unchanged. The Go projector and the TypeScript reducer SHALL agree on it for every golden session (FR-30, FR-72, NFR-07).

#### Scenario: Model switch
- **WHEN** `session.start` for `main` with `agent.model` `claude-opus-4-5-20251101` is applied, then `usage.tokens` for `main` with `agent.model` `claude-sonnet-4-5-20250929`
- **THEN** `main`'s model is `claude-sonnet-4-5-20250929`

#### Scenario: Reading without a model
- **WHEN** a `usage.tokens` with `unavailable: true` and no `agent.model` is applied to an agent whose model is `claude-sonnet-4-5-20250929`
- **THEN** the agent's model stays `claude-sonnet-4-5-20250929`

#### Scenario: Log written before models were reported
- **WHEN** a golden session recorded before this change, whose `usage.tokens` events carry no `agent.model`, is folded
- **THEN** the result equals its committed expected state unchanged

#### Scenario: Reducer parity
- **WHEN** the golden session `agent-models` is folded by the Go projector and by the TypeScript reducer
- **THEN** both produce its committed expected state

### Requirement: Files touched per agent
Each agent SHALL hold `files`, the distinct files it has written, in order of first write. A `tool.post` whose payload carries `file` (else `file_hash`) SHALL add that value, cut to 256 code points, unless it is already listed or the list holds 64. `tool.pre` and `tool.fail` SHALL add nothing. The Go and TypeScript reducers SHALL fold `files` identically, and a log without `file` keys SHALL fold to empty lists (FR-30, NFR-07).

#### Scenario: Distinct files in order
- **WHEN** `tool.post` events for agent X carry `file` values `/r/a.go`, `/r/b.go`, `/r/a.go`
- **THEN** X's `files` is `["/r/a.go", "/r/b.go"]`

#### Scenario: Failed and pending writes add nothing
- **WHEN** X has a `tool.pre` with `file` `/r/c.go` followed by a `tool.fail` for the same call
- **THEN** X's `files` does not contain `/r/c.go`

#### Scenario: Capture off
- **WHEN** a `tool.post` for X carries `file_hash` `9f2c…` and no `file`
- **THEN** X's `files` contains `9f2c…`

#### Scenario: List is bounded
- **WHEN** X's completed writes name 70 distinct files
- **THEN** X's `files` holds the first 64 of them and no event fails

#### Scenario: Older log
- **WHEN** a log written before this change, whose tool events carry no `file`, is folded
- **THEN** every agent's `files` is `[]` and every other field is as before

#### Scenario: Golden parity
- **WHEN** the golden session `files-touched` is folded by the Go projector and by the TypeScript reducer, whole, event by event, and from a mid-way snapshot
- **THEN** both produce the same `files` for every agent as `files-touched.state.json`
