# Tasks

## 1. Risk and gates

- Risk level: **high** — the change adds a field to the projection `Change` in Go and TypeScript (projector, replay compatibility NFR-07); the UI part alone would be moderate.
- Roles: stage 1 `specwave-go-backend` (projector field), `specwave-frontend` (reducer mirror, lanes, board UI); stage 2 skipped; stage 3 `specwave-qa-engineer` (golden update and parity); stage 4 `specwave-qa-engineer` (Playwright against `specwave demo`); docs `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`.
- Skipped: stage 2 — `status` is already decoded by `add-openspec-reconciler`, whose contract check covers it; this change reads it from `change.sync`.
- Skills: `specwave-invariants`, `specwave-event-model`, `specwave-design-system`, `frontend-design`, `golang-patterns`, `golang-testing`.
- [x] 1.1 Run preflight: `git status --short --branch` on branch `change/add-change-board`, Depends on changes archived or accepted in flight, `openspec validate add-change-board --strict`, `go version`, `node`/`pnpm` present, `lsof -i :4777` free, scratch `store.dir` in the session scratchpad; verify each item has a recorded result under this group
  - Preflight (2026-12-02, stage 1; machine load average 4.34 5.99 5.20 at start): `git status --short --branch` clean on `## change/add-change-board`, created from `change/add-stage-pipeline-ui` (4c96576, which sits on `origin/main` 922a6f5; `git fetch origin` found nothing newer).
  - Depends on: `add-stage-pipeline-ui` in flight, accepted by the orchestrator (this branch is stacked on it and reuses `state/selection.ts`, `StagePipeline`, `StatusBadge`, and its 2026-12-02 rule that agents and messages with no change stay visible); `add-openspec-reconciler` archived 2026-12-01.
  - `openspec validate add-change-board --strict`: "Change 'add-change-board' is valid". Toolchain: `go version go1.27.4 darwin/arm64` (`GOTOOLCHAIN=go1.27.4`), node v20.19.0, pnpm 10.33.4 (`pnpm --dir web install --frozen-lockfile`), `openspec --version` 2.2.0.
  - `lsof -i :4777`: nothing listening. Scratch store dir for any run: `/private/tmp/claude-501/-Users-ihsanarif-Documents-ihsan-specwave/c2be66e1-24f5-4943-ad0e-fc904eef9d2b/scratchpad/wf4b-add-change-board/` (no server was started in stage 1).
  - Finding recorded at preflight: `openspec list --json` `status` is decoded (`ListChange.Status`) but the poller never wrote it into `change.sync`, so the design's "the reconciler emits these" did not hold for `status`; the poller now emits it (design Decisions, proposal Impact).

## 2. Data (`specwave-go-backend`, `specwave-frontend`)

- [x] 2.1 Carry CLI `status` on the projection's `Change` from `change.sync` in `internal/project/` and `web/src/state/store.ts`, and update the affected golden files in `testdata/sessions/`; verify parity tests pass in Go and TypeScript
  - Go: `Change.Status` (`json:"status"`) in `internal/project/state.go`; `applyChangeSync` reads `payload.status` only when a JSON string (null, number, array, object, boolean leave it), cut to 256 code points; `internal/enrich/openspec/poller.go` writes the list entry's `status` beside the counts (`syncPayload.Status`, omitted when the CLI gave no list entry). TS: `Change.status` in `web/src/state/types.ts`, the same rule in `changeSync` and `hydrate` in `store.ts`.
  - Goldens: `reconcile-basic` carries `no-tasks`/`in-progress`/`complete` per change; `reconcile-hazards` gains 9 events (`status` as string, number, null, array, 300 characters cut to 256, duplicate key, cleared with `""`, a future word); `go test ./internal/project -run 'TestGeneratedSessionsUpToDate|TestGoldenSessions' -update` rewrote every expected state (each gains `"status": ""` and nothing else; checked by diff). `testdata/sessions/README.md` rule table updated.
  - `go test -race -count=1 ./internal/project/...`: ok (43.0 s, load 2.9); new `TestChangeSyncStatus_FR74`, `TestChangeStatusCloneAndJSON_FR74`; `internal/enrich/openspec` ok (first-cycle test asserts `in-progress`/`no-tasks`); TS `pnpm --dir web test`: `src/state/parity.test.ts` folds all 40 goldens (one event at a time, mid-way snapshot, hydrate) and `store.test.ts` covers the status rule, 53 files / 1202 tests passed, 1 skipped.
  - Projection-parity impact: one additive field in both projections, no rule changed; an older log (no `status` member) reads `""` (NFR-07).
- [x] 2.2 Implement pure `laneOf(change)` in `web/src/state/lanes.ts`; verify table tests for each lane, archived-wins, missing counts, and an unknown status string
  - `web/src/state/lanes.ts` (`laneOf`, `groupByLane`, `runningAgents`); `web/src/state/lanes.test.ts`, 23 cases: each lane, archived wins over complete and over no tasks, counts missing with each CLI word, a contradicting word ignored when counts exist, an unknown future word (no tasks stays No tasks; with tasks follows the counts), more done than total, order inside a lane, the Unassigned entry left out, `__proto__` as a change id.

## 3. Board UI (`specwave-frontend`)

- [x] 3.1 Implement `ChangeCard.tsx` with id, title as a text node, stage `StatusBadge`, progress bar with text, and running agent count; verify component test against a fixture and a markup-in-title test
  - `ChangeCard.tsx`: native button; id, optional title, stage word plus `StatusBadge` (word and icon), decorative bar with `3 / 8 tasks` text, `tn('board.card.agents')`. `ChangeBoard.test.tsx` › `ChangeCard`: card content fixture ("add-auth", apply, Running, "3 / 8 tasks", "2 agents"), singular and zero agents, no-tasks sentence, title beside id, and "Title rendered as text" with `<img onerror>`, `<b>`, `<script>` in the title (text equals the input, no child element, no `img`/`b`/`script` in the document).
- [x] 3.2 Implement `ChangeBoard.tsx` with four labelled lanes and counts, archived lane collapsed past 10; verify the four-lane fixture renders one card per lane
  - `ChangeBoard.tsx` + `board.css`: four labelled `<section>` lanes (`aria-labelledby` heading "In progress (1)"), empty lane sentence, archived lane collapsed past 10 behind an `aria-expanded` button (`ARCHIVED_COLLAPSE_OVER`), lanes in a grid of 4, 2, or 1 columns; in the crew view the same region shows one count per lane so the FR-80 regions stay. Tests: Mixed changes (one card per lane), Archived wins, lane headings with counts and board order, empty lane, empty state, counts after reconciliation, collapse at 11 and no collapse at 10.
- [x] 3.3 Wire card selection to the shared selection model and switch to the crew view; verify keyboard Enter on a card opens its crew view
  - A card calls `source.select(id)`, `requestCrewFocus()`, and sets the view to `crew` (`state/view.ts`); `App` focuses `#pipeline-title` once. `ChangeBoard.test.tsx` › "Keyboard selection" (Tab to the card, Enter: selection pinned to `add-auth`, view `crew`, focus requested), Space and click, and "Keyboard-only traversal" (cards in lane order); `App.view.test.tsx` › focus lands on the pipeline heading, taken once.
- [x] 3.4 Add the board/crew view toggle to the header; verify toggle works by keyboard
  - `ViewToggle.tsx` after `ThemeToggle` in `Header.tsx` ("View: Crew" / "View: All changes", icon and word, `data-testid="view-toggle"`). `ViewToggle.test.tsx` (Tab, Enter, Space) and `App.view.test.tsx` (crew view has all seven regions in reading order; the board view has inbox, switcher, board only; toggling back restores them; focus stays on the toggle). One tab stop is added after the theme toggle: `keyboard.test.tsx` and the shell e2e spec's keyboard test were updated (one step; the e2e spec is not run in stage 1).
- [x] 3.5 Announce lane moves via `aria-live` and disable card transitions under reduced motion; verify a test with emulated reduced motion finds no animation and one announcement
  - `useLaneMoves` in `ChangeBoard.tsx` announces "add-auth moved to Complete" in a `role="status"` region (not on first render, not for a new change; one line for the move); the moved card gets `data-moved` and a 600 ms fade in `board.css`. `ChangeBoard.test.tsx` › "Change completes with reduced motion": with `emulateReducedMotion('reduce')` every card's computed `animation-duration` and `transition-duration` is `0s` and the region holds one announcement; the control case with motion allowed computes `600ms`. `components/board.css` was added to the `STYLES` list of `src/test/dom.ts`.

## 4. Accessibility and strings

- [x] 4.1 Move lane names and labels to `web/src/i18n/en.json`; verify no literal strings remain
  - 18 keys added to `web/src/i18n/en.json` and `id.json` (`board.lane.*`, `board.card.*`, `board.archived.*`, `board.announce`, `view.*`), after `board.hint`; `pnpm --dir web lint`: "lint ok: 13 stylesheets, 66 source files" (no literal in JSX, key parity, slot match, tokens only); an Indonesian test checks lane names, card words, and the announcement. Indonesian wording ("Tanpa tugas", "Sedang berjalan", "Tampilan", "Kru") awaits native-speaker review with the other id strings.
- [x] 4.2 Run axe on the board in light and dark themes; verify no serious or critical issues
  - Stage 4, final run (2026-12-02, 18:50 to 18:52, load 2.46 to 3.25): `scanView` (`@axe-core/playwright` with the default rule set; any serious or critical violation fails the test) ran 79 scans of 13 views in 7 projects. 40 were light (1280-light, 400-light, 1280-light-id, 1280-light-reduced-motion) and 39 dark (1280-dark, 400-dark, 400-dark-id). There were 0 violations of any impact.
  - Views: the board in every scenario (four lanes, mixed changes, archived wins, after reconciliation, card content, markup in a title, a focused card, keyboard traversal, a completed change under reduced motion), the archived lane collapsed (11 changes) and open, the crew view with the lane counts, and the crew view opened from a card.
  - `incomplete` holds only `color-contrast`, in 21 scans: axe says "Element's background color could not be determined because it is overlapped by another element" (and "content is too short" for the one-digit lane counts), at 400 px and for the crew sections at 1280 px. None is a violation. Log: `<scratchpad>/wf4b-add-change-board/add-change-board-e2e/axe.jsonl`.

## 5. Tests

- [x] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test`, `pnpm --dir web build`, and the golden parity test in both languages; verify counts and pass/fail are recorded in the Review group
  - Stage 3 (2026-12-02, `GOTOOLCHAIN=go1.27.4`, tree 5e67f20 plus the stage 4 e2e files): `go vet ./...` exit 0 (load 1.53); `gofmt -l .` printed nothing; `make build` exit 0 (JS 157.0 KB, 50.4 KB gzip; `dist/specwave` 9,595,970 bytes; `pnpm --dir web build` runs inside it); `make lint` "lint ok: 13 stylesheets, 66 source files, index.html" (load 4.31); `make smoke` exit 0 on a free port ("GET / serves the built UI with a CSP").
  - `go test -race -count=1 ./...`, with the heavy timing tests left out by name as the stage 3 instructions ask (`-skip 'NFR01|^TestFsync|^TestRecover100k|^TestStage3ForwarderLatency$|^TestHookRealTimeouts$|^TestNormalizeLatency$|^TestHostileInputLinear$|^TestHostileEventLinear$|^TestPowerShellLauncherTiming$'`): 26 packages ok and 1 without test files. 1084 top-level tests passed and 1 was skipped (`TestCrashHelperProcess`, a helper process); 3097 subtests passed. Wall time 1:15 (load 3.85 to 5.37).
  - Golden parity: in Go, `TestGoldenSessions` (40/40), `TestGeneratedSessionsUpToDate`, and `TestGoldenLogsAreCanonical` pass; in TypeScript, `src/state/parity.test.ts` passes 162 tests. `pnpm --dir web test`: 53 files passed (1 skipped), 1202 tests passed, 1 skipped (load 4.45 to 7.54).
  - Counts and results are also in the Review group (stage 3 and 4 QA record).
- [x] 5.2 Stage 4: write and run `web/e2e/specs/add-change-board.spec.ts` against `specwave demo` (or a recorded four-lane session via `specwave replay`) on 127.0.0.1 with a scratch store dir, one `test()` per browser-visible scenario titled `change-board › <scenario>` with WHEN/THEN as `test.step()`, full-page screenshot per step, video and trace retain-on-failure, axe per view, light and dark theme, a reduced-motion run, 1280 and 400 (new layout), every non-loopback request blocked and logged so any logged request fails; HTML report in `<scratchpad>/add-change-board-e2e/report/` with `open: never`; list unreachable scenarios as `not in e2e` with their component tests; verify the report path and results table are given to the user
  - Files: `web/e2e/specs/add-change-board.spec.ts`, `web/e2e/playwright.add-change-board.config.ts`, and `web/e2e/add-change-board.setup.ts`. There is one `test()` per delta scenario (9), with WHEN and THEN as steps and a full-page screenshot for each step. Video and trace are kept on failure, `scanView` runs for each view, and every non-loopback request is blocked and logged.
  - Data:
    - A recorded four-lane session, served by `serve` over a scratch store.
    - For Counts after reconciliation, a live `serve` whose OpenSpec poller runs a fake `openspec` on `PATH`. The fake replays the recorded 2.2.0 output on a 1 s cycle.
    - For the reduced-motion move, `specwave replay`.
    - For `Change.title`, the test rewrites `GET /v1/state` in the page, because no event sets a title today.
    - Every server runs on a free port from a scratch project, never 4777.
  - Projects: 1280 and 400, each in light and dark; 1280-light-id and 400-dark-id (strings from `id.json`); and 1280-light-reduced-motion (the `@motion` test, with the preference set from the first paint). Command, from `web/`: `SW_E2E_SKIP_BUILD=1 SW_E2E_OUT=<scratchpad>/wf4b-add-change-board/add-change-board-e2e pnpm exec playwright test -c e2e/playwright.add-change-board.config.ts`.
  - First run (2026-12-02, 18:50 to 18:52, load 2.46 to 3.25): 52 passed, 3 failed, 0 blocked requests.
    - All 3 failures are Mixed changes at 1280 (1280-light, 1280-dark, 1280-light-id), on one check: "space under the inbox (90 px) is the shell row gap (16 px)", 78 px in Indonesian. This is finding F1 under Review.
    - The gap check is soft, so the rest of the scenario still runs: its lane checks, layout checks, and axe scan pass in every project.
    - Report: `<scratchpad>/wf4b-add-change-board/add-change-board-e2e/report/index.html` (`open: never`).

    | Scenario | 1280-light | 1280-dark | 400-light | 400-dark | 1280-light-id | 400-dark-id | 1280-light-reduced-motion |
    |---|---|---|---|---|---|---|---|
    | Mixed changes | fail (F1) | fail (F1) | pass | pass | fail (F1) | pass | — |
    | Archived wins | pass | pass | pass | pass | pass | pass | — |
    | Counts after reconciliation | pass | pass | pass | pass | pass | pass | — |
    | Card content | pass | pass | pass | pass | pass | pass | — |
    | Title rendered as text | pass | pass | pass | pass | pass | pass | — |
    | Keyboard selection | pass | pass | pass | pass | pass | pass | — |
    | Axe scan | pass | pass | pass | pass | pass | pass | — |
    | Keyboard-only traversal | pass | pass | pass | pass | pass | pass | — |
    | Change completes with reduced motion | pass | pass | pass | pass | pass | pass | pass |

  - Not in e2e: none. All nine scenarios run in the browser.
  - Rerun after the F1 fix (loop round 1, 2026-12-02, load 2.43 to 3.28): 55 passed, 0 failed, 0 blocked requests. Mixed changes now passes in 1280-light, 1280-dark, and 1280-light-id.
- [x] 5.3 E2E regression: grep `web/e2e/specs/` for `ChangeBoard`, `ChangeSwitcher`, the header toggle `data-testid`, and `StagePipeline` (crew view entry), run only matching titles with `--grep`; verify matches are listed here or recorded as `e2e regression: none open the view`
  - Grep for `ChangeBoard`, `ChangeSwitcher`, `StagePipeline`, `view-toggle`, and the board region found four specs:
    - `add-web-ui-shell.spec.ts`: `view-toggle` in its keyboard test, updated in stage 1.
    - `add-message-stream.spec.ts`: `ChangeSwitcher`, in a comment.
    - `add-stage-pipeline-ui.spec.ts`: the change name `add-change-board`, in its fixture.
    - `add-ui-i18n.spec.ts`: `board`, in its region list.
  - Every dashboard view now has the view toggle (one more tab stop after the theme toggle), and the board region shows lane counts. So every config that renders the dashboard was run in full rather than by `--grep` titles. Runs used `SW_E2E_SKIP_BUILD=1`, the branch's `dist/specwave`, and a separate `SW_E2E_OUT` per config under the scratchpad (2026-12-02, about 18:28 to 19:05). No run logged a blocked request.

    | Config | Result | Time | Load at start |
    |---|---|---|---|
    | add-web-ui-shell | 45 passed | 22 s | 2.31 |
    | add-ui-i18n | 24 passed | 50 s | 4.43 |
    | add-stage-pipeline-ui | 73 passed | 108 s | 3.43 |
    | add-message-stream | 54 passed | 192 s | 4.98 |
    | add-crew-canvas | 58 passed | 108 s | 7.02 |
    | add-session-replay | 41 passed, 4 skipped (Golden parity runs in one project only) | 269 s | 6.05 |
    | add-html-export | 30 passed, 6 failed (F2, also failing on the base 4c96576) | 41 s | 3.51 |
    | axe-gate | 2 passed | 2 s | 2.56 |
    | add-approval-inbox-ui | 45 passed | 197 s | 2.59 |
    | add-steer-composer-ui | 58 passed | 218 s | 4.31 |
    | add-ui-live-state | 40 passed | 285 s | 3.37 |
    | add-workflow-runs | 28 passed | 40 s | 2.12 |

  - The add-html-export failures are not caused by this change: a binary built from the base commit alone fails the same 6 tests the same way (F2 under Review).

## 6. Documentation

- [x] 6.1 Update ARCHITECTURE §6 projection `Change` (`Status`) and §12 frontend tree and bullets (`ChangeCard.tsx`, `state/lanes.ts`, two views of one page); verify with `git diff docs/ARCHITECTURE.md`
  - `docs/ARCHITECTURE.md`: §6 `Change` struct gains `Status`; §5 `change.sync` row lists `status`; §6 OpenSpec sync rule and string-limit line (status string, cut to 256); §12 tree (`ChangeBoard.tsx`, `ChangeCard.tsx`, `ViewToggle.tsx`, `state/lanes.ts`, `state/view.ts`) and a "Board and crew views" bullet. No ADR (no decision beyond the design; ADR-065 unused).
- [x] 6.2 Update `.claude/skills/specwave-event-model/SKILL.md` projection fields; verify with `git diff .claude/skills`
  - `.claude/skills/specwave-event-model/SKILL.md`: `change.sync` bullet gains the `status` rule.
- [x] 6.3 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md, openspec/ROADMAP.md and `.claude/skills/specwave-*`; verify its report lists each file as touched or "no drift"
  - Docs-keeper sweep (2026-12-02): touched `docs/ARCHITECTURE.md`, `.claude/skills/specwave-event-model/SKILL.md`, `openspec/ROADMAP.md` (row 21: owner frontend + go-backend, depends on 19, 20, covers the `status` field). No drift: `docs/TRD.md` (§3.1, §7 unchanged: no endpoint, config key, event kind or CLI command added; FR-74/FR-76 text already matches), `README.md` ("Change board" bullet matches TRD §3.1), `CLAUDE.md`, `docs/RESEARCH.md` (no claim checked), `docs/CONFIG.md`, `.claude/skills/specwave-design-system`, `-openspec-contract`, `-invariants`, `-hook-contract`. No new TRD risk (R28 unused). `openspec validate add-change-board --strict` valid.
- [x] 6.4 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing
  - `git diff --stat origin/main -- assets/logo docs/LOGO.md` and the same against the working tree: empty.

## 7. Review

- [x] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` (acceptance against every delta spec scenario) and `specwave-security-reviewer` (SEC-09 text rendering, additive schema with older logs still replaying); verify both return ship and the reviewer ends with `VERDICT: pass`
  - Stage 5 QA verdict (`specwave-qa-engineer`, 2026-12-02, heavy-test slot held): **ship**. Snapshot bc4c192 (tree c5c1547), worktree clean before and after; read-only except this record. The `specwave-security-reviewer` gate (SEC-09 text rendering, additive `status` field with older logs replaying) was run on the same code and returned ship, as reported by the orchestrator at FINALIZE (2026-12-02); its report is not copied here. The only difference between the gate snapshot bc4c192 and the final commit f511bcc is this file (`git diff --stat bc4c192 HEAD`: `tasks.md`, 28 insertions).
  - Heavy, strict (no `-race`, `CI` unset). Needed because the projector is a pipeline stage and `TestHookLoadDuringReconcile_NFR01` runs the poller this change touches: `go test -count=1 -v -run 'TestHookLoad_NFR01$|TestHookLoadDuringReconcile_NFR01$' ./internal/api -args -hook-load=60s` (19:22 to 19:24, load 4.29 to 2.92), `ok internal/api 121.336s`:
    - `TestHookLoad_NFR01`: 12000 requests at 200/s, p99 4.62 ms, max 21.06 ms, dropped 0, appended 14958 = logged 14958, peak RSS 33.1 MB, strict true.
    - `TestHookLoadDuringReconcile_NFR01`: p99 7.42 ms, dropped 0, appended 15066 = logged 15066, 174 `change.sync` in 5 of 5 sessions, peak RSS 34.7 MB, strict true.
    - The other five NFR-01 tests at the default 3 s (19:24 to 19:25, load 3.58): Meter p99 6.83 ms, Approval 2.37 ms, Pause 6.23 ms, Steer 10.58 ms, WithStreams 2.21 ms, each dropped 0; `ok internal/api 17.375s`.
    - Not run, packages untouched: store fsync and recovery timing, forwarder latency, hook real timeouts, adapter normalize latency, redact linear-time, PowerShell launcher timing.
  - TEST SCOPE high, all on bc4c192:
    - `go vet ./...` exit 0; `gofmt -l .` printed nothing.
    - `go test -race -count=1 ./...` with only the untouched heavy timing tests skipped by name (NFR-01 included; 19:25 to 19:26, load 4.12 to 11.84): 26 packages ok, 1 without test files, 1091 top-level tests passed and 1 skipped (`TestCrashHelperProcess`), 3097 subtests passed, 0 failed, stderr empty.
    - Golden parity: Go `TestGoldenSessions`, `TestGeneratedSessionsUpToDate`, `TestGoldenLogsAreCanonical`, `TestProjectorIsPure` pass; TypeScript `src/state/parity.test.ts` 162 passed.
    - `pnpm --dir web test` (load 9.11): 53 files passed (1 skipped), 1202 tests passed, 1 skipped. The change's own files: lanes 23, ChangeBoard 23, App.view 4, ViewToggle 1, keyboard 4, store 82, all passed.
    - `pnpm --dir web lint`: "lint ok: 13 stylesheets, 66 source files, index.html". `make build` exit 0; `make smoke` exit 0 ("dist/specwave is 9595970 bytes", "GET / serves the built UI with a CSP"). `openspec validate add-change-board --strict`: valid.
  - Acceptance: every delta scenario, rerun in the browser on the fresh build (`playwright.add-change-board.config.ts`, 19:28 to 19:30, load 8.10 to 5.03): 55 passed (1.9 m), 0 blocked requests. Each of the 9 scenarios passes in 1280 and 400, light and dark, 1280-light-id, and 400-dark-id; "Change completes with reduced motion" also passes in 1280-light-reduced-motion. The scenario map above holds, with its unit and component tests passing in the run above.
  - Golden diff check: every expected state differs from the base only by `"status"` on each change, except `reconcile-hazards`, which adds the five `status-*` changes and moves `cursor`. No other projection field moved.
  - Diff checks: no secret-shaped literal in the 3158 added lines; no raw-HTML sink in the new components (SEC-09); `internal/archtest` passes; logo files untouched.
  - E2E regression for the configs whose evidence predated the loop-round-1 `shell.css` fix (`align-content: start` can move second-row elements):
    - Run one config at a time with `SW_E2E_SKIP_BUILD=1`, the fresh `dist/specwave`, and a separate `SW_E2E_OUT` per config (19:30 to 19:57). Load ranged from 3.5 to 27.3, driven by a QEMU VM and system daemons outside this work. No run logged a blocked request.
    - Results: axe-gate 2 passed; add-workflow-runs 28 passed (52 s); add-message-stream 54 passed (3.2 m); add-steer-composer-ui 58 passed (3.7 m); add-session-replay 41 passed and 4 skipped (4.5 m); add-ui-live-state 40 passed (4.8 m).
    - add-session-replay "Golden parity" (1280-light, 1.1 m) replayed all 40 goldens through `specwave replay`. Both the browser-side fold and the server's `GET /v1/state` equal `<name>.state.json`, `status` included, so Go and TypeScript parity holds through the real binary.
    - add-crew-canvas: 57 passed, 1 failed. "crew-canvas › Warning threshold" [1280-light] hit "Test timeout of 60000ms exceeded". Its trace shows every assertion passing within 0.6 s, and the page snapshot shows "164,000 of 200,000 tokens (82%), Warning". axe's helper page then took 371 s to close (video finalisation at load 20 to 27). This is a timing failure in a view this change does not touch. Rerun alone once (`--project=1280-light -g "Warning threshold"`): passed in 2.0 s (19:57, load 3.12), "1 passed (3.0s)".
  - Reused, labelled: the loop-round-1 runs above of add-html-export (36), add-web-ui-shell (45), add-stage-pipeline-ui (73), add-ui-i18n (24), and add-approval-inbox-ui (45).
  - Follow-ups (non-blocking, owner `specwave-frontend`):
    - S1: `useLaneMoves` keeps the last move until the next one (`web/src/components/ChangeBoard.tsx:45-62`). The moved card keeps `data-moved="true"` (`ChangeCard.tsx:37`), so its 600 ms fade replays each time the lanes mount again, for example on every crew-to-board toggle. Reduced motion is not affected. Minimum fix: clear `moved` on `animationend` or when the view changes, plus a component test.
    - S2: `runningAgents` (`web/src/state/lanes.ts:56`) counts a paused agent, which has status `running` and `paused: true`, while the canvas shows it as Paused (`crew-model.ts:134`). Pause is behind `interaction.steer`, which is off by default. Minimum fix: add `&& !a.paused`, plus one `lanes.test.ts` case.
    - S3: the board view unmounts the crew view (`web/src/components/App.tsx:40-46`), so the canvas's selected agent and collapsed groups (`CrewCanvas.tsx:165`, `:168`) and an unsent steer-composer draft (`SteerComposer.tsx:108`) are lost after a round trip through the board. No spec requires them to persist, and steering is off by default. Minimum fix: keep the selected agent and the draft in module state keyed by session and agent, plus a test that toggles mid-draft.
    - S4: the OpenSpec unavailable and version notice (`OpenSpecNotice`) renders only inside `StagePipeline` (`StagePipeline.tsx:105`), which the board view unmounts. Without the CLI, every change on the board sits in "No tasks" with no reason shown in that view. The stage-pipeline-view notice scenarios still hold in the crew view, the start view (FR-25, FR-26). Minimum fix: render `OpenSpecNotice` in the board view of `ChangeBoard.tsx` (lines 150-171), plus a component test.
    - S5 (test strength, loop-round-1 F2 fix): `expectFinalState` in `web/e2e/specs/add-html-export.spec.ts:141-145` reads the selected change from the page and builds its expectation from that, so the spec no longer checks which change the export opens on. The `add-stage-pipeline-ui` spec still covers the selection rule. Minimum fix: also assert the selected id against an independently computed default (a Node-loadable port of `mostActiveChange`).
    - Merge order: the F2 fix lives in this commit, but the failure comes from the base `add-stage-pipeline-ui`, so that branch alone still fails add-html-export "Open from file". CI runs every e2e config (`.github/workflows/ci.yml:266`), so merge both together or move the fix down the stack.
- [x] 7.2 Record each loop round: findings, owning role, what was rerun, what was reused; verify one line per round or "no loop"
  - One loop round (2026-12-02, owner `specwave-frontend`): F1 (blank band under the inbox, `align-content: start` on `.sw-shell`) and F2 (add-html-export "Open from file" expectation from the base branch). Rerun: the add-change-board, add-html-export, add-web-ui-shell, add-stage-pipeline-ui, add-ui-i18n, and add-approval-inbox-ui e2e configs, `pnpm --dir web test`, lint, build. Reused: the Go tests and the other e2e configs, rerun in full in the stage 5 gate. Findings S1 to S5 are non-blocking follow-ups for `specwave-frontend`, not loop rounds.
- [x] 7.3 Write `add-change-board-commit.txt` then `PR-<nn>-add-change-board.md` in the session scratchpad per `operations.apply.guidance` and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters
  - FINALIZE (2026-12-02, load 3.4 to 5.9): commit message at `/private/tmp/claude-501/-Users-ihsanarif-Documents-ihsan-specwave/c2be66e1-24f5-4943-ad0e-fc904eef9d2b/scratchpad/add-change-board-commit.txt` (title 62 characters, four bullets, no trailer) and PR body at `.../scratchpad/PR-add-change-board.md` (five sections); the commit was amended with `git commit --amend -F`.
  - On the final tree: `pnpm --dir web lint` ok (13 stylesheets, 66 source files); `pnpm --dir web test` 53 files passed (1 skipped), 1202 tests passed, 1 skipped; `make build` exit 0; `make smoke` ok (9,595,970 bytes, CSP served); `go vet ./...` and `gofmt -l .` clean; `go test -count=1 ./internal/project ./internal/enrich/... ./internal/archtest` ok; `openspec validate add-change-board --strict` valid.
  - Secret-literal grep (the nine token and key prefixes in the finalize rule) over the added lines of `git diff change/add-stage-pipeline-ui...HEAD`: no match.

- Stage 3 and 4 QA record (2026-12-02, `specwave-qa-engineer`, tree 5e67f20 plus the stage 4 e2e files). Stage 3 counts are under 5.1, the stage 4 run under 5.2, and the regression runs under 5.3. Two findings: F1 is a defect in this change, and F2 is in the base branch.
- Scenario map. Every delta scenario has a component or unit test and an e2e test `change-board › <scenario>` in `web/e2e/specs/add-change-board.spec.ts`. The e2e column gives the final run over 6 projects (1280 and 400, light and dark, 1280-light-id, 400-dark-id); the motion test also runs in 1280-light-reduced-motion.

| Scenario | Ids | Component and unit tests | E2E |
|---|---|---|---|
| Mixed changes | FR-74, FR-80 | `ChangeBoard.test.tsx` › "Mixed changes: each lane holds exactly one of the four"; `lanes.test.ts` (each lane) | lanes pass 6/6; fails 3/6 on the shell gap at 1280 (F1) |
| Archived wins | FR-74 | `ChangeBoard.test.tsx` › "Archived wins: …"; `lanes.test.ts` (archived over complete and over no tasks) | 6/6 pass |
| Counts after reconciliation | FR-74, FR-22 | `ChangeBoard.test.tsx` › "Counts after reconciliation: …"; `sync_test.go` `TestChangeSyncStatus_FR74`; `poller_test.go` `TestFirstCycleFromFixtures_FR22` | 6/6 pass (live `serve`, poller, fake `openspec`) |
| Card content | FR-74, FR-85 | `ChangeBoard.test.tsx` › "Card content: …", singular and zero agents, no tasks | 6/6 pass |
| Title rendered as text | SEC-09 | `ChangeBoard.test.tsx` › "Title rendered as text: …" | 6/6 pass (title injected through `GET /v1/state`) |
| Keyboard selection | FR-76, FR-84 | `ChangeBoard.test.tsx` › "Keyboard selection: …", Space and click; `App.view.test.tsx` (focus on the pipeline heading) | 6/6 pass |
| Axe scan | FR-84, NFR-09 | none (browser only) | 6/6 pass; 0 violations in 79 scans |
| Keyboard-only traversal | FR-84, NFR-09 | `ChangeBoard.test.tsx` › "Keyboard-only traversal …"; `keyboard.test.tsx` | 6/6 pass |
| Change completes with reduced motion | NFR-09 | `ChangeBoard.test.tsx` › "Change completes with reduced motion: …" and its control case | 7/7 pass (`specwave replay`) |

- Mutation checks. Each mutant edited one line, ran the tests named, and restored the file; sha256 was checked after each, and `make build` afterwards gave bundle trees identical to before.
  - Unit mutants, 19 of 19 killed. The web runs used `vitest` on `lanes`, `ChangeBoard`, `App.view`, `ViewToggle`, `keyboard`, `store`, and `parity`; the unmutated control runs pass 55 and 244 tests.
    - U1 `laneOf` without the archived check (13 tests fail)
    - U2 an unknown word with no tasks sent to In progress
    - U3 more done than total counted as complete
    - U4 blocked agents counted as running
    - U5 title rendered as HTML
    - U6 a card that does not show the crew view
    - U7 no lane-move announcement
    - U8 the fade made `!important` past reduced motion
    - U9 collapse at ten
    - U10 lane heading without its count
    - U11 a toggle that does not switch
    - U12 the board view keeping pipeline, canvas, and stream
    - U13 no focus on the pipeline heading
    - U14 `status` taken from any JSON type
    - U15 `hydrate` dropping `status`
    - U16 `status` never set
    - Go G1 `status` taken from null and non-strings
    - Go G2 `status` not cut to 256 code points
    - Go G3 the poller not writing `status`
  - E2E mutants, 7 of 7 killed by their target test. Each ran against a scratch binary through `SW_E2E_BIN` in 1280-dark; `dist/specwave` was not touched.
    - U5 title as HTML: Title rendered as text
    - U7 no announcement: reduced motion, Counts after reconciliation
    - U8 fade past reduced motion: reduced motion
    - U6 no crew view: Keyboard selection
    - G3 poller drops `status`: Counts after reconciliation
    - U1 archived not first: Archived wins, Axe scan, Keyboard-only traversal
    - U10 heading without count: six tests
    - Mixed changes also failed in each of these runs, on F1 alone.
- Tests added in stage 4: the e2e spec, config, and setup. Two checks there go beyond the scenarios' wording:
  - The space under the inbox must be no more than the shell row gap; this check found F1.
  - The view must be in neither the URL nor storage (design.md, two views of one page).
  - Unit tests were not changed; no mutant survived.
- F1 (defect, FR-80 layout, owner `specwave-frontend`; fixed in loop round 1):
  - Symptom: in the board view, when the page is shorter than the window, the Approval inbox row stretches. A blank band shows under the inbox: 90 px at 1280×800 (78 px in Indonesian) and 230 px at 1920×1080, where the shell row gap is 16 px.
  - Cause: `.sw-shell` in `web/src/components/shell.css` is a `flex: 1` grid with the default `align-content`, so the spare height goes into its auto rows. The crew view is normally taller than the window, which is why it does not show the band.
  - Probed fix, one line: `align-content: start;` on `.sw-shell`. With it, the change spec passed 36/36 (1280-light, 1280-dark, 400-light, 1920-light) and add-web-ui-shell passed 45/45.
  - The probe edit was reverted (sha256 checked) and is not in this commit.
  - Fix (loop round 1): `align-content: start;` with a comment on `.sw-shell` in `web/src/components/shell.css`.
- F2 (in the base `change/add-stage-pipeline-ui` 4c96576, not caused by this change; fixed here in loop round 1 so CI passes on this stack):
  - Symptom: add-html-export "Open from file" fails in all 6 projects with "Expected: 3 Received: 5" on `getByTestId('message')`.
  - Since add-stage-pipeline-ui, `MessageStream` shows the Unassigned messages beside the selected change. `add-html-export.spec.ts` line 141 still expects `listMessages(state, defaultChange(state))`, without them.
  - A binary built from 4c96576 alone (`git archive` into the scratchpad) fails the same 6 tests with the same numbers.
  - Fix (loop round 1): `expectFinalState` in `web/e2e/specs/add-html-export.spec.ts` reads the selected change from the page (`change-option` with `aria-selected="true"`, `data-change`) and expects `listMessages(state, selected, undefined, true)`, the selected change plus the Unassigned messages (2026-12-02 rule). With no change known it keeps `defaultChange`. It cannot import `selection.ts`, which pulls in the live store and `i18n/*.json` that a Node spec cannot load.
- Loop round 1 (2026-12-02, owner `specwave-frontend`; F1 and F2): rebuilt `dist/specwave` (`make build`, exit 0), then reran, all with `SW_E2E_SKIP_BUILD=1` and 0 blocked requests:

  | Config | Result | Load at start |
  |---|---|---|
  | add-change-board | 55 passed (was 52 passed, 3 failed); Mixed changes passes in 1280-light, 1280-dark, 1280-light-id | 2.43 |
  | add-html-export | 36 passed (was 30 passed, 6 failed); Open from file passes in all 6 projects | 3.07 |
  | add-web-ui-shell | 45 passed | 3.79 |
  | add-stage-pipeline-ui | 73 passed | 3.79 |
  | add-ui-i18n | 24 passed | 3.79 |
  | add-approval-inbox-ui | 45 passed | 3.79 |

  `pnpm --dir web test`: 53 files passed (1 skipped), 1202 tests passed, 1 skipped. `pnpm --dir web lint` ok and `pnpm --dir web build` exit 0. No Go or projection change, so no parity impact. Reused from the earlier runs: the Go tests and the other e2e configs (the CSS change is the shell grid alignment only).

## Workflow follow-up

- `specwave-docs-keeper` archive sweep against the final state; tick a Review line if it amends anything.
- `openspec validate add-change-board --strict`, then archive; check the main spec Purpose has no TBD and mark ROADMAP row 21 archived with the date.
- Cleanup: stop servers this change started by PID, remove scratch store dirs and e2e output, keep the PR body and commit message; add one ticked Review line naming what was removed.
- [x] Archive docs sweep (2026-12-03, orchestrator workflow): design-system skill Shell (`ViewToggle`, `ChangeBoard`, `ChangeCard`, `state/lanes.ts`, `state/view.ts`); ARCHITECTURE §12 `Header.tsx` line (view toggle); CLAUDE.md Current state.
- [x] Archive cleanup (2026-12-03): worktrees removed after checking each was clean and its head equalled the merged PR head (squash merges, so merge-base --is-ancestor does not hold): add-change-board, add-demo-session, add-hook-forwarder-finish, add-html-export, add-npm-launcher, add-specwave-skill, add-stage-pipeline-ui, add-steer-composer-ui, add-ui-i18n-finish, add-ui-live-state-finish, add-worktree-labels, plus fix and CI worktrees of the batch; local branches deleted, remote branches kept; no specwave server running, port 4777 free; e2e reports in the session scratchpad kept (handed to the user).
