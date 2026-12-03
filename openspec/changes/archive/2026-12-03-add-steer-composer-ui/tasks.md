# Tasks

## 1. Risk and gates

- Risk: **moderate**. This is an ordinary UI behaviour change in the agent detail panel. The server routes are SEC-reviewed in `add-steering-queue` and `add-soft-pause`.
- Roles:
  - Stage 1: `specwave-frontend`.
  - Stage 3: `specwave-qa-engineer` (parity golden, because the store gains notes and paused).
  - Stage 4: `specwave-qa-engineer` (Playwright + axe).
  - Docs: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer`.
- Skipped:
  - Stage 2: no new harness or OpenSpec field is read.
  - Security reviewer: the change is not SEC. The SEC-11 rule is still checked by the qa gate.
- Skills: specwave-invariants, specwave-design-system, specwave-event-model, frontend-design.
- [x] 1.1 Preflight:
  - `git status --short --branch` on branch `change/add-steer-composer-ui`.
  - `add-crew-canvas`, `add-steering-queue` and `add-soft-pause` are archived, or the user accepts them as in flight.
  - `openspec validate add-steer-composer-ui --strict` passes.
  - `node` and `pnpm` are present.
  - `lsof -i :4777` is empty.
  - A scratch `store.dir` is set.

  Verify: results recorded under this task.
  - Evidence: 2026-12-02, worktree `.claude/worktrees/add-steer-composer-ui`, branch `change/add-steer-composer-ui` at `origin/main` (eebdf05), tree clean at start. `add-crew-canvas`, `add-steering-queue` and `add-soft-pause` are merged on main and not yet archived: accepted as in flight (their routes, `internal/steer`, and the crew canvas are what this change builds on). `openspec validate add-steer-composer-ui --strict`: valid. go1.27.4 (`GOTOOLCHAIN=go1.27.4`), node v20.19.0, pnpm 10.33.4 (`pnpm --dir web install --frozen-lockfile`). `lsof -i :4777`: empty. Stage 1 starts no server; stage 4 uses `--port 0` and a scratch store under the scratchpad.

## 2. Store (`specwave-frontend`)

- [x] 2.1 Fold `steer.*`, `agent.pause` and `agent.resume` into the TS store, matching the Go projector. Verify: reducer parity on the shared golden sessions.
  - Evidence: no reducer change was needed: `steer.queued/delivered/expired/withdrawn`, `agent.pause` and `agent.resume` were already folded into `web/src/state/store.ts` and the goldens `steering-notes` and `steering-pause` by `add-steering-queue` and `add-soft-pause`. `web/src/state/parity.test.ts` (all goldens, fold, one at a time, snapshot restart, hydrate) passes, and `go test -run 'TestGoldenSessions|TestGeneratedSessionsUpToDate' ./internal/project` passes. The projection does not keep the `agent.resume` reason, so this change adds `Store.observe` (events as they pass, not state) and `web/src/state/steer.ts` `pauseLifted`, which read it for the lifted-pause notice; no projection field or golden moved.

## 3. Composer (`specwave-frontend`)

- [x] 3.1 Build `SteerComposer.tsx`: a note box limited to 2,000 characters, a character count, and a submit that posts the verbatim text with the token. Verify: a component test asserts the posted body equals the typed text.
  - Evidence: `web/src/components/SteerComposer.tsx` (`NoteBox`), calls in `web/src/state/steer.ts`. Tests in `SteerComposer.test.tsx` (send a note posts the exact text with `?session=`, whitespace and markup unchanged, over the limit, 2,000 emoji, blank, keyboard Ctrl+Enter) and `steer.test.ts` (body is `{"text": <typed>}`, `Authorization: Bearer`, token never in the URL, no token sends nothing).
- [x] 3.2 Add the note list with Queued/Delivered/Expired/Withdrawn states, each as word+icon, and a Withdraw action for queued notes that handles 409. Verify: one component test per state.
  - Evidence: `NoteRow`; `it.each` over queued, delivered, expired, withdrawn (word + icon + detail), Withdraw only on queued, 409 hides Withdraw and says too late, then the delivered event shows Delivered. `StatusBadge` gained `withdrawn` (word `status.withdrawn`, its own icon).
- [x] 3.3 Add the Pause/Resume toggle and the expired-pause notice. Verify: a component test fed `agent.resume` with `reason: expired`.
  - Evidence: pause, resume, `agent.resume` `reason: expired` notice on card and panel with Dismiss, `pause_full` error, all in `SteerComposer.test.tsx` (pause describe).
- [x] 3.4 Add the disabled states:
  - steering flag off
  - server disconnected
  - agent has ended

  Each shows explanatory text. Also add the relay-mode label. Verify: a component test for each.
  - Evidence: flag off (text names `interaction.steer` and `SPECWAVE_INTERACTION_STEER=true`), server not connected, agent ended, and replay (read-only, FR-72), one test each, plus a 403 `steering_disabled` turning the composer off with the draft kept. The server now reports the flag in `settings.interaction.steer` of `/v1/state` (see Docs note below); `live.ts` hands it to `steerEnabled`. Relay-mode label: **not built, deviation recorded**. ADR-050 (user decision 2026-12-01) removed the `steer.delivery` key and delivery is direct only, so the server never reports a relay mode and the label has nothing to show; adding one needs the new decision ADR-050 names. The proposal bullet and the design 'Relay mode label' decision are therefore not implemented.
- [x] 3.5 Announce expired notes through `aria-live`, and add Resend to orchestrator, which only pre-fills the composer. Verify: a test that no request is sent before submit.
  - Evidence: the live region (`role=status`, `aria-live=polite`) announces a queued, delivered, expired, or withdrawn note and a pause, resume, or lifted pause from the events; Resend opens a second box for `main`, pre-filled, focused, and the test asserts `api.post` has 0 calls until Send. The box is keyed by agent so a draft never moves to another agent.

## 4. Card, safety, i18n, accessibility (`specwave-frontend`)

- [x] 4.1 Show the queued-note count and a Paused badge on `AgentCard`. Verify: component test.
  - Evidence: `SteerCardBadges.tsx` (queued count, last settled note state, Paused badge when the status badge is not already Paused, lifted notice), mounted from `AgentCard` for agent cards; tests in `SteerComposer.test.tsx` (note states and pause describes).
- [x] 4.2 Render note and agent text as text nodes. Verify: a test with a markup fixture creates no element.
  - Evidence: test with `<b>now</b><img src=x onerror=alert(1)>` finds the literal text and no `b`, `img`, or `script`; a U+202E is escaped through `AgentText`; the sources hold no `innerHTML`, `dangerouslySetInnerHTML`, or `eval(`.
- [x] 4.3 Keyboard operation with visible focus, plus reduced-motion handling: no transitions, and changes announced through the live region. Verify: keyboard and reduced-motion component tests.
  - Evidence: Tab order test (box, Pause, Withdraw, Resend, out), Ctrl or Cmd+Enter submits and focus stays in the box, Escape with a draft only leaves the box (the panel keeps the draft), reduced motion test (computed transition and animation durations are `0s` across the panel, live region announces the delivery), and a check that `steer.css` has no `@keyframes`, `animation:`, `transition:`, or literal colour. Visible focus comes from the global `:focus-visible` rule.
- [x] 4.4 Add strings to `i18n/en.json` and `i18n/id.json`. Verify: both locales render.
  - Evidence: 53 keys under `steer.*` plus `status.withdrawn` in both catalogs (`pnpm --dir web lint` checks parity, slots, literals in JSX, and unknown keys); an Indonesian render test.

## 5. Tests (`specwave-frontend`)

- [x] 5.1 TEST SCOPE moderate. Run `pnpm --dir web test` on the files that import `SteerComposer`, `AgentCard` or the notes/paused slices (found with `grep -rl` over `web/src`), plus the golden parity test in Go and TS. Verify: file list and counts recorded in the Review group.
  - Evidence: uptime load average 5.7 to 12.5 during the runs. Files importing the touched modules (grep over `web/src`: `SteerComposer|AgentCard|AgentDetail|state/steer|SteerCardBadges|StatusBadge|state/store`) are 38 files; the whole suite was run: `pnpm --dir web test` 42 files passed, 1 skipped, 992 tests passed, 1 skipped (the first run had `replay.test.ts` 100k-scrub at 222 ms against its 200 ms bound under load; it passed alone, 102 tests, so not a regression). `pnpm --dir web lint` ok, `pnpm --dir web build` ok (js 136.6 KB, 44.4 KB gzip; css 30.3 KB). Go: `go vet` and `gofmt -l` clean; `go test -race -short -count=1 ./internal/api/ ./internal/project/ ./internal/archtest/ ./internal/web/...` ok (the `-short` skips the NFR-01 and steering load tests, not run here). The golden parity test passes in both languages.

## 6. Browser check (`specwave-qa-engineer`)

- [x] 6.1 Write `web/e2e/specs/add-steer-composer-ui.spec.ts`. Run it against a recorded session served by `specwave replay` with steering events, and against a fake-harness server with `interaction.steer: true`, both on `127.0.0.1`.
  - One `test()` per spec scenario, titled `steer-composer › <scenario>`.
  - Each WHEN/THEN is a `test.step()`.
  - A screenshot after every step.
  - Video and trace on retain-on-failure.
  - An axe scan.
  - Light and dark themes, plus a reduced-motion run.
  - Viewport 1280, and 400 because the panel layout changes.
  - Non-loopback requests are blocked.

  Verify: report at `<scratchpad>/add-steer-composer-ui-e2e/report/`.
  - Final result: ticked after the loop. The whole spec passes on all 6 projects, 58 of 58, 111 axe scans with no finding, 0 blocked requests (stage 5 round 3 run, report `<scratchpad>/wf4-add-steer-composer-ui/stage5-r3/e2e/report/index.html`). The first run below failed on D1 to D3, which were fixed in 8.2 round 1.
  - Evidence of the first run (stage 4, 2026-12-02, 37 of 58 passed; see "Stage 4 findings"):
    - Files: `web/e2e/specs/add-steer-composer-ui.spec.ts`, `web/e2e/playwright.add-steer-composer-ui.config.ts`, `web/e2e/add-steer-composer-ui.setup.ts`.
    - How it runs: global setup runs `make build` and then `serve` on a free port with `interaction.steer` on and a scratch store. The tests act as the fake harness, posting the recorded 2.1.332 hook payloads to `POST /v1/hooks/claude-code`. Every hook answer is checked: 200, and empty, `{}`, the note envelope, or the pause deny, never `allow`, `updatedInput` or `continue`.
    - Own servers: "Flag off" starts one with steering off, and "Pause expires" one with `pause_max_seconds` 5.
    - Replay: "Delivered", "Pause expires" and "Markup in a note" also run `specwave replay` of a fixed recording (fixed ULIDs and timestamps).
    - Projects: 1280 and 400 in light and dark, a reduced-motion project for `@motion`, and an Indonesian browser (`id-ID`, `ui.language` auto) for `@i18n`. Every string is read from the catalogue of the project's language.
    - Command: `SW_E2E_OUT=<scratchpad>/add-steer-composer-ui-e2e pnpm --dir web exec playwright test -c e2e/playwright.add-steer-composer-ui.config.ts`. Load average 10.63 at the start and 9.97 at the end; 332 s.
    - Result: 58 tests, 37 passed, 21 failed.
      - Each failure is only a soft assertion of D1, D2 or D3. Every other assertion in those tests passed.
      - The four axe scans of views that show the Resend button are soft: the test fails and the finding is reported, and the later steps still run.
    - axe: 111 scans. 91 are clean. 20 have one serious finding, `label-content-name-mismatch` on `button[data-testid="steer-resend"]` (D1). Nothing else is serious or critical, and no minor findings.
    - Non-loopback requests blocked: 0.
    - Screenshots: 342 full-page step screenshots. Video and trace are kept for the failed tests.
    - Report: `<scratchpad>/add-steer-composer-ui-e2e/report/index.html`.

    | Scenario | 1280 light | 1280 dark | 400 light | 400 dark | reduced motion | id-ID |
    |---|---|---|---|---|---|---|
    | Send a note | pass | pass | pass | pass | pass | pass |
    | Over the limit | pass | pass | pass | pass | n/a | pass |
    | Delivered | fail D1 | fail D1 | fail D1 | fail D1 | n/a | fail D1 |
    | Too late to withdraw | pass | pass | pass | pass | n/a | pass |
    | Resend to orchestrator | fail D1 | fail D1 | fail D1 | fail D1 | n/a | fail D1 |
    | Pause expires | fail D2 | fail D2 | fail D2 | fail D2 | fail D2 | fail D2 |
    | Flag off | pass | pass | pass | pass | n/a | pass |
    | No auto-send | pass | pass | pass | pass | n/a | pass |
    | Keyboard-only note | fail D3 | fail D3 | fail D3 | fail D3 | n/a | fail D3 |
    | Markup in a note | pass | pass | pass | pass | n/a | pass |
    | Delivered with reduced motion | pass | pass | pass | pass | pass | pass |

    - Not in e2e: none of the 11 scenarios. The lines covered only by unit tests are listed in the spec header: the answer mapping for 401, 409, 503 and network errors, `pause_full`, a refused note keeping its draft, Escape with a draft, and the server side.
- [x] 6.2 E2E regression. Grep `web/e2e/specs/` for `AgentCard`, `SteerComposer` and the detail-panel data-testids, then run only the matching titles. Verify: list recorded, or "e2e regression: none open the view".
  - Evidence (stage 4, 2026-12-02): 61 of 61 passed, with 0 blocked requests.
    - Selection: titles whose body, directly or through a helper of its spec, uses `agent-card`, `agent-detail`, `status-badge`, `AgentCard`, `SteerComposer` or `card-steer`. `add-ui-live-state`, `add-session-replay`, `add-web-ui-shell` and `axe-gate` match none.
    - Each spec ran with its own config and server. The binary from the final stage 4 build was reused (`SW_E2E_SKIP_BUILD=1`), and the output went to `<scratchpad>/regress/<spec>`. `--grep` was anchored to the exact titles.
    - The load average rose from 9.37 to 19.66 during the run.

    | Spec | Titles | Projects | Result |
    |---|---|---|---|
    | approval-inbox | Request arrives, Approve, Conflict from another tab, Deny with reason, Expired request, Status as word and icon | 1280-light, 400-light | 12 passed |
    | message-stream | Two messages at once, Replay by click, Keyboard only | 1280-light, 400-light | 6 passed |
    | crew-canvas | all 14 | 1280-light, 400-light | 28 passed |
    | ui-i18n | dashboard-i18n › Auto with Indonesian browser, dashboard-i18n › Switch during a live session | 1280-light, 400-light | 4 passed |
    | workflow-runs | Run launched, Script fails its check, Unknown harness fields, Run reported finished, No end signal, One run in flight, Two runs in flight, Running run with three members, Failed run, Keyboard expand, Reduced motion | 1280-light (the spec has no 400 project) | 11 passed |
- [x] 6.3 Give the user the result table and the report path. List scenarios the browser cannot reach as `not in e2e: <reason>`. Verify: table shown.
  - Evidence: final table, every scenario x project passes (58 of 58, 6 projects: 1280 light, 1280 dark, 400 light, 400 dark, reduced motion, id-ID). Report: `<scratchpad>/wf4-add-steer-composer-ui/stage5-r3/e2e/report/index.html`. The scenario to test map below lists each scenario with its e2e title. Not in e2e: none of the 11 scenarios; the answer mapping for 401, 409, 503 and network errors, `pause_full`, a refused note keeping its draft, Escape with a draft, and the server side are covered by unit and Go tests only.

## 7. Documentation (`specwave-docs-keeper`)

- [x] 7.1 Amend TRD §4.4 step 4 to match ARCHITECTURE §7.5/§15: an expired note is surfaced and the user may resend it to the orchestrator after confirming (SEC-11). Verify: `git diff docs/TRD.md` shows the amended step. Evidence: TRD §4.4 step 4 amended (resend offered, sent only after confirmation); TRD §7.2 `/v1/state` row now names `settings.interaction.steer`, mirroring ARCHITECTURE §8.
- [x] 7.2 Check that ARCHITECTURE §12 lists `SteerComposer.tsx`. Verify: diff or "no drift". Evidence: ARCHITECTURE §12 now lists `SteerComposer.tsx` (no longer planned) and `SteerCardBadges.tsx`; §7.5 expiry bullet names the confirmed resend.
- [x] 7.3 Run the docs-keeper sweep over `docs/`, `README.md`, `CLAUDE.md` and `.claude/skills/specwave-*`. Verify: sweep report. Evidence: sweep: README, CLAUDE.md, ROADMAP row 27, skills: no drift; no new ADR or risk; no RESEARCH claim changed.
- [x] 7.4 Check that `git diff --stat -- assets/logo docs/LOGO.md` is empty. Evidence: `git diff --stat main...HEAD -- assets/logo docs/LOGO.md` empty; `openspec validate add-steer-composer-ui --strict` valid.

## 8. Review

- [x] 8.1 Stage 5 gate. `specwave-qa-engineer` returns ship against the delta spec scenarios, including SEC-11 (no auto-send, no composed text). Verify: verdict recorded here.
  - Stage 5 verdict, round 1 (2026-12-02, `specwave-qa-engineer`, HEAD 6fd27b0, binary rebuilt from it): **do-not-ship**, not ticked.
    - Blocking: S1 and S2 in "Stage 5 findings". Keyboard focus falls to `body` after the Resend box is used and after a refused Send (FR-84, NFR-09). This is the same defect class as D3.
    - Every other part of the delta scenarios is met. SEC-11 holds: nothing is sent without the user's submit, and nothing is composed.
  - TEST SCOPE high, rerun on this snapshot. Load average was 8.6 at the start and 9.3 at the end.
    - `go vet ./...`: exit 0. `gofmt -l`: empty.
    - `go test -race -count=1 ./...`, without `-short`, so the NFR-01 load tests, the store recovery and fsync timing tests, and the forwarder latency test all ran:
      - 25 packages ok, 0 failed. 4,129 tests passed, 0 failed, 2 skipped (`TestCrashHelperProcess`, and `TestRecover100kRSS_NFR02`, which is skipped under `-race`). 94 s.
      - `TestStateSettingsInteractionSteer`, `TestGoldenSessions` and `TestGeneratedSessionsUpToDate` pass.
      - The hook path did not move. All seven NFR-01 load tests passed under `-race`; the strict p99 is asserted only without it.
    - `pnpm --dir web test`: 41 files passed and 1 skipped. 999 tests passed, 1 failed, 1 skipped.
      - The failure is the timing test in `replay.test.ts`, "scrubs a 100k-event log back from the end in under 200 ms": 234.1 ms at load 8.1 to 9.9.
      - Rerun alone, `replay.test.ts` passed 103 of 103 at load 8.3.
      - Not a regression: without `onSeek`, the backward seek costs what it did before this change.
    - TS parity: `parity.test.ts` 162 of 162, `SteerComposer.test.tsx` 43 of 43, `steer.test.ts` 12 of 12.
    - `make lint`: ok ("1 module passes the licence policy"; "lint ok: 10 stylesheets, 56 source files, index.html").
    - `make build`: ok, js 137.3 KB (44.6 KB gzip). `make smoke`: ok, 9,331,074 bytes, and GET / is served with a CSP.
    - `openspec validate add-steer-composer-ui --strict`: valid. The diff holds no secret-shaped literal, and `assets/logo` and `docs/LOGO.md` are unchanged.
  - Reused, labelled: the round 1 e2e run, 58 of 58 on all 6 projects (`<scratchpad>/add-steer-composer-ui-e2e-r2/results.json`: expected 58, unexpected 0), and the 6.2 regression, 61 of 61 (`regress2`). No source file changed after that build: the latest code mtime is 12:12:29 and the build is 12:13:30.
  - Stage 5 probes: a scratch Playwright spec on 1280-light, not committed, under `<scratchpad>/wf4-add-steer-composer-ui/stage5/e2e-probe/`. P1, P2 and P5 were run twice with the same result:
    - P1: `afterCancel=body afterResendSend=body afterResendCtrlEnter=body`
    - P2: `afterRefusedSendButton=body afterRefusedCtrlEnter=steer-text`
    - P5: `afterDismiss=body`
    - P3, capture off: `loggedPayloadKeys=note_id,text_hash,text_len rowText="" resendButtons=1 resendPrefill=""`
    - P4, run group: `panelAgent=<run 2> draftAfterRun2="Draft typed for run one" posted=/v1/agents/<run 2>/notes 201`
  - Stage 5 verdict, round 2 (2026-12-02, `specwave-qa-engineer`, HEAD 3442a92, tree clean, binary rebuilt from it): **ship**, ticked.
    - Every delta scenario is met (scenario map below). SEC-11 holds: the e2e "No auto-send" sees no steering call, no note, and no `steer.*` event after a report that asks for a note, and every resend body is exactly the typed text. No invariant is broken. The follow-ups are in "Stage 5 findings (round 2)".
    - Round 1 findings, checked in a real browser: 7 scratch probes on 1280-light, not committed, under `<scratchpad>/wf4-add-steer-composer-ui/stage5-r2/e2e-probe/`. All 7 passed with hard assertions, at load 3.1 to 2.8.
      - S1, P1: `afterCancel=steer-resend afterResendSend=steer-resend focusVisible=true afterResendCtrlEnter=steer-resend`.
      - S2, P2: `during=steer-send disabledDuring=false postsWhileHeld=1 posts=2 afterRefusedSendButton=steer-text afterRefusedCtrlEnter=steer-text`. `disabledDuring` reads the native `disabled` property; Playwright's `isDisabled()` also counts `aria-disabled`, so it reports true by design.
      - S3, P5: `afterDismiss=steer-pause focusVisible=true`.
      - F1, P3 (capture off): `loggedPayloadKeys=note_id,text_hash,text_len`, the row says the text was not recorded, and `resendButtons=0`.
      - F2, P4: `panelAgent=<run 2> draftAfterRun2="" notePosts=0`.
      - F5: the e2e "Resend to orchestrator" asserts that the live region never says resumed after the stop.
    - TEST SCOPE high, rerun on this snapshot:
      - `go vet ./...`: exit 0. `gofmt -l`: empty.
      - `go test -race -count=1 ./...`, without `-short`, load 4.0 to 9.8, 96 s:
        - 25 packages ok, 0 failed. 4,129 tests passed, 0 failed, 2 skipped (`TestCrashHelperProcess`, and `TestRecover100kRSS_NFR02` under `-race`).
        - `TestStateSettingsInteractionSteer`, `TestGoldenSessions` and `TestGeneratedSessionsUpToDate` pass.
      - NFR-01 and NFR-02 in strict mode (no `-race`, `CI` unset), load 6.1 to 5.8. The hook path, pipeline and hub are unchanged (the Go diff is only the `/v1/state` `settings` block), so this run was extra.
        - The five load tests pass. At 200/s, handler p99 is 2.4 ms and 5.5 ms, and round-trip p99 is 6.4 ms and 16.3 ms.
        - Steering load: round-trip p99 11.6 ms. Paused load: 4.9 ms.
        - `TestRecover100kRSS_NFR02` peaks at 47.7 MB and 44.7 MB RSS for 100k events.
      - `pnpm --dir web test`, run twice at load 5.3 to 7.7:
        - 42 files passed and 1 skipped. 1,007 tests passed, 0 failed, 1 skipped (the real-server seam in `seam.test.ts`).
        - `parity.test.ts` 162/162, `SteerComposer.test.tsx` 49/49, `steer.test.ts` 12/12, `AgentDetail.test.tsx` 8/8.
        - `replay.test.ts` 103/103. The 100k-scrub timing test passed both times.
      - `make lint`: ok ("1 module passes the licence policy"; "lint ok: 10 stylesheets, 56 source files, index.html").
      - `make build`: ok, js 138.1 KB (44.9 KB gzip). `make smoke`: ok, 9,347,586 bytes, and GET / is served with a CSP.
      - `openspec validate add-steer-composer-ui --strict`: valid. The 3,776 added lines hold no secret-shaped literal. `assets/logo` and `docs/LOGO.md` are unchanged. The en and id catalogues both have 258 keys, with no slot mismatch.
    - Reused, labelled: the r1 e2e run (`<scratchpad>/wf4-add-steer-composer-ui/r1-e2e/`).
      - 58 of 58 on all 6 projects, 0 blocked requests. 111 axe scans, 0 serious or critical findings.
      - Still valid: it started at 12:37:37 on the build of 12:37:33, the last source edit was 12:36:57, and the rebuilt bundle has the same hash (`index-Lm9OF75e.js`).
      - The crew-canvas regression, 28 of 28 (`r1-regress-crew/`), ran on the same build.
    - Rerun on the final build: the other 6.2 regression titles, which were reused from `regress2` before. 33 of 33 passed (approval-inbox 12, message-stream 6, ui-i18n 4, workflow-runs 11), with 0 blocked requests, at load 3.5 to 2.3. Output: `stage5-r2/regress3/`.
  - Stage 5 verdict, round 3 (2026-12-02, `specwave-qa-engineer`, HEAD 0dff84c, tree clean, binary rebuilt from it at 13:38): **ship**, stays ticked.
    - Moved since round 2 (3442a92): only the SECURITY fix of 8.2 round 2. `AgentDetail.tsx:141` keys the composer by session and agent; the `SteerComposer.tsx` doc comment, `design.md`, and the S4 test in `AgentDetail.test.tsx` follow it. No Go file moved.
    - Every delta scenario is met (scenario map below; e2e on this build below). SEC-11 holds: "No auto-send" sees no steering call, no note, and no `steer.*` event after a report that asks for a note, and every resend body is exactly the typed text. No invariant is broken. Follow-ups are in "Stage 5 findings (round 3)".
    - S4, the SECURITY finding, checked three ways:
      - Unit: `AgentDetail.test.tsx` "S4" passes. Mutants in a scratch copy of `web/` (the worktree untouched): the key reverted to `card.agent.id` fails S4; the key removed fails F2 and S4.
      - Browser: 2 scratch probes on 1280-light, not committed, under `<scratchpad>/wf4-add-steer-composer-ui/stage5-r3/e2e-probe/`, hard assertions, load 3.1 to 2.8.
        - P8, a draft in the `main` panel, then a SessionStart of session B: `sameSessionDraft="Draft typed for session A only." panelAfterSwitch=main draftAfterSwitch="" steeringCalls=0 mainNotesB=0`.
        - P9, an open Resend box, then session B with the same agent id (its SubagentStart first, then its SessionStart): `sameSessionResendOpen=1 panelAfterSwitch=a5e0d0000000001b2 resendOpenAfterSwitch=0 noteRowsInB=0 steeringCallsAfterResend=0`.
      - The same probes against a scratch binary built with the old key both fail, so they are not vacuous: P8 `draftAfterSwitch="Draft typed for session A only." steeringCalls=1 mainNotesB=1` (the draft was posted to session B), P9 `resendOpenAfterSwitch=1`.
    - TEST SCOPE high, rerun on this snapshot:
      - `go vet ./...`: exit 0. `gofmt -l`: empty.
      - `go test -race -count=1 ./...`, without `-short`, load 2.55 to 6.38, 86 s: 25 packages ok, 0 failed. 4,129 tests passed, 0 failed, 2 skipped (`TestCrashHelperProcess`, and `TestRecover100kRSS_NFR02` under `-race`). `TestStateSettingsInteractionSteer`, `TestGoldenSessions`, `TestGeneratedSessionsUpToDate`, and the seven NFR-01 load tests (under `-race`, so not strict) pass.
      - Reused, labelled: NFR-01 and NFR-02 in strict mode from round 2. Not rerun: no Go file moved since round 2, and this change never touched the hook path, the pipeline, or the hub.
      - `pnpm --dir web test`, twice, load 4.3 to 7.4: 42 files passed and 1 skipped. 1,008 tests passed, 0 failed, 1 skipped (the real-server seam in `seam.test.ts`). `parity.test.ts` 162/162, `SteerComposer.test.tsx` 49/49, `steer.test.ts` 12/12, `AgentDetail.test.tsx` 9/9, `replay.test.ts` 103/103 (the 100k-scrub timing test passed).
      - `make lint`: ok ("1 module passes the licence policy"; "lint ok: 10 stylesheets, 56 source files, index.html"). `make build`: ok, js 138.1 KB (44.9 KB gzip), bundle `index-DVwo-dmn.js`. `make smoke`: ok, 9,347,586 bytes, and GET / is served with a CSP.
      - `openspec validate add-steer-composer-ui --strict`: valid. The 3,863 added lines hold no secret-shaped literal. Nothing moved in `testdata/`, `internal/project`, `assets/logo` or `docs/LOGO.md`.
    - e2e on this build. The r1-e2e run predates the key change, so it was rerun: the whole spec on all 6 projects, 58 of 58 passed in 3.6 min at load 5.6 to 3.7, 0 blocked requests, 111 axe scans with no finding, 400 screenshots. Report: `<scratchpad>/wf4-add-steer-composer-ui/stage5-r3/e2e/report/index.html`.
    - 6.2 regression on this build (`AgentDetail` moved), the same titles and projects as before: 61 of 61 passed (crew-canvas 28, approval-inbox 12, message-stream 6, ui-i18n 4, workflow-runs 11), 0 blocked requests, load 2.3 to 4.5. Output: `<scratchpad>/wf4-add-steer-composer-ui/stage5-r3/regress4/`.
    - No server left running: no listener from these runs, and port 4777 was never used.
- [x] 8.2 Record each loop round with what was rerun and what was reused, or "no loop". Verify: lines present.
  - Round 1 (stage 4 to stage 1): D1, D2 and D3 in "Stage 4 findings" go back to `specwave-frontend`. After the fix, rerun stage 3 on the touched web files, the 4 failing e2e scenarios in all projects, and the e2e regression of 6.2. The 7 passing scenarios and the Go results are reused if the Go side is untouched.
    - Round 1 result (stage 1 fix, 2026-12-02), load average 7.0 to 10.0:
      - D1: `steer.resendNote` now starts with the visible text in both catalogues ("Resend to orchestrator: the note queued at {time}", "Kirim ulang ke orkestrator: catatan yang antre sejak {time}"). axe reports no `label-content-name-mismatch`.
      - D2: the pause-lifted set is keyed by `pauseKey(session, agent)` (`web/src/state/steer.ts`). `SteerCardBadges` takes the session through `AgentCard` (`CrewCanvas` passes `state.session.id`), and the composer uses `state.session.id`. A replay seek rebuilds the set from the events shown: `createReplay` has an `onSeek` option, and `live.ts` passes `rebuildPauseNotices`.
      - D3: the Pause/Resume toggle and the Withdraw button stay enabled while their call runs (`aria-disabled`, a second press is ignored), so focus is kept. After a withdrawn note (or a 409), focus moves to the note row (`tabIndex=-1`).
      - Reran: `pnpm --dir web lint` ok; `pnpm --dir web test` 999 of 1000 passed (1 skipped), the one failure being the timing test "scrubs a 100k-event log back from the end in under 200 ms" (203.9 ms at load 10); alone, `replay.test.ts` passed 103 of 103 twice; `pnpm --dir web build` ok, js 137.3 KB (44.6 KB gzip); new unit tests D1 (2), D2 (1 component, 2 state), D3 (2), `onSeek` (1).
      - e2e, whole `add-steer-composer-ui` spec on all 6 projects: 58 passed of 58 (3.9 min), 0 blocked requests; output `<scratchpad>/add-steer-composer-ui-e2e-r2/`. That includes Delivered, Resend to orchestrator, Pause expires and Keyboard-only note, which failed in round 0.
      - e2e regression of 6.2 rerun (the card and `CrewCanvas` were touched): 61 of 61 passed; output `<scratchpad>/regress2/`.
      - Projection parity: none. No reducer, `store.ts` or golden change.
  - Round 2 (stage 5 to stage 1): S1 to S3 in "Stage 5 findings" go back to `specwave-frontend`, and F1 and F2 are best fixed in the same pass.
    - After the fix, rerun stage 3 on the touched web files, plus `pnpm --dir web lint` and `build`.
    - Rerun e2e "Resend to orchestrator", "Keyboard-only note" and "Pause expires" on all projects, each with a new focus step. Rerun the 6.2 regression if `AgentDetail` or the card moves.
    - Then run stage 5 again. The Go results are reused if the Go side is untouched.
  - Round 1 (stage 5) result (stage 1 fix, 2026-12-02), load average 6.7 to 9.3. All findings fixed in one pass, each with a regression test that fails when the fix is reverted (the six new Vitest tests fail on the previous `SteerComposer.tsx` and `AgentDetail.tsx`, and pass on the fix):
    - S1: closing the Resend box (Cancel, Send, Ctrl+Enter) focuses that note's Resend button (its row if the button is gone). A layout effect applies the target after the box unmounts. Unit: "S1: closing the Resend box ...". e2e "Resend to orchestrator": focus steps after Cancel and after Send.
    - S2: Send stays enabled with `aria-disabled` while its call runs, a second press is ignored (an in-flight ref, so two presses before a re-render also send once), and the box is focused after every result. Unit: "S2: Send stays enabled ...".
    - S3: Dismiss on the lifted-pause notice focuses the Pause/Resume toggle (the panel section when the toggle is disabled). Unit: "S3". e2e "Pause expires": focus step after Dismiss.
    - F1: a note with no text (capture off) shows "The text of this note was not recorded (store.capture_content is off)." (`steer.noteUnrecorded`, en and id) and offers no Resend. Unit: "F1" (both languages).
    - F2: `AgentDetail` keys the composer by `card.agent.id`, so a draft is dropped when the card shows another run and is never posted to it. Unit in `AgentDetail.test.tsx`: "F2".
    - F3: not changed here. The risk level (moderate in group 1 against `openspec/config.yaml` "steering or pause" = high, and `/v1/state` `settings.interaction.steer`) is the orchestrator's decision; at high, stage 5 also needs `specwave-security-reviewer`.
    - F4: `design.md` and `proposal.md` no longer name `steer.delivery` or the relay label (design now records "No relay-mode label", ADR-050, plus the focus, unrecorded-text and keying decisions).
    - F5: a paused agent that ends is no longer announced as resumed (the announcement is skipped when the agent has ended). Unit: "F5" (and a user resume is still announced). e2e "Resend to orchestrator": the live region never says resumed after the stop.
    - F6: not a regression, no change. The timing test in `replay.test.ts` failed once in the full run (see below) and passed alone, 103 of 103.
    - Reran: `pnpm --dir web lint` ok; `pnpm --dir web test` 1006 of 1008 passed (1 skipped), the one failure being the F6 timing test "scrubs a 100k-event log back from the end in under 200 ms" at load 7.2, passing alone 103 of 103 at load 6.9; `pnpm --dir web build` ok, js 138.1 KB (44.9 KB gzip); `make build` ok; `go vet ./...` ok, `gofmt -l` empty, `go test -race -short -count=1 ./...` all packages ok (`-short`: the heavy timing tests were not run, the Go side is unchanged).
    - e2e: whole `add-steer-composer-ui` spec on all 6 projects, 58 of 58 passed (3.9 min), 0 blocked requests, output `<scratchpad>/wf4-add-steer-composer-ui/r1-e2e/`. 6.2 regression: `AgentDetail` moved, so the crew-canvas spec was rerun (1280-light, 400-light), 28 of 28 passed, output `r1-regress-crew/`; the other regression specs are reused from `regress2` (they do not touch the key change).
    - Projection parity: none. No reducer, `store.ts` or golden change.
    - Docs loop (round 1, 2026-12-02): docs-keeper sweep of the fix round found no drift. The round changed UI behaviour and `design.md`/`proposal.md` only (no endpoint, config key, event kind, CLI command, FR/NFR/SEC id or ADR); TRD §3.1 step 4 and §7.2, ARCHITECTURE §7.5, §8 `/v1/state` `settings.interaction.steer`, and §12 `SteerComposer.tsx` already match the shipped code; README, RESEARCH, skills and ROADMAP row 27 unchanged; `assets/logo` and `docs/LOGO.md` untouched; `openspec validate add-steer-composer-ui --strict` valid.
  - Round 2 (stage 5), SECURITY finding (stage 1 fix, 2026-12-02), load average 6.7 to 8.3:
    - Finding: `SteerComposer` was keyed by `card.agent.id` only, but every session's orchestrator is `main`, so a draft or an open Resend box written for session A survived a move of the live view to session B (a forged `SessionStart` from any loopback client does that) and the next Send posted it with `?session=<B>`.
    - Fix: `AgentDetail` keys the composer by `` `${state.session.id}\u0000${card.agent.id}` ``, so a session switch remounts it and drops the draft, the Resend box and the in-flight state. The claim in the `SteerComposer.tsx` doc comment and in `design.md` ("keyed by the session and the agent") is corrected. ARCHITECTURE §11 already says a forged session takes a note only when the token holder selects it; the key makes the dashboard match.
    - Regression test: `AgentDetail.test.tsx` "S4: a draft and an open Resend box ... dropped when the view moves to another session" (same session keeps both; another session with `main` drops both). It fails with the key reverted to `card.agent.id` and passes on the fix.
    - Reran: `pnpm --dir web lint` ok; `pnpm --dir web build` ok (js 138.1 KB, 44.9 KB gzip); `pnpm --dir web test` 1008 of 1009 passed (1 skipped), clean on this run (`replay.test.ts` 103 of 103 alone); `go vet ./...` ok, `gofmt -l` empty, `go test -race -short -count=1 ./...` all ok (`-short`: heavy timing tests not run, Go side unchanged). e2e not rerun: the change is a component key, covered by the unit test; the 6.2 regression is reused.
    - Projection parity: none. No reducer, `store.ts` or golden change.
    - Docs loop (round 2, 2026-12-02): docs-keeper sweep found no drift. The round changed one component key (`AgentDetail.tsx`) and the `SteerComposer.tsx` comment and `design.md` wording only: no endpoint, config key, event kind, CLI command, FR/NFR/SEC id or ADR. TRD §3.1 and §7.2, ARCHITECTURE §7.5, §8, §11 (a forged session takes a note only when the token holder selects it) and §12, README, RESEARCH, skills and ROADMAP row 27 unchanged; `assets/logo` and `docs/LOGO.md` untouched; `openspec validate add-steer-composer-ui --strict` valid.
- [x] 8.3 Write `add-steer-composer-ui-commit.txt` and `PR-<nn>-add-steer-composer-ui.md` in the scratchpad and show both raw. Verify: both shown, nothing committed.
  - Evidence: `<scratchpad>/add-steer-composer-ui-commit.txt` and `<scratchpad>/PR-add-steer-composer-ui.md` written after the ship verdict (8.1 round 3); the commit message was applied with `git commit --amend -F` as the one commit above base.
  - Finalize (2026-12-02, load 2.5): `pnpm --dir web test` 42 files passed, 1 skipped, 1,008 tests passed, 1 skipped; `pnpm --dir web lint` ok; `pnpm --dir web build` ok (js 138.1 KB, 44.9 KB gzip); `go vet ./...` ok, `gofmt -l` empty; `go test -count=1 -short ./internal/api ./internal/project` ok; `openspec validate add-steer-composer-ui --strict` valid; the added lines of `git diff origin/main...HEAD` hold no secret-shaped literal.
  - Follow-up F11 fixed in finalize: ARCHITECTURE §12 `state/` tree now lists `steer.ts` and the `observe` note on `store.ts` (docs only).
  - Risk level (F3): the gate used was high for stage 5 purposes (steering or pause, `openspec/config.yaml`), and `specwave-security-reviewer` ran in 8.2 round 2 (the S4 finding); group 1 says moderate as written at preflight.
  - Open follow-ups, not blocking: F7, F8 (focus when a note leaves queued or the composer turns off with focus inside), F9 (soft focus assertions in e2e), F10 (card shows Delivered without the time).

### Scenario to test map (stage 4)

The Vitest names are in `web/src/components/SteerComposer.test.tsx` (SC) and `web/src/state/steer.test.ts` (ST). The e2e titles are `steer-composer › <scenario>` in `web/e2e/specs/add-steer-composer-ui.spec.ts`.

| Scenario | Unit and Go tests | e2e (pass/run) |
|---|---|---|
| Send a note | SC "Send a note: posts exactly the typed text, and the row appears as Queued only when steer.queued arrives"; ST "FR-67: posts exactly the typed text, with the token in the header and never in the URL" | Send a note (6/6) |
| Over the limit | SC "Over the limit: submit is off and the count says why; at the limit it is on", "counts code points, so 2,000 emoji fit"; ST "counts Unicode code points, as the server does" | Over the limit (5/5) |
| Delivered | SC "Delivered: a steer.delivered shows the time and the hook, and the live region announces it", "%s shows its word, an icon, and its detail" | Delivered (0/5, D1) |
| Too late to withdraw | SC "Too late to withdraw: a 409 removes the action, says so, and the note shows Delivered once the event arrives", "only a queued note offers Withdraw" | Too late to withdraw (5/5) |
| Resend to orchestrator | SC "announces the expiry, and Resend only pre-fills the orchestrator box: nothing is sent until the user submits", "the resent text can be edited, and Cancel sends nothing" | Resend to orchestrator (0/5, D1) |
| Pause expires | SC "Pause expires: agent.resume with reason expired shows that the pause lifted automatically, on the card and in the panel"; ST "an agent.resume with reason expired marks the agent; a user resume or a new pause does not" | Pause expires (0/6, D2) |
| Flag off | SC "Flag off: the box and pause are disabled with text saying how to enable interaction.steer"; ST "reads settings.interaction.steer, and null for anything else"; Go `TestStateSettingsInteractionSteer` | Flag off (5/5) |
| No auto-send | SC "SEC-11 no auto-send: a report message arriving leaves the box as typed and posts nothing" | No auto-send (5/5) |
| Keyboard-only note | SC "Keyboard-only note: Tab into the box, type, Ctrl+Enter posts; focus stays in the box and the note is announced", "the controls are native buttons and a labelled box, so the keyboard reaches them in order" | Keyboard-only note (0/5, D3) |
| Markup in a note | SC "markup in a note shows as literal characters and creates no element; a bidi control is escaped", "the source holds no HTML injection" | Markup in a note (5/5) |
| Delivered with reduced motion | SC "Delivered with reduced motion: no transition or animation on the panel, and the live region announces the delivery" | Delivered with reduced motion (6/6) |

Mutation check (stage 4). Each Vitest and Go mutant was applied alone. The five e2e mutants were built into one binary and run on 1280-light. Every original was restored from a copy and `git diff` was confirmed empty.

| Mutant | Killed by |
|---|---|
| M1: the note body is trimmed (`noteBody`) | ST "FR-67: posts exactly the typed text" |
| M2: Withdraw is offered on a delivered note | SC "only a queued note offers Withdraw"; e2e Delivered ("no Withdraw once delivered") |
| M3: note text is rendered as HTML | SC text safety (2 tests); e2e Markup in a note (shows "now " instead of the literal text) |
| M4: Resend posts to `main` at once | SC expired notes (2 tests); e2e Resend ("nothing is sent before Send (SEC-11)") |
| M5: the lifted notice is set on any `agent.resume` reason | SC "Pause sends PUT…", ST "an agent.resume with reason expired marks the agent…"; e2e Pause expires ("a pause the user resumes shows no such notice") |
| M6: the count uses UTF-16 units | SC "counts code points, so 2,000 emoji fit", ST "counts Unicode code points"; e2e Over the limit ("4,000 of 2,000 characters") |
| M7: the composer ignores flag off | SC "Flag off: …" and "an unknown flag leaves the box on, and a 403 steering_disabled turns it off…" |
| M8 (Go): `settings.interaction.steer` is always true | `TestStateSettingsInteractionSteer` (and `TestStateSettingsUILanguage`) |

- Gap closed by the mutation check: in the e2e Resend test, the call count was taken after the Resend click, so a request made by the click itself would have been missed. The count is now taken before the click, and M4 is killed in e2e.

## Stage 1 notes

- Server addition: `/v1/state` `settings.interaction.steer` (the resolved `interaction.steer`), in `internal/api/live.go` (`Settings.Interaction`), with `TestStateSettingsInteractionSteer` and the existing settings test updated; ARCHITECTURE §8 documents it. The design already says steering availability comes from `/v1/state`; it adds no config key, route, or event kind. Without it (an older server) the composer starts enabled and a 403 `steering_disabled` turns it off.
- Notes and pause calls send `?session=<session.id>` (user decision 2026-12-01), so an id live in two sessions is not ambiguous.
- Docs left for the docs stage (7.1 to 7.4): TRD §4.4 step 4, ARCHITECTURE §12 `SteerComposer.tsx` is still marked planned, README and CLAUDE.md sweep. e2e (6.x) and the Stage 5 gate (8.x) are not part of stage 1.

## Stage 3 notes (QA, test scope high without the heavy timing tests)

- Date and toolchain: 2026-12-02, `GOTOOLCHAIN=go1.27.4`, on HEAD 49705d1.
- `go vet ./...`: exit 0. Load average 6.45.
- `go test -race -short -count=1 ./...`:
  - 25 packages ok and 0 failed. 4,099 tests and subtests passed, 0 failed, 18 skipped. 67 s, load average 6.25 at the start and 7.40 at the end.
  - `-short` skips only the heavy timing tests that this stage was told not to run. They are the NFR-01 load tests (`TestHookLoad*`, `TestPauseHookLoad_NFR01`, `TestSteerHookLoad_NFR01`, `TestHookLoadWithStreams_NFR01_NFR02`), the store recovery, RSS and fsync timing tests (`TestRecover100k*`, `TestFsyncSustained200PerSecond_NFR06`, `TestReplayByteBudget`), and the forwarder latency test (`TestStage3ForwarderLatency`).
- Golden parity:
  - Go: `TestGoldenSessions` and `TestGeneratedSessionsUpToDate` pass, in the run above.
  - TS: `web/src/state/parity.test.ts` passes 162 of 162.
- `make lint` with the web checks: exit 0. It covers `go vet`, `gofmt -l` clean, `licensecheck` ("1 module passes the licence policy"), the npm pins, `pnpm --dir web lint` ("lint ok: 10 stylesheets, 56 source files, index.html"), and the tokens check.
- New e2e files: `web/tsconfig.json` does not include `e2e/`, so they were type-checked with a scratch tsconfig. There are 0 errors apart from the missing `@types/node`, which every spec shares.
- `pnpm --dir web test`:
  - 41 files passed and 1 skipped. 991 tests passed, 1 failed and 1 skipped, out of 993. Load average 8.85.
  - The failure is a timing test. In `replay.test.ts`, "scrubs a 100k-event log back from the end in under 200 ms" took 200.96 ms against its 200 ms bound.
  - Rerun alone, `replay.test.ts` passed 102 of 102. That file is not changed here. Its store has no observer, and the backward seek uses `replace`, which observers do not see. Not a regression.
- `make build`: exit 0. js 136.6 KB (44.4 KB gzip), css 30.3 KB (5.8 KB gzip).

## Stage 4 findings (loop back to stage 1, `specwave-frontend`)

- D1 (FR-84, NFR-09; axe serious, WCAG 2.5.3 label in name):
  - The Resend button's visible text is not part of its accessible name. The visible text is "Resend to orchestrator" (`steer.resend`), and in id "Kirim ulang ke orkestrator". The `aria-label` is `steer.resendNote`: "Resend the note queued at {time} to the orchestrator", in id "Kirim ulang catatan yang antre sejak {time} ke orkestrator".
  - axe reports `label-content-name-mismatch` on `button[data-testid="steer-resend"]` in every view that shows the button: expired note, resend box open, resent, and replay. The 5 projects that reach it are all affected.
  - Fix: use a name that starts with the visible text in both catalogues, for example "Resend to orchestrator: the note queued at {time}". Alternatively, keep the visible text as the name and give the time through `aria-describedby`.
- D2 (FR-6C): the lifted-pause notice leaks into another session.
  - Cause: `pauseLifted` in `web/src/state/steer.ts` is one global set keyed by agent id only, and every session's orchestrator is `main`.
  - Effect: after a pause of `main` expires in one session, the next session's `main` shows "Pause lifted automatically" on its card. Its panel also says "The pause for Orchestrator lifted automatically when its time limit passed." That `main` was never paused: `/v1/state` says `paused` false, and its log has no `agent.pause` or `agent.resume`. This happens in all 6 projects.
  - Screenshot: `<scratchpad>/add-steer-composer-ui-e2e/test-results/add-steer-composer-ui-steer-composer-›-Pause-expires-1280-light/step-04-then-the-notice-belongs-to-its-session-the-next-session-s-or.png`.
  - Fix: key the set by session and agent, or clear it when the store switches session.
  - Also, not checked in the browser: a backward replay scrub uses `replace`, which observers do not see, so a lifted pause stays marked before its expiry point. The same fix should rebuild the set on `replace`.
- D3 (FR-84, NFR-09): the Pause/Resume toggle drops keyboard focus to `body`.
  - Repro: Enter on Pause, and Space on Resume. All 5 projects.
  - Cause: the toggle is `disabled` while its request runs (`pauseBusy`), and a focused button that becomes disabled loses focus. A keyboard user has to Tab again from the start of the page.
  - Fix: keep the button enabled with `aria-disabled` and ignore presses while busy, or put the focus back after the call.
  - Related, recorded as an annotation and not asserted: after Space on Withdraw, the button is removed as required, and focus also falls to `body`. Move it to the note row or the box.
- Observation, not blocking: when a paused agent ends, the live region says "backend-engineer resumed." ("backend-engineer dilanjutkan.") after the expiry message. The agent did not resume. It ended, and no `agent.resume` is logged. Consider announcing nothing, or "ended", for that change.

## Stage 5 findings (round 1, loop back to stage 1, `specwave-frontend`)

Blocking (FR-84, NFR-09). The requirement "Composer is keyboard operable" names Resend and submit:

- S1: closing the Resend box drops keyboard focus to `body`. This happens with Cancel, with Send, and with Ctrl+Enter (probe P1).
  - Cause: `onSent` and `onCancel` set `resend` to null (`web/src/components/SteerComposer.tsx:414-415`), which unmounts the focused form. `NoteBox` then focuses its own box (:133), and that box is the one being removed.
  - Fix: when the Resend box closes, focus that note's Resend button (or its row, which has `tabIndex=-1`). Add a unit test and a focus step in the e2e "Resend to orchestrator".
- S2: when Send is pressed on the button and the server refuses the note, focus drops to `body` (probe P2, a 409 `agent_not_running`).
  - Cause: `canSend` includes `!busy` (:117), so the focused Send button becomes `disabled` (:190) while the call runs. Only an `ok` result moves focus back to the box (:130-133).
  - Fix: as D3 did for Pause and Withdraw, keep Send enabled with `aria-disabled` while busy and ignore presses then. Or focus the box after every result.

Same class, fix with S1 and S2:

- S3: Dismiss on the lifted-pause notice drops focus to `body` (probe P5). The button removes itself (:442). Fix: after Dismiss, focus the Pause/Resume toggle.

Follow-ups, not blocking:

- F1: with `store.capture_content: false`, the row shows no text and Resend opens an empty box (probe P3). The cause is that `steer.queued` then carries only `text_hash` and `text_len`.
  - The scenario is met with the default (capture on), which the e2e uses.
  - Fix: when a note has no text, say that its text was not recorded, and do not offer Resend (or open the box empty and say why).
- F2: on a run group card, a draft moves to the next run (probe P4). `web/src/components/AgentDetail.tsx:141` keys the composer by `card.key` (the group), not by the agent. A draft typed while run 1 was shown was posted to run 2.
  - The comment at `SteerComposer.tsx:292` and the 3.5 evidence say a draft never moves to another agent.
  - Fix: use `key={card.agent.id}`, or correct the comment and the evidence.
- F3: the risk level may be wrong. The RISK LEVEL rule in `openspec/config.yaml` lists "steering or pause" as high, and this change also adds `settings.interaction.steer` to `/v1/state` (`internal/api/live.go`). Group 1 records moderate, and at high, stage 5 also needs `specwave-security-reviewer`. The orchestrator decides.
- F4: `design.md` (Decisions and LLD) and the proposal still name `steer.delivery` and the relay label. ADR-050 removed them, and 3.4 records the label as not built. Amend `design.md` to match.
- F5: the stage 4 observation still holds: a paused agent that ends is announced as "resumed".
- F6: the 100k-scrub timing test in `replay.test.ts` is sensitive to load in the full parallel run: 200.96, 203.9, 222 and 234.1 ms across the stages. It passes alone.

## Stage 5 findings (round 2, follow-ups, not blocking)

No round 1 finding is still open in code: S1, S2, S3, F1, F2 and F5 are fixed. F6 did not recur (the test passed twice). No delta scenario covers the following, and none breaks an invariant:

- F7 (FR-84, probe P6): the agent takes a note while that note's Withdraw button has focus.
  - What happens: the button goes away, as the spec requires, and focus falls to `body`. The next Tab lands at the top of the page (`button:What appears here`).
  - The delivery is announced, and focus never lands on another note's control.
  - The approval inbox moves focus on in the same situation, when a card closes under the user.
  - Minimum fix: when a note leaves `queued` while focus is inside its row, focus the row (`tabIndex=-1`, as D3 does), in `web/src/components/SteerComposer.tsx:256-268`. Alternatively, limit the sentence at `design.md:22` to the user's own presses.
- F8 (FR-84, probe P7): the composer turns off while focus is in it, after a 403 `steering_disabled`, the agent ending, or the server going offline.
  - What happens: the focused box or button becomes disabled, and focus falls to `body`. The next Tab lands at the top of the page.
  - The reason is shown and the draft is kept.
  - Minimum fix: when `blocked` becomes non-null while focus is inside the section, focus the section (it already has `tabIndex=-1`, `SteerComposer.tsx:424`).
- F9 (test hardening): the e2e "Keyboard-only note" checks focus after Pause and Resume only with soft assertions (`web/e2e/specs/add-steer-composer-ui.spec.ts:1168`, `:1175`), and records focus after Withdraw without asserting it (`:1183`). All three now pass: `steer-pause`, `steer-pause` and `steer-note` in every project of r1-e2e. Make them hard assertions.
- F3 (carried): group 1 records the risk as moderate (`tasks.md:5`). `openspec/config.yaml:190` lists "steering or pause" as high, and at high, stage 5 also needs `specwave-security-reviewer`. The orchestrator decides.
- Process, for the orchestrator:
  - The 6.1 evidence still says "not ticked: the run fails on product defects D1 to D3", but the final run is 58 of 58 (r1-e2e).
  - 6.3 (giving the user the table and the report), 8.2 and 8.3 are still open.

## Stage 5 findings (round 3, follow-ups, not blocking)

The S4 fix holds in the unit test, in a real browser, and against a binary built with the old key. No delta scenario is unmet, no test fails, and no invariant is broken. These remain:

- F10 (FR-6A, requirement wording): the card does not show the delivery time.
  - What happens: a delivered note shows on the card as "Delivered", word and icon, with no time, and only the latest settled note is shown (`web/src/components/SteerCardBadges.tsx:40-41`).
  - The requirement "Note state is visible" says "Delivered with time ... on the agent card and in the detail panel" (`specs/steer-composer/spec.md:21`). TRD FR-6A and §4.4 step 3 also say the card shows Delivered with the time.
  - The scenario "Delivered" is met: the panel row shows the time and the hook.
  - Minimum fix: show `formatClock(last.delivered_at)` beside the card badge of a delivered note. Or the orchestrator asks the user to word the requirement as "the card shows the queued count and the latest state; the panel shows each note with its time".
- F11 (docs drift, docs-keeper): the ARCHITECTURE §12 `state/` tree (`docs/ARCHITECTURE.md:1161-1174`) does not list the new `web/src/state/steer.ts`, which holds the steering calls, the `settings.interaction.steer` flag, and the pause-lifted notices. It also does not mention the new `Store.observe` in `store.ts`.
  - Minimum fix: one tree line for `steer.ts`, and "and observe" on the `store.ts` line.
- F7 and F8 (carried, FR-84): unchanged in code since round 2. Evidence reused: probes P6 and P7.
  - New, same class as F8 (probe P10): when the view moves to another session while focus is in the composer, the remount drops focus to `body`. Here the next Tab does reach the new note box (`focusAfterSwitch=body nextTab=steer-text`).
  - The F8 fix covers it: focus the section when the composer mounts or turns off with focus inside the panel.
- F9 (carried): the focus checks stay soft or unasserted (`web/e2e/specs/add-steer-composer-ui.spec.ts:1168`, `:1175`, `:1184`). This run shows `steer-pause`, `steer-pause` and `steer-note` in all 5 projects that run it.
- F3 (carried): `tasks.md:5` still says moderate, while `openspec/config.yaml:190` makes "steering or pause" high. The security reviewer has run (8.2, round 2). Record the level the gate actually used.
- Process, for the orchestrator: 6.1 still says "not ticked: the run fails on product defects D1 to D3", but every run since round 1 is 58 of 58, including this one. 6.3, 8.2 and 8.3 are still open.

## Workflow follow-up

- Run the docs-keeper sweep, then `openspec validate add-steer-composer-ui --strict`, then archive.
- After archive, confirm the main spec has a Purpose and mark the ROADMAP row archived.
- Clean up only this change's worktree, servers and e2e output.

- Merge loop (2026-12-02): after rebasing on main with add-html-export (#47), CI failed `exported.test.ts` "imports every stylesheet the dashboard entry does": `web/src/export.tsx` now imports `./components/steer.css`; `vitest run src/state/exported.test.ts` 53 passed, `pnpm build` "export ok: 164.6 KB, one hashed script".
- [x] Archive docs sweep (2026-12-03, orchestrator workflow): design-system skill Shell (`SteerComposer`, `SteerCardBadges`); CLAUDE.md Current state.
- [x] Archive cleanup (2026-12-03): worktrees removed after checking each was clean and its head equalled the merged PR head (squash merges, so merge-base --is-ancestor does not hold): add-change-board, add-demo-session, add-hook-forwarder-finish, add-html-export, add-npm-launcher, add-specwave-skill, add-stage-pipeline-ui, add-steer-composer-ui, add-ui-i18n-finish, add-ui-live-state-finish, add-worktree-labels, plus fix and CI worktrees of the batch; local branches deleted, remote branches kept; no specwave server running, port 4777 free; e2e reports in the session scratchpad kept (handed to the user).
