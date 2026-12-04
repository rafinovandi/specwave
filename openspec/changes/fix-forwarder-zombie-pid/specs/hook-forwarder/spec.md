## RENAMED Requirements

- FROM: `### Requirement: Unix owner check follows signal permission`
- TO: `### Requirement: Refuse a zombie or foreign server pid`

## MODIFIED Requirements

### Requirement: Forwarder sends only to the recorded live server
The forwarder MUST NOT send a payload unless the `pid` recorded in `.specwave/run/server.json` is a number from 1 to 2147483647 naming a running process of the user who runs the forwarder. When it is absent, out of that range, names no process, a zombie (exited, not yet reaped), or another user's process, the forwarder SHALL send nothing, print nothing to stdout, and exit 0, writing to stderr only with `SPECWAVE_DEBUG=1` (SEC-07, SEC-04, SEC-05, FR-06, NFR-05).

#### Scenario: Recorded server process is dead
- **WHEN** `server.json` records the port of a listening loopback server and a pid of a process that has exited, and a `PermissionRequest` payload is piped into `specwave hook`
- **THEN** the listener receives no request, stdout is empty, stderr is empty, and the exit code is 0

#### Scenario: Recorded pid belongs to another user
- **WHEN** `specwave hook` runs on macOS or Linux as any user (root included), or on another Unix system as a user that is not root, `server.json` records the port of a listening loopback server and the pid of a running process owned by another user, and a `PreToolUse` payload is piped into `specwave hook`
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

### Requirement: Refuse a zombie or foreign server pid
On macOS and Linux the forwarder SHALL read the recorded process's record from the kernel and count the pid as a running process of its user only when that record names the pid, is not a zombie, and gives a real and an effective user id both equal to the forwarder's real user id, whatever the forwarder may signal. On other Unix systems it SHALL count the pid exactly when `kill(pid, 0)` succeeds (ARCHITECTURE §11, ADR-071; SEC-07, NFR-05).

#### Scenario: Zombie pid of the same user is refused
- **WHEN** `specwave hook` runs on macOS or Linux, `server.json` records the port of a listening loopback server and the pid of a process of this user that has exited and has not been reaped, and a `PermissionRequest` payload is piped in
- **THEN** the listener receives no request, stdout is empty, stderr is empty, and the exit code is 0

#### Scenario: Forwarder that may signal every process
- **WHEN** `specwave hook` runs on macOS or Linux as root (or, on Linux, with `CAP_KILL`), `server.json` records the port of a listening loopback server and the pid of a running process, or a zombie, of another user, and a `PermissionRequest` payload is piped in
- **THEN** the listener receives no request, stdout is empty, and the exit code is 0

#### Scenario: Process record cannot be read
- **WHEN** `specwave hook` runs on macOS or Linux and the kernel gives no record for the recorded pid, a record for another pid, a record it cannot parse, or (on Linux) a record whose thread group id differs from the pid
- **THEN** the pid counts as not running, nothing is forwarded, stdout is empty, and the exit code is 0

#### Scenario: Live server of the same user is forwarded
- **WHEN** `specwave hook` runs on macOS or Linux, `server.json` records the port and pid of the running server this user started, and a `PostToolUse` payload is piped in
- **THEN** the server receives the payload unchanged, the forwarder prints its contract-shaped reply, and the exit code is 0

#### Scenario: Another user's pid is refused through EPERM
- **WHEN** `specwave hook` runs on a Unix system other than macOS and Linux as a user that is not root, and `kill` on the recorded pid fails with `EPERM`
- **THEN** the pid counts as not running and nothing is forwarded

### Requirement: Forwarder fails open
When the runtime file is missing or unreadable, the step that finds the server fails in any way (a panic included), the server does not answer, the request times out, or the response is not empty and not a JSON object, the forwarder SHALL print nothing to stdout and exit 0 (FR-06, NFR-05).

#### Scenario: No server running
- **WHEN** `specwave hook` runs with no server and no runtime file
- **THEN** stdout is empty and the exit code is 0

#### Scenario: Non-JSON response
- **WHEN** the server responds with a non-empty body that is not a JSON object
- **THEN** stdout is empty and the exit code is 0

#### Scenario: Internal failure while finding the server
- **WHEN** the step that reads `server.json` and checks the recorded pid fails unexpectedly (for example a panic in the process lookup) while a payload is piped into `specwave hook`
- **THEN** nothing is forwarded, stdout is empty, stderr is empty without `SPECWAVE_DEBUG=1` (one `specwave hook:` line with it), and the exit code is 0
