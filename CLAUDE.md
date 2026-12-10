# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Current state: all 40 v0.1 changes (M0 to M6) merged and archived, UI wired, no release yet

Every change in `openspec/ROADMAP.md` (waves 0 to 6) is merged and archived under `openspec/changes/archive/`; the capabilities live in `openspec/specs/`. Today `serve` runs `POST /v1/hooks/{harness}` and the pipeline `internal/pipeline` (adapter → enrich → redact → store → projector → hub): it opens the JSONL store at `store.dir`, keeps the content-hash key in `.specwave/run/hash_key`, masks secrets in every event with `internal/redact` before it is stored, and recovers the latest session at start. Each session's pipeline runs the stage detector (`internal/enrich/stage`, FR-20/21), then the correlator (`internal/enrich/correlate`, ARCHITECTURE.md §7.2, ADR-043: `parent_id`/`parent_source` on `agent.spawn`, `msg.*` events, `spawn_unmatched` notes, workflow-run links only on evidence, ADR-059), and the context meter (`internal/enrich/transcript`, FR-50/52), plus one OpenSpec poller per live session (`internal/enrich/openspec`, FR-22/24/25/26, CLI `--json` only); the projector groups repeated runs (FR-32) and Claude Code workflow runs (`workflow.run`, FR-36/37). Token-gated reads: `GET /v1/state`, `GET /v1/stream` (SSE through `internal/hub`, exactly-once resume from `Last-Event-ID`, `event: resync`), `GET /v1/sessions`, and `GET /v1/export` (`internal/export`, redacted by default). Token-gated writes: `POST /v1/approvals/{id}/decision` (the approval broker `internal/approval`, ARCHITECTURE.md §7.4, ADR-049: it holds a `PermissionRequest` only while a viewer is connected; no viewer, timeout, viewer left, shutdown, or error answers empty, and the hook handler never asks a responder about a `PermissionRequest`, SEC-07), and the steering routes of `internal/steer` (ADR-050, ADR-053): `POST /v1/agents/{id}/notes`, `DELETE /v1/agents/{id}/notes/{note_id}`, `PUT`/`DELETE /v1/agents/{id}/pause`, all `403` `steering_disabled` while `interaction.steer` is `false` (the default). The dashboard at `GET /` consumes all of it (ADR-052: `fetch`-based stream, token from the URL fragment, memory only): connection indicator, crew canvas with workflow run cards and worktree labels and zoom, pan, and fit (ADR-078), message stream with hand-off sparks, stage pipeline with change switcher, change board, approval inbox, steer composer, replay controls, export notice, and EN/ID with a header switcher (ADR-054). The binary has `serve`, `stop`, `hook`, `status`, `doctor`, `export`, `replay`, `demo` (also `--demo` and `serve --demo`), and `version`: `status` and `doctor` are read-only (`status` reads `.specwave/run/token` under the ADR-051 checks; `internal/doctor` runs the checks); `export` writes a self-contained HTML page and `<name>.events.jsonl` with no running server (ADR-061); `replay <events.jsonl>` and `demo` serve a recording read-only and print a `#token=…&replay=<speed>` link (decision, note, and pause answer `409`; ADR-058, ADR-064). Hook payloads get `200` (`{}` or an empty body; `403` only for a foreign `Host`/`Origin` or a non-loopback peer). No tag has been cut and nothing is published: `bin/checksums.txt` pins nothing, so the plugin launcher only runs a `specwave` of the plugin's version found on `PATH`, and the npm launcher `npm/` (`@santekno/specwave`: dependency-free Node, pins in `npm/checksums.json` written by `scripts/pin-npm-checksums.sh`, the plugin launcher's cache, exits 1 on a mismatch or a writable or foreign cached copy; ADR-046, ADR-069) waits for the user's approval and the R6 checkpoint. The only package still a `doc.go` stub is `internal/adapter/codex` (v0.2).

What exists today:

- `go.mod`, `cmd/specwave/`, `internal/` — the server. `internal/brand` holds the name constant; `internal/archtest` checks the dependency rule and harness field isolation as Go tests; `internal/event` is the `CrewEvent` schema (kinds, ULID ids, `Validate`, `Decode`); `internal/project` is the pure projector (`Apply`/`Fold`/`Clone`, bounded State, ARCHITECTURE.md §6); `internal/store` is the per-session JSONL event log under `<store.dir>/sessions/` (append, batched fsync, streaming recovery, read-after-id, `meta.json`, retention, degraded mode; ARCHITECTURE.md §9; `serve` opens it, `add-hook-ingest`); `internal/redact` masks secrets in every event string with a fixed `[redacted]` and fails closed to hash and length (ARCHITECTURE.md §11, ADR-038; the pipeline calls it on every event before append and publish; synthetic secret payloads in `testdata/redact/`); `internal/config` resolves the TRD §7.3 settings and ignores the reserved `SPECWAVE_DEBUG`, `SPECWAVE_RELEASE_BASE_URL`, and `SPECWAVE_LAUNCHER_PROBE` variables (docs/CONFIG.md); `internal/api` holds the request guard (Host → Origin → token, ARCHITECTURE.md §8), the routes, and the hook handler with its responder seam and output guard; `internal/hub` is the SSE fan-out (per-session clients, 256-frame buffers, slow clients disconnected; ARCHITECTURE.md §6, §8, ADR-048); `internal/approval` is the approval broker (§7.4); `internal/steer` holds the note queue, pause flags, and delivery (§7.5); `internal/export` builds the HTML export and its per-kind redaction allowlist (§12); `internal/enrich/correlate` infers each sub-agent's parent and derives the inter-agent messages (ARCHITECTURE.md §7.2); `internal/pipeline` is the ingest queue, dispatcher, and per-session goroutines (ARCHITECTURE.md §6); `internal/adapter` holds the `Adapter` interface and registry; `internal/adapter/claudecode` normalizes Claude Code hook payloads into `CrewEvent`s (recorded fixtures and goldens in `testdata/hooks/claude-code/<version>/`, ARCHITECTURE.md §13) and holds the hook response contract for `internal/forward`, the harness-neutral `specwave hook` forwarder. `internal/demo` embeds the bundled demo session (`add-demo-session`, FR-73, ADR-064), which `specwave demo` (also `--demo`, `serve --demo`) serves read-only through the replay path (decision, note, and pause answer `409`; no agent, OpenSpec CLI, or network); `scripts/demo-check.sh` is step 6 of `scripts/install-test.sh`, required for a release tag by `SPECWAVE_REQUIRE_DEMO=1`. `internal/web` serves the embedded UI with the CSP, `nosniff`, and `Referrer-Policy` headers. The only third-party Go module is `go.yaml.in/yaml/v3` (MIT and Apache-2.0).
- `.claude-plugin/plugin.json`, `.claude-plugin/marketplace.json` — the Claude Code plugin and its one-entry marketplace (install id `specwave@specwave`; ARCHITECTURE.md §10).
- `hooks/hooks.json` — the default wiring: `SessionStart` (async `serve --detach --quiet`, then `hook`) and `SessionEnd` (`hook`, timeout 3) as command hooks run from `$CLAUDE_PROJECT_DIR`, the other 12 FR-10 events as HTTP hooks to `127.0.0.1:4777` (2 s, `PermissionRequest` 150 s), plus a second `UserPromptSubmit` handler, an `async` command running `serve --detach --quiet` with all output discarded, that starts the server on the first prompt of a session whose `SessionStart` never ran (plugin installed mid-session; no `once`, Claude Code ignores it in plugins; ADR-075). `hooks/hooks.command.json` sends every event through `specwave hook`, for ports other than 4777. `hooks/README.md` records the hooks-reference date and the facts both files rely on.
- `bin/specwave` (POSIX sh), `bin/specwave.ps1`, `bin/checksums.txt` — the plugin launchers: a `specwave` of the plugin version on `PATH`, else the verified cache (the cached binary is `0700`; a copy others can write or another user owns is deleted, not run; ADR-069), else a download checked against the pinned SHA-256; every failure exits 0 (ARCHITECTURE.md §10, ADR-029). `scripts/pin-checksums.sh` writes `checksums.txt` from a release. `skills/specwave/SKILL.md` is the `/specwave` skill (`add-specwave-skill`: dashboard, export, status, all through the launcher).
- `internal/adapter/claudecode/plugin/` — Go tests for the plugin files: `hooks.json` contract, manifests, name copies (`TestLauncherConstants`), and the launcher fake-release suite.
- `testdata/sessions/` (golden event logs and expected State; `README.md` is the rule table the TypeScript reducer must follow; `demo.events.jsonl` + `demo.expected.json` + `raw/demo.hooks.jsonl` are the bundled demo session, generated by `TestDemoSession` with `-update-demo`)
- `testdata/events/` (one sample per event kind, compatibility lines) and `testdata/hooks/claude-code/2.1.332/` (recorded hook payloads from the M0 spike); `testdata/openspec/` (recorded OpenSpec CLI output for 1.11.0, 1.17.0, 2.2.0, 2.3.0); `internal/store/testdata/torn.events.jsonl` (store recovery fixture, kept out of the `testdata/sessions` golden set).
- `web/` — the dashboard UI (ARCHITECTURE.md §12): `web/src/state/` (the TypeScript reducer `store.ts` mirroring `project.Apply`, the live stream, replay, approval and steering calls), `web/src/components/`, `web/src/i18n/` (`en.json`, `id.json`). `web/tokens/tokens.json` is the design-token source; `web/src/tokens.css` is generated from it. `web/export.html`, `src/export.tsx`, `vite.export.config.ts`, and `scripts/build-export.mjs` build the offline export page, embedded from `internal/web/bundle/export` (ADR-061). `web/e2e/` holds one Playwright + axe config per UI change.
- `scripts/licensecheck/` — the Go-module licence check run by `make lint`; reviewed exceptions in `allowlist.txt`.
- `Makefile`, `.github/workflows/ci.yml` — build, lint, test (race and non-race), smoke check, `shellcheck`, actionlint, the sharded Playwright browser checks (ADR-074: a path filter job, one shared build, 20 shards behind the aggregate check `browser checks`, each shard with the time-boxed Chromium install, Chromium cached by Playwright version, recording only on failure in CI; runs on pull requests and pushes to `main`, not on other branch pushes), a minimum-Go job, the Windows and macOS plugin-launcher jobs, a GoReleaser release snapshot, and the install matrix (see Commands). Every action is pinned by commit SHA; `.github/dependabot.yml` updates them and Go modules.
- `.goreleaser.yaml`, `.github/workflows/release.yml`, `.go-version`, `.node-version`, `scripts/release-*.sh`, `scripts/install*.sh`, `scripts/releasecheck/` — the release pipeline (ARCHITECTURE.md §14, ADR-039, `docs/RELEASING.md`): tag-only, build → pin → tag, content-reproducible binaries pinned in `bin/checksums.txt` before the tag.
- `docs/TRD.md` — requirements (`FR-…`, `NFR-…`, `SEC-…` ids), scope, milestones M0–M6, risks R1–R12.
- `docs/ARCHITECTURE.md` — system design, `CrewEvent` schema, algorithms, HTTP API, security model, ADRs. Refers to TRD ids.
- `docs/CONFIG.md` — user reference for the TRD §7.3 configuration keys, `SPECWAVE_*` variables, file locations, and precedence (`internal/config`).
- `docs/RESEARCH.md` — competitive analysis and feasibility. Claims are tagged **[verified]**, **[reported]**, or **[inference]**; keep that tagging when editing.
- `docs/LOGO.md` + `assets/logo/` — logo files and usage rules.
- `site/index.html` — landing page prototype.

The three docs cross-reference each other by section and id. When a requirement, endpoint, config key, or event kind changes, update every document that mentions it (TRD §7 summarises the API that ARCHITECTURE §8 specifies in full; the README feature list mirrors TRD §3.1).

## Implementation plan and sub-agents

- `openspec/ROADMAP.md` breaks v0.1 into 40 small OpenSpec changes in seven waves (M0–M6), each with one capability, an owner sub-agent, and its dependencies. Apply in wave order.
- Sub-agents live in `.claude/agents/specwave-*.md` (go-backend, harness-adapter, openspec-integration, frontend, qa-engineer, release-engineer, security-reviewer, docs-keeper). Delegate each change to its owner; run `specwave-security-reviewer` before archiving changes marked **SEC**.
- `openspec/config.yaml` holds the binding artifact rules and the apply/archive pipeline (risk level, stages 1–5, test scope, e2e, loop, PR body, commit message, cleanup). Follow it during apply and archive.
- Project skills in `.claude/skills/specwave-*` (invariants, hook-contract, event-model, openspec-contract, design-system) condense the docs for those agents. Update them when the docs they summarise change.

## Commands

Preview the landing page (no build step):

```bash
open site/index.html
```

Build, lint, and test (ARCHITECTURE.md §14; needs Go 1.23+, and for the UI Node ≥ 20.19 and pnpm, pinned by `packageManager` in `web/package.json`):

```bash
make build        # pnpm --dir web build (installs with --frozen-lockfile if web/node_modules is missing; tokens, tsc, Vite, dist check, copy into internal/web/bundle/dist, then the export page into internal/web/bundle/export/dist), then CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=…" into dist/specwave
make lint         # go vet ./..., gofmt -l (must print nothing), the Go-module licence check (scripts/licensecheck), and pnpm --dir web lint
make test         # go test -race ./... (includes internal/archtest) and pnpm --dir web test
make test-built   # TestExportTemplate against the built export page; fails on the placeholder, so run it after make build (ADR-069)
make smoke        # dist/specwave under 25 MB, and serve answers GET / with web/dist/index.html and a CSP
make release-snapshot GORELEASER=<goreleaser v2>   # release assets into dist/release/assets; never signs or publishes
scripts/install-test.sh dist/release/assets         # install test from those assets on this machine
pnpm --dir web e2e:plan                    # pack the browser-check shards (plan JSON) from `playwright test --list` and web/e2e/durations.json
SW_E2E_RECORD=full pnpm --dir web exec playwright test -c e2e/<config>   # full screenshots, video and trace even with CI set (CI alone means failure-only recording)
make clean        # remove dist/, web/dist, web/dist-export, internal/web/bundle/dist and bundle/export/dist
make lint test WEB_CHECKS=0                  # Go half only (the web half is also skipped when web/node_modules is absent)
go test -race -run TestName ./cmd/specwave   # one test
pnpm --dir web tokens:diff-prototype         # check generated tokens against site/index.html
```

Plain `go build` works without Node: `internal/web` then embeds the committed placeholder page in `internal/web/bundle/placeholder`, and `make smoke` fails that binary.

Run the server from the repository root (runtime files go in `.specwave/`, which is git-excluded). Use `--port 0` in tests and scratch runs, and always stop what you start:

```bash
./dist/specwave serve --port 0 --detach   # background on a free port; the port is in .specwave/run/server.json
SPECWAVE_DEBUG=1 ./dist/specwave hook < testdata/hooks/claude-code/2.1.332/stop.json   # forward one payload; diagnostics on stderr
./dist/specwave stop
```

The Makefile's `NAME ?= specwave`, `NAME` in `web/src/brand.ts`, and the plugin copies (`name=` in `bin/specwave` and `scripts/pin-checksums.sh`, `$Name` in `bin/specwave.ps1`, the launcher and `skills/specwave/` names, `name` in both manifests, the launcher path in `hooks/hooks.json`) must match `internal/brand.Name`; Go tests (`TestLauncherConstants` and the plugin manifest and hooks tests) check them. Rename them all together.

Run the plugin tests with `go test ./internal/adapter/claudecode/plugin/`; they need `sh` (and run `dash`, `powershell`, or `pwsh` when present). CI also runs `shellcheck bin/specwave scripts/pin-checksums.sh`; run it locally when it is installed.

Releases: GoReleaser on a version tag only, through `.github/workflows/release.yml`, after the checksums are pinned in `bin/checksums.txt` (build → pin → tag, `docs/RELEASING.md`); never tag, release, or publish without the user's explicit approval. No release has been published yet, and the npm job of `release.yml` runs only when the repository variable `NPM_PUBLISH` is `true`. The plugin, binary, and npm package share one SemVer version, taken from `.claude-plugin/plugin.json`.

## What is being built

Specwave is a local, real-time dashboard for OpenSpec changes and the sub-agents working on them. It ships as a Claude Code plugin plus one static Go binary with an embedded Preact UI, serving on `127.0.0.1:4777`.

Data flow: Claude Code hooks (HTTP POST to `/v1/hooks/claude-code`; `SessionStart` and `SessionEnd`, and every event on a port other than 4777, as command hooks that run the `specwave hook` forwarder through the `bin/specwave` launcher, which POSTs the payload to `127.0.0.1`; ADR-028; each `UserPromptSubmit` also runs an `async` `serve --detach --quiet` command, ADR-075) → harness adapter → enrichers → JSONL store → projector → SSE hub → browser. The browser sends approvals, notes, and pauses back by POST; the server returns them to the agent inside hook responses.

The repository layout, built and planned, is in ARCHITECTURE.md §4. Follow it when adding source files.

## Design constraints that shape every change

These are settled decisions (ARCHITECTURE.md §1 and §16). Code or doc changes that contradict them need an explicit decision from the user, not a quiet workaround.

- **Fail open.** No Specwave failure may block or alter an agent session. The hook endpoint always returns 2xx with either an empty body or a JSON object; malformed input gets `{}`. A full ingest queue drops events rather than slowing the agent. The `specwave hook` forwarder always exits 0, prints only an empty body or one JSON object that is a contract response for the event (never `continue`, `updatedInput`, or `updatedPermissions`), dials `127.0.0.1` only, and writes to stderr only with `SPECWAVE_DEBUG=1`. The plugin launchers print nothing on stdout, exit 0 with one stderr line whenever they cannot provide a verified binary (silent for `hook` without `SPECWAVE_DEBUG=1`, and `hook` never downloads), and never run a downloaded or cached binary that fails its pinned SHA-256. While no server listens, Claude Code may show its own non-blocking `hook failed` notice for each HTTP hook; the agent is never blocked or altered (FR-06, ADR-075).
- **The event log is the truth.** State is a pure fold over an append-only JSONL log (`project.Apply(state, event) state`). Live view, replay, and HTML export share one code path. The TypeScript reducer must mirror the Go projector, checked by shared golden files in `testdata/sessions`.
- **Never decides for the user.** The approval broker never emits `allow` or `deny` by itself. Timeout, shutdown, no connected viewer, and internal errors all produce an empty body so the terminal prompt appears.
- **Attach, never own.** No PTY, no launching the agent. The only channel back to an agent is a documented hook response: `additionalContext` (note), `decision: "block"` on `SubagentStop` (note, at most once per agent), `permissionDecision: "deny"` (soft pause). Never set `updatedInput`, never return `allow` from the steering path, never emit `continue: false`.
- **OpenSpec through its CLI only.** Read state from `openspec … --json`; `openspec --version` (plain text) is read once per session as metadata for a notice, never as state (ADR-047). No markdown parsing. CLI output wins over inference. The version table in `internal/enrich/openspec` is the only source of the supported range (1.11 to 2.3, ADR-082), and a store root's archived names come from `openspec list --archived --json`, never from a directory outside the project. OpenSpec skill names are discovered at session start, not hard-coded (OpenSpec 2.0 removed `/opsx:*` commands in favour of `/openspec-*` skills).
- **Harness isolation.** Harness-specific field names live only in `internal/adapter/`. Dependency rule: `adapter → event`; `enrich`, `project`, `store`, `redact` depend on `event` only; `api` composes everything.
- **One static binary.** Pure Go, standard library `net/http`, `CGO_ENABLED=0`, no native dependencies. Persistence is JSONL, not SQLite. UI transport is SSE, not WebSocket.
- **Local and private.** Loopback bind only, per-start bearer token on mutating routes, the SSE stream, and the session-data reads (`/v1/state`, `/v1/sessions`, `/v1/export`), `Host`/`Origin` validation on every route, strict CSP, agent text rendered as text nodes only, no telemetry. Exports are redacted by default.
- **Dependencies:** MIT, BSD, Apache-2.0, or ISC only, transitive ones included. No GPL or AGPL code; this rules out copying from `spec-workflow-mcp`. One exception (user decision 2026-11-28, ADR-021, TRD §14): MPL-2.0 is allowed for test-only tools that are never distributed (`axe-core`, `@axe-core/playwright` in `web/e2e`); never for runtime or build-time dependencies or anything in `web/dist` or the binary. A second exception (user decision 2026-11-30, ADR-040): a GPL tool may run in CI only when preinstalled on the runner image (today ShellCheck on `ubuntu-latest`), never vendored, downloaded, linked, or distributed. A third (user decision 2026-11-30, ADR-021): non-permissive licences such as MPL-2.0 are allowed for release and CI tools that are never distributed and whose code never enters the binary, `web/dist`, or a release asset (today Syft, which writes the SBOMs; outputs such as SBOM files are data).

Steering ships behind `interaction.steer` (default `false`). The M0 spike (2026-11-28, Claude Code 2.1.332) confirmed that `additionalContext` returned for a sub-agent's hook reaches that sub-agent only, so notes are delivered directly to the target agent (TRD R7, ARCHITECTURE.md §7.5). Delivery is hard-wired direct, with no `steer.delivery` key (ADR-050, user decision 2026-12-01). The default stays `false` until the user decides otherwise.

## Landing page prototype (`site/index.html`)

One self-contained file: inline CSS, inline JS in a single IIFE, no build, no dependencies beyond Google Fonts. It references the favicon by relative path (`../assets/logo/`), so it must stay one level below the repository root.

- Colours, radii, spacing, and shadows are CSS custom properties on `:root`, with dark values under both `@media (prefers-color-scheme: dark)` and `:root[data-theme="dark"]`. Components use tokens, never literal colour values. Change both dark blocks together.
- The page stays a prototype. The dashboard's token source of truth is `web/tokens/tokens.json`, from which `web/src/tokens.css` is generated; `pnpm --dir web tokens:diff-prototype` reports any value that differs from this file. When a token changes, change `tokens.json` and both dark blocks here together. The dashboard self-hosts its fonts; only this prototype uses Google Fonts.
- Component classes are prefixed `sw-` (design-system components) and `dm-` (the demo).
- The interactive crew demo is a small scripted event engine deliberately shaped like the real one: a timeline of effects applied to a state object, then rendered. Keep it consistent with the `CrewEvent` kinds and agent statuses in ARCHITECTURE.md when either changes.
- Status is never shown by colour alone: every status has a word and an icon. Motion honours `prefers-reduced-motion`.

## Naming and branding

- The name is decided (TRD header, R6, RESEARCH.md §8, ADR-015, 28 Nov 2026): "Specwave for OpenSpec" on first mention, npm package `@santekno/specwave`, README carries a "Not SpecWeave" notice. Binary and package names still come from one constant.
- Specwave is independent of OpenSpec and Fission AI. Never combine the logos or imply it is an official OpenSpec product.
- Use the logo SVGs as they are; do not redraw, retype, or recolour them (docs/LOGO.md).
- The UI ships in English and Bahasa Indonesia (FR-82, ADR-054); `ui.language` sets the start language and the header switcher changes it.
