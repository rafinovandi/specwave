# Design

## Context

PR #77 archived `fix-doctor-reason-line` (row 49) and `fix-doctor-probe-loopback` (row 50) and recorded seven security nits from their stage 5 reviews. This change fixes all seven. It reuses the helpers those changes added and does not copy them:

- `internal/doctor/reason.go`: `errorCause` (an error's cause without the path it names: `ErrRecordHost`, `*fs.PathError` through `causeText`, JSON and time decoding errors, the fixed runtime-tree tails, else `causeHidden`) and `ServerHealth`'s reason for an unusable record (`the server record cannot be used: <cause>`, or `refusedReason` for a refused runtime entry).
- `cmd/specwave/recordhost.go`: `dialHost` (the ADR-073 host rule), `localIP` (removed by this change, see D4; loopback, or a non-link-local address `net.InterfaceAddrs` lists; a failed listing accepts loopback only), `refuseOffMachine` (the probe dialer's `Control`, a connect-time second check), and the `interfaceAddrs` seam.
- `cmd/specwave/integration_test.go`: the binary built once in `TestMain` (`binPath`, `runBin`, `startBin`, `cleanupRecorded`) with an isolated home.

What the seven nits look like in today's code:

| # | Where | Today |
|---|---|---|
| 1 | `status.go` 67, 116 | `fmt.Fprintf(e.stderr, "%s status: %v\n", ..., d.ReadErr)` and `"  session:   unknown: %v\n"`; `ReadErr` is `<abs>/.specwave/run/server.json: ...`, a `checkRuntimeTree` error (`refusing to use <abs path>: ...`), or a JSON error wrapped with the path; the session error can be `refusing to use <abs>/.specwave/run/token: its mode 0644 ...` or `<abs path> is too large to be a token` |
| 2 | `checks.go` 123, 155 | `"%s --version failed (%v); ..."`, where a start failure is `fork/exec <abs path>: permission denied` (`*fs.PathError`) |
| 3 | `statusdetail.go` 38 | `statusClient` uses `http.Transport` with the default dialer; the loopback check runs only in `fetchStatusDetail` before the request |
| 4 | `serve.go` 195 | `err == nil && s.hostLocal() && liveServerPatient(...)`, else remove; `hostLocal` is false for a LAN literal when `InterfaceAddrs` fails, and the probe's `refuseOffMachine` also refuses it then |
| 5 | ARCHITECTURE §16 ADR-073 | remaining risk names tentative or DAD-failed IPv6 and Windows anycast, not VRF |
| 6 | `recordhost_test.go` 456 | `TestServeReplacesOffMachineRecord` runs `serve --port 0` in process, without `--detach` |
| 7 | `openspec/specs/cli-diagnostics/spec.md` | "A non-probe reason MUST NOT hold the project path" against "the only way a reason may hold the project path: as the start of another path" |

## Goals / Non-Goals

**Goals:**
- No line `status` prints and no `doctor` reason holds a path from an OS error (SEC-05), with the same cause text `doctor` already prints.
- Every CLI connection to a recorded host, the token-carrying status session read included, passes the connect-time check of ADR-073 (SEC-01, NFR-10, SEC-02).
- `serve` and `stop` never remove or overwrite a record they could not judge because this machine's interfaces could not be listed (FR-04, fail safe).
- ADR-073 names the VRF case; the detach scenario runs through the binary; the two `cli-diagnostics` requirements agree.
- `status` and `doctor` name a record that `serve` and `stop` keep by its own "could not be checked" reason, with a fix that removes nothing (D8; added at the stage 5 review, 2026-12-09).

**Non-Goals:**
- Probe output that is not a version (`claude --version printed "<text>"`). It is the tool's own stdout, already one line, folded, and quoted with `%q`; it is not an OS error. A tool that prints a path there prints its own choice.
- Excluding VRF addresses from the host rule. The VRF of an interface is not visible through `net.InterfaceAddrs` and reading it needs netlink or `/sys/class/net/*/master`; the change documents the risk only.
- The forwarder, the hook endpoint, `serve --host` validation, and the pid rules.

## Decisions

### D1. `status` prints `doctor`'s reason, not a second formatter (item 1)

`status` builds its stderr line from `doctor.ServerHealth(d).Reason` whenever `d.ReadErr != nil`: `specwave status: <reason>`. That is the exact text `doctor` prints on its `server health` line for the same record (the refused-entry reason with its shown name, or `the server record cannot be used: <cause>`), so the two commands cannot drift and the reason-line rules (shown names, path-free causes, folded spaces) apply once. `status` keeps its exit code 1 and its stdout.

For the session line, `internal/doctor` exports one thin wrapper, `doctor.Cause(err error) string`, which returns `errorCause(err)`; `cmd/specwave` uses it and does not reimplement the rule. The session error is mapped in `status.go`:

| Error | Session line after `unknown: ` |
|---|---|
| `errTokenNotServers`, `errHostNotLocal` (fixed texts, no path) | as it is |
| a route error from `getAuthed` (`/v1/state: the server refused the token`, `/v1/sessions: status 500`, `... the server did not answer`, `... unreadable answer`; route constants only) | as it is |
| an error from `statusToken` about the token file (private-file, too large) | `the token file cannot be used: ` + `doctor.Cause(err)` |
| an error from `statusToken` about `.specwave/` or `.specwave/run` (`checkPrivateDir`) | `the runtime directory cannot be used: ` + `doctor.Cause(err)` (Round 2: a directory is not the token file) |
| anything else | `doctor.Cause(err)` (in practice `the cause is not shown, as it could name a path`) |

`statusToken`'s "too large" error is changed to a fixed tail (`<path>: it is too large to be a token`) so the table's third row has a path-free cause through `fixedCause`; `fixedCause` gains that one text. The token is never in any of these texts (unchanged).

Rejected: printing `filepath.Rel` of the path (the project-relative path is still a name a cloned repository chooses, the reason the shown-name rule exists); a second cause function in `cmd/specwave` (it would drift from `doctor`'s).

### D2. A probe cause without a path (item 2)

`HarnessVersion` and `OpenSpecVersion` print `probeCause(err)`, a new unexported function in `reason.go`:

1. `*exec.ExitError` anywhere in the chain: its `Error()` text, which the standard library builds from the process state only (`exit status 3`, `signal: killed`); no path is in it.
2. The `RunVersion` timeout error (`<name> --version did not answer within <timeout>`, where `<name>` is the constant `claude` or `openspec`): as it is; `RunVersion` returns it as a sentinel-wrapped error so the match is by `errors.Is`, not by text.
3. Anything else: `errorCause(err)`, so a start failure (`*fs.PathError`, `fork/exec <path>: permission denied`) shows `permission denied`, and an error of unknown shape shows `causeHidden`.

`exec.ErrNotFound` keeps its own branch before this, unchanged.

Rejected: dropping the cause altogether (an exit status or `permission denied` is what the user needs to act); `filepath.Base` of the path (a name the user's `PATH` chooses, and not needed).

### D3. The status session client checks at connect time (item 3)

`statusClient`'s transport gets `DialContext: (&net.Dialer{Control: refuseOffMachine}).DialContext`, the same `Control` function the probe client uses (`serverfile.go` `probeDial`). Nothing is copied: one function, two dialers. `fetchStatusDetail` keeps its stricter pre-dial rule (the token goes only to a loopback literal); the connect-time check is the second line behind it, as for the probe. A test seam `statusDial` mirrors `probeDial` so tests can record each dial, and `TestStatusSessionCheckedAtConnect` (`recordhost_test.go`) runs `status` with the seam mapping the loopback literal to an off-machine address: `refuseOffMachine` refuses it with `errHostNotLocal` before any byte is written, and the production `statusDial` refuses the wildcard.

Rejected: a loopback-only `Control` for this client (stricter, but a second copy of the address check the brief forbids; the pre-dial loopback rule already holds the token to loopback, and `refuseOffMachine` refuses everything off the machine); a shared `http.Client` for both (their timeouts, redirect, and body rules differ).

### D4. A record whose host cannot be checked is kept (item 4)

A host verdict replaces the boolean in `runningServer`. `recordhost.go` gains `hostVerdict(host string) verdict` with three values, built on `checkHost` (the rule behind `dialHost`, which also returns why a host was refused) and `localIPErr` (no second copy of the rule):

- `verdictLocal`: `dialHost` accepts it (as today).
- `verdictOff`: every other refusal of `dialHost`: not an IP literal (a name, a bracketed, zoned, or octal form), link-local, multicast, or an IP literal that the interface list, read without error, does not hold.
- `verdictUnknown`: the host is an IP literal that is not loopback, not link-local, not multicast, and not the wildcard, and `interfaceAddrs()` returned an error. `localIPErr(ip) (bool, error)` replaces `localIP` and reports the listing error to `checkHost` and `refuseOffMachine`; a failed list still accepts loopback only. `localIP`, the `serverInfo.hostLocal` method, and `liveServerPatient` lose their last production callers and are removed (stage 5 review): `probePatient` replaces `liveServerPatient` in its tests, and `TestDialHost` checks `hostVerdict` where it checked `hostLocal`.

`runningServer` then decides in this order:

1. Unreadable record: removed as stale, as today.
2. The pid is not a running process of this user (`serverProcessAlive`, ADR-071): stale, removed, as today. This step needs no network, so a failed listing cannot hide a dead server, and a sandbox where listing always fails cannot pin a dead record forever.
3. `verdictOff`: stale, removed, no probe (ADR-073, unchanged).
4. `verdictUnknown`: kept, when the record also has a port above 0 (a record with no port is stale before the host is judged, as today). `runningServer` returns a third result (`recordKept`); nothing is dialed, removed, or written.
5. `verdictLocal`: probe with retries as today. A probe that fails because the connect-time check could not list the interfaces (the listing failed between step 4 and the dial) is also `recordKept`, never stale: `refuseOffMachine` returns `errInterfacesUnlisted`, which wraps `errHostNotLocal` (existing `errors.Is` checks still hold), and the probe path carries it out to `runningServer`.

Callers:

- `serve` (foreground and `--detach` parent): on `recordKept` it prints one line on stderr, `specwave serve: the server record could not be checked: this machine's interfaces could not be listed to confirm its address, so it is kept; run "specwave doctor"` (no host, no path; the text before `; run` is doctor's reason of D8, `doctor.RecordUncheckedReason`), starts nothing, spawns no child, and exits 1. Even with `--quiet` the line is printed on stderr, as other serve errors are; the plugin's `SessionStart` command ends in `|| true`, so the agent session is not blocked (NFR-05).
- `serveDetached`'s re-check after a child exit treats `recordKept` like "not running" and reports the child failure as today.
- `stop`: on `recordKept` it prints the same line with `stop`, sends no signal, and exits 1.
- A cancelled context (SIGINT or SIGTERM, `signal.NotifyContext` in `main.go`) during step 5's probe is a fourth result, `recordInterrupted` (Round 2, D9).

Rejected: keeping the record whatever the pid (a dead pid proves no server answers; in a sandbox where `InterfaceAddrs` always fails, `serve` could never start again until the user deletes the file by hand); treating the failed listing as loopback-only and stale (today's behaviour, the nit); retrying `InterfaceAddrs` (the error is not transient in the sandboxes where it occurs, and a retry only delays the same answer).

### D5. ADR-073 names VRF (item 5)

One sentence is added to ADR-073's "Remaining risk": on Linux, an address held by an interface enslaved to a VRF device is listed by `net.InterfaceAddrs`, so the rule accepts it, but the CLI's socket is in the default VRF, whose routing does not hold that address as local, so a crafted record naming one can send one `/healthz` GET (no token) out through the default route instead of to this machine. A second sentence records D4 (a failed listing keeps a record with a live pid). The status column notes the amendment and its date. §8 and §15 follow (proposal Docs).

### D6. The detach scenario through the binary (item 6)

`TestBinaryServeDetachReplacesOffMachineRecord` in `integration_test.go` writes a private record with the test process's pid (a running process of this user), host `example.com`, a free port, and a token file; runs `binPath serve --port 0 --detach --quiet` in that project; and checks: exit 0; the new `server.json` names host `127.0.0.1`, the child's pid, and a different `token_hash`; the old token file is gone; stdout, stderr, and `server.log` do not contain `example.com`, while the binary (and so its child) runs with `GODEBUG=netdns=go+2`, under which any name lookup prints `go package net: hostLookupOrder(example.com) = ...`, so the check also shows the name is not resolved; the run ends within the detach wait plus one second. The child is stopped in `t.Cleanup` with `binPath stop` and `cleanupRecorded`. A subprocess cannot use the dial recorder or the probe counter, so "never dialed" and "no probe retries" are shown by the in-process tests that stay (`TestServeReplacesOffMachineRecord`, `TestRecordHostOffMachine`) and by `dialHost` never returning a name; the binary test shows the detached parent and child path end to end. The integration helpers already isolate the home and never use port 4777.

### D7. One sibling-path wording in both requirements (item 7)

Both `cli-diagnostics` requirements are MODIFIED so they use one phrase: a reason MUST NOT hold the project path "except as the start of a sibling path outside the project". "A reason shows a runtime entry's name safely" drops "non-probe" (D2 makes probe causes path-free) and is shortened to stay under 500 characters; its scenarios are copied unchanged. Its path rule is scoped as TRD §7.1 scopes it: only the error cause of a `.specwave/` walk, server health, or `--version` probe reason MUST NOT hold a path (Round 3). A hooks reason keeps the OS error of an unreadable settings file, whose path is relative for a project file, absolute for `~/.claude/settings.json`, and as it is for a sibling `<project>-claude/settings.json`, so a rule over every reason's error cause would contradict "A reason keeps a path outside the project as it is" and `TestHooksReasonProjectRelative`'s expected `cannot read .claude/settings.json: open .claude/settings.json: permission denied`. "A reason keeps a path outside the project as it is" changes only its last sentence to the same phrase; its scenarios are unchanged. The new ADDED requirement "Status and doctor print error causes without a path" covers items 1 and 2.

Rejected: an ADDED requirement that overrides the two (the conflict would stay in the main spec until someone reads both).

The ADDED requirement's last sentence is a prohibition (`MUST NOT hold an absolute path, a path from an OS error, or the project directory's name`), with a runtime entry shown by the shown-name rule, so it agrees with its scenario "Status names a refused runtime entry as doctor does", whose line holds `.specwave/run`. "A reason shows a runtime entry's name safely" exempts a tool's own quoted `--version` output (see Non-Goals), so the requirement does not forbid what the code prints by design.

### D8. Status and doctor name a record that could not be checked (stage 5 review)

`inspectServer` (`diag.go`) judges the host with `hostVerdict`, as `runningServer` does: `verdictOff` keeps the ADR-073 reason and remove fix; `verdictUnknown` with a pid that is a running process of this user and a port above 0, or a probe refused at connect time with `errInterfacesUnlisted`, sets `ReadErr` to `doctor.ErrRecordUnchecked`; `verdictUnknown` with a dead pid or no port falls through, so it is reported as not running with the start fix, as `serve` treats it as stale. Nothing is dialed in any of these cases.

`internal/doctor` exports `ErrRecordUnchecked` and `RecordUncheckedReason` (`the server record could not be checked: this machine's interfaces could not be listed to confirm its address, so it is kept`). `ServerHealth` fails the check with that reason and the fix `specwave doctor` (`ReportFix`: run doctor again once the interfaces can be listed), never the remove fix, since `serve` and `stop` keep the record; `errorCause` gives the cause's fixed text. `status` prints `specwave status: ` and the same reason (D1 already takes it from `ServerHealth`), exits 1, and its text form prints `specwave: not confirmed: the server record could not be checked` and `check it with: specwave doctor` instead of the start hint. `serve` and `stop` print the same reason before `; run "specwave doctor"`, so the three commands share one text.

Rejected: a warning instead of a failure (doctor would exit 0 while `serve` exits 1 for the same record); the start fix (`serve` would refuse it); a fix that removes the record (it may name a running server).

The `cli-diagnostics` requirement "Doctor reports a server record that names another machine" is MODIFIED (Round 2) so the two requirements do not overlap: its trigger is a host the rule refuses for good (a name or other non-literal form, link-local, multicast, or an IP literal that a readable interface list does not hold, `verdictOff`), and a host a failed listing leaves unchecked follows the ADDED "Status and doctor report a record whose host cannot be checked". Its three scenarios are copied unchanged.

### D9. An interrupted probe judges nothing (Round 2)

`main` cancels the context on SIGINT or SIGTERM. Before this round, `probePatient` returned "not live" when that context ended during step 5's probe or its backoff, and `runningServer` removed the record and the token file of a server that may be running. `runningServer` now checks `ctx.Err()` after `probePatient` and, when the context is done, returns `recordInterrupted` without removing anything. `serve` (foreground and the `--detach` parent, before any child starts) and `stop` then exit 1 and print nothing: the user interrupted the command, and "nothing was running" would be false. `serveDetached`'s re-check after a child exit attaches only on `recordLive`, so an interrupted re-check reports the child failure as before. Steps 1 to 4 need no network and do not read the context, so they are unchanged. `TestInterruptedProbeKeepsRecord` cancels the context before the probe and from inside the probe dial (`probeDial` seam) for `serve --port 0`, `serve --port 0 --detach`, and `stop`: exit 1, no output, record and token file equal byte for byte, one probe, no `server.log`.

Rejected: a stderr line for the interrupt (the shell already shows the signal, and other commands exit quietly on it, as `serveDetached` does on `ctx.Done()`); removing the record when the pid is dead at interrupt time (step 2 already removed a dead pid's record before the probe).

## Flows

### HLD

The parts the change touches, all in the CLI: the status lines, doctor's probe reasons, the status session client's dialer, and `runningServer`'s verdict. Hooks, adapter, enrichers, store, projector, hub, broker, steer queue, browser, OpenSpec CLI state reads, and transcripts are not involved.

```mermaid
flowchart LR
  user[Engineer in a terminal] --> cli[serve / stop / status / doctor]
  sj[(.specwave/run/server.json)] --> cli
  tok[(.specwave/run/token)] --> cli
  ifs[(OS interface list)] --> verdict{{NEW host verdict: local, off, unknown}}
  cli --> verdict
  verdict -->|unknown, live pid| kept[NEW record kept: serve and stop exit 1]
  verdict -->|off| stale[record stale or unusable, unchanged]
  verdict -->|local| probe[probe client, connect-time check]
  cli --> sess[status session read]
  sess --> ctl{{NEW connect-time check on the token client}}
  ctl --> srv[specwave server on loopback]
  probe --> srv
  cli --> reasons[NEW path-free status lines and probe causes]
  bin[(claude / openspec --version)] --> reasons
```

### LLD

How `runningServer` decides, in order (D4).

```mermaid
flowchart TD
  r[read server.json] --> ok{readable?}
  ok -->|no| rm[remove as stale]
  ok -->|yes| pid{pid a running process of this user?}
  pid -->|no| rm
  pid -->|yes| v{host verdict}
  v -->|off| rm
  v -->|unknown: interface list failed| keep[kept: nothing dialed, removed, or written]
  v -->|local| pr[probe /healthz with retries]
  pr -->|answers with the pid| live[running: attach or stop it]
  pr -->|refused at connect: interface list failed| keep
  pr -->|no answer| rm
  keep --> exit1[serve / stop: one stderr line, exit 1]
```

How `status` builds its two lines (D1).

```mermaid
sequenceDiagram
  participant U as Engineer
  participant S as specwave status
  participant I as inspectServer
  participant D as internal/doctor
  participant C as statusClient
  U->>S: specwave status
  S->>I: inspect record
  I-->>S: ReadErr (may hold a path)
  S->>D: ServerHealth(d).Reason
  D-->>S: path-free reason
  S-->>U: stderr: specwave status: reason (exit 1)
  Note over S,C: healthy server only
  S->>C: GET /v1/state, dial checked by refuseOffMachine
  C-->>S: error (token file, route, or other)
  S->>D: Cause(err) for token or other errors
  S-->>U: session: unknown: path-free cause
```

How a version probe's error becomes a reason (D2).

```mermaid
flowchart TD
  e[RunVersion error] --> nf{exec.ErrNotFound?}
  nf -->|yes| w1[not on PATH, unchanged]
  nf -->|no| ex{exec.ExitError?}
  ex -->|yes| s1[exit status n or signal: name]
  ex -->|no| to{RunVersion timeout?}
  to -->|yes| s2[did not answer within the timeout]
  to -->|no| pe{fs.PathError?}
  pe -->|yes| s3[OS cause without the path]
  pe -->|no| s4[the cause is not shown, as it could name a path]
```

### User flow

An engineer whose machine cannot list its interfaces keeps a LAN server's record instead of losing it, and every line they read names no path.

```mermaid
flowchart TD
  a[Run specwave serve] --> b{record names a LAN address, interfaces not listed?}
  b -->|yes| c[stderr: the record is kept, run specwave doctor; exit 1]
  c --> d[Run specwave doctor]
  d --> e[Reasons with no path; server health names the record]
  b -->|no| f[serve attaches or starts as today]
  a2[Run specwave status] --> g[stderr reason and session line with no path]
```

### System flow

The order inside one CLI run; the new steps are the verdict, the kept result, the interrupted result (Round 2), and the status client's `Control`. No hook, route handler, goroutine, store, SSE stream, or hook response is involved.

```mermaid
flowchart LR
  s1[checkRuntimeDir] --> s2[readServerInfo]
  s2 --> s3[serverProcessAlive, unchanged]
  s3 --> s4[NEW hostVerdict]
  s4 -->|unknown| s5[NEW recordKept: stderr line, exit 1]
  s4 -->|off| s6[remove record and token file]
  s4 -->|local| s7[probeHealth, dialer Control refuseOffMachine]
  s7 --> s8[attach, start, or stop as today]
  s7 -->|context cancelled| s9[NEW recordInterrupted: exit 1, nothing removed]
  t1[status healthy] --> t2[statusToken]
  t2 --> t3[NEW statusClient dialer Control refuseOffMachine]
  t3 --> t4[GET /v1/state and /v1/sessions on loopback]
```

### Data stores

What the change reads and writes: it reads `server.json`, `run/token`, and the OS interface list; on a kept record it writes nothing; it removes a stale record and its token file as before; `status` and `doctor` write nothing and print only path-free text.

```mermaid
flowchart LR
  sj[(.specwave/run/server.json)] --> mem[record in memory]
  tok[(.specwave/run/token)] --> mem
  ifs[(OS interface addresses)] --> verdict[host verdict]
  mem --> verdict
  verdict -->|kept| none[no write]
  verdict -->|stale| rm[remove server.json and run/token]
  verdict -->|local| tcp[(TCP to this machine only)]
  mem --> out[(stdout and stderr: path-free reasons)]
```

Rendering: every diagram is checked with `@mermaid-js/mermaid-cli` (`mmdc`) before the artifact is finished; the result is recorded under task 1.1.

## Risks / Trade-offs

- [A kept record keeps `specwave hook` sending to `127.0.0.1:<recorded port>`] → While the listing fails and the pid runs, `serve --detach` does not replace the record, so the forwarder keeps using its port (it checks only the pid, ADR-066). Documented in the ADR-066 threat row of ARCHITECTURE §11; the window ends when the listing works or the pid ends.
- [A kept record makes `serve` exit 1 at every `SessionStart` while the listing fails] → The agent session is not blocked (`|| true`), the line says to run `doctor`, and a dead pid still clears the record (D4 step 2).
- [`fixedCause` gains one text for the token size error] → The text is a constant written by `statusToken`; `TestErrorCause` gets the case.
- [The VRF sentence documents rather than closes a gap] → Same class as the accepted tentative-IPv6 and Windows-anycast risk of ADR-073: one `/healthz` GET with no token.
- [The binary test cannot prove "never dialed"] → The in-process test keeps the dial recorder (D6).

## Migration Plan

None: no file format, config key, endpoint, or flag changes. A record kept under D4 is the same file `serve` and `stop` used before. Rollback is a revert of the change's commit.
