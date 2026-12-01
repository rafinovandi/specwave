# Tasks

## 1. Risk and gates

- Risk level: **high** — the change holds the session token in the browser (auth, SEC-02) and introduces the TypeScript reducer that must mirror the Go projector (replay compatibility, NFR-07).
- Roles: stage 1 `specwave-frontend`; stage 2 skipped (no harness payload or OpenSpec output read); stage 3 `specwave-qa-engineer` (parity runner over `testdata/sessions`, 200 events/s latency test); stage 4 `specwave-qa-engineer` (Playwright against `specwave demo`, SSE seam); docs `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`.
- Skipped: stage 2 — the browser reads only the projection JSON and SSE frames, not harness payloads or CLI output.
- Skills: `specwave-invariants`, `specwave-event-model`, `specwave-design-system`, `frontend-design`.
- [ ] 1.1 Run preflight: `git status --short --branch` on branch `change/add-ui-live-state`, Depends on changes archived or accepted in flight, `openspec validate add-ui-live-state --strict`, `node`/`pnpm` present, `lsof -i :4777` free, scratch `store.dir` in the session scratchpad; verify each item has a recorded result under this group

## 2. Reducer

- [ ] 2.1 Define `State`, `Agent`, `Change`, `Message`, `Request` types in `web/src/state/types.ts` matching the Go projection JSON; verify with a type-check against a recorded `/v1/state` fixture
- [ ] 2.2 Implement pure `apply(state, event)` in `web/src/state/store.ts` covering every kind the Go projector handles; verify unit tests per kind pass
- [ ] 2.3 Add `web/test/parity.test.ts` that folds every `testdata/sessions/*.events.jsonl` and compares to the Go golden output; verify it passes and fails when one golden value is altered
- [ ] 2.4 Mirror the `change.sync` and `stage.enter` / `stage.exit` folds and the session `openspec` field (`state`, `reason`, `version`, `notice`) in `web/src/state/store.ts` from the `testdata/sessions/README.md` rule table (null members ignored, `change.sync` skips the agent step, CLI over inference); moved here from `add-openspec-reconciler` 4.1a on 2026-12-01; verify the parity test of 2.3 passes on the `reconcile-basic`, `reconcile-hazards` and `reconcile-precedence` goldens and on every other golden, which now carry `openspec`

## 3. Stream client

- [ ] 3.1 Implement token read from fragment and fragment removal in `web/src/state/stream.ts`; verify a test asserts no storage writes and a clean URL
- [ ] 3.2 Implement snapshot fetch then `EventSource` with cursor filtering; verify a test with a fake server shows no double-applied events
- [ ] 3.3 Implement reconnect with `Last-Event-ID`, backoff capped at 10 s, and fallback resync from `/v1/state`; verify by restarting a fake server in a test and comparing final state
- [ ] 3.4 Batch subscriber notification per animation frame; verify a 200-events/s test renders each event within 1 s

## 4. Connection indicator

- [ ] 4.1 Add `ConnectionIndicator.tsx` with word + icon per state, tokens only, accessible name carrying the word, and an `aria-live="polite"` announcement; verify component test and axe scan report no serious issues
- [ ] 4.2 Add `connected`/`reconnecting`/`offline` strings to `web/src/i18n/en.json`; verify no hard-coded user-visible strings remain in the component

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `pnpm --dir web test`, `pnpm --dir web build`, the parity test in TypeScript (`web/test/parity.test.ts`) and Go (`go test -race ./internal/project/...`), plus `go vet ./... && go test -race ./...`; verify counts and pass/fail are recorded in the Review group
- [ ] 5.2 Stage 4: write and run `web/e2e/specs/add-ui-live-state.spec.ts` against `specwave demo` on 127.0.0.1 with a scratch store dir, one `test()` per scenario titled `dashboard-live-state › <scenario>` with WHEN/THEN as `test.step()`, full-page screenshot per step, video and trace retain-on-failure, axe per view, light and dark theme, 1280 only (`400 skipped: no layout change`), every non-loopback request blocked and logged so any logged request fails; HTML report in `<scratchpad>/add-ui-live-state-e2e/report/` with `open: never`; list `dashboard-live-state › Burst of events` and `› Golden session folds identically` as `not in e2e` with their Vitest/Go tests; verify the report path and the results table are given to the user
- [ ] 5.3 E2E regression: grep `web/e2e/specs/` for `ConnectionIndicator`, `/v1/stream`, and the indicator `data-testid`, run only matching titles with `--grep`; verify matches are listed here or recorded as `e2e regression: none open the view`

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §12 frontend tree and bullets (`state/types.ts`, `components/ConnectionIndicator.tsx`, per-frame batching, resync rule); verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Add the connection status words to `.claude/skills/specwave-design-system/SKILL.md` and confirm the parity test path in `.claude/skills/specwave-event-model/SKILL.md`; verify with `git diff .claude/skills`
- [ ] 6.3 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md, openspec/ROADMAP.md (add the SEC marker to row 15) and `.claude/skills/specwave-*`; verify its report lists each file as touched or "no drift"
- [ ] 6.4 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` (acceptance against the delta spec scenarios) and `specwave-security-reviewer` (SEC-02 token handling, SEC-09, no storage of the token); verify both return ship and the reviewer ends with `VERDICT: pass`
- [ ] 7.2 Record each loop round: findings, owning role, what was rerun, what was reused; verify one line per round or "no loop"
- [ ] 7.3 Write `add-ui-live-state-commit.txt` then `PR-<nn>-add-ui-live-state.md` in the session scratchpad per `operations.apply.guidance` and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters

## Workflow follow-up

- `specwave-docs-keeper` archive sweep against the final state; tick a Review line if it amends anything.
- `openspec validate add-ui-live-state --strict`, then archive; check the main spec Purpose has no TBD and mark ROADMAP row 15 archived with the date.
- Archive only after `specwave-security-reviewer` returned `VERDICT: pass` on the final state.
- Cleanup: stop servers this change started by PID, remove scratch store dirs and e2e output, keep the PR body and commit message; add one ticked Review line naming what was removed.
