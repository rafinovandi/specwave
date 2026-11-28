# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: adds projector handlers (parent links, runs) and writes derived events into the log, so replay compatibility moves (NFR-07); verify the line is filled in at preflight
- [ ] 1.2 Record roles: stage 1 `specwave-go-backend`; stage 2 `specwave-harness-adapter` (Agent/Task `tool_input`, `tool_use_id`, `tool_response` fields exist in recorded fixtures); stage 3 `specwave-qa-engineer` (2/6/20 fan-out, nested, interleaved goldens); stage 4 skipped; Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each named role reported
- [ ] 1.3 Record skipped stages: stage 4 (no browser surface and no new seam; wires ship in `add-crew-canvas`); verify the reason is written here
- [ ] 1.4 Record skills: `specwave-invariants`, `specwave-event-model`, `specwave-hook-contract`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing from the session catalog
- [ ] 1.5 Run preflight: branch `change/add-parent-correlation`, `add-state-projector` and `add-hook-ingest` archived or accepted in flight, `openspec validate add-parent-correlation --strict` passes, `go version` ≥ 1.23; record the results here

## 2. Correlator

- [ ] 2.1 Implement pending-intent tracking from `tool.pre` on `Agent`/`Task` with prompt hashing in `internal/enrich/correlate`; verify unit tests for push and 60 s expiry with a `note`
- [ ] 2.2 Implement matching on `agent.spawn` (tool-use id → prompt hash → oldest of type) and set `parent_id`/`parent_source`; verify table tests for each rule and the `unknown` fallback
- [ ] 2.3 Emit `msg.brief`, `msg.report`, `msg.error` for matched spawns; verify event sequence tests

## 3. Classification

- [ ] 3.1 Implement relay detection (30 s window, ≥80-char overlap) with `via`; verify positive and negative tests
- [ ] 3.2 Implement follow-up and resume classification; verify tests for each
- [ ] 3.3 Register projector handlers for parent links and run grouping (`runs`); verify a three-run golden

## 4. Fan-out fixtures

- [ ] 4.1 With `specwave-qa-engineer`, add golden sessions for 2-, 6-, and 20-agent fan-outs, nested spawns, and interleaved starts in `testdata/sessions/`; verify the expected trees in `go test ./internal/project ./internal/enrich/correlate`
- [ ] 4.2 Verify coverage ≥80% for `internal/enrich/correlate` (NFR-11)
- [ ] 4.3 Verify the dependency rule: `go list -deps ./internal/enrich/correlate` imports only `internal/event` from the module
- [ ] 4.4 Document match rules and provenance values in the package doc, matching ARCHITECTURE §7.2; verify `go doc`

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test` if `web/` exists, Go golden parity `go test ./internal/project` (and the TypeScript parity test if `add-ui-live-state` is archived); verify counts are recorded in the Review group

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §7.2 with the run-grouping key and any change to the match rules; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Record the fan-out accuracy result in RESEARCH §5.2 and §9 with a **[verified]** tag and date; verify with `git diff docs/RESEARCH.md`
- [ ] 6.3 Update TRD R2 with the measured result; verify with `git diff docs/TRD.md`
- [ ] 6.4 Check ARCHITECTURE §5 msg kinds and `.claude/skills/specwave-event-model`; verify with the docs-keeper report
- [ ] 6.5 Run the `specwave-docs-keeper` sweep over `docs/`, `README.md`, `CLAUDE.md`, `.claude/skills/specwave-*`; verify its report lists every file as changed or "no drift"
- [ ] 6.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` and `specwave-security-reviewer` (prompt hashes only when `capture_content` is off, no harness names outside the adapter) both return ship; verify both verdicts are recorded here
- [ ] 7.2 Record each loop round (finding, owner, what was rerun, what was reused); verify one line per round or "no loop"
- [ ] 7.3 Write `add-parent-correlation-commit.txt` and `PR-<nn>-add-parent-correlation.md` in the session scratchpad per config and show them raw; verify both files exist and nothing was committed

## Workflow follow-up

- Archive only after 7.1 passes: docs-keeper sweep, `openspec validate add-parent-correlation --strict`, `openspec archive add-parent-correlation`, check the `crew-correlation` main spec Purpose, mark the ROADMAP row archived.
- Cleanup per config: worktree if any, scratch files.
