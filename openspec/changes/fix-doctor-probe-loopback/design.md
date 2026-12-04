# Design

## Context

See proposal.md (Why). Today:

- `serverInfo.Host` comes from `json.Unmarshal` of `.specwave/run/server.json` (`readServerInfo`, `cmd/specwave/serverfile.go`). The private-file checks (owner, mode `0600`, no link, one hard link) stop another user's file, but not a record the user owns that a hand edit or an extracted archive (tar keeps `0600` and `0700`, and the extracting user owns the files) put there.
- `probeHost` maps `""`, `0.0.0.0`, and `::` to loopback and returns any other string as it is. `probeHealth` builds `http://<probeHost(host)>:<port>/healthz` and sends it through `probeClient` (no proxy, no redirect, 500 ms). A name is resolved by the Go resolver first (a DNS query), then dialed. `serverInfo.url()` prints the same host.
- Readers that dial or print the recorded host: `inspectServer` (`diag.go`, used by `doctor` and `status`), `runningServer` → `liveServerPatient` → `liveServer` (`serve` attach, `serve --detach`'s exit path, `stop`), `waitForRecord` and the `serveDetached` poll (`serve`), `attach` and the `--detach` success line (`url()`), and `status` (`rep.URL`). `fetchStatusDetail` (`statusdetail.go`) already sends the token to a loopback IP only, but after `probeHost`, so it never sees an unchecked name dialed by itself; it is reached only after `inspectServer` found a healthy server.
- `reportConflict` (`serve.go`) probes `opts.host`, the `--host` value `validateBind` turned into an IP literal, and `probePort` (`diag.go`) probes `defaultHost`. Neither reads the record's host.
- The `specwave hook` forwarder (`internal/forward`, `hook.go`) dials `127.0.0.1` only and ignores the recorded host (`TestHookIgnoresRecordedHost`).
- ARCHITECTURE §8 ("Limitation: loopback names only") and §15 say that with `--host ::1` or an `--unsafe-bind` LAN address "the CLI's own probes still work". `serve` records `validateBind`'s literal, so a server started with `--host 192.168.1.12 --unsafe-bind` records `192.168.1.12`.
- `internal/doctor/reason.go` `projectRelative(project, s)` does `strings.ReplaceAll(s, p+sep, "")` then `strings.ReplaceAll(s, p, ".")`, so `<project>-claude/settings.json` becomes `.-claude/settings.json` (QA N7 of `fix-doctor-reason-line`).

## Goals / Non-Goals

**Goals:**
- No CLI command sends a packet, or a DNS query, for a recorded host that is not an address of this machine; such a host is never printed as a URL either.
- A refused record fails open: `serve` replaces it and starts, `stop` exits 0, `status` and `doctor` report it and exit 1 as for any unusable record. Nothing waits on probe retries for it.
- A loopback or wildcard record behaves exactly as today, including `--host ::1`.
- The hooks reason shows a sibling of the project directory as it is, on POSIX and Windows separators.

**Non-Goals:**
- What `serve` listens on, and `--host`/`--unsafe-bind` validation (SEC-01): unchanged.
- The forwarder and the pid checks (`fix-forwarder-zombie-pid`, ADR-066, ADR-071).
- Escaping a recorded host in output: a refused host is never printed, so there is nothing to escape.

## Decisions

### D1. Which hosts count as this machine (user decision 2026-12-04: option B)

**Decision (user, 2026-12-04): option B.** A recorded host is dialed when it is a loopback literal, `localhost`, empty, the wildcard bind, or an IP literal that `net.InterfaceAddrs` lists for this machine, link-local excluded; no name is ever resolved in DNS. ADR-073 records it. The option A notes below are kept as the record of what was weighed.


The brief says a recorded host is dialed only when it is loopback (`127.0.0.0/8`, `::1`, `localhost`) or the wildcard bind. That contradicts ARCHITECTURE §8 and §15, which promise that the CLI probes still reach a server started with `--unsafe-bind` on one LAN address: under the brief's rule `serve --host 192.168.1.12 --unsafe-bind --detach` would report that the server did not answer `/healthz` while the child runs, a second `serve` would delete the live server's record and token file, and `stop` would say nothing was running and leave that server running. `--host 0.0.0.0 --unsafe-bind`, the usual way to expose the dashboard, keeps working under both options because the wildcard is dialed on loopback.

- **Option A (the brief as written):** accept only loopback, `localhost`, the wildcard, and `""`. Simplest; no interface enumeration. ARCHITECTURE §8 and §15 are amended to say a server bound to one non-loopback address is not reached by `serve`, `stop`, `status`, or `doctor` (bind `0.0.0.0` instead), and README gains nothing. No ADR.
- **Option B (recommended, chosen 2026-12-04):** also accept an IP literal that `net.InterfaceAddrs` lists for this machine at the time of the probe. Dialing an address the machine holds stays on the machine on Linux, macOS, and Windows, so the egress goal holds and the documented `--unsafe-bind` behaviour is kept. Link-local addresses (`fe80::/10`, `169.254.0.0/16`) are refused even when listed, because without a zone the kernel picks the interface. A failed enumeration accepts nothing beyond option A. ADR-073 records the rule.

The spec delta and tasks are written for option B, the chosen one (task 1.2 records the answer).

*Rejected:* trusting the host when `serve` gets the same `--host` on its command line. It helps `serve` only; `stop`, `status`, and `doctor` take no `--host`.
*Rejected:* resolving a name and checking the result. The query itself is egress, and the answer can change between the check and the dial.

### D2. One host rule, applied before any dial and any URL

A new `dialHost(host string) (string, bool)` in `cmd/specwave/recordhost.go` returns the literal to dial:

| Recorded host | Result |
|---|---|
| `""`, `0.0.0.0`, `::ffff:0.0.0.0` | `127.0.0.1` |
| `::` | `::1` |
| `localhost` (exact, as `validateBind` accepts it) | `127.0.0.1`, without a resolver |
| an IP literal that `net.ParseIP` accepts and `IsLoopback` (`127.1.2.3`, `::1`, `::ffff:127.0.0.1`) | its canonical `String()` (`127.0.0.1` for the mapped form) |
| option B: an IP literal equal to an address of this machine, not link-local | its canonical `String()` |
| anything else: a name (`example.com`, `127.0.0.1.nip.io`, `LOCALHOST`), `0x7f.1`, `0177.0.0.1`, `[::ffff:10.0.0.1]`, `fe80::1%lo0`, ` 127.0.0.1`, `127.0.0.1:80`, `10.0.0.1`, `169.254.169.254` | refused |

`probeHost` is replaced by `dialHost` (its only callers are `url`, `probeHealth`, and `fetchStatusDetail`; the last keeps its own loopback-only check on the result). `probeHealth` returns `errHostNotLocal` before building a request for a refused host, and `url()` returns `""` for one. Dialing the canonical literal, never the recorded string, means the Go resolver never runs for a probe.

*Rejected:* a check at each caller. Five callers would each need it; one rule in the function that dials covers callers added later.

### D3. A second check where the probe connects

`probeClient`'s transport gets a `net.Dialer` whose `Control` function refuses a remote address that is not loopback (and, under option B, not an address of this machine) with `errHostNotLocal`, after any resolution and before `connect`. It never fires for a host that passed D2, and it stops a future caller that bypasses `dialHost`. The dialer's `DialContext` is held in a package variable (`probeDial`) so tests can count every dial attempt and the address it was given. The interface list is read through a package variable (`interfaceAddrs = net.InterfaceAddrs`) so tests can fake a machine address such as `192.0.2.10` and never depend on the test host's network. No test hands the production dialer another machine's address: such a dial goes through a test dialer whose `Control` runs `refuseOffMachine` and then a guard that refuses every non-loopback address, so no connect can leave the machine even if the check regressed; the production `probeDial` is dialed only on loopback and on the wildcard, which never leaves the machine (security gate F4).

### D4. What each reader does with a refused record

| Reader | Behaviour |
|---|---|
| `doctor` (`inspectServer`) | `ReadErr` = `<record path>: ` + `doctor.ErrRecordHost`; no URL, no probe. Server health fails with `the server record cannot be used: it names a host that is not an address of this machine` and `removeFix(RecordPath)` (D7). |
| `status` (`inspectServer`) | the same `ReadErr`: `running` false, `url` `""`, the error on stderr, exit 1, as for any unusable record today. |
| `serve` (`runningServer`) | the record is stale: no probe, no retries, `removeServerInfoIf` and `removeTokenFileIf` as for a dead pid, then a normal start. |
| `stop` (`runningServer`) | stale, removed, `nothing was running for this project`, exit 0. |
| `serve --detach` poll, `waitForRecord` | `liveServer` is false through `probeHealth`; the child records its own `--host` literal, which passes D2 (always under B; under A only for loopback or wildcard). |
| `reportConflict`, `probePort` | probe `opts.host` or `127.0.0.1` through `probeHealth`, so D2 applies to them as well; no change in practice. |
| `fetchStatusDetail` | unchanged loopback-only check, now on `dialHost`'s result. |
| `specwave hook` (`internal/forward`) | unchanged: dials `127.0.0.1` only, the host in the file ignored. |

`stop.go`, `status.go`, `statusdetail.go`'s logic, `hook.go`, and `internal/forward` need no code change; task 2.4 records the audit.

`probeHealth` counts its calls in `probeCalls` (an `atomic.Int64`, refused hosts included), so the tests check "no probe, no retries" by count, never by elapsed time (QA gate F3: a 100 ms bound flaked under load).

**Link-local bind (gate notes F1, Q2).** D1 refuses a link-local literal even when this machine holds it, while `validateBind` still accepts one with `--unsafe-bind` (unchanged, SEC-01). A server started that way is not reached by `serve`, `stop`, `status`, or `doctor`: its foreground start line shows no URL, `serve --detach` reports that `/healthz` did not answer although the child runs, a later `serve` or `stop` removes its record and token file as stale and leaves that server running (end it by its pid), and `status` and `doctor` report the record unusable. Bind `0.0.0.0` or a non-link-local address instead. ARCHITECTURE §8, §15, and ADR-073 say so. Refusing a link-local `--host` in `validateBind` would change `--host` validation and needs a user decision; it is not part of this change.

### D5. Placement and the parallel change

`fix-forwarder-zombie-pid` (row 48, pending merge) rewrites the `processAlive` calls in `liveServer`, `liveServerPatient`, `inspectServer`, and `stop.go`, and the doc comment of `runningServer`. This change keeps out of those lines: the rule and the dialer live in the new `recordhost.go`; in `serverfile.go` only `url`, the `probeClient` transport, and the first lines of `probeHealth` change; in `diag.go` the host check goes between the `readServerInfo` error branch and the `d.PID, d.Port, d.URL` line; in `serve.go` the check is one `if` in `runningServer`'s body. Stage 1 rebases on `origin/main` once row 48 merges and reruns `go test -race ./cmd/specwave`.

### D6. ADDED requirements, archive order

`fix-doctor-reason-line` (row 49) ADDs "A reason shows a runtime entry's name safely" and is not archived. Modifying that requirement or "Each failed check has one remediation" (MODIFIED by `fix-doctor-remove-quoting`) would copy their text and tie the archive order. The delta therefore ADDs three requirements: "Dial a recorded server only on this machine" (`server-lifecycle`), "Doctor reports a server record that names another machine", and "A reason keeps a path outside the project as it is" (`cli-diagnostics`). `fix-forwarder-zombie-pid` ADDs a different `server-lifecycle` requirement, so the two archive in either order.

### D7. Doctor's reason and fix

`internal/doctor` exports `ErrRecordHost` (text `it names a host that is not an address of this machine`; under option A `... not a loopback address`). `errorCause` returns that fixed text when `errors.Is(err, ErrRecordHost)`, before its other rules, so the reason is `the server record cannot be used: it names a host that is not an address of this machine`. The fix is `removeFix(RecordPath, false)`, unchanged: `rm -f .specwave/run/server.json` on POSIX, the Windows `del` form on Windows. The reason never holds the host, so `fix-doctor-reason-line`'s rules hold without escaping.

*Rejected:* adding the text to `fixedCause` and matching the tail after `": "`. `fixedCause` lists the runtime tree check's tails; a sentinel cannot be forged by a path holding `": "`.

### D8. `projectRelative` replaces only at a path boundary

A match of the cleaned project path counts only when the character after it is a separator or the end of the text. Separators are `/`, and also `\` when the package's `goos` is `windows`, so a Windows row runs on every OS. `<project><sep>` is removed and `<project>` at the end of the text becomes `.`. `<project>-claude/settings.json` and `<project> (copy)/x` stay as they are. Every real text the adapter writes names a file under the project through `filepath.Join`, so the project path is always followed by a separator there. The test row "project path alone" (`plugin for <project> not found`) changes to put the project path at the end of the text, which is the case the `.` rule exists for.

*Rejected:* also treating a space, `:`, or `)` as a boundary. A sibling such as `<project> (copy)` would be rewritten again, and no adapter text puts the project path before them.

### D9. README row 110

"any other name escaped and double-quoted, cut at 160 characters with `...`" becomes "any other name is escaped and double-quoted, and cut at 160 characters with `...`". The row's first cell "or an unusable server record" gains "(including one that names a host off this machine)". Meaning otherwise unchanged.

## Flows

### HLD

The parts this change touches: the CLI commands that read `server.json`, the new host rule in front of the `/healthz` probe and the URL, and doctor's reason. Hooks, adapter, store, projector, hub, broker, and browser are not involved.

```mermaid
flowchart LR
  user[Engineer in a terminal] --> cli[serve / stop / status / doctor]
  sj[(.specwave/run/server.json)] --> cli
  cli --> rule{{NEW dialHost: on this machine?}}
  rule -->|yes| probe[probeHealth GET /healthz]
  rule -->|no| unusable[NEW record unusable: no dial, no URL]
  probe --> dialer{{NEW connect-time check}}
  dialer --> srv[specwave server on loopback or a local address]
  unusable --> doctor[doctor: server health FAIL + remove fix]
  unusable --> stale[serve / stop: record removed as stale]
  hook[specwave hook forwarder] -->|127.0.0.1 only, unchanged| srv
```

### LLD

How a recorded host becomes a dial target or a refusal (D1, D2).

```mermaid
flowchart TD
  h[recorded host] --> e{empty, 0.0.0.0 or ::ffff:0.0.0.0?}
  e -->|yes| v4[dial 127.0.0.1]
  e -->|no| u{::?}
  u -->|yes| v6[dial ::1]
  u -->|no| l{exactly localhost?}
  l -->|yes| v4
  l -->|no| p{net.ParseIP accepts it?}
  p -->|no: a name, 0x7f.1, brackets, zone, port| refuse[refused: errHostNotLocal]
  p -->|yes| lo{IsLoopback?}
  lo -->|yes| canon[dial its canonical literal]
  lo -->|no| ll{link-local?}
  ll -->|yes| refuse
  ll -->|no| own{option B: listed by InterfaceAddrs?}
  own -->|yes| canon
  own -->|no or option A| refuse
```

How `doctor` handles a refused record (D4, D7).

```mermaid
sequenceDiagram
  participant U as Engineer
  participant D as specwave doctor
  participant F as server.json
  participant R as dialHost
  U->>D: specwave doctor
  D->>F: readServerInfo (private-file checks)
  F-->>D: host 169.254.169.254, port, pid
  D->>R: dialHost(host)
  R-->>D: refused
  Note over D: no /healthz request, no DNS query, no URL
  D-->>U: FAIL server health: the server record cannot be used: it names a host that is not an address of this machine
  D-->>U: fix: rm -f .specwave/run/server.json (exit 1)
```

How `serve` and `stop` treat a refused record (D4).

```mermaid
sequenceDiagram
  participant U as Engineer
  participant S as specwave serve / stop
  participant F as server.json + run/token
  U->>S: specwave serve (or stop)
  S->>F: readServerInfo
  F-->>S: host example.com
  Note over S: dialHost refuses: stale, no probe, no retries
  S->>F: removeServerInfoIf, removeTokenFileIf
  alt serve
    S-->>U: starts its own server, writes a new record (exit 0)
  else stop
    S-->>U: nothing was running for this project (exit 0)
  end
```

### User flow

An engineer whose project holds a record naming another machine sees doctor name the problem and the one fix, and no request leaves the machine.

```mermaid
flowchart TD
  a[Dashboard shows nothing] --> b[Run specwave doctor]
  b --> c[server health FAIL: the record names a host that is not an address of this machine]
  c --> d[fix: rm -f .specwave/run/server.json]
  d --> e[Run specwave serve --open]
  e --> f[serve writes a loopback record and opens the dashboard]
  b -.-> g[(nothing sent off the machine)]
```

### System flow

The order of work inside one CLI run that reads the record; only the host rule and the connect-time check are new. No hook, route, goroutine, store, SSE stream, or hook response is involved.

```mermaid
flowchart LR
  s1[checkRuntimeTree] --> s2[readServerInfo]
  s2 --> s3[NEW dialHost on the recorded host]
  s3 -->|refused| s4[doctor/status: ReadErr ErrRecordHost; serve/stop: stale, remove record and token file]
  s3 -->|accepted| s5[pid check, unchanged]
  s5 --> s6[probeHealth to the canonical literal]
  s6 --> s7[NEW dialer Control: remote address on this machine?]
  s7 --> s8[GET /healthz with Host 127.0.0.1:port]
  s8 --> s9[report, attach, or stop as today]
```

### Data stores

What the change reads and writes: it reads `server.json` and, under option B, the OS interface list; `serve` and `stop` remove a refused record and its token file as they remove any stale one; `doctor` and `status` write nothing.

```mermaid
flowchart LR
  sj[(.specwave/run/server.json)] --> host[recorded host in memory]
  ifs[(OS interface addresses, option B)] --> rule[dialHost]
  host --> rule
  rule -->|refused, serve/stop| rm[remove server.json and run/token]
  rule -->|refused, doctor/status| out[(stdout / stderr: fixed cause, no host)]
  rule -->|accepted| net[(TCP to loopback or a local address)]
```

Rendering: every diagram is checked with `@mermaid-js/mermaid-cli` (`mmdc`) before the artifact is finished; the result is recorded under task 1.1.

## Risks / Trade-offs

- [Option A breaks a documented `--unsafe-bind` case] → Only for one specific non-loopback address; `0.0.0.0` keeps working; the docs are amended. Option B avoids it (D1).
- [Option B: an address leaves the interface between the check and the connect, so the probe goes to the LAN] → The record was written by a server that bound that address; the connect-time check (D3) narrows the window to the kernel's own; no name or DNS is involved.
- [Option B: a hostile record can name another address the machine holds] → That is still the machine itself, the same exposure as any loopback port, and `/healthz` carries no token.
- [Remaining risk, option B (security gate F2): the rule trusts every address the OS lists, including a Linux IPv6 address that is still tentative or failed duplicate address detection, and a Windows anycast or duplicate entry. The kernel may not deliver such an address locally, so a crafted record naming one can send one `/healthz` GET onto the local link] → Accepted with option B: the record must be written by someone who can already write the user's files, the request carries no token and no session data, no name is resolved, and the connect-time check (D3) reads the same list, so it does not narrow this case. Filtering by address flags would need per-OS interface calls beyond `net.InterfaceAddrs`; not done.
- [A server bound with `--unsafe-bind` to a link-local address of this machine is not reached by the CLI] → Documented (D4, ARCHITECTURE §8, §15, ADR-073): `stop` leaves it running, so bind `0.0.0.0` or a non-link-local address; `--host` validation is unchanged.
- [A refused record makes `status` exit 1] → The same as every other unusable record today; `stop` and `serve` fail open.
- [`projectRelative` has no left-hand boundary: `/mnt<project>/x` is still shortened] → No adapter text writes such a path; space runs in it are folded by `squeezeSpaces`; out of scope.
- [The rebase on `fix-forwarder-zombie-pid` may conflict in `diag.go` or `serve.go`] → D5 keeps the edits off its lines; the test suite of `cmd/specwave` runs again after the rebase.

## Migration Plan

None. A record written by any released or unreleased `serve` names a loopback, wildcard, or (with `--unsafe-bind`) local address, so existing setups behave as before (under option A, except a server bound to one non-loopback address). Rollback is a revert of the one commit.

## Archive order

Archive `fix-doctor-reason-line` first: this change edits its code and tests and is stacked on its branch. The delta only ADDs requirements, so it is independent of `fix-doctor-remove-quoting`'s MODIFIED requirement and of `fix-forwarder-zombie-pid`'s ADDED `server-lifecycle` requirement.
