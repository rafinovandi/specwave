# Tasks

## 1. Risk and gates

- Risk level: **moderate** — ordinary behaviour change in the web UI; reads the projection, no projection, hook, or auth code changes.
- Roles: stage 1 `specwave-frontend`; stage 2 skipped; stage 3 skipped; stage 4 `specwave-qa-engineer` (Playwright against `specwave demo`); docs `specwave-docs-keeper`; stage 5 `specwave-qa-engineer`.
- Skipped: stage 2 — no harness payload or OpenSpec output read; stage 3 — no golden, parity, load, or fan-out fixture work beyond the component fixtures stage 1 owns.
- Skills: `specwave-invariants`, `specwave-design-system`, `specwave-event-model`, `frontend-design`.
- [ ] 1.1 Run preflight: `git status --short --branch` on branch `change/add-message-stream`, Depends on changes archived or accepted in flight, `openspec validate add-message-stream --strict`, `node`/`pnpm` present, `lsof -i :4777` free, scratch `store.dir` in the session scratchpad; verify each item has a recorded result under this group

## 2. Message list

- [ ] 2.1 Implement `MessageStream.tsx` filtering by selected change, newest first, capped at 150 items; verify a 200-message fixture renders 150 elements in order
- [ ] 2.2 Render kind as word + icon with `--kind-*` tokens, sender, receiver, time, relay `via`; verify component test for each of the six kinds
- [ ] 2.3 Render body as text with a truncated marker; verify tests for markup-in-body and truncated body
- [ ] 2.4 Make items focusable in order with arrow-key movement; verify a keyboard-only test reaches every rendered item

## 3. Hand-off animation

- [ ] 3.1 Implement `handoffQueue.ts` FIFO capped at 20 pending items; verify unit tests for ordering and cap
- [ ] 3.2 Implement `HandoffSpark.tsx` using wire geometry from the canvas context and the Web Animations API; verify a test that two same-frame messages play sequentially
- [ ] 3.3 Replay a message's hand-off on click or Enter; verify keyboard test triggers the queue
- [ ] 3.4 Skip motion under `prefers-reduced-motion` and announce via `aria-live`; verify a test with emulated reduced motion shows no animation and an announcement

## 4. Accessibility and strings

- [ ] 4.1 Move user-visible strings to `web/src/i18n/en.json`; verify no literal strings remain in the components
- [ ] 4.2 Run axe on the stream in light and dark themes; verify no serious or critical issues

## 5. Tests

- [ ] 5.1 Run the moderate scope only: the web test files for `MessageStream`, `handoffQueue`, `HandoffSpark` plus any test importing them (found with `grep -rl "MessageStream\|handoffQueue\|HandoffSpark" web/src web/test`), then `pnpm --dir web build`; verify counts are recorded in the Review group
- [ ] 5.2 Stage 4: write and run `web/e2e/specs/add-message-stream.spec.ts` against `specwave demo` on 127.0.0.1 with a scratch store dir, one `test()` per browser-visible scenario titled `message-stream › <scenario>` with WHEN/THEN as `test.step()`, full-page screenshot per step, video and trace retain-on-failure, axe per view, light and dark theme, a reduced-motion run, 1280 and 400 (new list layout), every non-loopback request blocked and logged so any logged request fails; HTML report in `<scratchpad>/add-message-stream-e2e/report/` with `open: never`; list `message-stream › 200 messages` as `not in e2e` if the demo has fewer messages, with its component test; verify the report path and results table are given to the user
- [ ] 5.3 E2E regression: grep `web/e2e/specs/` for `MessageStream`, `CrewCanvas`, and the stream `data-testid` (the spark draws over the canvas), run only matching titles with `--grep`; verify matches are listed here or recorded as `e2e regression: none open the view`

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §12 frontend tree (`HandoffSpark.tsx`, `state/handoffQueue.ts`) and the Motion bullet (pending cap 20); verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md, openspec/ROADMAP.md and `.claude/skills/specwave-*`; verify its report lists each file as touched or "no drift"
- [ ] 6.3 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` checks acceptance and test evidence against every delta spec scenario; verify it returns ship
- [ ] 7.2 Record each loop round: findings, owning role, what was rerun, what was reused; verify one line per round or "no loop"
- [ ] 7.3 Write `add-message-stream-commit.txt` then `PR-<nn>-add-message-stream.md` in the session scratchpad per `operations.apply.guidance` and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters

## Workflow follow-up

- `specwave-docs-keeper` archive sweep against the final state; tick a Review line if it amends anything.
- `openspec validate add-message-stream --strict`, then archive; check the main spec Purpose has no TBD and mark ROADMAP row 17 archived with the date.
- Cleanup: stop servers this change started by PID, remove scratch store dirs and e2e output, keep the PR body and commit message; add one ticked Review line naming what was removed.
