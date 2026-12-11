# Proposal

## Why

On 2026-12-11 a plugin upgrade to 0.2.0 (published; `~/.cache/specwave/0.2.0/specwave` present) kept showing the 0.1.0 dashboard. A 0.1.0 server (`~/.cache/specwave/0.1.0/specwave serve --host 127.0.0.1 --port 4777`, pid 74872, started a day earlier) was still running. The 0.2.0 hooks run `serve --detach --quiet`; `serve` finds the live recorded server (`runningServer` returns `recordLive`) and only attaches (`attach`, "is already running for this project"). `/healthz` answered `"version":"0.1.0"`. So every upgrade silently keeps the old server, and its old embedded UI, until the user runs `specwave stop` by hand, and nothing in `status`, `doctor`, or the hooks says so.

The version is already known on both sides: the running server writes `version` into `server.json` and answers it on `/healthz`, and the new binary knows its own `main.version`. The only missing piece is the decision to act on it.

## What Changes

- When `serve` (foreground, `--detach`, and the hook-started `serve --detach --quiet`) finds this project's recorded live server whose version is older (SemVer order, a prerelease below its release) than the binary's own, it stops that server through the same verified path as `specwave stop` (pid and ownership checks of ADR-071, SIGTERM, bounded wait, kill only after the wait), then starts its own server. The check and the replacement run under the existing start lock, so overlapping starts replace once.
- A running server of the same or a newer version is attached to as today: a hook of an older plugin never downgrades a newer server. A version that is `dev` or does not parse, on either side, attaches and replaces nothing.
- Fail open: a stop that fails leaves the old server in place and `serve` attaches to it; the hook path prints nothing on stdout, exits 0 whenever attach would, and never blocks the agent. An interactive (non-`--quiet`) `serve` prints one stderr line naming both versions when it could not replace.
- Shutdown semantics are unchanged: held `PermissionRequest` hooks answer empty (the terminal prompt appears), the event log is the truth and the new server recovers the latest session from the store.
- An open dashboard tab loses its stream when the old server stops and gets `401` from the new one (new token). The existing indicator already says "The server did not accept this session. Open the dashboard link from your terminal again." (`conn.hint.unauthorized`), so no UI change. A hook-started replacement prints no link (it is quiet); `specwave serve --open` prints a fresh one.
- `specwave status` and `specwave doctor` report a running server older than the binary, naming both versions and the fix. Both stay read-only and start nothing.
- When the port is held by a Specwave server that is not this project's record, `serve` keeps its conflict message and now also names that server's version (it is already printed: `version %s`); replacing another project's server stays out of scope.
- No new config key, flag, command, endpoint, event kind, or hook change: the behavior is always on. `hooks/hooks.json` is unchanged.

## Capabilities

### New Capabilities
- None.

### Modified Capabilities
- `server-lifecycle`: MODIFIED "Idempotent start" (a same or newer running server is attached to; an older one is replaced), "Port conflict message" (a Specwave server that is not this project's is reported with its version and never replaced); ADDED "Replace an older server on start", "Never downgrade or guess", "One replacement for overlapping starts", "A failed replacement keeps a working server".
- `cli-diagnostics`: ADDED "Status reports a server older than the binary", "Doctor reports a server older than the binary".

## Impact

- **Roadmap:** not part of the v0.1 waves. This proposal adds row 62 at the end of the "Post-v0.1 fixes" table of `openspec/ROADMAP.md` (capabilities `server-lifecycle` and `cli-diagnostics` with every ADDED and MODIFIED requirement, owner `specwave-go-backend`, **SEC**, depends on nothing open; sibling rows 60 `add-docs-site` in flight on another branch, no shared files).
- **Owner sub-agent:** `specwave-go-backend` (stage 1: `cmd/specwave/`, `internal/doctor/`). `specwave-harness-adapter` is not needed: `hooks/hooks.json`, `hooks.command.json`, the launchers, and the forwarder do not change. Stage 4 (CLI seam) `specwave-qa-engineer`. Documentation group `specwave-docs-keeper`. Stage 5 (high): `specwave-qa-engineer` and `specwave-security-reviewer`.
- **Risk:** high. The change makes `serve`, which hooks run unattended, signal and stop a running process, so it sits on the ADR-071 pid and ownership checks, the start lock (concurrency), and the server record and token file (SEC-02, SEC-05). It is marked **SEC** in ROADMAP.md, and the RISK LEVEL rule makes a SEC row high. No hook endpoint, hook response, approval, steering, redaction, export, projector, schema, store, launcher, or signing code changes.
- **Depends on:** nothing open. It builds on `bootstrap-go-skeleton` (row 01, archived 2026-11-28, which holds the `serve`, `stop`, and `server.json` capability) and the start lock of `start-server-on-first-prompt` (row 54, archived 2026-12-10, #87), the ownership rules of `fix-forwarder-zombie-pid` (ADR-071), `fix-security-nits` (row 53, record kept or stale rules), and `add-cli-diagnostics` (row 32, archived).
- **Covers:** FR-04 (idempotent start, amended: an older server is replaced), FR-05 (status and doctor reasons), FR-06 and NFR-05 (fail open), SEC-02 (a new token per server start, so a replaced server's token stops working), SEC-05 (runtime files), FR-83 (existing connection indicator, relied on, unchanged).
- **Affected paths (ARCHITECTURE §4):** `cmd/specwave/serve.go` (the decision after `runningServer`; `reportConflict` already prints the foreign version), `cmd/specwave/stop.go` (the stop sequence moves into one function that `runStop` and `serve` share), a new `cmd/specwave/semver.go` (parse and compare, with tests), `cmd/specwave/serverfile.go` (the live version from `/healthz`), `cmd/specwave/diag.go` and `status.go` (the outdated report), `internal/doctor/` (a server health detail and fix text) and their tests, `cmd/specwave/integration_test.go` (built-binary replacement test).
- **SEC:** yes (see Risk). It does not touch SEC-07 or SEC-12 paths: no hook response is produced, and a replacement answers pending `PermissionRequest` hooks empty, as every shutdown does (ADR-049).
- **Docs:**
  - `docs/TRD.md` §3 FR-04 acceptance (an older running server is replaced, never a newer one), §7.1 rows `specwave serve`, `specwave stop`, `specwave status`, `specwave doctor`.
  - `docs/ARCHITECTURE.md` §9 start lock paragraph and §10 (the hook-started `serve` upgrades the server), §15 row "Stale server.json" neighbours, §16 a new ADR (next free number at apply time, 083 expected) that amends ADR-017 ("attach") and ADR-075 (start on first prompt).
  - `README.md` features or upgrade note if it says "run `specwave stop` after an upgrade" (docs-keeper greps); `docs/CONFIG.md`: none (no key).
  - `.claude/skills/specwave-invariants/SKILL.md` lifecycle line, if it states "serve attaches to a live server".
  - No change needed in `CLAUDE.md` beyond the "Current state" lifecycle sentence if the docs-keeper judges it, `docs/RESEARCH.md`, `docs/LOGO.md`, or `skills/specwave/SKILL.md`; the docs-keeper sweep checks this claim.
- **ADR and user decision:** this amends ADR-017 (one server per project; `serve` attaches to a live server) and the FR-04 acceptance, and `serve` now signals a process: that needs a user decision before apply. The defaults are recorded in design.md D1 to D9 as open decisions; the user answers or changes them and the answer is recorded here and in the new ADR's status column. It adds no endpoint, config key, event kind, CLI command, or flag.
- **Out of scope:**
  - Replacing another project's server on the same port (that is `reportConflict`; stopping a process this project did not start is not offered).
  - A key or flag to disable the replacement (D8 records the alternative).
  - Dashboard changes (the existing indicator and `conn.hint.unauthorized` are enough, D5).
  - Launcher, plugin, or npm packaging changes, and the `bin/checksums.txt` pins.
  - Downgrade handling when a newer server is running (always attach).
