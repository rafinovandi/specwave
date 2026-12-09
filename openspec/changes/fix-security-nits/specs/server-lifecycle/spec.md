# Spec Delta

## MODIFIED Requirements

### Requirement: Dial a recorded server only on this machine
`serve`, `stop`, `status`, and `doctor` SHALL dial the host in `server.json` only by its literal and only when it is a loopback IP literal, `localhost`, empty or the wildcard (dialed on loopback), or a non-link-local IP of this machine's interfaces, rechecked at connect time on every connection. Any other host MUST NOT be dialed, resolved, or shown as a URL; `serve` and `stop` replace its record as stale unless a host that cannot be checked keeps it (NFR-10, SEC-01, SEC-02, FR-04, NFR-05).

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

#### Scenario: Status session read is checked at connect time
- **WHEN** this project's server runs on `127.0.0.1`, its token file is private and matches `token_hash`, the connection for the session read would reach an address that is not on this machine, and the user runs `specwave status`
- **THEN** that connection is refused before any byte is sent, so the token goes nowhere, the output says the server is running with the session line `  session:   unknown: /v1/state: the server did not answer`, and the command exits 0

## ADDED Requirements

### Requirement: Keep a record whose host cannot be checked
When this machine's interfaces cannot be listed and `server.json` names an IP literal that is not loopback, link-local, multicast, or the wildcard, a port above 0, and a running pid of this user, `serve` and `stop` MUST NOT dial that host or remove, replace, or overwrite the record or its token file; they SHALL start or stop nothing, print one record line on stderr naming no recorded host or path, and exit 1. A record with no port stays stale; others are judged as before (FR-04, NFR-05, SEC-01).

#### Scenario: Serve keeps a LAN record it cannot check
- **WHEN** the interface list cannot be read, `server.json` is private, names the pid of a running process of this user, a port, and host `192.0.2.10`, and the user runs `specwave serve --port 0 --detach`
- **THEN** no connection is attempted, `server.json` and the token file are unchanged byte for byte, no server starts, stderr is one line `specwave serve: the server record could not be checked: this machine's interfaces could not be listed to confirm its address, so it is kept; run "specwave doctor"` that does not contain `192.0.2.10` or the project path, and the command exits 1

#### Scenario: Stop keeps a LAN record it cannot check
- **WHEN** the interface list cannot be read, `server.json` names the pid of a running process of this user and host `192.0.2.10`, and the user runs `specwave stop`
- **THEN** no connection is attempted, no signal is sent to that pid, `server.json` and the token file are unchanged, stderr is the same line with `stop` in place of `serve`, and the command exits 1

#### Scenario: Interface list fails between the check and the probe
- **WHEN** `server.json` names the pid of a running process of this user and a non-link-local address of this machine, the interface list is read once, then cannot be read when the `/healthz` connection is made, and the user runs `specwave serve --port 0`
- **THEN** the connection is refused at connect time, the record and the token file are kept, no server starts, stderr is the kept-record line, and the command exits 1

#### Scenario: A dead pid is still stale when the list fails
- **WHEN** the interface list cannot be read, `server.json` names host `192.0.2.10` and a pid that is not a running process of this user, and the user runs `specwave serve --port 0`
- **THEN** no connection is attempted, the record and the token file it names are removed, a server starts, and the new `server.json` names a loopback host

#### Scenario: A name is still refused when the list fails
- **WHEN** the interface list cannot be read, `server.json` names host `example.com` and the pid of a running process of this user, and the user runs `specwave stop`
- **THEN** no name is resolved and no connection is attempted, `server.json` is removed as stale, the output says nothing was running, and the command exits 0

#### Scenario: A record with no port is still stale when the list fails
- **WHEN** the interface list cannot be read, `server.json` names host `192.0.2.10`, the pid of a running process of this user, and port `0`, and the user runs `specwave stop`
- **THEN** no connection is attempted, `server.json` and the token file it names are removed as stale, the output says nothing was running, and the command exits 0

### Requirement: Keep a record when the probe is interrupted
When `serve` or `stop` is interrupted by SIGINT or SIGTERM while it probes a recorded server whose pid is a running process of this user, it MUST NOT remove, replace, or overwrite `server.json` or its token file, start a server, or send a signal; it SHALL exit 1 without saying that nothing was running (FR-04, NFR-05).

#### Scenario: An interrupted probe removes nothing
- **WHEN** `server.json` is private, names the pid of a running process of this user, a port, and host `127.0.0.1`, and `specwave serve --port 0`, `specwave serve --port 0 --detach`, or `specwave stop` gets SIGINT or SIGTERM before or while it probes `/healthz`
- **THEN** `server.json` and the token file are unchanged byte for byte, no server starts, no signal is sent to that pid, the command prints nothing, and it exits 1
