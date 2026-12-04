# Specwave v0.1 — Change Roadmap

Breakdown of TRD v0.1 (rev 2) and ARCHITECTURE.md v0.1 into small OpenSpec changes.
Each change is sized for one implementation session, owns one capability, and names the
sub-agent that should implement it (`.claude/agents/`).

Status markers: "archived <date> (#PR)" = merged and archived; "merged (#PR)" = on main, archive pending.

Rules for working this roadmap:

- Apply changes in wave order. Inside a wave, changes whose dependencies are met can run in parallel.
- A change's capability is new unless stated. Later changes that extend a capability add a delta to it.
- Every change keeps the settled constraints in `CLAUDE.md` (fail open, log is truth, attach never own, CLI-only OpenSpec, harness isolation, one static binary, local and private).
- `specwave-security-reviewer` reviews every change marked **SEC** before archive.

## Sub-agents

| Agent | Owns |
|---|---|
| `specwave-go-backend` | `cmd/`, `internal/{event,store,project,hub,api,approval,steer,redact,export,config}`, `internal/enrich/{correlate,transcript}` |
| `specwave-harness-adapter` | `internal/adapter/`, `internal/forward/`, `cmd/specwave/hook.go`, `testdata/hooks/`, `hooks/`, `.claude-plugin/`, `bin/` (plugin launcher), `skills/specwave/`, hook-response contract |
| `specwave-openspec-integration` | `internal/enrich/{stage,openspec}`, OpenSpec CLI contract and fixtures |
| `specwave-frontend` | `web/`, `internal/web/`, tokens, i18n, accessibility |
| `specwave-qa-engineer` | golden sessions, reducer parity, load test, Playwright + axe, demo session fixtures |
| `specwave-release-engineer` | Makefile, CI, GoReleaser, npm launcher, repo hygiene |
| `specwave-security-reviewer` | Read-only review against SEC-01…SEC-12 and the hook-response rules |
| `specwave-docs-keeper` | Documentation group and archive sweep: TRD, ARCHITECTURE, RESEARCH, README, CLAUDE.md, ROADMAP, project skills |

The apply and archive pipeline (risk levels, stages, test scope, gates, PR body, cleanup) is defined in `openspec/config.yaml` under `operations`.

## Waves

### Wave 0 — Skeleton and spikes (M0)

| # | Change | Capability | Covers | Owner | Depends on |
|---|---|---|---|---|---|
| 01 | `bootstrap-go-skeleton` — archived 2026-11-28 (#5) | `server-lifecycle` | FR-04, SEC-01, SEC-05, NFR-03, NFR-04, TRD §8 git hygiene, `serve`/`stop`/`version`, `/healthz`, `internal/brand` name constant, `internal/archtest` adapter import rule, Makefile + CI | go-backend + release-engineer | — |
| 02 | `add-config-loading` — archived 2026-11-28 (#9) | `configuration` | TRD §7.3 keys, `SPECWAVE_*` env, precedence, `store.keep`, hold ≤ 140 s (ARCH §7.4), `docs/CONFIG.md`, Go-module licence check in `make lint` | go-backend + release-engineer | 01 |
| 03 | `spike-hook-response-scope` — archived 2026-11-28 (#4) | none (`skip_specs`) | M0 spikes R7, R8 | harness-adapter | — |
| 04 | `add-claude-code-plugin` — archived 2026-11-29 (#12) | `plugin-packaging` | FR-01, FR-06, FR-10 hook registration, NFR-05, R1 fixed port, ARCH §10: manifests, `hooks/hooks.json` (forwarder for `SessionStart`/`SessionEnd` from `$CLAUDE_PROJECT_DIR`, no `WorktreeCreate`, ADR-030), `bin/` launchers with pinned `bin/checksums.txt` and `scripts/pin-checksums.sh` (ADR-029), placeholder skill, Windows and macOS launcher CI — **SEC** | harness-adapter + release-engineer (Windows CI) | 01, 33 (`specwave hook` for `SessionStart`/`SessionEnd`, ADR-028). Not blocked by 37, which later fills `bin/checksums.txt` and publishes the raw binaries the launchers download |
| 05 | `add-web-ui-shell` — archived 2026-11-28 (#7) | `dashboard-shell` | FR-80 layout, FR-81, FR-84 focus and contrast baseline, FR-85 status token pairs, SEC-08 (+ `nosniff`, `Referrer-Policy`), NFR-04, NFR-09, ARCH §12, `web/tokens/tokens.json` token source, self-hosted fonts, `internal/web` embed with placeholder, `make smoke` + CI pnpm steps, local Playwright + axe e2e | frontend + release-engineer | 01 |

### Wave 1 — Ingest and store (M1)

| # | Change | Capability | Covers | Owner | Depends on |
|---|---|---|---|---|---|
| 06 | `add-crewevent-schema` — archived 2026-11-28 (#6) | `crew-event-schema` | ARCH §5, ADR-005, ADR-019, ADR-020, NFR-07, NFR-11, `testdata/events/` samples | go-backend + qa-engineer | 01 |
| 07 | `add-claude-code-adapter` — archived 2026-11-29 (#14) | `claude-code-adapter` | FR-10, FR-13, FR-14 (adapter side: `version_warning` note; the live version needs 10), content capture (ARCH §9), TRD §9 harness field isolation (`internal/archtest`), ARCH §13 interface and registry (ADR-031), typed notes for events with no v0 kind (ADR-032), fixtures and goldens in `testdata/hooks/claude-code/2.1.332/` | harness-adapter | 06 |
| 08 | `add-event-store` — archived 2026-11-29 (#15) | `event-store` | FR-11, NFR-06 (adaptive fsync batch, R10), NFR-02 (streaming recovery), NFR-05 (degraded mode), SEC-05 (modes, no-follow), FR-83 read-after-id, `meta.json` and session listing, retention and `store.keep`, ARCH §9, ADR-035…037, `internal/archtest` `event`-only rule for `store`, `project`, `enrich/...`, `internal/store/testdata/torn.events.jsonl` (outside the `testdata/sessions` golden set); `serve` wiring of `store.dir`/`store.keep` left to 10 | go-backend + qa-engineer | 06 |
| 09 | `add-state-projector` — archived 2026-11-29 (#13) | `state-projection` | ARCH §6 projection (`Apply`, `Fold`, `Clone`, ADR-034), FR-30 activity, FR-33, FR-34, FR-44 (1,000-message ring, code-point cut, `truncated`), FR-72 deterministic fold, FR-83 cursor, NFR-07, NFR-11, bounded state (string limits, agent/change/request caps, `dropped`), request-id reuse rules, `testdata/sessions` golden set (17) with port rule table and TypeScript parity hazards, `internal/archtest` `event`-only import rule | go-backend + qa-engineer | 06 |
| 10 | `add-hook-ingest` — archived 2026-12-01 (#19) | `hook-ingest` | `POST /v1/hooks/{harness}` (always 2xx, `403` only for the guard and a non-loopback peer, 1 MiB), `internal/pipeline` (bounded queue 4,096, dispatcher, one goroutine per session, ids in log order, `Fit`, cold start), responder seam with output guard, publish and snapshot seams, `redact.Redactor.Event` on every event in the pipeline goroutine before append and publish with the per-store hash key (ARCH §6, §11, ADR-038), FR-06, FR-11 (amended 2026-11-30), FR-12, FR-13, SEC-04, SEC-05 (`run/hash_key`), SEC-06, SEC-07, SEC-12, NFR-01, NFR-05, NFR-06, FR-14 version plumbing (`X-Specwave-Harness-Version`, `adapter.Meta.HarnessVersion`, ADR-033, ADR-042), `store.capture_content` into the adapter, `serve` opens the store with `store.dir` and `store.keep` and recovers through `OpenSessionFunc` into the projector (ARCH §6, §9), ADR-041, ADR-042 — **SEC** | go-backend (+ qa-engineer, harness-adapter) | 07, 08, 09, 28 (user decision 2026-11-28: redaction merges before ingest so capture-on content is masked; met, #18) |
| 11 | `add-api-auth-guard` — archived 2026-11-28 (#8) | `api-security` | SEC-02 (incl. session-data reads), SEC-03, FR-64 401 path, `serve --open` (FR-91 CLI side), `.specwave/run/token` (ADR-023) — **SEC** | go-backend | 01 |
| 12 | `add-state-stream-api` — archived 2026-12-01 (#25) | `live-stream-api` | `GET /v1/state` (current or `?session=`, `settings.ui.language`), `GET /v1/stream` (`internal/hub`, 256-frame buffers, exactly-once resume from `Last-Event-ID`, `event: resync`, 15 s ping), `GET /v1/sessions` (`change_ids` in `meta.json`), ADR-048, FR-83, NFR-05 | go-backend | 10, 11 |

### Wave 2 — Crew and messages (M2)

| # | Change | Capability | Covers | Owner | Depends on |
|---|---|---|---|---|---|
| 13 | `add-parent-correlation` — archived 2026-12-01 (#22) | `crew-correlation` | FR-31, FR-32, FR-40, FR-41, ARCH §7.2, ADR-043 (results written into the log; correlator right after the stage detector in the session pipeline) | go-backend | 09, 10 |
| 14 | `add-context-meter` — archived 2026-12-01 (#23) | `context-metering` | FR-50, FR-52, ARCH §7.3 | go-backend | 10 |
| 15 | `add-ui-live-state` — archived 2026-12-03 (#33, task 5.2 #58) | `dashboard-live-state` | FR-83, FR-85, reducer parity (TS reducer, `utf8-replacement` golden, incl. the `stage.*` and `change.sync` mirror, from 19, the `steer.*` rules moved from 25, and the pause rules from 26), ARCH §12, ADR-052 — **SEC** | frontend | 05, 12 |
| 16 | `add-crew-canvas` — archived 2026-12-03 (#40) | `crew-canvas` | FR-30, FR-33, FR-35, FR-51, FR-85 | frontend | 13, 14, 15 |
| 17 | `add-message-stream` — archived 2026-12-03 (#42) | `message-stream` | FR-42, FR-43 | frontend | 13, 15 |
| 39 | `spike-workflow-hooks` — archived 2026-12-01 (#28) | none (`skip_specs`) | Claude Code `Workflow` tool and workflow agents as seen by hooks (`/workflows`): `Workflow` payloads, `SubagentStart` for workflow agents, `background_tasks`, run end signal; recorded fixtures `testdata/hooks/claude-code/<version>/workflow-*.json`; RESEARCH §5.2, TRD §13 risk row (added 2026-11-30 by user request) | harness-adapter | — |
| 40 | `add-workflow-runs` — archived 2026-12-03 (#46) | `workflow-runs` | New FR-36, FR-37 (P1, user decision 2026-11-30: in v0.1, does not hold the release gate); new event kind `workflow.run` (final name from 39, ADR-059); workflow run groups in the projector and crew canvas, agents linked to a run only on evidence (TRD R2); NFR-07 | go-backend + harness-adapter + frontend | 39, 10, 13, 16 |

### Wave 3 — Stages (M3)

| # | Change | Capability | Covers | Owner | Depends on |
|---|---|---|---|---|---|
| 18 | `add-stage-detection` — archived 2026-12-01 (#24) | `openspec-stage-detection` | FR-20, FR-21, ARCH §7.1, R3, ADR-045; skill and Bash detection emit `stage.enter/exit` marked `payload.source` and a coalesced reconcile request; risk moderate (decision 2026-11-30: the projector and TypeScript fold of `stage.*` moved to 19) | openspec-integration | 07, 10 |
| 19 | `add-openspec-reconciler` — archived 2026-12-01 (#27) | `openspec-reconciliation` | FR-22, FR-24, FR-25, FR-26; projector fold of `stage.*` and `change.sync` (CLI over inference, moved from 18 on 2026-11-30; the TypeScript mirror moved to 15 on 2026-12-01); takes 18's reconcile requests | openspec-integration + go-backend | 18 |
| 20 | `add-stage-pipeline-ui` — archived 2026-12-03 (#53) | `stage-pipeline-view` | FR-23, FR-25 notice | frontend | 15, 19 |
| 21 | `add-change-board` — archived 2026-12-03 (#56) | `change-board` | FR-74, FR-76; carries the CLI `status` word on the projection `Change` (additive, poller writes it into `change.sync`) | frontend + go-backend | 19, 20 |
| 22 | `add-worktree-labels` — archived 2026-12-03 (#54) | `worktree-labels` | FR-75 | harness-adapter + go-backend + frontend | 07, 16 |

### Wave 4 — Approvals and steering (M4)

| # | Change | Capability | Covers | Owner | Depends on |
|---|---|---|---|---|---|
| 23 | `add-approval-broker` — archived 2026-12-01 (#31) | `approval-broker` | FR-60…FR-65, SEC-07 (structural: only the broker answers a `PermissionRequest`), ARCH §7.4, `internal/approval` (`event` only), `POST /v1/approvals/{id}/decision` (`200`, `400`, `401`, `404`, `409`), `approval.decision` outcomes `allow`/`deny`/`expired`/`released` with `by` and `duration_ms`, adapter `Permission`/`Decision`, hold window used as given (ADR-024), ADR-049 — **SEC** | go-backend (+ harness-adapter, qa-engineer) | 10, 11, 12 (10 and 12 in flight when applied; stacked on 12) |
| 24 | `add-approval-inbox-ui` — archived 2026-12-03 (#43) | `approval-inbox` | FR-63, FR-65, FR-66 | frontend | 15, 23 |
| 25 | `add-steering-queue` — archived 2026-12-03 (#34) | `agent-steering` | FR-67…FR-6B, FR-6D, SEC-11 — **SEC** | go-backend | 03, 10, 11 |
| 26 | `add-soft-pause` — archived 2026-12-03 (#35) | `agent-pause` | FR-6C, SEC-12 — **SEC** | go-backend | 25 |
| 27 | `add-steer-composer-ui` — archived 2026-12-03 (#51) | `steer-composer` | FR-6A, FR-80 composer | frontend | 16, 25, 26 |

### Wave 5 — Export, replay, demo (M5)

| # | Change | Capability | Covers | Owner | Depends on |
|---|---|---|---|---|---|
| 28 | `add-secret-redaction` — archived 2026-12-01 (#18) | `secret-redaction` | SEC-06 masking in `internal/redact` (rule table over every payload string, fixed `[redacted]`, `redacted` count, fail closed to hash and length, ADR-038), `store.capture_content` verified end to end; SEC-09 stays with the UI changes; pipeline wiring, NFR-01 load test and hook-path fail-open checks in 10 — **SEC** | go-backend | 07 (moved before 10 by user decision 2026-11-28; ingest wires it in) |
| 29 | `add-html-export` — archived 2026-12-03 (#47) | `session-export` | FR-70, FR-71, inlined events re-encoded through `event.Decode` + `MarshalJSON` (ARCH §6 canonical-log contract); `specwave export`, token-gated `GET /v1/export`, export page opened by the replay driver (#45) with its CSP as a meta tag with a script hash (user decision 2026-12-02, ADR-061) — **SEC** | go-backend + frontend (offline check: qa-engineer) | 15, 28, 30 |
| 30 | `add-session-replay` — archived 2026-12-03 (#45) | `session-replay` | FR-72, `specwave replay` | frontend | 15 |
| 31 | `add-demo-session` — archived 2026-12-03 (#52) | `demo-session` | FR-73; also wires `scripts/install-test.sh` step 6 (headless `specwave demo`, compare with `testdata/sessions/demo.expected.json` on the install matrix) and the release-tag `SPECWAVE_REQUIRE_DEMO=1` check, moved from 37 (user decision 2026-11-30); the demo log is assembled from the recorded 2.1.332 payloads with synthetic content, not a live recording (user decision 2026-12-02, ADR-064) | qa-engineer | 23, 30 (and 37 merged first) |

### Wave 6 — Release (M6)

| # | Change | Capability | Covers | Owner | Depends on |
|---|---|---|---|---|---|
| 32 | `add-cli-diagnostics` — archived 2026-12-03 (#36) | `cli-diagnostics` | FR-05, `specwave status` (reads `run/token`, ADR-051), `specwave doctor` — **SEC** | go-backend | 02, 12 |
| 33 | `add-hook-forwarder` — archived 2026-12-03 (#10, task 4.3 #48) | `hook-forwarder` | `specwave hook` (TRD §7.1), R1 fallback, `hooks/hooks.command.json`, FR-06, NFR-05, SEC-01, SEC-04, SEC-12; `SessionStart`/`SessionEnd` command hooks for `add-claude-code-plugin` (ADR-028) — **SEC**. Pulled forward 2026-11-28 by user decision, ahead of its wave, because 04 needs it | harness-adapter | 10 (built against a fake hook route; the end-to-end check, task 4.3, ran against 10 and 09 on main on 2026-12-02, #48) |
| 34 | `add-specwave-skill` — archived 2026-12-03 (#50) | `specwave-skill` | FR-90…FR-92 (FR-91 uses `serve --open` from 11) | harness-adapter | 04, 29, 32 |
| 35 | `add-ui-i18n` — archived 2026-12-03 (#39, task 6.3 #49) | `dashboard-i18n` | FR-82, `ui.language` (client side: `setConfiguredLang`; the `/v1/state` settings field is in 12); EN/ID switcher with full accessible names; Indonesian status words Terblokir, Antre, Kedaluwarsa need native-speaker review before v0.1.0 | frontend | 15 (settings field: 12) |
| 36 | `add-npm-launcher` — archived 2026-12-03 (#26) | `npm-launcher` | FR-02, NFR-12; dependency-free Node launcher `@santekno/specwave` (`npm/`), pins in `npm/checksums.json` from `bin/checksums.txt` (`scripts/pin-npm-checksums.sh`), cache shared with the plugin launcher, `npm` publish job gated by `NPM_PUBLISH` and the R6 checkpoint (ADR-046) — **SEC** | release-engineer | 37 (merged, #17) |
| 37 | `add-release-pipeline` — archived 2026-12-01 (#17) | `release-artifacts` | FR-03, NFR-08, NFR-12, TRD §11 CI; raw binaries `specwave_<version>_<os>_<arch>[.exe]` beside the archives (user decision 2026-11-28), `bin/checksums.txt` written with `scripts/pin-checksums.sh` from 04 before the tag (build → pin → tag, content-reproducible binaries, ADR-039; ARCH §14, ADR-029), tag-only `release.yml`, SHA-pinned actions + Dependabot, `docs/RELEASING.md` — **SEC** | release-engineer | 01, 04 (both archived; 04 provides `scripts/pin-checksums.sh` and `bin/checksums.txt`). The demo check in the install matrix reports as skipped on PRs and fails non-prerelease tags until 31, which owns the headless `specwave demo` replay and comparison in `scripts/install-test.sh` step 6 (user decision 2026-11-30); 37 merges without it |
| 38 | `add-project-hygiene-docs` — archived 2026-11-28 (#3) | none (`skip_specs`) | TRD §14 | release-engineer | — |

## Post-v0.1 fixes

Changes found after the 40 v0.1 changes were archived. Each keeps its own row here and names the archived capability it amends.

| # | Change | Capability | Covers | Owner | Depends on |
|---|---|---|---|---|---|
| 41 | `fix-npx-bare-docs` — archived 2026-12-04 (#62) | `npm-launcher` (MODIFIED: "Pass arguments and exit code through", scenario "No arguments") | FR-02, TRD §4.1 and §7.3 `open_browser`; user decision 2026-12-03: keep the code, change the documents. A bare `npx @santekno/specwave` passes no arguments, prints the usage and exits `2`; the live dashboard is `npx @santekno/specwave serve`. README, `npm/README.md`, TRD, CONFIG, ARCHITECTURE §10 and ADR-027 (decision unchanged, corrected command, dated note) are corrected; a launcher test pins zero-argument pass-through. No code behaviour change, no new ADR or risk | release-engineer (+ docs-keeper) | 36, 02 (both archived) |
| 42 | `fix-doctor-remove-quoting` — archived 2026-12-04 (#64) | `cli-diagnostics` (delta) | FR-05, SEC-05: the remove fix for a refused `.specwave/` entry names it only when every character is on an ASCII allowlist (letters, digits, `. _ - /`, the platform separator, space; no leading `-`), else the name-free fix; replaces the POSIX single-quote escaping that fish misreads and the Windows deny list that missed the typographic quotes (security follow-up from the `add-cli-diagnostics` archive review) — **SEC** | go-backend | 32 (archived) |
| 43 | `fix-forwarder-server-pid` | `hook-forwarder` (modified) | `specwave hook` sends nothing unless `server.json`'s `pid` is a live process of the same user (archive security review: a process squatting a crashed server's port could answer a forwarded `PermissionRequest`), ADR-066; SEC-07, SEC-04, SEC-05, FR-06, NFR-05 — **SEC** | harness-adapter (+ go-backend for `cmd/specwave/proc_*.go`) | 33 `add-hook-forwarder` (archived 2026-12-03), 32 `add-cli-diagnostics` (archived 2026-12-03), 01 `bootstrap-go-skeleton` (archived 2026-11-28) |
| 45 | `harden-dashboard-client` | `dashboard-live-state` (MODIFIED: "Token kept out of persistent storage"), `dashboard-shell` (MODIFIED: "Content Security Policy") | SEC-02, SEC-08, FR-83, FR-72: the page drops a token the server rejected (`401`/`403`, live and replay) so no later approval or note carries it, the replay request sends `credentials: 'omit'` like every other request, and the header CSP gains `frame-ancestors 'none'` (archive security review nits; no ADR, no new endpoint, key, kind, or command) — **SEC** | frontend (+ go-backend for one test string, qa-engineer for the e2e spec) | 05, 15, 24, 27, 30 (all archived) |
| 44 | `fix-pause-resume-retry` | `agent-pause` (MODIFIED: "Pause expires automatically", scenario "Restart resume retried after a full queue") | FR-6C, NFR-05, NFR-01: the `agent.resume` (`expired`) a reopened session's log owes for a pause a restart cleared is held as an owed resume when the full ingest queue refuses it and retried by the pause expiry sweep, exactly once; the agent's stop or session end cancels it, a new pause replaces it (closes the ARCHITECTURE §15 follow-up from the `add-soft-pause` review). No new event kind, endpoint, or config key; no ADR or TRD risk — **SEC** | go-backend | 26 `add-soft-pause` (archived 2026-12-03), 25 `add-steering-queue` (archived 2026-12-03), 10 `add-hook-ingest` (archived 2026-12-01) |
| 46 | `fix-npm-cache-mode-ci-order` | `npm-launcher` (MODIFIED: "Cache verified binaries"), `plugin-packaging` (MODIFIED: "Verified download"), `release-artifacts` (ADDED: "Export template tested as built") | FR-02, NFR-12, SEC-05, FR-70, SEC-08, ADR-069 (reserved): two nits from the archive security review. The shared cache's binary is owner-only `0700` (was `0755`) in both launchers, and a cached binary that group or others can write, or another user owns, is deleted and not run (npm exits 1, the plugin launchers fetch a fresh one, `hook` stays silent and never downloads); a looser but unwritable one (the `0755` of earlier launchers) is set to `0700` after its SHA-256 matches. CI builds the web bundle before the Go tests, and `make test-built` fails `TestExportTemplate` when it only saw the committed placeholder — **SEC** | release-engineer (+ harness-adapter for `bin/`, docs-keeper) | 36 `add-npm-launcher`, 04 `add-claude-code-plugin`, 29 `add-html-export`, 37 `add-release-pipeline` (all archived) |
| 47 | `test-doctor-fix-shell-parse` | `cli-diagnostics` (ADDED: "Printed fixes are checked by the shells they target") | FR-05, SEC-05: a Go test parses every remove fix `doctor` prints, without running it, in each installed target shell (`sh`, `dash`, `bash`, `zsh`, fish; `cmd.exe`, Windows PowerShell 5.1, PowerShell 7) and checks the intended words; the Windows CI job fails unless the `cmd.exe` and both PowerShell parts passed; fish is never installed in CI (ADR-040). Follow-up F4 of `fix-doctor-remove-quoting`; no production code change | qa-engineer (+ release-engineer for `.github/workflows/ci.yml`) | 42 `fix-doctor-remove-quoting` (merged #64, archive in flight), 32 `add-cli-diagnostics` (archived 2026-12-03) |
| 48 | `fix-forwarder-zombie-pid` | `hook-forwarder` (RENAMED + MODIFIED: "Refuse a zombie or foreign server pid", from "Unix owner check follows signal permission"; MODIFIED: "Forwarder sends only to the recorded live server", "Forwarder fails open"), `server-lifecycle` (ADDED: "Stale record when the recorded pid is not this user's running process") | Archive security review of `fix-forwarder-server-pid`: on macOS `kill(pid, 0)` succeeds for any user's zombie, so the forwarder and `serve` now read the kernel's process record on macOS (`kern.proc.pid` sysctl) and Linux (`/proc/<pid>/status`), refuse a zombie and any process whose real or effective uid is not the caller's, for root too; `serve`, `stop`, `status`, `doctor` share the check on Unix, so `serve --detach` no longer attaches to a squatter answering `/healthz` with the recorded pid; `withDeadline` recovers a panic; ARCHITECTURE §11 remaining risks corrected, ADR-071; SEC-07, SEC-04, SEC-05, FR-04, FR-06, NFR-05. Standard library only. Archive after row 43 — **SEC** | harness-adapter (+ go-backend for `cmd/specwave/proc_*.go`, `serverfile.go`, `diag.go`, `stop.go`) | 43 `fix-forwarder-server-pid` (merged #65, not archived: archive this change after it), 33 `add-hook-forwarder` (archived 2026-12-03), 32 `add-cli-diagnostics` (archived 2026-12-03), 01 `bootstrap-go-skeleton` (archived 2026-11-28) |
| 49 | `fix-doctor-reason-line` | `cli-diagnostics` (ADDED: "A reason shows a runtime entry's name safely") | FR-05, SEC-05: a `doctor` reason shows a `.specwave/` entry name as it is only when it is on the remediation allowlist with no space and at most 160 characters, else double-quoted with every space, control, layout, and non-ASCII character escaped, cut at 160 with `...`; walk-error and `server health` causes print no path (the project directory's name never reaches them); the `port` reason no longer prints the configuration error, the hooks reason names project settings files relative to the project, and every reason folds a run of spaces into one; so a long run of spaces cannot make a wrapped reason look like a `fix:` line (security follow-up from the `fix-doctor-remove-quoting` archive review); README's "quoted" row corrected to the allowlist rule — **SEC** | go-backend (+ docs-keeper) | 42 `fix-doctor-remove-quoting` (merged #64, archive in flight), 32 `add-cli-diagnostics` (archived 2026-12-03) |
| 50 | `fix-doctor-probe-loopback` | `server-lifecycle` (ADDED: "Dial a recorded server only on this machine"), `cli-diagnostics` (ADDED: "Doctor reports a server record that names another machine", "A reason keeps a path outside the project as it is") | NFR-10, SEC-01, FR-04, FR-05, NFR-05: `serve`, `stop`, `status`, and `doctor` dial the host in `.specwave/run/server.json` only when it is a loopback literal, `localhost`, empty or the wildcard (dialed on loopback), or (user decision 2026-12-04, option B, ADR-073) a non-link-local address of this machine, always by the literal, never resolved; any other host is never contacted or printed as a URL, `serve` and `stop` replace the record as stale, `status` and `doctor` report it unusable with the remove fix; `doctor`'s hooks reason keeps a sibling of the project path such as `<project>-claude` as it is; README row 110 wording (security and QA follow-ups of `fix-doctor-reason-line`) — **SEC** | go-backend (+ docs-keeper) | 49 `fix-doctor-reason-line` (stack base, PR pending), 32 `add-cli-diagnostics` (archived 2026-12-03), 01 `bootstrap-go-skeleton` (archived 2026-11-28) |

## Release gate

v0.1.0 ships when every P0 requirement is covered by an archived change, the demo replays
identically on all five platforms, and a clean-machine install meets G1 (TRD §11).

Cross-cutting checks owned by `specwave-qa-engineer` in every wave: NFR-01 load test stays green,
reducer parity golden set passes in Go and TypeScript, axe reports no serious issues (FR-84).
