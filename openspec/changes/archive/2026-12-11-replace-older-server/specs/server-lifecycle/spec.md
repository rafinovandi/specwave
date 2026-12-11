# Spec Delta

## MODIFIED Requirements

### Requirement: Idempotent start
`specwave serve` SHALL attach to a running server for the same project whose version is the same or newer, instead of starting a second process (FR-04); an older one is replaced ("Replace an older server on start"). Overlapping starts SHALL be serialized: exactly one starts a server and the others attach, whatever the port, `0` included. Without OS file lock support, `serve` SHALL start without it rather than fail.

#### Scenario: Second serve call
- **WHEN** `specwave serve` is run twice in the same project
- **THEN** exactly one server process remains and the second call reports the existing URL and exits 0

#### Scenario: Overlapping starts with port 0
- **WHEN** two or more `specwave serve --detach --quiet --port 0` start at the same moment in one project, as the plugin's `SessionStart` and first-prompt start commands can
- **THEN** every call exits 0 and exactly one server process remains
- **AND** `.specwave/run/server.json` names that process and its `/healthz` answers with its pid

#### Scenario: File system without advisory locks
- **WHEN** `specwave serve` runs in a project whose `.specwave/run/` file system rejects the start lock as unsupported (`ENOTSUP`, `EOPNOTSUPP`, `ENOSYS` or `ENOLCK` on Unix, `ERROR_NOT_SUPPORTED` or `ERROR_INVALID_FUNCTION` on Windows)
- **THEN** it starts the server without the lock, as before the lock existed, and does not exit 1 for the lock
- **AND** a lock file that fails the runtime-file check (SEC-05) still makes it exit 1

### Requirement: Port conflict message
When the port is held by a process that is not this project's specwave server, `serve` SHALL exit non-zero and name the owning process when the OS reports it; when that process is another project's specwave server, the message SHALL also name its version, and `serve` MUST NOT stop it (ADR-007, ARCHITECTURE §15).

#### Scenario: Port taken by another program
- **WHEN** another program listens on 4777 and the user runs `specwave serve`
- **THEN** the command exits non-zero with a message naming the port and, where available, the owning process

#### Scenario: Port taken by another project's older server
- **WHEN** a specwave server of version 0.1.0 for a different project answers `/healthz` on the configured port, this project has no record of it, and the user runs `specwave 0.2.0 serve`
- **THEN** the command exits non-zero with a message naming the port, `specwave` and `version 0.1.0`, and that server keeps running

## ADDED Requirements

### Requirement: Replace an older server on start
When this project's recorded server is live and its version, as its `/healthz` reports it, is older than the binary's own by SemVer order (a prerelease sorts below its release, build metadata ignored), `serve` (foreground, `--detach`, and the hook-started `serve --detach --quiet`) SHALL stop it by the checks and steps of `specwave stop` and then start its own server (FR-04).

#### Scenario: Plugin upgrade
- **WHEN** a 0.1.0 server runs for the project and `specwave serve --detach --quiet` of 0.2.0 runs, as the hook does
- **THEN** the 0.1.0 process exits, the port is released, a 0.2.0 server answers `/healthz` with `"version":"0.2.0"` on the port the 0.1.0 server held (no `--port`, `SPECWAVE_PORT`, or config file sets one), `server.json` names it, and the command prints nothing on stdout and exits 0

#### Scenario: Same version
- **WHEN** a 0.2.0 server runs and `specwave serve` of 0.2.0 runs
- **THEN** no process is signalled and the command attaches as before

#### Scenario: Replacement does not touch a reused pid
- **WHEN** `server.json` names a pid that is not a running process of this user or whose `/healthz` does not answer with that pid
- **THEN** it is a stale record as before and no signal is sent to that pid

### Requirement: Never downgrade or guess
`serve` MUST NOT stop a running server whose version is the same as or newer than its own, or when either version is `dev`, does not parse as SemVer, or is a local build stamped by `git describe` (a last prerelease identifier ending in `<n>-g<hex>` or `-dirty`, or `dirty`); it SHALL attach (FR-04).

#### Scenario: Older binary meets a newer server
- **WHEN** a 0.2.0 server runs and `specwave serve` of 0.1.0 runs
- **THEN** the 0.2.0 server keeps running and the command attaches and exits 0

#### Scenario: Unparseable version
- **WHEN** the running server's `/healthz` version is `dev`, empty, or `latest`, or the binary's own version is `dev`
- **THEN** no process is signalled and the command attaches

#### Scenario: Local build
- **WHEN** the running server's version is `v0.2.0-1-g8a7bed4` and `specwave serve` of 0.2.0 runs, or a 0.1.0 server runs and `specwave serve` of `v0.2.0-1-g8a7bed4-dirty` runs
- **THEN** no process is signalled and the command attaches

### Requirement: One replacement for overlapping starts
The version check and the replacement SHALL run under the start lock, so that overlapping starts in one project (the plugin's `SessionStart` and first-prompt commands, or two sessions) stop the old server once and leave exactly one new server (FR-04).

#### Scenario: Overlapping hook starts after an upgrade
- **WHEN** a 0.1.0 server runs and three `specwave serve --detach --quiet --port 0` of 0.2.0 start at the same moment
- **THEN** every call exits 0, exactly one 0.2.0 server remains, no 0.1.0 server remains, and the old pid was signalled once

### Requirement: A failed replacement keeps a working server
A replacement MUST NOT block or fail the agent: when the old server cannot be stopped (signal refused, still running after the bounded wait and the kill) `serve` SHALL attach to it and exit as an attach does. When the old server was stopped but the new one does not start, it SHALL report as a failed start does. The hook-started command MUST print nothing on stdout, and any note goes to stderr only without `--quiet` (FR-06, NFR-05).

#### Scenario: Old server cannot be stopped
- **WHEN** the signal to the recorded pid fails and the process is still running, and `specwave serve --detach --quiet` of a newer version runs
- **THEN** the old server keeps serving, nothing is printed on stdout or stderr, and the command exits 0

#### Scenario: Interactive serve explains
- **WHEN** the same happens without `--quiet`
- **THEN** one stderr line names both versions and `specwave stop` as the fix, and the command exits 0
