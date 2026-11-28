# Tasks

## 1. Risk and gates

- Risk: **high**. This change adds the approval broker and a new hook response path for `PermissionRequest` (SEC-marked in ROADMAP).
- Roles:
  - Stage 1: `specwave-go-backend` (approval, api, project, config) and `specwave-harness-adapter` (`internal/adapter/claudecode`, fixtures).
  - Stage 2: `specwave-harness-adapter` contract check.
  - Stage 3: `specwave-qa-engineer` (fake-harness suite, golden sessions, load test).
  - Stage 4: `specwave-qa-engineer` hook-response seam check.
  - Docs: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- Skipped: Stage 4 Playwright, because this change has no browser surface (the inbox UI is `add-approval-inbox-ui`).
- Skills: specwave-invariants, specwave-hook-contract, specwave-event-model, golang-patterns, golang-pro, golang-testing.
- [ ] 1.1 Preflight:
  - `git status --short --branch` on branch `change/add-approval-broker`.
  - Check ROADMAP: `add-hook-ingest`, `add-api-auth-guard`, and `add-state-stream-api` are archived, or the user accepts them as in flight.
  - `openspec validate add-approval-broker --strict` passes.
  - `go version` reports ≥ 1.23.
  - `lsof -i :4777` is empty.
  - A scratch `store.dir` is set in the session scratchpad.
  - Verify: each result is recorded as a line under this task.
- [x] 1.2 Get the user's decision on the `approval.hold_seconds` rule. Verify: the answer is recorded in proposal Impact — Decided by the user 2026-11-28: values above 140 s are rejected at start by `add-config-loading`; no clamp.

## 2. Broker core (`specwave-go-backend`)

- [ ] 2.1 Implement the `internal/approval` request registry. States: pending, decided, expired, released. Resolve uses compare-and-set. Verify: unit tests for concurrent resolve (one winner; the others get a conflict).
- [ ] 2.2 Implement the hold loop. It selects on decision, timer, viewer-zero signal, request context, and shutdown. Verify: table tests show each non-decision path returns an empty-body result.
- [ ] 2.3 Read the hold window from validated config without re-clamping. Verify: a broker test with `hold_seconds: 140` holds 140 s, and grep shows no clamp code in `internal/approval/`.

## 3. Adapter rendering (`specwave-harness-adapter`)

- [ ] 3.1 Implement `Permission` and `Decision` in `internal/adapter/claudecode`, using recorded `PermissionRequest` fixtures under `testdata/hooks/claude-code/<version>/`. Verify: a golden test shows `decision` is an object for allow and for deny-with-message.
- [ ] 3.2 Add a response-audit test over every approval response. Verify the test fails if any of these appear:
  - `updatedInput`
  - `"continue": false`
  - any field other than `hookSpecificOutput.hookEventName` and `hookSpecificOutput.decision`
  - an allow/deny rendered without a decided request

## 4. HTTP wiring (`specwave-go-backend`)

- [ ] 4.1 Route `PermissionRequest` in the hook handler to the broker. When the hub viewer count is zero, return immediately. Verify: an integration test with no SSE client gets 200 with an empty body in under 20 ms.
- [ ] 4.2 Add `POST /v1/approvals/{id}/decision` behind the token guard, returning 200/401/404/409. Verify: one contract test per status.
- [ ] 4.3 Release all held requests on graceful shutdown. Verify: an integration test shows a held hook returns 200 empty before the process exits.

## 5. Events and projection (`specwave-go-backend`)

- [ ] 5.1 Emit `approval.request` and `approval.decision` (outcome, by, duration_ms) through the pipeline. Verify: a golden session in `testdata/sessions` covers approve, deny, expire, and release.
- [ ] 5.2 Project `Requests`. Set agent status `blocked` while a request is pending, and restore the prior status on resolve. Verify: projector golden test, plus the TS reducer updated by `specwave-frontend` if `web/` exists (parity test passes in both languages).

## 6. Tests (`specwave-qa-engineer`)

- [ ] 6.1 Fake-harness integration suite covering:
  - hold + approve
  - hold + deny with message
  - timeout
  - no viewer
  - last viewer disconnects
  - server restart mid-hold

  Verify: all pass in `go test -race ./internal/api/... ./internal/approval/...`.
- [ ] 6.2 TEST SCOPE high: run each of these on the branch and record the counts in the Review group:
  - `go vet ./...`
  - `go test -race ./...`
  - `pnpm --dir web test`, when `web/` exists
  - the golden parity test in Go and TS
- [ ] 6.3 The hook path moved, so run the NFR-01 load test: 200 events/s on `/v1/hooks/claude-code`, including `PermissionRequest` with no viewer. Verify: p99 < 20 ms.
- [ ] 6.4 Fail-open checks: server down, malformed `PermissionRequest` JSON, full queue. Verify: the fake harness never sees a non-2xx response or a non-JSON non-empty body.

## 7. Contract and seam check

- [ ] 7.1 Stage 2 (`specwave-harness-adapter`): confirm every `PermissionRequest` field the change uses exists in a recorded fixture, and that every response matches the specwave-hook-contract table. Verify: checklist in the Review group.
- [ ] 7.2 Stage 4 (`specwave-qa-engineer`): exercise the hook-response seam with the app booted on `127.0.0.1` and a scratch store dir. Record what was executed versus what was verified by reading. Verify: report attached to the Review group.

## 8. Documentation (`specwave-docs-keeper`)

- [ ] 8.1 Update ARCHITECTURE §7.4 rules: outcome values `expired`/`released`, and the 140 s maximum enforced at config load. Verify: `git diff docs/ARCHITECTURE.md` shows the rule lines.
- [ ] 8.2 Check ARCHITECTURE §8 decision endpoint and §10 hooks.json timeout note against the contract tests. Amend if they differ. Verify: diff or "no drift".
- [ ] 8.3 Update TRD §7.3 `approval.hold_seconds` with the 140 s maximum note if `add-config-loading` has not already added it. Check TRD §5.7. Verify: diff or "no drift".
- [ ] 8.4 Add the ADR row to ARCHITECTURE §16 for the decision recorded in task 1.2. Verify: `grep -n "hold below the hook timeout" docs/ARCHITECTURE.md`.
- [ ] 8.5 Update `.claude/skills/specwave-hook-contract` timeouts section with the 140 s maximum. Verify: diff.
- [ ] 8.6 Run the docs-keeper sweep over `docs/`, `README.md`, `CLAUDE.md`, and `.claude/skills/specwave-*`. Verify: sweep report listing touched files or "no drift".
- [ ] 8.7 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty.

## 9. Review

- [ ] 9.1 Stage 5 gate: `specwave-qa-engineer` returns ship against the delta spec scenarios, on one stable snapshot. Verify: verdict line recorded here.
- [ ] 9.2 Stage 5 gate: `specwave-security-reviewer` returns `VERDICT: pass` for SEC-07, NFR-05, ADR-006, and the hook-response rules. Verify: verdict line recorded here.
- [ ] 9.3 Record each loop round with what was rerun and what was reused, or "no loop". Verify: lines present.
- [ ] 9.4 Write `add-approval-broker-commit.txt`, then `PR-<nn>-add-approval-broker.md`, in the session scratchpad and show both raw. Verify: both files exist and were shown; nothing is committed.

## Workflow follow-up

- Archive after the security reviewer passes: run the docs-keeper sweep, then `openspec validate add-approval-broker --strict`, then archive.
- After archive, confirm the `approval-broker` main spec has a real Purpose, and mark the ROADMAP row archived with the date.
- Clean up only this change's worktree, servers, and scratch files.
