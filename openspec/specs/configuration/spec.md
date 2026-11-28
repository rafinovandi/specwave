# configuration Specification

## Purpose

Defines the user-tunable settings of specwave, their defaults, the sources they are read from, and how conflicts between those sources resolve.

## Requirements

### Requirement: Documented defaults
With no flags, environment, or files, the server SHALL use the defaults in TRD §7.3, including `port` 4777, `approval.hold_seconds` 120, `interaction.steer` false, `interaction.pause_max_seconds` 600, `openspec.poll_seconds` 5, `store.dir` `./.specwave`, `store.capture_content` true, `export.redact` true, and `ui.language` `auto`.

#### Scenario: No configuration present
- **WHEN** the server starts in a directory with no config files and no `SPECWAVE_*` variables
- **THEN** the effective configuration equals the TRD §7.3 defaults

### Requirement: Source precedence
Each key SHALL resolve from the highest-priority source that sets it, in order: command-line flag, environment variable, project file `./.specwave/config.yaml`, user file `~/.config/specwave/config.yaml`, default (TRD §7.3).

#### Scenario: Flag beats project file
- **WHEN** the project file sets `port: 5000` and the user runs `specwave serve --port 6000`
- **THEN** the server uses port 6000

#### Scenario: Project file beats user file
- **WHEN** the user file sets `interaction.steer: true` and the project file sets `interaction.steer: false`
- **THEN** steering is disabled

#### Scenario: Environment beats files
- **WHEN** `SPECWAVE_OPENSPEC_POLL_SECONDS=10` is set and the project file sets `openspec.poll_seconds: 3`
- **THEN** the poll interval is 10 seconds

### Requirement: Invalid values rejected
A value of the wrong type or outside its allowed range SHALL stop `serve` with a non-zero exit and a message naming the key, the source, and the allowed values (TRD §7.3).

#### Scenario: Invalid language
- **WHEN** the project file sets `ui.language: fr`
- **THEN** `serve` exits non-zero and the message names `ui.language`, the project file, and `en`, `id`, `auto`

### Requirement: Unknown keys tolerated
Unknown keys SHALL produce a warning in the server log and MUST NOT prevent the server from starting (TRD §7.3).

#### Scenario: Typo in a key
- **WHEN** the project file contains `aproval.hold_seconds: 60`
- **THEN** the server starts with defaults and logs a warning naming the unknown key

### Requirement: Hold window below hook timeout
`approval.hold_seconds` SHALL be at most 140 seconds, leaving a margin below the 150 s PermissionRequest hook timeout; a larger value MUST be rejected at start and MUST NOT be clamped silently (ARCHITECTURE §7.4, FR-60).

#### Scenario: Hold window too long
- **WHEN** configuration sets `approval.hold_seconds: 200`
- **THEN** `serve` exits non-zero explaining that the hold window must be at most 140 s because the hook timeout is 150 s

#### Scenario: Hold window at the limit
- **WHEN** configuration sets `approval.hold_seconds: 140`
- **THEN** `serve` starts and uses 140 s unchanged
