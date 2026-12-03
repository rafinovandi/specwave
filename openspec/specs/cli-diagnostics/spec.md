# cli-diagnostics Specification

## Purpose

Lets users and the `/specwave` skill see whether Specwave is running and correctly wired, and tells them how to fix each problem it finds.

## Requirements

### Requirement: Status reports server and session state
`specwave status` SHALL report whether the server is running, its port, PID, version, the dashboard URL without the token, the current session id, the event count, and each change's id and current stage (TRD §7.1).

#### Scenario: Server running
- **WHEN** the server is running with an active session and the user runs `specwave status`
- **THEN** the output shows the port, version, session id, event count, and one line per change with its current stage

#### Scenario: Server not running
- **WHEN** no server is running and the user runs `specwave status`
- **THEN** the output says the server is not running, names the start command, and the command exits within 1 second

### Requirement: Status has a stable JSON form
`specwave status --json` SHALL print one JSON object with fields `running`, `port`, `pid`, `version`, `url`, `session`, and `changes`. The token MUST NOT appear in any output (FR-90, SEC-02).

#### Scenario: JSON output
- **WHEN** the user runs `specwave status --json`
- **THEN** stdout is a single valid JSON object containing those fields and no token

### Requirement: Doctor runs every installation check
`specwave doctor` SHALL check the harness version against the supported minimum, OpenSpec CLI presence and version, port availability or ownership, hook wiring for every required hook event, `.specwave/` directory and file modes, and server health (FR-05, FR-14).

#### Scenario: All checks pass
- **WHEN** every check passes
- **THEN** doctor prints one passing line per check and exits 0

### Requirement: Each failed check has one remediation
For every failed check, doctor SHALL print the reason and exactly one remediation command, and SHALL exit non-zero (FR-05).

#### Scenario: Hooks not wired
- **WHEN** the plugin's hooks are not registered for `PermissionRequest`
- **THEN** doctor reports that check as failed, names the missing event, prints one command that fixes it, and exits non-zero

#### Scenario: Port owned by another process
- **WHEN** port 4777 is held by a process that is not Specwave
- **THEN** doctor names that process and prints one remediation command

### Requirement: OpenSpec version never fails the install
An OpenSpec CLI that is missing, older than 1.11, or of unknown version SHALL be reported as a warning, not a failure (FR-26).

#### Scenario: Unknown OpenSpec version
- **WHEN** `openspec --version` prints a version doctor does not recognise
- **THEN** doctor prints a warning that the pipeline may be incomplete and does not count it as a failed check

### Requirement: Diagnostics are read-only
`status` and `doctor` MUST NOT start the server, change configuration, edit hook files, or write to the event log (FR-05, NFR-05).

#### Scenario: Doctor with server down
- **WHEN** the user runs `specwave doctor` with no server running
- **THEN** no server process is started and no file under `.specwave/` is created or modified
