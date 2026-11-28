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
- [ ] 1.1 Preflight:
  - `git status --short --branch` on branch `change/add-steer-composer-ui`.
  - `add-crew-canvas`, `add-steering-queue` and `add-soft-pause` are archived, or the user accepts them as in flight.
  - `openspec validate add-steer-composer-ui --strict` passes.
  - `node` and `pnpm` are present.
  - `lsof -i :4777` is empty.
  - A scratch `store.dir` is set.

  Verify: results recorded under this task.

## 2. Store (`specwave-frontend`)

- [ ] 2.1 Fold `steer.*`, `agent.pause` and `agent.resume` into the TS store, matching the Go projector. Verify: reducer parity on the shared golden sessions.

## 3. Composer (`specwave-frontend`)

- [ ] 3.1 Build `SteerComposer.tsx`: a note box limited to 2,000 characters, a character count, and a submit that posts the verbatim text with the token. Verify: a component test asserts the posted body equals the typed text.
- [ ] 3.2 Add the note list with Queued/Delivered/Expired/Withdrawn states, each as word+icon, and a Withdraw action for queued notes that handles 409. Verify: one component test per state.
- [ ] 3.3 Add the Pause/Resume toggle and the expired-pause notice. Verify: a component test fed `agent.resume` with `reason: expired`.
- [ ] 3.4 Add the disabled states:
  - steering flag off
  - server disconnected
  - agent has ended

  Each shows explanatory text. Also add the relay-mode label. Verify: a component test for each.
- [ ] 3.5 Announce expired notes through `aria-live`, and add Resend to orchestrator, which only pre-fills the composer. Verify: a test that no request is sent before submit.

## 4. Card, safety, i18n, accessibility (`specwave-frontend`)

- [ ] 4.1 Show the queued-note count and a Paused badge on `AgentCard`. Verify: component test.
- [ ] 4.2 Render note and agent text as text nodes. Verify: a test with a markup fixture creates no element.
- [ ] 4.3 Keyboard operation with visible focus, plus reduced-motion handling: no transitions, and changes announced through the live region. Verify: keyboard and reduced-motion component tests.
- [ ] 4.4 Add strings to `i18n/en.json` and `i18n/id.json`. Verify: both locales render.

## 5. Tests (`specwave-frontend`)

- [ ] 5.1 TEST SCOPE moderate. Run `pnpm --dir web test` on the files that import `SteerComposer`, `AgentCard` or the notes/paused slices (found with `grep -rl` over `web/src`), plus the golden parity test in Go and TS. Verify: file list and counts recorded in the Review group.

## 6. Browser check (`specwave-qa-engineer`)

- [ ] 6.1 Write `web/e2e/specs/add-steer-composer-ui.spec.ts`. Run it against a recorded session served by `specwave replay` with steering events, and against a fake-harness server with `interaction.steer: true`, both on `127.0.0.1`.
  - One `test()` per spec scenario, titled `steer-composer › <scenario>`.
  - Each WHEN/THEN is a `test.step()`.
  - A screenshot after every step.
  - Video and trace on retain-on-failure.
  - An axe scan.
  - Light and dark themes, plus a reduced-motion run.
  - Viewport 1280, and 400 because the panel layout changes.
  - Non-loopback requests are blocked.

  Verify: report at `<scratchpad>/add-steer-composer-ui-e2e/report/`.
- [ ] 6.2 E2E regression. Grep `web/e2e/specs/` for `AgentCard`, `SteerComposer` and the detail-panel data-testids, then run only the matching titles. Verify: list recorded, or "e2e regression: none open the view".
- [ ] 6.3 Give the user the result table and the report path. List scenarios the browser cannot reach as `not in e2e: <reason>`. Verify: table shown.

## 7. Documentation (`specwave-docs-keeper`)

- [ ] 7.1 Amend TRD §4.4 step 4 to match ARCHITECTURE §7.5/§15: an expired note is surfaced and the user may resend it to the orchestrator after confirming (SEC-11). Verify: `git diff docs/TRD.md` shows the amended step.
- [ ] 7.2 Check that ARCHITECTURE §12 lists `SteerComposer.tsx`. Verify: diff or "no drift".
- [ ] 7.3 Run the docs-keeper sweep over `docs/`, `README.md`, `CLAUDE.md` and `.claude/skills/specwave-*`. Verify: sweep report.
- [ ] 7.4 Check that `git diff --stat -- assets/logo docs/LOGO.md` is empty.

## 8. Review

- [ ] 8.1 Stage 5 gate. `specwave-qa-engineer` returns ship against the delta spec scenarios, including SEC-11 (no auto-send, no composed text). Verify: verdict recorded here.
- [ ] 8.2 Record each loop round with what was rerun and what was reused, or "no loop". Verify: lines present.
- [ ] 8.3 Write `add-steer-composer-ui-commit.txt` and `PR-<nn>-add-steer-composer-ui.md` in the scratchpad and show both raw. Verify: both shown, nothing committed.

## Workflow follow-up

- Run the docs-keeper sweep, then `openspec validate add-steer-composer-ui --strict`, then archive.
- After archive, confirm the main spec has a Purpose and mark the ROADMAP row archived.
- Clean up only this change's worktree, servers and e2e output.
