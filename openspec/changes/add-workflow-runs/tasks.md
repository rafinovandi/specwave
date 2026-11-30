# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: new event kind and projector change (replay compatibility, NFR-07) and adapter mapping on the hook path; verify the level and reason are written here
- [ ] 1.2 Record roles: stage 1 `specwave-harness-adapter` (adapter mapping, fixtures) and `specwave-go-backend` (event kind, correlator link step, projector, goldens), then `specwave-frontend` (reducer, group card); stage 2 `specwave-harness-adapter` (every `Workflow` and `background_tasks` field used exists in the spike fixtures); stage 3 `specwave-qa-engineer` (goldens, parity, NFR-01 load test); stage 4 `specwave-qa-engineer` (Playwright + axe on the group card); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each named role reported
- [ ] 1.3 Record skills: `specwave-invariants`, `specwave-hook-contract`, `specwave-event-model`, `specwave-design-system`, `frontend-design`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing
- [ ] 1.4 Run preflight: branch `change/add-workflow-runs`; `spike-workflow-hooks`, `add-parent-correlation`, `add-crew-canvas`, `add-hook-ingest` archived or accepted in flight; `openspec validate add-workflow-runs --strict`; `go version` ≥ 1.23, node and pnpm; `lsof -i :4777` free; scratch `store.dir`; verify results are recorded here
- [ ] 1.5 Apply the spike result: if `spike-workflow-hooks` changed the link rule, the end signal, or the kind's shape, update the spec, design and ADR plan before stage 1; verify `openspec validate --strict` and a one-line note here

## 2. Adapter (`specwave-harness-adapter`)

- [ ] 2.1 Map the `Workflow` tool result to neutral keys and emit `workflow.run` (`launched`, or `failed` with `error`) beside the ordinary `tool.post`; verify with the spike fixtures `workflow-post-tool-use.json` and `workflow-post-tool-use-error.json` and goldens in `testdata/hooks/claude-code/<version>/`
- [ ] 2.2 Map `background_tasks` entries of type `workflow` on `Stop`/`SubagentStop` to `workflow.run` status changes, once per change; verify with `workflow-stop-background-tasks.json`
- [ ] 2.3 Keep harness field names in `internal/adapter/claudecode`; verify `go test ./internal/archtest`

## 3. Event and correlation (`specwave-go-backend`)

- [ ] 3.1 Add the `workflow.run` kind and its payload validation to `internal/event`, with one sample in `testdata/events/`; verify `go test ./internal/event`
- [ ] 3.2 Add the workflow link step to the correlator after the pending-call rules (explicit when named; inferred under one run in flight; otherwise none), writing `workflow_run_id` and `workflow_link` on `agent.spawn`; verify tests for one run, two runs, and a run beside an `Agent` call
- [ ] 3.3 Add `State.workflows` and `Agent.workflow_run` to the projector with the status machine and caps; verify `go test ./internal/project`

## 4. Golden sessions and parity (`specwave-qa-engineer`, `specwave-frontend`)

- [ ] 4.1 Add golden sessions in `testdata/sessions/` (one run, failed run, two concurrent runs, run beside an `Agent` call, session end without end signal) and the README rule row; verify `go test ./internal/project`
- [ ] 4.2 Mirror the fold in the TypeScript reducer (`web/src/state/`) from the README rule table and run the parity test in both languages; verify `pnpm --dir web test` and `go test ./internal/project`

## 5. Canvas (`specwave-frontend`)

- [ ] 5.1 Add the workflow group card (name, status word and icon, member count, members beneath, dashed inferred links, Enter toggles), text-node rendering only; verify Vitest component tests
- [ ] 5.2 Add i18n strings in `en.json` and `id.json`; verify the locale parity check

## 6. Tests (`specwave-qa-engineer`)

- [ ] 6.1 TEST SCOPE high: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test`, golden parity in Go and TypeScript, and the NFR-01 load test with `Workflow` hooks in the mix (200 events/s, p99 < 20 ms) plus the fail-open checks; verify counts recorded in the Review group
- [ ] 6.2 Stage 4: `web/e2e/specs/add-workflow-runs.spec.ts` against `specwave replay` of the workflow golden, one `test()` per browser-visible scenario titled `workflow-runs › <scenario>`, axe per view, light and dark, reduced-motion run, non-loopback requests blocked; list the hook-response scenario as `not in e2e` with its Go test; verify the report path is given to the user
- [ ] 6.3 E2E regression: grep `web/e2e/specs/` for the crew canvas and run only matching titles; verify matches are listed or `e2e regression: none open the view`

## 7. Documentation (`specwave-docs-keeper`)

- [ ] 7.1 Add FR-36 and FR-37 (P1) to TRD §3.1 and the README feature list; verify the README mirrors TRD §3.1
- [ ] 7.2 Update ARCHITECTURE §5 (kind and payload), §6 (projection rule, State fields, golden count), §7.2 (workflow link rule), §12 (group card), and add the ADR row for the kind in §16; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 7.3 Update `.claude/skills/specwave-event-model`, `specwave-hook-contract` and `specwave-design-system` where they drifted; verify diff or "no drift"
- [ ] 7.4 Run the `specwave-docs-keeper` sweep; verify its report lists every file as changed or "no drift"
- [ ] 7.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 8. Review

- [ ] 8.1 Stage 5 gate (high) on one snapshot: `specwave-qa-engineer` (acceptance against every delta scenario) and `specwave-security-reviewer` (SEC-09 text rendering, no hook response change, harness isolation, fail-open); verify both return ship and the reviewer ends with `VERDICT: pass`
- [ ] 8.2 Record each loop round (findings, owning role, what was rerun or reused); verify one line per round, or "no loop"
- [ ] 8.3 Write `add-workflow-runs-commit.txt` and `PR-<nn>-add-workflow-runs.md` in the session scratchpad and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters

## Workflow follow-up

- Archive after the security reviewer passes: docs-keeper sweep, `openspec validate add-workflow-runs --strict`, archive, confirm the main spec has a Purpose, mark row 40 archived.
