# Tasks

## 1. Risk and gates

- Risk: **high**. This change adds steering and new hook responses on `PreToolUse`, `PostToolUse`, and `SubagentStop` (SEC-marked in ROADMAP).
- Roles:
  - Stage 1: `specwave-go-backend` (steer, api, project, config) and `specwave-harness-adapter` (response rendering, fixtures).
  - Stage 2: `specwave-harness-adapter` contract check.
  - Stage 3: `specwave-qa-engineer` (fake harness, golden sessions, load test).
  - Stage 4: `specwave-qa-engineer` hook-response seam check.
  - Docs: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- Skipped: Stage 4 Playwright, because this change has no browser surface (the composer is `add-steer-composer-ui`).
- Skills: specwave-invariants, specwave-hook-contract, specwave-event-model, golang-patterns, golang-pro, golang-testing.
- [ ] 1.1 Preflight:
  - `git status --short --branch` on branch `change/add-steering-queue`.
  - `spike-hook-response-scope`, `add-hook-ingest`, and `add-api-auth-guard` are archived, or the user accepts them as in flight.
  - `openspec validate add-steering-queue --strict` passes.
  - `go version` reports ≥ 1.23.
  - `lsof -i :4777` is empty.
  - A scratch `store.dir` is set.

  Verify: results recorded under this task.
- [ ] 1.2 Read the recorded outcome of `spike-hook-response-scope` (RESEARCH.md §5.8 and §9, TRD R7). Get the user's decision on the new `steer.delivery` key (proposal Impact, "Pending user decision"). Verify: the outcome and the decision are recorded in proposal Impact.

## 2. Queue (`specwave-go-backend`)

- [ ] 2.1 Implement the `internal/steer` per-agent FIFO with queue, pop-oldest, withdraw, expire-all, and the `stopBlocked` flag. Verify: unit tests, including concurrent stop hooks blocking at most once.
- [ ] 2.2 Define the envelope constant `Note from the user, sent through Specwave:`. Verify: a test that the delivered text equals envelope + newline + the verbatim note.
- [ ] 2.3 Set the delivery mode from task 1.2:
  - If approved: add the `steer.delivery` key with the spike-derived default.
  - Otherwise: hard-wire the spike-derived mode with no config key.

  Verify: a config test, and the chosen default is cited in the `internal/steer` package doc.

## 3. API (`specwave-go-backend`)

- [ ] 3.1 Add the notes routes behind the token guard and `interaction.steer`:
  - `POST /v1/agents/{id}/notes`: 201/400/401/403/409
  - `DELETE /v1/agents/{id}/notes/{note_id}`: 204/401/403/409

  Verify: one contract test per status.
- [ ] 3.2 Emit `steer.queued` and `steer.withdrawn` events. Verify: golden session in `testdata/sessions`.
- [ ] 3.3 Confirm no hook payload can enqueue a note. Verify: a test posts a note-shaped hook payload and asserts the queue is still empty.

## 4. Delivery on hooks (`specwave-go-backend` with `specwave-harness-adapter`)

- [ ] 4.1 On `PreToolUse`/`PostToolUse`, look up the target (direct or relay mode), render `additionalContext` through the adapter, and emit `steer.delivered`. Verify: integration test with a fake harness for both modes.
- [ ] 4.2 On `SubagentStop`, render `decision: "block"` with `reason` once per agent, then `{}`. Verify: integration test of two consecutive stops.
- [ ] 4.3 When an agent ends, expire its remaining notes with `steer.expired`. Verify: projector golden test shows the `expired` state.
- [ ] 4.4 Add a test that scans every steering response for `updatedInput`, `"allow"`, and `"continue": false`. Verify: it fails on any match and runs in `go test ./...`.

## 5. Projection (`specwave-go-backend`, TS reducer by `specwave-frontend`)

- [ ] 5.1 Project notes on `Agent.Notes` with states queued, delivered (with time), expired, and withdrawn. Update the TS reducer when `web/` exists. Verify: the golden parity test passes in Go and TS.

## 6. Tests (`specwave-qa-engineer`)

- [ ] 6.1 TEST SCOPE high: run each of these on the branch and record the counts in the Review group:
  - `go vet ./...`
  - `go test -race ./...`
  - `pnpm --dir web test`, when `web/` exists
  - the golden parity test in Go and TS
- [ ] 6.2 The hook path moved, so run the NFR-01 load test at 200 events/s with steering enabled and notes queued for 50 agents. Verify: p99 < 20 ms.
- [ ] 6.3 Fail-open checks:
  - server down
  - malformed hook JSON
  - full queue
  - steering flag off

  Verify: the fake harness never sees a non-2xx response, a non-JSON non-empty body, or steering content while the flag is off.

## 7. Contract and seam check

- [ ] 7.1 Stage 2 (`specwave-harness-adapter`): confirm the `agent_id` and `hook_event_name` fields used exist in fixtures for `PreToolUse`, `PostToolUse`, and `SubagentStop`. Confirm every response matches the specwave-hook-contract table. Verify: checklist in the Review group.
- [ ] 7.2 Stage 4 (`specwave-qa-engineer`): exercise delivery against the fake harness on `127.0.0.1`. Record what was executed versus what was read. Verify: report attached to the Review group.

## 8. Documentation (`specwave-docs-keeper`)

- [ ] 8.1 Update ARCHITECTURE §7.5: delivery mode chosen, open point R7 resolved. Check §8 Steering against the contract tests. Verify: diff.
- [ ] 8.2 Update TRD §7.3 with `steer.delivery` if approved. Update TRD §13 R7 with the resolution and check §5.8. Verify: diff.
- [ ] 8.3 Update the ADR-012 status in ARCHITECTURE §16, and add the delivery-mode ADR row. Verify: `grep -n "ADR-012" docs/ARCHITECTURE.md`.
- [ ] 8.4 Confirm RESEARCH.md §5.8 and §9 carry the spike result with a **[verified]** tag. Verify: grep.
- [ ] 8.5 Update the CLAUDE.md steering line and `.claude/skills/specwave-hook-contract` open points. Update the steering line in `.claude/skills/specwave-invariants`. Verify: diff.
- [ ] 8.6 Run the docs-keeper sweep over `docs/`, `README.md`, `CLAUDE.md`, and `.claude/skills/specwave-*`. Verify: sweep report.
- [ ] 8.7 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty.

## 9. Review

- [ ] 9.1 Stage 5 gate: `specwave-qa-engineer` returns ship against the delta spec scenarios. Verify: verdict recorded here.
- [ ] 9.2 Stage 5 gate: `specwave-security-reviewer` returns `VERDICT: pass` for SEC-11, SEC-12, FR-6D, ADR-012, and the hook-response rules. Verify: verdict recorded here.
- [ ] 9.3 Record each loop round with what was rerun and what was reused, or "no loop". Verify: lines present.
- [ ] 9.4 Write `add-steering-queue-commit.txt` and `PR-<nn>-add-steering-queue.md` in the scratchpad and show both raw. Verify: both files shown; nothing is committed.

## Workflow follow-up

- Archive after the security reviewer passes: run the docs-keeper sweep, then `openspec validate add-steering-queue --strict`, then archive.
- After archive, confirm the main spec Purpose and mark the ROADMAP row archived.
- Clean up only this change's worktree, servers, and scratch files.
