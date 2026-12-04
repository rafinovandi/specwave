# Proposal

## Why

`fix-forwarder-server-pid` (#65, ADR-066) made `specwave hook` send a payload only while the `pid` in `.specwave/run/server.json` is a running process of the same user, checked on Unix with `kill(pid, 0) == nil`. Its archive security review found that this check is not what the docs say it is:

- **Block.** On macOS, `kill(pid, 0)` returns success for a zombie (a process that has exited and that its parent has not reaped) of any user. XNU's `kill()` calls `pzfind()` when `proc_find()` fails and returns 0 for a zombie before `cansignal()`, the permission check, is reached. So on a multi-user Mac that uses `hooks/hooks.command.json`, after a server crash another local user can fork until a child takes the dead server's pid, leave that child unreaped, bind the port, and receive and answer forwarded hooks, including a `PermissionRequest` (SEC-07). On every Unix the server's own unreaped zombie also passes, so "an exited process is refused" is not true either.
- **Fix.** ARCHITECTURE §11, remaining risk (1), says the same-user pid-reuse window lasts "until the next `SessionStart` runs `serve --detach` and replaces the record". It does not: `serve` keeps any record whose pid passes `processAlive` and whose public `/healthz` answers with that pid (`serverfile.go` `liveServer`, through `serve.go` `runningServer`), so a squatter that answers `{"ok":true,"pid":<recorded pid>}` makes `serve --detach` attach to it, and the record is never replaced.
- **Nit.** `withDeadline` (`cmd/specwave/hook.go`) runs `hookTarget`, the pid lookup included, in a goroutine with no `recover`. A panic there ends the forwarder with exit 2 and a stack trace, out of reach of the `recover` in `runHook`, which breaks fail-open (FR-06, NFR-05).

## What Changes

- On macOS and Linux the forwarder reads the recorded process's own kernel record instead of relying on `kill(pid, 0)`: macOS through the `kern.proc.pid.<pid>` sysctl (`kinfo_proc`), Linux through `/proc/<pid>/status`. A zombie is refused, and so is any process whose real or effective user id is not the forwarder's real user id, whatever the forwarder may signal. This closes the cross-user zombie path on macOS, the own-zombie case on both, and ADR-066 remaining risk (3) (a root or `CAP_KILL` forwarder) on both. Standard library `syscall` only; no new module.
- Other Unix systems (not release targets: GoReleaser builds darwin, linux, and windows) keep `kill(pid, 0)` with `EPERM` refused; their zombie and root gaps are documented. Windows is unchanged (`GetExitCodeProcess` already reports an exited process).
- `serve`, `stop`, `status`, and `doctor` use the same check on Unix: a zombie, or a process of another user, holding the recorded pid is not this project's server, so the record is stale even when `/healthz` on the port answers with that pid. `serve --detach` then replaces it instead of attaching to a squatter. Windows keeps the looser `processAlive` for these commands (an elevated server must still be found from a non-elevated shell).
- `withDeadline` recovers a panic inside its goroutine and returns it as an error, so the forwarder ends on the ordinary "nothing forwarded" path with exit 0.
- Tests: the kernel-record offsets checked against live processes (own pid running with this uid, pid 1 owned by root) on darwin/arm64 and darwin/amd64 (Rosetta), and against a zombie child of the test (started with `os/exec`, exited, not waited for, refused, then waited for); the forwarder refusing a zombie pid with a live listener that must count zero; `serve --detach` not attaching to a listener that answers `/healthz` with a zombie's pid; a panicking target function.
- Docs: TRD §7.1 `specwave hook` row; ARCHITECTURE §10 forwarder note, §11 tampered-record row and the port-squatter row (remaining risks corrected), §15 stale-record row, §16 new ADR-071 plus dated notes on ADR-066 and ADR-017; the hook-contract skill; a dated correction note in `fix-forwarder-server-pid`'s design Risks and Decision 4.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `hook-forwarder`: "Forwarder sends only to the recorded live server" names the zombie case and refuses another user's process for every forwarder on macOS and Linux; "Unix owner check follows signal permission" (added by `fix-forwarder-server-pid`) is renamed "Refuse a zombie or foreign server pid" and rewritten for the kernel-record check, with the other-Unix fallback.
- `server-lifecycle`: adds "Stale record when the recorded pid is not this user's running process" (macOS and Linux: a zombie or another user's process holding the recorded pid makes the record stale for `serve`, `stop`, `status`, and `doctor`, whatever `/healthz` answers).

## Impact

- **Roadmap:** not a v0.1 row. Adds row 48 at the end of the "Post-v0.1 fixes" table in `openspec/ROADMAP.md`; no other row touched.
- **Owner:** `specwave-harness-adapter` (owns `cmd/specwave/hook.go`, the forwarder tests). Helper: `specwave-go-backend` for `cmd/specwave/proc_*.go`, `serverfile.go`, `diag.go`, `stop.go` and their tests. Documentation: `specwave-docs-keeper`.
- **Depends on:** `fix-forwarder-server-pid` (row 43; merged as #65, **not archived**: its archive waits for this review). This change's delta renames and modifies requirements that exist in `openspec/specs/hook-forwarder/spec.md` only after that archive, so it must be archived after `fix-forwarder-server-pid` (design, "Spec delta order"). Also `add-hook-forwarder` (archived 2026-12-03), `add-cli-diagnostics` (archived 2026-12-03), `bootstrap-go-skeleton` (archived 2026-11-28).
- **Covers:** SEC-07 (no decision reaches the agent except a human dashboard decision), SEC-04 and SEC-01 (the forwarder talks only to this project's loopback server), SEC-05 (nothing in the runtime tree trusted beyond what can be checked), FR-06 and NFR-05 (fail open: refusing and a recovered panic are silent and exit 0), FR-04 (one server per project: `serve` attaches only to this user's running server).
- **SEC:** yes. Touches the hook forwarder, which carries `PermissionRequest` decisions under `hooks.command.json`, and the stale-record rule of `serve`. `specwave-security-reviewer` gates stage 5 and archive.
- **Affected paths (ARCHITECTURE §4, `cmd/specwave/`):** `hook.go` (`withDeadline` recover), `proc_unix.go` (shared Unix part), new `proc_darwin.go` (sysctl record), new `proc_linux.go` (`/proc` record), new `proc_unix_other.go` (`unix && !darwin && !linux`, `kill` fallback), `proc_windows.go` (unchanged behaviour; a name for the serve-side check), `serverfile.go`, `diag.go`, `stop.go`; tests `proc_unix_test.go`, a new `proc_record_test.go` (`darwin || linux`), `hook_test.go`, `hook_unix_test.go`, `serve_test.go` or `diag_test.go`.
- **No new** endpoint, config key, event kind, CLI command, hook response, or dependency (standard library `syscall`, `os`, `unsafe` only; `go.mod` unchanged). No change to `internal/`, `hooks/`, `bin/`, `npm/`, or `web/`.
- **Docs:**
  - `docs/TRD.md` §7.1 `specwave hook` row (kernel record on macOS and Linux, zombie refused, root caveat limited to other Unix). No TRD risk added.
  - `docs/ARCHITECTURE.md` §10 forwarder note; §11 tampered-record row and the port-squatter row: remaining risk (1) corrected (the record is replaced only once the recorded pid is no longer this user's running process, or `/healthz` stops answering with it; a same-user process holding the pid plus a squatter answering `/healthz` keeps `serve --detach` attached), risk (3) closed on macOS and Linux and kept for other Unix; §15 stale-record row; §16 ADR-071 (new) and dated amendment notes on ADR-066 and ADR-017.
  - `.claude/skills/specwave-hook-contract/SKILL.md` forwarder bullet under "Wiring and timeouts".
  - `openspec/changes/fix-forwarder-server-pid/design.md` (or its archived copy): dated correction note on Risks bullet 1 and Decision 4 (the "next `SessionStart` replaces the record" claim).
  - `docs/RESEARCH.md`, `docs/LOGO.md`, `README.md`, `CLAUDE.md`, `docs/CONFIG.md`, `hooks/README.md`, `.claude/skills/specwave-invariants/SKILL.md`: no change expected (none states the pid rule); the docs-keeper sweep verifies. No hook payload field or response is read or changed, so no hooks-reference check or fixture applies.
- **Contradictions:** amends accepted ADR-066 (the Unix owner check is no longer the kernel's signal permission on macOS and Linux) and ADR-017 (the "live pid" `serve` attaches to must be this user's running, non-zombie process on Unix). Both are tightened within the brief that ordered this change (security review findings), with no endpoint, config key, event kind, CLI command, or dependency added, so no user decision is needed; recorded as ADR-071 with dated notes on both.

## Out of scope

- A proof the server gives the forwarder (a challenge answered under the per-start token). It would close remaining risk (1), same-user pid reuse, but changes the hook route's wire contract; it needs a user decision and its own change (as in ADR-066).
- The HTTP hooks of `hooks/hooks.json` (remaining risk (2)): Claude Code posts to port 4777 itself, with no Specwave check; a plugin wiring change needs a user decision.
- A kernel-record check on other Unix systems (FreeBSD `kern.proc.pid` has another `kinfo_proc` layout; OpenBSD and NetBSD differ again). They are not release targets; documented instead.
- Windows behaviour of `serve`, `stop`, `status`, `doctor`, and the forwarder (unchanged).
