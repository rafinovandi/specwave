# Tasks

## 1. Risk and gates

- Risk: **moderate** — an ordinary UI behaviour change in one view. The decision route and broker are SEC-reviewed in `add-approval-broker`.
- Roles:
  - Stage 1: `specwave-frontend`.
  - Stage 3: `specwave-qa-engineer`, for the parity golden only if the store changes.
  - Stage 4: `specwave-qa-engineer` Playwright + axe.
  - Docs: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer`.
- Skipped:
  - Stage 2: the change reads no new harness payload or OpenSpec field.
  - Security reviewer: the change is not SEC and its risk is moderate.
- Skills: specwave-invariants, specwave-design-system, specwave-event-model, frontend-design.
- [ ] 1.1 Preflight:
  - `git status --short --branch` on branch `change/add-approval-inbox-ui`.
  - `add-ui-live-state` and `add-approval-broker` are archived, or the user accepts them as in flight.
  - `openspec validate add-approval-inbox-ui --strict` passes.
  - `node` and `pnpm` are present.
  - `lsof -i :4777` is empty.
  - A scratch `store.dir` is set.

  Verify: results recorded under this task.

## 2. Inbox component (`specwave-frontend`)

- [ ] 2.1 Build `ApprovalInbox.tsx`. It renders pending requests from the store with tool, command, agent, and change, plus a shared 1 s age ticker. Verify: component test with a fixture state of two requests.
- [ ] 2.2 Add Approve and Deny.
  - Deny takes an inline reason of up to 2,000 chars.
  - Both post with the bearer token and are disabled while the request is in flight.

  Verify: component tests for the allow body, the deny-with-message body, and 409 handling.
- [ ] 2.3 Add a collapsed decided list showing outcome, by, and duration, including `expired`. Verify: component test fed `approval.decision` events.

## 3. Safety and accessibility (`specwave-frontend`)

- [ ] 3.1 Render all agent text as text nodes. Verify: a test with an HTML-injection fixture produces no extra elements.
- [ ] 3.2 Keyboard flow:
  - visible focus
  - focus hand-off after a decision
  - word+icon status through `StatusBadge`

  Verify: keyboard component test and a test that the status stays readable without colour.
- [ ] 3.3 Reduced motion: cards appear without transition, and the `aria-live` region announces new requests. Verify: component test with `prefers-reduced-motion: reduce`.
- [ ] 3.4 Add inbox strings to `i18n/en.json` and `i18n/id.json`. Verify: both locales render in the component test.

## 4. Tests (`specwave-frontend`)

- [ ] 4.1 TEST SCOPE moderate: run `pnpm --dir web test` limited to the files that import `ApprovalInbox`, `StatusBadge`, or the requests slice (found by `grep -rl` over `web/src`). If the reducer moved, also run the golden parity test. Verify: file list and counts recorded in the Review group.

## 5. Browser check (`specwave-qa-engineer`)

- [ ] 5.1 Write `web/e2e/specs/add-approval-inbox-ui.spec.ts` against `specwave demo` (or a recorded session served by `specwave replay`) on `127.0.0.1` with a scratch store dir.
  - One `test()` per spec scenario, titled `approval-inbox › <scenario>`, with WHEN/THEN as `test.step()`.
  - A full-page screenshot after every step.
  - Video and trace on retain-on-failure.
  - An axe scan with no serious issues.
  - Light and dark themes, plus a reduced-motion run.
  - Viewport 1280 always; 400 because the inbox adds a layout region.
  - Non-loopback requests blocked and logged; any logged request fails the run.

  Verify: HTML report at `<scratchpad>/add-approval-inbox-ui-e2e/report/`.
- [ ] 5.2 E2E regression: grep `web/e2e/specs/` for `ApprovalInbox`, the inbox route, and its data-testids. Run only the matching titles with `--grep`. Verify: list recorded, or "e2e regression: none open the view".
- [ ] 5.3 Give the user the result table and the report path. List scenarios the browser cannot reach as `not in e2e: <reason>`, each with the test that covers it. Verify: table shown.

## 6. Documentation (`specwave-docs-keeper`)

- [ ] 6.1 Check ARCHITECTURE §12 lists `ApprovalInbox.tsx`, and `.claude/skills/specwave-design-system` status vocabulary matches the words used. Verify: diff or "no drift".
- [ ] 6.2 Run the docs-keeper sweep over `docs/`, `README.md`, `CLAUDE.md`, and `.claude/skills/specwave-*`. Verify: sweep report.
- [ ] 6.3 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty.

## 7. Review

- [ ] 7.1 Stage 5 gate: `specwave-qa-engineer` returns ship against the delta spec scenarios and the e2e evidence. Verify: verdict recorded here.
- [ ] 7.2 Record each loop round with what was rerun and what was reused, or "no loop". Verify: lines present.
- [ ] 7.3 Write `add-approval-inbox-ui-commit.txt` and `PR-<nn>-add-approval-inbox-ui.md` in the scratchpad and show both raw. Verify: both files shown; nothing is committed.

## Workflow follow-up

- Run the docs-keeper sweep, then `openspec validate add-approval-inbox-ui --strict`, then archive.
- After archive, confirm the main spec Purpose and mark the ROADMAP row archived.
- Clean up only this change's worktree, servers, and e2e output.
