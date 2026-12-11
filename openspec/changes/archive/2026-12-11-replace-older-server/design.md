# Design

## Context

Observed (read-only, 2026-12-11), in `cmd/specwave/`:

- `serve.go` `runServe`: takes the start lock (`acquireStartLock`), calls `runningServer`; on `recordLive` it releases the lock and calls `attach`, which prints "is already running for this project" and exits 0. Nothing compares versions.
- `runningServer` (ADR-071, ADR-073, `fix-security-nits`): a record is live only when the pid is a running process of this user (not a zombie, not another user's) and `/healthz` answers with that pid, probed patiently. It returns `serverInfo` from `server.json`, which has `Version`, written by the server at its own start.
- `stop.go` `runStop`: calls `runningServer`, signals the verified pid with `terminate` (SIGTERM; `TerminateProcess` on Windows), waits `stopWait` (5 s) with `waitStopped`, then `Kill` and waits `killWait` (1 s), then removes `server.json` and the token file by `removeServerInfoIf` and `removeTokenFileIf` (only if they still name that pid and token hash).
- `serveForeground` shutdown: broker `Close` (held `PermissionRequest` hooks answer empty), hub `Close`, `srv.Shutdown` (5 s), pipeline `Close` (flush), then removes its own record. The store recovers the latest session on the next start.
- `serveDetached`: the parent checks the record under the lock, releases it, spawns `serve --host --port --open=false` as a child (which takes the lock itself), and waits 2 s for the child's `/healthz`.
- `reportConflict`: when the port is held and `/healthz` answers a pid that no record in this project names, it already prints `in use by another specwave server (pid N, version V), probably for a different project`.
- `diag.go` `inspectServer` (shared by `status` and `doctor`) reads `h.Version` from `/healthz` into `doctor.Server.Version`; `status` prints `version:`; `doctor`'s `server health` check passes on `Healthy`.
- `hooks/hooks.json`: `SessionStart` (async) and `UserPromptSubmit` (async) both run `serve --detach --quiet`, ADR-075, through `$CLAUDE_PLUGIN_ROOT/bin/specwave`, which resolves the binary of the plugin's version. After an upgrade that binary is the new one, so the new binary is the one that sees the old server.
- No SemVer comparison exists in `cmd/`; `internal/doctor.Version` is `major.minor.patch` only and has no prerelease; `internal/enrich/openspec/version.go` is for OpenSpec's own policy. `main.version` is `dev` for a plain `go build`, and a release string such as `0.2.0` from GoReleaser.
- Dashboard (`web/src/state/stream.ts`): a stream error gives `reconnecting`, then `offline` after 3 failures; a `401` gives `offline` with the hint `conn.hint.unauthorized` ("The server did not accept this session. Open the dashboard link from your terminal again."), a `403` its sibling. Tokens are per server start (SEC-02), so a tab of the old server meets `401` from the new one.

## Goals / Non-Goals

**Goals:**
- After an upgrade, the first `serve` of the new version (in practice the hook) leaves a server of that version running on the same port, with no manual `specwave stop`.
- The stop uses exactly the verification of `specwave stop`; no new way to signal a process.
- Exactly one replacement under overlapping starts; no downgrade; no guessing on unparseable versions.
- The agent is never blocked or altered, nothing printed on stdout by the hook path, exit 0 as an attach would.
- `status` and `doctor` say when the server is older, with both versions and the fix.

**Non-Goals:**
- Replacing a server of another project, or any process not recorded in this project's `server.json` (`reportConflict` stays).
- A UI change, a new config key or flag, a hook or launcher change, a new endpoint.
- Preserving held approvals across the restart (they answer empty by design, ADR-049).

## Decisions

Each decision is an open decision the user can change before apply; the default is what the tasks implement.

### D1. Replace only a strictly older recorded server (default)

`serve` compares the running server's version (as `/healthz` reports it, which cannot be stale the way `server.json` could, falling back to nothing) with its own `main.version`. Strictly older (SemVer 2.0.0 precedence; prerelease below release; build metadata ignored; one leading `v` tolerated) means replace. Same, newer, `dev`, empty, or unparseable on either side means attach, as today. A local build counts as unparseable on either side, like `dev` (review round 1, F1): the version `make build` stamps with `git describe --tags --always --dirty` (a last prerelease identifier that ends in `<n>-g<hex>` or `-dirty`, or is `dirty`, as in `v0.2.0-1-g8a7bed4`, `v0.2.0-1-g8a7bed4-dirty`, `v0.2.0-dirty`, `v0.2.0-rc.1-3-gabc1234`, and `v0.3.0-rc.1-dirty`, a dirty tree at an exact prerelease tag, review round 2, F2) is valid SemVer but sorts below the tag it is usually newer than, so a release never replaces a developer's local server and a local build never replaces a release server.

Alternatives rejected:
- Replace on any difference: an older plugin or a stray older binary would downgrade a newer server and the two would fight on every hook.
- Compare `server.json`'s `Version`: it is the same trust level as the pid, but `/healthz` is already probed and is the live answer; the record is only used for pid, port, and token hash. If `/healthz` carries no parseable version the run attaches.
- Add a protocol or API version instead: the user's problem is the shipped UI and server, which are released together; SemVer of the binary is the version that matters, and no new field is needed.

New dependency: none. A 40-line parser in `cmd/specwave/semver.go` (numeric core, dot-separated prerelease identifiers compared as SemVer 2.0.0 says) replaces `golang.org/x/mod/semver` (BSD-3), which is permitted by licence but not needed.

### D2. Replacement is the `stop` path, extracted and shared (default)

The stop sequence of `runStop` (find process, `terminate`, `waitStopped(stopWait)`, kill after the wait, `waitStopped(killWait)`, remove `server.json` and token file only while they still name that pid and token hash) becomes one function, `stopRecorded(ctx, paths, s) error`, that `runStop` and `serve` both call. It is given the `serverInfo` that `runningServer` just returned `recordLive` for, so the pid and ownership checks of ADR-071 and the connect-time host check of ADR-073 have already run under the same lock. `serve` adds no second check and no second signal path. Total budget is at most `stopWait + killWait` (6 s).

Alternatives rejected:
- Re-exec `specwave stop` as a child: another process, another probe, and the version of the `stop` it runs could differ.
- A new HTTP shutdown route: a new endpoint and a new mutating surface; the signal path already exists and is verified.
- Kill without the graceful wait: loses the pipeline flush that `Shutdown` and `ingest.Close` perform (NFR-06).

### D3. Shutdown and recovery semantics are unchanged (default)

The old server shuts down as on any `stop`: broker `Close` answers every held `PermissionRequest` empty (the terminal prompt appears, nothing is decided for the user, SEC-07), the hub closes every stream, the pipeline flushes, and the record goes. Steering notes not yet delivered stay in the old server's memory queue and are lost, exactly as on `stop` or a crash today (ARCHITECTURE §7.5 keeps them in memory). The new server opens the store and recovers the latest session from the JSONL log, which is the truth. The change adds no event kind and no store format; an old log stays replayable (NFR-07). Documented in the ADR as a one-time cost at upgrade.

Alternative rejected: a handoff of queues between servers (new protocol, new failure modes, and the queues are best-effort by design).

### D4. One replacement through the start lock (default)

`runServe` already holds the start lock from the record check to the first `/healthz` of the new server. The version decision and `stopRecorded` run inside that hold, before the bind, in the foreground path. In the `--detach` path the parent runs the decision and the stop under its own lock hold, then releases the lock and spawns the child as today; the child takes the lock, finds no record, and starts. A second overlapping parent that takes the lock after the stop finds no record (or the child's), and attaches or spawns a child that attaches, as it does today for a fresh start. The first parent to see the old server is the only one that signals it; every later one sees the new record. `startLockWait` (15 s) already covers the 6 s stop budget plus the start; the detach wait of 2 s begins after the spawn, so it does not include the stop. On a file system without advisory locks the replacement runs unserialized, as every start does: the worst case is two stops of one pid, which the second finds already gone (`terminate` on a dead pid is ignored when `serverProcessAlive` is false), and a port-0 overlap as already documented.

Alternative rejected: a separate "upgrade lock": the start lock already protects the record, and a second lock would need an order rule against it.

### D5. Open dashboard tabs: no UI change (default)

The old server closes the hub, so the tab's stream ends and the indicator shows `reconnecting`, then `offline` after three failures while nothing listens. If the new server is already up on the same port, the stream's next attempt gets `401` (new token) and shows `offline` with `conn.hint.unauthorized`, "Open the dashboard link from your terminal again." That is the correct instruction, and the UI keeps no token on disk (SEC-02). A hook-started replacement is quiet and prints no link; `specwave serve --open` (or the `/specwave` skill dashboard command) attaches and prints a fresh one. `status` already prints `run "specwave serve --open" for a signed-in tab` (`doctor.StartFix`).

Alternatives rejected: a tab that auto-reloads the new UI (needs the token, which the tab cannot learn without a new unauthenticated channel); a `GET /healthz` version poll in the UI (a UI change for an indicator that already says the right thing). If the user wants a clearer message ("the server was upgraded"), it is a later UI change.

### D6. Fail open on every error (default)

| Step | Failure | Result |
|---|---|---|
| Parse a version | either side unparseable or `dev` | attach |
| `stopRecorded` | signal refused and pid still running, or still running after kill | attach to the old server; hook path silent, exit 0; interactive prints one stderr line `specwave serve: the running server is version A, this is B, and could not be stopped; run "specwave stop"` |
| `stopRecorded` | pid already gone or record removed meanwhile | continue to start |
| Start after a successful stop | bind or child failure | reported as any failed start (exit 1, existing messages); the hook ignores the exit (`|| true`) and the next `UserPromptSubmit` starts again (ADR-075). The new server binds the port the old one held unless `--port`, `SPECWAVE_PORT`, or a config file sets one (review round 1), so a server started by hand with `--port X` is replaced on `X` even while another project's server holds the default port; a port that is set is used as given, and when another process holds it every start fails as it would with no old server |
| Context cancelled | SIGINT or SIGTERM during the wait | nothing further is signalled or removed; exit as `recordInterrupted` does |

`serve` never prints on stdout in the hook path (`--quiet`), and with a failed stop under `--quiet` it prints nothing on stderr either. A successful interactive replacement prints one stdout line (`specwave: stopped version A (pid N), starting B`) before the usual `running at` line.

Alternative rejected: refuse to start (exit 1) when the old server cannot be stopped: it would turn an upgrade problem into a missing dashboard; attaching to a working older server is strictly better and says so.

### D7. `status` and `doctor` report, never act (default)

`inspectServer` already carries `doctor.Server.Version` from `/healthz`. `status` adds a line `outdated: the binary is B; run "specwave serve" to replace this server` and a JSON boolean `outdated` (additive field; existing fields unchanged, FR-90 stable form). `doctor`'s `server health` check returns a warning (not a failure, so `doctor` still exits 0: the next hook replaces the server anyway) with the single fix `specwave serve`. Both use the shared parser; unparseable gives no note. Both stay read-only (FR-05, "Diagnostics are read-only").

Alternative rejected: doctor failing the check: an automatic fix is one hook away and exit 1 after every upgrade would be noise.

### D8. No config key, always on (default)

Always on, per the request. Alternative: `server.replace_older` (default true) or a `--no-replace` flag, for a user who deliberately keeps an old server running. Rejected for v1: the user can run an older binary (it attaches, never downgrades, D1) and a key adds a TRD §7.3 row, `docs/CONFIG.md`, and `internal/config` work for a rare need. Adopting it later is additive.

### D9. A server on the port that is not this project's record stays out of scope (default)

`reportConflict` keeps its text and already names the version (`version %s`); the change only adds a scenario that pins it. `serve` never signals a pid that this project's `server.json` does not name, so another project's server (or another user's, or a process squatting on the port) is never stopped.

## Flows

### HLD

This diagram shows the parts the change touches (new: the version decision and the shared stop function in `cmd/specwave`; the rest exists) and applies D1, D2 and D4.

```mermaid
flowchart LR
  CC[Claude Code hooks<br/>SessionStart / UserPromptSubmit] -->|serve --detach --quiet| L[bin/specwave launcher<br/>new plugin version]
  L --> NEW[specwave serve NEW]
  NEW -->|start lock| LOCK[(run/serve.lock)]
  NEW -->|read| REC[(run/server.json + token)]
  NEW -->|GET /healthz| OLD[specwave server OLD<br/>version 0.1.0]
  NEW:::new -->|stopRecorded: SIGTERM, wait, kill| OLD
  OLD -->|flush| LOG[(sessions/*.jsonl)]
  NEW -->|spawn child, bind, new token| SRV[specwave server NEW<br/>version 0.2.0]
  SRV -->|recover latest session| LOG
  SRV -->|SSE, 401 for old token| TAB[Browser tab]
  classDef new stroke-width:3px
```

### LLD

The `serve` decision after the record check, with the replacement branch new (D1, D2, D6):

```mermaid
flowchart TD
  A[serve: take start lock] --> B{runningServer}
  B -->|none| S[start server]
  B -->|kept or interrupted| X[exit 1, nothing changed]
  B -->|live| C{versions: running older than own?<br/>both parse, not dev}
  C -->|no: same, newer, dev, unparseable| AT[attach, exit 0]
  C -->|yes| D[stopRecorded: terminate pid, wait 5 s, kill, wait 1 s,<br/>remove record and token if they still name it]
  D -->|stopped| S
  D -->|still running or error| F{--quiet?}
  F -->|yes| AT
  F -->|no| N[stderr one line, both versions] --> AT
  S --> E{--detach?}
  E -->|yes| G[release lock, spawn child, wait healthz 2 s]
  E -->|no| H[bind, token, server.json, serve]
```

The sequence of an upgrade with an open tab and two overlapping hooks (D3, D4, D5):

```mermaid
sequenceDiagram
  participant H1 as hook 1 (serve NEW)
  participant H2 as hook 2 (serve NEW)
  participant O as server OLD 0.1.0
  participant C as child (serve NEW)
  participant T as tab
  H1->>H1: take start lock
  H2->>H2: wait for lock (poll)
  H1->>O: GET /healthz (version 0.1.0 < 0.2.0)
  H1->>O: SIGTERM (pid from server.json, ADR-071 verified)
  O->>O: broker Close (held approvals answer empty), hub Close, flush
  O-->>T: stream ends
  O->>O: remove server.json and token
  H1->>H1: release lock, spawn child
  C->>C: take lock, no record, bind, new token, write server.json
  C-->>H1: /healthz version 0.2.0
  H2->>H2: take lock, record live, same version
  H2->>C: attach, exit 0
  T->>C: GET /v1/stream (old token)
  C-->>T: 401
  T->>T: offline, hint: open the dashboard link again
```

### User flow

The engineer upgrades the plugin and keeps working; this shows what they see (D3, D5, D6).

```mermaid
flowchart TD
  U[Engineer upgrades the plugin to 0.2.0] --> P[Next prompt or new session]
  P --> R[Hook runs serve --detach --quiet: old server replaced, no output]
  R --> Q{Dashboard tab open?}
  Q -->|no| O[Opens the dashboard: 0.2.0 UI]
  Q -->|yes| T[Tab shows reconnecting, then offline:<br/>open the dashboard link again]
  T --> L[specwave serve --open prints a signed-in link]
  L --> O
  R --> S[specwave status or doctor: no outdated note]
```

### System flow

The hook-triggered system path in order, with the held-approval and store effects (D2, D3, D4):

```mermaid
flowchart TD
  H[UserPromptSubmit async command] --> S[serve --detach --quiet]
  S --> LK[flock run/serve.lock]
  LK --> RS[runningServer: server.json, pid alive and own, GET /healthz]
  RS --> V[compare healthz version with main.version]
  V --> ST[stopRecorded: SIGTERM]
  ST --> SH[old: approvals.Close, hub.Close, Shutdown, ingest.Close fsync]
  SH --> RM[remove server.json and token]
  RM --> CH[spawn child serve --port P]
  CH --> NS[new: bind, token, server.json, store open, recover latest session]
  NS --> HZ[GET /healthz version 0.2.0]
  HZ --> HK[later hook POSTs reach the new server]
```

### Data flow

The stores the change reads or writes (D2, D3; no new file and no new format):

```mermaid
flowchart LR
  VER[main.version of the binary] --> CMP[version decision]
  HZ[GET /healthz version] --> CMP
  SJ[(server.json pid, port, token_hash)] -->|read| CMP
  CMP -->|older| STOP[stopRecorded]
  STOP -->|remove if still named| SJ
  STOP -->|remove if hash matches| TK[(run/token)]
  OLDP[old server memory: steer queue, broker holds] -.lost on stop, by design.-> X((discarded))
  OLDP -->|fsync on close| EV[(sessions/id/events.jsonl, meta.json)]
  NEWP[new server] -->|write| SJ
  NEWP -->|write| TK
  EV -->|recover latest session| NEWP
  NEWP -->|SSE snapshot| BR[Browser store, memory only]
```

Mermaid rendering is checked with `npx -y @mermaid-js/mermaid-cli` (11.17.1) at propose time and again at apply (task 1.1).

## Risks / Trade-offs

- **Signalling a process from an unattended hook.** The target is only the pid in this project's `server.json` that passed ADR-071 (a running process of this user) and whose recorded port answered `/healthz` with that pid and an older version, under the start lock, on a host of this machine (ADR-073). A `/healthz` answer proves nothing about the pid (ADR-066): any listener on the recorded port can claim any pid and any version. So this extends remaining risk (1) of the ARCHITECTURE §11 squatted-port row from a user-run `specwave stop` to the hook-started `serve` (`SessionStart` and every `UserPromptSubmit`), with no user action: a same-user process that holds the recorded port and answers with the recorded pid and a parseable older version (for example `0.0.0`) gets the recorded pid SIGTERM, then a kill after 5 s. The pid is still only a running process of this user named by a record this user owns, so it stays a local denial of service against the user's own process, with no approval path and nothing another user can trigger (corrected in review round 1; the earlier text said a tampered record could not name a foreign pid). Not done: signalling only when `lookupOwner` confirms the pid holds the port, because that lookup is best effort (`lsof`, `ss`, `netstat`) and would turn a missing tool into a server that is never upgraded.
- **Lost undelivered notes and held approvals at upgrade.** Approvals fall back to the terminal prompt; notes are rewritten by the user. Accepted, documented (D3).
- **Restart on every start if the versions flap.** Not possible: only a strictly older server is stopped, and the new one is not older than itself.
- **A newer plugin version string that sorts wrongly.** Release versions are plain SemVer (`.claude-plugin/plugin.json` and GoReleaser share one SemVer); prerelease and `dev` are covered by tests.
- **`status --json` gains a field.** Additive; consumers that ignore unknown fields are unaffected.
- **Windows.** `terminate` is `TerminateProcess` there (no graceful path), so the old server may leave its record: `stopRecorded` removes both files when they still name the pid, as `stop` does.

## Migration Plan

None. A server of a version that has no `version` in `/healthz` (none is known) is unparseable and attached to. Rollback is removing the decision call in `runServe`; `stopRecorded` stays shared with `stop`.

## Open Questions

For the user (defaults above are what the tasks implement): D1 replace only strictly older, `/healthz` as the version source; D2 share the `stop` path; D3 lose queued notes at the upgrade; D4 under the start lock; D5 no UI change, no link printed by a quiet hook; D6 attach on a failed stop, one stderr line when not quiet; D7 `doctor` warns, does not fail; D8 always on, no key; D9 foreign servers untouched.

## Accepted defaults (2026-12-11, user applied without override)

The user ran apply on 2026-12-11 after seeing D1 to D9 and changed none of them, so every default above is accepted as written: D1 replace only a strictly older recorded server, with the `/healthz` version as the source; D2 the replacement is the shared `stop` sequence (`stopRecorded`); D3 shutdown and recovery semantics unchanged, undelivered notes lost at the upgrade; D4 the decision and the stop run under the start lock; D5 no UI change and no link printed by a quiet hook; D6 fail open, attach on a failed stop, one stderr line only without `--quiet`; D7 `status` and `doctor` report, `doctor` warns and does not fail; D8 always on, no key or flag; D9 a server that is not this project's record is never stopped. The new ADR (task 6.5) carries this date and answer in its status column.

Apply notes (stage 1, 2026-12-11), recorded so the reviewers see them; neither changes a decision:

- `stopRecorded` has a fourth parameter, `progress func(string)`, for the one line `stop` prints before the kill (`pid N did not shut down within 5s; killing it`); `serve` passes `nil`, so a replacement prints no extra line (D6).
- The waits in `stopRecorded` honour the context (D6, "Context cancelled"). Because `stop` shares the function, a `specwave stop` interrupted by SIGINT or SIGTERM during its wait now exits 1 with nothing further signalled or removed, as an interrupted probe already does (ARCHITECTURE §15 "Stale server.json" row); before, it kept waiting and then killed.
- The two signals go through package seams (`signalTerminate`, `signalKill` in `cmd/specwave/stop.go`) so tests can count them per pid and refuse one (task 3.2, 4.1, 4.3); `stopWait` and `killWait` became variables so tests can shorten them. Production values are unchanged (5 s, 1 s).
- `doctor.Server` gains `Binary` and `Outdated`; `cmd/specwave` decides `Outdated` with the shared parser (`olderVersion` in `semver.go`), so `internal/doctor` holds no version parser.

Review round 1 notes (2026-12-11), from the stage 5 findings; the first narrows D1 as its own clause says, the others change no decision:

- `olderVersion` treats a `git describe` version on either side as a local build (`localBuild` in `semver.go`): attach, no `outdated` note (D1 above; F1).
- `stopRecorded` checks the context before the first signal, so a `serve` interrupted between the record check and the stop signals nothing and exits 1 (D6, "Context cancelled").
- The replacing server binds the replaced server's port unless a port is set (`replacementPort` in `serve.go`; D6 table).
- `status`, `doctor`, and the `serve` port conflict print a `/healthz` version only when it is a plain version (ASCII letters, digits, `.`, `+`, `-`, at most 128 bytes, so every version that parses and `dev`), else `unknown` (`displayVersion` in `semver.go`): the holder of the port chooses that string. `dev` stays printed because it is a real build's version; the finding suggested `parseSemver`, which would print `unknown` for every plain `go build`.
- The three tests that ran `serve` without `--port` now pass `--port 0`.
