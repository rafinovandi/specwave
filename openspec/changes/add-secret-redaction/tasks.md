# Tasks

## 1. Risk and gates

- Risk: **high**. This change adds redaction and touches the pipeline that every event passes through (SEC-marked in ROADMAP).
- Roles:
  - Stage 1: `specwave-go-backend` (redact, event, pipeline) and `specwave-harness-adapter` (capture-off, secret fixtures).
  - Stage 2: `specwave-harness-adapter` contract check on content fields.
  - Stage 3: `specwave-qa-engineer` (secret fixture session, load test).
  - Docs: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- Skipped: Stage 4. There is no browser surface and no new seam; the hook response is unchanged.
- Skills: specwave-invariants, specwave-event-model, specwave-hook-contract, golang-patterns, golang-testing.
- [ ] 1.1 Preflight:
  - `git status --short --branch` on branch `change/add-secret-redaction`.
  - `add-claude-code-adapter` and `add-hook-ingest` are archived, or the user accepts them as in flight.
  - `openspec validate add-secret-redaction --strict` passes.
  - `go version` reports ≥ 1.23.
  - A scratch `store.dir` is set.

  Verify: results recorded under this task.

## 2. Masking (`specwave-go-backend`)

- [ ] 2.1 Implement `internal/redact` with a pattern table and the fixed `[redacted]` mask. The table covers provider keys, bearer tokens, private key blocks, secret `.env` names and URL credentials. Verify: table tests with one positive and one negative fixture per pattern.
- [ ] 2.2 Add a masked-span count that does not leak the match. Verify: unit test.
- [ ] 2.3 Benchmark masking on a 1 MiB payload. Verify: under 5 ms per op.

## 3. Pipeline wiring (`specwave-go-backend`)

- [ ] 3.1 Declare content field paths per event kind in `internal/event`. Apply masking in the pipeline before append and publish. Verify: an integration test where a grep of `events.jsonl` finds no fixture secret.
- [ ] 3.2 Recover from masking panics by reducing the content to hash + length. Verify: a test with an injected panic still returns the hook response.

## 4. Capture off (`specwave-harness-adapter`)

- [ ] 4.1 Implement `store.capture_content: false` in the Claude Code adapter: drop the text and keep its SHA-256 hash and length. Verify: a fixture test, and a correlation test that still links parent and child.

## 5. Tests (`specwave-qa-engineer`)

- [ ] 5.1 TEST SCOPE high. Run these on the branch and record the counts in the Review group:
  - `go vet ./...`
  - `go test -race ./...`
  - `pnpm --dir web test` when `web/` exists
  - the golden parity test, because masked counts reach the projection
- [ ] 5.2 Run the NFR-01 load test at 200 events/s with 1 MiB secret-bearing payloads in the mix. Verify: hook p99 stays under 20 ms.
- [ ] 5.3 Run fail-open checks: a masking panic, malformed JSON, and a full queue. Verify: no non-2xx response and no non-JSON body.

## 6. Contract check

- [ ] 6.1 Stage 2 (`specwave-harness-adapter`). Confirm every content field listed for masking exists in a recorded fixture: `tool_input`, `tool_response`, `prompt`. Verify: checklist in the Review group.

## 7. Documentation (`specwave-docs-keeper`)

- [ ] 7.1 Update ARCHITECTURE §9 (content capture) and §11 (secrets row: pattern list, fixed mask). Verify: the documented list matches the pattern table.
- [ ] 7.2 Check TRD SEC-06 and §7.3 `store.capture_content`. Verify: diff or "no drift".
- [ ] 7.3 Update the security section of `.claude/skills/specwave-invariants` and the storage line of `.claude/skills/specwave-event-model` if they drifted. Verify: diff or "no drift".
- [ ] 7.4 Run the docs-keeper sweep. Verify: sweep report.
- [ ] 7.5 Check that `git diff --stat -- assets/logo docs/LOGO.md` is empty.

## 8. Review

- [ ] 8.1 Stage 5 gate. `specwave-qa-engineer` returns ship. Verify: verdict recorded here.
- [ ] 8.2 Stage 5 gate. `specwave-security-reviewer` returns `VERDICT: pass` for SEC-06 and SEC-09. Verify: verdict recorded here.
- [ ] 8.3 Record each loop round, or "no loop". Verify: lines present.
- [ ] 8.4 Write `add-secret-redaction-commit.txt` and `PR-<nn>-add-secret-redaction.md` in the scratchpad and show both raw. Verify: both shown, nothing committed.

## Workflow follow-up

- Archive after the security reviewer passes: run the docs-keeper sweep, then `openspec validate add-secret-redaction --strict`, then archive.
- After archive, confirm the main spec has a Purpose and mark the ROADMAP row archived.
- Clean up only this change's scratch files.
