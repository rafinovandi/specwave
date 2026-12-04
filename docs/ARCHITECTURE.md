# Specwave — System Design & Architecture

| | |
|---|---|
| **Version** | 0.1 (MVP) |
| **Date** | 28 November 2026 |
| **Related** | [TRD.md](./TRD.md) · [RESEARCH.md](./RESEARCH.md) |

This document describes how Specwave is built. Requirement ids (`FR-…`, `NFR-…`, `SEC-…`) refer to the TRD.

---

## 1. Design principles

1. **Fail open.** Specwave observes; it must never be the reason an agent session stalls. The only blocking path is a permission request that a human is actively looking at.
2. **The event log is the truth.** Everything on screen is a pure fold over an append-only log. Live view, replay, and export are the same code path.
3. **Read OpenSpec through its public contract.** Only `openspec … --json`, plus `openspec --version` read once as metadata for a notice (ADR-047). No markdown parsing, no reliance on internal file layout beyond what the CLI reports; the one file-system read is the directory names under `changes/archive/` (§7.1).
4. **One schema, thin adapters.** Harness payloads are converted to `CrewEvent` at the edge. Nothing downstream knows which harness produced an event.
5. **One static binary.** Pure Go, `CGO_ENABLED=0`, UI embedded. Installing must never invoke a compiler.
6. **Local and private by default.** Loopback only, token-gated, redacted exports, no telemetry.
7. **Attach, never own.** Specwave does not launch the agent or hold its terminal. Everything it sends back travels in a hook response. Interaction is therefore limited to what hook responses can express, and that limit is deliberate.

---

## 2. System context

```mermaid
flowchart LR
  user(["Engineer / presenter"])
  subgraph machine["Developer machine"]
    cc["Claude Code<br/>orchestrator + sub-agents"]
    os[OpenSpec CLI]
    sw["specwave server<br/>127.0.0.1:4777"]
    fs[(".specwave/<br/>event logs")]
    tr[("Harness transcripts<br/>~/.claude/projects")]
    br[Browser dashboard]
  end

  user -->|prompts| cc
  cc -->|runs| os
  cc -->|"hooks: HTTP POST, or command hook via specwave hook"| sw
  sw -->|"status --all --json"| os
  sw -->|tail| tr
  sw <-->|append / replay| fs
  sw -->|SSE| br
  br -->|approve / deny / note / pause| sw
  sw -->|hook response: decision, note, pause| cc
  user -->|watches, decides| br
```

Nothing crosses the machine boundary.

---

## 3. Containers

```mermaid
flowchart TB
  subgraph plugin["Claude Code plugin"]
    hk["hooks/hooks.json"]
    sk["skills/specwave/SKILL.md"]
    bn["bin/specwave launcher"]
  end

  subgraph server["specwave binary"]
    api[HTTP API]
    ad["Adapters<br/>claude-code · codex · …"]
    en["Enrichers<br/>correlator · stage detector<br/>transcript tailer · openspec poller"]
    st["Store<br/>JSONL per session"]
    pj["Projector<br/>changes · agents · messages · requests"]
    hub[SSE hub]
    ap[Approval broker]
    sq["Steer queue<br/>notes · pauses"]
    ui["Embedded UI<br/>go:embed"]
  end

  hk --> api
  api --> ad --> en --> st --> pj --> hub
  api --> ap
  api --> sq
  ap --> st
  sq --> st
  ui --- api
  hub --> ui
```

| Container | Responsibility | Technology |
|---|---|---|
| **Plugin** | Wires hooks, provides the `/specwave` skill, locates or downloads the binary | JSON, Markdown, a small POSIX/PowerShell launcher |
| **Server** | Ingest, normalize, enrich, persist, project, stream, broker approvals | Go 1.23, standard library `net/http` |
| **UI** | Render the projection; send approval decisions | TypeScript, Preact, Vite; built to static files and embedded |
| **npm launcher** | `npx @santekno/specwave`: download, verify, exec the binary | About 600 lines of dependency-free Node (`npm/`, Node 18 or later); no install script; shares the plugin launcher's cache (§10, ADR-046) |

### Why these choices

| Decision | Chosen | Rejected | Reason |
|---|---|---|---|
| Server language | Go | Node, Rust | Static binary, fast start, long-running daemon, maintainer expertise |
| Transport to UI | SSE | WebSocket | One-way stream with built-in reconnect and `Last-Event-ID`; decisions are plain POSTs |
| Persistence | JSONL | SQLite | Zero dependencies, human-readable, replayable, trivially exportable. A pure-Go SQLite index can be added later without changing the log |
| UI framework | Preact | React, vanilla | 4 KB runtime, familiar component model, keeps the binary small |
| Hook transport | HTTP hook, except `SessionStart` and `SessionEnd`, which run the `specwave hook` command forwarder (ADR-028) | Command hook for every event | No process spawn per event; no script files to maintain. Claude Code 2.1.332 skips HTTP hooks on `SessionStart` and shows a failure line for a failed `SessionEnd` HTTP hook, so those two events need a command hook (RESEARCH.md §5.1) |
| Relationship to OpenSpec | Companion | Fork | Upstream ships breaking changes within weeks (RESEARCH.md §2) |
| Relationship to the terminal | Attach through hooks | Own a PTY and launch the agent inside it | Owning the terminal needs a native PTY dependency, widens the attack surface, and forces users to start their agent from Specwave. It is also the ground an existing tool already holds (RESEARCH.md §4.5) |
| Talking back to agents | Hook responses | Typing into the agent's terminal | Works with any terminal the user already has; every message is attributable and logged |

---

## 4. Repository layout

```text
specwave/
├── .claude-plugin/
│   ├── plugin.json         # plugin name and version; the launchers read the version from here
│   └── marketplace.json    # one entry, `source: "./"`, no hooks
├── hooks/
│   ├── hooks.json          # default wiring: HTTP hooks to 4777, forwarder for SessionStart/SessionEnd
│   ├── hooks.command.json  # every event through `specwave hook` (any port)
│   └── README.md           # hooks-reference date, the 34 reference events, the facts hooks.json relies on
├── skills/
│   └── specwave/SKILL.md   # the /specwave skill (add-specwave-skill)
├── bin/
│   ├── specwave            # POSIX sh launcher: finds, or downloads and verifies, the binary (§10)
│   ├── specwave.ps1        # PowerShell launcher, same behaviour; bin/specwave hands over to it on Windows
│   └── checksums.txt       # pinned SHA-256 per release binary, written by scripts/pin-checksums.sh
├── .github/
│   ├── workflows/
│   │   ├── ci.yml          # PRs and branch pushes, and called by release.yml: lint and tests (race and non-race), e2e, launcher jobs, release snapshot, install matrix (§14)
│   │   └── release.yml     # version tags only: version check, ci.yml gates, GoReleaser draft, verify, attest, publish
│   └── dependabot.yml      # weekly updates for GitHub Actions (SHA-pinned) and Go modules
├── cmd/
│   └── specwave/main.go    # subcommands: serve, stop, hook, status, doctor, export, replay, demo (also --demo), version
├── internal/
│   ├── brand/              # the product name constant (TRD R6)
│   ├── demo/               # the bundled demo session: go:embed of demo.events.jsonl (≤ 500 KB), served by `specwave demo` through replay mode (ADR-064)
│   ├── doctor/             # `specwave doctor`: harness-neutral checks (version, OpenSpec, port, hook wiring, modes, health), read-only, one fix per failure (FR-05)
│   ├── forward/            # `specwave hook`: loopback-only POST, response classification (harness-neutral)
│   ├── archtest/           # dependency-rule check, run as a Go test
│   ├── config/             # TRD §7.3 keys: defaults, files, SPECWAVE_* env, flags, validation
│   ├── adapter/            # harness payload → CrewEvent
│   │   ├── adapter.go      # Adapter interface, Meta, permission types, Registry (§13)
│   │   ├── claudecode/     # Claude Code normalizer, response contract; wiring.go reads hook registration for `doctor`
│   │   │   └── plugin/     # tests only: manifests, hooks.json contract, launcher fake-release suite
│   │   └── codex/          # v0.2
│   ├── event/              # CrewEvent types, ULID, validation
│   ├── enrich/
│   │   ├── correlate/      # parent inference
│   │   ├── stage/          # OpenSpec stage detection
│   │   ├── transcript/     # token metering: polling tailer, window table, confined reads (§7.3)
│   │   └── openspec/       # CLI poller
│   ├── store/              # the event log (§9): JSONL append, batched fsync, recovery, retention
│   │   ├── store.go        # Open, Options, List, ReadAfter/ReadAfterFunc, Prune, Degraded, the Err… values
│   │   ├── session.go      # OpenSessionFunc (streaming recovery), Append, flusher, Flush, ReadAfterFunc, Close
│   │   ├── scan.go         # line scanner, MaxLineBytes, skipped-line counts
│   │   ├── decode.go       # parallel decode in bounded batches, log order kept
│   │   ├── index.go        # in-memory id → offset index (40 bytes per event)
│   │   ├── meta.go         # meta.json, a cache rebuilt from the log
│   │   └── safefs*.go      # no-follow, owner, and link checks (a copy of cmd/specwave's, §4 rule)
│   ├── project/            # fold events → State
│   ├── approval/           # approval broker: hold a PermissionRequest, decide, expire, release (§7.4; imports `event` only)
│   ├── steer/              # note queue, pause flags, delivery
│   ├── pipeline/           # ingest queue, dispatcher, one goroutine per session: enrich → redact → append → project → publish (§6)
│   ├── hub/                # SSE fan-out: per-session client sets, 256-frame buffers, eviction (§6, ADR-048)
│   ├── api/                # handlers, auth, CSP, Origin/Host checks; replay mode (`replay.go`, §8, ADR-058)
│   ├── export/             # HTML export, redaction
│   ├── redact/             # secret masking before append and publish (rule table, fixed mask, fail closed)
│   └── web/                # go:embed of the UI bundle; static-file handler with CSP headers
│       └── bundle/
│           ├── placeholder/  # committed page, served when no web build was staged
│           ├── dist/         # copy of web/dist made by the web build (git-ignored)
│           └── export/       # export page template: committed script-free placeholder/, built dist/ (git-ignored; ADR-061)
├── web/                    # Preact + TypeScript + Vite source (pnpm)
│   ├── src/                # shell, components, theme, i18n, generated tokens.css (§12)
│   ├── tokens/tokens.json  # design-token source of truth
│   ├── scripts/            # token generator, lint, dist check, embed staging, export page build (Node, no deps)
│   ├── public/fonts/       # self-hosted Inter and JetBrains Mono, with OFL texts
│   └── e2e/                # Playwright + axe browser checks (dev-only)
├── npm/                    # the `@santekno/specwave` launcher package (ADR-046)
│   ├── bin/specwave.js     # entry: runs the verified binary, forwards arguments, stdio, signals, exit code
│   ├── lib/                # constants (name, release base), platform mapping, HTTPS download, verify/cache/exec
│   ├── checksums.json      # pins of the five binaries, written by scripts/pin-npm-checksums.sh from bin/checksums.txt
│   └── spec/               # `node --test` suite with a local HTTPS release fixture
├── scripts/
│   ├── licensecheck/       # Go-module licence check run by `make lint`; allowlist.txt holds reviewed exceptions
│   ├── releasecheck/       # Go tests for the release tooling: GoReleaser settings, name copies, pinned actions, scripts
│   ├── pin-checksums.sh    # writes bin/checksums.txt from a release's checksums.txt or asset directory
│   ├── release-version.sh  # the release version from plugin.json; tag and npm must match
│   ├── release-check.sh    # GoReleaser post hook (size, cgo, pins), asset collection, checksum and pin checks
│   ├── pin-npm-checksums.sh # writes npm/checksums.json from bin/checksums.txt (`--check`, `--strict` for the release)
│   ├── npm-package.sh      # packs the npm package from the release assets and dry-runs the publish; publishes nothing
│   ├── npm-install-test.sh # CI install test: `npx` from the packed tarball against a local HTTPS release server
│   ├── demo-check.sh       # headless demo check: `specwave demo` serves demo.expected.json and demo.events.jsonl, answers 409, writes nothing (install-test step 6)
│   ├── install.sh          # `curl | sh` installer, verifies checksums.txt (and the cosign bundle with cosign)
│   └── install-test.sh     # CI install test from the built assets
├── testdata/
│   ├── events/             # CrewEvent samples: kinds.jsonl (one per kind), compat/ (NFR-07)
│   ├── openspec/           # recorded OpenSpec CLI output <version>/cli/ (1.11.0, 1.17.0, 2.2.0); cli-fixtures.md lists the files (§7.1)
│   ├── hooks/              # README.md: fixture recording, anonymisation, `-update`
│   │   └── claude-code/<version>/*.json, golden/*.golden.json
│   ├── redact/             # synthetic hook payloads with {{PLACEHOLDER}} secrets for the redaction tests (README.md)
│   ├── transcripts/        # harness transcript fixtures for the context meter: <harness>/<version>/*.jsonl, README.md has the expected peaks (§7.3)
│   └── sessions/           # golden pairs <name>.events.jsonl + <name>.state.json (the demo's is demo.events.jsonl + demo.expected.json, raw/demo.hooks.jsonl its payloads); README.md lists the projection rules (§6)
├── assets/logo/
├── docs/
├── dist/                   # output of `make build` (git-ignored; web/dist likewise)
├── .goreleaser.yaml        # five targets, raw binaries + archives, checksums, SBOM, cosign (§14)
├── .go-version             # exact Go for CI and release builds (ADR-039)
├── .node-version           # exact Node for CI and release builds
├── go.mod
├── Makefile
├── LICENSE
└── README.md
```

Dependency rule: `adapter → event`; `enrich`, `project`, `store`, `redact` depend on `event` only; `api` composes everything. `internal/archtest`, an ordinary Go test run by `make test`, fails when a package other than `internal/api` or the `internal/adapter/` tree itself imports `internal/adapter/...`; test imports count. It needs no external lint tool because it reads `go list -deps -json`. It also fails when a package listed in `archtest.EventOnly` imports any package of this module other than `internal/event` or its own subtree (`EventOnlyViolations`; test imports count, standard library and third-party imports are not this rule's concern). `EventOnly` holds `internal/store`, `internal/project`, `internal/enrich`, and `internal/redact`, each with its subtree (`internal/project` since `add-state-projector`, `store` and `enrich` since `add-event-store`, `redact` since `add-secret-redaction`); because of this rule `internal/store` carries its own copy of the no-follow file helpers of `cmd/specwave` instead of sharing them. The same package enforces harness field isolation (TRD §9): no non-test Go file outside `internal/adapter/` (and `internal/archtest`, which holds the list) may name a Claude Code hook field in a string literal or struct tag (`archtest.ClaudeCodeFields`: `tool_use_id`, `hook_event_name`, `agent_type`, `tool_input`, …). Names that are also neutral keys are allowed: payload keys such as `session_id`, `cwd`, `prompt`, `transcript_path` (§5), and `agent_id`, the projected State's key for an agent id (§6); comments and test files are not scanned, because `cmd/specwave` and `internal/api` tests feed raw hook payloads to the forwarder.

`internal/brand` holds `Name = "specwave"` and `DirName = ".specwave"`. The binary name, the runtime directory, and user-facing messages derive from it. The Makefile's `NAME ?= specwave` is the only other build-side copy; the UI mirrors it as `NAME` in `web/src/brand.ts` (also used for the theme storage key). The plugin files carry it too, because they are shell, PowerShell, and JSON: `name=` in `bin/specwave` and `scripts/pin-checksums.sh`, `$Name` in `bin/specwave.ps1`, the launcher file names, `name` in `plugin.json` and `marketplace.json`, the `skills/specwave/` directory and its `name:`, and the `bin/specwave` path in `hooks/hooks.json`. `TestLauncherConstants`, the manifest tests, and the `hooks.json` contract tests in `internal/adapter/claudecode/plugin` fail when any of them differs from `brand.Name`. Rename all of them together (§14).

`go:embed` cannot reach `../../web/dist`, so `pnpm --dir web build` copies `web/dist` into `internal/web/bundle/dist` (`web/scripts/stage-embed.mjs`). `internal/web` embeds `all:bundle` and serves `bundle/dist` when it holds an `index.html`, otherwise the committed `bundle/placeholder`, so `go build` and `go test ./...` work on a checkout without Node or pnpm (ADR-022).

---

## 5. The CrewEvent schema

```json
{
  "v": 0,
  "id": "01JDK3W8Q2M7X4T9B6N5R0C1ZA",
  "ts": "2026-11-28T03:14:15.926Z",
  "harness": "claude-code",
  "harness_version": "2.1.320",
  "session_id": "b1f0…",
  "change_id": "add-auth",
  "agent": {
    "id": "a1cf…",
    "type": "backend-engineer",
    "parent_id": "main",
    "parent_source": "inferred",
    "model": "claude-sonnet"
  },
  "kind": "msg.brief",
  "stage": { "id": "apply", "status": "running" },
  "payload": {},
  "raw_ref": "…/session.jsonl#L4182"
}
```

| Field | Notes |
|---|---|
| `v` | Schema version, currently `0`. Additive changes (a new field or a new kind) do not bump it. A missing `v` reads as `0`; any other value is rejected on decode (see Compatibility below). |
| `id` | ULID assigned at ingest: canonical form, 26 upper-case Crockford base32 characters. Monotonic within the process, so string order is ingest order, including events created in the same millisecond; total order within a session; used as the SSE event id. Generated in-package by `event.NewID` (ADR-019). On start the store seeds the generator with the last id of the recovered log (`event.FloorID`, or `(*Generator).Floor` on an injected generator), so new ids sort after the log even if the clock is now behind it; a floor never moves the generator backwards. |
| `harness`, `session_id`, `change_id`, `agent.id`, `agent.parent_id` | Identifiers. `Validate` requires each one that is set to match `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` (`event.MaxIdentLen` = 128) with no `..` (`event.ValidIdent`), because they name paths (`sessions/<session_id>/`) and are passed as CLI arguments (`openspec … --change <change_id>`): no path traversal, no leading `-` read as a flag. `"main"` passes. |
| `harness_version` | The harness release, when the adapter knows it; omitted otherwise. Claude Code puts no version in its hook input, so the caller passes it in `adapter.Meta.HarnessVersion` (§13, FR-14, ADR-033). |
| `ts` | Event time, RFC 3339. Claude Code payloads carry no timestamp, so its adapter uses the ingest time (`adapter.Meta.Now`). Adapters truncate it to whole milliseconds at ingest (`Truncate(time.Millisecond)`, matching `NewID`, which uses `UnixMilli`) (the resolution of the id's time part and of the browser's `Date`), so the Go and TypeScript reducers see the same value. The schema itself keeps whatever precision it is given. |
| `agent.id` | `"main"` for the orchestrator. |
| `agent.parent_source` | `explicit` (harness supplied it), `inferred` (correlator), or `unknown`. |
| `kind` | See the table below. |
| `stage` | Optional. When present, both `id` (`explore`, `propose`, `specs`, `design`, `tasks`, `apply`, `verify`, `archive`) and `status` (`queued`, `running`, `done`, `blocked`, `failed`) are required. |
| `payload` | Kind-specific raw JSON. Content fields are subject to capture and redaction settings. |
| `raw_ref` | Pointer to the original record for debugging; never dereferenced by the UI. The Claude Code adapter writes `hook:<event>#<first 16 hex digits of the body's HMAC-SHA-256 under the store's hash key>` (`hook:<event>` with no digest when it has no key; `hook:unknown…` when the event name is missing or not ASCII letters and digits); the body itself is kept only in `note` events. |

### Event kinds

| Kind | Emitted when | Key payload |
|---|---|---|
| `session.start`, `session.end` | Session lifecycle | `cwd`, `permission_mode`, `source`, `transcript_path`, `model` (start); `cwd`, `reason` (end) |
| `stage.enter`, `stage.exit` | A change enters or leaves a stage | `source`: `skill`, `bash`, `cli`; for `skill` and `bash` also `signal` (the skill name, or `openspec <sub-command>`) and `trigger_id` (id of the event that caused it); never command or argument text (§7.1) |
| `change.sync` | OpenSpec reconciliation result | `source: "cli"`; with a `change_id`: `schema`, `completedTasks`, `totalTasks`, `status` (the `openspec list --json` word, a string), `artifacts` (`id`, `status`, `requires`, `missingDeps`), `stages` (stage id to status), `archived`; with none: `openspec` (`state`, `reason`, `version`, `notice`, §7.1) |
| `agent.spawn`, `agent.stop` | Sub-agent lifecycle | `cwd` (the sub-agent's working directory, a worktree for an `isolation: "worktree"` agent, FR-75), `transcript_path`; on stop also `exit` (`done`), `resumed`, `background_count`, `workflow_task_ids`, `text`; `workflow_run_id` and `workflow_link` (`explicit` or `inferred`) when the agent belongs to a workflow run (§7.2) |
| `msg.brief`, `msg.report`, `msg.relay`, `msg.followup`, `msg.resume`, `msg.error` | Inter-agent messages, derived by the correlator (§7.2) | `from`, `to`, `text` (capture off: `text_hash`, `text_len`; a text cut by the adapter or the correlator's text cap, §7.2: `text_truncated` with `text_len`), `call_id`; relay adds `via` |
| `tool.pre`, `tool.post`, `tool.fail` | Tool calls | `tool`, `call_id`, `cwd` (the calling agent's working directory, FR-75), `summary`, `input`; post adds `output`, `duration_ms`; fail adds `error`, `interrupted`, `duration_ms`. Agent tool: `child_type`, `background`, `prompt`, `prompt_hash`, `prompt_len`; post adds `child_id`, `status` |
| `workflow.run` | A harness workflow run (FR-36, ADR-059): launched by the `Workflow` tool, then its status changes. The adapter writes it beside the `tool.post` of a `Workflow` call; the correlator derives the later `done`, `failed`, and `unknown` (§7.2) | `run_id` and `status` (`launched`, `running`, `done`, `failed`, `unknown`), both required and checked by `Validate`; `task_id`, `call_id`, `name`, `summary` (capture on only), `error` (a content key), `script_path` (metadata, never read) |
| `task.created`, `task.completed` | Harness task list | `task_id`, `subject`, `text` |
| `approval.request`, `approval.decision` | Permission flow | `request_id`, `tool`, `summary`, `command`, `input` (request); `outcome` (`allow`, `deny`, `expired`, `released`), `by`, `duration_ms` (decision; §7.4) |
| `steer.queued`, `steer.delivered`, `steer.expired`, `steer.withdrawn` | Steering notes | `note_id`; queued adds `text` (capture off: `text_len` and a keyed `text_hash`); delivered adds `via` (`tool.pre`, `tool.post`, `agent.stop`) and, only when another agent's hook carried it, `to`; expired adds `via` (`agent.stop`, `session.end`), absent for a note found queued after a restart (§7.5) |
| `agent.pause`, `agent.resume` | Soft pause | `reason`: `user` (the token holder paused or resumed), `expired` (the pause lifted after `interaction.pause_max_seconds`, or a reopened session's log showed a pause a restart had cleared, §7.5) |
| `worktree.create`, `worktree.remove` | Worktree lifecycle. The Claude Code plugin registers no `WorktreeCreate`/`WorktreeRemove` hook (ADR-030), so in v0.1 no Claude Code hook produces these; Claude Code worktree labels come from `cwd` (§6). The projector honours them for any producer (`add-worktree-labels`) | `path`, `branch` |
| `usage.tokens` | Transcript metering (§7.3) | `context_tokens`, `peak_context_tokens`, `window` (absent for an unknown model); or, when the meter is unavailable, `unavailable: true` and `reason` (`no_path`, `unsafe_path`, `missing`, `read_error`, `version`, `limit`) with no numbers (FR-52, ADR-044) |
| `note` | Harness events with no v0 kind, unknown events, and ingest problems | `type` (always), then per type (below) |

The 31 kinds above are the v0 set, exported as `Kind` constants with `event.Kinds()` (table order) and `event.Known(k)`. The set is closed for producers and open for readers: `Validate` rejects any other kind, so a producer must send what it cannot map as `note` with the raw input in its payload (FR-13; with capture off, its hash, length, and key names, below), while `Decode` keeps an unknown kind as it is. Adding a kind is additive and does not bump `v`.

### Payload keys

Payload keys are harness-neutral: no harness field name reaches a payload (§4, TRD §9). The Claude Code adapter (`internal/adapter/claudecode`, `add-claude-code-adapter`) writes the keys in the table above and these rules:

- **Absent, not empty.** A key the harness did not send is left out, never written as `""` or `null`.
- **Content keys and hashes.** `input`, `output`, `raw` (JSON values) and `error`, `prompt`, `command`, `subject`, `text`, `args`, `raw_text` (strings) hold content. `K_hash` is lower-case hex HMAC-SHA-256 under the store's per-store hash key (§9) of the UTF-8 bytes, or of the compact form (`json.Compact`, escapes as the harness wrote them) for JSON values; `K_len` is the byte length of the same bytes. Hashes are only compared for equality inside one store (correlation), so they are keyed: a stored hash cannot be checked against a guessed prompt without the key. With no key the adapter writes no `K_hash` at all, never an unkeyed hash. `prompt_hash` and `prompt_len` are written whatever the capture setting, so correlation by prompt works with capture off (§7.2).
- **Capture on.** A content value whose JSON-encoded form (escaping included) fits in 64 KiB (`claudecode.MaxContent`) is kept. A longer string is cut to fit on a character boundary; a longer JSON value is dropped; either way `K_truncated: true` is set with `K_hash` and `K_len` of the whole value. `input`, `output`, and `raw` always carry `K_hash` and `K_len`. A payload holds only a few content keys, so an event line stays far below the store's 2 MiB line cap even for a 1 MiB hook body of `<` (which would encode to 6 MiB).
- **Capture off** (`store.capture_content: false`). Every content key `K` becomes `K_hash` and `K_len` only. The generic rule also covers notes: `unknown_event` and `invalid_identifier` keep `raw_hash`, `raw_len`, and the top-level key names that are identifier-shaped (`ValidIdent`; the others are only counted in `keys_omitted`, since a key name can carry content); `decode_error` keeps `raw_hash` and `raw_len` over the raw body bytes and drops `raw_text`; `task_notification` keeps `call_id` only when it is a short identifier-like token and `status` only from a fixed set (`completed`, `failed`, `killed`, `cancelled`, `running`, `pending`, `async_launched`, the same set used for the Agent tool's `status`).
- **Redaction** (`internal/redact`, SEC-06, §11). Every string of a payload and of `Extra`, object keys included, has secrets replaced by the fixed text `[redacted]` before the event is appended or published (§6). Three payload keys are not masked: `cwd`, `transcript_path`, and `child_id` are harness-generated paths and ids that the adapter has already checked (clean absolute paths, `ValidIdent`), and correlation (§7.2) and the transcript tailer (§7.3) need them verbatim. `child_type` is masked like any other string, with capture on and off, because it is the `subagent_type` the model writes into the Agent call. Envelope fields (`session_id`, `agent`, `harness`, `harness_version`, `change_id`, `stage`) are not masked either: they are identifiers checked at ingest (`Validate`), not content. The one exception in kind is `change_id` on a stage event the detector derives (§7.1): it can come from a command or a skill argument, and a text that matches `^[a-z0-9]+(-[a-z0-9]+)*$` and `event.ValidIdent` can still be a secret (a Slack `xoxb-` token, a Databricks `dapi` plus 32 hex digits, a GitLab `glpat-` token and an `sk-` key all do). The detector therefore derives it only when it matches that pattern (at most 128 bytes) and the redactor would mask nothing in it (`stage.Options.Secret`, which `internal/api` sets to the redactor's own rule set); an id the redactor would mask is dropped and the event carries no change (it is also not requested, learned, or written anywhere else). `redacted` is the number of masked spans in the event (overlapping matches count once), present only when at least 1; it never says what was masked or which rule matched, and a second pass adds nothing. `redaction_failed: true` marks an event whose masking failed: its content keys were reduced to `K_hash` and `K_len`, `summary` and `Extra` were dropped, and other strings survive only for identifier-shaped `type`, `tool`, `call_id`, `request_id`, `task_id`, `child_id`, `child_type`, `status`, `exit`, `outcome`, `field`, `event`, `category`, `skill`, `source`. The content keys are declared once in `internal/event` (`ContentKeys`, plus `DerivedContentKeys` for `summary`), and the two key names as `event.PayloadRedacted` and `event.PayloadRedactionFailed`.
- **Short metadata** (`agent.type`, `agent.model`, `tool`, `call_id`, `task_id`, `skill`, `category`, the unknown `event` name, key names) has control characters removed and is cut to 128 characters (`event.MaxIdentLen`).
- **Paths.** `cwd` is kept only when absolute and clean (`filepath.Clean(p) == p`, at most 4096 bytes). `transcript_path` additionally needs a `.jsonl` suffix, and a sub-agent's the shape `<session>/subagents/agent-<id>.jsonl`, or for a workflow agent `<session>/subagents/workflows/<runId>/agent-<id>.jsonl`, for its own session and agent id; a path that fails is dropped and the payload gets `transcript_rejected: true`. This is a shape check only: the transcript tailer must still confine its own reads (§7.3).
- **`summary`** is the first non-empty line of the first string among the tool input's `command`, `file_path`, `notebook_path`, `url`, `pattern`, `path`, `query`, `description` (Agent tool: `description`, `subagent_type`), control characters removed, at most 200 characters, else the tool name. With capture off it is the tool name.
- **`call_id`** is the harness's id for one tool call; `child_type` and `child_id` name the sub-agent an Agent call starts (its type, and on `tool.post` its agent id); both are kept only when identifier-shaped (`ValidIdent`). Redaction masks a secret-shaped `child_type` (the model writes it) and never touches `child_id` (the harness generates it). `background` is `true` for a background Agent call, whose `tool.post` arrives at once with `status: "async_launched"`.
- **`request_id`** on `approval.request` is the event's own id: Claude Code sends no tool-call id on a permission request.
- **`agent.model`** is set on `session.start` from the harness's model, when it sends one.
- **`resumed`** is `true` when the agent was kept running by a `decision: "block"` reply; `background_count` is the number of background tasks still running when the agent stopped.

`note` payload types (the Claude Code adapter's `Note*` constants, then the five that `internal/api` and `internal/pipeline` record, from `add-hook-ingest`, then the correlator's `spawn_unmatched`, from `add-parent-correlation`):

| `type` | From | Other keys |
|---|---|---|
| `user_prompt` | `UserPromptSubmit` typed by the user | `prompt`, `prompt_hash`, `prompt_len` |
| `task_notification` | `UserPromptSubmit` whose prompt starts (after leading whitespace) with `<task-notification>`: a background agent's result, never user input, whatever follows. `<result>` runs from its first opening tag to its last closing tag, so a report that quotes `</task-notification>` stays intact. Ids, status, and summary are read only from the text around that result; if that outer text holds another task-notification tag, none of them is read | `call_id`, `child_id`, `status`, `summary` (capture on only), `text`; capture off as above |
| `skill` | `UserPromptExpansion` (slash command or skill) | `skill`, `expansion`, `source`, `args`, `prompt`, `prompt_hash`, `prompt_len` |
| `turn_end` | `Stop` (the orchestrator ended its turn) | `resumed`, `background_count`, `workflow_task_ids`, `text` |
| `notification` | `Notification` | `category`, `text` |
| `version_warning` | `session.start` with `harness_version` below the minimum (FR-14) | `harness_version`, `min_version` |
| `unmapped_skill` | The stage detector (§7.1) saw an `openspec` or `openspec-*` skill that maps to no stage; once per session and name, only when the name is a `ValidIdent` identifier, stored as written (not lower-cased) | `skill`, `trigger_id` |
| `unknown_event` | A hook event outside FR-10 (FR-13), including `WorktreeCreate`/`WorktreeRemove`, which the plugin never registers (ADR-030) | `event`, `raw_hash`, `raw_len`; with capture on `raw` (or `raw_truncated` above 64 KiB); with capture off `keys` (sorted identifier-shaped top-level key names, at most 64) and `keys_omitted` (how many others) |
| `invalid_identifier` | `session_id` or `agent_id` fails `ValidIdent`, `agent_id` is `"main"`, or a sub-agent event has no `agent_id`; attributed to `main`, with `session_id` `unknown` when the session id is unusable | `field`, `event`, and the raw payload as for `unknown_event` |
| `decode_error` | A body that is not a JSON object (FR-13) | `error`, `raw_hash` and `raw_len` over the raw body bytes; with capture on `raw_text` (cut to 64 KiB encoded, `raw_truncated` when cut); with capture off no `raw_text` |
| `invalid_event` | Final guard: an event that failed `Validate` (none should) is replaced by this note | `error` |
| `queue_full` | The ingest queue was full and events were dropped (§6); at most one per session per second | `dropped` (since the last note), `dropped_total` |
| `pipeline_error` | A pipeline stage, the adapter, a responder, or the handler panicked or failed; the event or hook is answered fail-open | `stage` (`hook`, `normalize`, `respond`, `enrich`, `redact`, `append`, `project`, `publish`: every pipeline stage that panics records one); `count` for pipeline stages (panics of that stage for one event, or while one session open recovered its log, share one note); `responder` (index) for `respond`; `enricher` (index) and `factory: true` for an enricher factory; never the panic value |
| `hook_oversize` | A hook body over 1 MiB (SEC-04) | `limit` |
| `unknown_harness` | `{harness}` names no registered adapter | `raw_len` |
| `response_rejected` | A responder's body was not a contract shape for the event; `{}` (empty for `PermissionRequest`) was sent instead (§8) | `event`, `responder` |
| `spawn_unmatched` | Not the adapter: the correlator (§7.2), for a spawn call that no sub-agent matched within 60 s | `call_id`, `child_type` |

These four Claude Code events have no v0 kind and become typed notes rather than new kinds (ADR-032): `UserPromptSubmit`, `UserPromptExpansion`, `Stop`, `Notification`. `add-stage-detection` reads the `skill` note; `add-state-projector` and `add-message-stream` decide how notes show.

**Payload keys the projector reads (`add-state-projector`).** `internal/project` reads a payload as a JSON object by exact key; a member that is absent or not a JSON string reads as `""`, a string is cut to its §6 limit (2,000 code points for content, 256 for identifiers), and a payload that is missing or not an object reads as empty (§6). It reads `session.start` `cwd`, `permission_mode`; `session.end` `reason`; `agent.stop` `exit`; `tool.*` `call_id`, and on `tool.pre` `summary`, `tool`; `approval.request` `request_id`, `tool`, `command`, `summary`; `approval.decision` `request_id`, `outcome`, `by`; `msg.*` `from`, `to`, `via`, `text`. Two of these were not specified by the table above when the projector shipped, so the adapter must produce them as follows (spec gaps, recorded 2026-11-28):

- **`agent.stop` `exit`.** The projector marks the agent `failed` only when `exit` is exactly `"error"` or `"failed"` (case-sensitive), and `done` for any other value or none. An adapter that cannot tell a failure from a normal end sends neither word.
- **`tool.pre`, `tool.post`, `tool.fail` `call_id`.** The harness's id for one tool call, the same value on the call's `tool.pre` and on its `tool.post` or `tool.fail`. The projector clears an agent's activity only on the end event of the call that set it; an empty `call_id` on either side matches any call.

The Claude Code adapter (`add-claude-code-adapter`) meets both: its `agent.stop` always carries `exit: "done"`, since `SubagentStop` reports no failure, and `tool.pre`, `tool.post`, and `tool.fail` carry the harness's tool-call id as `call_id`. A tool event without one has no `call_id` and so matches any call.

**Mapping to OpenTelemetry GenAI.** `agent.id` → `gen_ai.agent.id`, `agent.type` → `gen_ai.agent.name`, `agent.spawn`/`agent.stop` → an `invoke_agent` span. The mapping is kept in `internal/event/otel.go` so an exporter can be added without touching the schema.

### Go types

```go
package event

type Kind string

type Event struct {
    V              int             `json:"v"`
    ID             string          `json:"id"`
    TS             time.Time       `json:"ts"`
    Harness        string          `json:"harness"`
    HarnessVersion string          `json:"harness_version,omitempty"`
    SessionID      string          `json:"session_id"`
    ChangeID       string          `json:"change_id,omitempty"`
    Agent          Agent           `json:"agent"`
    Kind           Kind            `json:"kind"`
    Stage          *Stage          `json:"stage,omitempty"`
    Payload        json.RawMessage `json:"payload,omitempty"`
    RawRef         string          `json:"raw_ref,omitempty"`

    // Unknown top-level fields from a newer writer, keyed by JSON name.
    Extra map[string]json.RawMessage `json:"-"`
}

type Agent struct {
    ID           string `json:"id"`
    Type         string `json:"type,omitempty"`
    ParentID     string `json:"parent_id,omitempty"`
    ParentSource string `json:"parent_source,omitempty"`
    Model        string `json:"model,omitempty"`
}

type Stage struct {
    ID     string `json:"id"`
    Status string `json:"status"`
}

const SchemaVersion = 0
const MaxIdentLen = 128

var ErrUnsupportedVersion error // matched by Decode's error for any v but 0

func Decode(data []byte) (Event, error)    // read one log line; never calls Validate
func (e Event) MarshalJSON() ([]byte, error) // always the canonical form (below)
func (e Event) Validate() error            // producer-side check at ingest; *ValidationError
func ValidIdent(s string) bool             // identifier rule for harness, session_id, change_id, agent ids
func ValidID(s string) bool                // canonical ULID

func NewID() string                        // monotonic ULID from the process-wide generator
func FloorID(id string) error              // later NewID ids sort after id; ErrFloorAhead if id is > MaxFloorAhead (24 h) ahead of the clock
// The generator saturates at the maximum ULID instead of wrapping, so ids never sort backwards.
func NewGenerator(now func() time.Time, entropy io.Reader) *Generator
func (g *Generator) New() string
func (g *Generator) Floor(id string) error
```

`internal/event` imports only the standard library and no other repository package.

### Compatibility (NFR-07)

Readers and producers apply different rules (ADR-020):

- **`Decode` (readers: store replay, export, tests).** Unknown top-level fields go into `Extra` and are written back on encode after the known fields, sorted by key. Unknown fields inside `payload` survive because `payload` stays raw JSON. Unknown fields nested inside `agent` or `stage` are not preserved. An unknown kind is kept as it is; treating it as a `note` is the consumer's job (the projector, `add-state-projector`, checks `event.Known`). A valid JSON event whose `v` is not `0` returns an error matching `event.ErrUnsupportedVersion` and a zero `Event`, even when the rest of it has a shape v0 cannot read; a line that is not valid JSON is a plain decode error whatever its `v`. Field names match case-insensitively, as in `encoding/json` (when a line has both `kind` and `Kind`, the last wins). `Decode` reads all of its input, so callers reading a log cap the line length first (the store's `MaxLineBytes`, 2 MiB: the 1 MiB hook body limit of SEC-04 plus a 1 MiB margin, §9). `Decode` does not call `Validate`. `FuzzDecode` covers it.
- **`Validate` (producers: adapters and enrichers at ingest).** Returns a `*ValidationError` listing every failing field by JSON path, not only the first: `v` is `0`; `id` is a canonical ULID; `ts`, `harness`, `session_id`, `agent.id` and `kind` are set; `harness`, `session_id`, `change_id`, `agent.id` and `agent.parent_id`, when set, pass `ValidIdent`; `kind` is a v0 kind; `agent.parent_source` and `stage` values are from their enums; `payload`, when present, and every `Extra` value are valid JSON; no `Extra` key case-folds to a known field name (a reader would merge it into that field). A failing `Extra` key is reported as `extra["<key>"]` (Go-quoted), so a key cannot inject a log line or pose as a known field.
- **Canonical raw form.** After `Decode`, `payload` and each `Extra` value are held in the form `json.Marshal` writes: compacted, with `<`, `>`, `&`, U+2028 and U+2029 inside strings escaped. `MarshalJSON` always writes that form, whichever encoder calls it (including one with `SetEscapeHTML(false)`), and skips `Extra` keys that case-fold to a known field. Decode, encode, decode is therefore field-for-field equal whatever whitespace the writer used, but the bytes may differ from the input line. Golden and fixture tests compare parsed JSON, not raw bytes.

Samples live in `testdata/events/`: `kinds.jsonl` holds one valid event per kind; `compat/` holds older-writer lines (optional fields missing), newer-writer lines (extra fields, unknown kinds), non-compact lines, and `v: 1` lines.

---

## 6. Event pipeline

```mermaid
flowchart LR
  A["POST /v1/hooks"] --> B["Adapter<br/>decode + normalize"]
  B --> C{PermissionRequest?}
  C -- no --> D[enqueue]
  C -- yes --> H["Approval broker<br/>hold"]
  B --> Q["Steer queue lookup<br/>by agent_id"]
  Q -. note or pause in the response .-> A
  D --> E[Enrichers]
  E --> R["Redact<br/>mask secrets"]
  R --> F["Store<br/>append + fsync batch"]
  F --> G[Projector]
  G --> I[SSE hub]
  H --> D
```

### Concurrency model

- **Handlers** decode, normalize, and push onto a bounded channel (capacity 4,096), then respond. This keeps hook acknowledgement inside NFR-01. The response is written before the event is appended, so an event still in the queue when the process is killed is lost (ADR-041, TRD FR-11). `internal/pipeline` holds the queue: one dispatcher routes it by `session_id` to the session goroutines (inbox 1,024 each, at most 256 live sessions, the least recently used closed, after it drained, before the new one starts, and reopened with recovery on its next event). `Pipeline.Submit` is also how the broker, the steering queue, and I/O enrichers feed events in.
- **One pipeline goroutine per session** drains the channel in order: enrich → redact → append → project → publish. A single writer means the projector needs no locks and ordering is trivially total. Redaction (`redact.Redactor.Event`, §11, built once per store with the store's hash key and passed to the pipeline as `pipeline.RedactFunc`) runs on every event, adapter output and enricher output alike, after the hook response is written, so its cost never reaches NFR-01; the store and the hub only ever see the masked event, and a masking failure is counted (`Stats.RedactionFailed`) and stored in its fail-closed form. An event whose id is not greater than the last one appended (two hooks normalized concurrently) gets a fresh `event.NewID`, before the enrichers see it (so a derived event's `raw_ref` `event:<id>` and the stage detector's `trigger_id` name the logged id, §7.1, §7.2) and again before each append, so log order, the projection cursor, and SSE ids always increase together; a payload `request_id` keeps the birth id. An event whose line would exceed the store's 2 MiB gets its largest payload values replaced by `K_truncated: true` first (`pipeline.Fit`). Each stage runs under `recover`; a panic becomes a `pipeline_error` note (one per stage per event, with a `count`, §5). Enrichers are built per session (`pipeline.Enricher`; `internal/api` runs the stage detector first, then the parent correlator, so the change ids the detector's stage events carry reach the correlator's run groups, §7.1, §7.2; the transcript tailer observes after append, §7.3), the hub implements `pipeline.Publisher` (event plus its canonical line), and `Pipeline.State` clones a session's State on its goroutine (ADR-041).
- **The store** writes each event as one line in a single `write` when the pipeline appends it, so a process crash loses nothing that `Append` accepted, and makes it durable within 100 ms or as soon as 256 events are pending, whichever comes first. fsync runs on a per-session flusher goroutine, never under the append lock, so `Append` never waits for the disk (§9, ADR-035). The store happens before the projector: an event is projected and published only after it is in the log.
- **Recovery at start** goes through the same order. `store.OpenSessionFunc` streams each recovered event, in log order, to a callback (the projector's `Apply`) while it reads, so the log is never held in memory whole (NFR-02, ADR-036). The collecting `OpenSession` exists for tests only. A session goroutine recovers its log before its first new event, whatever kind that is (no `session.start` is assumed), and `serve` warms the most recently active session at start.
- **The hub** gives each SSE client a buffered channel (256). A client that falls behind is disconnected, never waited for, and resumes from the log with `Last-Event-ID` on reconnect (it is told to refetch `/v1/state` with a `resync` message only when more than 10,000 events are missing, its id is neither in the log nor the in-memory cursor of a session the store could not record, or the current session changed; §8, ADR-048), so one slow tab cannot stall the pipeline.
- **Backpressure:** if the ingest channel is full, the handler still returns 200 and records a `note` event with a drop counter: at most one `queue_full` note per session per second, with `dropped` (since the last note) and `dropped_total`, routed by the dispatcher past the full queue. Observability is best-effort; the agent is never slowed (principle 1).
- **Enrichers that do I/O** (transcript tailer, OpenSpec poller) run in their own goroutines and feed results back as ordinary events.

### Projection model

```go
package project

const MessageCapacity = 1000 // ring size; the UI shows at most 150 (FR-42)
const MaxMessageText = 2000  // code points: message text and every content string (FR-44)
const MaxIdentText = 256     // code points: every identifier-like string
const (
    MaxAgents               = 512 // "main" is always admitted beyond it
    MaxChanges              = 256
    MaxWorkflows            = 256
    MaxPendingRequests      = 256
    ResolvedRequestCapacity = 1000
)

type State struct {
    Session  Session             `json:"session"`
    Changes  map[string]*Change  `json:"changes"`
    Agents   map[string]*Agent   `json:"agents"`
    Groups   map[string]*Group   `json:"groups"`   // run groups by id (FR-32)
    Workflows map[string]*WorkflowRun `json:"workflows"` // harness workflow runs by run id (FR-36)
    Messages []Message           `json:"messages"` // ring of MessageCapacity, oldest first, newest last
    Requests map[string]*Request `json:"requests"`
    Cursor   string              `json:"cursor"`   // id of the last applied event (FR-83)
    Dropped  Dropped             `json:"dropped"`
    OpenSpec OpenSpecStatus      `json:"openspec"` // availability and version notice of the OpenSpec CLI (FR-25, FR-26)

    idx *requestIndex // pending and resolved counts; derived, never encoded
}

type OpenSpecStatus struct { // from a session-level change.sync; all "" until the first reconciliation
    State   string `json:"state"`   // available | unavailable
    Reason  string `json:"reason"`  // why unavailable: cli_missing, no_openspec_root, timeout, exit_error, bad_json, output_too_large, no_cwd, internal_error
    Version string `json:"version"` // from `openspec --version`
    Notice  string `json:"notice"`  // version_below_supported | version_above_tested | version_unknown | ""
}

type Dropped struct { // events whose new entry a cap refused (events, not distinct ids)
    Agents    int `json:"agents"`
    Changes   int `json:"changes"`
    Requests  int `json:"requests"`
    Notes     int `json:"notes"`     // steering notes refused at MaxNotesPerAgent (add-steering-queue)
    Workflows int `json:"workflows"` // new workflow runs refused at MaxWorkflows (FR-36)
}

type Session struct {
    ID             string `json:"id"`
    Harness        string `json:"harness"`
    HarnessVersion string `json:"harness_version"`
    Cwd            string `json:"cwd"`  // latest non-empty session.start cwd
    Root           string `json:"root"` // first non-empty session.start cwd, never moved: the worktree attribution root (FR-75)
    PermissionMode string `json:"permission_mode"`
    StartedAt      Time   `json:"started_at"`
    EndedAt        Time   `json:"ended_at"`   // null while the session runs
    EndReason      string `json:"end_reason"`
}

type Change struct {
    ID             string                 `json:"id"`
    Title          string                 `json:"title"`
    Order          int                    `json:"order"`  // 0-based, order of first appearance
    Stages         map[string]StageStatus `json:"stages"` // explore … archive; from change.sync and stage.*
    CompletedTasks int                    `json:"completed_tasks"`
    TotalTasks     int                    `json:"total_tasks"`
    Archived       bool                   `json:"archived"`
    Status         string                 `json:"status"` // OpenSpec CLI list word (`no-tasks`, `in-progress`, `complete`, or a later one); "" until a change.sync carries it (add-change-board)
}

type Agent struct {
    ID             string `json:"id"`
    Type           string `json:"type"`
    Model          string `json:"model"`
    ParentID       string `json:"parent_id"`
    ParentSource   string `json:"parent_source"`
    ChangeID       string `json:"change_id"`        // "" is Unassigned (FR-33)
    Status         string `json:"status"`           // queued | running | blocked | done | failed
    Activity       string `json:"activity"`         // the tool call in flight (FR-30)
    ActivityCallID string `json:"activity_call_id"` // call_id of the tool.pre that set Activity
    PeakContext    int    `json:"peak_context"`
    ContextWindow  int    `json:"context_window"`
    Worktree       string `json:"worktree"`         // the agent's git worktree, "" for none (FR-75)
    Branch         string `json:"branch"`           // its branch, "" when no event reported one
    WorktreeSource string `json:"worktree_source"`  // explicit (worktree event) | inferred (cwd) | ""
    WorktreeRemoved bool  `json:"worktree_removed"` // set by worktree.remove; path and branch stay
    Paused         bool   `json:"paused"`
    Notes          []Note `json:"notes"`
    Runs           int    `json:"runs"`             // number of agent.spawn events
    Group          string `json:"group"`            // id of its run group, "" for none (FR-32)
    WorkflowRun    string `json:"workflow_run"`     // run id of the workflow run it belongs to, "" for none (FR-37)
    WorkflowLink   string `json:"workflow_link"`    // explicit | inferred | ""
    StartedAt      Time   `json:"started_at"`
    EndedAt        Time   `json:"ended_at"`         // null until agent.stop or session.end
}

type WorkflowRun struct { // one workflow run (FR-36), drawn as one card
    RunID     string   `json:"run_id"`
    TaskID    string   `json:"task_id"`
    Name      string   `json:"name"`
    Summary   string   `json:"summary"`
    Status    string   `json:"status"`   // running | done | failed | unknown
    Error     string   `json:"error"`
    AgentID   string   `json:"agent_id"` // the agent that launched the run
    Members   []string `json:"members"`  // linked agent ids, in order of linking (FR-37)
    StartedAt Time     `json:"started_at"`
    EndedAt   Time     `json:"ended_at"` // set on done or failed; null otherwise
}

type Group struct { // one run group (FR-32), drawn as one card
    ID       string   `json:"id"`        // id of its first member, agents[0]
    ParentID string   `json:"parent_id"`
    Type     string   `json:"type"`
    ChangeID string   `json:"change_id"` // "" is Unassigned
    Agents   []string `json:"agents"`    // member agent ids, in order of joining
    Runs     int      `json:"runs"`      // sum of the members' runs
    Latest   string   `json:"latest"`    // member with the latest started_at (ties: later member)
}

type Note struct { // steer.* events (add-steering-queue), oldest first in Agent.Notes, at most 20
    ID          string `json:"id"`     // payload note_id
    Text        string `json:"text"`   // "" with capture off
    Status      string `json:"status"` // queued | delivered | expired | withdrawn
    Via         string `json:"via"`    // tool.pre | tool.post | agent.stop | session.end, "" when absent
    QueuedAt    Time   `json:"queued_at"`
    DeliveredAt Time   `json:"delivered_at"` // null unless delivered
}

type Message struct { // one msg.* event
    ID        string `json:"id"`   // event id
    Kind      string `json:"kind"` // full event kind, e.g. "msg.brief"
    From      string `json:"from"`
    To        string `json:"to"`
    Via       string `json:"via"`
    ChangeID  string `json:"change_id"` // from the event, not the agent
    Text      string `json:"text"`      // at most MaxMessageText code points
    Truncated bool   `json:"truncated"` // Text was cut
    TS        Time   `json:"ts"`
}

type Request struct { // one approval request
    ID          string `json:"id"`      // payload request_id, or the event id when empty
    AgentID     string `json:"agent_id"`
    ChangeID    string `json:"change_id"`
    Tool        string `json:"tool"`
    Command     string `json:"command"`
    Summary     string `json:"summary"` // payload summary, shown when the tool has no command (FR-63)
    Status      string `json:"status"`  // pending | resolved
    Outcome     string `json:"outcome"` // set on resolve: allow | deny | expired | released
    By          string `json:"by"`
    RequestedAt Time   `json:"requested_at"`
    DecidedAt   Time   `json:"decided_at"` // null while pending
}

type Time struct{ time.Time } // event time; JSON below

func New() State                          // empty State, maps and slices allocated
func (s State) Clone() State              // deep copy
func Apply(s State, e event.Event) State  // fold one event; pure, never fails
func Fold(events []event.Event) State     // Apply in order from New()
```

**Purity.** `project.Apply(state, event) state` is a pure function: the result depends only on its two arguments. It reads no clock, does no I/O, uses no randomness, and takes every time from `event.ts`. `TestProjectorIsPure` parses the package's non-test files and fails on any import other than `encoding/json`, `time`, and `internal/event`, and on each of these: a dot or blank import; a reference to the clock or a timer (`time.Now`, `Since`, `Until`, `Sleep`, `After`, `Tick`, `NewTimer`, `NewTicker`, `AfterFunc`); a reference to the local time zone (`time.LoadLocation`, `LoadLocationFromTZData`, `time.Local`, and any `.Local` selector, whether a call `t.Local()`, a method value `t.Local`, or a method expression `time.Time.Local`); a reference to the id generator (`event.NewID`, `FloorID`, `NewGenerator`); a `go` statement, a `select`, or a channel type. `TestPurityCheckerFindsViolations` proves each check fires. `internal/archtest` separately fails on any import of a module package other than `internal/event` (§4). `Apply` never fails; a zero `State` is valid input.

**Ownership.** For speed, `Apply` may modify the maps and slices reachable from the state it is given, so the caller owns that value and must not use it afterwards. The pipeline goroutine is the only caller in live mode and keeps one `State` per session. Anything that must keep a snapshot while the pipeline folds on clones it first: `GET /v1/state` must serve a `Clone` (§8, `add-state-stream-api`), and replay or export fold their own copy with `Fold`.

**Bounds.** State stays bounded whatever the log holds, so a hostile or corrupt log cannot grow it.

- **String limits, in Unicode code points.** Content strings are cut to `MaxMessageText` (2,000): `session.cwd`, `session.root`, `agent.activity` (from `summary` or `tool`), `request.tool`, `request.command`, `message.text` (the only one flagged with `truncated`). Identifier strings are cut to `MaxIdentText` (256): the event `id` (so `cursor` and `message.id`), `session_id`, `harness`, `harness_version`, `change_id`, `agent.id`, `type`, `model`, `parent_id`, `parent_source`, and the payload `permission_mode`, `reason` (→ `end_reason`), `call_id`, `request_id`, `outcome`, `by`, `from`, `to`, `via`, and the four members of a `change.sync` `openspec` object, and a change's `status`. Envelope identifiers and `ts` are cut to their stored form before any rule runs, so the cut value is the map key and two ids equal after the cut are one entry; payload identifiers are cut when read, before they are compared or used as a key. A cut string is a copy, never a substring of the input, so a projected field never keeps a whole payload (up to the 1 MiB hook limit) in memory (`TestCutFieldsDoNotRetainInput`).
- **Caps.** At `MaxAgents` (512) a new `agent.id` creates no agent and the event's rule runs with no agent, except the orchestrator (`event.MainAgentID`, `"main"`), which is always admitted, so State holds at most 513 agents; at `MaxChanges` (256) a new `change_id` creates no change and no agent, message, or request takes that id; at `MaxPendingRequests` (256) an `approval.request` adds nothing and blocks no one; at `MaxWorkflows` (256) a `workflow.run` naming a new run id creates no run (an existing run still updates). Each refusal adds 1 to `dropped.agents`, `dropped.changes`, `dropped.requests`, or `dropped.workflows`; `dropped` counts events, not distinct ids, and is always present. Beyond `ResolvedRequestCapacity` (1,000) resolved requests, the one with the oldest `decided_at` is removed (a `null` `decided_at` is Go's zero time, year 1, so it sorts before every time except one in year 0000, which sorts before `null`), ties broken by the smaller id in code-point order, a rule computed from State alone so a reducer resynchronised from `/v1/state` removes the same one. Messages beyond 1,000 are dropped oldest first and not counted.
- **Request index.** An unexported index counts pending requests per agent and resolved requests, so the status rules are O(1). It is never encoded; `Apply` rebuilds it from `requests` when it is missing, as in a `State` decoded from JSON (`TestIndexRebuiltAfterDecode`), and `Clone` copies it.

**Dispatch.** `Apply` sets `cursor` to the event id, then, for every known kind except `note`, runs a common step and then the kind's entry in a `map[event.Kind]handler` table. Later changes add their kinds to the table with new golden sessions. A kind for which `event.Known` is false is folded as a `note`, and a `note` carries no projected state, so both move only `cursor` (NFR-07).

- **Common step.** `session.id` and `session.harness` come from the first event that has them, `session.harness_version` from the latest. A `change_id` creates the change if absent (`order` = number of changes before it), within the change cap. An `agent.id` creates the agent if absent, `queued`, with `started_at` = `ts`, within the agent cap; `type`, `model`, `parent_id`, and `parent_source` each follow the latest event that sets them, and so does `change_id` when that change is in `changes`. An agent with no change keeps `change_id: ""` (Unassigned, FR-33). `change.sync` (the OpenSpec poller's result, not agent activity) skips the agent part: it creates no agent and sets no agent field. No field ever names a change that is not in `changes`.
- **Agent status (FR-34).** A *live* agent is `blocked` while any `requests[*]` with its `agent_id` is `pending`, and `running` otherwise. `session.start` and `agent.spawn` make their agent live; `tool.*` make a `queued` agent live; an accepted `approval.request` sets `blocked`; `approval.decision` (any outcome) makes a `blocked` agent live again, so it stays `blocked` while another request is pending. `agent.stop` sets `failed` when payload `exit` is exactly `"error"` or `"failed"`, else `done` (§5). `session.end` sets its own agent `done` unless it is `failed`, and leaves other agents as they are. `runs` counts `agent.spawn` events; a respawn resets `started_at` and clears `ended_at`. No rule sets `running` or `queued` over a pending request, and there is no timeout: a request left pending by a server restart stays pending until the approval broker logs its decision (§7.4).
- **Run groups (FR-32).** After the kind's rule, the event's agent is placed in its run group. A sub-agent is groupable when it is not `main` and has a `parent_id` and a `type`; its key is its current (`parent_id`, `type`, `change_id`), the run-grouping key of §7.2. A groupable agent whose current group has its key stays (an `agent.spawn` recounts the group); otherwise it leaves its group (an empty group is deleted, and a group whose first member left takes the next member's id) and joins the group with its key, or a new one with its own id. `runs` is the members' sum and `latest` the member with the latest `started_at`. A corrected parent link or a later change assignment therefore moves an agent. Claude Code starts each run of a role as a new agent id, so three sequential `reviewer` runs are three agents with `runs: 1` and one group with `runs: 3`; a resume under the same id adds to both. Parallel runs of one role share a group too, so the card shows each member's status. Groups are bounded by the agent cap. `testdata/sessions/README.md` has the exact rule; `run-groups` is its golden.
- **Workflow runs (FR-36, FR-37, ADR-059).** `workflow.run` creates or updates `workflows[run_id]`; its `status` moves only on a `workflow.run` event (`launched` and `running` read as `running`; `done` and `failed` set `ended_at`; `unknown` may later become `done` or `failed`), and `session.end` turns a `running` run into `unknown`, never `done` from time. `agent.spawn` and `agent.stop` carrying `workflow_run_id` and `workflow_link` put the agent in the run's `members` and set `agent.workflow_run` and `agent.workflow_link`; an `explicit` link is never replaced by an `inferred` one, and a link naming a run the state does not hold is ignored. A member stays in its ordinary run group (FR-32); the canvas draws it under the run instead (§12). Runs are bounded by `MaxWorkflows` (256, `dropped.workflows`). `testdata/sessions/README.md` has the exact rule; the five `workflow-*` sessions are its goldens.
- **Worktrees (FR-75, `internal/project/worktree.go`, `add-worktree-labels`).** `worktree.create` with a payload `path` sets the event's agent's `worktree` and `branch` (source `explicit`); `worktree.remove` marks every agent whose `worktree` is the payload `path` (else the event's agent's own) `worktree_removed`, keeping path and branch. `agent.spawn`, `agent.stop` and `tool.*` with a payload `cwd`, once `session.root` is known (the first non-empty `session.start` `cwd`; a resumed or compacted session reports the directory it is in now, a subdirectory or a worktree, as `cwd`, which never moves the root), apply to an agent whose worktree is not explicit: a `cwd` outside the root is the worktree; inside it, only the `<name>` directory below a `.worktrees` element or a `.claude/worktrees` pair (where Claude Code puts the worktrees of `isolation: "worktree"` agents, recorded on 2.1.334) is one; the root and any other directory inside it clear an inferred worktree. A directory outside the root reached by a plain `cd` (an `--add-dir` directory, `/tmp`) is labelled too: without `git` it cannot be told from a worktree. Strings only (`/` and `\` separate, exact comparison), no file system or `git`. An inferred worktree has no branch: no Claude Code hook reports one (RESEARCH §5.1). Exact rule: `testdata/sessions/README.md`.
- **Usage (FR-50, FR-52).** `usage.tokens` with payload `unavailable` `true` sets the agent's `peak_context` and `context_window` to 0 (meter hidden). Otherwise, when the count `peak_context_tokens` is at least 1, `peak_context` is it and `context_window` is the count `window` (0 when absent or invalid, so no denominator); the latest event wins. A count is a JSON number that is a whole number from 0 to 2^53 − 1; anything else is ignored. `testdata/sessions/README.md` has the exact rule; `context-meter` is its golden.
- **Activity (FR-30).** `tool.pre` sets `activity` to payload `summary`, or `tool` when `summary` is empty, and `activity_call_id` to its `call_id`. `tool.post` and `tool.fail` clear both only when their `call_id` matches, or either side has none, so the end of an older parallel call does not clear a newer one. `agent.spawn`, `agent.stop`, and `session.end` clear activity.
- **Requests.** `approval.request` keys the request by payload `request_id`, or the event id when that is empty. While a request with that id is pending, a repeat is ignored: the first request wins, its tool, command, and summary never change, and the repeating agent is not blocked. A repeat after the request was resolved replaces the resolved one, whichever agent sends it. `approval.decision` resolves only a pending request; a decision for an unknown or already resolved id changes nothing, so the first decision wins. `outcome` and `by` are kept as text and never interpreted (`"Allow please"` is not `allow`); the projector shows what the broker logged and decides nothing (SEC-07).
- **Messages (FR-44).** Each `msg.*` event appends a `Message`; `text` is cut to the first `MaxMessageText` Unicode code points (not bytes, not UTF-16 units; `Array.from(text)` in TypeScript) and `truncated` is `true` only when cut. The ring keeps the newest `MessageCapacity` messages, oldest first. The full text stays in the log.
- **OpenSpec sync (FR-22 to FR-26, `internal/project/sync.go`).** `change.sync` reads each member only when valid and ignores the rest. `openspec`, when a JSON object, replaces `State.openspec` whole (`state`, `reason`, `version`, `notice`, each a string cut to 256 code points; a non-object is ignored). On the event's change (one already in `changes`, never created by the event beyond the common step), `completedTasks` and `totalTasks` set `completed_tasks` and `total_tasks` when a JSON number that is an integer from 0 to 1,000,000; `status` sets `status` only when a JSON string (cut to 256 code points; null, numbers, arrays, objects, and booleans leave it; `""` clears it; add-change-board, additive, an older log reads `""`); `stages` sets each of the eight stage ids whose value is one of the five statuses (read by name, never by iterating the payload); `archived` sets `archived`, and `true` also sets stage `archive` to `done` (`false` leaves the stage). The artifact graph in the payload stays in the log only.
- **Precedence of CLI over inference (FR-22).** `stage.enter` and `stage.exit` are inferred (skills and `openspec` commands, §7.1) and need a known change, stage id, and status. An inferred status replaces a stage's current one only while that is unset, `queued`, or `running`; a stage that is `done`, `blocked`, or `failed` is changed only by a later `change.sync`. A `queued` status from either source never lowers `running`, so the CLI's "not done yet" does not cancel what an agent signal showed, while its `done` and `blocked` win. The rule reads only State, so a reducer resynchronised from `/v1/state` folds the same as the live one. Orchestrator decision 2026-11-30.
- **Payload reading.** By exact key, no case folding; with duplicate keys the last wins (as `JSON.parse`); a member that is absent or not a JSON string reads as `""`.

**JSON shape.** Every field is always present: strings `""`, numbers `0`, booleans `false`, lists `[]`, maps `{}` (never `null` or omitted). A `Time` is UTC with exactly three fractional digits (`2026-11-28T03:14:15.100Z`, the form `Date.prototype.toISOString` writes; sub-millisecond digits dropped), or `null` when zero or when its UTC year is below 0 or above 9999 (which RFC 3339 and `toISOString` cannot write alike). `dropped` is always present as `{agents, changes, requests, workflows}`. Map keys are sorted by `encoding/json`. These rules make the Go and TypeScript reducers write the same document (§12).

**Golden sessions.** `testdata/sessions/<name>.events.jsonl` in, `<name>.state.json` out; 43 sessions, 25 of them generated by tests (`message-ring-overflow`, and `request-id-reuse`, `parity-hazards`, `field-limits`, `cap-agents`, `cap-changes`, `cap-requests`, `cap-notes`, `steering-notes`, `steering-pause`, `worktree-six`, `worktree-rules` in `internal/project`; the seven correlation sessions `fanout-2`, `fanout-6`, `fanout-20`, `fanout-nested`, `fanout-interleaved`, `correlate-messages`, `correlate-unmatched` in `internal/api`, from recorded hook payloads through the adapter and the correlator, §7.2; the five `workflow-one-run`, `workflow-failed-run`, `workflow-two-runs`, `workflow-beside-agent`, `workflow-no-end-signal` in `internal/api`, from the recorded `workflow-*` payloads of `spike-workflow-hooks`; and `demo`, the bundled demo session `specwave demo` serves (FR-73, ADR-064), generated by `TestDemoSession` with `-update-demo`, whose golden is `demo.expected.json`); `reconcile-basic`, `reconcile-hazards`, and `reconcile-precedence` cover `change.sync` and the precedence rule; `utf8-replacement` is hand-written because its log holds raw invalid UTF-8 bytes. `testdata/sessions/README.md` holds the format, the per-session coverage, the full rule table a port must match, and the TypeScript parity hazards (lone surrogates read as U+FFFD before cutting, code-point counting, `Object.prototype` names as ordinary keys); it is the reference for the TypeScript reducer.

**Canonical-log contract.** `event.Decode` matches top-level keys case-insensitively; the TypeScript reducer does not, so it reads only events the server encoded: SSE, `/v1/state`, and the HTML export. The export must therefore inline events re-encoded through `event.Decode` and `MarshalJSON`, never the raw `events.jsonl` lines (a requirement on `add-html-export`, §12). Every golden log is already in that form (`TestGoldenLogsAreCanonical`). Tests compare parsed JSON, never bytes, fold each session five times for byte-identical output, check that incremental `Apply` with a `Clone` per event equals `Fold` and that prefixes folded from scratch equal the live snapshots (every prefix up to 256 events, a sampled set beyond), and check each committed state against FR-83, FR-34, FR-33, FR-32, and FR-44 directly. Regenerate with `go test ./internal/project -run 'TestGeneratedSessionsUpToDate|TestGoldenSessions' -update` (generated logs first), then review the diff by hand; CI runs without `-update`. `BenchmarkFold100k` folds 100,000 events at about 1.35 µs per event on an Apple M2 Pro (2026-11-29).

---

## 7. Core algorithms

### 7.1 OpenSpec stage detection

Signals are combined in priority order; a higher-priority signal overrides a lower one.

| Priority | Signal | Example | Produces |
|---|---|---|---|
| 1 | CLI reconciliation | `openspec status --all --json` and `openspec list --json` | `change.sync`, authoritative per-artifact status and task counts |
| 2 | Skill invocation | `UserPromptExpansion` for `openspec-apply-change` (a `note` of type `skill`, §5), or a `tool.pre` with `tool: "Skill"` (`input.skill`, `input.args`; field names **[reported]**, RESEARCH §5.5) | `stage.enter apply` |
| 3 | Bash command | Bash: `openspec archive add-auth` (`tool.pre` with `tool: "Bash"` enters; the successful `tool.post` of the same `call_id` exits) | `stage.enter/exit archive` |
| 4 | Filesystem | a tracked change leaves the CLI's list and its folder is under `changes/archive/` | `change.sync` with `archived: true`, `archive` stage `done` |

**Skill names are discovered, not hard-coded.** At `session.start` the detector lists, in its own goroutine, the directory names under `<cwd>/.agents/skills`, `<cwd>/.claude/skills`, `~/.agents/skills`, and `~/.claude/skills` (symlinks count; no file is opened). The `cwd` comes from a hook payload, which needs no token, so a project root is listed only when the `cwd` is absolute, clean, not a UNC or network path, and equal to or inside the directory the server was started in (as given and with symlinks resolved) or the home directory (a file system root as either one trusts nothing); any other `cwd` is ignored and only the home roots are listed (§8). It builds the name → stage table from the entries named `openspec` or `openspec-*`, by suffix: `-explore` explore; `-propose`, `-new-change`, `-ff-change` propose; `-apply-change` apply; `-verify-change` verify; `-archive-change`, `-bulk-archive-change` archive. `-continue-change`, `-sync-specs`, `-update-change`, `-onboard`, and the 2.2 `openspec` router start no stage. Until discovery finishes, and when it finds nothing, a built-in table is used: the 13 names recorded from OpenSpec 1.17.0 and 2.2.0 (`testdata/openspec/<version>/skills/layout.json`, 2026-11-30) plus the 1.x `opsx:<verb>` commands. An `openspec-*` name in neither is noted once (`unmapped_skill`), never guessed.

**Bash commands** are read from the `tool.pre` `input.command` (the first line of `summary` when the input was too large to keep), split into shell segments (`&&`, `||`, `;`, `|`, newlines, subshells, `bash -c`) and matched against `openspec`, a path ending `openspec`, or `npx`/`pnpm`/`yarn`/`bun` running the package:

| Command | Stage event |
|---|---|
| `openspec new change <id>` | `stage.enter propose` |
| `openspec instructions <artifact> --change <id>` | `stage.enter` for `proposal`→`propose`, `specs`, `design`, `tasks`, `apply`, `archive` |
| `openspec validate [<id>]` | `stage.enter verify` (not for `--all`, `--changes`, `--specs`, `--archived`, or `--type spec`) |
| `openspec archive [<id>]` | `stage.enter archive`; `stage.exit archive` (`done`) on the successful `tool.post` |
| `openspec status`, `list`, `show`, `view` | none; a reconcile request only |

With `store.capture_content: false` the adapter keeps no command text, so no Bash signal is detected and the poll covers it; skill signals still work (only the change id from the arguments is lost). A signal for the same change and stage as the last one is recorded once. After every skill or command signal the detector adds a coalesced in-process reconcile request (`stage.Request`, not an event) for the reconciler to take.

**Artifact → stage mapping** for the default `spec-driven` schema:

| OpenSpec artifact / action | Stage |
|---|---|
| explore skill | `explore` |
| `proposal` | `propose` |
| `specs` | `specs` |
| `design` | `design` |
| `tasks` | `tasks` |
| apply skill, task checkboxes changing | `apply` |
| `openspec validate`, verify skill | `verify` |
| `openspec archive`, folder moved | `archive` |

Stage status from the CLI (`openspec.Stages`): a planning stage is `done` if its artifact is done, `blocked` if the artifact is blocked or lists missing dependencies, and `queued` if it is ready; the CLI never reports `running` for it, because only agent activity shows that (an inferred signal sets `running`, §6). `apply` is `done` when every task is complete, `running` while `0 < completedTasks < totalTasks`, and `queued` otherwise (never `blocked`; its dependency shows on `tasks`); it is left out when the change is not in `openspec list`. `explore` and `verify` have no artifact and come only from inference. Artifacts of other schemas travel in the event but map to no stage (custom schemas are v0.3). The CLI wins over inference as §6 states: `done` and `blocked` from it replace an inferred status, and `queued` never lowers `running`.

**Reconciliation cadence:** immediately after any signal of priority 2–4, and every `openspec.poll_seconds` while the session has had activity in the last 60 s. The poller runs the CLI with a 3 s timeout (stdout capped at 4 MiB, no shell, working directory = the served project directory, see Wiring) and skips a cycle if the previous one is still running; requests made meanwhile coalesce into one more cycle. The timer ticks at a fixed rate, so a change made by hand shows within one interval plus the rest of the cycle that was running (about 0.1 s with the real CLI). Each run sets `OPENSPEC_TELEMETRY=0`, `DO_NOT_TRACK=1`, and `OPENSPEC_NO_UPDATE_CHECK=1` (the CLI's PostHog telemetry and update check stay off; NFR-10, SEC-10), puts the CLI in its own process group on Unix, and kills the whole group at the timeout, so a version-manager shim that does not exec into the CLI leaves nothing running.

**Wiring.** `internal/api` runs one poller per live session as an observing enricher placed after the stage detector (`IngestOptions.OpenSpec`; `serve` turns it on): the session's first event starts it, every event except its own `change.sync` and invalid-change-name `note` (`invalid_identifier`, source `openspec`) and the context meter's `usage.tokens` counts as activity, `session.end` and shutdown stop it (a later event of an ended session, such as the meter's trailing reading or a late hook, does not bring it back, only a new `session.start` of that id does; the ended ids are a bounded set of 1,024), and the detector's reconcile requests (`Ingest.StageRequests`) trigger a cycle. The CLI runs only in the served project directory (as the server knows it, or with symlinks resolved): a `session.start` `cwd` chooses between those spellings only when it equals one and is otherwise ignored, because the payload needs no token and the CLI reads files in its working directory (§11). Poller events enter through `Pipeline.Submit`, so they are redacted, appended, projected and published like hook events; when `Submit` drops one (full queue) the poller forgets that it sent it and builds it again on the next cycle. At most 64 pollers live, the least recently active is stopped first (only when the new poller's start is allowed: a start the rate limit refuses stops nobody), and new pollers start at a bounded rate (a token bucket of 8, one more per second), so a flood of forged session ids cannot make the server spawn the CLI as fast as it can be called. Shutdown stops the pollers in parallel and waits no longer than the `Close` context allows.

**Diff before emit.** Each cycle runs `status --all --json` and `list --json`, builds one view per change, and emits a `change.sync` only for a change whose view differs from the last one emitted, so two identical polls produce one event. A change name that is not a valid identifier, or that the redactor would mask, is ignored with one `note`. Decoders are lenient: unknown fields are ignored and a missing field degrades the view (FR-26).

**Archive detection (FR-24, priority 4).** A change the poller has seen that leaves `openspec list` is looked up by directory name only under `<root>/openspec/changes/archive/YYYY-MM-DD-<id>` (no file inside is opened; ADR-009). The root is the one the CLI reports (`root.path`) only when it is the session's working directory or one of its ancestors and is not a UNC or `//` path (listing it would open a network connection); otherwise the working directory is used. The listing reads the directory in batches and stops at 10,000 names, and runs without the poller's lock and under the CLI timeout, so a hung mount delays no `Status` call or `Stop`. If found, one `change.sync` with `archived: true` and `archive` `done` follows. If not found it is forgotten after three cycles. A change archived while the server was down, or before the session first listed it, is never reported (TRD R12).

**Version and availability (FR-25, FR-26).** `openspec --version` (plain text) is read once per session as metadata, never as state (ADR-047); only the number it matched (`2.2.0`, no leading `v`, nothing after it) is kept. The result and the availability go out as a session-level `change.sync` (no `change_id`) carrying `openspec` `{state, reason, version, notice}`, emitted only when it changes. The tested range is 1.11 through 2.2: below it the notice is `version_below_supported`, above it `version_above_tested`, an unreadable version `version_unknown`; none refuses anything, and every field the CLI does print is used. Reasons for `unavailable` are `cli_missing`, `no_openspec_root`, `no_cwd`, `timeout`, `exit_error`, `bad_json`, `output_too_large`, and `internal_error`. Recorded output of 1.11.0, 1.17.0, and 2.2.0 is in `testdata/openspec/<version>/cli/` (`cli-fixtures.md`); the three agree on every field read.

### 7.2 Parent correlation

Hooks do not carry a parent id (RESEARCH.md §5.2). The correlator (`internal/enrich/correlate`, `add-parent-correlation`) infers it. It reads the neutral payload keys of §5 (`tool`, `call_id`, `child_type`, `child_id`, `background`, `status`, `prompt`, `prompt_hash`, `text`, `error`, note `type`), never harness field names, and imports only `internal/event`.

**Where it runs.** One `Correlator` per session, in that session's pipeline goroutine before the store (§6): `out := c.Enrich(e)` returns `e` first, then the events it derived, and the pipeline appends all of them in order. The results are written into the log: `agent.spawn` gains `agent.parent_id` and `agent.parent_source`, and `msg.*` and `note` events are added. Replay, export, and the TypeScript reducer therefore rebuild the same tree without rerunning any heuristic, and the projector needs no correlation rule: its common step keeps the latest parent link of each agent, its `msg.*` handler records the messages, and its run-group step groups agents by the logged links (§6, ADR-043). Time comes only from event `ts`. A derived event takes its id from the pipeline's generator, `ts`, session, and harness from the event that caused it, and `raw_ref` `event:<that event's id>`. `internal/api` builds it as the first enricher of every session (`add-parent-correlation` task 3.4), so redaction, the store, and the projector see its events like any other. Its state is in memory only: a session reopened after a restart or a least-recently-used eviction (§6) starts it empty, so a spawn call made before the reopen gets no brief, while its result still links the child explicitly and reports (with no report text when the child stopped before the reopen).

```text
state: pending = FIFO of spawn intents (oldest first), across all agents

on tool.pre of a spawn tool (Agent, Task, or any payload with child_type) from agent X:
    push {call_id, child_type, prompt (or prompt_hash, prompt_len), ts, caller X}

on agent.spawn for a new agent S of type T, pick in order of preference:
    1. intent whose call_id equals the spawn payload's call_id       → "explicit"
    2. oldest intent whose prompt_hash equals the spawn's, type T or untyped → "inferred"
    3. oldest intent of type T                                         → "inferred"
    4. oldest untyped intent (an Agent call with no sub-agent type)    → "inferred"
    5. none: parent "main"                                             → "unknown"
    S.parent_id = intent's X; emit a brief-class message {from: X, to: S, text: prompt}

on tool.post of the spawn call (child_id C, status):
    link C to X, "explicit" (corrects a wrong rule-3 guess)
    status async_launched (background): no report yet
    else: emit msg.report {from: C, to: X, text: C's last agent.stop text}
          (msg.error for status failed, killed, cancelled)
on note task_notification (call_id, child_id, status, text): link explicitly;
    emit msg.report {from: child, to: X, text} (msg.error for failed, killed, cancelled)
on tool.fail of the spawn call: emit msg.error {from: child if known, to: X, text: error}

intents older than 60 s with no match are dropped with a note of type spawn_unmatched

then, only for an agent that rule 5 left unmatched (FR-37, ADR-059):
    6. exactly one workflow run in flight in the session → agent.spawn gains
       workflow_run_id and workflow_link "inferred"; none or several → no link
```

Claude Code 2.1.332 sends neither `call_id` nor a prompt on `SubagentStart`, so rules 1 and 2 never fire there and a link starts at rule 3 or 4 (`inferred`). The spawn call's `tool.post` carries `child_id`; for a foreground call it arrives when the child has finished, for a background call (`background: true`, `status: "async_launched"`) at once, and the background report follows as a `note` of type `task_notification` with the same `call_id` and `child_id` (§5, RESEARCH.md §5.8). The `msg.report` or `msg.error` that follows carries the child as its agent with `parent_source: "explicit"`, so the projected link becomes explicit and, when type order picked a call of another parent, correct. A background result that names the call a started agent really came from also sends that call's brief and puts the wrongly taken call back among the pending intents. A brief already sent with the wrong prompt stays in the log: type order can swap the briefs of two parallel calls of the same type. A message's agent is the child with its current link; its `change_id` is the child's. Message payloads carry `from`, `to`, `call_id`, `via` (relay), and `text`, or with capture off `text_hash` and `text_len`.

**Workflow runs (FR-36, FR-37, `add-workflow-runs`, ADR-059).** The correlator keeps the session's runs (cap 256, oldest launch first) and links an agent to a run only on evidence. An `explicit` link is written by the adapter, not inferred: at `agent.stop` the workflow transcript path `<session>/subagents/workflows/<runId>/agent-<id>.jsonl` names the run (`workflow_run_id`, `workflow_link: explicit`). Rule 6 above gives the `inferred` link at `agent.spawn`, after the pending-call rules (an `Agent` call that explains the agent wins), and never with two or more runs in flight; `agent_type` is not used, because a script can set any type (RESEARCH.md §5.2). The end comes from the `task_notification` note: when its `child_id` equals a run's task id or its `call_id` the `Workflow` call's id, the correlator emits `workflow.run` `done` (`completed`) or `failed` (`failed`, `killed`, `cancelled`). A running run that the orchestrator's `turn_end` stops listing in `workflow_task_ids` becomes `unknown` ("no longer reported"), and a later notification still settles it. Each change is emitted once, and `done` and `failed` are final here. The wire is dashed for `inferred`, as for parents.

**Classification (FR-41)** of a brief, in this order: `msg.relay` with `via: A` when `main` sends it at most 30 s after a report from another agent A to `main` and it shares a run of at least 80 code points with that report (a Rabin-Karp check; needs captured text, so with capture off no brief is a relay); `msg.resume` when the child was started and stopped before under the same id (a resume never takes an intent by type order); `msg.followup` when an earlier run of the child's run group has reported; else `msg.brief`. The **run-grouping key** (FR-32) is (parent id, agent type, change id).

When an explicit parent becomes available (an OTel `parent_agent_id`, or a future hook field) the adapter sets it on `agent.spawn`; the correlator then infers nothing and pairs only that parent's own call for the brief. The UI draws inferred links with a dashed wire.

Pending intents (1,024), remembered calls (4,096), agents (8,192), run groups (4,096), and recent reports (64) are capped, oldest first, so memory stays bounded. Texts are held only until a message carries them: a spawn call's brief until the call is both briefed and reported, an agent's last `agent.stop` text until a report from the call the harness named it for (`tool.post` or `task_notification` with `child_id`). A finished run therefore keeps only its link record (about 0.5 KB), whatever its texts weighed. The text still waiting (briefs of calls not yet briefed or reported, stop texts with no result yet) is capped at 8 MiB per session (`MaxHeldText`, a 64 KiB brief and a 64 KiB final message for each of 50 concurrent sub-agents, NFR-02; each text also charged 512 bytes for the record it keeps alive); past the cap the oldest waiting text is dropped, and the message that would have carried it has `text_truncated: true` and `text_len` (bytes) without `text`. A call that has already reported never goes back among the pending intents.

### 7.3 Context metering

The tailer (`internal/enrich/transcript`, `add-context-meter`) is an I/O enricher in its own goroutine. It reads files, never hooks, and feeds `usage.tokens` back into the pipeline as ordinary events (§6). `serve` passes `api.TranscriptFormats` to `api.NewIngest` (`IngestOptions.Transcripts`), which builds one tailer beside the pipeline, calls `Observe` from the publish step for every live event after it is appended and projected (recovered events are never observed; the parent correlator, an enricher before the store, has already set the links, §7.2), and gives it `pipeline.Submit` as `Emit`, so a full queue drops and counts its events like hook events. `Ingest.Close` stops the tailer before the pipeline.

- **Polling.** Every 250 ms the tailer stats each open transcript and reads from the saved offset only when the file grew; no `fsnotify` (no dependency, same on every platform, cheap for 50 files, NFR-02). A tail starts on `session.start` (the orchestrator's `transcript_path`) and `agent.spawn` (the sub-agent's `…/subagents/agent-<id>.jsonl`, derived by the adapter), takes a path again from `agent.stop` (for an agent with no tail that was not refused, or was refused only for `no_path` or `limit`; an open tail switches to a different path that `agent.stop` names when it passes confinement, reads it from its start, and keeps its peak), and after a stop lingers 1 s, reads to the end (a last line without a newline counts), and is released. A transcript that does not exist yet is waited for silently; `missing` is reported only if it is still absent after the linger.
- **Injected parser.** Record parsing is behind the adapter: `claudecode.UsageFromLine` returns message id, model, sidechain flag, and the three counts, and `internal/api.TranscriptFormats` injects it into the tailer as a per-harness `Format{Root, Parse, VersionOK}`. The tailer handles offsets, dedupe, peak, and rate limit only and imports `internal/event` alone, so transcript field names (`cache_read_input_tokens`, `isSidechain`, …) stay in `internal/adapter/` (§4).
- **Formula.** For each assistant record, the context size of that turn is `usage.input_tokens + cache_read_input_tokens + cache_creation_input_tokens`. Claude Code writes one record per content block (the same id repeats with identical usage), and a harness may write partial records with growing usage (not seen in the recordings), so records are de-duplicated by `message.id` and the latest record of an id wins. The tailer keeps the last 64 ids per agent; an evicted turn still counts toward the peak. Zero-size records (`<synthetic>`) are no measurement. For `main`, sidechain records are skipped. A line that does not parse is skipped.
- **Emission.** `usage.tokens` carries `context_tokens` (latest turn), `peak_context_tokens`, and `window`, only when the peak changes and at most once per second per agent. A changed final peak after `agent.stop` waits for that interval, then is emitted. A tail with no new bytes and no event for its agent for 10 minutes is parked (file freed, offset, peak, and dedupe kept, nothing emitted) and re-armed by any later event for the agent.
- **Window.** A model table shipped in the binary (`models.go`) matched by prefix at a `-` or `@` boundary, longest prefix first, provider prefixes stripped, `[1m]` meaning 1,000,000. Only documented windows are listed (a window is never guessed); an unknown model, or a peak above the table value, omits `window` and the UI hides the denominator.
- **Unavailable (FR-52, ADR-044).** The meter is hidden, never shown as zero: a `usage.tokens` with `unavailable: true` and a `reason`, no numbers, reported once per agent until its next reading (a bounded set remembers refused agents). The projector sets `peak_context` and `context_window` to 0 and the UI reads 0 as hidden (§6). It never surfaces as an error to a hook response or the agent. Reasons: `no_path`, `unsafe_path` (confinement), `missing`, `read_error`, `version` (harness known and below 2.1.307, TRD §9; an unknown version never disables the meter), `limit` (256 tails open).
- **Confinement.** The adapter only checks a transcript path's shape (§5 Payload keys). The transcript root is `$CLAUDE_CONFIG_DIR/projects/` when that variable is a clean absolute path, else `~/.claude/projects/` (`claudecode.TranscriptRoot`), resolved once with symlinks. A path must be clean, absolute, end in `.jsonl`, and lie 2 to 6 components below the root; every directory below the root is checked with `Lstat` (not a symlink, owned by the user); the file is opened read-only with `O_NOFOLLOW` and `O_NONBLOCK`, and its descriptor must be a regular file owned by the user with one hard link, the same file as the path. Anything else makes the meter unavailable for that agent. Reads are bounded: 1 MiB per file per poll, lines over 2 MiB skipped without being held, at most 256 tails open. The helpers are a copy of `internal/store`'s (dependency rule).
- **Server started mid-session (accepted limitation).** Paths come only from `session.start`, `agent.spawn`, and `agent.stop`, so a server started after a session began meters the orchestrator from its next `session.start` and a running sub-agent from its `agent.stop`; until then those meters stay hidden.
- **Fixtures.** `testdata/transcripts/<harness>/<version>/` holds anonymised transcripts shaped after recordings from Claude Code 2.1.332; its `README.md` gives the expected peaks, which the parser and tailer tests match (FR-50: within 2%, in fact exact).

### 7.4 Approval hold

```mermaid
sequenceDiagram
  participant A as Sub-agent
  participant CC as Claude Code
  participant S as specwave
  participant UI as Dashboard
  participant U as User

  A->>CC: tool call needs permission
  CC->>S: POST PermissionRequest
  alt no dashboard connected
    S-->>CC: 200, empty body
    CC->>U: terminal prompt
  else dashboard connected
    S->>UI: approval.request (SSE)
    UI->>U: card in "Needs your permission"
    alt user decides in time
      U->>UI: Approve / Deny
      UI->>S: POST decision
      S-->>CC: 200, decision object
      CC->>A: continue or denial reason
    else hold window expires
      S-->>CC: 200, empty body
      CC->>U: terminal prompt
    end
  end
```

Rules:

- The response body for a decision is `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`, or `"deny"` with a `message`. `decision` is an object.
- The broker never produces `allow` or `deny` on its own. Timeout, shutdown, a disconnecting last viewer, and internal errors all produce an empty body.
- The hold window (`approval.hold_seconds`, default 120) must be shorter than the hook's own 150 s timeout. `internal/config` enforces it at start: `MaxHoldSeconds` is 140 (`PermissionHookTimeoutSeconds` 150 minus a 10 s margin), and a larger value stops `serve` with a message citing the hook timeout. It is never clamped (user decision 2026-11-28, ADR-024); the broker can rely on the configured value being ≤ 140. Through the `specwave hook` forwarder the budget is the configured hold plus 5 s (at most 145 s), inside the 160 s command-hook timeout (§10); the forwarder also clamps the hold to 1–140 s as a backstop and falls back to 120 s when it cannot load the configuration.
- Every request and decision is written to the event log, including who decided and how long it took. The Claude Code adapter already emits the `approval.request` event for each `PermissionRequest`, with `request_id` equal to the event id (the payload has no tool-call id), so the broker does not emit a second one. With capture off that event holds no command text, so the live card takes the command from the adapter's `Permission()` result in memory (`add-approval-broker`).
- **Outcomes and `by` (`add-approval-broker`, ADR-049).** The broker writes one `approval.decision` for every request it holds or declines, attributed to the requesting agent, with `request_id`, `outcome`, `by`, and `duration_ms` (from the `approval.request` timestamp). `allow` and `deny` have `by: user` (a token-authenticated dashboard decision) and are the only outcomes that produce a response body. `expired` has `by: timeout`. `released` has `by` `no_viewer` (no dashboard connected when the request arrived; not held), `viewer_left` (the last viewer disconnected), `cancelled` (the harness closed the hook connection), `shutdown`, or `error` (rendering or recording the decision failed); each answers `200` with an empty body. A deny message is not logged by the broker, and the command stays in memory (`Broker.Pending()`) for the live card.
- **Only the broker answers a `PermissionRequest` (SEC-07, structural).** The hook handler never asks the responders (`api.Responder`) about a `PermissionRequest`; `Broker.Hold` is the only code that can return a decision body. It does so only after `Broker.Decide`, whose single caller is the token-gated decision route (§8), and only when the adapter's `Decision` accepted a human `By` and the response guard (`claudecode.ResponseAllowed`) accepted the rendered body; a failure on any of those answers empty and records `released` by `error`. `TestOnlyBrokerAnswersPermissionRequest` fails if a responder is asked.
- **Hold only what the dashboard can see.** A request is held only when the adapter produced an `approval.request` for it, the pipeline accepted that event (a full queue answers empty at once), and a viewer is connected. A decision that cannot be recorded (the pipeline refuses the `approval.decision`) is not sent: the hook gets an empty body and a `released`/`error` record is attempted.
- **Resolution is compare-and-set.** A decision, the hold timer, a viewer change, a cancelled hook, and shutdown race under one lock and the first wins; the others see "already resolved" (`409` for a decision). The ids of the last 1,000 resolved requests are kept, so a late decision gets `409`, not `404`. `serve` closes the broker, then the hub, on shutdown, so held requests are recorded `released` by `shutdown` and answered before the listener closes, and the pipeline closes after that so those decisions reach the log.
- If the server restarts mid-hold, the connection drops, the hook fails open, and the terminal prompt appears. A graceful stop first answers every held hook empty (`released` by `shutdown`); a crash leaves the logged request `pending` and its agent `blocked` in the projection (§15), and a decision posted for it afterwards gets `404`.
- A request the viewer count drops under (a slow tab evicted by the hub, or every client closed because another session started) is released, never decided: this errs toward the terminal prompt. There is no reconnect grace period.

### 7.5 Steering and pause

Hook responses are the only channel back to an agent. The hooks reference (checked 28 Nov 2026) documents four response shapes that matter here, and states that HTTP hooks return the same JSON as command hooks:

| Response | Documented effect | Used for |
|---|---|---|
| `hookSpecificOutput.additionalContext` on `PreToolUse` / `PostToolUse` | The text is inserted next to the tool result as a system reminder, in the conversation of the agent that raised the hook (verified on 2.1.332) | Delivering a note |
| Top-level `decision: "block"` with `reason` on `SubagentStop` / `Stop` | The agent is sent back to keep working | Delivering a note to an agent that is about to finish |
| `hookSpecificOutput.permissionDecision: "deny"` with `permissionDecisionReason` on `PreToolUse` | The tool call is refused with that reason | Soft pause |
| `continue: false` with `stopReason` | Processing stops entirely. Observed on 2.1.332 inside a sub-agent: only that sub-agent stops, silently (no `SubagentStop`; the orchestrator sees an empty `completed` result) | **Not used in v0.1** (ADR-013) |

```mermaid
sequenceDiagram
  participant U as User
  participant UI as Dashboard
  participant S as specwave
  participant CC as Claude Code
  participant A as Sub-agent

  U->>UI: type a note on the agent card
  UI->>S: POST note (token)
  S->>UI: steer.queued (SSE)
  A->>CC: next tool call
  CC->>S: POST PreToolUse (agent_id)
  S-->>CC: 200, additionalContext = note
  CC->>A: note appears beside the tool result
  S->>UI: steer.delivered (SSE)
```

Rules:

- **Lookup is O(1) and non-blocking.** The queue is a map keyed by `agent_id`, read on the handler path. A hook with nothing queued returns `{}` exactly as before, so NFR-01 holds.
- **One note per hook response**, oldest first. Remaining notes wait for the next hook.
- **Fixed envelope.** Delivered text is `Note from the user, sent through Specwave:` followed by the note verbatim. Specwave adds nothing else and never edits the text.
- **At `SubagentStop`** with notes still queued, block once with the note as `reason`. A per-agent flag prevents a second block, so an agent can always finish.
- **Expiry.** When an agent ends, its undelivered notes become `steer.expired` and the UI offers to resend them to the orchestrator as a new note the user confirms (SEC-11).
- **Restart.** The queue lives in memory and is never refilled from the log. When a session is reopened from its log, a note the log still shows queued that this server never queued is logged `steer.expired` without `via` (it can no longer be delivered), and an agent the log shows blocked at a stop is not blocked again (add-steering-queue).
- **One target session.** A note is queued for one session, and only that session's hooks carry it. The dashboard names the session with the route's selector `?session=<session_id>` (user decision 2026-12-01): only that session is asked, the note is queued when the agent is live there and refused with `409` `agent_not_running` otherwise, and other sessions holding the same id do not matter. A selected session not in memory is reopened (`503` `busy`, retry) only when the steering record below shows it open with that agent; a session id the server has not seen is never opened for a note. Without a selector the note goes to the one session in which its agent id is live; an id that is, or may be, live in several sessions (`main` with two sessions open, or a session forged by another local process) gets `409` `agent_ambiguous` and nothing is queued (§8, §11). The selector is token-gated like the route, so a forged session takes a note only if the token holder selects it. The count fails closed. Sessions in memory are read from their projections. Sessions no longer in memory count too: the steering record (`steer.Holders`) keeps every session seen that has not ended, with the agent ids seen in it (at most 64 per session, else every id), so a session pushed out of memory (least recently used past 256, §6) still counts. When the only holder is out of memory the route answers `503` `busy` and reopens that session, so a retry finds it. A session whose snapshot does not come back within 2 s also gives `503` `busy`. A session that never ends (it crashed without `SessionEnd`, or is still open in another project) stays in the record until the server restarts, so while it is recorded a note for `main` without a selector gets `409` `agent_ambiguous`; with `?session=` it is queued. Events the server makes for itself after a hook (`usage.tokens`, `change.sync`, `approval.decision`, `steer.*`) never put an ended session back in the record. Past 4,096 open sessions the record overflows and every note without a selector gets `409` `agent_ambiguous` until the server restarts; a selected session in memory, or one recorded before the overflow, is still asked.
- **Pause** sets a flag for the agent (`steer.Pauses`, in memory, keyed by session and agent id; at most 4,096 paused at once). Each `PreToolUse` from that agent is answered with `permissionDecision: "deny"` and `permissionDecisionReason: "Paused from Specwave. Wait for the user to resume."`, except the `PreToolUse` of Claude Code's `SubagentHandback` tool, which passes with `{}` and no note (user decision 2026-12-01). In auto mode (2.1.271+) a sub-agent delivers its report through that tool, and a hook that keeps denying it ends the sub-agent without delivering the report (RESEARCH.md §5.8); the exemption keeps the report. `Adapter.Pause(e)` decides it from the event's neutral `tool` key, so the tool name lives in `internal/adapter/claudecode` only (fixture `testdata/hooks/claude-code/2.1.333/pre-tool-use-subagent-handback.json`). The reason is a constant (`adapter.PauseReason`), the same in every UI language; the adapter's pause rendering takes no text, and the output guard (and the forwarder) accept a `PreToolUse` deny only with exactly that reason, so a pause can carry nothing else (SEC-12). The flag clears on resume (`agent.resume`, `user`) or after `interaction.pause_max_seconds` (`agent.resume`, `expired`): the expiry is checked at each of the agent's hooks and by a sweep once a second, so a forgotten pause lifts even when its agent sends nothing. A resume that could not be logged at expiry still lifts the pause and is retried by the next sweep. The pause is found as a note's target is (one live agent, or `?session=`); pausing an agent that has ended, or in a session that has ended, is refused (`409`). Pausing an agent already paused keeps its first expiry and logs nothing.
- **Pause wins over notes.** A paused agent's `PreToolUse` gets the deny, never a note; its `PostToolUse` carries no note either, and its queued notes stay `queued` until the resume. Its `SubagentStop` is never blocked with a note (an agent whose tools are refused cannot act on it): the agent ends, its notes become `steer.expired`, and its pause is dropped. A pause is dropped without an event at the agent's `agent.stop` and at its session's `session.end` (each only when the pipeline took that event), and the projection lifts it at the same events.
- **Restart clears every pause** (fail open). When a session is reopened from its log, an agent the log shows paused that this server does not hold gets `agent.resume` with `reason` `expired`, so the projection and a replay show it resumed. When the ingest queue is full at that moment, the resume is held in `steer.Pauses` as an owed resume, the same entry a resume that could not be logged at expiry leaves, and the sweep retries it once a second until it is submitted (`fix-pause-resume-retry`). It never denies a tool call, and it is recorded once: the submit that succeeds removes it under the table's lock, and a reopen while it is held submits nothing. The agent's `agent.stop` or its session's `session.end` cancels it without an event, also when that end is the hook that reopens the session: the hook path records each `agent.stop` and `session.end` it submits as an end in flight before the submit and clears the record when the end is folded (or refused), and while one is recorded neither the reopen nor the sweep submits or holds a resume for that agent (for every agent of the session at `session.end`), so no `agent.resume` follows the end in the log; when the queue then refuses that end too, the reopen in between left nothing owed, so the restart resume is lost and the projection keeps the agent paused (best effort, as before; nothing is denied). A new pause replaces it (the log shows the new `agent.pause`), and a resume request meanwhile answers `204` with nothing recorded, so the owed `expired` resume is the one the log shows. It takes one of the 4,096 pause slots; with all of them held it is not kept and the resume stays best effort (one warning line). At most 4,096 ends are recorded in flight; an end past that is not, and a resume submitted meanwhile can follow it, which the projector treats as a no-op.
- **Never** set `updatedInput`, never return `allow` from this path, and never emit `continue: false`.
- **Server down or flag off:** hooks get `{}` or fail open. Notes cannot be queued, and the UI says so.
- **Timing.** A note returned on `PreToolUse` reaches the agent with that tool's result, not before the call runs, so a note cannot stop the call it rides on. Only a pause (`deny`) can (RESEARCH.md §5.8).
- **A denied agent may end its turn rather than wait.** In the spike, one sub-agent that met the pause reason finished and reported the pause. A pause can therefore end a sub-agent's work, and the card must not promise that resume continues it (RESEARCH.md §5.8).

**Resolved (TRD R7, M0 spike, Claude Code 2.1.332, 28 Nov 2026).** `additionalContext` returned for a sub-agent's `PreToolUse` or `PostToolUse` lands in that sub-agent's own conversation only. This held for foreground and background sub-agents. In the spike, the sibling and the orchestrator did not receive it (RESEARCH.md §5.8). `decision: "block"` on a sub-agent's `SubagentStop` resumes that sub-agent, and `permissionDecision: "deny"` shows its reason to that sub-agent only.

**Steering delivery decision:** Specwave delivers each note directly to its target agent, in the response to that agent's own next `PreToolUse`, `PostToolUse`, or first `SubagentStop` hook (matched by `agent_id`), and relays through the orchestrator only when the target agent has ended and the user resends an expired note (ADR-016).

---

## 8. HTTP API

All endpoints are served on `127.0.0.1` (another address only with `specwave serve --host <ip> --unsafe-bind`, SEC-01).

**Request guard (SEC-02, SEC-03, `internal/api`).** Every request on every route passes three checks in this order:

1. `Host` must be `127.0.0.1:<port>` or `localhost:<port>` (case-insensitive), where `<port>` is the listening port. Any other value, including a missing `Host` (DNS rebinding), gets `403` with `{"error":"forbidden"}`.
2. `Origin`, when present, must be exactly `http://127.0.0.1:<port>` or `http://localhost:<port>`. Any other value, `null`, an empty value, or more than one `Origin` header gets `403`. A request without `Origin` passes.
3. A token-required route needs `Authorization: Bearer <token>`. The server compares SHA-256 digests with `crypto/subtle.ConstantTimeCompare`. A missing or wrong token gets `401` with `{"error":"unauthorized"}` and `WWW-Authenticate: Bearer`, and the route handler never runs, so the request has no side effect (FR-64).

No response carries an `Access-Control-*` header, including answers to `OPTIONS` preflights. Every guard rejection (`403`, `401`) carries the dashboard's security headers from `internal/web.SetHeaders` (CSP, `nosniff`, `Referrer-Policy: no-referrer`; SEC-08), so a rejected dashboard path is no weaker than a served one. The request log writes one Debug record per accepted request and one Warn record, with the reason, per rejected request, capped at 20 rejection records per second; when the cap is hit, one summary record gives the dropped count. An `Authorization` value and any `token` or `access_token` query value are logged as `[redacted]`.

| Route | Access |
|---|---|
| `GET /healthz` | Public: Host and Origin checks only |
| `POST /v1/hooks/{harness}` | Public. Hooks carry no token; SEC-04 compensates |
| `/` and the static UI assets, any method | Public. The UI reads the token from the URL fragment. `internal/web` answers `GET`/`HEAD` and gives other methods `405` with the §11 headers |
| `GET /v1/state`, `GET /v1/sessions`, `GET /v1/export` | Token, header only |
| `GET /v1/stream` | Token, header or `?token=` (the query form is for clients that cannot set headers; the dashboard sends the header, ADR-052). No other route accepts a query token |
| `POST /v1/approvals/{id}/decision`, `POST`/`DELETE` notes, `PUT`/`DELETE` pause | Token, header only |

`/v1/state`, `/v1/sessions`, and `/v1/export` change nothing, but they return session content, so they require the token too. This extends SEC-02, which names only mutating endpoints and the SSE stream, to every route that returns session data (`add-api-auth-guard`, 2026-11-28). `add-api-auth-guard` ships the guard, and each change that adds a route registers it with the access listed here.

**Limitation: loopback names only.** The guard accepts only `127.0.0.1:<port>` and `localhost:<port>` as `Host`, whatever address the server listens on. With `--host ::1` or an `--unsafe-bind` LAN address, the server starts and the CLI's own probes still work, because they send `Host: 127.0.0.1:<port>`. A browser that reaches the server by that address gets `403`, though, so the dashboard cannot be used there (§15).

**Token lifecycle.** `serve` generates the token at each start: 32 bytes from `crypto/rand`, encoded as unpadded base64url (43 characters). It exists in three places:

- server memory (`internal/api` keeps only its SHA-256);
- `.specwave/run/token` (`0600`), written before `server.json` so that anyone who sees `server.json` can rely on the file being present (ADR-023);
- `token_hash` (`sha256:<hex>`) in `server.json`, which holds only the hash (§9).

The token file is removed on graceful shutdown, by `specwave stop`, and when a stale record is cleaned up. Each time it is removed only if its content hashes to the record's `token_hash`, so a stopping server never removes its successor's file. The token is never logged.

**`serve --open`.** This prints `specwave dashboard: http://127.0.0.1:<port>/#token=<token>` to stdout and opens it with `open` (macOS), `xdg-open` (Linux and the BSDs), or `rundll32 url.dll,FileProtocolHandler` (Windows). It works in three cases:

- On a fresh start.
- After `--detach`. The detached child never gets `--open`. The foreground parent reads the token file and checks it against the child's `token_hash`, so the link never reaches `server.log`.
- On attach, with the same check. If the token file is missing or does not match, `serve` exits 1 and prints no link.

`--quiet --open` still prints the link. If no opener is available or the opener fails, the link is still printed, a one-line note goes to stderr, and the exit code is 0. Without `--open`, `serve` never prints the token, on start or on attach. The browser keeps the token in memory only, never in `sessionStorage`, `localStorage`, or a cookie, so a reload needs the link again (user decision 2026-11-28; the UI side ships in `add-ui-live-state`).

### `POST /v1/hooks/{harness}`

Loopback only, no token (hooks cannot easily carry one; SEC-04 compensates). Body: the harness's native hook JSON, ≤ 1 MiB.

| Case | Response |
|---|---|
| Observational event | `200` with `{}` immediately after enqueue |
| Tool event for an agent with a queued note | `200` with `hookSpecificOutput.additionalContext` |
| `PreToolUse` for a paused agent | `200` with `permissionDecision: "deny"` (for Claude Code's `SubagentHandback` tool: `{}`, §7.5) |
| `SubagentStop` for an agent with a queued note (first time only), or `Stop` for the orchestrator with one | `200` with `decision: "block"` and `reason` |
| `PermissionRequest`, held and decided | `200` with the decision object |
| `PermissionRequest`, not held or expired | `200` with an empty body |
| Malformed JSON | `200` with `{}`; a `note` event records the error |
| Body over 1 MiB, harness without an adapter | `200` with `{}`; a `hook_oversize` or `unknown_harness` note |
| Panic or adapter error, full queue | `200` with `{}`, or an empty body for `PermissionRequest` (no decision, SEC-07); a `pipeline_error` note, or the drop counted in a `queue_full` note |
| A responder body that is not a contract shape for the event | `200` with `{}` (empty for `PermissionRequest`); a `response_rejected` note |
| Peer address not loopback | `403` with `{"error":"forbidden"}`, body not read |

The endpoint never returns a non-2xx status for a well-formed HTTP request that passes the Host/Origin guard (§8), so a harness cannot interpret a Specwave problem as a blocking failure. Bodies are always either empty or a JSON object: a non-empty non-JSON 2xx body is treated by the harness as a hook error. The guard runs before the hook handler: a request with a foreign `Host` or any non-matching `Origin` gets 403. Claude Code always sends `Host: 127.0.0.1:<port>` and no `Origin`, the forwarder sends the same `Host`, and the harness treats a non-2xx hook reply as non-blocking, so NFR-05 holds for real hook traffic. The server sets `ReadHeaderTimeout` 5 s, `ReadTimeout` 10 s (a hook body is at most 1 MiB from a local process), and `IdleTimeout` 60 s, and no `WriteTimeout`, because a `PermissionRequest` response is held for up to `approval.hold_seconds` and the SSE stream is long-lived.

Command hooks reach this route through `specwave hook` (§10, TRD §7.1), which POSTs the payload unchanged with `Host: 127.0.0.1:<port>` and `Content-Type: application/json` and checks the reply again before printing it. It also sends `X-Specwave-Harness-Version` with the version from `AI_AGENT` (digits and dots, at most 64 bytes), which the handler passes to the adapter as `Meta.HarnessVersion` (FR-14, ADR-033); HTTP hooks carry none.

**Responders and the output guard (`internal/api`, ADR-041).** Later changes contribute a response through `api.Responder` (`Respond(ctx, Hook) ([]byte, bool)`, asked in order, first answer wins; O(1) except the approval hold). A contributed body is sent only if it is empty or one JSON object that `claudecode.ResponseAllowed` accepts for the hook's event, the same check the forwarder makes before printing; anything else (`updatedInput`, `continue`, `updatedPermissions`, `permissionDecision` `allow`/`ask`, extra keys, a mismatched `hookEventName`, non-JSON) is discarded and the default answer sent. A non-loopback peer is refused even under `--unsafe-bind`; it and a foreign `Host`/`Origin` are the two named exceptions to always-2xx.

### `GET /v1/state`

Returns the full `State` projection for the current session (`?session=<id>` for another, `404` `{"error":"not found"}` when that id is unknown or not a valid identifier, including an id the store refuses: a reserved name, or one differing from a recorded id only in letter case), in the JSON shape of §6. It serves a `Clone` of the pipeline's state, taken on the session goroutine, never the live value, because `Apply` may modify the state it is given; a session the pipeline does not hold is folded from its log with the same `project.Apply`. The current session is the one of the latest `session.start` the hub published, else the newest recorded session (`store.List` order); with no session at all the body is the empty projection (`cursor` `""`).

Beside the projection fields the body carries one read-only block that is not part of the fold (the golden files in `testdata/sessions` do not include it):

```json
"settings": { "ui": { "language": "id" }, "interaction": { "steer": false } }
```

`settings.ui.language` is the resolved `ui.language` (TRD §7.3) when it names a language, `"en"` or `"id"`, and `""` for `auto`, so the dashboard falls back to the browser's language (`add-state-stream-api`, for `add-ui-i18n`). `settings.interaction.steer` is the resolved `interaction.steer` (TRD §7.3), so the dashboard can disable the steering composer and the pause toggle, and say why, before the person types (`add-steer-composer-ui`); it adds no config key, and the notes and pause routes still answer `403` while it is `false`.

Besides the dashboard, `specwave status` is a client of `/v1/state` and `/v1/sessions`: it reads the token from `.specwave/run/token` under the checks of ADR-051 and sends it as `Authorization: Bearer` to loopback only. It reads `session.id` and, per change, `id`, `order`, and `stages`; the current stage it prints is the furthest stage in workflow order whose status is not `queued`.

### `GET /v1/stream`

`text/event-stream`. Each message:

```text
id: 01JDK3W8Q2M7X4T9B6N5R0C1ZA
event: crew
data: {"v":0,"kind":"agent.spawn",…}
```

The stream follows the current session (see `GET /v1/state`), or the session named by `?session=<id>`. The server subscribes the client to the hub first, then, on connect with `Last-Event-ID`, replays the events after that id from the log (`store.ReadAfterFunc`, streamed), then continues live, dropping the live frames the replay already sent, so every event arrives exactly once and in log order. A connection without `Last-Event-ID` (or with an empty one) is a client with no events applied, such as one whose snapshot had `cursor` `""`: it gets the session from its first event, then live, so events published between the snapshot and the stream are not lost. A `Last-Event-ID` the log does not hold that equals the `cursor` of the session's projection in the pipeline, for a session kept only in memory (a degraded store, or a session directory the store refused, §15), gets no replay: the client is current, and the stream goes live, skipping that id if its publish is still pending; this is gap-free because the subscribe precedes the pipeline snapshot (user decision 2026-12-01). A connection without `Last-Event-ID` to such a session whose log cannot be read (a refused session directory, or a store unusable since open) goes live, since nothing is logged to send; the same failed read for a session the pipeline does not hold ends the stream without a message, for a retry. The dashboard (`add-ui-live-state`) sends `Last-Event-ID: <snapshot cursor>` when the cursor is not empty and omits it otherwise, sends the token as `Authorization: Bearer` (a `fetch` stream, not `EventSource`; `?token=` stays accepted), refetches `/v1/state` on `resync`, and stops on `401`/`403` (ADR-052). A `: ping` comment is sent every 15 s.

Instead of a replay the server sends one message without an `id` line and closes the stream, so the browser's `Last-Event-ID` is kept:

```text
event: resync
data: {"reason":"behind"}
```

`reason` is `behind` when more than 10,000 events follow `Last-Event-ID` (or make up the session, without one), `unknown_id` when the id is not in the session's log (`store.Has`; replaying the whole log onto the client's state would apply events twice) and is not that in-memory cursor, also when the log cannot be read while the pipeline holds the session (a failed lookup otherwise ends the stream without a message, for a retry), and `session` when the client followed the current session and another `session.start` made a different session current. The client then refetches `/v1/state` and opens a new stream.

Each client has a 256-frame buffer in the hub. A client whose buffer is full is disconnected (never waited for), and a frame write that does not finish within 10 s ends the stream; the client reconnects with `Last-Event-ID` set to the last frame it applied and resumes from the log. `serve` closes the hub on shutdown, which ends every open stream. Headers: `Content-Type: text/event-stream`, `Cache-Control: no-store`, `X-Accel-Buffering: no`, `X-Content-Type-Options: nosniff`. The package doc of `internal/hub` states the same format and rules (ADR-048).

### Replay mode (`specwave replay`, ADR-058; also `specwave demo`, ADR-064)

`specwave demo` (also `specwave --demo`, `specwave serve --demo`; FR-73) is this mode with the recording embedded in the binary (`internal/demo`, `go:embed` of `demo.events.jsonl`, at most 500 KB) instead of a file: same flags (`--speed`, `--port`, `--open`), the same link, the same read-only routes below, `409` for decision, note, and pause, and no file written. The hook route is served only to answer `200`; no hook, OpenSpec CLI, transcript, or outbound request is involved.

`specwave replay <events.jsonl> [--speed n]` runs the same server with a recording instead of the live pipeline (`api.Options.Replay`); the recording is an offset index of the file, not its events (below). It binds `127.0.0.1` on `--port` (default `0`, a free port; never the live server's), generates its own token, writes no file, and prints the dashboard link `http://127.0.0.1:<port>/#token=<token>&replay=<speed>`. The guard (Host, Origin, token) is unchanged. The file is scanned once with `event.Decode`, in file order, to fold `/v1/state` and to index the valid lines (offset and length, 16 bytes per event); a line that does not decode, has an unsupported `v`, has an id that is not a canonical ULID, or is longer than 2 MiB is skipped and counted on stderr. Neither the events nor their encoded frames are kept (NFR-02: RSS < 150 MB at 100k events and 10 SSE clients, as the store's recovery streams rather than collects, §9): each `GET /v1/stream` reads the file again and sends each indexed line as it goes. The scan marks a line whose bytes equal its crew-message data (a store log, an export, or a golden is canonical) and keeps its CRC-32C in the 16-byte index entry; a stream frames such a line from its own bytes without decoding it, and decodes with `event.Decode` and encodes with `hub.Encode` every other line, or one whose CRC changed since the scan, at most 2 streams at a time. The file stays open until the server stops, and a line changed on disk after the scan is judged by what it holds when it is read (skipped if it no longer decodes). The command applies a 64 MiB soft Go memory limit (unless `GOMEMLIMIT` is set) as a backstop, because the decode and encode of a non-canonical file allocate hundreds of MB per second with 10 clients and the collector alone overshoots; a file over 256 MiB is refused. A missing or non-regular file, a file over 256 MiB, or a file with no valid event exits `1` with a message naming it. Unknown kinds are kept (NFR-07).

| Route | Replay mode |
|---|---|
| `GET /v1/stream` | Token, header or `?token=`. Sends every event of the recording as an `event: crew` message from the first, with no 10,000-event limit and no `resync`, then ends the stream. `Last-Event-ID` is ignored, so a reconnect gets the whole recording again. The dashboard collects the events and drives its store at the chosen speed (§12) |
| `GET /v1/state` | Token. The fold of the whole recording, the same projection the live server computes from the same log |
| `GET /v1/sessions` | Token. The one recorded session, `current: true` |
| `POST /v1/approvals/{id}/decision`, `POST`/`DELETE` notes, `PUT`/`DELETE` pause | Token, then `409` with `{"error":"read-only replay"}` and no side effect. Without the token, `401` as usual |
| `POST /v1/hooks/{harness}` | `200` with `{}`, or an empty body for `PermissionRequest` (SEC-07); nothing is recorded (NFR-05) |

Replay mode has no hub, store, pipeline, or approval broker, so a request cannot reach a session or an agent (SEC-07).

### `POST /v1/approvals/{id}/decision`

```json
{ "outcome": "allow" }
{ "outcome": "deny", "message": "Use the scratch database instead." }
```

`message` is optional, only with `deny`, at most 2,000 code points, valid UTF-8; the body is one JSON object with no other field, at most 64 KiB. `200 {"ok":true}` when the decision resolved the held request (the hook is then answered with the allow or deny object of §7.4), `400 {"error":"bad request"}` for a body that is not one allow or deny decision (checked before the id is looked up), `401` without a valid token (the held request is unchanged), `404 {"error":"not found"}` for an id never held, one from before a restart, or an over-long id (128 bytes at most), `409 {"error":"conflict"}` if already decided, expired, or released. The token is read from the `Authorization` header only; a query token is refused on this route. A decision for a request whose `approval.decision` could not be recorded still answers `200`, while the hook gets an empty body (§15).

### Steering

| Endpoint | Body | Result |
|---|---|---|
| `POST /v1/agents/{id}/notes[?session=<session_id>]` | `{ "text": "Use the scratch database." }` (exactly one member, 1 to 2,000 characters); optional query `session` selects the session (user decision 2026-12-01, §7.5) | `201` `{"note_id":…}`; `400` `invalid_note` (bad body or text, an id that is not an identifier, or a `session` given twice or not an identifier); `403` `steering_disabled` if `interaction.steer` is off; `409` `agent_not_running` (unknown agent, or it or its session ended; with `session`: not live in that session), `agent_ambiguous` (no `session` given and the id is, or may be, live in more than one session, as `main` is with two sessions open, counting the open sessions no longer in memory; nothing is queued, §7.5, §11), or `queue_full` (20 notes already queued for the agent); `503` `busy` if the target could not be looked up (a session's snapshot took over 2 s, or the session holding the id, or the selected one, is not in memory and is being reopened: retry) or the `steer.queued` event could not be submitted (nothing is queued either way) |
| `DELETE /v1/agents/{id}/notes/{note_id}` | — | `204` and `steer.withdrawn` if still queued; `403` `steering_disabled`; `409` `not_queued` (delivered, expired, withdrawn, or unknown); `503` `busy` (the note stays queued) |
| `PUT /v1/agents/{id}/pause[?session=<session_id>]` | — (not read); optional query `session` selects the session, as for notes | `204` and `agent.pause` (`reason` `user`), or `204` with nothing logged when already paused (the first expiry stands); `400` `invalid_pause` (an id or a `session` that is not an identifier, or `session` given twice); `403` `steering_disabled`; `409` `agent_not_running` (unknown agent, or it or its session ended; with `session`: not live there), `agent_ambiguous` (as for notes), or `pause_full` (4,096 agents paused); `503` `busy` (the target could not be looked up, as for notes, or `agent.pause` could not be submitted; nothing is paused) |
| `DELETE /v1/agents/{id}/pause[?session=<session_id>]` | — | `204` and `agent.resume` (`reason` `user`) for each pause lifted: the agent's pause in the selected session, or without `session` its pauses in every session (a resume only lifts refusals, so no target lookup); `204` with nothing logged when it is not paused; `400` `invalid_pause`; `403` `steering_disabled`; `503` `busy` (`agent.resume` could not be submitted; that pause stays until a retry or its expiry) |

All four require the token, so a missing or wrong one gets `401` before any of the above. Error bodies are `{"error":"<code>"}`.

### Others

| Endpoint | Returns |
|---|---|
| `GET /v1/sessions` | `{"sessions":[…]}`, newest first (`store.List` order), each `{"id","harness","harness_version","started_at","last_event_at","events","change_ids","current"}`: times as in §6 (`null` when unknown), `change_ids` the distinct change ids in first-seen order (at most 256, from `meta.json`, §9), `current` true for the session `/v1/state` serves without `?session=`. Only recorded sessions are listed: a session held only in memory never appears, and a degraded store that cannot list its sessions (one unusable since open) gives `{"sessions":[]}`, not an error (§15) |
| `GET /v1/export?session=<id\|latest>&content=0\|1` | A self-contained HTML export of the session as a download (`200`, `text/html`, `Content-Disposition: attachment; filename="specwave-<id>.html"`, `Cache-Control: no-store`, the §11 headers): the export page with the session's events inlined, redacted unless `content=1` (FR-71; `export.redact` never includes content by itself). Without `session`, or with `latest`, the session `/v1/state` serves. `400` `invalid_export` (`content` other than `0` or `1`, or a parameter given twice), `404` `not found` (no such session, or nothing recorded), `503` `export_unavailable` (no store, or the store is degraded, §15). Token in the header only (`add-html-export`) |
| `GET /healthz` | `{"ok":true,"version":"0.1.0","pid":…}` (no token) |
| `GET /`, `GET /<asset>` | The embedded dashboard (`index.html`, hashed JS/CSS/SVG under `assets/`, fonts) with the §11 headers on every response, 404s included; `HEAD` too, other methods 405 (no token; static files only, §12) |

---

## 9. Storage

```text
./.specwave/                 # always in the project directory (0700)
├── run/                     # runtime files; stay here whatever store.dir says (0700)
│   ├── server.json          # pid, host, port, token_hash, started_at, version   (0600)
│   ├── token                # this start's bearer token, read by `serve --open`; removed on stop   (0600)
│   ├── hash_key             # per-store HMAC content-hash key, 64 hex digits; kept across restarts and stop   (0600)
│   └── server.log           # output of `serve --detach`   (0600)
└── config.yaml              # optional project config (TRD §7.3, docs/CONFIG.md); read, never written

<store.dir>/                 # default ./.specwave, so normally the same directory (0700)
└── sessions/                # (0700)
    └── <session_id>/        # (0700)
        ├── events.jsonl     # append-only system of record, one CrewEvent per line   (0600)
        └── meta.json        # cache: harness, versions, schema version, first/last ts, count, last id, change_ids   (0600)
```

The package is `internal/store` (§4); its doc comment (`go doc ./internal/store`) states the same guarantees.

- **Location:** session logs follow `store.dir`, resolved against the project directory. `run/` stays in `./.specwave/run/` whatever `store.dir` says, because `specwave hook` finds the server from the working directory alone (ADR-037). `store.Options` takes `Dir` and `Keep`; `serve` passes the resolved `cfg.Store.Dir` and `cfg.Store.Keep` and opens the store after binding its port (`add-hook-ingest`). A `store.dir` that comes from the project file (`.specwave/config.yaml`, which a cloned repository can carry, read by a `serve` that the plugin's `SessionStart` hook starts with no user action) is used only when its symlink-resolved path lies strictly inside the symlink-resolved project directory (symlinks in the longest existing prefix resolved, a dangling one refused); otherwise `serve` logs one warning and uses `./.specwave`. A value from the user file, an environment variable, or a flag is used as given (§11). An unusable store leaves the server running in memory (§15).
- **Session directories:** a session id must pass `event.ValidIdent` and must not be a name Windows aliases to another path: none ending in `.` or a space, and none of the device names `CON`, `PRN`, `AUX`, `NUL`, `COM0`–`COM9`, `LPT0`–`LPT9` in any letter case and with any extension (`nul.txt`); such an id gets `ErrInvalidSessionID` on every OS, and such directories are never listed or pruned. Names are compared case-insensitively: a session whose id differs from an open or existing one only in letter case is refused with `ErrCaseConflict`, so two sessions never share one directory on a case-insensitive file system (the macOS and Windows defaults). An existing session directory that is not empty and holds neither `events.jsonl` nor `meta.json` belongs to something else and is refused with `ErrNotSessionDir` (the caller runs that session in memory; the store is not degraded); `List` skips it, so `serve` never warms it.
- **Append:** the log is opened with `O_APPEND`; `Append` writes each event as one canonical JSON line (`event.Event.MarshalJSON`) in a single `write`, in call order. Existing lines are never rewritten or reordered. An event for another session or without a canonical id gets `ErrInvalidEvent`; one longer than `MaxLineBytes` (2 MiB) gets `ErrEventTooLarge`. Both leave the session healthy.
- **Durability (NFR-06):** each line reaches the OS at `Append`, so a process crash loses nothing acknowledged. fsync is batched per session: the batch timer is armed at the first unsynced append for `FlushInterval − (overhead estimate + 10 ms margin)`, never more than half the 100 ms interval early, so the fsync finishes inside the interval. The overhead estimate is timer lateness plus fsync time; it rises at once and decays by a quarter of the gap per flush. 256 pending events trigger an fsync at once. A new, empty log and its directory are fsynced at open, so the file itself survives a crash. fsync and the `meta.json` write are serialised per session; `Flush` returns only once every event appended before it is durable, including a batch the flusher was already syncing, and returns `ErrDegraded` wrapping the write or fsync error when they cannot be. Power loss can lose at most one window (ADR-035).
- **Recovery:** opening a session replays its log in order. Bytes after the last newline are a torn line: they are removed and the file is truncated to the last complete line and fsynced. A line longer than `MaxLineBytes` is skipped before `event.Decode` sees it (§5 Compatibility); a line that does not decode, has a `v` other than `0`, belongs to another session, or has a non-canonical id is skipped too. Skipped lines stay in the file, are counted by reason (`Recovery.Skipped`) and logged, and are never fatal. The id generator is then floored with the last recovered id (`event.FloorID`) so new ids sort after the log; a floor refused with `event.ErrFloorAhead` (more than 24 h ahead of the clock) is logged and recovery continues without it (ADR-036).
- **Recovery memory and speed:** `OpenSessionFunc` streams events to its callback while reading; recovery keeps only the id → offset index (40 bytes per event) and a bounded set of pooled 1 MiB read buffers and decode batches, decoding on up to 8 goroutines while keeping log order. Batches in flight are capped at 16 MiB (raw lines counted twice for their decoded copies); the reader waits while over the cap, and each batch is cleared before reuse, so a log of 2 MiB lines replays in bounded memory. Measured on an M2 Pro: 100k events recover in 59–67 ms (64-byte payloads) and 149–183 ms (1 KiB payloads); recovering 100k events adds about 40–46 MB RSS (NFR-02). The collecting `OpenSession`, which holds `Recovery.Events`, is test-only; `TestCollectingOpenSessionTestOnly_NFR02` fails if non-test code calls it.
- **Ordered reads:** `ReadAfterFunc(session, id, fn)` streams the events after `id` in log order to `fn`, or all of them when `id` is empty or not in the log (FR-83); `ReadAfter` collects the same into a slice. An open session is read from its in-memory index through positioned reads on the session's own descriptor (no reopen by path). A closed session is read in two passes: the first finds `id`'s line (only lines containing its bytes are decoded), the second streams from just after it, so nothing before the cut is held. `Has(session, id)` reports whether an id is in the session's log, so `/v1/stream` can answer an unknown `Last-Event-ID` with `resync` instead of a full replay (§8). `/v1/stream` resume uses `ReadAfterFunc` (`add-state-stream-api`).
- **Metadata:** `meta.json` is rewritten atomically (temporary file, then rename) after each fsync batch and at recovery. It is a cache of the log, not part of the record. Beside the counts it holds `change_ids`, the distinct non-empty change ids of the log in first-seen order (at most 256), which `GET /v1/sessions` returns. It is not fsynced, `List` reads it, and opening a session rebuilds it from the log. A `meta.json` that cannot be written is logged and does not degrade the store.
- **Retention:** `store.Open` removes session directories whose last event is older than 30 days, unless `store.keep` is `true`. The age comes from `meta.json` `last_ts`, or the directory's modification time when `meta.json` is missing or has no timestamp. Only directories that are recognisably this store's sessions are removed: they hold `events.jsonl` as a regular file owned by this user with one hard link, or a `meta.json` whose `session_id` is the directory name. Open sessions, entries whose name is not a valid session id, entries that are not this user's own plain directories, and any other directory, however old, are left alone. Each entry is judged and removed under the store lock that opening and closing a session also take, so a session opened, written or closed during a prune is never removed under its writer. A prune failure is only logged.
- **Untrusted directory (SEC-05):** directories and files the store creates, `sessions/`, session directories, and the files in them are set to exactly `0700` and `0600` through the open descriptor, whatever mode they had; a `store.dir` that already existed keeps its mode (it may hold other things); directories are opened with `O_NONBLOCK` and, on Unix, `O_DIRECTORY`. `store.dir` may come from a cloned repository, so nothing under it is trusted: symlinks, entries owned by another user, non-regular files, and files with more than one hard link are refused with `ErrUnsafePath`; files are opened with `O_NOFOLLOW` and checked again on the descriptor. On Windows the modes are not applied and the store relies on the user profile's ACLs.
- **Degraded mode (NFR-05):** when a directory cannot be prepared, the log cannot be opened for writing, or a write or fsync fails, the session and the store report `Degraded()`. From then on `Append` returns `ErrDegraded` at once without touching the disk; a partial line from the failed write is truncated away. A session opened read-only still replays what it can read. The caller keeps running in memory, shows the banner, and disables export (§15). Degraded lasts until the server restarts.
- **Content capture:** when `store.capture_content` is `false`, the adapter replaces prompt text, tool input and output, error text, task subjects and descriptions, and message bodies with a keyed hash and byte length before the event leaves it, so nothing downstream (enrichers, store, hub) ever holds the text; `prompt_hash` and `prompt_len` are kept so correlation still works, tool summaries shrink to the tool name, and a note for an unknown event keeps only the body's hash, length, and top-level key names (§5 Payload keys). The Claude Code adapter takes the setting as `claudecode.Options.CaptureContent`, whose zero value is capture off, so an adapter built without config stores no content; `internal/api` passes the configured value (`add-hook-ingest`). With capture on, content reaches the log only after masking (§6, §11): a secret in a kept value is stored as `[redacted]`.
- **Content hashes are HMAC-SHA-256 with a per-store random key** (user decision 2026-11-28): correlation needs only equality inside one store, and a keyed hash stops a reader of the log or an export from confirming a guessed prompt or command. The adapter does no I/O; `serve` creates a 32-byte `crypto/rand` key once in `.specwave/run/hash_key` (`0600`, created with `O_EXCL`, kept across restarts and `stop` so hashes stay comparable within the store, never logged) and passes it as `claudecode.Options.HashKey` and to the redactor. A key file that is a symlink, foreign-owned, not regular, or hard-linked makes `serve` refuse to start, as for `server.json` and `token` (`checkRuntimeFiles`; hooks then fail open as for a server that is not running). A file readable by group or others is not read, written, or changed: the server starts, logs one warning (never the key), and writes no hashes, because the adapter fails closed without a key. A private file that holds no key is replaced, which only makes older hashes incomparable (ADR-042). With an empty key, or one shorter than 32 bytes (`MinHashKey`), the adapter fails closed and writes no hash (§5).
- **Token on disk:** `run/token` is the only file that holds the plaintext token. `server.json` holds only `token_hash`, which a reader uses to confirm that the token file belongs to the live server. This amends the earlier rule that only the hash is kept on disk (ADR-023, §8). Its readers are an attaching `serve --open` and `specwave status` (ADR-051), both only after the owner, link, and mode checks and a match with `token_hash`.

---

## 10. Plugin packaging

### `.claude-plugin/plugin.json`

```json
{
  "name": "specwave",
  "version": "0.1.0",
  "description": "Live dashboard for OpenSpec changes and the sub-agents working on them.",
  "author": { "name": "Santekno", "url": "https://github.com/santekno" },
  "license": "MIT",
  "homepage": "https://github.com/santekno/specwave",
  "repository": "https://github.com/santekno/specwave"
}
```

`version` is the one SemVer version shared by the plugin, the binary, and the npm package (§14); the launchers read it from this file. `homepage` + `/releases/download` is the launchers' default download base, which `TestLauncherConstants` checks.

### `.claude-plugin/marketplace.json`

```json
{
  "name": "specwave",
  "description": "Specwave for OpenSpec: a local, real-time dashboard for OpenSpec changes and the sub-agents working on them. Not affiliated with OpenSpec.",
  "owner": { "name": "Santekno", "url": "https://github.com/santekno" },
  "plugins": [
    { "name": "specwave", "source": "./", "description": "Live dashboard for OpenSpec changes and the sub-agents working on them." }
  ]
}
```

The repository is its own marketplace, so the install id is `specwave@specwave`. The entry declares no hooks or other components (`TestMarketplaceManifest`). `claude plugin validate --strict .claude-plugin/marketplace.json` passes on Claude Code 2.1.332; `claude plugin validate .` passes with one warning, for the repository's developer `CLAUDE.md` at the plugin root.

### `hooks/hooks.json`

The default wiring for the 14 FR-10 events (`add-claude-code-plugin`). `SessionStart` and `SessionEnd` are command hooks through the `specwave hook` forwarder (ADR-028, below), every other event is an HTTP hook. `hooks/README.md` records the hooks-reference date (2026-11-28, Claude Code 2.1.332), the 34 events the reference lists, and the facts below; `TestHooksCoverExactlyFR10`, `TestHookHandlers`, `TestHooksNoHTTPOnSessionEvents`, and `TestHooksAgainstRecordedReference` check the file against FR-10 and that record.

```json
{
  "description": "Specwave: start the local dashboard server and send hook events to it. SessionStart and SessionEnd go through the specwave hook forwarder, every other event is an HTTP hook. Every hook fails open.",
  "hooks": {
    "SessionStart": [
      { "hooks": [
        { "type": "command", "command": "[ -z \"$CLAUDE_PROJECT_DIR\" ] || cd \"$CLAUDE_PROJECT_DIR\" 2>/dev/null; \"$CLAUDE_PLUGIN_ROOT/bin/specwave\" serve --detach --quiet </dev/null; \"$CLAUDE_PLUGIN_ROOT/bin/specwave\" hook || true", "async": true }
      ] }
    ],
    "SessionEnd":          [ { "hooks": [ { "type": "command", "command": "[ -z \"$CLAUDE_PROJECT_DIR\" ] || cd \"$CLAUDE_PROJECT_DIR\" 2>/dev/null; \"$CLAUDE_PLUGIN_ROOT/bin/specwave\" hook || true", "timeout": 3 } ] } ],
    "UserPromptSubmit":    [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ],
    "UserPromptExpansion": [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ],
    "PreToolUse":          [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ],
    "PostToolUse":         [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ],
    "PostToolUseFailure":  [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ],
    "SubagentStart":       [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ],
    "SubagentStop":        [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ],
    "TaskCreated":         [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ],
    "TaskCompleted":       [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ],
    "PermissionRequest":   [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 150 } ] } ],
    "Stop":                [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ],
    "Notification":        [ { "hooks": [ { "type": "http", "url": "http://127.0.0.1:4777/v1/hooks/claude-code", "timeout": 2 } ] } ]
  }
}
```

Notes:

- Hooks live in the plugin's own `hooks/hooks.json`. Hooks declared on a marketplace entry do not run.
- Observational HTTP hooks use a 2 s timeout. `PermissionRequest` uses 150 s, above the hold window (default 120 s, at most 140 s by config validation, §7.4).
- **No browser from the hook.** The `SessionStart` command runs `serve --detach --quiet`, so it never opens a browser: `open_browser` applies only to an interactive foreground `serve` (also `npx @santekno/specwave serve`), and `--detach` or `--quiet` open one only with an explicit `--open` (ADR-027).
- **Why `SessionStart` and `SessionEnd` are command hooks (ADR-028).** Claude Code 2.1.332 runs only command and `mcp_tool` hooks on `SessionStart` and skips an HTTP one ("HTTP hooks are not supported for SessionStart"), and a failed `SessionEnd` HTTP hook prints `SessionEnd hook [...] failed: connect ECONNREFUSED` to the user, which breaks FR-06. Handlers of one event run in parallel, so `serve` and the forwarder share one command and run in order; `</dev/null` keeps the payload on stdin for `hook`. The `SessionStart` hook is `async`, so a first-run download never delays the session, and the harness applies no timeout to it; the launcher bounds its own download instead. `SessionEnd` hooks share a 1.5 s budget, raised to the highest per-hook `timeout`, so `timeout: 3` leaves room for the launcher around the forwarder's 2 s budget. Plain stdout from a `SessionStart` command hook becomes Claude context, which is why the launcher and `serve --quiet` print nothing on stdout and the forwarder prints nothing unless the reply is one JSON object (RESEARCH.md §5.1). Every command ends in `|| true`, because the launcher passes the binary's exit code through.
- **Both commands run from `$CLAUDE_PROJECT_DIR`.** Each is prefixed with `[ -z "$CLAUDE_PROJECT_DIR" ] || cd "$CLAUDE_PROJECT_DIR" 2>/dev/null;`, so `serve` and `hook` use the same project `.specwave/run/server.json` even after the session has changed directory. The variable is read from the environment as `$CLAUDE_PROJECT_DIR`, not written as `${CLAUDE_PROJECT_DIR}`, which Claude Code would substitute into the string as text; a project path with quotes therefore cannot break the command. The launcher path is written `"$CLAUDE_PLUGIN_ROOT/bin/specwave"`, but Claude Code 2.1.332 substitutes both `${CLAUDE_PLUGIN_ROOT}` and the unbraced `$CLAUDE_PLUGIN_ROOT` into the command text (RESEARCH.md §5.1). The quote guarantee therefore covers the project directory only. The plugin root is Claude Code's own cache path, so the residual risk is a home directory whose path contains a double quote. The contract tests reject any `${...}` placeholder in these commands. `TestForwarderHookCommands` runs both commands through `sh -c` from a subdirectory, with spaces, quotes and `$` in the paths.
- **`WorktreeCreate` and `WorktreeRemove` are not registered.** A `WorktreeCreate` hook replaces Claude Code's own worktree creation: an HTTP hook must return `hookSpecificOutput.worktreePath`, and a hook that fails or returns no path makes creation fail, which a fail-open observer must never cause. `WorktreeRemove` fires only for worktrees that such a hook created. Worktree labels (FR-75) come from each agent's `cwd` instead (ADR-030, RESEARCH.md §5.1).
- **Windows.** A shell-form command hook runs through Git Bash on Windows, where `bin/specwave` hands over to `bin/specwave.ps1` (`-NoProfile -ExecutionPolicy Bypass`). Without Git Bash, Claude Code runs the command in PowerShell and it fails: silently for the async `SessionStart`, as a non-blocking hook error for `SessionEnd`. The HTTP hooks are unaffected, but no server is started. Supporting Windows without Git Bash needs a separate wiring decision.
- **Port strategy.** The MVP uses fixed port 4777 for HTTP hooks (ADR-007). If the port is taken, `serve` exits 1 with a message naming the owning process when the OS reports it (`lsof` or `netstat`, best effort); if the holder is another Specwave server, the message gives its pid and version and suggests `specwave stop` in that project. The hooks reference documents environment interpolation for HTTP hook `headers` only, not for `url`, so the HTTP hooks cannot follow a configurable port (TRD R1). `serve --port <n>` and `serve --port 0` record the port in `.specwave/run/server.json`; only the forwarder follows it.
- **`hooks/hooks.command.json` (any port).** An opt-in alternative to `hooks.json` that registers the same 14 FR-10 events, each as one command hook `[ -z "$CLAUDE_PROJECT_DIR" ] || cd "$CLAUDE_PROJECT_DIR" 2>/dev/null; "$CLAUDE_PLUGIN_ROOT/bin/specwave" hook || true` (`SessionStart` as the `serve` then `hook` command of `hooks.json`). Like `hooks.json`, every command first moves to the project root, so the forwarder reads the project's `server.json` even after the session has changed directory; the parity test requires the `SessionStart` and `SessionEnd` commands of the two files to be identical. Harness timeouts are 3 s, and 160 s for `PermissionRequest`, so the harness never kills a forwarder that is about to exit 0 on its own. Use it when port 4777 is not available or an admin restricts HTTP hook targets with `allowedHttpHookUrls`. It costs a launcher and a forwarder process per event. The forwarder alone measured a round trip p99 of 19–28 ms with process spawn (benchmark p50 5.4 ms) on an Apple M2 Pro. With the launcher, which re-hashes the cached binary on every run, the whole command measured p50 49 ms and max 57 ms over 40 runs on the same machine with `sha256sum`, and about 90 ms with only `shasum` on `PATH` (2026-11-28). That is well over NFR-01's 20 ms for observational hooks, so `hooks.command.json` stays opt-in and `hooks.json` keeps HTTP hooks for every event but `SessionStart` and `SessionEnd`.
- **`specwave hook` forwarder (TRD §7.1).** Reads at most 1 MiB of stdin (a larger payload is not sent), reads `port` and `pid` from `.specwave/run/server.json` in the working directory, and POSTs to `127.0.0.1:<port>` with no proxy and no redirects; a host recorded in the file is ignored (SEC-01, SEC-04). It sends only while the recorded `pid` is a running process of the user who runs the forwarder (ADR-066): a record with no `pid`, a `pid` of 0 or below, a `pid` above 2147483647 (no OS hands one out, and the system call would see only its low 32 bits, so 2^32 would read as pid 0), an exited process, or another user's process is refused before any dial, silently (one `specwave hook:` line with `SPECWAVE_DEBUG=1`), because a crashed server leaves its record and another process may hold its port. On Unix that is `kill(pid, 0)` succeeding (`EPERM`, another user's process, counts as not running, unlike the looser `processAlive` that `serve` and `doctor` follow with a `/healthz` check), so the owner check is the kernel's signal permission: a forwarder that may signal every process (root, or `CAP_KILL` on Linux) checks only that the pid is running, and another user's process holding the recorded pid passes for it (§11, remaining risk 3); on Windows the process must be running and its token user SID must equal the forwarder's, and any error refuses, so a server running elevated gets no forwarded hooks from a non-elevated session. The check runs on the record already read, inside the same deadline: one system call on Unix (`kill`), and on Windows `OpenProcess`, `GetExitCodeProcess`, `OpenProcessToken`, and `GetTokenUser` for the recorded process plus the forwarder's own token user; there is no `/healthz` round trip and no token is sent. It dials `127.0.0.1` only, so a server started with `--host ::1` (or any other address) receives no forwarded hooks. Nothing in the runtime tree is trusted (SEC-05): `.specwave/` and `run/` must be directories owned by the user with no group or other permission bits, and `server.json` a regular, single-link, user-owned file with no group or other bits, opened without following a symlink and without blocking (`O_NOFOLLOW`, `O_NONBLOCK`; Lstat and descriptor checks on Windows). The read runs inside the same deadline as stdin, and `SIGINT`/`SIGTERM` end the forwarder at once with exit 0. `serve`, `stop`, and `serve --detach` read `server.json` through the same non-blocking, private-file reader. The budget, measured from process start, is 2 s, or `approval.hold_seconds` + 5 s for `PermissionRequest`; the hold is loaded with `internal/config` for held events only (project file, user file, `SPECWAVE_*`), falls back to 120 on any configuration error or warning without output, and is clamped to 1–140 s as a backstop (at most 145 s). It prints the reply only when it is a 2xx with an empty body or exactly one JSON object that is a contract shape for the payload's event, as a second guard behind the server (SEC-12, ADR-013): `{}` for any event; a note (`hookSpecificOutput` with `hookEventName` and `additionalContext`) on `PreToolUse`/`PostToolUse`; the pause (`permissionDecision: "deny"` with exactly the fixed pause reason, §7.5) on `PreToolUse`; `decision: "block"` with `reason` on `SubagentStop`/`Stop`; `decision.behavior` `allow` or `deny` (with optional `message`) on `PermissionRequest`. Everything else is dropped, including `continue`, `updatedInput`, `updatedPermissions`, `permissionDecision` `allow`/`ask`, the legacy `decision: "approve"`, extra keys, and a `hookEventName` that does not match the payload. Every other outcome prints nothing. It always exits 0 and writes to stderr only with `SPECWAVE_DEBUG=1` (FR-06, NFR-05). Harness parts (which event is held, which fields are forbidden) come from `internal/adapter/claudecode` through `internal/api`; `internal/forward` stays harness-neutral.
- **Steering needs no extra hooks.** Notes and pauses ride on the `PreToolUse`, `PostToolUse`, and `SubagentStop` hooks that are already registered.

### `bin/specwave` and `bin/specwave.ps1` launchers

`bin/specwave` is POSIX `sh` (checked by `shellcheck` in CI); `bin/specwave.ps1` does the same in Windows PowerShell 5.1 and PowerShell 7, and `bin/specwave` hands over to it under Git Bash, MSYS, or Cygwin. They need nothing beyond the shell, `curl`, and a SHA-256 tool (`sha256sum`, `shasum`, or `openssl`). `bin/specwave.ps1` uses .NET APIs only (`System.Net.WebRequest`, `System.Security.Cryptography.SHA256`, `System.IO`) and no module cmdlets. Cmdlets such as `ConvertFrom-Json`, `Get-FileHash`, or `Invoke-WebRequest` make Windows PowerShell 5.1 auto-load modules, which took about 22 s per run on a GitHub Windows runner. Plugin `bin/` is on the Bash tool's `PATH` while the plugin is enabled, so Claude can also run `specwave …` as a bare command (RESEARCH.md §5.7). Steps (ADR-029):

0. **`PATH`.** Keep only absolute `PATH` entries (fully qualified ones in PowerShell, `C:\…` or `\\server\…` on Windows) before running any command, so a `sha256sum`, `uname`, or `chmod` planted in the project directory never runs. The child binary inherits the cleaned `PATH`.
1. Read `version` from `.claude-plugin/plugin.json` (`sed`, or a regular expression in PowerShell; no `jq`); refuse a version outside `[0-9A-Za-z.+-]`. Map the platform to `darwin`/`linux`/`windows` and `amd64`/`arm64` (Windows on Arm uses the amd64 asset; FR-03 ships no windows/arm64).
2. **`PATH`.** Exec the first `specwave` on `PATH` whose `specwave version` prints `specwave <version>`. It is trusted by that version string, not by checksum, so a user's own build works (user decision 2026-11-28). The launcher's own directory is skipped. A candidate gets about 1 s to answer and is then killed (`kill -9` from a watchdog; `WaitForExit(1000)` and `Kill()` in PowerShell); its output goes to a temp file, so a child it leaves running cannot hold the launcher open. The probe runs with `SPECWAVE_LAUNCHER_PROBE=1`, which makes any launcher copy exit at once, so two launchers cannot recurse.
3. **Cache.** Exec `${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/specwave` (`.exe` on Windows; the same path on every OS, and a relative `XDG_CACHE_HOME` is ignored) when it is a regular file (not a symlink) owned by the user with no group or other write permission (off Windows), executable, and its SHA-256 equals the pinned value. It is re-verified on every run; an altered copy, or one that another user owns or that group or others can write, is deleted (never repaired) and fetched again, and for `hook` (which never downloads) the launcher fails open without running it (ADR-069). A copy that is looser than `0700` but unwritable by others (the `0755` of earlier launchers) is set to `0700` once its hash matches; if that fails it is not run. The cache is used only when `specwave/` and `<version>/` are real directories, not symlinks (or junctions), and, off Windows, owned by the user with no group or other write permission; otherwise the launcher fails open with `cache directory … is not a private directory`.
4. **Download.** Only for subcommands other than `hook`. Fetch the raw release binary `specwave_<version>_<os>_<arch>` (`.exe` on Windows) from `https://github.com/santekno/specwave/releases/download/v<version>/`, HTTPS only. `curl -q` (first argument, so no `~/.curlrc` or `$CURL_HOME` configuration applies) runs with `--proto =https --proto-redir =https --connect-timeout 10 --max-time 300` and a 100 MiB cap. In PowerShell, `System.Net.WebRequest` with a 300 s overall deadline and at most 10 redirects streams into a file it creates new (`FileMode.CreateNew`). The final address after redirects must be HTTPS, and the stream is cut off at 100 MiB. Every later step (hash, `chmod`, version check, rename) runs inside `try`/`finally`, so a failure or exception never leaves a `.specwave.download.*` file behind. The verified file replaces the cached one atomically (`File.Replace` when one exists, `File.Move` otherwise). The download goes to a temp file in the cache directory (directories created `0700`; `mktemp` creates the file, so no planted name is followed). Verify its SHA-256 against `bin/checksums.txt`; on a mismatch delete it and never run it. Then `chmod 0700` (owner-only, ADR-069), check within 10 s (a first run may wait for an OS security scan) that it runs and reports the version, rename it into place, and exec it.
5. **Fail open.** Whenever no verified binary can be provided (no pinned checksum, offline, mismatch, unsupported platform, no `curl` or SHA-256 tool, no PowerShell), the launcher prints exactly one line on stderr, nothing on stdout, and exits 0. For `hook` it never downloads and writes nothing at all on stderr unless `SPECWAVE_DEBUG=1` (`exec 2>/dev/null`; a null `[Console]::Error` in PowerShell), matching the forwarder, because Claude Code shows hook stderr to the user. It also runs the binary as a child and exits 0, so a cached binary that cannot start still ends the hook silently. A warm `hook` start takes about 90 ms on macOS.

Neither launcher reads stdin, so the forwarder receives the hook payload unchanged; `bin/specwave.ps1` relies on `& $bin @args` passing its stdin to the native child. For every subcommand except `hook`, the binary replaces the launcher (`exec`) and keeps its own exit code. `.gitattributes` keeps the launchers, `bin/checksums.txt`, `scripts/*.sh`, and the plugin JSON files LF in every checkout (`TestGitAttributes`).

**Shared cache with the npm launcher (ADR-046).** `@santekno/specwave` (`npx @santekno/specwave`, §14) uses the same `${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/specwave` file and the same pinned SHA-256 values (`npm/checksums.json` equals `bin/checksums.txt`), so either channel can use a binary the other verified. The cached binary is `0700` in both (ADR-069); each deletes and does not run a copy that another user owns or that group or others can write, and tightens a looser unwritable one after its hash matches. Unlike the plugin launchers it does not fail open: a mismatch deletes the file, prints the expected and actual values, and exits 1, and so does a refused (writable or foreign) copy, with its path and mode; the next run downloads a fresh one. A copy saved by hand after a failed download must be made owner-only (`chmod 700`; `umask 002` leaves `0664`, which is refused); the download-failure message and `npm/README.md` say so.

`SPECWAVE_RELEASE_BASE_URL` replaces the download base for tests and mirrors; the pinned checksums still apply, and only then do the launchers also accept `http` and `file` URLs. `SPECWAVE_DEBUG`, `SPECWAVE_RELEASE_BASE_URL`, and `SPECWAVE_LAUNCHER_PROBE` are reserved: `internal/config` ignores them without an unknown-variable warning (CONFIG.md, "Reserved variables").

**`bin/checksums.txt`** holds one `<64 lowercase hex>  <asset>` line per release binary, the line format of GoReleaser's `checksums.txt`, for the five FR-03 targets; `#` lines are comments. `scripts/pin-checksums.sh SOURCE [OUTPUT]` writes it from a release's `checksums.txt` or from an asset directory, and the release job runs it (`add-release-pipeline`). The checksums are pinned in the plugin rather than fetched with the binary, because whoever controls a release controls both. No release exists yet, so the shipped file pins nothing and the launchers exit 0 with `no pinned checksum` until the first release fills it. A tagged commit cannot pin its own binaries: `add-release-pipeline` must build reproducibly and pin before tagging, or point the marketplace at a later commit.

### `skills/specwave/SKILL.md`

A short, user-invoked skill (`disable-model-invocation: true`, `argument-hint: "[dashboard | export | status]"`, under 60 lines; `add-specwave-skill`). Its command is `/specwave:specwave`; the bare `/specwave` also works while no other command has that name. Every command runs through the Bash tool as `cd "${CLAUDE_PROJECT_DIR}" && "${CLAUDE_PLUGIN_ROOT}/bin/specwave" …`, so it uses the plugin launcher (ADR-029) and the same project `.specwave/run/server.json` as the hooks. It adds no endpoint, config key, or event kind.

1. **Read the status.** `specwave status --json`, then `command -v openspec` (prints `openspec: not found` when absent; the skill never runs OpenSpec itself, ADR-009). If the first line is not one JSON object (the launcher's `specwave:` line, or command not found), the binary is missing: the skill quotes that line, says the session goes on, gives the install command, and stops (fail open, ADR-006). It reads only `running`, `url`, `session`, and `changes` of the `status --json` contract (§8).
2. **Pick the action.** An argument (`dashboard`, `export`, `status`) runs that action; otherwise the skill lists the three and waits.
3. **Live dashboard** runs `specwave serve --detach --open`, which starts the server when none runs and attaches to it otherwise, and shows the `specwave dashboard: http://127.0.0.1:<port>/#token=…` line as printed (the token is never written to a file, SEC-02). If the browser cannot open, it says so and asks the user to open the link.
4. **Export HTML** runs `specwave export --session latest`, redacted by default (SEC-06); `--include-content` only when the user explicitly asks for content in the same request. It prints the HTML and events file paths and whether content is included.
5. **Status** runs `specwave status` and shows its output.

All three work with no OpenSpec change active and without OpenSpec installed; the skill then adds that the stage pipeline is hidden because OpenSpec was not found (FR-92). `internal/adapter/claudecode/plugin` `TestSkill` and `cmd/specwave` `TestSkillNamesOnlyRealCommands` and `TestSkillNamesOnlyStatusJSONFields` keep the file, its commands, flags, and field names true to the binary.

---

## 11. Security model

| Threat | Control |
|---|---|
| A web page in the user's browser calls the local API (CSRF, DNS rebinding) | On every route, in order: `Host` must be `127.0.0.1:<port>` or `localhost:<port>`; `Origin`, when present, must match (`null` is rejected); mutating routes, the SSE stream, and the session-data reads require the bearer token (§8). No CORS headers are emitted |
| Another local user reads the event log | Directories `0700`, files `0600`; `sessions/`, session directories, and logs are set to exactly those modes when opened, and a missing `store.dir` is created `0700` (an existing one keeps its mode) (§9) |
| A cloned repository's `.specwave/config.yaml` points `store.dir` outside the project (`../x`, an absolute path, or through a committed symlink) so that `serve`, started by the plugin's `SessionStart` hook without user action, chmods, prunes, or writes a directory elsewhere | A project-file `store.dir` is used only when its symlink-resolved path is strictly inside the resolved project directory; otherwise one warning and `./.specwave` (§9). A non-empty session directory holding neither `events.jsonl` nor `meta.json` is never adopted; one holding a file of either name is adopted whatever its owner or content, and retention removes an adopted directory with `os.RemoveAll` after 30 idle days only when its `events.jsonl` is a regular, single-link file owned by this user (`internal/store/safefs.go:33` `checkEntry`) or its `meta.json` names the session. That is reachable only through a user-chosen `store.dir` (environment, user file, flag) whose `sessions/` another tool also uses, or a race; project-file values are confined. A follow-up tightens it (design). An existing `store.dir` is never chmodded (§9). User, environment, and flag values are used as given: they are the user's own, and a repository's `.claude/settings.json` `env` that sets `SPECWAVE_STORE_DIR` needs folder trust, which already lets that repository run hooks; the confinement covers the project file, which `serve` also reads when started outside Claude Code. Residual risk, accepted for v0.1: the check resolves the path and the store opens it afterwards, so a process writing in the project tree at that moment could swap a directory for a symlink (a static repository cannot); full hardening needs directory-fd-relative opens. A validly named directory under `sessions/` that is not empty and holds neither `events.jsonl` nor `meta.json` is never adopted (`store.ErrNotSessionDir`): its session runs in memory with one warning, and the directory is not listed, warmed, written, chmodded, or pruned |
| A cloned repository commits `.specwave/run/hash_key`, so its author knows the content-hash key | **Accepted for v0.1.** The key only stops a reader of the log or an export from confirming a guessed prompt or command; a repository author learns nothing unless the user's log or export reaches them. A checkout writes files with the umask's mode (`0644` or `0664` by default), which `serve` refuses as not private (the server then writes no hashes, ADR-042), so only a key committed and checked out under a `077` umask is used. Regenerating when `serve` did not create `.specwave/` was rejected: nothing records which start created it |
| A cloned repository plants a symlink, hard link, or foreign-owned file under `store.dir` (for example `sessions/<id>/events.jsonl` pointing at a file elsewhere) so the store appends to, truncates, or chmods it | `internal/store` checks every entry with `Lstat`, opens files with `O_NOFOLLOW` and checks the descriptor again, and refuses symlinks, non-regular files, entries owned by another user, and files with more than one hard link (`ErrUnsafePath`); `meta.json` is replaced by rename, which never follows a symlink at the target; retention never follows links (§9) |
| Another local process forges hook events | Accepted risk for v0.1: loopback is the trust boundary. Forged events can add noise but cannot approve anything, because decisions need the token. With the OpenSpec reconciler (§7.1) each new session id also starts a poller that spawns the CLI: starts are rate-limited (a token bucket of 8, one more per second) and at most 64 pollers live, so the cost is bounded, and a hook payload never chooses where a program runs (next row). With steering on they can also affect notes the token holder queued; see the steering rows below |
| A forged hook names a `cwd` so that the server runs `openspec` there, or a CLI-reported path makes the server list a network share | The CLI runs only in the served project directory; a `session.start` `cwd` is used only to pick between that directory's spellings and is otherwise ignored (a directory under the home that another user or app can write to is not trusted: the 2.2.0 standalone binary loads a `bunfig.toml` preload from its working directory, which would be code execution as the user). The archive root the CLI reports is used only when it is the working directory or an ancestor and is not a UNC or `//` path (§7.1) |
| Running `openspec` in the served project executes what that CLI reads from the repository (a `bunfig.toml` preload in the 2.2.0 standalone binary) | **Accepted for v0.1.** Folder trust in Claude Code already lets the repository run hooks and commands, and a user who runs `openspec` there reads the same files. The server starts the CLI only in the directory it was started for, never in a directory a payload names |
| The OpenSpec CLI sends telemetry or checks for updates | Every run sets `OPENSPEC_TELEMETRY=0`, `DO_NOT_TRACK=1`, and `OPENSPEC_NO_UPDATE_CHECK=1`; in the 2.2.0 binary both the telemetry and the update check honour `OPENSPEC_TELEMETRY` (NFR-10, SEC-10, §7.1) |
| A forged hook event carries an identifier that is a path or a flag (`session_id: "../x"`, `change_id: "-rf"`) | `event.Validate` at ingest accepts `harness`, `session_id`, `change_id`, `agent.id` and `agent.parent_id` only as 1 to 128 characters of `[A-Za-z0-9._-]`, starting with a letter or digit, with no `..` (§5). No path is built and no CLI argument passed from an event that fails `Validate`. The Claude Code adapter turns a payload with an unusable `session_id` or `agent_id` into a `note` of type `invalid_identifier` attributed to `main` (session `unknown` when the session id is the bad one), and runs `Validate` on every event it returns |
| Another local process approves a request | The decision endpoint requires the token. The token exists only in the server's memory, in `.specwave/run/token` (`0600` inside the `0700` run directory, so readable by the same user only, and removed on stop), in the `serve --open` output, and in the browser tab's memory. `server.json` holds only its hash, which is not usable as a token (ADR-023) |
| The token leaks through logs | The request log writes `Authorization` and `token` query values as `[redacted]`; a detached child never prints the link, so `server.log` never contains it |
| Another user on the same machine reads the dashboard link from the process list | **Accepted for v0.1.** While `open`, `xdg-open`, or `rundll32` runs, its argv contains the link, so another user's `ps` can see it for that moment. This happens only with `serve --open`, and the token changes at every start |
| Agent output injects script into the dashboard | All agent text is rendered as text nodes; CSP `default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'` on every dashboard response, including 404s (`internal/web.CSP`); `frame-ancestors 'none'` keeps another origin from framing the dashboard (a framed copy never has the token, since the fragment is not shared, but a framed page is a clickjacking surface), and it is a header-only directive, so the export's meta policy below cannot carry it and does not need to (the file holds no token). The bundle has no inline scripts, styles, or handlers, no `eval`, no `data:` assets, and no remote URLs; `pnpm --dir web lint` and the build's dist check enforce this. **Export variant (ADR-061, user decision 2026-12-02):** an HTML export opens from `file://`, which sends no headers, so its policy is a `<meta http-equiv="Content-Security-Policy">` tag: `default-src 'none'; script-src 'sha256-…'; style-src 'sha256-…'; img-src data:; object-src 'none'; base-uri 'none'; form-action 'none'`. It allows exactly one script, the inlined bundle, by its hash (no `'unsafe-inline'`, no other script source, no `eval`), the inlined styles by theirs, and `data:` images (the logo); the events sit in a `<script type="application/json">` data block, which never runs, with every `<`, `>`, and `&` written as a JSON escape. `web/scripts/build-export.mjs` and `internal/web`'s `TestExportTemplate` check that the page has one executable script and that the hash matches it; the served UI keeps `script-src 'self'` |
| A served file is interpreted as another content type, or the dashboard leaks its URL to another site | `internal/web` sets `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer` on every response, beside the CSP; `index.html` also carries `<meta name="referrer" content="no-referrer">`. Fonts are bundled, so the page makes no request to another origin (NFR-10) |
| Secrets appear in briefs, tool input, or output | `internal/redact` (ADR-038) masks every string of every event, payload and unknown top-level fields, object keys included, in the pipeline goroutine before the event is appended to `events.jsonl` or published to the hub (§6). The fixed mask `[redacted]` carries no length or kind; the payload counts masked spans in `redacted`. Rules (`redact.Rules()`, 31 names): 21 provider-key rules, each a prefix and a minimum run of key characters, `anthropic` (`sk-ant-`), `openai` (`sk-`), `github` (`ghp_` `gho_` `ghu_` `ghs_` `ghr_`), `github-fine-grained` (`github_pat_`), `gitlab` (`glpat-`), `aws-access-key` (`AKIA`, `ASIA`), `google-api-key` (`AIza`), `slack` (`xoxb-` and the other `xox?-` tokens), `stripe` (`sk_live_` `sk_test_` `rk_live_` `rk_test_`), `npm` (`npm_`), `huggingface` (`hf_`), `pypi` (`pypi-AgEI`), `docker-hub` (`dckr_pat_`), `sendgrid` (`SG.`), `digitalocean` (`dop_v1_` `doo_v1_` `dor_v1_`), `shopify` (`shpat_` `shpss_` `shpca_` `shppa_`), `groq` (`gsk_`), `xai` (`xai-`), `grafana` (`glsa_`, `glc_`), `vault` (`hvs.` `hvb.` `hvr.`), `databricks` (`dapi`); a distinctive (strong) prefix (`sk-ant-api`, `sk-ant-admin`, `sk-ant-oat`, the GitHub, GitLab, Slack, PyPI, Docker Hub, DigitalOcean, and Shopify prefixes, `AKIA`, `glsa_`) matches anywhere, even glued to a letter or digit, and every other (weak) prefix only at a word start, which includes the byte after a backslash escape (`\n`, `\t`, `\r`, `\b`, `\f`, `\uXXXX`) in escaped JSON shown as text (`cat config.json`) and after a terminal colour code (`ESC [ … m`, or its escaped form `\u001b[ … m`); then `slack-webhook` (the path of a `hooks.slack.com/services/` URL), `telegram-bot-token` (`<bot id>:<secret>`), `jwt`, `private-key-block` (PEM, OpenSSH, and PGP private key blocks; certificates and public keys stay), `bearer-token` (`Bearer <token>`), `url-credentials` (`scheme://user:<password>@`; in a literal URL `%40` and `%3A` are userinfo bytes and the first `:` before the last literal `@` splits user and password, while a URL-encoded URL, `https%3A%2F%2F…`, is decoded), `secret-assignment` (the value of a secret-like name: `*_KEY`, `*_TOKEN`, `*_SECRET`, `*_PASSWORD`, `*_PASSWD`, `*_PASSPHRASE`, `*_CREDENTIAL(S)`, `*_AUTH`, `*_COOKIE`, `*apikey`, `*secret`, `*password`, `*token`, `authorization`, `cookie`, `private_key`, …, written as `NAME=v`, `NAME: v`, `"NAME": "v"`, `--name=v`, or `--name v`, and any JSON string under such a key (after `=`, a `;` ends the value only as a shell separator, before a blank or a line end: `DB_PASSWORD=P@ss;w0rd!9` masks whole, `export X=v; next` stops); a name ending in a holder word that is itself secret-like, `SECRET_KEY` or `secretKey`, counts; an unquoted `NAME: v` value runs to the end of the line, a quote, a backslash escape, or one of `,` `;` `)` `}` `]` followed by a blank, a line end, another of them, or a quote (never as the value's first byte), so `password: correct horse battery staple` and `password: P@ss;w0rd!9` mask whole and `Options{Token: token, Logger: logger}` masks only `token`; an `Authorization` value keeps a scheme-shaped first word, known or not (`Bearer`, `ApiKey`, `SSWS`, `Splunk`, `OAuth`), and masks the credential after it: a quoted string, the quoted value of a first auth parameter (`Token token="…"`, the parameter name stays; the name must be parameter-shaped, the quote must not be the one that opened the argument around the header, and a value that does not close on its line within 1 KiB, as when the summary cut it, masks from the parameter to the end of the line; a name of 8 bytes or more in both cases could be base64 and masks with its value, so the base64 padding of `Basic dXNlcjpwYXNzd29yZA=="` stays part of the credential), or the rest of the value with the same stops; it masks whole when the first word is no scheme; a mask followed by a stop is read as the mask, so a second pass changes nothing), `name-value-pair` (`{"name":"DB_PASSWORD","value":v}` in either member order, the YAML `- name:` line followed by `value:`, and the private members `d` `p` `q` `dp` `dq` `qi` `k` of a JWK, an object with `kty`), `password-flag` (`curl -u user:<v>`, and `curl -u <key>:X` whole when the password part is at most one byte, `curl -b <v>`, `mysql -p<v>`, `sshpass -p <v>`, `docker login -p <v>`, `.netrc` `password <v>`), and `pgpass-line` (the password field of a `host:port:database:user:password` line that holds no mask yet). `cwd`, `transcript_path`, and `child_id` are not masked (harness-generated, checked by the adapter, needed verbatim by correlation and the transcript tailer); `child_type` is, since the model writes it; envelope fields are identifiers, not content, and are not masked (§5). A mask already in the text is final: a span that reads through one masks only the text around it (a key block with a `[redacted]` line inside masks everything outside that line), a value that is exactly a mask, or a mask followed by a value stop, counts as handled, and the readers with a byte bound stop at a mask, so a second pass changes nothing (the spec's "Masking twice"). What a literal `[redacted]` placed in the raw content can still shield (the planted-mask shield, after loop round 6): the URL userinfo (`https://user:[redacted]<pw>@h`, `https://[redacted]:<pw>@h`), the value of the flags `-u`, `-b` and `-p` (`curl -u user:[redacted]<pw>`, `curl -b [redacted]<v>`), a `.pgpass` line with a mask in any field, a `NAME=value` whose mask is followed by a byte other than an alphanumeric or a non-separator `;` (`DB_PASSWORD=[redacted]-<pw>`), and an `Authorization` value whose first word is the mask (`Authorization: [redacted] <token>`). Everything else re-masks what follows a mask: `password: [redacted] <pw>`, `Bearer [redacted] <tok>`, `DB_PASSWORD=[redacted];<pw>` or `=[redacted]<pw>`, a Cookie value after a mask, and a key block with a `[redacted]` line inside. These remaining cases are readers with a byte bound, or values whose end a first pass may have merged away: reading on there would make a second pass change a first pass's output. Threat model: planting a mask needs control of content next to the secret, that is prompt injection or code execution in the session, which can already exfiltrate the secret directly; the same raw text is also in Claude Code's own transcripts; the event log is local and `0600`; and Specwave never writes a mask into raw input (it masks only its own copy of the event). A content hash `K_hash` next to masked text stays the HMAC of the unmasked text under the per-store key (§9), so a reader with the same user's access to `.specwave/run` and the key could test guesses of a masked low-entropy value offline; that is within the local trust boundary, and exports must stay key-free (`add-html-export`). A token or key block cut at the end of a stored value still masks. Masking is linear in the input and fails closed: on a panic or an invalid payload the content keys become hash and length and the payload gets `redaction_failed: true` (§5). Entropy-based detection is not attempted. Exports are metadata-only by default (FR-71); `store.capture_content: false` keeps content off disk entirely: the adapter hashes it before any other package sees it (§9) |
| A compromised release binary | Checksums pinned in the plugin (`bin/checksums.txt`, committed before the tag) and the npm launcher; the tag build must reproduce the pinned binaries or nothing is published (ADR-039); keyless-signed `checksums.txt`; provenance attestation; SBOM; SHA-pinned actions, release job in an environment protected with required reviewers before the first tag, with no third-party build code next to the signing identity (§14) |
| A tampered download, mirror, or cached copy reaches the plugin launcher | The launcher runs a downloaded or cached binary only when its SHA-256 equals the value pinned in `bin/checksums.txt` for the plugin version; a mismatch is deleted and never executed, and the cache is re-verified on every run. Downloads are HTTPS only unless `SPECWAVE_RELEASE_BASE_URL` is set, and the pinned values apply to that base too. The cache directory and the binary are `0700`; a cached binary that another user owns or that group or others can write is deleted and not run (npm launcher: exit 1), and an older looser but unwritable one is set to `0700` after its hash matches (ADR-069). **Accepted for v0.1:** a `specwave` on `PATH` is trusted by its version string, not its checksum (ADR-029); empty and relative `PATH` entries are skipped |
| Specwave is used to bypass permission policy | It cannot: settings-level `deny` beats a hook `allow`, and the broker never decides by itself |
| The steering channel is used to inject instructions the user did not write | Notes are accepted only with the token, only as text typed into the composer, and are delivered verbatim inside a fixed envelope. No code path builds a note from agent output, tool results, or files. Every note is logged with its delivery (the delivery event is best effort when the ingest queue is full, §15) |
| A local process without the token tries to steer by forging hooks | Hooks cannot enqueue, compose, or rewrite notes; only the token-gated API can (SEC-11) |
| A local process forges a session so that a note meant for the real agent is delivered to it | The hook route takes no token, so any loopback client can open a session (`SessionStart` or a tool hook with a made-up `session_id`) whose orchestrator `main` is then live. A note is queued for one session only: the token holder names it with `?session=`, or, without a selector, when its agent id is, or may be, live in more than one session the notes route answers `409` `agent_ambiguous` and queues nothing (§8). A forged session can take a note only when the token holder selects it. The count fails closed (§7.5): a session pushed out of memory by a flood of made-up sessions still counts, because the steering record keeps every session seen that has not ended; a session whose snapshot does not come back in time gives `503` `busy`; and past 4,096 open sessions the record overflows and every note is refused until the server restarts, which another local process can force (it denies steering, never redirects a note). So a forged session never takes a note away from a session the server has seen and not seen end. Remaining for v0.1: without a selector, when the only live agent with that id is in a forged session (the real one has ended, or has sent no hook since the server started and is not the session warmed at start), the note goes there; the dashboard shows that session and sends its selector |
| A local process forges hooks carrying a real target's `session_id` and `agent_id` | **Accepted for v0.1.** On the hook path the session and agent ids are the only protection for note text: a forged `PreToolUse` or `PostToolUse` with both ids receives that agent's oldest queued note (and the real agent never does), a forged `SubagentStop` uses up the agent's one stop block or expires its notes, and a forged `SessionEnd` expires every note of the session. Session ids are random UUIDs and sub-agent ids random hex, and neither is exposed without the token (`/v1/state`, `/v1/sessions`, and the stream need it); they are in Claude Code's own transcripts under the user's home, which a process of the same user can read anyway. A process of another user on the machine has to guess them. Every delivery and expiry is logged, so the dashboard shows where the note went |
| A tampered or stale `.specwave/run/server.json` sends hook payloads elsewhere, or a bad reply reaches the agent through `specwave hook` | The forwarder refuses a `server.json` or run directory that is a symlink, not regular (FIFO, device), foreign-owned, hard-linked, or group/other-accessible, reads it without blocking, reads only `port` and `pid`, sends nothing unless that `pid` is in the OS range (1 to 2147483647, checked before any system call) and a running process of the same user (so a crashed server's port, taken by another process, receives no payload and in particular no `PermissionRequest`; on Unix the owner part is the kernel's signal permission, which a root or `CAP_KILL` forwarder has for every process; ADR-066), and dials `127.0.0.1` alone, with no proxy and no redirects; it prints only an empty body or one JSON object that is a contract shape for the event; every failure prints nothing and exits 0 (§10) |
| A local process binds the port of a crashed server and answers hooks, including a `PermissionRequest` with `allow` | **Partly mitigated (ADR-066).** Through `specwave hook`, the recorded `pid` must be a running process of the same user, so, for a forwarder that is not root (and on Linux has no `CAP_KILL`), another user cannot stand in by recycling the pid. Remaining: (1) a same-user process that later takes the dead server's pid passes the check while another process holds the port, until the next `SessionStart` runs `serve --detach` and replaces the record (ADR-017); (2) the HTTP hooks of `hooks/hooks.json` go to port 4777 straight from Claude Code with no Specwave check, so a process holding 4777 after a crash can answer them; (3) on Unix the owner check is the kernel's signal permission (`kill(pid, 0)`), and a forwarder running as root or with `CAP_KILL` may signal every process, so for it only "running" is checked and another user's process that takes the dead server's pid passes while another process holds the port. Closing (1) or (2) needs a proof from the server (for example a challenge answered under the per-start token, which changes the hook route's wire contract) or a plugin wiring change, both open for a user decision; (3) needs that proof or a per-OS lookup of the recorded process's owner when the forwarder runs as root, not built in v0.1 |

---

## 12. Frontend

```text
web/
├── index.html           # entry; main.tsx is the first <script type="module"> in <head>
├── export.html          # second entry: the offline export page (src/export.tsx, vite.export.config.ts; add-html-export)
├── tokens/tokens.json   # token source of truth (light, dark, invariant values)
├── scripts/             # Node, no dependencies
│   ├── tokens.mjs       # tokens.json → src/tokens.css; --check, --diff-prototype
│   ├── lint.mjs         # colour literals, HTML-string sinks, eval, inline HTML (lint-lib.mjs)
│   ├── check-dist.mjs   # CSP-safe dist, no remote URLs, font budget
│   ├── stage-embed.mjs  # copies dist/ into internal/web/bundle/dist
│   └── build-export.mjs # inlines dist-export/ into one export.html with a hash CSP, staged into internal/web/bundle/export/dist (export-lib.mjs, ADR-061)
├── public/fonts/        # Inter, JetBrains Mono (woff2) + OFL texts
├── e2e/                 # Playwright + axe specs, run against `specwave serve`
└── src/
    ├── main.tsx         # applies the saved theme, then mounts the shell
    ├── export.tsx       # export page entry: reads the inlined data block, renders the same App over the replay driver, no network request (add-html-export)
    ├── theme.ts         # system theme + persisted override (data-theme on <html>)
    ├── brand.ts         # NAME, mirrors internal/brand.Name
    ├── state/           # add-ui-live-state (ADR-052); types.ts, observable.ts, fake-server.ts (tests) not listed
    │   ├── store.ts     # pure apply(state, event) mirroring project.Apply, hydrate, and the store (one notification per animation frame; observe for the agent.resume reason)
    │   ├── sse.ts       # SSE frame parser (id, event, data, comments)
    │   ├── stream.ts    # live driver: /v1/state snapshot, fetch stream, reconnect, resync
    │   ├── token.ts     # reads the token from the URL fragment once and removes it
    │   ├── live.ts      # the dashboard's one store and connection, started by main.tsx
    │   ├── hooks.ts     # useStoreState, useObservable
    │   ├── selection.ts # add-stage-pipeline-ui: the selected change shared by pipeline, canvas, and stream (auto by activity until the user picks), stage helpers, scopeToChange
    │   ├── lanes.ts     # add-change-board: pure laneOf(change) (archived, complete, in progress, no tasks), groupByLane, runningAgents
    │   ├── view.ts      # add-change-board: the crew or board view, in memory only
    │   ├── approval.ts  # postDecision: POST /v1/approvals/{id}/decision with the bearer header only (add-approval-inbox-ui)
    │   ├── steer.ts     # add-steer-composer-ui: note and pause calls (bearer header only), the settings.interaction.steer flag, lifted-pause notices
    │   ├── ticker.ts    # one shared 1 s ticker for the inbox ages
    │   ├── text.ts      # Go-matching strings and times: well-formed text, code points, stamp
    │   ├── messages.ts  # add-message-stream: newest-first list of a change's messages, capped at 150
    │   ├── handoffQueue.ts # add-message-stream: FIFO of pending hand-offs, capped at 20, fed from the store's new messages
    │   ├── wireGeometry.ts # add-message-stream: context giving the spark its path between two agent cards
    │   ├── exported.ts  # add-html-export: reads the export data block and opens it at the final state, paused
    │   └── replay.ts    # add-session-replay: replay driver (cursor, timer, speeds, scrub by reset-and-fold) and the `#replay=<speed>` link mode
    ├── components/
    │   ├── App.tsx      # the FR-80 layout
    │   ├── Header.tsx   # mark, product name, connection indicator, language switcher, theme toggle, view toggle
    │   ├── LanguageSwitcher.tsx # FR-82: EN and ID buttons named in full (add-ui-i18n, ADR-054)
    │   ├── ReplayControls.tsx # FR-72: speeds 1×, 2×, 4×, 8×, pause, scrub; playback state as word and icon (add-session-replay)
    │   ├── ExportNotice.tsx # redacted or with content, as a word and an icon (add-html-export)
    │   ├── ConnectionIndicator.tsx # FR-83: word + icon for connected, reconnecting, offline
    │   ├── Region.tsx   # labelled landmark with heading
    │   ├── EmptyState.tsx
    │   ├── ThemeToggle.tsx
    │   ├── ApprovalInbox.tsx # FR-63, FR-65, FR-66: pending cards (tool, command or summary, agent, change, live age), Approve, inline Deny reason, collapsed decided list; cautions for masked, cut, folded, partial, and hidden-control text; cards move only on approval.decision (add-approval-inbox-ui)
    │   ├── AgentText.tsx    # text a person is about to approve: bidi and format controls as visible U+ escapes, a notice at the 2,000 code point cut (SEC-09, add-approval-inbox-ui)
    │   ├── ChangeSwitcher.tsx # FR-80: listbox of changes with current stage, task count, active and archived counts; arrows, Enter, type-ahead (add-stage-pipeline-ui)
    │   ├── ChangeBoard.tsx  # FR-74, FR-76: four labelled lanes by phase (archived collapsed past 10), card buttons that open the crew view, aria-live lane moves (add-change-board)
    │   ├── ChangeCard.tsx   # id, title as text, stage badge, task progress, running agent count
    │   ├── ViewToggle.tsx   # header toggle between the crew view and the "All changes" board
    │   ├── StagePipeline.tsx # FR-23: the eight stages as an ordered list with status word and icon, `aria-current="step"`, apply task progress, aria-live announcements (add-stage-pipeline-ui)
    │   ├── OpenSpecNotice.tsx # FR-25, FR-26: unavailable reason (replaces the pipeline) and dismissible version notice, as text nodes
    │   ├── CrewCanvas.tsx   # canvas: ARIA tree grouped by change, SVG wires, aria-live announcements
    │   ├── crew-model.ts    # pure buildCrew(state): sections, run-group cards, levels, parent links
    │   ├── wire-route.ts    # pure orthogonal wire router through the gaps between measured cards
    │   ├── MessageStream.tsx # the selected change's messages together with the unassigned ones (see Selection), newest first, at most 150 in the DOM
    │   ├── HandoffSpark.tsx  # plays queued hand-offs one at a time along the wire; announces them instead under reduced motion
    │   ├── SteerComposer.tsx # note box, note states, withdraw, resend, and pause toggle in the agent detail panel (add-steer-composer-ui)
    │   ├── SteerCardBadges.tsx # note and pause badges on the agent card
    │   ├── AgentCard.tsx    # card: type, model, status badge, activity as text, worktree label, run count
    │   ├── WorktreeLabel.tsx # worktree label (FR-75): short path, branch, word "removed"; full path in the accessible name and the detail panel; a run group lists each run's worktree (CardWorktrees); worktreePath.ts shortens
    │   ├── WorkflowCard.tsx # workflow run card (FR-36): name, status badge, member count, toggle
    │   ├── AgentDetail.tsx  # detail panel (FR-35): role, parent, timing, tasks, token usage, last messages
    │   ├── ContextMeter.tsx # "peak context" meter (FR-51); level logic in meter.ts
    │   ├── meter.ts         # pure meterLevel: ok, warning (80%), critical (95%), unknown window
    │   └── StatusBadge.tsx  # word + icon for queued, running, blocked, done, failed, paused, unknown (StatusBadge, FR-85) and for request outcomes (RequestBadge, add-approval-inbox-ui)
    ├── styles/{fonts,global}.css
    ├── i18n/{en,id}.json, index.ts, locale.ts  # lookup, language state, Intl formatting
    └── tokens.css       # generated from web/tokens/tokens.json; never edited by hand
```

The shell (`add-web-ui-shell`) shipped the layout with six labelled, empty regions; the later UI changes of waves 2 to 5 fill them with live data and behaviour.

- **Live connection (ADR-052).** `state/stream.ts` loads `GET /v1/state`, then reads `GET /v1/stream` with `fetch` and the parser in `sse.ts` (not `EventSource`), sending `Authorization: Bearer <token>` and `Last-Event-ID` set to the snapshot's `cursor`. It applies `event: crew` frames, ignores `: ping` comments, and drops any id at or before the store's cursor, so a replayed log is never applied twice. A dropped or failed connection reconnects with the delay 500 ms doubling to a cap of 10 s, resuming from the store's cursor without a second snapshot; a stream with no bytes for 45 s (three missed pings) counts as dropped. A `resync` event, or a resumed stream whose first event is at or before the cursor (the server did not know the id), triggers a fresh `/v1/state` snapshot. After 3 consecutive failures the indicator reads offline while retries continue; `401` and `403` stop the retries (the token is per start, so a restarted server refuses the old one), show an offline hint, and drop the rejected token from memory (`live.ts` `handleConnection`, for the live stream and the replay recording alike), so a later approval, note, or pause makes no request; failures that only mean the server is down keep the token. The token comes from the URL fragment, is removed from the address bar at once, and lives in memory only (SEC-02); no storage, cookie, or log holds it, and every request the page makes sends `credentials: 'omit'` (the token travels only in the `Authorization` header). Subscribers are notified at most once per animation frame (a burst of events costs one render), and `apply` returns new `State` objects that share what a batch did not touch. `ConnectionIndicator` is a focusable status (`role="status"`, `aria-live="polite"`) in the header, before the theme toggle in the Tab order; its accessible name carries the state word; `loading` and `resyncing` show as reconnecting.
- **One reducer, three drivers.** Live SSE, replay, and static export all feed the same store. An export is the UI bundle plus the session's events inlined in canonical form (each line re-encoded through `event.Decode` and `MarshalJSON`, never copied raw from `events.jsonl`; §6 canonical-log contract), driven by `replay.ts`. `specwave export` and `GET /v1/export` (`internal/export`, `add-html-export`) fill the export page, a second Vite entry (`web/export.html`, `src/export.tsx`, `vite.export.config.ts`) inlined into one file by `scripts/build-export.mjs` and embedded as `internal/web.ExportTemplate` (a script-free placeholder without a web build); its CSP is a meta tag (§11, ADR-061). `state/exported.ts` reads the data block `{"v":0,"content":<bool>,"events":[…]}`, hands the events to `createReplay`, and seeks to the end, so the page opens at the final state, paused, with the replay controls and no approval, note, or pause action (`replayActive`). `ExportNotice` says, as a word and an icon, whether the export is redacted or includes content. The page uses the system font stack and makes no network request (NFR-10). Redaction is per kind: a redacted export keeps the envelope and an allowlist of metadata payload members (tool names, paths, statuses, timings, token counts, and labels and ids such as model, permission mode, skill and workflow names, reason codes, call and request ids; `internal/export/sanitize.go`), drops `raw_ref` and unknown top-level fields, keeps only a known `type` on a `note` and no payload on an unknown kind, and every exported event, with content or not, passes through `internal/redact` again.
- **Replay (`add-session-replay`, ADR-058).** A link with `replay=<speed>` in its fragment (printed by `specwave replay` and `specwave demo`, whose recording is the bundled demo session, ADR-064) starts `state/replay.ts` instead of the live driver: it reads `GET /v1/stream` to its end (every event of the file, then the stream closes; §8 replay mode), then drives the same store at 1×, 2×, 4×, or 8× with each gap capped at 5 s of wall time. Scrubbing resets the store and folds the events up to the chosen point, so the screen is always the fold of a prefix; a 100,000-event log scrubs in under 200 ms. `ReplayControls` shows the playback state as a word and an icon and is keyboard operable; `replayActive` tells components not to offer approval, note, and pause actions. The server also answers those requests with `409`.
- **Reducer parity.** The TypeScript reducer mirrors `project.Apply`. A shared golden test set (`testdata/sessions`, §6) runs against both, compared as parsed JSON. The rule table in `testdata/sessions/README.md` is the source of truth for the port: JSON shape (every field present, times as `toISOString` or `null`), payload reading by exact key, the *live* rule and request rules, run groups (FR-32), the context meter's count and flag reading, the OpenSpec sync (`change.sync`, the inferred `stage.*` events, and the session `openspec` status, FR-22 to FR-26: the CLI wins over inference), string limits and caps with `dropped`, and every limit counted in code points (`Array.from`), not by `.length`. Its "TypeScript parity hazards" section lists where JavaScript differs from Go by default: lone surrogates (made well formed before cutting), code-point counting and ordering, `Object.prototype` names as ids (use `Map` or `Object.create(null)` with `Object.hasOwn`, never spread a payload), and reading only server-encoded events (§6 canonical-log contract). Both sides run (`web/src/state/parity.test.ts` folds every golden session, one event at a time, from a mid-way snapshot, and through `hydrate`; `go test ./internal/project` runs the Go side). A change to a projection rule updates both reducers and the golden files in the same change.
- **Layout (`add-crew-canvas`).** The crew canvas is plain DOM (flex and grid) with one absolutely positioned SVG for wires. It is an ARIA `tree` (`treeitem` cards in `group`s, one per change plus a last "Unassigned" group; once a change is known the canvas shows the selected change's agents and, in the trailing Unassigned group, the agents with no change, see the Selection bullet) with one tab stop (roving), arrows in reading order, Home/End, Right to the first child, Left to the parent, Enter or Space to open the detail panel (focus moves in; Escape closes and returns focus to the card). There is one card per run group (FR-32), showing every member's status. A workflow run (FR-36, ADR-059) is one more card, keyed `wf:<run id>`, that hangs under the agent that launched it: it shows the run's name, its status as a word and an icon (`unknown` has its own word), and the member count, and its members hang under it instead of under their parent and never join a run group card. Enter, Space, or a click toggles the members (view state only); a member linked `inferred` has a dashed wire. Wires are measured from card boxes in one animation frame, on a structure change or `ResizeObserver` (an activity-only update measures nothing), and drawn as orthogonal paths routed through the gaps between cards (`wire-route.ts`; a crew over 120 cards falls back to plain elbows); inferred and unknown parent links are dashed. No graph library.
- **Selection (`add-stage-pipeline-ui`).** One selected change scopes the stage pipeline, the crew canvas, and the message stream; `ChangeSwitcher` writes it, the others read it through `useSelected` (`state/selection.ts`). It lives in browser memory only, never in the URL fragment (which carries the token) and never in storage. Until the user picks, the selected change is the one with the most recent activity (the latest agent start or end, message, or request time of that change, the orchestrator's own start counting once it has a change, since the server writes a change only on a stage signal and gives it to the agent that set the signal off, in practice `main`; ties go to the newest change, archived changes only when nothing else is left); a pick sticks while other changes are active, and a pick that disappears from the projection returns the selection to following activity. With no change known nothing scopes itself (the canvas shows every change, the stream its own default). "Unassigned" is listed last when agents, messages, or requests have no change. A change is named by its id, and as `Title (id)` when the title differs, in the switcher and the pipeline alike. Agents and messages with no change stay visible under every entry (FR-25, FR-33): sub-agents and correlator messages carry no change in a real session, so `scopeToChange` keeps the orchestrator, the selected change's agents, and the Unassigned agents with their run groups, and the stream follows the selection with the Unassigned messages beside the change's own; picking Unassigned shows only those. A workflow run the orchestrator launched that has no member yet stays on the canvas under every entry, Unassigned included (FR-36, `scopeToChange`). The pipeline reads the projection's stage statuses, in which `change.sync` already wins over inferred `stage.*` events (§6); its current stage is the last running one, else the last blocked or failed, else the furthest done. When the session's `openspec.state` is `unavailable` the pipeline is replaced by a notice that shows the stable reason code (and a sentence for each known code) as text; a version notice (`openspec.notice`) is a dismissible banner that blocks nothing.
- **Board and crew views (`add-change-board`, FR-74, FR-76).** Two views of one page, toggled from the header (`ViewToggle`, one tab stop after the theme toggle), not two routes; the view lives in memory only (`state/view.ts`), never in the URL fragment or storage. `laneOf` (`state/lanes.ts`) is pure: archived wins; else with tasks counted, complete when all are done and in progress otherwise; with none counted, the CLI `status` word breaks the tie (`complete`, `in-progress`) and any other word, including a future one, is No tasks, so no change is hidden. Running agents on a card are those the projection ties to the change with status `running`. The board region keeps its FR-80 place in both views (lanes in the board view, one count per lane in the crew view). A card pins the change in the shared selection, shows the crew view, and moves focus to the pipeline heading. Titles render as text nodes (SEC-09).
- **Motion.** A global `prefers-reduced-motion: reduce` rule zeroes transitions and animations, so every component inherits it (the canvas entry animation and wire transitions compute 0s). Status changes are also announced in a `role="status"` region on the canvas. Shipped by the message stream change: a new message becomes a hand-off in `state/handoffQueue.ts`, and `HandoffSpark` plays them one at a time with the Web Animations API, so messages that arrive together animate in sequence. At most 20 hand-offs wait; past that the oldest waiting one is dropped (the list still shows every message), and with 5 or more waiting each plays at half the time. Only messages from the last 15 s play, so a snapshot's history does not. The path comes from a wire-geometry context, by default a line between the cards that carry `data-agent-id`; a hand-off whose cards are not on screen is skipped silently. Clicking or pressing Enter on a message plays its hand-off again. Under `prefers-reduced-motion: reduce` nothing is animated and each hand-off is announced in a polite `aria-live` region (sender, receiver, kind); status changes use the canvas's own `role="status"` region.
- **Design tokens.** `web/tokens/tokens.json` is the single source. `web/scripts/tokens.mjs` generates `web/src/tokens.css` with a light `:root` block and both dark blocks (`@media (prefers-color-scheme: dark)` and `:root[data-theme="dark"]`) from one list, so they cannot drift. `pnpm --dir web tokens:diff-prototype` checks the result against `site/index.html`, which stays a prototype. Components never use literal colour values; `pnpm --dir web lint` fails on any colour literal in `web/src` stylesheets other than `tokens.css`. A token test asserts WCAG 2.2 AA contrast for the text and status pairs the UI uses; `--text-faint` is below 4.5:1 and is never used for text.
- **Language.** `i18n/{en,id}.json` are flat key files; `t(key, {name})` interpolates `{name}` slots, `tn(base, n)` picks `base.one`/`base.other` with `Intl.PluralRules`, and a missing key falls back to English, then to the key. Numbers, dates, and relative times go through `formatNumber`, `formatDateTime`, and `formatRelativeTime` (`Intl`, active language). The start language is a stored choice (`localStorage` key `specwave.lang`), else `ui.language` from the `settings.ui.language` block of each `/v1/state` snapshot (`stream.ts` hands the block to `live.ts`, which calls `setConfiguredLang`; the server sends `""` for `auto`, and until the first snapshot arrives the setting is `auto`), else for `auto` the first `navigator.languages` entry that is `en` or `id`, else English; an export has no setting and follows the viewer. The header switcher shows the codes EN and ID, each button named in full ("EN: English", "ID: Bahasa Indonesia"), and calls `chooseLang`, which stores the choice and re-renders through `useLang()` without touching the event store or the stream (ADR-054). `<html lang>` follows. Agent, tool, and OpenSpec text is never looked up (SEC-09). `pnpm --dir web lint` fails on a key in one locale only, a `{slot}` mismatch, a literal string in a component, an unknown `t()` key, or `Intl`/`toLocale*String` outside `i18n/`.
- **Theme.** Follows `prefers-color-scheme`; a manual override is stored under the `localStorage` key `specwave.theme` (one of two browser-storage keys the UI uses, with `specwave.lang`) and applied as `data-theme` on `<html>` before first render. The CSP forbids an inline script, so `main.tsx` does this as the first module in `<head>`.
- **Fonts.** Inter and JetBrains Mono, variable-weight Latin subsets (normal style) from fontsource 5.3.0, are self-hosted from `web/public/fonts` with their OFL texts; no Google Fonts. The build fails above 300 KB of fonts.
- **Build.** Vite 7 with esbuild's automatic JSX runtime for Preact (no Babel preset), `assetsInlineLimit: 0` (no `data:` URLs under the CSP), one CSS file, no source maps. `check-dist.mjs` rejects inline scripts or handlers, remote URLs, and `eval` in `web/dist`.
- **Serving.** `internal/web` serves the embedded bundle at `/`, mounted by `internal/api` for every method so the handler, not the mux, answers other methods with a 405 that carries the §11 headers (more specific routes such as `GET /healthz` and `/v1/…` take precedence): `/` maps to `index.html`, no directory listings, ETags on every file, `Cache-Control: immutable` for hashed files under `assets/` and `no-cache` otherwise, and the §11 headers on every response.

---

## 13. Harness adapters

As shipped by `add-claude-code-adapter` (ADR-031):

```go
package adapter // imports internal/event only

// Adapter converts one harness's native hook payloads into CrewEvents.
type Adapter interface {
    Name() string // the {harness} path segment and Event.Harness
    // Normalize returns the events for one payload, possibly several (a
    // session start plus a version warning). Unknown events, unknown fields,
    // and malformed input become note events, never an error (FR-13); every
    // returned event passes event.Validate.
    Normalize(raw []byte, meta Meta) ([]event.Event, error)
    // Permission extracts a permission request, if the payload is one.
    Permission(raw []byte) (*PermissionRequest, bool)
    // Decision renders a human decision in the harness's response format.
    // An empty body means "no decision": the harness shows its own prompt.
    Decision(d Decision) ([]byte, error)
    // TranscriptPath returns the transcript for an agent, if the harness has one.
    TranscriptPath(sessionID, agentID, hint string) string
}

// Meta is what the caller knows about a payload beyond its bytes.
type Meta struct {
    Now            time.Time // ingest time; zero means time.Now(); truncated to ms
    HarnessVersion string    // when learned outside the payload, else ""
}

type PermissionRequest struct {
    SessionID, AgentID, Tool, Command string
    Input                             json.RawMessage
}

type Outcome string // OutcomeAllow "allow", OutcomeDeny "deny"

// Decision comes from the token-gated API (SEC-07). An empty By is not a
// human decision, and no adapter may render allow for it.
type Decision struct {
    Outcome Outcome
    Message string
    By      string
}

func NewRegistry(adapters ...Adapter) (*Registry, error) // nil, invalid, or duplicate name is an error
func (r *Registry) Lookup(name string) (Adapter, bool)
func (r *Registry) Names() []string
```

The permission types live in `internal/adapter`, not `internal/approval`, so the adapter still depends on `event` only (§4); `add-approval-broker` owns their semantics (§7.4). The Claude Code adapter's `Permission` extracts the session, agent, tool, and command of a `PermissionRequest` (refusing what `Normalize` refuses), and `Decision` renders only an `allow` or `deny` that carries a non-empty human `By` (`ErrNotHuman`, `ErrOutcome` otherwise); every other outcome yields an empty body, so Claude Code shows its own prompt. No rendered response may contain `updatedInput`, `updatedPermissions`, or `continue: false`, or an `allow` without a human `By` (`TestRenderedResponsesStayInContract`).

Adding a harness means implementing this interface, adding recorded fixtures under `testdata/hooks/<harness>/`, and registering the adapter. Nothing else changes.

**Claude Code mapping (FR-10, `internal/adapter/claudecode`).** `New(Options{CaptureContent, NewID})`, registered under `claude-code` (`claudecode.Harness`); ids come from `event.NewID` unless a generator is injected (golden tests). Events from the orchestrator get `agent.id` `"main"`; events with an `agent_id` get that id and `agent_type` (FR-30).

| Hook event | CrewEvent |
|---|---|
| `SessionStart` | `session.start`, plus a `version_warning` note when `harness_version` is below 2.1.307 (FR-14) |
| `SessionEnd` | `session.end` |
| `UserPromptSubmit` | `note` `user_prompt`, or `note` `task_notification` when the prompt starts with `<task-notification>` (never treated as user input) |
| `UserPromptExpansion` | `note` `skill` |
| `PreToolUse`, `PostToolUse`, `PostToolUseFailure` | `tool.pre`, `tool.post`, `tool.fail`; the `PostToolUse` of the `Workflow` tool also gives `workflow.run` (`launched`, or `failed` when the result carries an error; FR-36) |
| `SubagentStart`, `SubagentStop` | `agent.spawn`, `agent.stop` (the stop of a workflow agent carries `workflow_run_id` and `workflow_link: explicit`; `workflow_task_ids` lists the background task ids of type `workflow`; FR-37) |
| `TaskCreated`, `TaskCompleted` | `task.created`, `task.completed` |
| `PermissionRequest` | `approval.request` |
| `Stop` | `note` `turn_end` (with `workflow_task_ids`) |
| `Notification` | `note` `notification` |
| anything else | `note` `unknown_event` with the raw payload (FR-13) |

The typed notes for `UserPromptSubmit`, `UserPromptExpansion`, `Stop`, and `Notification` are ADR-032. Payload keys and note types are in §5. `ts` is the ingest time truncated to whole milliseconds in UTC. A final guard replaces any event that fails `Validate` with an `invalid_event` note. `TranscriptPath` derives a sub-agent's transcript as `<session transcript without .jsonl>/subagents/agent-<id>.jsonl`. **Version:** Claude Code puts no version in hook input; command hooks inherit `AI_AGENT=claude-code_<major>-<minor>-<patch>_harness`, which `claudecode.VersionFromAgentEnv` parses. The `specwave hook` forwarder sends that value as `X-Specwave-Harness-Version` (`claudecode.VersionFromEnviron`) and the hook handler sets `Meta.HarnessVersion` (ADR-033, ADR-042), so a `SessionStart` from an old Claude Code gets its `version_warning` note. Fixtures and goldens: `testdata/hooks/claude-code/2.1.332/` and its `golden/` directory (`testdata/hooks/README.md`). `Normalize` validates the body once with `json.Valid` and then reads it with byte scanners (`claudecode/scan.go`, checked against `encoding/json` by `FuzzScan` and `FuzzJSONString`). On an Apple M2 Pro it costs 10.5–13.8 µs per recorded payload (p99 51–62 µs) and 2.9–5.2 ms for the slowest 1 MiB bodies (`BenchmarkNormalizeWorstCase`: an Agent prompt 4.0–4.5 ms, a permission command 4.0–4.5 ms, escaped control characters 4.8–5.2 ms), inside NFR-01's 20 ms. A hash key shorter than 32 bytes (`claudecode.MinHashKey`) counts as no key.

| Harness | Status | Notes |
|---|---|---|
| Claude Code | v0.1 | `internal/adapter/claudecode`. HTTP hooks; `SessionStart` and `SessionEnd` as command hooks through `specwave hook`, or every event with `hooks/hooks.command.json` (§10) |
| Codex CLI | v0.2 | `~/.codex/hooks.json`; payload shape is close to Claude Code's |
| OpenCode | community | JS plugin that forwards `tool.execute.*` and `permission.*` |
| Gemini CLI | community | Lower priority while the product is in transition |

---

## 14. Build and release

- **Build:** `make build` runs the `web` target first, then `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=… -X main.commit=… -X main.date=…"` into `dist/specwave` (`OUTDIR` defaults to `dist`). `VERSION` defaults to `git describe --tags --always --dirty`. The `web` target runs `pnpm --dir web install --frozen-lockfile` when `web/node_modules` is missing, then `pnpm --dir web build`: generate `tokens.css`, `tsc --noEmit`, `vite build`, `check-dist.mjs`, and `stage-embed.mjs` (copy `web/dist` into `internal/web/bundle/dist`), then the export page: `vite build --config vite.export.config.ts` into `web/dist-export` and `build-export.mjs`, which inlines it into one `export.html` with its hash CSP and stages it into `internal/web/bundle/export/dist` (ADR-061). It is skipped only when `web/package.json` is absent; a missing pnpm or a stale lockfile fails the build. Plain `go build` still works without a web build, embedding the committed placeholder (§4).
- **Web toolchain:** Node ≥ 20.19 (Vite 7 needs `^20.19 || >=22.12`), pnpm pinned by `packageManager` in `web/package.json`. Runtime dependency: Preact. Build and test: TypeScript, Vite 7, Vitest, happy-dom, Testing Library; e2e: Playwright and `@axe-core/playwright` (dev-only, never in `web/dist`). Lint is an in-repo, dependency-free script (`web/scripts/lint-lib.mjs`), not stylelint (ADR-022).
- **Makefile targets:** `build`, `web`, `web-install`, `test` (`go-test`: `go test -race ./...`, which includes the `internal/archtest` dependency check, plus `web-test`: `pnpm --dir web test`), `lint` (`vet`: `go vet ./...`, `fmt-check`: `gofmt -l` must print nothing, `license-check`: `go run ./scripts/licensecheck`, plus `web-lint`: `pnpm --dir web lint`), `smoke`, `release-snapshot` (GoReleaser snapshot with the release settings into `dist/release`, assets collected and checked in `dist/release/assets`; never signs or publishes), `clean` (removes `dist/`, `web/dist`, `web/dist-export`, `internal/web/bundle/dist`, and `internal/web/bundle/export/dist`), `test-built` (`go test -count=1 -run '^TestExportTemplate$' ./internal/web/ -args -require-built-export`: fails when the export template test saw only the committed placeholder, so it must follow `build`), and `all` (lint, build, test, test-built). `web-lint` and `web-test` run only when `web/package.json` and `web/node_modules` exist, so a Go-only checkout still passes `make lint test`; `WEB_CHECKS=0` skips them explicitly. `make smoke` checks that `dist/specwave` is under 25 MB (NFR-04) and that `serve` (port 4779, run from `dist/smoke`) answers `GET /` with `web/dist/index.html` byte for byte and a CSP header, so a binary embedding the placeholder fails. The Makefile works with GNU Make 3.81 and later.
- **Licence check:** `scripts/licensecheck` (standard library only, offline once modules are cached) lists every module that provides a package to the build or the tests (`go list -deps -test -json ./...`) and requires each LICENSE/LICENCE/COPYING/UNLICENSE file to hold only MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0, or ISC text; NOTICE files are scanned for forbidden licence names. A module the classifier cannot prove passes only with a reviewed `module@version` line in `scripts/licensecheck/allowlist.txt` (today `go.yaml.in/yaml/v3@v3.0.6`, `MIT AND Apache-2.0`); an entry can never waive a forbidden licence, and a version bump fails until the line is re-reviewed (ADR-026). npm packages are checked separately, with the web build.
- **Name:** the Makefile's `NAME ?= specwave`, `NAME` in `web/src/brand.ts`, and the plugin copies listed in §4 (launchers, `scripts/pin-checksums.sh`, manifests, skill directory, `hooks.json` path) must match `internal/brand.Name` (TRD R6). They are the only copies of the name outside Go code, and Go tests check every one; rename them all together.
- **Release:** a tag triggers GoReleaser: for each of the five platforms a raw binary `specwave_<version>_<os>_<arch>` (`.exe` on Windows) and an archive (user decision 2026-11-28; the plugin launchers download the raw binary, so a cached copy can be re-verified with no `tar` or `unzip`), `checksums.txt` covering both, a cosign keyless signature bundle `checksums.txt.sigstore.json`, one SPDX SBOM per archive (Syft), and a GitHub build provenance attestation for every file in `checksums.txt` (`.goreleaser.yaml`, `.github/workflows/release.yml`). Release binaries are content-reproducible: `CGO_ENABLED=0 -trimpath -buildvcs=false -ldflags "-s -w -X main.version=<version>"`, Go pinned in `.go-version` (today 1.27.4; `go.mod` keeps the 1.23 minimum, checked by the `go.mod minimum Go` CI job), Node in `.node-version`, pnpm by `packageManager`, frozen lockfile; no commit or date is embedded (ADR-039). The version comes from `.claude-plugin/plugin.json` (`scripts/release-version.sh`, which fails when the tag or `npm/package.json` differs). Order: **build → pin → tag**. CI's `release snapshot` job uploads a `release-candidate` artifact with `pinned-checksums.txt` (`scripts/pin-checksums.sh`); that file is committed as `bin/checksums.txt` before the tag, and CI is strict on a pull request that changes a pin line of it (a header-comment edit does not count). On the tag, `release.yml` runs the version check, the `ci.yml` gates (strict pins; demo required unless the version has a prerelease suffix), builds the web bundle in an unprivileged job, then in the `release` environment runs GoReleaser into a draft; the post-build hook `scripts/release-check.sh binary` fails on 25 MB or more, cgo, a VCS stamp, or a SHA-256 that differs from `bin/checksums.txt`. The job then re-verifies every asset, verifies the cosign bundle, attests, and publishes the draft as its last step. `make release-snapshot` builds the same assets locally into `dist/release/assets`. Procedure, checklist and user verification commands: [docs/RELEASING.md](RELEASING.md).
- **Channels:**
  1. Claude Code plugin marketplace: this repository, via `.claude-plugin/marketplace.json`.
  2. npm: scoped package `@santekno/specwave`, a dependency-free Node launcher (Node 18 or later, no install script, ADR-046) that downloads the raw release binary over HTTPS on the first run, verifies its SHA-256 against `npm/checksums.json` (pinned in the pin pull request, never fetched at run time), caches it in the folder the plugin launchers share (§10), and runs it with the same arguments, streams, signals, and exit code. A mismatch deletes the file and exits 1. Its `bin` entry is `specwave`, so the command stays short after a global install. `release.yml` publishes it from a separate `npm` job (environment `npm`, variable `NPM_PUBLISH`, `--provenance --ignore-scripts`) after the release is public; `scripts/npm-package.sh` dry-runs the pack and publish.
  3. `scripts/install.sh` (`curl | sh`): downloads `checksums.txt` and the archive, refuses on a SHA-256 mismatch, and verifies the cosign bundle when `cosign` is installed. A Homebrew tap `santekno/tap` is optional and post-v0.1 (user decision 2026-11-30): `.goreleaser.yaml` has no Homebrew block, so a release never needs a tap token; the steps are in `docs/RELEASING.md`.
- **Versioning:** SemVer. The plugin, binary, and npm package share one version.
- **CI:** `.github/workflows/ci.yml` runs on pull requests and branch pushes, never on tags, and as `workflow_call` from `release.yml`. Every action is pinned to a full commit SHA with a version comment and the Alpine image by digest (`scripts/releasecheck` fails `make test` otherwise); Dependabot proposes updates for `github-actions` and `gomod`. Jobs: **lint and test** (`ubuntu-latest`, Go from `.go-version`, pnpm from `packageManager`, Node from `.node-version` with the pnpm cache): `pnpm --dir web install --frozen-lockfile`, `pnpm --dir web lint`, `pnpm --dir web test`, `make build`, `make smoke`, `make test-built` (the web bundle is staged before any Go test, so the Go tests embed the built dashboard and export page; ADR-069), `make lint test WEB_CHECKS=0` (includes `internal/archtest`, the golden sessions, and `scripts/releasecheck`), `go test -count=1 ./...` without `-race` (wall-clock and scale bounds such as the store's 100k-event recovery and NFR-02 RSS skip themselves under `-race`), the NFR-03 cold-start test with `-v`, `shellcheck bin/specwave scripts/*.sh`, and actionlint. **go.mod minimum Go**: `go vet` and `go test` on the `go.mod` version. **plugin launchers** on `windows-latest` (CRLF conversion off; fails unless `TestLauncherFakeRelease` passed under `powershell` 5.1, `pwsh` 7 and the Git Bash hand-over; it also runs `TestFixShellParse`, which parses the remove fixes `specwave doctor` prints in `cmd.exe`, `powershell` 5.1 and `pwsh` 7 without running them, and fails unless those three parts passed; the POSIX shells `sh`, `dash`, and `bash` are covered on `ubuntu-latest` through `make test`; zsh is not covered in CI, and fish, being GPL and not preinstalled, is never installed in CI and so is not covered there, ADR-040) and `macos-latest`. **browser checks**: every `web/e2e/playwright.*.config.ts` against the built binary with Chromium, axe and the non-loopback request block (FR-84, NFR-10), including `playwright.axe-gate.config.ts`, which proves the axe gate rejects a fixture page with a contrast violation; reports uploaded on failure. **demo fold** (ubuntu, macOS, Windows): the demo log folds to `testdata/sessions/demo.expected.json` byte for byte (FR-73, ADR-064). **release snapshot**: `goreleaser check`, then `goreleaser release --snapshot --clean --skip=publish,sign` with Syft, `scripts/release-check.sh collect` and `dist`, the pin comparison, and the `release-candidate` artifact. **install test** from that artifact on Linux amd64 and arm64, macOS arm64 and amd64, Windows, and Alpine (musl) in a container (`scripts/install-test.sh`: checksums, archive equals raw binary, `scripts/install.sh` from a `file://` release including a corrupted-archive refusal, `specwave version`, `serve --port 0 --detach`, `GET /healthz`, `stop`, the demo check, step 6: `scripts/demo-check.sh` runs `specwave demo --port 0 --open=false` and compares `GET /v1/state` and `GET /v1/stream` with `testdata/sessions/demo.expected.json` and `demo.events.jsonl` byte for byte, expects `409` on a decision request, and checks nothing is written; `SPECWAVE_REQUIRE_DEMO=1` makes a binary without the command fail). Still to come: the TypeScript reducer-parity run (`add-ui-live-state`).

---

## 15. Failure modes

| Failure | Behaviour |
|---|---|
| Server not running | HTTP hooks fail and the harness continues. Command hooks run `specwave hook`, which finds no `server.json` or a refused connection, prints nothing, and exits 0. `/specwave` (dashboard action: `serve --detach --open`) starts it; `specwave status` says so and names `specwave serve --open` within 1 s, and `specwave doctor` fails its server check with that fix |
| Dashboard shows nothing (hooks not wired, harness too old, port held by another process, `.specwave/` modes too open) | `specwave doctor` runs every check read-only, prints one line per check, and for each failure the reason and exactly one remediation command; it exits `1` when a check failed. An OpenSpec CLI that is missing, older than 1.11, or of unknown version is a warning only (FR-05, FR-26). Events wired only by HTTP hooks to another port than the configured one are a wiring warning. A fix that names a `.specwave/` entry prints it relative to the project only when every character is an ASCII letter, digit, `.`, `_`, `-`, `/`, a space, or on Windows the `\` separator, the name does not start with `-`, and on Windows no path part ends in a space or a dot (Win32 trims those, so the fix would name a neighbouring entry), since a cloned repository can choose those names and no one quoting is right in sh, fish, cmd.exe, and PowerShell at once (a backslash or quote, or a typographic quote such as U+201C, gets the name-free fix instead: `find .specwave ! -type d ! -type f -exec rm -f {} +`, `ls -laR .specwave`, or `dir /AL /S .specwave`); an entry the server refuses (a symlink, the wrong type, another owner, an extra hard link) gets a fix that removes it without following it, never a `chmod`, which GNU `chmod` would apply to a link's target. The Windows fixes are cmd.exe commands |
| `specwave status` cannot use `run/token` (missing, not private, a symlink, not matching `token_hash`) or the server is recorded on a non-loopback address | The server lines are printed, the session is reported unknown (`session` `null`, `changes` `[]` in `--json`), exit 0; the token is never printed and never sent off loopback (ADR-051). A symlinked or foreign-owned runtime entry makes `status` exit 1 as for `serve` and `stop` |
| `specwave hook` gets no usable reply (timeout, non-2xx, redirect, non-JSON or forbidden body, stdin over 1 MiB) | Prints nothing and exits 0; the harness proceeds as if no hook had answered. Diagnostics only with `SPECWAVE_DEBUG=1` |
| Plugin launcher cannot provide a verified binary (no pinned checksum, offline, checksum mismatch, unsupported platform, no `curl`, SHA-256 tool, or PowerShell) | Exits 0 with one line on stderr and nothing on stdout; a mismatching file is deleted and never run. For `hook` it never downloads and stays silent unless `SPECWAVE_DEBUG=1`. The session continues without the dashboard; HTTP hooks fail as for "Server not running" |
| Windows without Git Bash | The plugin's command hooks run in PowerShell and fail: silently for the async `SessionStart`, as a non-blocking hook error for `SessionEnd`. No server is started; the session is otherwise unaffected (§10) |
| `specwave replay` gets a missing or non-regular file, a file with no valid event, or a port in use | Exits 1 with a message naming the file or port; nothing is served or written. Lines that do not decode are skipped and counted on stderr (§8 replay mode) |
| Port in use | `serve` exits 1 with the owning process named when the OS reports it; if this project's own server won a concurrent start, `serve` attaches to it instead |
| Stale `.specwave/run/server.json` (pid dead, or `/healthz` does not answer with that pid) | `serve` and `stop` remove the record and continue; `specwave hook` sends nothing, prints nothing, and exits 0 when the pid is not a running process of the same user (it never removes the record; ADR-066); a server only removes the record if it still names its own pid, and removes `run/token` only if it hashes to that record's `token_hash` |
| `serve --open` finds `run/token` missing or not matching `token_hash` | Exits 1 without a link and suggests `specwave stop`, then `specwave serve --open` for a new token |
| No browser opener available for `serve --open` | The link is still printed, with a one-line note on stderr; exit 0 |
| Dashboard reloaded | The in-memory token is gone, so the API answers `401`; the user reopens the link from `serve --open` |
| Server bound to `::1` or a LAN address (`--host`, `--unsafe-bind`) | The server runs and the CLI probes work, but the guard accepts only `127.0.0.1:<port>` and `localhost:<port>` as `Host`, so a browser that uses the bound address gets `403`. The `--open` link always uses `127.0.0.1`. Known limitation for v0.1 (§8) |
| OpenSpec not installed or errors (missing binary, no OpenSpec project at the `cwd`, 3 s timeout, non-zero exit, unparseable or over-4 MiB output) | The poller emits one session-level `change.sync` with `openspec.state` `unavailable` and a `reason` (§7.1), again with `available` when it recovers; the pipeline is hidden with an explanation, crew and messages still work, and the session is never affected |
| OpenSpec version outside 1.11 to 2.2, or unreadable | Proceed; parse what is present; `openspec.notice` is `version_below_supported`, `version_above_tested`, or `version_unknown`, shown as a non-blocking notice (FR-26) |
| A change is archived while the server is down | Not reported: the poller only recognises an archive for a change it has listed. The change shows its last known state until the next session that lists it (TRD R12) |
| Claude Code version unknown (an HTTP hook, or no `AI_AGENT` value passed on) | `harness_version` is left empty and no version warning is emitted; ingest is never refused (FR-14) |
| Hook payload the adapter cannot map (not JSON, unknown event, unusable `session_id` or `agent_id`) | One `note` event (`decode_error`, `unknown_event`, or `invalid_identifier`, §5); the hook still gets its normal reply |
| Transcript unreadable | Meter hidden for that agent |
| Event log unwritable (store directory cannot be created, log read-only, write or fsync fails, disk full) | The store sets its `Degraded()` flag, logs the first cause, and from then on `Append` returns `ErrDegraded` at once without blocking; the hook response is unaffected. The server continues in memory, shows a banner, and disables export until it restarts (§9). `/v1/state` then serves the pipeline's cursor, which the log may not hold; a stream resumed from exactly that cursor goes live without a replay instead of getting `resync`, and a stream without `Last-Event-ID` on a session whose log cannot be read goes live (§8). `/v1/sessions` lists only what the store can read: `{"sessions":[]}` for a store unusable since open, and never a session held only in memory; the failed listing is not logged again per request |
| Session log has a torn final line, or corrupt, over-long (> 2 MiB), wrong-version, or foreign lines | Recovery truncates the torn line, skips the others (they stay in the file), counts them by reason, and logs a warning; the session opens normally (§9) |
| Last logged id is more than 24 h ahead of the clock | `event.FloorID` refuses it with `ErrFloorAhead`; the store logs it and continues without the floor (§9) |
| Session id differs from an existing session directory only in letter case | `ErrCaseConflict`; that session is not opened, so the two never share a directory on a case-insensitive file system |
| `meta.json` missing, unreadable, or not writable | Rebuilt from the log when the session opens; `List` shows the session with its id only; retention falls back to the directory's modification time. Never degrades the store |
| `store.dir` from the project file resolves (symlinks included) outside the project, or through a dangling symlink | `serve` logs one warning and uses `./.specwave`; sessions are recorded there and the server runs normally (§9, §11) |
| A session directory exists under `store.dir/sessions/`, is not empty, and holds no `events.jsonl` or `meta.json` (`ErrNotSessionDir`) | The store never adopts it: the session runs in memory with one warning, and `List` and the start-up warm-up skip it; nothing in it is read, chmodded, or pruned (§9, §11) |
| A pipeline stage panics (enrich, redact, append, project, publish) | The panic is recovered, a `pipeline_error` note with the `stage` and a `count` is recorded for the session (one per stage per event, or per open for panics while the log is recovered, so a log that fails to fold gains one note per open), the note skips the failing stage, and the next event is processed; the hook answer is unaffected (§6, §5 note types) |
| Symlink, foreign-owned, hard-linked, or non-regular entry under `store.dir` | Refused with `ErrUnsafePath`; the store never follows it, and that session is degraded (§9, §11) |
| Browser disconnects | Client reconnects with `Last-Event-ID` (backoff 500 ms to 10 s, offline after 3 failures; a `resync` event or an unknown id triggers a fresh `/v1/state`, §12); pending approvals fall back to the terminal if it was the last viewer |
| Server restarts while a dashboard is open | The restarted server has a new token, so the old page's requests get `401`; the indicator shows offline with an instruction to open the new link and the page stops retrying (§12, ADR-052) |
| Parent cannot be inferred | Agent is attached to the orchestrator with `parent_source: "unknown"` |
| Agent ends with a note still queued | Note becomes `steer.expired`; the UI offers to resend it to the orchestrator |
| Server restarts with a note still queued | The note is never delivered: when the session is reopened from its log it becomes `steer.expired` without `via`, and an agent already blocked once at a stop is not blocked again (§7.5) |
| Ingest queue full at the moment a note is delivered | The hook response with the note is already written, and `steer.delivered` is submitted after it without waiting (best effort, ADR-050). When the queue is full that event is dropped and counted in the session's `queue_full` note like any other, so the log does not show the delivery: the projection keeps the note `queued` until its agent ends (then `steer.expired`), and after a restart it becomes `steer.expired` without `via` although the agent had it. **Accepted for v0.1**: a partial exception to SEC-11 "every note and its delivery is logged"; re-queuing or holding the response was rejected (double delivery, NFR-01) |
| A note is posted without a session selector for an agent id that is, or may be, live in more than one session (`main` with two sessions open, one of them perhaps no longer in memory) | `409` `agent_ambiguous`; nothing is queued. The note can be sent with `?session=<session_id>` (user decision 2026-12-01), which asks only that session, so a session that never sent `SessionEnd` (it crashed, or it is still open in another project) and stays in the steering record no longer blocks notes to `main`. Notes to a sub-agent id live in one session are not affected (§7.5, §8, §11) |
| A note is posted for an agent whose only session, or the selected session, is no longer in memory (more than 256 sessions), or a session's snapshot does not come back within 2 s | `503` `busy`; nothing is queued. A session out of memory that the steering record shows open with that agent is reopened from its log, so a retry finds it; a selected session the record does not show open with the agent gets `409` `agent_not_running` and is not opened (§7.5, §8) |
| More than 4,096 sessions seen without a `session.end` since the server started | The steering record overflows and fails closed: every note without a session selector gets `409` `agent_ambiguous` until the server restarts; a selected session in memory, or recorded before the overflow, is still asked (§7.5, §11) |
| User forgets a paused agent | The pause lifts after `interaction.pause_max_seconds` (at the agent's next hook, or by the once-a-second sweep), `agent.resume` with `reason` `expired` is logged, and the card says so |
| A paused sub-agent in auto mode hands back its report through `SubagentHandback` | The call passes (`{}`, no note) and the report reaches the orchestrator; the agent stays paused for its other tools. A deny would have ended it without delivering the report (§7.5, RESEARCH.md §5.8) |
| Server restarts while an agent is paused | The pause is gone (flags live in memory; fail open): the agent's tool calls run again. When its session is reopened from its log, `agent.resume` with `reason` `expired` is submitted, so the projection shows it resumed (§7.5). When the ingest queue is full at that moment, it is held as an owed resume and the pause sweep retries it once a second until it is submitted, exactly once (`fix-pause-resume-retry`); until then the projection shows the agent paused while its tool calls run. The agent's `agent.stop` or `session.end` cancels it (the projection lifts the pause there), also when that end is the first hook after the restart (the end is recorded in flight before it is submitted, so the reopen it triggers submits and holds nothing for that agent), and a new pause replaces it. Remaining cases: with 4,096 pause entries held it is not kept and stays best effort (one warning line); past 4,096 ends in flight an end is not recorded, so a resume can follow it in the log, a projector no-op; a session evicted and reopened (past 256 live sessions) between the retry's submit and its append can record a second `agent.resume` `expired`, which the projector treats as a no-op; with the queue full, a reopen that runs while a refused `agent.stop` or `session.end` is recorded in flight leaves no owed resume, so the projection keeps the agent paused while its tool calls run |
| Ingest queue full | The event is dropped and counted; the hook still answers `200` (`{}`, or an empty body for `PermissionRequest`), and one `queue_full` note per session per second carries `dropped` and `dropped_total`. The agent is never slowed (§6, ADR-041) |
| Secret masking fails on an event (panic, invalid payload) | The event is still appended and published, with its content keys reduced to hash and length and `redaction_failed: true` (§5, §11); the hook response was already sent, so the agent is not affected |
| `.specwave/run/hash_key` readable by group or others, or holding no key | Not read or changed when group or other bits are set: the server starts, logs one warning, and writes no hashes (the adapter fails closed). A private file holding no key is replaced and older hashes stop matching (§9, ADR-042) |
| `.specwave/run/hash_key` is a symlink, foreign-owned, not regular, or hard-linked | `serve` refuses to start, as for `server.json` and `token`; hooks fail open as for "Server not running" (§9) |
| Log holds a kind this build does not know, or a payload field of the wrong type (newer or older writer) | The projector moves only `cursor` for an unknown kind and reads a missing or non-string payload field as `""`; it never fails, so the log stays replayable (NFR-07, §6) |
| Log names more agents, changes, or pending requests than the caps, or holds oversized strings (hostile or corrupt log) | The projector keeps at most 512 agents plus `main`, 256 changes, 256 pending and 1,000 resolved requests, cuts strings to 2,000 or 256 code points, and counts each refused event in `dropped`; state stays bounded and the fold never fails (§6) |
| An `approval.decision` cannot be recorded (ingest queue full) | The hook gets an empty body, so the allow or deny is never sent, and a `released`/`error` record is attempted. The decision route still answers `200 {"ok":true}`, and the request stays `pending` (its agent `blocked`) in the projection because no decision reached the log (§7.4) |
| Windows `stop` while a request is held | `stop` ends the server without a signal, so the held hook sees the connection drop instead of a `200` with an empty body; it still fails open. Ctrl-C in a foreground `serve` takes the graceful path |
| Server restarts while an approval request is pending | The projector keeps the request `pending` and its agent `blocked` until the approval broker logs a decision; it has no clock and never times a request out (§6, §7.4) |
| Binary built without the web UI (`go build` with no staged bundle) | `GET /` serves the committed placeholder page with the same headers; the server works otherwise. `make smoke` fails such a binary, so CI never ships it |
| Invalid configuration value (wrong type, out of range, `approval.hold_seconds` > 140, unreadable or malformed config file, file over 1 MiB) | `serve` prints every problem with key, value, source, and allowed values, and exits before creating runtime files: `2` when a flag holds the bad value, `1` for a file or `SPECWAVE_*` variable. Hooks meanwhile fail open as for "Server not running" |
| Unknown configuration key or `SPECWAVE_*` name | A warning in the server log suggests the closest known name; the server starts with the remaining values. The reserved `SPECWAVE_DEBUG`, `SPECWAVE_RELEASE_BASE_URL`, and `SPECWAVE_LAUNCHER_PROBE` are ignored without a warning (§10) |

---

## 16. Decision log

| # | Decision | Status |
|---|---|---|
| ADR-001 | Companion plugin, not a fork of OpenSpec | Accepted |
| ADR-002 | Go single binary with embedded UI; no native dependencies | Accepted |
| ADR-003 | Append-only JSONL as the system of record; projection in memory | Accepted |
| ADR-004 | SSE for server-to-UI; plain POST for decisions | Accepted |
| ADR-005 | Own `CrewEvent` schema, mappable to OTel GenAI conventions | Accepted |
| ADR-006 | Approvals fail open to the terminal; the broker never decides | Accepted |
| ADR-007 | Fixed default port 4777 for the MVP | Accepted, revisit after M0 |
| ADR-008 | Exports redacted by default | Accepted |
| ADR-009 | OpenSpec state read only through `--json` CLI output (clarified by ADR-047: the version string is read as metadata) | Accepted |
| ADR-010 | MIT license | Accepted |
| ADR-011 | Attach through hooks; never own a PTY or launch the agent | Accepted |
| ADR-012 | Talk back to agents only through documented hook responses: `additionalContext`, `decision: "block"`, `permissionDecision: "deny"` | Accepted. Sub-agent delivery verified on Claude Code 2.1.332 (M0 spike, 28 Nov 2026); notes go directly to the target agent (§7.5). Notes and the `SubagentStop` block implemented by `add-steering-queue` (ADR-050) |
| ADR-013 | Do not use `continue: false` until its scope inside a sub-agent is confirmed | Accepted. Scope confirmed on 2.1.332: it stops only the issuing sub-agent, but silently (no `SubagentStop`, empty `completed` result for the orchestrator). Kept unused in v0.1; revisit for the v0.2 hard stop |
| ADR-014 | Adopt viewer features only where they serve interaction: change board, worktree labels, later a read-only artifact viewer | Accepted |
| ADR-015 | Keep the name; ship as "Specwave for OpenSpec" under the `@santekno` npm scope, with a "Not SpecWeave" notice | Accepted |
| ADR-016 | Deliver each steering note directly to its target agent's own next hook, matched by `agent_id`; relay through the orchestrator only when the user resends an expired note (§7.5) | Accepted 2026-11-28 (`spike-hook-response-scope`, TRD R7 passed on Claude Code 2.1.332) |
| ADR-017 | One server per project: `serve` attaches when `.specwave/run/server.json` names a live pid whose `/healthz` answers with that same pid; any other record is stale and is replaced. No lock file | Accepted 2026-11-28 (`bootstrap-go-skeleton`) |
| ADR-018 | CLI on the standard `flag` package with a subcommand switch, no third-party CLI library; the dependency rule is enforced by a Go test (`internal/archtest`), not an external linter | Accepted 2026-11-28 (`bootstrap-go-skeleton`) |
| ADR-019 | Event ids come from an in-package monotonic ULID generator (`internal/event`) with an injectable clock and entropy source, not a ULID module, so the schema package keeps zero dependencies and golden tests get deterministic ids; the store seeds it from the last logged id (`FloorID`) so order survives a restart with the clock behind | Accepted 2026-11-28 (`add-crewevent-schema`) |
| ADR-020 | Strict producers, lenient readers: `Validate` closes the kind set at ingest (unmappable input becomes `note`) and restricts identifiers to `ValidIdent` (≤ 128 of `[A-Za-z0-9._-]`, no `..`); `Decode` keeps unknown kinds and unknown top-level fields (`Extra`), holds raw JSON in `json.Marshal` form (which `MarshalJSON` always writes), and rejects any valid-JSON event with `v` other than `0` with `ErrUnsupportedVersion` (§5 Compatibility) | Accepted 2026-11-28 (`add-crewevent-schema`) |
| ADR-021 | Licence-policy exception: MPL-2.0 is allowed for test-only tools that are never distributed (today `axe-core` and `@axe-core/playwright`, dev dependencies of `web/e2e`). It does not cover runtime or build-time dependencies or anything that reaches `web/dist` or the binary; those stay MIT, BSD, Apache-2.0, or ISC (TRD §14). Vite 8 was rejected for this reason, because it hard-depends on `lightningcss` (MPL-2.0) at build time. Extended 2026-11-30: non-permissive licences (for example MPL-2.0) are also allowed for release and CI tools that are never distributed and whose code never enters the binary, `web/dist`, or a release asset; their outputs, such as SBOM files, are data. Today that is Syft (Apache-2.0, with MPL-2.0 and other licences in its Go dependency tree), which writes the SBOMs and is installed from Anchore's cosign-verified release (`scripts/install-syft.sh`) | Accepted 2026-11-28 by user decision (`add-web-ui-shell`); extended 2026-11-30 by user decision (`add-release-pipeline`) |
| ADR-022 | UI build: Preact + TypeScript on Vite 7 with esbuild JSX (no Babel preset); `web/tokens/tokens.json` is the token source and `tokens.css` is generated from it; lint is an in-repo, dependency-free script rather than stylelint (whose tree adds Python-2.0, CC0-1.0, and MIT-0 packages); the build copies `web/dist` into `internal/web/bundle/dist` (git-ignored) and a committed placeholder is embedded when that copy is absent, so `go build` never needs Node (§4, §12, §14) | Accepted 2026-11-28 (`add-web-ui-shell`) |
| ADR-023 | The per-start token is also written to `.specwave/run/token` (`0600`, before `server.json`) so that an attaching `serve --open`, or the foreground parent of `serve --detach --open`, can rebuild the dashboard link. `server.json` keeps only `token_hash`, which the reader uses to check the file belongs to the live server; the file is removed on stop only when it matches. This amends the earlier "only the hash on disk" rule (§9). `serve --open` ships in `add-api-auth-guard`, not `add-specwave-skill`. The browser keeps the token in memory only, not in `sessionStorage` | Accepted 2026-11-28 by user decision (`add-api-auth-guard`) |
| ADR-024 | Reject `approval.hold_seconds` above 140 s at start (10 s below the 150 s `PermissionRequest` hook timeout); never clamp it (§7.4) | Accepted 2026-11-28 by user decision (`add-config-loading`) |
| ADR-025 | Configuration in `internal/config`: one immutable `Config` resolved at start, merged key by key from flags > `SPECWAVE_*` > project file > user file > defaults with the source of each value kept; files parsed with `go.yaml.in/yaml/v3` (MIT and Apache-2.0, pure Go; approved by the user 2026-11-28) as strict YAML 1.2, not a hand-written parser or JSON; unknown keys warn, invalid values stop `serve`; no reload | Accepted 2026-11-28 (`add-config-loading`) |
| ADR-026 | The Go-module licence policy is enforced by an in-repo, standard-library check (`scripts/licensecheck`) in `make lint`, not by `go-licenses` or another external tool; exceptions are reviewed and pinned per `module@version` and cannot waive a forbidden licence (§14) | Accepted 2026-11-28 (`add-config-loading`) |
| ADR-027 | `open_browser` applies only to an interactive foreground `serve` (also `npx @santekno/specwave serve`); `serve --detach` and `serve --quiet` never open a browser unless `--open` is passed, so the `SessionStart` hook never does (§10). An explicit `--open` always opens and `--open=false` never does; an attaching interactive `serve` opens like a fresh one. Wired on top of `serve --open` (ADR-023); the detached child always gets `--open=false` | Accepted 2026-11-28 by user decision (`add-config-loading`); corrected 2026-12-03 (fix-npx-bare-docs): a bare npx call prints usage; the dashboard is `npx @santekno/specwave serve` |
| ADR-028 | `SessionStart` and `SessionEnd` are command hooks through the `specwave hook` forwarder, not HTTP hooks: Claude Code 2.1.332 skips HTTP `SessionStart` hooks and shows the user a failed `SessionEnd` HTTP hook. All other events stay HTTP (§3, §10). The forwarder ships in the main binary; `hooks/hooks.command.json` routes every event through it for ports other than 4777. In `hooks.json` both commands first `cd` to `$CLAUDE_PROJECT_DIR` when it is set, so `serve` and `hook` agree on the project's `server.json` (`add-claude-code-plugin`) | Accepted 2026-11-28 by user decision (`add-hook-forwarder`, pulled forward for `add-claude-code-plugin`) |
| ADR-029 | Plugin launchers (`bin/specwave`, `bin/specwave.ps1`) find the binary in this order: a `specwave` on `PATH` that reports the plugin's version, trusted by that version string and not by checksum, so a user's own build works (user decision 2026-11-28); then the cache `${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/`, re-verified against `bin/checksums.txt` on every run; then, except for `hook`, a download of the raw release binary verified against the same pinned SHA-256. Checksums are pinned in the plugin, never fetched with the binary. Releases publish raw binaries beside the archives for this (user decision 2026-11-28, owned by `add-release-pipeline`). Every failure exits 0 with one stderr line, silent for `hook` without `SPECWAVE_DEBUG=1` (§10, §11). Cached-binary mode and refusal rule: ADR-069 | Accepted 2026-11-28 (`add-claude-code-plugin`) |
| ADR-030 | The plugin does not register `WorktreeCreate` or `WorktreeRemove`: a `WorktreeCreate` hook replaces Claude Code's worktree creation and must return `worktreePath`, so a failing observer would break it. FR-75 labels come from each agent's `cwd` (§10) | Accepted 2026-11-28 (`add-claude-code-plugin`) |
| ADR-031 | The adapter interface differs from the first draft of §13: `Normalize(raw []byte, meta adapter.Meta)` takes a `Meta{Now, HarnessVersion}` instead of a bare time, because Claude Code hook input carries no version; the permission types (`PermissionRequest`, `Decision`, `Outcome`) live in `internal/adapter`, not `internal/approval`, so the adapter depends on `event` only; `Normalize` never returns an error for bad input (it returns notes), and every event it returns passes `Validate`. Supersedes the `Normalize(raw, now)` / `approval.Request` signatures drafted in §13 | Accepted 2026-11-28 (`add-claude-code-adapter`) |
| ADR-032 | Claude Code events with no v0 kind become typed `note` events, not new kinds: `UserPromptSubmit` → `user_prompt`, or `task_notification` when the prompt is a background agent's `<task-notification>` result (never user input); `UserPromptExpansion` → `skill`; `Stop` → `turn_end`; `Notification` → `notification` (§5). The v0 kind set stays closed | Accepted 2026-11-28 by user decision (`add-claude-code-adapter`) |
| ADR-033 | FR-14 takes the Claude Code version from the undocumented `AI_AGENT=claude-code_<ver>_harness` variable that command hooks inherit, because no hook payload and no HTTP hook header carries it. The `specwave hook` forwarder is to send the value as a request header and the hook handler to set `adapter.Meta.HarnessVersion` (`add-hook-ingest`); `SessionStart` is a command hook (ADR-028), so the version check sees it. Without a version there is no warning, and ingest is never refused | Accepted 2026-11-28 by user decision (`add-claude-code-adapter`); wired 2026-11-30 (`add-hook-ingest`, ADR-042) |
| ADR-034 | The projector is one common step plus a `map[event.Kind]handler` table that later changes extend, and its JSON is a contract shared with the TypeScript reducer: every field always present (`""`, `0`, `false`, `[]`, `{}`, and `dropped`), times in UTC with exactly three fractional digits or `null` (also for a UTC year outside 0–9999), message text cut at 2,000 Unicode code points with `truncated: true`, a 1,000-message ring, payload members read by exact key with non-strings as `""`, unknown kinds and `note` moving only `cursor`. State is bounded: content strings 2,000 and identifiers 256 code points (envelope ids cut before any rule), at most 512 agents plus the always-admitted `main`, 256 changes, 256 pending and 1,000 resolved requests (oldest `decided_at` evicted, `null` first, ties by smaller id), refusals counted in `dropped`; cut strings are copies, never sharing the input's memory. `blocked` holds while any request of the agent is pending, with no projector timeout; a `request_id` repeated while pending is ignored, a repeat after resolution replaces it, the first decision wins, and `outcome` is never interpreted; `agent.stop` is `failed` only for `exit` `"error"` or `"failed"`. `Apply` may modify the state it is given instead of using persistent data structures; snapshots take a deep `Clone`, and a request index is derived, never encoded. The TypeScript reducer reads only server-encoded events, so the HTML export inlines events re-encoded through `event.Decode` and `MarshalJSON`. `testdata/sessions/README.md` is the rule table and hazard list the port follows (§6, §12). `internal/archtest` now also enforces the `event`-only import rule, starting with `internal/project` (§4) | Accepted 2026-11-28 (`add-state-projector`) |
| ADR-035 | Event-log durability: each `Append` writes its line to the OS in one `write` (no user-space buffer), so a process crash loses nothing acknowledged; only fsync is batched, on a per-session flusher goroutine outside the append lock, triggered by 256 pending events or by an adaptive timer armed at `FlushInterval − (overhead estimate + 10 ms margin)`, at most half the interval early, so the fsync ends inside NFR-06's 100 ms rather than starting at it. A new log and its directory are fsynced at open. Rejected: fsync per event (NFR-01 under load), a fixed 100 ms ticker (durable at 100 ms + fsync), a buffered writer (a crash would lose the buffer) (§6, §9) | Accepted 2026-11-28 (`add-event-store`) |
| ADR-036 | Event-log recovery is lenient and streaming: a torn final line is truncated; over-long (> 2 MiB), corrupt, `v` ≠ 0, foreign-session, and non-canonical-id lines are skipped, counted, logged, and left in the file, never fatal; an `ErrFloorAhead` floor is logged and ignored. `OpenSessionFunc` streams events to the projector while reading (index of 40 bytes per event, pooled buffers, parallel decode in log order), and the collecting `OpenSession` is test-only, enforced by a test. Rejected: failing the open on a bad line (one corrupt line would hide a session), a sidecar index file, holding the whole log in memory (NFR-02) (§9) | Accepted 2026-11-28 (`add-event-store`) |
| ADR-037 | Store layout and trust: session logs live under `<store.dir>/sessions/` while `run/` stays in the project's `./.specwave/run/` (the forwarder locates the server from the working directory alone); `meta.json` is an unsynced cache rebuilt from the log, and retention reads its `last_ts`, falling back to the directory's modification time; session directory names that differ only in letter case are refused (`ErrCaseConflict`); nothing under `store.dir` is trusted (no-follow opens, owner and hard-link checks), and `internal/store` keeps its own copy of the no-follow helpers to respect the `event`-only dependency rule, which `internal/archtest` now checks for `store`, `project`, and `enrich/...` (§4, §9, §11) | Accepted 2026-11-28 (`add-event-store`) |
| ADR-038 | Secret masking (`internal/redact`): one rule table applied to every string of every event (payload and `Extra`, object keys included) instead of content paths per kind, so no kind or key can slip past; literal-anchored hand-written matchers in one linear pass instead of Go `regexp` (one NFA pass per pattern cost about 15 ms per MiB; the 31 rules of `redact.Rules()` take about 4.7 ms per MiB of text; a whole event with 1 MiB of JSON content takes about 11.6 ms, accepted because it runs off the hook path); a distinctive (strong) provider prefix matches anywhere, a weak one only at a word start, which includes the byte after a backslash escape or a terminal colour code, so a key in escaped JSON shown as text or in coloured output masks; `cwd`, `transcript_path`, and `child_id` (harness-generated, needed verbatim) are not masked, `child_type` (model-written) is, and envelope fields are out of scope; a fixed `[redacted]` mask with only a span count (`redacted`) in the payload, never the rule or the length; cut tokens and END-less key blocks still mask; on any failure fail closed to hash and length with `redaction_failed: true`, never panicking and never blocking; runs in the pipeline goroutine before append and publish, wired by `add-hook-ingest`, which also counts redaction failures; showing the masked count in the UI belongs to `add-message-stream`; `internal/redact` imports only `internal/event` (`archtest.EventOnly`). Rejected: `[redacted:<kind>]` (leaks the type), masking at publish only (the log would hold secrets), entropy detection (false positives on hashes and ULIDs) (§5, §6, §11) | Accepted 2026-11-30 (`add-secret-redaction`) |
| ADR-039 | Release binaries are content-reproducible and pinned before the tag: they are built with `CGO_ENABLED=0 -trimpath -buildvcs=false -ldflags "-s -w -X main.version=<version>"` and the exact Go in `.go-version`, with no commit or build date, so a build depends only on source content, version and toolchain. CI's snapshot of the release version supplies `pinned-checksums.txt`, committed as `bin/checksums.txt` before tagging (build → pin → tag); CI is strict on the pin pull request, and the tag build fails before publishing unless every raw binary equals its pin. A release build prints `commit none, built unknown`; the tag and the provenance attestation identify the commit. Rejected: embedding the commit (the pin commit would change it), letting the release job commit the pins (write access to `main` from a tag job, and the tagged tree would not pin itself), and pointing the marketplace at a later commit than the tag (§14, `docs/RELEASING.md`) | Accepted 2026-11-30 (`add-release-pipeline`) |
| ADR-040 | Licence-policy exception for CI-only GPL tools: a GPL-licensed tool may run in CI only when it is preinstalled on the GitHub-hosted runner image; it is never vendored, downloaded into the repository or by a workflow, linked, imported, or distributed, and nothing it produces ships. Today: ShellCheck (GPL-3.0) on `ubuntu-latest` for `bin/specwave` and `scripts/*.sh`, also called by actionlint. AGPL stays excluded, and the MIT/BSD/Apache-2.0/ISC rule for every dependency and every other tool is unchanged (TRD §14, alongside ADR-021). OS images and system packages in CI test environments (the Alpine musl leg's BusyBox `sh` and `apk` packages, Playwright's apt system packages) are not dependencies, provided nothing from them ships in the binary, `web/dist`, or a release | Accepted 2026-11-30 by user decision (`add-release-pipeline`) |
| ADR-041 | Hook ingest pipeline (`internal/pipeline`, `add-hook-ingest`): the handler normalizes, submits to one bounded queue (4,096) without waiting, and answers before the append; one dispatcher routes by session to one goroutine per session (inbox 1,024, at most 256 live, least recently used closed and reopened with recovery) running enrich → redact → id order → fit → append → project → publish, each stage under `recover`. Ids are made to increase in log order (fresh `event.NewID` when not greater than the last appended). A full queue drops and counts; one `queue_full` note per session per second. Responders contribute hook bodies through `api.Responder`, and only a hook-contract shape for the event (`claudecode.ResponseAllowed`) is sent; anything else is replaced by `{}` (empty for `PermissionRequest`) and a `response_rejected` note. A non-loopback peer gets `403`. Rejected: append before answering (puts redaction and the disk on the hook path, NFR-01), per-session channels at the handler (unbounded), a two-key blacklist guard (misses `updatedPermissions`, steering `allow`, non-JSON). Consequence: an acknowledged event still queued at a process kill is lost, which TRD FR-11 now states ("a crash after the event is appended loses nothing; acknowledged events still in the queue are lost on a process crash"). Rejected: holding the response until the append (user decision 2026-11-30, option (a)) | Accepted 2026-11-30 by user decision (`add-hook-ingest`) |
| ADR-042 | Ingest-side keys and versions: the per-store HMAC content-hash key is `.specwave/run/hash_key` (32 `crypto/rand` bytes as hex, `0600`, created with `O_EXCL` after the port is bound, kept across restarts and `stop`, never logged; a symlink, foreign-owned, non-regular, or hard-linked file makes `serve` refuse to start; a file readable by group or others is left untouched and the server runs and writes no hashes; a private file holding no key is replaced). The forwarder sends the harness version as `X-Specwave-Harness-Version` (name from `brand.Name`; digits and dots only, at most 64 bytes) and the handler sets `adapter.Meta.HarnessVersion`; the `AI_AGENT` name stays in `internal/adapter/claudecode` (`VersionFromEnviron`). `serve` builds one redactor per store with this key (`redact.New`, ADR-038), so `store.capture_content: true` stores content only after masking (SEC-06 ordering) | Accepted 2026-11-30 (`add-hook-ingest`, follow-ups of ADR-033 and the 2026-11-28 hash-key decision) |
| ADR-043 | Parent correlation writes its results into the event log: the correlator, an enricher in the session pipeline before the store, sets `parent_id`/`parent_source` on `agent.spawn` and appends derived `msg.*` and `spawn_unmatched` note events (`raw_ref` `event:<cause id>`). Replay, export, and the TypeScript reducer read the links and messages instead of rerunning heuristics, so the projector has no correlation rule; run groups (FR-32) are a projection step over the logged links, type, and change (`groups`, §6), with no heuristic. Links start `inferred` by type order on Claude Code 2.1.332 (`SubagentStart` has no call id or prompt) and become `explicit` from the spawn call's `tool.post` `child_id` or the `task_notification` note, carried by the `msg.report`/`msg.error` event whose agent is the child. Rejected: inferring in the projector (duplicates heuristics in Go and TypeScript, and replay would depend on them) (`add-parent-correlation`, 2026-11-30) | Accepted |
| ADR-044 | A meter that cannot be read is reported as a `usage.tokens` payload (`unavailable: true`, `reason`, no numbers), not as a new event kind, a `note`, or a new `State` field: the closed v0 kind set stays, the projector can hide a meter that was shown (a `note` carries no projected state), and no golden state or reducer field changes. The tailer polls (250 ms stat, read on growth) instead of using `fsnotify`, and the record parser is injected from the adapter so the tailer imports `event` only. Reads are confined to the harness transcript root with no-follow, owner, and regular-file checks (§7.3) | Accepted 2026-11-30 (`add-context-meter`) |
| ADR-045 | Stage detection (`add-stage-detection`) is an in-pipeline enricher over neutral `CrewEvent`s only, with three rules. (1) An inferred stage event carries `payload.source` `skill` or `bash`, which the projector is to rank below `change.sync` (`cli`; the fold lands with `add-openspec-reconciler`); the detector never writes command or argument text into a payload. (2) A reconcile request is a coalesced in-process value (`stage.Requests`), not an event, so the log is not filled by requests. (3) With `store.capture_content: false` the adapter keeps no Bash command, so Bash signals are not produced and the OpenSpec poll covers them; a request per Bash call was rejected because it would spawn the CLI for every tool call. Skill names are directory names only, from four roots, with a built-in table recorded from OpenSpec 1.17.0 and 2.2.0 as fallback. (4) Wiring: `serve` builds one `stage.Detector` for all sessions and `api.NewIngest` runs it as the first enricher of every session (`IngestOptions.Stage`), so it sees each event after its id is in log order and before redaction, and the events it derives follow the trigger with later ids; `Ingest.StageRequests()` hands the reconcile requests to `add-openspec-reconciler`, which is their only reader. | Accepted 2026-11-30 (`add-stage-detection`) |
| ADR-046 | The npm launcher (`@santekno/specwave`, `add-npm-launcher`) pins the same binaries as the plugin and shares its cache: `npm/checksums.json` is written by `scripts/pin-npm-checksums.sh` from `bin/checksums.txt` in the pin pull request (lint fails when they differ) and `release.yml` requires it to equal the release's `checksums.txt` before the release is published, so the package that ships carries pins fixed before the tag (ADR-039). It never fetches checksums at run time. The first run downloads the raw asset over HTTPS (redirects and `HTTPS_PROXY` through a `CONNECT` tunnel, TLS always verified, 100 MiB cap) into a temp file in the private cache folder `${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/` shared with the plugin launchers, verifies its SHA-256, and renames it into place; a cached binary is re-hashed on every run. Unlike the plugin launchers it does not fail open (it is a command a person runs): a mismatch, downloaded or cached, deletes the file, prints the expected and actual values, and exits 1; the cached-binary mode and refusal rule is ADR-069. `SPECWAVE_RELEASE_BASE_URL` (reserved, not a config key) may replace the download base but must stay HTTPS. No install script runs and nothing is compiled. `release.yml` publishes only from a separate `npm` job that needs the public release, runs in the `npm` environment (required reviewers), only when the repository variable `NPM_PUBLISH` is `true` (set after the R6 naming checkpoint), with `npm publish --provenance --ignore-scripts`; the signing job never runs npm. Rejected: checksums fetched from the release host at run time (one compromised host forges both), `postinstall` download (skipped by `--ignore-scripts` and `npx`, and an install script is a supply-chain smell), per-platform optional packages (kept as a later option), verifying the cosign bundle in Node (needs a dependency) | Accepted 2026-11-30 (`add-npm-launcher`) |
| ADR-047 | Clarifies ADR-009: `openspec --version` is read once per session as metadata for a notice (FR-26), a plain-text exception to its `--json`-only rule that never feeds OpenSpec state. Also: the CLI's `done` and `blocked` win over inferred stage status while its `queued` never lowers `running` (§6); the notice words are `version_below_supported`, `version_above_tested`, `version_unknown` | Accepted 2026-12-01 by user decision (`add-openspec-reconciler`) |
| ADR-048 | Live stream (`add-state-stream-api`): `internal/hub` imports only `event`, keeps one client set per session with a 256-frame buffer, and never blocks a publisher: a full client is disconnected and resumes from the log with `Last-Event-ID`. Resume subscribes before reading the log and drops the live frames the replay already sent (the pipeline publishes in log order, so they come first), so delivery is exactly once; without `Last-Event-ID` the session is replayed from its first event (the client has applied nothing, e.g. an empty snapshot). A `Last-Event-ID` the log does not hold that is the pipeline cursor of a session kept only in memory (degraded store, refused session directory) goes live without replay (user decision 2026-12-01); any other id not in the log, more than 10,000 events to replay, or a change of the followed current session (the latest `session.start`) gets an `event: resync` message instead of a replay. `/v1/state` serves the pipeline's snapshot and folds the log for other sessions; `meta.json` gains `change_ids` for `/v1/sessions`. Rejected: blocking on slow clients (stalls the pipeline, NFR-05), replaying the whole log for an unknown id (applies events twice), one stream multiplexing all sessions (one `State` per client). |
| ADR-049 | Approval broker (`add-approval-broker`): `internal/approval` imports only `event` and sees the hub through a one-method `Viewers` interface, records through `Pipeline.Submit`, and gets its response body from the adapter's `Decision`. SEC-07 is structural: the hook handler never asks the responders about a `PermissionRequest`, so only `Broker.Hold` can answer it, and only after a token-gated `Decide`. Every request gets one `approval.decision` with outcome `allow`, `deny`, `expired`, or `released` and a `by` that names the path (§7.4); an unrecorded decision is never sent. A request is held only when its `approval.request` was accepted and a viewer is connected, and it is released the moment the viewer count reaches zero (no grace period: errs toward the terminal). The hold window is the validated `approval.hold_seconds`, used as given (ADR-024). The decision route adds `400` for a malformed body, a status ARCHITECTURE §8 did not list. Rejected: letting a responder return a decision (SEC-07 would depend on every responder), clamping the window in the broker (ADR-024), releasing orphaned pending requests at start (the broker has no record of them) | Accepted 2026-12-01 (`add-approval-broker`) |
| ADR-050 | Steering queue (`internal/steer`, `add-steering-queue`): delivery is hard-wired direct (ADR-016) with no `steer.delivery` key, so TRD §7.3 gains nothing; a relay mode exists in the package for tests only, and enabling it needs a new user decision. A note is created only by the token-gated notes API and is logged (`steer.queued`) before a hook can take it; a refused submit undoes the push. The queue lives in memory and is never refilled from the log: on a restart the notes the log shows queued become `steer.expired` without `via`, and an agent already blocked once at a stop is not blocked again. One note per hook response, oldest first, at most one `SubagentStop` block per agent. A note is queued for the session the token holder selects (`?session=`, user decision 2026-12-01), or, without a selector, only for an agent id live in exactly one session (`409` `agent_ambiguous` otherwise, §8), counting the sessions seen that have not ended but are no longer in memory (`steer.Holders`, at most 4,096 sessions; past that every note without a selector is refused until restart, §7.5). The queue tracks at most 4,096 agents; stop hooks never evict, and eviction never drops a live agent whose stop block is used. `steer.delivered` is submitted after the response is written, best effort (§15). The relay text names the target with the agent's type from the hook's `agent_type`, which any loopback client can forge; if relay is ever enabled it must name the target by agent id only, so no text the user did not write appears inside the note (SEC-11, FR-6B), which changes the spec's relay scenario. Rejected: a `steer.delivery: direct \| relay` key (user decision 2026-12-01), re-queuing notes from the log after a restart (a stale note could be delivered into a changed conversation, SEC-11), sending a note for an id live in several sessions to the one with the latest event (a forged session can win, §11) | Accepted 2026-12-01 by user decision (`add-steering-queue`) |
| ADR-051 | `specwave status` (`add-cli-diagnostics`) gets the session and change lines from the token-gated `GET /v1/state` and `GET /v1/sessions`, with this start's token read from `.specwave/run/token`, the file ADR-023 already keeps for `serve --open`. It reads the token only when `.specwave/` and `run/` are private directories of this user and the file is a private, user-owned regular file with one link, opened without following a symlink, and only when it hashes to `server.json`'s `token_hash`; it sends it only in the `Authorization` header to a loopback address, with no proxy and no redirects, and never prints it. A token it cannot use, or a server recorded on a non-loopback address, leaves `session` `null` and `changes` `[]` with exit 0. No route is added and no route loses its token requirement. The event count comes from `/v1/sessions` (`events`, from `meta.json`), so a session held only in memory reports `0`. Rejected: an unauthenticated metadata-only `GET /v1/status` (widens the token-free surface, SEC-02); a log replay in the CLI (slower, duplicates the projector) | Accepted 2026-12-01 by user decision (option C) |
| ADR-052 | The dashboard reads `GET /v1/stream` with `fetch` and its own SSE parser, not `EventSource`. `EventSource` cannot send `Last-Event-ID` on its first request (events published between the `/v1/state` snapshot and the stream opening would be lost), cannot send `Authorization` (the token would sit in the URL), and retries on its own schedule (no 10 s cap, no failure count). The client loads the snapshot, opens the stream with `Authorization: Bearer` and `Last-Event-ID` set to the snapshot's cursor, drops ids at or before the cursor, reconnects with backoff 500 ms doubling to 10 s (offline after 3 consecutive failures, retries continue), and refetches `/v1/state` when the server sends a `resync` event or a resumed stream starts at or before the cursor. A `401` or `403` stops the retries (the token is per start, so a restarted server rejects the old one). The server contract (§8) is unchanged; `?token=` stays accepted but the dashboard does not use it. The reducer returns new `State` objects and shares what a batch did not touch; one batch copies each collection once (§12) | Accepted 2026-11-30 (`add-ui-live-state`) |
| ADR-053 | Soft pause (`add-soft-pause`): a pause refuses a paused agent's `PreToolUse` with `permissionDecision: "deny"` and the fixed reason, never `allow`, `continue: false`, or `updatedInput` (ADR-012, ADR-013), and wins over a queued note, which stays queued. The one exception is Claude Code's `SubagentHandback` tool: its `PreToolUse` gets `{}` and no note, because in auto mode (2.1.271+) a sub-agent delivers its report through that tool and a repeated deny ends the agent without the report (verified 1 Dec 2026, Claude Code 2.1.333 and the live hooks reference, RESEARCH §5.8). The exemption keys on the tool name inside `internal/adapter/claudecode` only (harness isolation), so the API layer sees a neutral "exempt from pause" flag and no Claude Code field. Pauses live in memory (`steer.Pauses`, at most 4,096), expire after `interaction.pause_max_seconds`, and a restart clears them (fail open); a reopened session's log gets `agent.resume` with `reason` `expired`. Rejected: denying every tool including `SubagentHandback` (loses the report), a pause that survives a restart (could refuse tools after the user forgot it) | Accepted 2026-12-01 by user decision (`add-soft-pause`); amended 2026-12-04 (`fix-pause-resume-retry`): a restart resume the full queue refuses is retried by the expiry sweep; the decision is unchanged |
| ADR-054 | Dashboard i18n is two flat JSON catalogues (`en`, `id`), a small lookup with `{name}` slots and `Intl.PluralRules`, and `Intl` formatting; no i18n library and no signals library. The language is a module value with a `useLang()` hook, outside the event store. Start language: a choice stored under `localStorage` `specwave.lang`, else `ui.language`, else (`auto`) the first browser language that is `en` or `id`, else English; exports have no setting and follow the viewer. The switcher is two native buttons showing EN and ID, with full accessible names, `aria-pressed`, a check icon, and a polite live region. A lint script enforces key parity and no literal strings in components. `ui.language` reaches the UI through `/v1/state` session settings, added by `add-state-stream-api`. The Indonesian status words Terblokir, Antre, and Kedaluwarsa await native-speaker review before v0.1.0. | Accepted 2026-11-30 (`add-ui-i18n`) |
| ADR-058 | Replay is read-only. `specwave replay <file>` runs `api.NewHandler` in replay mode: the file is scanned once with `event.Decode` to fold the state and to index its valid lines (offset and length), then served on loopback with the usual guard and a per-run token, and nothing is written; the events and frames are not held, each stream re-reads the file and frames a canonical line without decoding it, so replay stays within NFR-02 (RSS < 150 MB at 100k events and 10 SSE clients; the process sets a 64 MiB soft memory limit, and files over 256 MiB are refused). `GET /v1/stream` sends every event as a `crew` message and then closes (no 10,000-event limit, no new route); the printed link carries `#token=…&replay=<speed>`. Decision, note, and pause requests get `409` `read-only replay` after the token check, and the UI offers no such action (§8 replay mode). Rejected: a browser-loaded file only (kept for the HTML export) | Accepted 2026-12-01 (`add-session-replay`) |
| ADR-059 | Workflow runs (`add-workflow-runs`, FR-36, FR-37; user decision 2026-11-30; final shape from `spike-workflow-hooks`, Claude Code 2.1.332): one new kind `workflow.run` (the working name kept), payload `run_id` (required, `ValidIdent`), `status` (required: `launched`, `running`, `done`, `failed`, `unknown`; `Validate` checks both), `task_id`, `call_id`, `name`, `summary`, `error`, `script_path`. The Claude Code adapter emits it beside the `tool.post` of a `Workflow` call (status `launched`, or `failed` when the result carries `error`), writes `workflow_run_id` + `workflow_link: explicit` on `agent.stop` when the transcript path is `<session>/subagents/workflows/<runId>/agent-<id>.jsonl`, and `workflow_task_ids` (background task entries of type `workflow`) on `Stop`/`SubagentStop`. The correlator keeps the session's runs: it writes `workflow_run_id` + `workflow_link: inferred` on an `agent.spawn` no spawn call explains when exactly one run is running (rule 6, after the pending-call rules; never with two or more), and derives `workflow.run` `done`/`failed` from the `task_notification` note that names the run's task or call, and `unknown` when the orchestrator's `turn_end` stops listing a running run; once per change, `done`/`failed` final. The projector folds `State.workflows` (cap 256, `dropped.workflows`) and `Agent.workflow_run`/`workflow_link`; `session.end` turns a running run `unknown`, never `done` from time. Rejected: projecting runs from `tool.post` payloads (the end arrives on other hooks), reading `transcriptDir` (undocumented format), and time-window matching across runs (guesses; TRD R2, R11). Additive kind: no `v` bump; older logs fold unchanged (NFR-07) | Accepted 2026-12-01 (`add-workflow-runs`) |
| ADR-061 | Export CSP via meta tag with a script hash. An HTML export opens from `file://`, which cannot carry an HTTP header, so the page carries its Content-Security-Policy as `<meta http-equiv="Content-Security-Policy">`: `default-src 'none'`, `script-src` exactly the SHA-256 hash of the one inlined bootstrap script (the bundle), `style-src` the hash of the inlined styles, `img-src data:`, `object-src 'none'`, `base-uri 'none'`, `form-action 'none'`; no `'unsafe-inline'` and no other script source. The events go in a `<script type="application/json">` data block (never executed; `<`, `>`, `&` escaped). The build (`web/scripts/build-export.mjs`) computes the hashes and fails unless the page has exactly one executable script matching its hash; a Go test checks the embedded template. The served dashboard keeps its header CSP with `script-src 'self'` (§11). Rejected: `'unsafe-inline'` (any injected script would run), a separate `.js` file beside the HTML (`script-src 'self'`; the page would no longer be one self-contained file, FR-70), and no CSP on the export (SEC-08) | Accepted 2026-12-02 by user decision (`add-html-export`) |
| ADR-064 | Bundled demo session (`add-demo-session`, FR-73; user decision 2026-12-02, option (a)): the demo is one embedded log (`internal/demo`, `go:embed`, at most 500 KB) served through the read-only replay path of ADR-058 by `specwave demo`, `specwave --demo`, and `specwave serve --demo`; it adds no route, config key, or event kind, and decision, note, and pause answer `409`. The log is assembled, not recorded live: `TestDemoSession` builds each hook payload from the payloads recorded on Claude Code 2.1.332 with synthetic content (paths under `/home/demo`, no secret-shaped text) and runs it through the real adapter, stage detector, correlator, OpenSpec poller (answered in the recorded 2.2.0 CLI shapes), approval broker, and redactor, with a fixed clock and zero-entropy ULIDs, so the result is deterministic. `demo.expected.json` is compared byte for byte on darwin, linux, and windows (`demo fold` CI job) and by step 6 of the install test (`scripts/demo-check.sh`; `SPECWAVE_REQUIRE_DEMO=1` for a release tag). A real recording can later replace the payload sequence without changing conversion, embedding, tests, or the install check. Rejected: a live recording (the apply workflow cannot make one), downloading the demo on first use (no egress, NFR-10), `403` for the read-only answer (replay already uses `409`). |
| ADR-066 | The `specwave hook` forwarder sends a payload only while the `pid` in `.specwave/run/server.json` is a running process of the user who runs it (`fix-forwarder-server-pid`, from the v0.1 archive security review): Unix `kill(pid, 0) == nil` (`EPERM` is not running), Windows `OpenProcess` + `STILL_ACTIVE` + token user SID equal to the forwarder's (any error is not running); a missing, zero, or negative `pid`, or one above 2147483647 (`math.MaxInt32`, checked before any system call, which would see only the low 32 bits), is refused; refusal is the ordinary fail-open path (nothing on stdout, exit 0, stderr only with `SPECWAVE_DEBUG=1`). On Unix the owner part is the kernel's signal permission, so a forwarder that may signal every process (root, `CAP_KILL`) checks only that the pid is running. Stricter than the `processAlive` rule of ADR-017 because the forwarder has no `/healthz` check after it, and a `/healthz` answer would prove nothing (the route is public and the pid is visible to `ps`). Rejected: plain `processAlive` (another user can recycle the pid on Unix; no owner check on Windows); a `/healthz` probe per hook (a loopback round trip on every command hook, no proof); sending the token (authenticates the forwarder, not the server, and hands the token to whoever listens); a server-signed challenge (the only real identity proof, but it changes the hook route's wire contract, so it needs a user decision). Remaining risks (1) same-user pid reuse, (2) the HTTP hooks on 4777, and (3) a root or `CAP_KILL` forwarder on Unix, for which another user's process with the recorded pid passes, are in §11 | Accepted 2026-12-03 (`fix-forwarder-server-pid`, within the brief: no endpoint, config key, event kind, or CLI change) |
| ADR-069 | The cached binary of the shared launcher cache (`${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/specwave`) is owner-only `0700` in all three launchers (`npm/lib/launcher.js`, `bin/specwave`, `bin/specwave.ps1`), not `0755`, matching the `0700` folder and SEC-05 (`fix-npm-cache-mode-ci-order`, from the ADR-046 archive security review). On a cache hit, off Windows, a copy that is not a regular file, is owned by another user, or has a group or other write bit is deleted and not run, before it is hashed (npm launcher: exit 1 with the path and mode, ADR-046; plugin launchers: delete and go on to the download, `hook` fails open silently, ADR-029), because a writer may hold a handle and write after any hash; a copy that nobody else can write but whose mode is not `0700` (the `0755` of earlier launchers) is set to `0700` after its SHA-256 matches, so no existing cache becomes a re-download, and if the `chmod` fails it is not run. Windows has no mode bits and skips the checks. Both launchers still run a binary the other cached. CI builds the web bundle before the Go tests, and `make test-built` runs `TestExportTemplate` with `-require-built-export`, so it fails when only the placeholder was embedded (§14). Rejected: keep `0755` and only check writability (one mode is simpler to state and test, and others need no read or execute); `0500` (no gain, and it breaks the manual `cp` the npm README tells a user to do); `chmod go-w` and run (a handle held while writable can write after the repair and the hash); refusing a looser unwritable copy (every existing cache would re-download and break the offline second run); making every Go test strict about the built bundle | Accepted 2026-12-04 (`fix-npm-cache-mode-ci-order`, within the brief: no endpoint, config key, event kind, or CLI change; no new risk) |
