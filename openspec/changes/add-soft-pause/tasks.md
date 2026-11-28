# Tasks

## 1. Risk and gates

- Risk: **high**. This change adds pause and a new `PreToolUse` deny response (SEC-marked in ROADMAP).
- Roles:
  - Stage 1: `specwave-go-backend` (steer, api, project) and `specwave-harness-adapter` (deny rendering).
  - Stage 2: `specwave-harness-adapter` contract check.
  - Stage 3: `specwave-qa-engineer` (fake harness, golden session).
  - Stage 4: `specwave-qa-engineer` seam check.
  - Docs: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- Skipped: Stage 4 Playwright, because this change has no browser surface (the toggle is `add-steer-composer-ui`).
- Skills: specwave-invariants, specwave-hook-contract, specwave-event-model, golang-patterns, golang-testing.
- [ ] 1.1 Preflight:
  - `git status --short --branch` on branch `change/add-soft-pause`.
  - `add-steering-queue` is archived, or the user accepts it as in flight.
  - `openspec validate add-soft-pause --strict` passes.
  - `go version` reports ≥ 1.23.
  - `lsof -i :4777` is empty.
  - A scratch `store.dir` is set.

  Verify: results recorded under this task.

## 2. Pause state (`specwave-go-backend`)

- [ ] 2.1 Add per-agent pause flags with an expiry to `internal/steer`. Add an expiry ticker that emits `agent.resume` with `reason: expired`. Verify: unit tests with a fake clock at 599 s and at 600 s.

## 3. API and hooks (`specwave-go-backend` with `specwave-harness-adapter`)

- [ ] 3.1 Add `PUT`/`DELETE /v1/agents/{id}/pause` (204/401/403/409) behind the token guard and `interaction.steer`. Verify: contract tests.
- [ ] 3.2 Answer a paused agent's `PreToolUse` with the fixed deny reason through the adapter, before the note lookup. Verify: an integration test shows a queued note stays queued while the agent is paused.
- [ ] 3.3 Extend the steering response audit test to pause responses. Verify: no `updatedInput`, `"allow"`, or `"continue": false` appears.

## 4. Projection (`specwave-go-backend`, TS reducer by `specwave-frontend`)

- [ ] 4.1 Project `Agent.Paused` from `agent.pause`/`agent.resume`, clearing it on a new server start. Update the TS reducer when `web/` exists. Verify: a golden session covering a user resume and an expiry passes parity in Go and TS.

## 5. Tests (`specwave-qa-engineer`)

- [ ] 5.1 TEST SCOPE high: run each of these on the branch and record the counts in the Review group:
  - `go vet ./...`
  - `go test -race ./...`
  - `pnpm --dir web test`, when `web/` exists
  - the golden parity test
- [ ] 5.2 The hook path moved, so run the NFR-01 load test at 200 events/s with 10 paused agents. Verify: p99 < 20 ms.
- [ ] 5.3 Fail-open checks:
  - server down while paused (the agent continues on restart)
  - malformed JSON
  - full queue

  Verify: no non-2xx response and no non-JSON body.

## 6. Contract and seam check

- [ ] 6.1 Stage 2 (`specwave-harness-adapter`): confirm the deny shape matches the specwave-hook-contract table and the recorded `PreToolUse` fixture. Verify: checklist in the Review group.
- [ ] 6.2 Stage 4 (`specwave-qa-engineer`): exercise pause, deny, resume, and expiry against the fake harness on `127.0.0.1`. Verify: report attached to the Review group.

## 7. Documentation (`specwave-docs-keeper`)

- [ ] 7.1 Check these against the contract tests:
  - ARCHITECTURE §7.5 pause rule
  - ARCHITECTURE §8 pause routes
  - ARCHITECTURE §15 forgotten-pause row
  - TRD FR-6C
  - TRD §7.3 `interaction.pause_max_seconds`

  Verify: diff or "no drift".
- [ ] 7.2 Check the pause shape in `.claude/skills/specwave-hook-contract`. Verify: diff or "no drift".
- [ ] 7.3 Run the docs-keeper sweep over `docs/`, `README.md`, `CLAUDE.md`, and `.claude/skills/specwave-*`. Verify: sweep report.
- [ ] 7.4 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty.

## 8. Review

- [ ] 8.1 Stage 5 gate: `specwave-qa-engineer` returns ship against the delta spec scenarios. Verify: verdict recorded here.
- [ ] 8.2 Stage 5 gate: `specwave-security-reviewer` returns `VERDICT: pass` for SEC-12, FR-6D, and ADR-013. Verify: verdict recorded here.
- [ ] 8.3 Record each loop round with what was rerun and what was reused, or "no loop". Verify: lines present.
- [ ] 8.4 Write `add-soft-pause-commit.txt` and `PR-<nn>-add-soft-pause.md` in the scratchpad and show both raw. Verify: both files shown; nothing is committed.

## Workflow follow-up

- Archive after the security reviewer passes: run the docs-keeper sweep, then `openspec validate add-soft-pause --strict`, then archive.
- After archive, confirm the main spec Purpose and mark the ROADMAP row archived.
- Clean up only this change's worktree, servers, and scratch files.
