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
For every failed check, doctor SHALL print the reason and exactly one remediation command, and SHALL exit non-zero (FR-05). A remediation that removes a refused `.specwave/` entry SHALL name it only when its project-relative path does not start with `-`, holds only ASCII letters, digits, `.`, `_`, `-`, `/`, space, and on Windows `\` with no part ending in a space or dot, quoted when it holds a space; any other path MUST get a fix that names no entry, never an escaped name (SEC-05).

#### Scenario: Hooks not wired
- **WHEN** the plugin's hooks are not registered for `PermissionRequest`
- **THEN** doctor reports that check as failed, names the missing event, prints one command that fixes it, and exits non-zero

#### Scenario: Port owned by another process
- **WHEN** port 4777 is held by a process that is not Specwave
- **THEN** doctor names that process and prints one remediation command

#### Scenario: Refused entry with a plain name
- **WHEN** on POSIX `.specwave/run/a b` is a symbolic link and the user runs `specwave doctor`
- **THEN** the runtime-files check fails and its one remediation is `rm -f '.specwave/run/a b'`, which `sh` and fish both read as one argument naming that link, and doctor exits non-zero

#### Scenario: Backslash or quote in a name on POSIX
- **WHEN** on POSIX a symbolic link under `.specwave/` has a name holding a backslash, a single quote, or a double quote (for example `x\'` or `it's`) and the user runs `specwave doctor`
- **THEN** the runtime-files check fails and its one remediation is `find .specwave ! -type d ! -type f -exec rm -f {} +`, the remediation does not contain that name, and doctor exits non-zero

#### Scenario: Typographic quote in a name on Windows
- **WHEN** on Windows a link under `.specwave\` has a name holding a typographic quote (U+2018, U+2019, U+201A, U+201B, U+201C, U+201D, or U+201E) and the user runs `specwave doctor`
- **THEN** the runtime-files check fails and its one remediation is `dir /AL /S .specwave`, the remediation does not contain that name, and doctor exits non-zero

#### Scenario: Trailing space or dot in a name on Windows
- **WHEN** on Windows a refused entry's project-relative path has a part ending in a space or a dot (for example `.specwave\x ` or `.specwave\x.`) and the user runs `specwave doctor`
- **THEN** the one remediation is `dir /AL /S .specwave`, never a `del` or `rmdir` that Win32 would resolve to the neighbouring entry `.specwave\x`, and the remediation does not contain that name

#### Scenario: Name starting with a dash
- **WHEN** on POSIX the project-relative path of a refused link starts with `-`
- **THEN** the one remediation is `find .specwave ! -type d ! -type f -exec rm -f {} +`, never an `rm` that would read the path as an option

#### Scenario: Refused directory with an unprintable name
- **WHEN** the refused runtime entry is a directory whose path fails the allowlist (for example it holds `$`, a backtick, or a non-ASCII letter)
- **THEN** the server health check's one remediation is `ls -laR .specwave` on POSIX and `dir /AL /S .specwave` on Windows, and it does not contain that path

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
