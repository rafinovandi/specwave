# crew-correlation Specification

## Purpose

Reconstruct the crew tree and the brief, report, relay, follow-up, resume, and error messages between agents from hook events that carry no parent id.

## Requirements

### Requirement: Parent inference from spawn calls
When a sub-agent starts, the system SHALL assign as its parent the agent whose pending spawn call best matches it, preferring a matching tool-use id, then a matching prompt hash, then the oldest pending call of the same sub-agent type, then the oldest pending call that names no sub-agent type (FR-31). When the spawn call's result names the agent it started, the system SHALL set that call's caller as the parent (FR-31).

#### Scenario: Single spawn
- **WHEN** `main` calls the Agent tool with type `backend-engineer` and a `backend-engineer` sub-agent then starts
- **THEN** the sub-agent's parent is `main`

#### Scenario: Six-way parallel fan-out
- **WHEN** `main` issues six Agent calls of mixed types and six sub-agents start interleaved
- **THEN** every sub-agent is attached to `main` and each spawn call is matched exactly once

#### Scenario: Nested spawn
- **WHEN** sub-agent A spawns sub-agent B
- **THEN** B's parent is A

#### Scenario: Spawn call with no type
- **WHEN** `main` calls the Agent tool with no sub-agent type and a `general-purpose` sub-agent then starts with no typed call pending
- **THEN** the sub-agent's parent is `main` with `parent_source: "inferred"`

#### Scenario: Result corrects a type-order guess
- **WHEN** `main` and sub-agent A each call the Agent tool with type `worker`, `main` first, and A's worker starts first
- **THEN** A's worker is first attached to `main` with `parent_source: "inferred"`, and after A's spawn call returns naming that worker, its parent is A with `parent_source: "explicit"`

### Requirement: Link provenance
Each parent link SHALL carry `parent_source`: `explicit` when matched by a harness-supplied id, `inferred` when matched heuristically, `unknown` when no match was found (FR-31).

#### Scenario: Heuristic match
- **WHEN** a sub-agent is matched by type order only
- **THEN** its `parent_source` is `inferred`

#### Scenario: Harness id from the spawn result
- **WHEN** the spawn call's result (or, for a background call, its task notification) names the sub-agent it started
- **THEN** that sub-agent's `parent_source` becomes `explicit`

#### Scenario: No pending call
- **WHEN** a sub-agent starts with no pending spawn call of its type
- **THEN** it is attached to `main` with `parent_source: "unknown"`

### Requirement: Stale intent expiry
A spawn call not matched within 60 s SHALL be discarded and recorded as a `note` event (FR-31, R2).

#### Scenario: Spawn never starts
- **WHEN** an Agent call is observed and no sub-agent starts within 60 s
- **THEN** the intent is discarded and a `note` of type `spawn_unmatched` records it

### Requirement: Brief and report messages
On a match the system SHALL emit a `msg.brief` from parent to child carrying the spawn prompt; on the spawn call's completion it SHALL emit a `msg.report` from child to parent carrying the child's report (its final message, which is the tool result's text); on failure a `msg.error` (FR-40). A background spawn call's immediate result SHALL NOT produce a report; its task notification SHALL (FR-40).

#### Scenario: Brief then report
- **WHEN** a spawn is matched and later its tool call completes
- **THEN** a `msg.brief` parent→child and a `msg.report` child→parent are recorded, in that order

#### Scenario: Spawn failure
- **WHEN** the spawn tool call fails
- **THEN** a `msg.error` child→parent is recorded

#### Scenario: Background report
- **WHEN** a background spawn call returns at once with status `async_launched` and later its task notification arrives with the result
- **THEN** no `msg.report` is recorded for the immediate return, and a `msg.report` child→parent carrying the notification's result follows the notification

### Requirement: Relay classification
A brief from the orchestrator to agent B SHALL be classified `msg.relay` with `via` set to agent A when it is sent within 30 s of a report from A and contains a substring of at least 80 characters of that report (FR-41).

#### Scenario: Relayed report
- **WHEN** A reports text R and within 30 s `main` briefs B with a prompt containing 100 characters of R
- **THEN** the message to B is `msg.relay` with `via: A`

#### Scenario: Unrelated brief
- **WHEN** `main` briefs B within 30 s with no 80-character overlap
- **THEN** the message is `msg.brief`

#### Scenario: Content not captured
- **WHEN** `store.capture_content` is `false` and `main` briefs B right after A reported
- **THEN** the message is not `msg.relay`, because neither text is stored

### Requirement: Follow-up and resume classification
A brief to a new run of a role (same parent, sub-agent type, and change) whose earlier run has already reported SHALL be classified `msg.followup`; a brief that resumes an agent that previously stopped, under the same id, SHALL be classified `msg.resume` (FR-41).

#### Scenario: Follow-up
- **WHEN** `main` spawns `reviewer` for a change, the reviewer reports, and `main` spawns `reviewer` again for the same change
- **THEN** the second run's message is `msg.followup`

#### Scenario: Resume
- **WHEN** an agent of a given id stops and is later briefed again under the same id
- **THEN** the message is `msg.resume`

### Requirement: Run grouping
Repeated runs of the same role under the same parent and change SHALL be projected as one run group with a run count, shown as one agent card (FR-32).

#### Scenario: Three runs
- **WHEN** `main` spawns `reviewer` three times sequentially for one change
- **THEN** the projection has one `reviewer` run group for `main` and that change, with `runs: 3`, the three runs as its members and the third as `latest`
