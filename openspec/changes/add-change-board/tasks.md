# Tasks

## 1. Risk and gates

- Risk level: **high** — the change adds a field to the projection `Change` in Go and TypeScript (projector, replay compatibility NFR-07); the UI part alone would be moderate.
- Roles: stage 1 `specwave-go-backend` (projector field), `specwave-frontend` (reducer mirror, lanes, board UI); stage 2 skipped; stage 3 `specwave-qa-engineer` (golden update and parity); stage 4 `specwave-qa-engineer` (Playwright against `specwave demo`); docs `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`.
- Skipped: stage 2 — `status` is already decoded by `add-openspec-reconciler`, whose contract check covers it; this change reads it from `change.sync`.
- Skills: `specwave-invariants`, `specwave-event-model`, `specwave-design-system`, `frontend-design`, `golang-patterns`, `golang-testing`.
- [ ] 1.1 Run preflight: `git status --short --branch` on branch `change/add-change-board`, Depends on changes archived or accepted in flight, `openspec validate add-change-board --strict`, `go version`, `node`/`pnpm` present, `lsof -i :4777` free, scratch `store.dir` in the session scratchpad; verify each item has a recorded result under this group

## 2. Data (`specwave-go-backend`, `specwave-frontend`)

- [ ] 2.1 Carry CLI `status` on the projection's `Change` from `change.sync` in `internal/project/` and `web/src/state/store.ts`, and update the affected golden files in `testdata/sessions/`; verify parity tests pass in Go and TypeScript
- [ ] 2.2 Implement pure `laneOf(change)` in `web/src/state/lanes.ts`; verify table tests for each lane, archived-wins, missing counts, and an unknown status string

## 3. Board UI (`specwave-frontend`)

- [ ] 3.1 Implement `ChangeCard.tsx` with id, title as a text node, stage `StatusBadge`, progress bar with text, and running agent count; verify component test against a fixture and a markup-in-title test
- [ ] 3.2 Implement `ChangeBoard.tsx` with four labelled lanes and counts, archived lane collapsed past 10; verify the four-lane fixture renders one card per lane
- [ ] 3.3 Wire card selection to the shared selection model and switch to the crew view; verify keyboard Enter on a card opens its crew view
- [ ] 3.4 Add the board/crew view toggle to the header; verify toggle works by keyboard
- [ ] 3.5 Announce lane moves via `aria-live` and disable card transitions under reduced motion; verify a test with emulated reduced motion finds no animation and one announcement

## 4. Accessibility and strings

- [ ] 4.1 Move lane names and labels to `web/src/i18n/en.json`; verify no literal strings remain
- [ ] 4.2 Run axe on the board in light and dark themes; verify no serious or critical issues

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test`, `pnpm --dir web build`, and the golden parity test in both languages; verify counts and pass/fail are recorded in the Review group
- [ ] 5.2 Stage 4: write and run `web/e2e/specs/add-change-board.spec.ts` against `specwave demo` (or a recorded four-lane session via `specwave replay`) on 127.0.0.1 with a scratch store dir, one `test()` per browser-visible scenario titled `change-board › <scenario>` with WHEN/THEN as `test.step()`, full-page screenshot per step, video and trace retain-on-failure, axe per view, light and dark theme, a reduced-motion run, 1280 and 400 (new layout), every non-loopback request blocked and logged so any logged request fails; HTML report in `<scratchpad>/add-change-board-e2e/report/` with `open: never`; list unreachable scenarios as `not in e2e` with their component tests; verify the report path and results table are given to the user
- [ ] 5.3 E2E regression: grep `web/e2e/specs/` for `ChangeBoard`, `ChangeSwitcher`, the header toggle `data-testid`, and `StagePipeline` (crew view entry), run only matching titles with `--grep`; verify matches are listed here or recorded as `e2e regression: none open the view`

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §6 projection `Change` (`Status`) and §12 frontend tree and bullets (`ChangeCard.tsx`, `state/lanes.ts`, two views of one page); verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Update `.claude/skills/specwave-event-model/SKILL.md` projection fields; verify with `git diff .claude/skills`
- [ ] 6.3 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md, openspec/ROADMAP.md and `.claude/skills/specwave-*`; verify its report lists each file as touched or "no drift"
- [ ] 6.4 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` (acceptance against every delta spec scenario) and `specwave-security-reviewer` (SEC-09 text rendering, additive schema with older logs still replaying); verify both return ship and the reviewer ends with `VERDICT: pass`
- [ ] 7.2 Record each loop round: findings, owning role, what was rerun, what was reused; verify one line per round or "no loop"
- [ ] 7.3 Write `add-change-board-commit.txt` then `PR-<nn>-add-change-board.md` in the session scratchpad per `operations.apply.guidance` and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters

## Workflow follow-up

- `specwave-docs-keeper` archive sweep against the final state; tick a Review line if it amends anything.
- `openspec validate add-change-board --strict`, then archive; check the main spec Purpose has no TBD and mark ROADMAP row 21 archived with the date.
- Cleanup: stop servers this change started by PID, remove scratch store dirs and e2e output, keep the PR body and commit message; add one ticked Review line naming what was removed.
