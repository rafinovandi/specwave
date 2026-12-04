## ADDED Requirements

### Requirement: Forwarder sends only to the recorded live server
The forwarder MUST NOT send a payload unless the `pid` recorded in `.specwave/run/server.json` is a number from 1 to 2147483647 naming a running process of the user who runs the forwarder. When it is absent, `0` or negative, above 2147483647, names no running process, or names another user's process, the forwarder SHALL send nothing, print nothing to stdout, and exit 0, writing to stderr only with `SPECWAVE_DEBUG=1` (SEC-07, SEC-04, SEC-05, FR-06, NFR-05).

#### Scenario: Recorded server process is dead
- **WHEN** `server.json` records the port of a listening loopback server and a pid of a process that has exited, and a `PermissionRequest` payload is piped into `specwave hook`
- **THEN** the listener receives no request, stdout is empty, stderr is empty, and the exit code is 0

#### Scenario: Recorded pid belongs to another user
- **WHEN** `specwave hook` runs as a user that is not root (and, on Linux, without `CAP_KILL`), `server.json` records the port of a listening loopback server and the pid of a running process owned by another user, and a `PreToolUse` payload is piped into `specwave hook`
- **THEN** the listener receives no request, stdout is empty, and the exit code is 0

#### Scenario: No usable pid recorded
- **WHEN** `server.json` records the port of a listening loopback server and no `pid`, or `pid` 0, or a negative `pid`, or a `pid` above 2147483647 (such as 4294967296, whose low 32 bits are 0)
- **THEN** the listener receives no request, stdout is empty, and the exit code is 0

#### Scenario: Refusal is reported only in debug mode
- **WHEN** `specwave hook` runs with `SPECWAVE_DEBUG=1` and `server.json` names a pid that is not running
- **THEN** stdout is empty, the exit code is 0, and stderr has one `specwave hook:` line saying nothing was forwarded

#### Scenario: Recorded server process is alive
- **WHEN** `server.json` records the port and pid of the running server started by this user, and a `PostToolUse` payload is piped into `specwave hook`
- **THEN** the server receives the payload unchanged and the forwarder prints its contract-shaped reply and exits 0, as before

### Requirement: Unix owner check follows signal permission
On Unix the forwarder SHALL count the recorded pid as a running process of its own user exactly when `kill(pid, 0)` succeeds. A forwarder that may signal every process (root, or a process with `CAP_KILL` on Linux) therefore checks only that the pid is a running process; for it, another user's process holding the recorded pid passes (ADR-066, remaining risk 3 in ARCHITECTURE §11).

#### Scenario: Forwarder that may signal every process
- **WHEN** `specwave hook` runs on Unix as root (or, on Linux, with `CAP_KILL`), `server.json` records the port of a listening loopback server and the pid of a process that has exited, and a `PermissionRequest` payload is piped in
- **THEN** the listener receives no request, stdout is empty, and the exit code is 0

#### Scenario: Another user's pid is refused through EPERM
- **WHEN** `specwave hook` runs on Unix as a user that is not root and has no `CAP_KILL`, and `kill` on the recorded pid fails with `EPERM`
- **THEN** the pid counts as not running and nothing is forwarded
