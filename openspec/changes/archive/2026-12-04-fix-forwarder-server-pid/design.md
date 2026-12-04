# Design

## Context

See proposal.md (Why). Today `forwardHook` in `cmd/specwave/hook.go` reads stdin, then calls `hookPort` inside `withDeadline` (the stdin deadline, 2 s from start). `hookPort` checks that `.specwave/` and `run/` are private directories of this user, reads `server.json` with `readPrivateFile` (no symlink, no FIFO, single link, user-owned, no group or other bits, non-blocking), decodes only `port`, and returns it. `forward.Post` then dials `127.0.0.1:<port>`.

`serve` writes `pid` into `server.json` for every start (ARCHITECTURE §9) and removes the record on a clean stop. A crash (`kill -9`, OOM, panic outside `recover`) leaves the record. `serve`, `stop`, `status`, and `doctor` already treat that record as stale with `processAlive(pid)` plus a `/healthz` answer carrying the same pid (ADR-017; `serverfile.go` `liveServer`, `diag.go` `inspectServer`).

`processAlive` on Unix is `kill(pid, 0)` and counts `EPERM` (the pid exists but belongs to another user) as alive, because its callers follow it with the `/healthz` pid check. On Windows it is `OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)` plus `GetExitCodeProcess == STILL_ACTIVE`, with no owner check.

## Goals / Non-Goals

**Goals:**
- No payload, above all no `PermissionRequest`, leaves the forwarder when `server.json` names a process that is not this user's running server process.
- Keep every fail-open property of the `hook-forwarder` capability: exit 0, empty stdout, stderr only with `SPECWAVE_DEBUG=1`, one budget from process start.
- Keep the forwarder's latency: no extra network round trip per hook.

**Non-Goals:**
- Proving that the process holding the port is the recorded server (see Decisions 3 and Risks).
- The HTTP hooks of `hooks/hooks.json`, which Claude Code sends without Specwave in the path.
- Any change to `serve`, `stop`, `status`, `doctor`, the hook route, `internal/forward`, or the plugin files.

## Decisions

1. **Decode `pid` with `port` and check it before the POST, inside the existing deadline.** `hookPort` becomes a reader of both fields (named for what it returns, for example `hookTarget`) and refuses a record whose `pid` is absent, `0`, negative, or not a live process of this user, with an error the debug line prints ("no server for this project (…); nothing forwarded", the existing wording). It runs in the same `withDeadline` call, so a slow process lookup cannot stretch the budget. Rejected: checking after the POST (the payload has already left); a separate file read (two reads can disagree, and the record is already in memory).

2. **Same-user process, stricter than `processAlive` (ADR-066).** The forwarder needs a new helper beside `processAlive` in `proc_unix.go` / `proc_windows.go`, for example `ownProcessAlive(pid int) bool`:
   - Both: `pid` from 1 to `math.MaxInt32` (`maxPID`), checked in `hookTarget` and again in the helper before any system call. The kernel and `OpenProcess` see only the low 32 bits of the Go `int`, so without the bound 4294967296 reads as `kill(0, 0)` (the caller's process group), 4294967295 as `kill(-1, 0)`, and 2^32 plus a live pid as that process (finding F1, stage 3).
   - Unix: `pid > 0` and `syscall.Kill(pid, 0) == nil`. `EPERM` means another user's process and counts as not alive. `ESRCH` means none. The owner check is therefore the kernel's signal permission: a forwarder that may signal every process (root, or `CAP_KILL` on Linux) gets success for any running pid, so for it only "running" is checked (finding F2, stage 5; remaining risk below). (Superseded 2026-12-04 by `fix-forwarder-zombie-pid`, ADR-071: on macOS and Linux the check reads the kernel's process record and compares the real and effective uid for every caller, root included, and refuses a zombie; `kill(pid, 0)` stays only on other Unix.)
   - Windows: `pid > 0`, `OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION)`, `GetExitCodeProcess == STILL_ACTIVE` (as `processAlive`), then `OpenProcessToken(TOKEN_QUERY)` and `GetTokenUser`, whose SID must equal the SID of the forwarder's own process token (`syscall.OpenCurrentProcessToken`). Any error counts as not alive. Standard library `syscall` only, no new module.

   Why: `server.json` is already required to be owned by this user, so the server that wrote it ran as this user. Another local user can recycle pids until one of theirs takes the dead server's pid (pid space is small: 99,999 on macOS, `pid_max` on Linux), and `processAlive` would then accept it. Requiring the same user removes that path for a forwarder that is not root (see Risks for root and `CAP_KILL`): another user cannot create a process owned by this user. Rejected: plain `processAlive` (the brief's minimum; leaves the cross-user pid-reuse path open on Unix and has no owner check on Windows); a check of the process's executable name or start time (platform-specific, `/proc` or `libproc` on Unix, slower, and still no proof).

3. **No `/healthz` probe and no token from the forwarder.** A `/healthz` request before each POST adds a loopback round trip to every command hook, already close to the 20 ms budget (ARCHITECTURE §10 measures the forwarder at p99 19–28 ms), and proves nothing: `/healthz` is public, and a squatter can answer it with the recorded pid, which any user can read from `ps`. Sending the per-start token from `run/token` authenticates the forwarder to the server, not the server to the forwarder, would hand the token to whatever listens, and the hook route is public by design (SEC-02). A server proof (for example an HMAC of a forwarder nonce under the token, returned in a response header) is the only real identity check, but it changes the hook route's wire contract and is out of scope; it needs a user decision.

4. **Refusal is an ordinary fail-open path.** Same output as "no runtime file": nothing on stdout, exit 0, one `specwave hook:` line on stderr only with `SPECWAVE_DEBUG=1`. The `SessionStart` command still runs `serve --detach --quiet` first, which replaces a stale record (ADR-017; corrected 2026-12-04, ADR-071: a record is stale once the pid is not this user's running process or `/healthz` stops answering with it), so a crashed server is restarted by the next session and its hooks flow again; nothing is queued or retried by the forwarder.

5. **Tests use real processes.** A dead pid comes from a child process the test started and waited for (`exec.Command` of the test binary or `true`, then `Wait`); the test re-checks that the pid is not live before asserting, and skips if the OS already reused it. Another user's pid on Unix is pid 1 (`launchd`/`init`, owned by root); the case is skipped when the test runs as root. Each case points `server.json` at a live loopback listener that counts requests and must count zero. Existing tests that write `pid: 1` (`hook_unix_test.go`, `hook_stage3_test.go`) move to `os.Getpid()` where they expect a forward; the hardening cases that expect a refusal before any read keep any pid.

## Flows

### HLD

The parts the change touches: only the forwarder's runtime-file step gains the pid check (marked new); the server, hook route, and HTTP hooks are unchanged.

```mermaid
flowchart LR
  CC[Claude Code] -->|command hook stdin| L[bin/specwave launcher]
  L --> F[specwave hook forwarder]
  F -->|read port and pid| SJ[(.specwave/run/server.json)]
  F -->|NEW: pid is a live process of this user?| OS[OS process table]
  F -->|POST /v1/hooks/claude-code on 127.0.0.1:port| API[hook route]
  API --> AD[adapter] --> P[pipeline: enrich, redact, store, projector, hub]
  API -->|PermissionRequest| BR[approval broker]
  CC -.->|HTTP hooks to 127.0.0.1:4777, unchanged, no forwarder check| API
```

### LLD

Decision flow of one forwarder run after this change (Decision 1, 2, 4); the pid step is new, every refusal ends the same way.

```mermaid
flowchart TD
  S[start: budget 2 s, or hold + 5 s for PermissionRequest] --> R[read stdin, at most 1 MiB]
  R -->|too large or error| Q[print nothing, exit 0]
  R --> D[check .specwave/ and run/ are private dirs]
  D -->|refused| Q
  D --> J[read server.json, private file, non-blocking]
  J -->|missing, refused, bad JSON| Q
  J --> PT{port 1..65535?}
  PT -->|no| Q
  PT --> PD{NEW: pid in 1..2147483647 and a running process of this user?}
  PD -->|no: absent, 0, negative, exited, other user| Q
  PD -->|yes| POST[POST payload to 127.0.0.1:port]
  POST -->|error, timeout, non-2xx| Q
  POST --> C{reply empty or one contract JSON object for the event?}
  C -->|no| Q
  C -->|yes| O[print reply, exit 0]
```

Sequence of a crashed server with a squatter on its port, before and after (Decision 2, 3).

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant F as specwave hook
  participant FS as server.json
  participant OS as OS
  participant X as other process on the old port
  CC->>F: PermissionRequest payload on stdin
  F->>FS: read port and pid
  F->>OS: kill(pid, 0) or OpenProcess + token user
  alt pid exited or owned by another user
    OS-->>F: not this user's live process
    F-->>CC: empty stdout, exit 0 (terminal prompt appears)
    Note over F,X: X receives nothing
  else pid is this user's live process
    OS-->>F: alive, same user
    F->>X: POST /v1/hooks/claude-code
    X-->>F: reply
    F-->>CC: reply only if a contract shape
  end
```

User flow: an engineer using `hooks.command.json` whose server has crashed (Decision 4).

```mermaid
flowchart TD
  E[Engineer works in Claude Code with hooks.command.json] --> K[Specwave server crashes; server.json stays]
  K --> T[Agent asks for a permission]
  T --> H[PermissionRequest command hook runs specwave hook]
  H --> N[forwarder sees the dead pid and sends nothing]
  N --> P[Claude Code shows its own terminal prompt]
  P --> U[Engineer answers in the terminal]
  U --> NS[Next session: SessionStart runs serve --detach, the record is replaced, hooks flow again]
```

System flow, in order, for one command hook (Decision 1).

```mermaid
flowchart LR
  A[hook event fires] --> B[launcher execs specwave hook] --> C[stdin read under deadline]
  C --> D[withDeadline: private dirs, server.json, port, NEW pid check]
  D -->|refused| Z[exit 0, empty stdout]
  D -->|ok| E[forward.Post to 127.0.0.1:port, no proxy, no redirects]
  E --> G[hook route: guard, adapter, pipeline queue, store, hub; broker holds PermissionRequest]
  G --> H[response body]
  H --> I[forward.Classify and contract check] --> J[stdout or nothing, exit 0]
```

Data stores the change reads or writes: the forwarder now reads `pid` from `server.json` and asks the OS process table; it writes nothing. `events.jsonl`, `meta.json`, `config.yaml` (read only for the hold), the projection, and the browser store are reached only through the server, as before.

```mermaid
flowchart LR
  SV[specwave serve] -->|writes pid, port, token_hash at start; removes on clean stop| SJ[(server.json)]
  F[specwave hook] -->|reads port and pid| SJ
  F -->|reads approval.hold_seconds, held events only| CY[(config.yaml)]
  F -->|NEW: looks up pid and owner| PT[(OS process table)]
  F -->|POST when the check passes| SV
  SV -->|append| EV[(events.jsonl)]
  SV -->|cache| MJ[(meta.json)]
  SV -->|fold| PR[(in-memory projection)]
  PR -->|SSE| BS[(browser store)]
```

Rendering: all six diagrams rendered without error on 2026-12-03 with `@mermaid-js/mermaid-cli` 11.15.0 (`mmdc` from the local npx cache; no SVG has an error diagram). Recorded in tasks.md 1.1.

## Risks / Trade-offs

- [Same-user pid reuse] A crashed server's pid can later be taken by another process of the same user (an editor, a shell) while another user squats the port; the check then passes and the payload goes to the squatter. Another user cannot force this but can wait for it (corrected 2026-12-04, ADR-071 security review: another user can also steer it, not only wait, since macOS and Linux hand out pids in order and forking until the counter sits just below the recorded pid makes this user's next new process likely to take it). → Documented as remaining risk in ARCHITECTURE §11; the next `SessionStart` replaces the record (ADR-017), which shortens the window to the rest of the crashed session. (Corrected 2026-12-04, ADR-071: the record is replaced only once the pid is no longer this user's running process or `/healthz` stops answering with it; a squatter answering `/healthz` with the recorded pid keeps `serve --detach` attached.) Closing it fully needs a server proof (Decision 3), a user decision.
- [Root or `CAP_KILL` forwarder on Unix] `kill(pid, 0)` succeeds for every process when the caller may signal every process, so another user's process that takes the dead server's pid passes the check while another process holds the port. → Documented in the delta requirement, ARCHITECTURE §10, §11 (remaining risk 3), ADR-066, TRD §7.1, and the hook-contract skill; the scenario "Recorded pid belongs to another user" is limited to a forwarder that is not root. A per-OS owner lookup when the forwarder runs as root (`/proc/<pid>` owner on Linux, `sysctl` `kern.proc.pid` on macOS) was not built: the standard library has no portable call for it, and the case needs a root-owned `server.json`, so the server itself ran as root. (Superseded 2026-12-04 by `fix-forwarder-zombie-pid`, ADR-071: that lookup was built with the standard library, `kern.proc.pid` sysctl on macOS and `/proc/<pid>/status` on Linux, uid compared for every caller including root, which closes this risk there; `kill(pid, 0)` only on other Unix.)
- [HTTP hooks] With the default `hooks.json`, Claude Code posts `PermissionRequest` straight to 127.0.0.1:4777, so a squatter on 4777 after a crash can still answer it. → Out of scope (plugin wiring); recorded in ARCHITECTURE §11 as remaining risk and flagged for a user decision.
- [Check-then-use race] The server can die between the pid check and the POST. → The window is microseconds and the squatter must bind the port inside it; accepted.
- [Windows owner check] `OpenProcessToken` on a process of the same user but higher integrity (elevated) can fail with access denied, so an elevated server would get no forwarded hooks from a non-elevated session. → Fails open (nothing forwarded, terminal prompt). Same-integrity is the normal case; documented in ARCHITECTURE §10. CI checks `GOOS=windows go vet`; the Windows owner check has no Windows test runner for `cmd/specwave` and is reviewed by reading.
- [Container or PID-namespace setups] A forwarder in another PID namespace than the server sees the pid as missing. → Already unsupported (the forwarder reads the server's private `server.json` in the same project dir and dials loopback); fails open.

## Migration Plan

No data or config migration. A `server.json` written by any earlier `serve` already carries `pid`. Rollback is reverting the commit; nothing persists.
