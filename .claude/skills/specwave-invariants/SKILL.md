---
name: specwave-invariants
description: Settled Specwave design constraints (fail open, event log is truth, attach never own, CLI-only OpenSpec, harness isolation, one static binary, local and private, pinned launcher checksums). Load before writing or reviewing any Specwave code, spec, or task so no change quietly contradicts an accepted ADR.
---

# Specwave invariants

These come from `docs/ARCHITECTURE.md` §1 and §16 and `docs/TRD.md` §6 and §10. A change that
needs to break one stops and asks the user for an explicit decision. Never work around one.

## Behaviour

1. **Fail open (NFR-05, ADR-006).** No Specwave failure may block or alter an agent session.
   - `POST /v1/hooks/{harness}` always answers 2xx for a well-formed HTTP request that passes the Host/Origin guard (a foreign Host or Origin gets 403; real hook traffic never has one).
   - Body is empty or a JSON object. Never a non-JSON non-empty body.
   - Malformed payload gets `{}` plus a `note` event.
   - Full ingest queue drops and counts; never slows the handler.
   - While no server listens, Claude Code may show its own non-blocking `hook failed` notice per HTTP hook; the agent is never blocked or altered (FR-06, ADR-075).
   - Observational hooks answer in < 20 ms p99 (NFR-01).
   - `specwave hook` (the command-hook forwarder, ADR-028) always exits 0, prints only an empty body or
     one JSON object (never `continue: false`, `updatedInput`, `updatedPermissions`), dials
     `127.0.0.1` only, and writes stderr only with `SPECWAVE_DEBUG=1`.
   - The plugin launchers (`bin/specwave`, `bin/specwave.ps1`, ADR-029) print nothing on stdout, exit 0
     with one stderr line whenever they cannot provide a verified binary, and for `hook` never download
     and stay silent unless `SPECWAVE_DEBUG=1`. Every hook command ends in `|| true`. Never register
     `WorktreeCreate` (ADR-030): a failed hook on it breaks worktree creation.
2. **Never decide for the user (SEC-07).** The approval broker never emits `allow`/`deny` by itself.
   Timeout, shutdown, last viewer leaving, internal error all give an empty body. Structural (ADR-049):
   the hook handler never asks a responder about a `PermissionRequest`; only `Broker.Hold` answers it,
   after a token-gated `Decide`.
3. **Attach, never own (ADR-011, ADR-012, ADR-013).** No PTY, no launching the agent. Only channels back:
   `additionalContext` (note), `decision: "block"` on `SubagentStop` at most once per agent (note),
   `permissionDecision: "deny"` on `PreToolUse` (soft pause). Never `updatedInput`, never `allow`
   from the steering path, never `continue: false`.
4. **The event log is the truth (ADR-003, ADR-034).** State = pure fold `project.Apply(state, event)`
   over the append-only JSONL log. Live view, replay, export share one code path. TS reducer mirrors
   Go projector; `testdata/sessions` golden files run against both, and its `README.md` rule table
   is what the port follows.
5. **OpenSpec through its CLI only (ADR-009).** `openspec … --json` only (plus `openspec --version`, read once per session as metadata for a notice, ADR-047). No markdown parsing. CLI output
   wins over inference. Skill names discovered at session start. Never refuse to start on an
   OpenSpec version (FR-26).
6. **Steering is gated.** `interaction.steer` defaults to `false`. The M0 spike (2026-11-28, Claude Code
   2.1.332) confirmed direct delivery to the target sub-agent (R7, ARCH §7.5); the default stays `false`
   until the user decides otherwise. Delivery is hard-wired direct, no `steer.delivery` key (ADR-050).
   Notes come only from the token-gated API, verbatim, in the fixed envelope (SEC-11).

## Server lifecycle

- One server per project (ADR-017). `serve` attaches to a live recorded server of the same or a newer
  version, and replaces a strictly older one (SemVer; `/healthz` version) by the verified `stop` path
  (`stopRecorded`, ADR-071 checks, SIGTERM, bounded wait, kill after it) under the start lock, then starts
  itself on the old port unless a port is set (ADR-083). `dev`, an unparseable version, or a `git describe`
  local build (`v0.2.0-1-g8a7bed4`, `v0.2.0-dirty`) on either side attaches; a failed stop attaches and
  exits as attach does, silent with `--quiet` (fail open); never signal a pid the record does not name.
  `status` and `doctor` only report an older server, and print a `/healthz` version only when it is
  plain (else `unknown`).

## Structure

- **Harness isolation.** Harness field names (`tool_use_id`, `hook_event_name`, `agent_transcript_path`, …)
  appear only under `internal/adapter/`. Dependency rule: `adapter → event`; `enrich`, `project`,
  `store`, `redact`, `hub` import `event` only; `api` composes. Both halves are enforced by `internal/archtest`, run by
  `make test`: only `internal/api` may import `internal/adapter/...`, and each tree in
  `archtest.EventOnly` (`internal/store`, `internal/project`, `internal/enrich`, `internal/redact`, `internal/hub`) may
  import, from this module, only `internal/event` and its own subtree (test imports count).
  `internal/archtest` also fails when a non-test Go file outside `internal/adapter/` names a Claude
  Code hook field (`archtest.ClaudeCodeFields`) in a string literal or struct tag; downstream code
  uses the neutral payload keys of ARCH §5 (`call_id`, `child_type`, `prompt_hash`, …). The adapter
  interface and permission types live in `internal/adapter` and import `event` only (ADR-031).
  `internal/store` keeps its own copy of the no-follow file helpers for that reason.
- **One static binary (ADR-002).** Pure Go, standard library `net/http`, `CGO_ENABLED=0`, no native deps.
  JSONL not SQLite. SSE not WebSocket. UI embedded with `go:embed`. Binary < 25 MB.
- **Name is one constant (R6).** Binary, package, and paths derive from `Name` (and `DirName`) in
  `internal/brand`; never write the literal `"specwave"` elsewhere in Go code. The other copies must
  match it: the Makefile's `NAME ?= specwave`, `NAME` in `web/src/brand.ts`, and the plugin files
  (`name=` in `bin/specwave` and `scripts/pin-checksums.sh`, `$Name` in `bin/specwave.ps1`, the
  launcher and `skills/specwave/` names, `name` in `plugin.json` and `marketplace.json`, the launcher
  path in `hooks/hooks.json`). `TestLauncherConstants` and the plugin manifest and hooks tests check
  the plugin copies; rename everything together.

## Security

- Bind `127.0.0.1` only; `serve --host <ip>` with a non-loopback IP needs `--unsafe-bind` and prints a
  warning (SEC-01). CLI probes (`serve`, `stop`, `status`, `doctor`) dial the `host` in `server.json` only
  when it is loopback, `localhost`, empty, the wildcard, or a non-link-local address of this machine,
  never resolve a name, and treat any other host as an unusable record (ADR-073). Every CLI connection
  to a recorded host, the `status` session read (which sends the token) included, is checked again at
  connect time (`refuseOffMachine`). A failed interface listing keeps a record naming an IP literal that
  is not loopback, link-local, multicast, or the wildcard, with a port and a live pid of this user: `serve`
  and `stop` neither dial nor remove it, print one stderr line, exit 1; `status` and `doctor` report it
  as "could not be checked" with a fix that removes nothing.
- 256-bit token per start (32 bytes `crypto/rand`, base64url), delivered only in the URL fragment of
  the `serve --open` link; never logged, never printed without `--open`. Kept in server memory and
  `.specwave/run/token` (`0600`, removed on stop only when it matches); `server.json` holds only
  `token_hash` (ADR-023). The browser keeps it in memory only (SEC-02).
- Token required (`Authorization: Bearer`) on mutating routes, `/v1/stream`, and the session-data
  reads `/v1/state`, `/v1/sessions`, `/v1/export`; only `/v1/stream` also takes `?token=`. `/healthz`,
  hooks, and the UI are public. Missing or wrong token gives `401`, the handler never runs (SEC-02, FR-64).
- Guard order on every route: Host → Origin → token. `Host` only `127.0.0.1:<port>` or
  `localhost:<port>`; `Origin`, when present, must match (`null` rejected); `403 {"error":"forbidden"}`.
  No CORS headers. Request log redacts credentials as `[redacted]` (SEC-03, ARCH §8).
- Hook endpoint: loopback only, 1 MiB limit (SEC-04). Files `0600`, dirs `0700` (SEC-05).
- Redact exports by default. Mask secrets in the pipeline goroutine before append and publish
  (`internal/redact`, ADR-038): every payload and `Extra` string, keys too, fixed `[redacted]`, span
  count in payload `redacted`, never the rule or length; on failure fail closed to `K_hash`/`K_len`
  with `redaction_failed: true`, never panic or block (SEC-06). Strict CSP (SEC-08), plus
  `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer`, on every `internal/web` response.
- Agent text rendered as text nodes only (SEC-09). No telemetry (SEC-10).
- Supply chain (NFR-12, ADR-029): a launcher runs a downloaded or cached binary only when its SHA-256
  equals the value pinned in `bin/checksums.txt`; a mismatch is deleted, never run. Checksums are
  pinned in the plugin, never fetched with the binary. Downloads are HTTPS only unless
  `SPECWAVE_RELEASE_BASE_URL` is set. A `specwave` on `PATH` is trusted by its version string (user
  decision 2026-11-28). The npm launcher (ADR-046) follows the same rule with `npm/checksums.json`
  (equal to `bin/checksums.txt`), shares the plugin's cache folder, and exits 1 instead of failing
  open on a mismatch. The cached binary is owner-only `0700` in all launchers; a copy another user owns or
  that group or others can write is deleted and never run (npm exits 1, ADR-069), a looser unwritable
  one is set to `0700` after its hash matches. `SPECWAVE_DEBUG`, `SPECWAVE_RELEASE_BASE_URL`, `SPECWAVE_LAUNCHER_PROBE` are
  reserved, not config keys.

## Licensing

Dependencies MIT, BSD, Apache-2.0, or ISC only, transitive ones included. No GPL/AGPL; never copy
from `spec-workflow-mcp`. One exception (user decision 2026-11-28, ADR-021, TRD §14): MPL-2.0 for
test-only tools that are never distributed (`axe-core`, `@axe-core/playwright` in `web/e2e`). Not for
runtime or build-time deps, nor anything in `web/dist` or the binary (so no Vite 8: `lightningcss`).
Second exception (user decision 2026-11-30, ADR-040): a GPL tool may run in CI only when preinstalled
on the runner image (today ShellCheck on `ubuntu-latest`); never vendored, downloaded, linked, or
distributed. AGPL not covered.
Third exception (user decision 2026-11-30, ADR-021): non-permissive licences such as MPL-2.0 are allowed
for release and CI tools never distributed whose code never enters the binary, `web/dist`, or a release
asset (today Syft, which writes the SBOMs; outputs such as SBOM files are data).
`make lint` enforces it for Go modules (`scripts/licensecheck`; reviewed `module@version` exceptions in
`scripts/licensecheck/allowlist.txt`, which can never waive a forbidden licence).
Never combine the Specwave and OpenSpec logos or imply Specwave is official OpenSpec.

## Docs hygiene

When a requirement, endpoint, config key, or event kind changes, update every doc that mentions it:
TRD §7 summarises ARCHITECTURE §8; README feature list mirrors TRD §3.1. Keep RESEARCH.md claim tags
(**[verified]**, **[reported]**, **[inference]**).
