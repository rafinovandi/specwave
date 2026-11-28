# Tasks

## 1. Risk and gates

- Risk level: **moderate** — ordinary behaviour change in the web UI; reads the projection, no projection, hook, or auth code changes.
- Roles: stage 1 `specwave-frontend`; stage 2 skipped; stage 3 skipped; stage 4 `specwave-qa-engineer` (Playwright against `specwave demo`); docs `specwave-docs-keeper`; stage 5 `specwave-qa-engineer`.
- Skipped: stage 2 — the UI reads projection JSON only, not CLI output; stage 3 — no golden, parity, load, or fan-out work beyond the component fixtures stage 1 owns.
- Skills: `specwave-invariants`, `specwave-design-system`, `specwave-event-model`, `frontend-design`.
- [ ] 1.1 Run preflight: `git status --short --branch` on branch `change/add-stage-pipeline-ui`, Depends on changes archived or accepted in flight, `openspec validate add-stage-pipeline-ui --strict`, `node`/`pnpm` present, `lsof -i :4777` free, scratch `store.dir` in the session scratchpad; verify each item has a recorded result under this group

## 2. Selection

- [ ] 2.1 Implement `web/src/state/selection.ts` with most-recent-activity default and sticky user choice; verify unit tests for default, explicit pick, new-change arrival, and selected change disappearing

## 3. Pipeline

- [ ] 3.1 Implement `StagePipeline.tsx` as an ordered list of eight stages with `StatusBadge`, `aria-current="step"`, and apply task progress; verify component tests for apply-running, blocked, and archived fixtures
- [ ] 3.2 Show OpenSpec-unavailable and version notices from session state, reason as a text node; verify tests where the pipeline is hidden, the canvas still renders, and markup in the reason is shown literally
- [ ] 3.3 Announce stage status changes via `aria-live` and disable step transitions under reduced motion; verify a test with emulated reduced motion finds no running animation and one announcement

## 4. Switcher

- [ ] 4.1 Implement `ChangeSwitcher.tsx` listbox with current stage, active/archived counts, and keyboard type-ahead; verify keyboard-only test switches change and scopes canvas and stream

## 5. Accessibility and strings

- [ ] 5.1 Move strings, including stage names, to `web/src/i18n/en.json`; verify no literal strings remain
- [ ] 5.2 Run axe on pipeline and switcher in light and dark themes; verify no serious or critical issues

## 6. Tests

- [ ] 6.1 Run the moderate scope only: web test files for `selection`, `StagePipeline`, `ChangeSwitcher` plus any test importing them (found with `grep -rl "selection\|StagePipeline\|ChangeSwitcher" web/src web/test`), then `pnpm --dir web build`; verify counts are recorded in the Review group
- [ ] 6.2 Stage 4: write and run `web/e2e/specs/add-stage-pipeline-ui.spec.ts` against `specwave demo` on 127.0.0.1 with a scratch store dir, one `test()` per browser-visible scenario titled `stage-pipeline-view › <scenario>` with WHEN/THEN as `test.step()`, full-page screenshot per step, video and trace retain-on-failure, axe per view, light and dark theme, a reduced-motion run, 1280 and 400 (new header layout), every non-loopback request blocked and logged so any logged request fails; HTML report in `<scratchpad>/add-stage-pipeline-ui-e2e/report/` with `open: never`; for `CLI missing`, `Reason rendered as text`, and `Untested version` serve a recorded session with `specwave replay` that carries those notices, or list them as `not in e2e` with their component tests; verify the report path and results table are given to the user
- [ ] 6.3 E2E regression: grep `web/e2e/specs/` for `StagePipeline`, `ChangeSwitcher`, `CrewCanvas`, `MessageStream` (selection now scopes them), run only matching titles with `--grep`; verify matches are listed here or recorded as `e2e regression: none open the view`

## 7. Documentation

- [ ] 7.1 Update ARCHITECTURE §12 frontend tree and bullets (`state/selection.ts`, shared selection model); verify with `git diff docs/ARCHITECTURE.md`
- [ ] 7.2 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md, openspec/ROADMAP.md and `.claude/skills/specwave-*`; verify its report lists each file as touched or "no drift"
- [ ] 7.3 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 8. Review

- [ ] 8.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` checks acceptance and test evidence against every delta spec scenario; verify it returns ship
- [ ] 8.2 Record each loop round: findings, owning role, what was rerun, what was reused; verify one line per round or "no loop"
- [ ] 8.3 Write `add-stage-pipeline-ui-commit.txt` then `PR-<nn>-add-stage-pipeline-ui.md` in the session scratchpad per `operations.apply.guidance` and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters

## Workflow follow-up

- `specwave-docs-keeper` archive sweep against the final state; tick a Review line if it amends anything.
- `openspec validate add-stage-pipeline-ui --strict`, then archive; check the main spec Purpose has no TBD and mark ROADMAP row 20 archived with the date.
- Cleanup: stop servers this change started by PID, remove scratch store dirs and e2e output, keep the PR body and commit message; add one ticked Review line naming what was removed.
