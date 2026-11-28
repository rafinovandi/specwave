# Tasks

## 1. Risk and gates

- **Risk: moderate.** An ordinary behaviour change: a new driver and a read-only serve mode. It is not SEC-marked. The read-only rejection is checked by the qa gate.
- **Roles:**
  - Stage 1: `specwave-frontend` (driver, controls) and `specwave-go-backend` (replay command, read-only mode).
  - Stage 3: `specwave-qa-engineer` (golden parity, 100k fixture).
  - Stage 4: `specwave-qa-engineer` (Playwright).
  - Docs: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer`.
- **Skipped:**
  - Stage 2, because no new harness or OpenSpec field is read.
  - Security reviewer, because the risk is moderate and the change is not SEC.
- **Skills:** specwave-invariants, specwave-event-model, specwave-design-system, frontend-design, golang-patterns, golang-testing.
- [ ] 1.1 Preflight:
  - `git status --short --branch` on branch `change/add-session-replay`.
  - `add-ui-live-state` is archived, or the user accepts it as in flight.
  - `openspec validate add-session-replay --strict` passes.
  - `go`, `node` and `pnpm` are present.
  - `lsof -i :4777` is empty.
  - A scratch `store.dir` is set.

  Verify: results recorded under this task.
- [ ] 1.2 Get the user's decision on 409 for mutating routes in replay mode (proposal Impact, "Pending user decision") before task 4.1. Verify: answer recorded in proposal Impact.

## 2. Replay driver (`specwave-frontend`)

- [ ] 2.1 Implement `replay.ts` with a cursor, play/pause/step, speeds 1/2/4/8, and a 5 s gap cap. Verify: unit tests with a fake clock.
- [ ] 2.2 Implement scrub as reset-and-fold to the chosen timestamp. Verify: a test shows that scrubbing to t equals folding all events ≤ t.
- [ ] 2.3 Measure scrub on a 100k-event fixture. Verify: < 200 ms, or record that snapshots are needed.

## 3. Controls (`specwave-frontend`)

- [ ] 3.1 Build `ReplayControls.tsx` (play/pause, step, speed, scrubber) with keyboard support, word+icon playback state, and en/id strings. Verify: component tests for keyboard scrub and state words.
- [ ] 3.2 Hide approval, note, and pause actions in replay mode. Honour reduced motion and render replayed agent text as text nodes. Verify: component tests, including a markup fixture.

## 4. Replay command (`specwave-go-backend`)

- [ ] 4.1 Add `specwave replay <file> [--speed n]`, serving the file read-only on loopback. Mutating routes return 409 if approved in 1.2. Verify: CLI tests for a valid file, a missing file, and a rejected decision POST.

## 5. Tests (`specwave-qa-engineer`)

- [ ] 5.1 Check final-state parity for every golden session in `testdata/sessions` against the expected projection files, in TS and Go. Verify: parity test passes.
- [ ] 5.2 TEST SCOPE moderate: run `go test -race ./cmd/specwave/... ./internal/api/...`, plus `pnpm --dir web test` on the files that import `replay.ts` or `ReplayControls` (found by grep), plus the golden parity test. Verify: lists and counts recorded in the Review group.

## 6. Browser check (`specwave-qa-engineer`)

- [ ] 6.1 Write `web/e2e/specs/add-session-replay.spec.ts`. It runs against `specwave replay` of a golden session on `127.0.0.1`:
  - one `test()` per spec scenario, titled `session-replay › <scenario>`
  - replay at 8×, pause, scrub back, play to end
  - a screenshot after every step; video and trace retain-on-failure
  - axe; light and dark; a reduced-motion run
  - 1280, and 400 because the controls add a layout region
  - non-loopback requests blocked

  Verify: report at `<scratchpad>/add-session-replay-e2e/report/`, and the final DOM matches the live run.
- [ ] 6.2 E2E regression: grep `web/e2e/specs/` for views that replay mode re-renders (crew canvas, message stream, inbox), then run only the matching titles in replay mode. Verify: list recorded, or "e2e regression: none open the view".
- [ ] 6.3 Give the user the result table and report path. List CLI-only scenarios as `not in e2e: <reason>`. Verify: table shown.

## 7. Documentation (`specwave-docs-keeper`)

- [ ] 7.1 Check TRD §4.5 and §7.1 `specwave replay`. Add the read-only replay note to TRD §7.2 if approved. Verify: diff or "no drift".
- [ ] 7.2 Update ARCHITECTURE §8 (409 in replay mode) and §12 (replay driver), and add the read-only replay ADR row in §16. Verify: diff.
- [ ] 7.3 Run the docs-keeper sweep. Verify: sweep report.
- [ ] 7.4 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty.

## 8. Review

- [ ] 8.1 Stage 5 gate: `specwave-qa-engineer` returns ship against the delta spec scenarios and e2e evidence. Verify: verdict recorded here.
- [ ] 8.2 Record each loop round, or "no loop". Verify: lines present.
- [ ] 8.3 Write `add-session-replay-commit.txt` and `PR-<nn>-add-session-replay.md` in the scratchpad and show both raw. Verify: both shown; nothing committed.

## Workflow follow-up

- Run the docs-keeper sweep, then `openspec validate add-session-replay --strict`, then archive.
- After archive, confirm the main spec Purpose and mark the ROADMAP row archived.
- Clean up only this change's worktree, replay servers, and e2e output.
