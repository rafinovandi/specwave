# Tasks

## 1. Risk and gates

- Risk: **high**. This change covers export and redaction (SEC-marked in ROADMAP) and adds a new token-gated route and a new CLI command.
- Roles:
  - Stage 1: `specwave-go-backend` (export, cmd, api) and `specwave-frontend` (export entry).
  - Stage 3: `specwave-qa-engineer` (secret fixture export, determinism).
  - Stage 4: `specwave-qa-engineer` (offline Playwright).
  - Docs: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- Skipped:
  - Stage 2: no harness payload or OpenSpec field is read directly; export reads stored events only.
- Skills: specwave-invariants, specwave-event-model, specwave-design-system, golang-patterns, golang-testing, frontend-design.
- [x] 1.1 Preflight:
  - `git status --short --branch` on branch `change/add-html-export`.
  - `add-ui-live-state` and `add-secret-redaction` are archived, or the user accepts them as in flight. Note whether `add-session-replay` is present.
  - `openspec validate add-html-export --strict` passes.
  - `go`, `node` and `pnpm` are present.
  - `lsof -i :4777` is empty.
  - A scratch `store.dir` is set.

  Verify: results recorded under this task.
  - Result (2026-12-02, stage 1): branch `change/add-html-export` in worktree `.claude/worktrees/add-html-export`, rebased on `origin/main` eebdf05 (no other commits). `add-secret-redaction` archived; `add-ui-live-state` merged (not archived, in flight with the user's wave plan); `add-session-replay` present (merged #45): the export uses its replay driver. `openspec validate add-html-export --strict`: valid. go1.27.4 (`GOTOOLCHAIN`), node v20.19.0, pnpm 10.33.4 (`pnpm --dir web install --frozen-lockfile`). `lsof -i :4777`: empty. Scratch store `<scratchpad>/wf4-add-html-export/store`; port 4777 never used (the CLI needs no server; API tests use `127.0.0.1:0`).
- [x] 1.2 Get the user's decision on the export CSP (a meta tag with one script hash; proposal Impact "Pending user decision") before task 2.1. Verify: answer recorded in proposal Impact.
  - User decision 2026-12-02 (approved): CSP as a `<meta http-equiv="Content-Security-Policy">` tag allowing exactly one bootstrap script by hash, no `'unsafe-inline'`, no other script source; served UI keeps `script-src 'self'`. Recorded in proposal Impact, ARCHITECTURE §11 CSP row and §16 ADR-061 "Export CSP via meta tag with a script hash", and the `specwave-design-system` skill.

## 2. Export bundle (`specwave-frontend`)

- [x] 2.1 Add an `export.html` Vite entry with inlined assets and the CSP meta tag approved in 1.2, embedded through `internal/web`. Verify: the built file contains exactly one script and the CSP hash matches it.
  - Evidence: `web/export.html`, `web/vite.export.config.ts`, `web/scripts/{build-export,export-lib}.mjs` (inline JS and CSS, CSP `default-src 'none'; script-src 'sha256-…'; style-src 'sha256-…'; img-src data:; object-src 'none'; base-uri 'none'; form-action 'none'`), staged to `internal/web/bundle/export/dist/export.html` and read by `web.ExportTemplate` (committed script-free placeholder otherwise). `pnpm --dir web build`: "export ok: 143.0 KB, one hashed script". `scripts/export-lib.test.mjs` (14 tests) and Go `internal/web` `TestExportTemplate` (built template: exactly one executable script, `script-src` equals its hash, styles by hash, no `'unsafe-inline'`/remote/`'self'`) pass.
- [x] 2.2 Bootstrap the store from an inline JSON events block using the shared reducer: the replay driver when available, otherwise fold to the final state. Verify: the final state equals the projector golden output.
  - Evidence: `web/src/state/exported.ts` (data block → `createReplay` → seek to end, `replayActive`), `web/src/export.tsx`, `web/src/components/ExportNotice.tsx`. `src/state/exported.test.ts`: every golden session in `testdata/sessions` (40) through the escaped data block folds to its `.state.json` (55 tests pass). Headless Chromium check of a CLI export from `file://` with every non-file request aborted: renders, replay state `ended`, 3 crew cards, 0 requests, 0 console or CSP errors (scratch script; the stage 4 spec is task 6.1).

## 3. Assembly and redaction (`specwave-go-backend`)

- [x] 3.1 Implement `internal/export` with a per-kind metadata allowlist for redacted mode, and escape `<` when inlining. Verify: tests show a fixture with secrets and prompts yields no match in either output file.
  - Evidence: `internal/export` (`sanitize.go` per-kind allowlist for all 31 kinds, `export.go` streaming Writer with `<`, `>`, `&`, U+2028/9 escaped). `TestEveryKindHasAllowlist`, `TestDefaultExportHasNoContent` (fixture secrets and prompts built at run time; masked log and a log written before masking; zero matches in the HTML and the events file), `TestDataBlockEscapes`, `TestMetadataShapes` pass; coverage 96.8%.
- [x] 3.2 Implement content mode: keep the masked content and show a visible "includes content" label. Verify: golden test.
  - Evidence: golden files `testdata/export/kinds.{redacted,content}.events.jsonl` (`TestKindsGolden`, `-update` to regenerate); `TestContentExport` (bodies kept, fixture secrets masked even from an unmasked log, `"content":true`); `TestGoldenSessionsFoldUnchanged` (content export of every golden session folds to its golden state; redacted keeps agents, statuses, changes, stages, requests). Label: `ExportNotice` word + icon, `ExportNotice.test.tsx`.
- [x] 3.3 Make output deterministic for identical inputs. Verify: two runs produce identical bytes.
  - Evidence: `TestDeterministic` (two runs, identical HTML and events bytes, both modes); `TestCanonicalForm` (non-canonical line re-encoded through `event.Decode` + `MarshalJSON`).

## 4. Entry points (`specwave-go-backend`)

- [x] 4.1 Add `specwave export [--session] [-o] [--include-content]`, writing the HTML file and `events.jsonl`. Verify: CLI tests for latest, an explicit id and an unknown id.
  - Evidence: `cmd/specwave/export.go`; `TestExportCommand` (latest by last event, explicit id with the default name `<name>-<id>.html`, `--include-content` with `.htm`, unknown id exits 1 naming the session and leaves no file; files `0600`, written through temp files and renamed), `TestExportUsageAndEmptyStore` (no store dir is not created; usage errors exit 2), `TestExportPaths`.
- [x] 4.2 Add the token-gated `GET /v1/export?session=&content=0|1`. Verify: contract tests for 200 and 401.
  - Evidence: `internal/api/export.go`, registered `TokenRequired`; `TestExportRoute` (401 without or with a wrong token and with `?token=`; 200 attachment with CSP, nosniff, no-store; `content=1`; `latest`/no session = current; 404 unknown, case variant, traversal; 400 `invalid_export`), `TestExportUnavailable` (503 no store, degraded), `TestExportNothingRecorded`, `TestExportStoreErrorGives500`.
- [x] 4.3 Require a per-export opt-in even when `export.redact: false`. Verify: test.
  - Evidence: `TestExportRedactFalseStillNeedsOptIn` (`SPECWAVE_EXPORT_REDACT=false` without `--include-content`: redacted, and a stderr notice). The HTTP route never reads `export.redact`.

## 5. Tests (`specwave-qa-engineer`)

- [x] 5.1 TEST SCOPE high. Run on the branch and record the counts in the Review group:
  - `go vet ./...`
  - `go test -race ./...`
  - `pnpm --dir web test`
  - the golden parity test

  The hook path is unchanged, so record "NFR-01 load test: not run, hook path unchanged".
  - Result (2026-12-02, stage 3, go1.27.4; load average 3.4 at the start, 9.4 at the end): `go vet ./...` exit 0; `gofmt -l cmd internal scripts` empty; `go test -race -count=1 -short ./...` exit 0 in 72 s: 27 packages ok, 1,080 top-level tests and 3,098 subtests passed, 0 failed, 18 skipped. The 18 are the heavy timing and RSS tests that `-short` skips (NFR-01 hook loads, NFR-02/NFR-06 store recovery and fsync, forwarder and normalize latency, replay memory, the crash helper); none exercises the export. Golden parity: Go `TestGoldenSessions` 40, `TestGoldenLogsAreCanonical` 40, `TestGeneratedSessionsUpToDate` 10; TypeScript `src/state/parity.test.ts` 162 passed. `pnpm --dir web test` at load 7.9 to 8.8: 1,013 passed, 1 failed, 1 skipped; the failure is the timing bound of `src/state/replay.test.ts` "scrubs a 100k-event log back from the end in under 200 ms" (255 ms) in a module this change does not touch; rerun alone at load 8.45: passed. Export web tests: `src/state/exported.test.ts` 53, `src/components/ExportNotice.test.tsx` 4, `scripts/export-lib.test.mjs` 15. `make lint` (web checks on): exit 0. `make build`: exit 0, "export ok: 143.0 KB, one hashed script". NFR-01 load test: not run, hook path unchanged.
- [x] 5.2 Grep a default export of the secret fixture session for every fixture secret and every prompt string. Verify: zero matches.
  - Result: the real binary's default export of the e2e secret fixture (`specwave export --session e2e-export-secrets -o default.html`; 5 fake secrets built at run time, 4 prompts, written as a log from before masking): 0 matches in `default.html` and 0 in `default.events.jsonl`; positive control: 76 matches in the fixture log. Over HTTP on a real `serve --port 0` (scratch project): the default download has 0 secret and 0 prompt matches; `content=1` has 0 secrets, all 4 prompts, and `[redacted]`.

## 6. Browser check (`specwave-qa-engineer`)

- [x] 6.1 Write `web/e2e/specs/add-html-export.spec.ts` that opens the export from `file://`.
  - One `test()` per spec scenario the browser can show, titled `session-export › <scenario>`.
  - A screenshot after every step.
  - An axe scan.
  - Light and dark themes.
  - Viewport 1280; 400 skipped because the layout is unchanged.
  - Every network request is blocked and logged; any logged request fails the run.

  Verify: report at `<scratchpad>/add-html-export-e2e/report/`.
  - Result (2026-12-02, stage 4): `web/e2e/specs/add-html-export.spec.ts`, `web/e2e/playwright.add-html-export.config.ts`, `web/e2e/add-html-export.setup.ts`, `web/e2e/support/export.ts`. Each test runs the real `specwave export` in its own scratch project (fixture with fixed ULIDs and timestamps) and opens the written file from `file://` with the context offline and every request that is not `file:` aborted and logged; teardown fails the run on any logged request. 6 tests on 6 projects (1280 light and dark in English and Bahasa Indonesia, 400 light English, 400 dark Indonesian): 36 passed in 30.2 s at load 11.0 to 13.4, 0 blocked requests, 36 axe scans with 0 violations. 400 ran after all: the export banner is a new region above the dashboard. No reduced-motion project: the change adds no animation. Report: `<scratchpad>/wf4-add-html-export/add-html-export-e2e/report/index.html`.
- [x] 6.2 E2E regression: grep `web/e2e/specs/` for the export entry and the views it renders, then run only the matching titles. Verify: list recorded, or "e2e regression: none open the view".
  - Result: no existing spec names `/v1/export`, `export-notice`, `ExportNotice`, the export driver, `export.html`, or an `export.*` key: e2e regression: none open the export view. Because the change edits shared surfaces (the en and id catalogs, `internal/web`), these ran too: `dashboard-shell › (Offline load|No CSP violations)` (the served UI keeps `script-src 'self'`): 10 passed; `dashboard-i18n ›`: 24 passed.
- [x] 6.3 Give the user the result table and the report path. List the HTTP-only scenarios as `not in e2e: <reason>`, each with its Go test. Verify: table shown.
  - Ready (2026-12-02): the table and the report path are in the stage 4 summary and in the Review group below. Not in e2e: "Unknown session" (a CLI exit code, no page; `TestExportCommand/Unknown_session`, `TestExportUsageAndEmptyStore`) and "Without token" (an HTTP status; `TestExportRoute/Without_token:_401`, `TestNewHandlerRoutes`, and a seam check on a real `serve`). Tick when the user has had the report.
  - 2026-12-03: the result table (36 of 36 passed: six scenarios on six projects, 1280 light, dark, light-id, dark-id and 400 light, dark-id) and the report path (`<session scratchpad>/wf4-add-html-export/stage5/add-html-export-e2e/report/index.html`) were handed to the user in the apply session, with the two HTTP-only scenarios as `not in e2e` and their Go tests (Unknown session: `TestExportCommand/Unknown_session`, `TestExportUsageAndEmptyStore`; Without token: `TestExportRoute/Without_token:_401`, `TestNewHandlerRoutes`). Ticked by the orchestrator after delivery.

## 7. Documentation (`specwave-docs-keeper`)

- [x] 7.1 Check TRD §4.5, §7.1 `specwave export`, §7.2 `/v1/export` and §7.3 `export.redact` against the CLI and contract tests. Verify: diff or "no drift".
  - Checked 2026-12-02 against `cmd/specwave/export.go` and `internal/api/export.go`: TRD §7.1 export row (defaults, exit codes, `export.redact` rule) and §7.2 `/v1/export` row amended to match ARCHITECTURE §8; §4.5 and §7.3 `export.redact` unchanged; docs/CONFIG.md `export.redact` row gained the FR-71 note.
- [x] 7.2 Update ARCHITECTURE §8 Others, §11 CSP row (export variant) and §12 export driver. Add the export-CSP ADR row in §16. Verify: diff.
  - Verified 2026-12-02: ARCHITECTURE §8 `/v1/export` row, §11 CSP row (export variant), §12 export driver, §16 ADR-061 (after ADR-059, number reserved) present and agree with each other and the code.
  - Stage 1 drafted these with the decision record (ADR-061, §8 Others route contract, §11 export CSP variant, §12 export driver); the docs-keeper verifies and ticks.
- [x] 7.3 Check the README "Replay and export" bullet. Verify: diff or "no drift".
  - No drift 2026-12-02: README has no 'Replay and export' bullet; line 38 mirrors TRD §3.1 Output ('a redacted HTML export, replay') and line 173 says exports are redacted by default.
- [x] 7.4 Add the export CSP note to `.claude/skills/specwave-design-system`. Verify: diff.
  - Verified 2026-12-02: `.claude/skills/specwave-design-system/SKILL.md` 'Export page (ADR-061, user decision 2026-12-02)' matches ARCHITECTURE §11 and ADR-061; event-model and invariants skills need no change.
  - Stage 1 drafted the note ("Export page (ADR-061, user decision 2026-12-02)"); the docs-keeper verifies and ticks.
- [x] 7.5 Run the docs-keeper sweep. Verify: sweep report.
  - Sweep 2026-12-02: touched docs/TRD.md (§7.1, §7.2), docs/CONFIG.md (export.redact), openspec/ROADMAP.md (row 29: capability, owner, depends 15, 28, 30). No drift: README.md, docs/RESEARCH.md (no claim changed), CLAUDE.md, invariants and event-model skills. TRD §13 risks unchanged (none resolved; R24 unused). `openspec validate add-html-export --strict` valid.
- [x] 7.6 Check that `git diff --stat -- assets/logo docs/LOGO.md` is empty.
  - `git diff --stat main...HEAD -- assets/logo docs/LOGO.md` is empty (2026-12-02).

## 8. Review

Stage 3 and 4 evidence (`specwave-qa-engineer`, 2026-12-02). Counts are in 5.1, 5.2, 6.1 and 6.2.

Delta scenario to test:

| Requirement › scenario | Go | Web unit | e2e (`session-export › …`, 6 projects) |
|---|---|---|---|
| Export command › Export latest (FR-70) | `cmd/specwave` `TestExportCommand/Export_latest` | — | Export latest: 6 passed |
| Export command › Unknown session (FR-70) | `TestExportCommand/Unknown_session`, `TestExportUsageAndEmptyStore` | — | not in e2e: CLI exit code, no page |
| Self-contained offline page › Open from file (FR-70, NFR-10) | `internal/web` `TestExportTemplate`, `internal/export` `TestGoldenSessionsFoldUnchanged` | `exported.test.ts` (40 goldens through the data block), `export-lib.test.mjs` | Open from file: 6 passed (golden fold equals `.state.json`; only the file requested) |
| Redacted by default › Default export has no content (FR-71, SEC-06) | `TestDefaultExportHasNoContent`, `TestKindsGolden`, `TestEveryKindHasAllowlist`, `TestMetadataShapes`, `TestExportRoute/default_is_redacted,_as_a_download` | `ExportNotice.test.tsx` | Default export has no content: 6 passed |
| Content opt-in › Include content (FR-71, SEC-06) | `TestContentExport`, `TestExportCommand/Include_content`, `TestExportRoute/content=1_includes_content` | `ExportNotice.test.tsx` | Include content: 6 passed |
| Export over HTTP › Without token (FR-70, SEC-02) | `TestExportRoute/Without_token:_401`, `TestNewHandlerRoutes` | — | not in e2e: HTTP status; seam check on a real `serve` below |
| Export respects configuration › Config does not silently include content (FR-71) | `TestExportRedactFalseStillNeedsOptIn` | — | Config does not silently include content: 6 passed (project `config.yaml`) |
| Strict policy › Injected markup in exported message (SEC-08, SEC-09) | `TestDataBlockEscapes`, `TestAppendScriptSafe`, `TestExportTemplate` | `exported.test.ts` (escaped block reads back literally) | Injected markup in exported message: 6 passed (literal text; meta CSP refuses an injected inline script, a remote script, an inline handler, and `eval`) |

Mutation check (scratch copies, never the worktree; each mutant built into its own binary):

| Mutant | Killed by |
|---|---|
| Redacted `msg.*` keeps `text` | `TestEveryKindHasAllowlist`, `TestKindsGolden`, `TestDefaultExportHasNoContent`; e2e Default export has no content, Config does not silently include content |
| No re-masking in the export | `TestContentExport`; e2e Include content |
| `export.redact: false` includes content | `TestExportRedactFalseStillNeedsOptIn`; e2e Config does not silently include content |
| `/v1/export` public | `TestExportRoute`, `TestNewHandlerRoutes` |
| No script-safe escape in the data block | `TestAppendScriptSafe` (e2e and `TestDataBlockEscapes` survive: `MarshalJSON` already escapes `<`, `>`, `&`; defence in depth) |
| Banner always says Redacted | `ExportNotice.test.tsx` (2); e2e Include content |
| Message body through `innerHTML` | `MessageStream.test.tsx` (1); e2e Injected markup, Open from file, Include content |
| Export driver fetches a URL | e2e: all 6 (unit tests survive) |
| CSP adds `'unsafe-eval'` | build refuses it (`build-export.mjs`); with that check off: `TestExportTemplate`, `export-lib.test.mjs` (2), e2e Injected markup |
| Opens one event before the end | `exported.test.ts` (41); e2e: all 6 |
| CSP allows `connect-src https:` and the driver fetches | e2e: all 6, and teardown fails the run with 6 logged requests (the guard itself works) |

Seam check of `GET /v1/export` on a real `serve --port 0 --detach` (scratch project, token read from `.specwave/run/token`, never printed; stopped after): no token 401, `?token=` 401, foreign `Host` 403; default 200 `text/html; charset=utf-8`, `attachment; filename="specwave-e2e-export-secrets.html"`, `no-store`, `nosniff`, the served CSP header, `content: false`, 25 events, no secret or prompt, no token in the body; `content=1` 200 with `content: true`, prompts present, secrets masked; `session=nope` 404; `content=yes` 400. Determinism through the binary: six independent `export --session latest -o run.html` runs gave byte-identical `run.html` and `run.events.jsonl`.

Observations (non-blocking, no requirement broken): the offline export's header indicator reads "Connected" (the export driver sets it so no reconnect notice shows); the export banner and the replay word already say it is an export.

- [x] 8.1 Stage 5 gate: `specwave-qa-engineer` returns ship. Verify: verdict recorded here.
  - Verdict (2026-12-02, stage 5, snapshot 2cc93c0, go1.27.4): **ship**. All 8 delta scenarios met; no failing test, broken invariant, or secret-shaped literal in the diff (scan of the 3,531 added lines: none). Product code is unchanged since stages 3 and 4 (the two amends added only e2e files, docs and tasks), so the stage 4 regression list is reused and was rerun.
  - TEST SCOPE high, rerun on the branch: `go vet ./...` exit 0; `gofmt -l cmd internal scripts` empty; `go test -race -count=1 ./...` without `-short` (heavy-test slot; load 11.6 at the start, 18.4 at the end) exit 0 in 109 s: 26 packages ok (`internal/adapter/codex` has no tests), 1,096 top-level tests and 3,104 subtests passed, 0 failed, 2 skipped by design (`TestCrashHelperProcess` helper; `TestRecover100kRSS_NFR02` "RSS is not meaningful under -race"). Golden parity: Go `TestGoldenSessions` 40, `TestGoldenLogsAreCanonical` 40, `TestGeneratedSessionsUpToDate` 10; TypeScript `src/state/parity.test.ts` 162. `pnpm --dir web test` (load 10.6 to 13.0): 1,013 passed, 1 failed, 1 skipped; the failure is the timing bound of `src/state/replay.test.ts` "scrubs a 100k-event log back from the end in under 200 ms" (1,281 ms), a module this change does not touch; rerun alone at load 12.4: passed. Export web tests: `exported.test.ts` 53, `ExportNotice.test.tsx` 4, `export-lib.test.mjs` 15, `i18n.test.ts` 30, `MessageStream.test.tsx` 24. `make lint` exit 0; `make build` exit 0 ("export ok: 143.0 KB, one hashed script"); `make smoke` on a free port exit 0 (binary 9,513,314 bytes); `openspec validate add-html-export --strict` valid; go.mod, go.sum, the pnpm lockfile and `.github/` unchanged.
  - NFR-01: the hook path did not move (`internal/api` only registers the route); one strict run since the package changed: `TestHookLoad_NFR01` without `-race` at load 11.6, round-trip p99 2.41 ms, handler p99 0.93 ms: PASS.
  - Acceptance on the real binary (scratch project, `serve --port 0 --detach`, recorded 2.1.332 hook payloads carrying fake secrets built at run time, server stopped after): 33 of 33 checks. Export latest: exit 0, `run.html` and `run.events.jsonl` written `0600`, latest is the most recent session. Unknown session: exit 1, stderr names it, nothing written. Default export: 0 secret and 0 prompt or content matches in either file; tool names, `cwd` and statuses kept. Include content: bodies present, secrets masked, `content: true`, markup never raw in the file. Without token: 401 with no token, a wrong one, or `?token=`; foreign `Host` or `Origin` 403; with the token 200 attachment with the served CSP, `content=1` with content, unknown session 404, `content=yes` 400. Config: `SPECWAVE_EXPORT_REDACT=false` and project `export.redact: false` both redacted, with the stderr notice. Determinism: two runs byte-identical; an export taken while `serve` ran equals the one after stop. The first run's fixture put a fake token in a task description as a bare word with no secret-like name; no SEC-06 pattern names it, so the store and the content export keep it (the banner says "Known secrets are masked"); the fixture was changed to `API_TOKEN=…`, which is masked.
  - Browser: the stage 4 spec rerun after `make build` (`SW_E2E_SKIP_BUILD=1`): 36 passed in 26.1 s at load 9.9 to 10.8, 0 blocked requests, 36 axe scans with 0 violations; report `<scratchpad>/wf4-add-html-export/stage5/add-html-export-e2e/report/index.html`. Regression: `dashboard-shell › (Offline load|No CSP violations)` 10 passed, `dashboard-i18n ›` 24 passed. The acceptance exports opened offline in Chromium: banner word, final state, literal markup, no injected script, no CSP violation, no request (15 of 15). Firefox and WebKit not run: the Playwright 1.65.1 builds are not installed here.
  - Extra checks (scratch): every golden session exported redacted by the binary folds to the same state in Go (`specwave replay` `GET /v1/state`) and TypeScript (`store.ts`): 40 compared, 0 differ. A 100k-event session (NFR-02): `specwave export` max RSS 57.5 MB redacted and 57.3 MB with content, 0.5 s; 22 MB and 38 MB pages, each with the over-20-MB warning; each opens from `file://` at "Event 100000 of 100000" in 354 and 427 ms with 0 requests.
  - Follow-ups (non-blocking): requirement ids missing from 14 Go test comments; the offline export's header reads "Connected" (`web/src/state/exported.ts:69`); Chromium-only export e2e; no committed Go/TS fold golden for a redacted export; ARCHITECTURE §8 `/v1/export` row omits the `500` the handler returns on a store read error. Task 6.3 (the user has had the stage 4 report) is still open.
- [x] 8.2 Stage 5 gate: `specwave-security-reviewer` returns `VERDICT: pass` for SEC-06, SEC-08, SEC-09 and FR-71. Verify: verdict recorded here.
  - Verdict (2026-12-02, stage 5 round 1, snapshot 2cc93c0, read-only review of `git diff origin/main...HEAD`): **ship** (`VERDICT: pass`), returned to the apply workflow together with the QA ship in 8.1. No blocking security finding; product code unchanged since.
- [x] 8.3 Record each loop round, or "no loop". Verify: lines present.
  - Round 1 (2026-12-02): QA ship, security ship. No loop: no fix round ran.
- [x] 8.4 Write `add-html-export-commit.txt` and `PR-<nn>-add-html-export.md` in the scratchpad and show both raw. Verify: both shown; nothing committed.
  - Written 2026-12-02 as `<scratchpad>/add-html-export-commit.txt` and `<scratchpad>/PR-add-html-export.md` (PR number not yet known). The apply workflow amends the one local commit with the commit file; nothing pushed, no PR opened. Finalize checks: secret-shaped literal grep over the 3,539 added lines of `git diff origin/main...HEAD` (`dapi`+hex, `xox[bpas]-`, `ghp_`, `github_pat_`, `sk-`, `AKIA`+16, `glpat-`, `-----BEGIN`, `eyJ`): no match; `go vet ./...` exit 0; `go test -race -short -count=1 ./...` 26 packages ok, 0 failed, 71 s (load 5.8 to 9.1); `gofmt -l cmd internal scripts` empty; `openspec validate add-html-export --strict` valid.

## Workflow follow-up

- Archive after the security reviewer passes: run the docs-keeper sweep, then `openspec validate add-html-export --strict`, then archive.
- After archive, confirm the main spec has a Purpose and mark the ROADMAP row archived.
- Clean up only this change's worktree, servers, exports and e2e output.
- [x] Archive docs sweep (2026-12-03, orchestrator workflow): ARCHITECTURE §4 (`internal/web/bundle/export/`, export page build script), §12 tree (`export.html`, `src/export.tsx`, `build-export.mjs`, `state/exported.ts`, `ExportNotice.tsx`) and redaction allowlist wording, §14 build and `make clean`; TRD FR-71 and the delta spec "Redacted by default" widened to name the content-free ids and labels `sanitize.go` keeps (security nit); RESEARCH §4.5 static export row now Adopt (shipped); README `make clean`; CLAUDE.md (`export` command, `GET /v1/export`, `internal/export`, `web/` export build, `make build`/`make clean` comments).
- [x] Archive cleanup (2026-12-03): worktrees removed after checking each was clean and its head equalled the merged PR head (squash merges, so merge-base --is-ancestor does not hold): add-change-board, add-demo-session, add-hook-forwarder-finish, add-html-export, add-npm-launcher, add-specwave-skill, add-stage-pipeline-ui, add-steer-composer-ui, add-ui-i18n-finish, add-ui-live-state-finish, add-worktree-labels, plus fix and CI worktrees of the batch; local branches deleted, remote branches kept; no specwave server running, port 4777 free; e2e reports in the session scratchpad kept (handed to the user).
