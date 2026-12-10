# server-lifecycle Specification

## Purpose

Defines how the specwave server process starts, attaches to an existing instance, reports liveness, and stops for a single project, bound to loopback only.

## Requirements

### Requirement: Loopback-only bind
The server SHALL listen on `127.0.0.1` at the configured port (default 4777). A non-loopback bind MUST require the explicit `--unsafe-bind` flag and MUST print a warning (SEC-01).

#### Scenario: Default bind
- **WHEN** the user runs `specwave serve`
- **THEN** the server listens on `127.0.0.1:4777` and on no other interface

#### Scenario: Non-loopback without flag
- **WHEN** the user requests a non-loopback address without `--unsafe-bind`
- **THEN** the command exits non-zero with a message explaining the flag and does not listen

### Requirement: Idempotent start
`specwave serve` SHALL attach to a running server for the same project instead of starting a second process (FR-04). Starts that overlap in one project SHALL be serialized, so that exactly one of them starts a server and the others attach to it, whatever the configured port, `0` included. On a file system that does not support the OS file lock, `serve` SHALL start without it rather than fail.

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
When the port is held by a process that is not this project's specwave server, `serve` SHALL exit non-zero and name the owning process when the OS reports it (ADR-007, ARCHITECTURE §15).

#### Scenario: Port taken by another program
- **WHEN** another program listens on 4777 and the user runs `specwave serve`
- **THEN** the command exits non-zero with a message naming the port and, where available, the owning process

### Requirement: Runtime file
On start the server SHALL write `.specwave/run/server.json` containing pid, port, a hash of the token, and start time, with file mode `0600` inside directories of mode `0700` (SEC-05).

#### Scenario: Runtime file permissions
- **WHEN** the server has started
- **THEN** `server.json` exists with mode `0600`, its parent directories have mode `0700`, and it contains no plaintext token

### Requirement: Git exclusion
When the server creates `.specwave/` inside a git work tree it SHALL add `.specwave/` to `.git/info/exclude` once and MUST NOT edit `.gitignore` (TRD §8).

#### Scenario: First start in a git repo
- **WHEN** the server creates `.specwave/` for the first time in a git repository
- **THEN** `.git/info/exclude` contains `.specwave/` exactly once and `.gitignore` is unchanged

### Requirement: Health endpoint
`GET /healthz` SHALL return 200 with JSON `{"ok":true,"version":<string>,"pid":<number>}` and MUST NOT require a token (TRD §7.2, ARCHITECTURE §8).

#### Scenario: Health check
- **WHEN** a client requests `GET /healthz` without credentials
- **THEN** the response is 200 with `ok` true and the running version and pid

### Requirement: Stop command
`specwave stop` SHALL stop the server for the current project and remove its runtime file (TRD §7.1).

#### Scenario: Stop a running server
- **WHEN** a server is running and the user runs `specwave stop`
- **THEN** the process exits, the port is released, and `server.json` is removed

#### Scenario: Stop with nothing running
- **WHEN** no server is running and the user runs `specwave stop`
- **THEN** the command exits 0 with a message that nothing was running

### Requirement: Version command
`specwave version` SHALL print the version, commit, and build date embedded at build time (TRD §7.1).

#### Scenario: Print version
- **WHEN** the user runs `specwave version`
- **THEN** output contains the build-time version, commit, and date

### Requirement: Startup and footprint budget
The binary SHALL be built with `CGO_ENABLED=0`, have no runtime dependencies, be under 25 MB, and reach listening state in under 300 ms from cold start (NFR-03, NFR-04).

#### Scenario: Cold start
- **WHEN** `specwave serve` is started on a supported platform with no prior state
- **THEN** `/healthz` answers within 300 ms of process start

#### Scenario: Static binary
- **WHEN** the release build is inspected
- **THEN** it is statically linked and smaller than 25 MB

### Requirement: Stale record when the recorded pid is not this user's running process
On macOS and Linux, `serve`, `stop`, `status`, and `doctor` SHALL treat a `server.json` whose pid is a zombie, or a process whose real or effective user id is not the caller's real user id, as stale even when `/healthz` on the recorded port answers with that pid: `serve` MUST NOT attach to it and replaces the record (FR-04, SEC-07, ADR-017, ADR-071).

#### Scenario: Squatter answers health checks with a zombie's pid
- **WHEN** on macOS or Linux `server.json` records the port of a loopback listener that answers `GET /healthz` with `{"ok":true,"pid":<recorded pid>}`, the recorded pid is a process of this user that has exited and has not been reaped, and the user runs `specwave serve --port 0 --detach`
- **THEN** the command does not report the listener as the running server, starts its own server, and `server.json` then records the new server's pid and port

#### Scenario: Another user's pid with a matching health answer
- **WHEN** on macOS or Linux `server.json` records the pid of another user's running process and the port of a listener that answers `GET /healthz` with that pid, and the user runs `specwave status --json`
- **THEN** the output has `running` false, and a following `specwave stop` prints that nothing was running, removes `server.json`, and exits 0

#### Scenario: This user's running server is still found
- **WHEN** on macOS or Linux this user's server is running and the user runs `specwave status --json`, then `specwave serve`
- **THEN** `status` reports `running` true with the server's pid, and `serve` attaches to it and exits 0, as before

### Requirement: Dial a recorded server only on this machine
`serve`, `stop`, `status`, and `doctor` SHALL contact the host in `server.json` only when it is a loopback IP literal, `localhost`, empty or the wildcard bind (dialed on loopback), or an IP literal of this machine's interfaces that is not link-local, and only by that literal. Any other host MUST NOT be dialed, resolved, or printed as a URL; the record is unusable: `serve` and `stop` replace it as stale (NFR-10, SEC-01, FR-04, NFR-05).

#### Scenario: Recorded host on another machine is never contacted
- **WHEN** `server.json` is private, names the pid of a running process of this user, a port, and a host from the list `example.com`, `127.0.0.1.nip.io`, `10.0.0.1`, `169.254.169.254`, `[::ffff:10.0.0.1]`, `0x7f.1` (none an address of this machine), and the user runs `specwave status --json`
- **THEN** no connection is attempted and no name is resolved for that host, the output has `running` false and `url` `""`, it does not contain the host, the cause is printed on stderr, and the command exits 1

#### Scenario: Serve replaces a record that names another machine
- **WHEN** `server.json` names host `example.com` and the user runs `specwave serve --port 0 --detach`
- **THEN** no connection to `example.com` is attempted, the old record and the token file it names are removed without probe retries, a server starts, and the new `server.json` names a loopback host

#### Scenario: Stop with a record that names another machine
- **WHEN** `server.json` names host `10.0.0.1`, which is not an address of this machine, and the user runs `specwave stop`
- **THEN** no connection is attempted, `server.json` is removed, the output says nothing was running, and the command exits 0

#### Scenario: Loopback and wildcard hosts are probed as before
- **WHEN** a server answers `/healthz` on `127.0.0.1`, or on `::1` where IPv6 loopback exists, and `server.json` names it with host `127.0.0.1`, `localhost`, `::ffff:127.0.0.1`, `0.0.0.0`, or empty (on `127.0.0.1`), or `::1` or `::` (on `::1`), and the user runs `specwave status --json`
- **THEN** the probe connects only to the loopback address, the output has `running` true with that server's pid, and `url` names `127.0.0.1` or `::1`, never `localhost` or the wildcard

#### Scenario: Server bound to an address of this machine
- **WHEN** a server was started with `--host <ip> --unsafe-bind`, `<ip>` is a non-link-local address of one of this machine's interfaces, and the user runs `specwave stop`
- **THEN** `stop` reaches that server at `<ip>` and stops it as before, and exits 0
