# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Current state: M0 and M1, most of M2 and M3 on the server side, and the release pipeline (no UI wiring, no release yet)

Merged so far (waves 0 and 1, the server half of waves 2 and 3, part of wave 6; see `openspec/ROADMAP.md`). Archived under `openspec/changes/archive/`: the Go skeleton (`bootstrap-go-skeleton`), the M0 hook-response spike (`spike-hook-response-scope`), repository hygiene docs (`add-project-hygiene-docs`), the `CrewEvent` schema (`add-crewevent-schema`), the dashboard shell (`add-web-ui-shell`), the token and `Host`/`Origin` guard with `serve --open` (`add-api-auth-guard`), configuration loading (`add-config-loading`), and the `specwave hook` forwarder (`add-hook-forwarder`, its end-to-end check still open), the Claude Code plugin with its manifests, `hooks/hooks.json`, `bin/` launchers, and a placeholder skill (`add-claude-code-plugin`), the Claude Code adapter (`add-claude-code-adapter`), the JSONL event store (`add-event-store`), the state projector (`add-state-projector`), secret redaction (`add-secret-redaction`), hook ingest (`add-hook-ingest`), parent correlation (`add-parent-correlation`), the live read API (`add-state-stream-api`), stage detection (`add-stage-detection`), the context meter (`add-context-meter`), the OpenSpec reconciler (`add-openspec-reconciler`), the release pipeline (`add-release-pipeline`), the workflow-hooks spike (`spike-workflow-hooks`), and the approval broker (`add-approval-broker`). Merged but not archived: `add-npm-launcher` (archive waits on its task 5.2) and `add-hook-forwarder` (task 4.3, end-to-end check). Today `serve` runs: `POST /v1/hooks/{harness}` and the pipeline `internal/pipeline` (adapter → enrich → redact → store → projector) with `serve` opening the store at `store.dir`, keeps the content-hash key in `.specwave/run/hash_key`, masks secrets in every event with `internal/redact` before it is stored, and recovering the latest session at start. Each session's pipeline runs the stage detector (`internal/enrich/stage`, FR-20/21), the correlator, and the context meter (`internal/enrich/transcript`, FR-50/52, tails transcripts), and one OpenSpec poller per live session (`internal/enrich/openspec`, FR-22/24/25/26, CLI `--json` only). The correlator (`internal/enrich/correlate`, ARCHITECTURE.md §7.2, ADR-043) runs in each session's pipeline right after the stage detector (whose stage events carry the change id): it sets `parent_id`/`parent_source` on `agent.spawn` and writes `msg.*` events and `spawn_unmatched` notes into the log, and the projector groups repeated runs (FR-32). `GET /v1/state`, `GET /v1/stream` (SSE through `internal/hub`, exactly-once resume from `Last-Event-ID`, `event: resync`), and `GET /v1/sessions` serve it, all behind the token; no UI consumes them until `add-ui-live-state`. The approval broker (`internal/approval`, `add-approval-broker`, ARCHITECTURE.md §7.4, ADR-049) holds a `PermissionRequest` while a dashboard viewer is connected and answers only after a token-gated `POST /v1/approvals/{id}/decision`; every other path (no viewer, timeout, viewer left, shutdown, error) answers empty, and the hook handler never asks a responder about a `PermissionRequest` (SEC-07); there is no inbox UI until `add-approval-inbox-ui`. The binary has `serve`, `stop`, `hook`, `status`, `doctor`, `demo`, and `version` (`status` and `doctor` are read-only; `status` reads `.specwave/run/token` under the ADR-051 checks to call the token-gated `/v1/state`, `internal/doctor` runs the checks; `add-cli-diagnostics`); the server answers `GET /healthz` and serves the dashboard shell at `GET /` (six labelled empty regions, no live data). Hook payloads get `200` (`{}` or an empty body; `403` only for a foreign `Host`/`Origin` or a non-loopback peer); the release pipeline is merged but no tag has been cut or published, so `bin/checksums.txt` pins nothing and the launcher only runs a `specwave` of the plugin's version found on `PATH`; the npm launcher package `npm/` (`add-npm-launcher`, `@santekno/specwave`: dependency-free Node, pins in `npm/checksums.json` written by `scripts/pin-npm-checksums.sh`, the plugin launcher's cache, exits 1 on a mismatch; not published until the user approves and the R6 checkpoint, ADR-046) is built but unpublished. Packages still `doc.go` stubs: `internal/steer`, `internal/export`, `internal/adapter/codex`.

What exists today:

- `go.mod`, `cmd/specwave/`, `internal/` — the server. `internal/brand` holds the name constant; `internal/archtest` checks the dependency rule and harness field isolation as Go tests; `internal/event` is the `CrewEvent` schema (kinds, ULID ids, `Validate`, `Decode`); `internal/project` is the pure projector (`Apply`/`Fold`/`Clone`, bounded State, ARCHITECTURE.md §6); `internal/store` is the per-session JSONL event log under `<store.dir>/sessions/` (append, batched fsync, streaming recovery, read-after-id, `meta.json`, retention, degraded mode; ARCHITECTURE.md §9; `serve` opens it, `add-hook-ingest`); `internal/redact` masks secrets in every event string with a fixed `[redacted]` and fails closed to hash and length (ARCHITECTURE.md §11, ADR-038; the pipeline calls it on every event before append and publish; synthetic secret payloads in `testdata/redact/`); `internal/config` resolves the TRD §7.3 settings and ignores the reserved `SPECWAVE_DEBUG`, `SPECWAVE_RELEASE_BASE_URL`, and `SPECWAVE_LAUNCHER_PROBE` variables (docs/CONFIG.md); `internal/api` holds the request guard (Host → Origin → token, ARCHITECTURE.md §8), the routes, and the hook handler with its responder seam and output guard; `internal/hub` is the SSE fan-out (per-session clients, 256-frame buffers, slow clients disconnected; ARCHITECTURE.md §6, §8, ADR-048); `internal/enrich/correlate` infers each sub-agent's parent and derives the inter-agent messages (ARCHITECTURE.md §7.2); `internal/pipeline` is the ingest queue, dispatcher, and per-session goroutines (ARCHITECTURE.md §6); `internal/adapter` holds the `Adapter` interface and registry; `internal/adapter/claudecode` normalizes Claude Code hook payloads into `CrewEvent`s (recorded fixtures and goldens in `testdata/hooks/claude-code/<version>/`, ARCHITECTURE.md §13) and holds the hook response contract for `internal/forward`, the harness-neutral `specwave hook` forwarder. `internal/demo` embeds the bundled demo session (`add-demo-session`, FR-73, ADR-064), which `specwave demo` (also `--demo`, `serve --demo`) serves read-only through the replay path (decision, note, and pause answer `409`; no agent, OpenSpec CLI, or network); `scripts/demo-check.sh` is step 6 of `scripts/install-test.sh`, required for a release tag by `SPECWAVE_REQUIRE_DEMO=1`. `internal/web` serves the embedded UI with the CSP, `nosniff`, and `Referrer-Policy` headers. The only third-party Go module is `go.yaml.in/yaml/v3` (MIT and Apache-2.0).
- `.claude-plugin/plugin.json`, `.claude-plugin/marketplace.json` — the Claude Code plugin and its one-entry marketplace (install id `specwave@specwave`; ARCHITECTURE.md §10).
- `hooks/hooks.json` — the default wiring: `SessionStart` (async `serve --detach --quiet`, then `hook`) and `SessionEnd` (`hook`, timeout 3) as command hooks run from `$CLAUDE_PROJECT_DIR`, the other 12 FR-10 events as HTTP hooks to `127.0.0.1:4777` (2 s, `PermissionRequest` 150 s). `hooks/hooks.command.json` sends every event through `specwave hook`, for ports other than 4777. `hooks/README.md` records the hooks-reference date and the facts both files rely on.
- `bin/specwave` (POSIX sh), `bin/specwave.ps1`, `bin/checksums.txt` — the plugin launchers: a `specwave` of the plugin version on `PATH`, else the verified cache, else a download checked against the pinned SHA-256; every failure exits 0 (ARCHITECTURE.md §10, ADR-029). `scripts/pin-checksums.sh` writes `checksums.txt` from a release. `skills/specwave/SKILL.md` is the `/specwave` skill (`add-specwave-skill`: dashboard, export, status, all through the launcher).
- `internal/adapter/claudecode/plugin/` — Go tests for the plugin files: `hooks.json` contract, manifests, name copies (`TestLauncherConstants`), and the launcher fake-release suite.
- `testdata/sessions/` (golden event logs and expected State; `README.md` is the rule table the TypeScript reducer must follow; `demo.events.jsonl` + `demo.expected.json` + `raw/demo.hooks.jsonl` are the bundled demo session, generated by `TestDemoSession` with `-update-demo`)
- `testdata/events/` (one sample per event kind, compatibility lines) and `testdata/hooks/claude-code/2.1.332/` (recorded hook payloads from the M0 spike); `testdata/openspec/` (recorded OpenSpec CLI output for 1.11.0, 1.17.0, 2.2.0); `internal/store/testdata/torn.events.jsonl` (store recovery fixture, kept out of the `testdata/sessions` golden set).
- `web/` — the dashboard UI (ARCHITECTURE.md §12). `web/tokens/tokens.json` is the design-token source; `web/src/tokens.css` is generated from it. `web/e2e/` holds Playwright + axe checks.
- `scripts/licensecheck/` — the Go-module licence check run by `make lint`; reviewed exceptions in `allowlist.txt`.
- `Makefile`, `.github/workflows/ci.yml` — build, lint, test (race and non-race), smoke check, `shellcheck`, actionlint, Playwright e2e, a minimum-Go job, the Windows and macOS plugin-launcher jobs, a GoReleaser release snapshot, and the install matrix (see Commands). Every action is pinned by commit SHA; `.github/dependabot.yml` updates them and Go modules.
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
make build        # pnpm --dir web build (installs with --frozen-lockfile if web/node_modules is missing; tokens, tsc, Vite, dist check, copy into internal/web/bundle/dist), then CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=…" into dist/specwave
make lint         # go vet ./..., gofmt -l (must print nothing), the Go-module licence check (scripts/licensecheck), and pnpm --dir web lint
make test         # go test -race ./... (includes internal/archtest) and pnpm --dir web test
make smoke        # dist/specwave under 25 MB, and serve answers GET / with web/dist/index.html and a CSP
make release-snapshot GORELEASER=<goreleaser v2>   # release assets into dist/release/assets; never signs or publishes
scripts/install-test.sh dist/release/assets         # install test from those assets on this machine
make clean        # remove dist/, web/dist, internal/web/bundle/dist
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

Data flow: Claude Code hooks (HTTP POST to `/v1/hooks/claude-code`; `SessionStart` and `SessionEnd`, and every event on a port other than 4777, as command hooks that run the `specwave hook` forwarder through the `bin/specwave` launcher, which POSTs the payload to `127.0.0.1`; ADR-028) → harness adapter → enrichers → JSONL store → projector → SSE hub → browser. The browser sends approvals, notes, and pauses back by POST; the server returns them to the agent inside hook responses.

The repository layout, built and planned, is in ARCHITECTURE.md §4. Follow it when adding source files.

## Design constraints that shape every change

These are settled decisions (ARCHITECTURE.md §1 and §16). Code or doc changes that contradict them need an explicit decision from the user, not a quiet workaround.

- **Fail open.** No Specwave failure may block or alter an agent session. The hook endpoint always returns 2xx with either an empty body or a JSON object; malformed input gets `{}`. A full ingest queue drops events rather than slowing the agent. The `specwave hook` forwarder always exits 0, prints only an empty body or one JSON object that is a contract response for the event (never `continue`, `updatedInput`, or `updatedPermissions`), dials `127.0.0.1` only, and writes to stderr only with `SPECWAVE_DEBUG=1`. The plugin launchers print nothing on stdout, exit 0 with one stderr line whenever they cannot provide a verified binary (silent for `hook` without `SPECWAVE_DEBUG=1`, and `hook` never downloads), and never run a downloaded or cached binary that fails its pinned SHA-256.
- **The event log is the truth.** State is a pure fold over an append-only JSONL log (`project.Apply(state, event) state`). Live view, replay, and HTML export share one code path. The TypeScript reducer must mirror the Go projector, checked by shared golden files in `testdata/sessions`.
- **Never decides for the user.** The approval broker never emits `allow` or `deny` by itself. Timeout, shutdown, no connected viewer, and internal errors all produce an empty body so the terminal prompt appears.
- **Attach, never own.** No PTY, no launching the agent. The only channel back to an agent is a documented hook response: `additionalContext` (note), `decision: "block"` on `SubagentStop` (note, at most once per agent), `permissionDecision: "deny"` (soft pause). Never set `updatedInput`, never return `allow` from the steering path, never emit `continue: false`.
- **OpenSpec through its CLI only.** Read state from `openspec … --json`; `openspec --version` (plain text) is read once per session as metadata for a notice, never as state (ADR-047). No markdown parsing. CLI output wins over inference. OpenSpec skill names are discovered at session start, not hard-coded (OpenSpec 2.0 removed `/opsx:*` commands in favour of `/openspec-*` skills).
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
- The UI is planned in English and Bahasa Indonesia.
