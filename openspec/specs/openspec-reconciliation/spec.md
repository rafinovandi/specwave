# openspec-reconciliation Specification

## Purpose

Reconciles Specwave's view of every OpenSpec change with the OpenSpec CLI's own JSON output, so stage status, task progress, and archive state shown on the dashboard match what OpenSpec reports.

## Requirements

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
A `change.sync` result SHALL replace any inferred stage status for the stages it covers, and a `stage.enter` or `stage.exit` event derived from a skill or an `openspec` command SHALL NOT replace a stage status of `done`, `blocked`, or `failed` (FR-22). A `queued` status from the CLI means only that the artifact is not done; it SHALL NOT lower a stage an agent signal shows as `running`.

#### Scenario: Inference disagrees
- **WHEN** inference marked `design` running for `add-auth` but the CLI reports the `design` artifact done
- **THEN** the projection shows `design` as done

#### Scenario: Late skill signal after the CLI
- **WHEN** the CLI has reported `proposal` done for `add-auth` and later a propose skill is invoked for it
- **THEN** the projection keeps `propose` as done

#### Scenario: Artifact not done does not cancel activity
- **WHEN** an agent signal shows `design` running and the CLI then reports the `design` artifact ready
- **THEN** the projection keeps `design` as running until the CLI reports it done

#### Scenario: Resynchronised viewer
- **WHEN** a viewer rebuilds its state from `/v1/state` and then receives a late skill signal for a stage the CLI reported done
- **THEN** it keeps the stage done, exactly as the server does

### Requirement: Stage status from the artifact graph
Per-stage status SHALL be `done` when its artifact is done, `blocked` when it is blocked or has missing dependencies, and `queued` when it is ready; the CLI never reports `running` for a planning stage, which only agent activity shows. `apply` SHALL be `running` while `0 < completedTasks < totalTasks`, `done` when all tasks are complete, and `queued` otherwise; it is never `blocked`. `explore` and `verify` have no artifact and are not reported (FR-23).

#### Scenario: Apply in progress
- **WHEN** the CLI reports 3 of 8 tasks complete and all planning artifacts done
- **THEN** `apply` is `running` and `propose`, `specs`, `design`, `tasks` are `done`

#### Scenario: Blocked artifact
- **WHEN** the CLI reports `tasks` with missing dependencies
- **THEN** the `tasks` stage is `blocked`

#### Scenario: Ready artifact
- **WHEN** the CLI reports `specs` and `design` ready after `proposal` is done
- **THEN** both stages are `queued`

### Requirement: Archive detection
The system SHALL mark a change archived when a change it was tracking leaves the CLI's change list and a folder for it, named `YYYY-MM-DD-<change-id>`, is under `openspec/changes/archive/`; it SHALL read directory names only (FR-24, ADR-009).

#### Scenario: Change archived
- **WHEN** `add-auth` leaves the CLI's list and `openspec/changes/archive/2026-11-28-add-auth/` exists
- **THEN** change `add-auth` is marked archived and its `archive` stage is `done`

#### Scenario: Folder contents not read
- **WHEN** the archived change's folder cannot be read
- **THEN** the change is still marked archived, because only the directory name is used

### Requirement: Projection of reconciliation
The projection SHALL read `change.sync` members only when valid: task counts that are integers from 0 to 1,000,000, stage ids and statuses from the known sets, `archived` only as a boolean, and the session `openspec` status only as an object; anything else leaves the field as it was, so a malformed or future event never corrupts state (FR-23, NFR-07).

#### Scenario: Invalid members
- **WHEN** a `change.sync` carries `completedTasks: "3"`, `totalTasks: 1.5`, and a stage with an unknown status
- **THEN** the change's counts and stages are unchanged

### Requirement: Works without OpenSpec
When the OpenSpec CLI is not installed or fails, the system SHALL record the reason in the session state (`openspec.state` `unavailable` and a `reason` word: `cli_missing`, `no_openspec_root`, `timeout`, `exit_error`, `bad_json`, `output_too_large`, `no_cwd`, `internal_error`), produce no stage events from the CLI, and keep crew and message features working (FR-25). The state returns to `available` on the first cycle that succeeds.

#### Scenario: CLI missing
- **WHEN** `openspec` is not on `PATH`
- **THEN** the session state carries `openspec.state` `unavailable` with reason `cli_missing` and no stage events are produced from the CLI

#### Scenario: Not an OpenSpec project
- **WHEN** `openspec list --json` exits with code 1 and reports `no_openspec_root`
- **THEN** the session state carries reason `no_openspec_root`

#### Scenario: Recovery
- **WHEN** a later cycle succeeds after a failed one
- **THEN** the session state carries `openspec.state` `available` and the changes are reported again

### Requirement: Version tolerance
The system SHALL accept any OpenSpec version and never refuse to start because of it; versions below 1.11 or above the tested range (1.11 through 2.2) SHALL produce a non-blocking notice (`version_below_supported`, `version_above_tested`, `version_unknown`) in the session state and fields that are present SHALL still be used (FR-26). The version is read once per session from `openspec --version` and is metadata, never OpenSpec state (ADR-047).

#### Scenario: Unknown newer version
- **WHEN** the CLI reports version 3.0.0 and adds unknown JSON fields
- **THEN** reconciliation proceeds using known fields and the session state carries the notice `version_above_tested` and version `3.0.0`

#### Scenario: Recorded versions
- **WHEN** the recorded CLI output of 1.11.0, 1.17.0, and 2.2.0 is reconciled
- **THEN** every change, artifact status, and task count is read from each

### Requirement: Reconcile request from stage detection
The system SHALL run a reconciliation immediately when stage detection requests one, even when the session has been idle, and SHALL coalesce requests made while a cycle runs into one further cycle (FR-22, ARCHITECTURE §7.1).

#### Scenario: Signal while idle
- **WHEN** stage detection requests a reconciliation 10 minutes after the last session activity
- **THEN** the CLI runs once and a changed task count is reported

### Requirement: Reconciliation never blocks hooks
CLI runs SHALL happen outside the hook request path and SHALL NOT delay any hook response (NFR-01, NFR-05).

#### Scenario: CLI slow during a burst
- **WHEN** a reconciliation is running while 200 hook events per second arrive
- **THEN** hook acknowledgement stays within the NFR-01 budget
