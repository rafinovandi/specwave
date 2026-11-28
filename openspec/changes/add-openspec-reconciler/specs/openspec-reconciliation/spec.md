# Spec Delta

## Purpose

Reconciles Specwave's view of every OpenSpec change with the OpenSpec CLI's own JSON output, so stage status, task progress, and archive state shown on the dashboard match what OpenSpec reports.

## ADDED Requirements

### Requirement: State read through CLI JSON only
The system SHALL read OpenSpec state only from `openspec status --all --json` and `openspec list --json` output and SHALL NOT parse OpenSpec markdown files (FR-22, G2, ADR-009).

#### Scenario: Task count source
- **WHEN** the dashboard shows `3 / 8` tasks for a change
- **THEN** both numbers come from `completedTasks` and `totalTasks` in `openspec list --json`

### Requirement: Reconciliation cadence
The system SHALL reconcile immediately on a reconcile request and every `openspec.poll_seconds` while the session has had activity in the last 60 seconds, and SHALL NOT poll while the session is idle (FR-22).

#### Scenario: Manual task edit
- **WHEN** a user ticks a task in `tasks.md` by hand during an active session with the default interval
- **THEN** the task count shown updates within 5 seconds

#### Scenario: Idle session
- **WHEN** a session has had no events for more than 60 seconds
- **THEN** no OpenSpec command is run until the next event or reconcile request

### Requirement: Bounded CLI runs
Each CLI invocation SHALL time out after 3 seconds, and a new cycle SHALL be skipped while the previous one is still running (FR-22, NFR-05, ARCHITECTURE §7.1).

#### Scenario: Hanging CLI
- **WHEN** `openspec status --all --json` does not exit within 3 seconds
- **THEN** the process is killed, the cycle is recorded as failed, and the next cycle runs on schedule

### Requirement: CLI output wins over inference
A `change.sync` result SHALL replace any inferred stage status for the stages it covers (FR-22).

#### Scenario: Inference disagrees
- **WHEN** inference marked `design` running for `add-auth` but the CLI reports the `design` artifact done
- **THEN** the projection shows `design` as done

### Requirement: Stage status from the artifact graph
Per-stage status SHALL be `done` when its artifact is done, `blocked` when it has missing dependencies, `running` when it is the active stage, and `queued` otherwise; `apply` SHALL be `running` while `0 < completedTasks < totalTasks` and `done` when all tasks are complete (FR-23).

#### Scenario: Apply in progress
- **WHEN** the CLI reports 3 of 8 tasks complete and all planning artifacts done
- **THEN** `apply` is `running` and `propose`, `specs`, `design`, `tasks` are `done`

#### Scenario: Blocked artifact
- **WHEN** the CLI reports `tasks` with missing dependencies
- **THEN** the `tasks` stage is `blocked`

### Requirement: Archive detection
The system SHALL mark a change archived when a folder for it appears under `openspec/changes/archive/`, matching names of the form `YYYY-MM-DD-<change-id>` (FR-24).

#### Scenario: Change archived
- **WHEN** `openspec/changes/archive/2026-11-28-add-auth/` appears
- **THEN** change `add-auth` is marked archived and its `archive` stage is `done`

### Requirement: Works without OpenSpec
When the OpenSpec CLI is not installed or fails, the system SHALL record the reason, hide stage data for the session, and keep crew and message features working (FR-25).

#### Scenario: CLI missing
- **WHEN** `openspec` is not on `PATH`
- **THEN** the session state carries an OpenSpec-unavailable reason and no stage events are produced from the CLI

### Requirement: Version tolerance
The system SHALL accept any OpenSpec version and never refuse to start because of it; versions below 1.11 or above the tested range SHALL produce a non-blocking notice and fields that are present SHALL still be used (FR-26).

#### Scenario: Unknown newer version
- **WHEN** the CLI reports version 3.0.0 and adds unknown JSON fields
- **THEN** reconciliation proceeds using known fields and the session state carries a version notice

### Requirement: Reconciliation never blocks hooks
CLI runs SHALL happen outside the hook request path and SHALL NOT delay any hook response (NFR-01, NFR-05).

#### Scenario: CLI slow during a burst
- **WHEN** a reconciliation is running while 200 hook events per second arrive
- **THEN** hook acknowledgement stays within the NFR-01 budget
