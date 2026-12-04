## ADDED Requirements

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
