# Spec Delta

## ADDED Requirements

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
