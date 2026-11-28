# Tasks

## 1. Risk and gates

- Risk level: **moderate** — ordinary behaviour change in the web UI; reads the projection, changes no projection, hook, or auth code.
- Roles: stage 1 `specwave-frontend`; stage 2 skipped; stage 3 skipped; stage 4 `specwave-qa-engineer` (Playwright against `specwave demo`); docs `specwave-docs-keeper`; stage 5 `specwave-qa-engineer`.
- Skipped: stage 2 — no harness payload or OpenSpec output read; stage 3 — no golden, parity, load, or fan-out fixture work beyond the component fixtures stage 1 owns.
- Skills: `specwave-invariants`, `specwave-design-system`, `specwave-event-model`, `frontend-design`.
- [ ] 1.1 Run preflight: `git status --short --branch` on branch `change/add-crew-canvas`, Depends on changes archived or accepted in flight, `openspec validate add-crew-canvas --strict`, `node`/`pnpm` present, `lsof -i :4777` free, scratch `store.dir` in the session scratchpad; verify each item has a recorded result under this group

## 2. Shared status and meter primitives

- [ ] 2.1 Implement `StatusBadge.tsx` with word + distinct icon per status (queued, running, blocked, done, failed, paused) using `--status-*` tokens; verify component test renders the word for every status
- [ ] 2.2 Implement pure `meterLevel(peak, window)` returning `ok | warning | critical | unknown`; verify unit tests at 79%, 80%, 94%, 95%, and unknown window
- [ ] 2.3 Implement `ContextMeter.tsx` labelled "peak context", hidden when no data; verify tests for warning word, missing denominator, and hidden state

## 3. Cards and canvas

- [ ] 3.1 Implement `AgentCard.tsx` with type, model, status badge, activity (text node), run count; verify a test that markup in activity renders literally
- [ ] 3.2 Implement `CrewCanvas.tsx` tree layout grouped by change with an "Unassigned" group; verify a six-way fan-out fixture renders seven cards in the right hierarchy
- [ ] 3.3 Draw SVG wires from measured card positions, dashed for inferred/unknown parents, recomputed per frame on layout changes; verify a test checks the dashed attribute for inferred links
- [ ] 3.4 Add tree keyboard navigation (arrows, Home/End, Enter); verify a keyboard-only test reaches every card
- [ ] 3.5 Disable card and wire transitions under `prefers-reduced-motion: reduce`; verify a test with emulated reduced motion finds no running animations

## 4. Detail panel

- [ ] 4.1 Implement `AgentDetail.tsx` with role, parent (with inferred label), timing, tasks, token usage, last messages; verify component test against a fixture agent
- [ ] 4.2 Add focus management: Enter opens and focuses the panel, Escape closes and restores focus; verify keyboard test

## 5. Accessibility and strings

- [ ] 5.1 Move all user-visible strings to `web/src/i18n/en.json`; verify no literal strings remain in the components
- [ ] 5.2 Run axe against the canvas with the demo fixture in light and dark themes; verify no serious or critical issues
- [ ] 5.3 Render 50 agents from a synthetic fixture and verify layout updates stay under one frame budget in a performance test

## 6. Tests

- [ ] 6.1 Run the moderate scope only: the web test files for `StatusBadge`, `meterLevel`, `ContextMeter`, `AgentCard`, `CrewCanvas`, `AgentDetail` plus any `web/src` test that imports them (found with `grep -rl "StatusBadge\|AgentCard\|CrewCanvas\|ContextMeter\|AgentDetail" web/src web/test`), then `pnpm --dir web build`; verify counts are recorded in the Review group
- [ ] 6.2 Stage 4: write and run `web/e2e/specs/add-crew-canvas.spec.ts` against `specwave demo` on 127.0.0.1 with a scratch store dir, one `test()` per browser-visible scenario titled `crew-canvas › <scenario>` with WHEN/THEN as `test.step()`, full-page screenshot per step, video and trace retain-on-failure, axe per view, light and dark theme, a reduced-motion run, 1280 and 400 (layout changes), every non-loopback request blocked and logged so any logged request fails; HTML report in `<scratchpad>/add-crew-canvas-e2e/report/` with `open: never`; list scenarios the demo cannot reach (e.g. `Window unknown` if the demo has no such model) as `not in e2e` with their component test; verify the report path and results table are given to the user
- [ ] 6.3 E2E regression: grep `web/e2e/specs/` for `CrewCanvas`, `AgentCard`, and the canvas `data-testid`, run only matching titles with `--grep`; verify matches are listed here or recorded as `e2e regression: none open the view`

## 7. Documentation

- [ ] 7.1 Update ARCHITECTURE §12 frontend tree (`AgentDetail.tsx`, `ContextMeter.tsx`) and the layout bullet (tree semantics); verify with `git diff docs/ARCHITECTURE.md`
- [ ] 7.2 Update `.claude/skills/specwave-design-system/SKILL.md` with the `paused` badge and meter levels; verify with `git diff .claude/skills`
- [ ] 7.3 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md, openspec/ROADMAP.md and `.claude/skills/specwave-*`; verify its report lists each file as touched or "no drift"
- [ ] 7.4 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 8. Review

- [ ] 8.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` checks acceptance and test evidence against every delta spec scenario; verify it returns ship
- [ ] 8.2 Record each loop round: findings, owning role, what was rerun, what was reused; verify one line per round or "no loop"
- [ ] 8.3 Write `add-crew-canvas-commit.txt` then `PR-<nn>-add-crew-canvas.md` in the session scratchpad per `operations.apply.guidance` and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters

## Workflow follow-up

- `specwave-docs-keeper` archive sweep against the final state; tick a Review line if it amends anything.
- `openspec validate add-crew-canvas --strict`, then archive; check the main spec Purpose has no TBD and mark ROADMAP row 16 archived with the date.
- Cleanup: stop servers this change started by PID, remove scratch store dirs and e2e output, keep the PR body and commit message; add one ticked Review line naming what was removed.
