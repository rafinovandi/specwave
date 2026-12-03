# Proposal

## Why

`specwave hook` reads only `port` from `.specwave/run/server.json` and POSTs the payload to whatever listens on that loopback port. If the server has crashed and left its record behind, another local process can bind the port and answer, and through `hooks/hooks.command.json` that includes a `PermissionRequest`, which the forwarder passes on when the reply is a contract-shaped `allow`. A decision would then reach the agent without the token-gated dashboard action SEC-07 requires. `serve`, `stop`, `status`, and `doctor` already treat a record whose pid is not alive as stale (`serverfile.go` `liveServer`, `diag.go` `inspectServer`); the forwarder is the one reader that does not. Found by the archive security review of the v0.1 batch.

## What Changes

- The forwarder decodes `pid` as well as `port` from `server.json`, inside the same deadline and through the same private-file reader as today.
- It sends nothing, prints nothing on stdout, and exits 0 (stderr only with `SPECWAVE_DEBUG=1`) when the recorded pid is missing, `0` or negative, above 2147483647 (outside every OS pid range), not a running process, or a running process of another user. A record naming a live process of this user is forwarded as before.
- The ownership part is stricter than the rule `serve` and `doctor` use (`processAlive` also accepts a pid of another user on Unix, then checks `/healthz`). The forwarder cannot afford a `/healthz` round trip on every hook, and a `/healthz` answer proves nothing to it, so it requires the process to belong to the user running it: another local user cannot make a process of this user hold the old pid. On Unix the owner check is the kernel's signal permission, so a forwarder running as root or with `CAP_KILL` checks only that the pid is running (remaining risk in ARCHITECTURE §11). Recorded as ADR-066.
- Tests: a `server.json` naming a dead pid, a pid of another user (Unix, skipped as root), and pid `0` or absent, each with a live loopback listener that must receive nothing; existing forwarder tests that record pid `1` move to the test process's own pid.
- Docs: TRD §7.1 `specwave hook` row, ARCHITECTURE §10 forwarder note, §11 threat rows, §15 stale-record row, §16 ADR-066, and the hook-contract skill.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `hook-forwarder`: adds the requirement that the forwarder sends a payload only to the server process recorded in `server.json`, judged by its pid being a live process of the same user.

## Impact

- **Roadmap:** not a v0.1 row. This proposal adds a "Post-v0.1 fixes" section to `openspec/ROADMAP.md` with this change's row.
- **Owner:** `specwave-harness-adapter` (owns `cmd/specwave/hook.go` per ROADMAP Sub-agents). Helper: `specwave-go-backend` for `cmd/specwave/proc_unix.go` and `proc_windows.go` (the new same-user process check sits beside `processAlive`).
- **Depends on:** `add-hook-forwarder` (archived 2026-12-03, capability `hook-forwarder`); `add-cli-diagnostics` (archived 2026-12-03, same stale-record rule in `diag.go`); `bootstrap-go-skeleton` (archived 2026-11-28, `processAlive`, `server.json` with `pid`).
- **Covers:** SEC-07 (no decision reaches the agent except a human dashboard decision), SEC-04 and SEC-01 (the forwarder only talks to this project's loopback server), SEC-05 (nothing in the runtime tree is trusted beyond what can be checked), FR-06 and NFR-05 (fail open: refusing is silent and exits 0).
- **SEC:** yes. Touches the hook forwarder, which carries `PermissionRequest` decisions under `hooks.command.json`. `specwave-security-reviewer` gates stage 5 and archive.
- **Affected paths (ARCHITECTURE §4):** `cmd/specwave/hook.go`, `cmd/specwave/proc_unix.go`, `cmd/specwave/proc_windows.go`, `cmd/specwave/hook_test.go`, `cmd/specwave/hook_unix_test.go`, `cmd/specwave/hook_stage3_test.go` (record pid only).
- **No new** endpoint, config key, event kind, CLI command, hook response, or dependency. No change to `internal/forward`, the hook route, the adapter, the plugin files, or the launchers.
- **Docs:**
  - `docs/TRD.md` §7.1 (`specwave hook` row): add the live-pid rule. No TRD risk added.
  - `docs/ARCHITECTURE.md` §10 (`specwave hook` forwarder note: reads `port` and `pid`), §11 (threat row "A tampered or stale `.specwave/run/server.json` …" gains the pid rule; new remaining-risk wording for a port squatter, including the HTTP-hook path, which this change cannot reach), §15 (stale-record row names the forwarder), §16 (ADR-066).
  - `.claude/skills/specwave-hook-contract/SKILL.md` "Wiring and timeouts" forwarder bullet; `.claude/skills/specwave-invariants/SKILL.md` forwarder bullet only if the docs-keeper sweep finds it should name the rule.
  - `docs/RESEARCH.md`, `docs/LOGO.md`, `README.md` (the custom-port section describes the forwarder in one sentence that stays true), `CLAUDE.md`, `docs/CONFIG.md`: no change expected; the docs-keeper sweep verifies.
- **Contradictions:** none with an accepted ADR or settled constraint. ADR-017 (one server per project, stale record) and fail-open are applied, not changed. The stricter same-user rule is a decision inside the brief (an identity check with no new endpoint, config key, or event kind) and is recorded as ADR-066.

## Out of scope

- A proof the server gives the forwarder (for example a per-request challenge answered with the per-start token in a response header). It would close the remaining same-user pid-reuse window but changes the hook route's wire contract and makes the forwarder read `run/token`; it needs a user decision and its own change.
- The HTTP hooks in `hooks/hooks.json`: Claude Code posts them to fixed port 4777 itself, so no Specwave check runs before a squatter on 4777 could answer a `PermissionRequest`. Changing that (for example routing `PermissionRequest` through the forwarder) changes plugin wiring and needs a user decision; this change documents it as remaining risk only.
- `serve`, `stop`, `status`, and `doctor` stale-record handling (unchanged, owned by `bootstrap-go-skeleton` and `add-cli-diagnostics`).
