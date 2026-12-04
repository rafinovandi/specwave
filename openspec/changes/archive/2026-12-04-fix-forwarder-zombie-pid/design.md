# Design

## Context

See proposal.md (Why). Today, after `fix-forwarder-server-pid` (#65, ADR-066):

- `hookTarget` (`cmd/specwave/hook.go`) reads `server.json` once, bounds the pid to 1..2147483647, and asks `ownProcessAlive(pid)`. It runs inside `withDeadline`, which starts a goroutine with no `recover`.
- `ownProcessAlive` on Unix (`proc_unix.go`) is `kill(pid, 0) == nil`. On Windows it is `OpenProcess` + `STILL_ACTIVE` + token user SID equal to the caller's.
- `processAlive` on Unix is `kill(pid, 0) == nil || EPERM`. `serverfile.go` (`liveServer`, `liveServerPatient`, used by `serve` through `runningServer` and by `stop`), `diag.go` (`inspectServer`, used by `status` and `doctor`), and `stop.go` (after `SIGTERM`/`Kill`, `waitStopped`) use it, then `/healthz` must answer with the recorded pid.

Facts checked for this design (2026-12-04, macOS 26.3 build 25D125, Darwin 25.3.0, Go 1.27.4, darwin/arm64, and darwin/amd64 under Rosetta):

- XNU `kill()` (`bsd/kern/kern_sig.c`, apple-oss-distributions/xnu `main`): for `pid > 0`, when `proc_find()` fails it returns 0 if `pzfind()` finds a zombie, before `cansignal()` runs. So a zombie of any user passes `kill(pid, 0)`. Checked locally for an own zombie: a child started with `os/exec`, exited, not waited for, gives `kill(pid, 0) == nil`.
- The standard library has no `syscall.SysctlRaw`. `syscall.Sysctl(name)` resolves the name through the `sysctl.name2oid` magic node, which does not take numeric parts: `syscall.Sysctl("kern.proc.pid.<pid>")` fails with `ENOENT` for every pid, and `"kern.proc.pid"` with `EINVAL`. The brief's suggested call does not exist.
- `syscall.Syscall6(syscall.SYS___SYSCTL, mib, 4, buf, &n, 0, 0)` with `mib = {CTL_KERN 1, KERN_PROC 14, KERN_PROC_PID 1, pid}` works from the standard library (corrected 2026-12-04, archive docs sweep: `Syscall6` on darwin is a raw trap, `SVC $0x80` in `syscall/asm_darwin_arm64.s` and `SYSCALL` in `asm_darwin_amd64.s` of Go 1.27.4, not libSystem's `syscall()`; `SYS___SYSCTL` = 202 on darwin amd64 and arm64). It returns 648 bytes (`sizeof(struct kinfo_proc)`) for a live process, 648 bytes for a zombie, and 0 bytes with no error for a pid with no process. Fixed offsets, identical on arm64 and amd64: `kp_proc.p_stat` at 36 (1 byte; `SIDL` 1, `SRUN` 2, `SSLEEP` 3, `SSTOP` 4, `SZOMB` 5), `kp_proc.p_pid` at 40 (`int32`), `kp_eproc.e_pcred.p_ruid` at 392, `p_svuid` at 396, `kp_eproc.e_ucred.cr_uid` (effective) at 420 (`uint32`, little-endian). Observed: own process `p_stat` 2, `p_pid` = own pid, ruid and `cr_uid` 501 = `getuid()`; pid 1 `p_stat` 2, ruid and `cr_uid` 0; own zombie `p_stat` 5, ruid 501; after `Wait`, 0 bytes.
- Linux `/proc/<pid>/status` carries `State:` (`Z (zombie)`, `X (dead)`), `Tgid:`, `Pid:`, and `Uid:` (real, effective, saved, filesystem) in one read. `/proc/<tid>/status` also exists for a thread id that is not listed in `/proc`, so `Tgid` must equal the pid. On Linux, `kill(pid, 0)` on another user's zombie still checks permission (the task exists until reaped), so only an own zombie passes there **[inference from the kernel's `check_kill_permission` path; the own-zombie case is what the tests show]**.

## Goals / Non-Goals

**Goals:**
- On macOS and Linux, a zombie never counts as a running server, and the owner of the recorded process is checked by its user id, not by signal permission, for every caller (root included).
- `serve`, `stop`, `status`, and `doctor` agree with the forwarder on Unix: a record whose pid is a zombie or another user's process is stale, so `serve --detach` replaces it instead of attaching to a squatter that answers `/healthz` with that pid.
- Correct ADR-066 remaining risk (1) and say what the stricter `serve` check closes.
- The forwarder stays fail-open even if the target lookup panics.
- Standard library only; no new Go module.

**Non-Goals:**
- A server identity proof (challenge under the token): needs a user decision (ADR-066, out of scope).
- The HTTP hooks of `hooks/hooks.json` (remaining risk (2)).
- A kernel-record check on FreeBSD, OpenBSD, NetBSD, DragonFly, Solaris, AIX (not release targets).
- Any Windows behaviour change.

## Decisions

1. **One Unix process check, built from the kernel's record where we can read it.** A new internal function returns the recorded process's state and user ids (a small struct: found, zombie, pid, ruid, euid) per OS:
   - `proc_darwin.go`: one `__sysctl` call with `{1, 14, 1, pid}` into a 648-byte buffer (`unsafe.Pointer` for the buffer and length, as the standard library itself does). Accept only when the call succeeds, exactly 648 bytes come back, `p_pid` equals the pid, and `p_stat` is `SRUN`, `SSLEEP`, or `SSTOP` (`SIDL` and `SZOMB` refused); ruid from `e_pcred.p_ruid`, euid from `e_ucred.cr_uid`. Offsets are named constants with a comment citing `<sys/sysctl.h>` and `<sys/proc.h>`; the `p_pid` cross-check makes a wrong offset fail closed.
   - `proc_linux.go`: one `os.ReadFile("/proc/<pid>/status")` (bounded); parse `State:`, `Tgid:`, `Pid:`, `Uid:`. Accept only when `Pid` and `Tgid` equal the pid, the state letter is not `Z` or `X`, and the `Uid:` line has four numbers. ruid and euid are the first two.
   - `proc_unix_other.go` (`unix && !darwin && !linux`): keep `kill(pid, 0) == nil` (`EPERM` refused), documented: a zombie passes there, and a root forwarder passes another user's process.

   `ownProcessAlive(pid)` on darwin and linux = `1 <= pid <= maxPID` (before any system call, as today) and a record that is found, not a zombie, names the pid, and has ruid and euid both equal to `os.Getuid()`. Comparing both ids refuses a setuid program run by another user and a process that changed its effective id. `kill(pid, 0)` is no longer needed on these two systems; the record answers "running" and "whose".

   Rejected: `golang.org/x/sys/unix.SysctlKinfoProc` (the cleanest call, but a second third-party module, which needs a user decision, and the standard library route works: the brief's fallback condition "only if the stdlib route is truly impossible" is not met); `syscall.Sysctl` by name (does not take the pid, see Context); `go:linkname` to the unexported `syscall.sysctl` (Go 1.23+ blocks pull linknames to unmarked symbols); running `ps` (a process start per hook, slower than the 20 ms hook budget allows, and parsing text); `proc_pidinfo`/`libproc` (needs cgo); `stat("/proc/<pid>")` owner on Linux (the directory turns root-owned for a non-dumpable process, and it says nothing about zombies).

2. **`serve`, `stop`, `status`, and `doctor` use the same check on Unix.** A zombie is not a running server, and the server that wrote a `server.json` this user owns ran as this user, so another user's process holding the pid is never this project's server. On Unix the loose `processAlive` (`EPERM` counts as alive) is replaced by the check of Decision 1 in `serverfile.go` (`liveServer`, `liveServerPatient`), `diag.go` (`inspectServer`), and `stop.go` (post-signal checks and `waitStopped`; a zombie left by a test's own child now counts as stopped). On Windows these callers keep today's `processAlive` (running, no owner check), because an elevated server must still be found from a non-elevated shell and Windows has no zombie state. Implementation: one name per platform for "this project's server process is running" (for example `serverProcessAlive`), equal to `ownProcessAlive` on Unix and `processAlive` on Windows; the loose Unix `processAlive` remains only if a test still needs it.

   What this closes: a squatter of another user can no longer keep the record alive. On macOS and Linux, after a crash, `serve --detach` at the next `SessionStart` (or any `serve`, `stop`) treats a record whose pid is a zombie or another user's process as stale, removes it with its token file, and starts a fresh server, whatever `/healthz` answers. What it does not close: remaining risk (1), a running process of the same user that takes the dead server's pid while another process holds the port and answers `/healthz` with that pid. `serve --detach` then attaches (ADR-017) and the record is not replaced, so the window lasts as long as both hold, not "until the next `SessionStart`". That is the corrected wording for ARCHITECTURE §11 and ADR-066.

3. **`withDeadline` recovers inside its goroutine.** The goroutine `defer`s a `recover` that turns a panic into an error (`internal error: <value>`), so `forwardHook` takes the ordinary "nothing forwarded" path: stdout empty, exit 0, one `specwave hook:` line with `SPECWAVE_DEBUG=1`. `withDeadline` also wraps the stdin read and the hold lookup, which gain the same guard. Rejected: a `recover` only in `hookTarget` (the other two callers stay exposed), and re-panicking on the main goroutine to reach `runHook`'s `recover` (a goroutine panic cannot be moved across).

4. **ADR-071, not a rewrite of ADR-066.** ADR-066 stays the decision "forward only to this user's running server process"; ADR-071 records how it is checked on macOS and Linux (kernel record, zombie refused, uid compared for every caller), the other-Unix fallback, the stricter stale-record rule for `serve`/`stop`/`status`/`doctor` on Unix (amending ADR-017's "live pid"), and the corrected remaining risks. ADR-066 and ADR-017 get a dated note "Amended 2026-12-04 by ADR-071". Rejected: editing ADR-066 in place only (ADR-017 also moves, and the decision log should show the review's finding as its own row).

5. **Spec delta order.** "Unix owner check follows signal permission" and the current text of "Forwarder sends only to the recorded live server" exist only in `openspec/changes/fix-forwarder-server-pid/specs/hook-forwarder/spec.md` until that change is archived. OpenSpec 2.2.0 validates a RENAMED/MODIFIED delta of a requirement that is not yet in the main spec (`--strict` passes with an INFO line "Archive would refuse this delta … source not found") and refuses only at archive time. So this change uses RENAMED ("Unix owner check follows signal permission" → "Refuse a zombie or foreign server pid") plus MODIFIED, keeping every existing scenario name (OpenSpec refuses a MODIFIED block that drops scenarios), and must be archived after `fix-forwarder-server-pid`. Checked on a scratch copy of `openspec/`: archiving `fix-forwarder-server-pid` and then this change applies "~ 3 modified, → 1 renamed" to `hook-forwarder` and "+ 1 added" to `server-lifecycle`, and `openspec validate --specs --strict` passes 37/37. Rejected: ADDED with a new name while leaving "Unix owner check follows signal permission" in place (the main spec would then hold two contradicting requirements).

6. **Tests use real processes and named offsets.**
   - Kernel record (`proc_record_test.go`, `darwin || linux`): own pid found, running, ruid and euid = `os.Getuid()`; pid 1 found with uid 0 (skipped when the test runs as root; then the uid check is shown with a child started under another uid only if available, else recorded as skipped); a zombie child: `exec.Command(os.Args[0], "-test.run=^$")` (or `/usr/bin/true`), `Start`, wait until the record says zombie (poll up to 5 s), assert `ownProcessAlive` false while `kill(pid, 0)` is still `nil` (the case the old check accepted), then `Wait` and assert false again. A pid with no process gives not found.
   - darwin/amd64: the same test binary built with `GOARCH=amd64` and run under Rosetta on the arm64 machine (`arch -x86_64`), recorded; skipped in the report when Rosetta is absent. CI's macOS job runs the native arch.
   - Linux: run in a local container as root with `CAP_KILL` and as `nobody` (the method of `fix-forwarder-server-pid` 6.1), plus CI's Linux race run.
   - Forwarder: `TestHookRefusesZombieServerPID` (a live loopback listener answering `allow`, the record naming an own zombie, `PermissionRequest`: 0 requests, stdout and stderr empty, exit 0; one debug line with `SPECWAVE_DEBUG=1`); the existing other-user and forward tests stay; the root-only skip of `TestHookRefusesOtherUsersPID` is lifted on darwin and linux (root must also be refused there).
   - `serve`: a record naming an own zombie's pid and the port of a listener that answers `/healthz` with that pid; `serve --port 0 --detach --quiet` must not attach (new pid in `server.json`, the listener's port not reported), then `stop`. `status --json` with pid 1 and a listener answering `/healthz` with pid 1 reports `running: false` (non-root).
   - Panic: a test calls `withDeadline` with a function that panics and gets an error and no crash; and `forwardHook` with a target lookup that panics (through the existing test seam, or a package variable for the lookup if none exists) prints nothing and returns.
   - Mutations: zombie check off; uid check off (darwin and linux); `p_pid` cross-check off with a shifted offset; recover removed. Each must turn a named test red.

## Flows

### HLD

The parts the change touches: the Unix process check (new: kernel record on macOS and Linux) is now shared by the forwarder and by `serve`, `stop`, `status`, `doctor`; the hook route, pipeline, and HTTP hooks are unchanged (Decisions 1, 2).

```mermaid
flowchart LR
  CC[Claude Code] -->|command hook stdin| L[bin/specwave launcher]
  L --> F[specwave hook forwarder]
  F -->|read port and pid| SJ[(.specwave/run/server.json)]
  F -->|NEW: kernel record: state, ruid, euid| K[OS process record: sysctl kern.proc.pid or /proc/pid/status]
  SV[serve, stop, status, doctor] -->|read| SJ
  SV -->|NEW: same check on Unix| K
  SV -->|GET /healthz| API
  F -->|POST /v1/hooks/claude-code to 127.0.0.1:port| API[hook route]
  API --> AD[adapter] --> P[pipeline: enrich, redact, store, projector, hub]
  API -->|PermissionRequest| BR[approval broker]
  CC -.->|HTTP hooks to 127.0.0.1:4777, unchanged| API
```

### LLD

Decision flow of the Unix process check (Decision 1); every refusal means "not this user's running process".

```mermaid
flowchart TD
  S[recorded pid] --> R{1 to 2147483647?}
  R -->|no| N[not running]
  R -->|yes| OS{operating system}
  OS -->|macOS| D[__sysctl CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
  D --> DL{648 bytes and p_pid equals pid?}
  DL -->|no, 0 bytes, or error| N
  DL -->|yes| DS{p_stat SRUN, SSLEEP or SSTOP?}
  DS -->|no: SZOMB or SIDL| N
  DS -->|yes| U
  OS -->|Linux| LX[read /proc/pid/status]
  LX --> LP{read ok, Pid and Tgid equal pid?}
  LP -->|no| N
  LP -->|yes| LS{State Z or X?}
  LS -->|yes| N
  LS -->|no| U{real uid and effective uid both equal getuid?}
  OS -->|other Unix| KL{"kill(pid, 0) == nil?"}
  KL -->|no: ESRCH or EPERM| N
  KL -->|yes| Y[running process of this user]
  U -->|no| N
  U -->|yes| Y
```

Sequence of a crashed server with a squatter, before and after, for the forwarder and for `serve --detach` (Decisions 1, 2).

```mermaid
sequenceDiagram
  participant X as other user's process
  participant Z as X's unreaped child holding the old pid
  participant F as specwave hook
  participant S as specwave serve --detach
  participant K as kernel process record
  X->>Z: fork until a child gets the dead server's pid, child exits, never reaped
  X->>X: bind the old port, answer /healthz with the recorded pid
  F->>K: record for recorded pid
  Note over F,K: before: kill(pid, 0) returns 0 for any zombie on macOS, payload sent to X
  K-->>F: zombie, uid of X
  F-->>F: not running: nothing sent, stdout empty, exit 0
  S->>K: record for recorded pid
  Note over S,K: before: processAlive true and /healthz matches, serve attached to X
  K-->>S: zombie, uid of X
  S->>S: record stale: remove server.json and token, start own server, write new pid and port
```

User flow: an engineer on a shared Mac using `hooks.command.json` whose server crashed (Decisions 1, 2).

```mermaid
flowchart TD
  E[Engineer works in Claude Code with hooks.command.json] --> K[Specwave server crashes; server.json stays]
  K --> A[Another local user parks a zombie on the old pid and binds the old port]
  A --> T[Agent asks for a permission; PermissionRequest command hook runs specwave hook]
  T --> N[forwarder reads the kernel record: zombie or foreign uid, sends nothing]
  N --> P[Claude Code shows its own terminal prompt; engineer answers]
  P --> NS[Next session: SessionStart runs serve --detach, the record is stale, a fresh server starts]
  NS --> OK[hooks flow to the engineer's own server again]
```

System flow, in order, for one command hook and one `serve --detach` (Decisions 1 to 3).

```mermaid
flowchart LR
  A[hook event fires] --> B[launcher execs specwave hook] --> C[stdin read under deadline]
  C --> D[withDeadline goroutine with NEW recover: private dirs, server.json, port, pid range, NEW kernel record check]
  D -->|refused, error, or recovered panic| Z[exit 0, empty stdout]
  D -->|ok| E[forward.Post to 127.0.0.1:port] --> G[hook route: guard, adapter, queue, store, hub; broker holds PermissionRequest]
  G --> H[forward.Classify and contract check] --> J[stdout or nothing, exit 0]
  S1[SessionStart: serve --detach] --> S2[runningServer: read server.json]
  S2 --> S3{NEW: kernel record says this user's running process?}
  S3 -->|no| S4[remove record and token, start a new server, write server.json]
  S3 -->|yes| S5{GET /healthz answers with the recorded pid?}
  S5 -->|yes| S6[attach, exit 0]
  S5 -->|no| S4
```

Data stores the change reads or writes: the forwarder and the CLI commands now read the kernel's process record; `serve` still writes `server.json`. `events.jsonl`, `meta.json`, `config.yaml`, the projection, and the browser store are reached only through the server, as before.

```mermaid
flowchart LR
  SV[specwave serve] -->|writes pid, port, token_hash at start; removes on clean stop or when stale| SJ[(server.json)]
  SV -->|reads record of the recorded pid| PR[(kernel process record: kinfo_proc or /proc/pid/status)]
  F[specwave hook] -->|reads port and pid| SJ
  F -->|NEW: reads state and uids| PR
  F -->|reads approval.hold_seconds, held events only| CY[(config.yaml)]
  F -->|POST when the check passes| SV
  SV -->|append| EV[(events.jsonl)]
  SV -->|cache| MJ[(meta.json)]
  SV -->|fold| PJ[(in-memory projection)]
  PJ -->|SSE| BS[(browser store)]
```

Rendering: all six diagrams rendered without error on 2026-12-04 with `@mermaid-js/mermaid-cli` 11.15.0 and 10.9.1 (`mmdc` from the local npx cache; exit 0, empty stderr, no syntax-error diagram in any SVG); recorded in tasks.md 1.1.

## Risks / Trade-offs

- [Hard-coded `kinfo_proc` offsets] Apple could change `struct kinfo_proc`. → It has been stable across macOS releases and is the layout `golang.org/x/sys` generates; the length check (648) and the `p_pid` cross-check make any drift fail closed (nothing forwarded, `serve` starts fresh), and the own-pid test fails at once on a new macOS in CI.
- [Raw system-call ABI] (Corrected 2026-12-04, archive docs sweep: this bullet first said `syscall()` through libSystem; in Go 1.27.4 `Syscall6` on darwin is a raw trap, so the risk is Apple's unsupported raw system-call ABI, not libc deprecation.) Apple does not support calling the kernel by trap number. → It still works on macOS 26.3 (checked); if the raw ABI ever changes, the call errors or the 648-byte length or `p_pid` check fails, so nothing counts as running (the check fails closed), and the own-pid test catches it. The fallback then is `golang.org/x/sys` (a user decision), recorded in ADR-071.
- [Remaining risk (1), same-user pid reuse] Not closed: a same-user running process with the recorded pid plus a squatter answering `/healthz` keeps both the forwarder and `serve --detach` pointed at the squatter until either lets go. → Corrected in ARCHITECTURE §11 and ADR-066/071; closing it needs a server proof (user decision).
- [Remaining risk (2), HTTP hooks on 4777] Unchanged; out of scope.
- [Other Unix] A zombie passes `kill(pid, 0)` and a root forwarder passes another user's process. → Not release targets; documented in §11 risk (3), now limited to them.
- [Windows elevation] Unchanged (ADR-066): the forwarder refuses an elevated server from a non-elevated session; `serve`/`stop`/`doctor` keep the looser check.
- [Behaviour change for `serve`/`stop`/`status`/`doctor` on Unix] A record naming another user's live process used to be checked through `/healthz`; now it is stale at once. → The server that wrote a record this user owns ran as this user, so no legitimate case changes; `sudo specwave serve` writes a root-owned record that a non-root user's commands already refuse (SEC-05).
- [Linux `hidepid`] With `/proc` mounted `hidepid=2`, another user's pid has no record. → Refused, which is the wanted answer.
- [Check-then-use race] Unchanged from ADR-066 (microseconds; accepted).

## Migration Plan

No data or config migration; `server.json` keeps its fields. Rollback is reverting the commit; nothing persists. Archive order: after `fix-forwarder-server-pid` (Decision 5).
