# Tasks

## 1. Risk and gates

- Risk level: **high**. Adds an unauthenticated loopback endpoint (`GET /v1/status`) behind the Host/Origin guard and reads the runtime file that holds the token hash (SEC-02, SEC-03).
- Stage 1: `specwave-go-backend` owns `cmd/specwave` (`status`, `doctor`), `internal/doctor/`, and the `/v1/status` handler. Stage 2: `specwave-harness-adapter` confirms the hook-wiring check reads the event list in `hooks/hooks.json` and the FR-10 fixtures; `specwave-openspec-integration` confirms `openspec --version` parsing against 1.17.x and 2.2.x. Stage 3: skipped, no golden, parity, or load work. Stage 4: `specwave-qa-engineer` exercises the CLI seam against a running server. Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- Skipped: Stage 3, reason above. No browser surface.
- Skills: `specwave-invariants`, `specwave-hook-contract`, `specwave-openspec-contract`, `golang-patterns`, `golang-pro`, `golang-testing`.
- Pending: the user decides on `GET /v1/status` (proposal Impact) before group 2 starts. If rejected, drop 2.1 and the `session`/`changes` fields from 2.3.
- Preflight result: _recorded at apply_.

- [ ] 1.1 Record the user's decision on `GET /v1/status` here; verify the line names accept or reject with the date
- [ ] 1.2 Run preflight: `git status --short --branch` on `change/add-cli-diagnostics`; `add-config-loading` and `add-state-stream-api` archived; `openspec validate add-cli-diagnostics --strict` passes; `go version` and `openspec --version` present; `lsof -i :4777` free; scratch `store.dir`. Verify by filling the preflight line above

## 2. Status

- [ ] 2.1 Add loopback-only `GET /v1/status` returning session id, event count, and change stages with no content; verify contract tests for Host and Origin rejection and that the body contains no token and no message text
- [ ] 2.2 Implement `specwave status` human output from `server.json`, `/healthz`, and `/v1/status`; verify an integration test against a running server and a test that exits within 1 s with no server
- [ ] 2.3 Implement `--json` with fields `running`, `port`, `pid`, `version`, `url`, `session`, `changes`; verify a golden JSON test and a test that greps all output for the token and finds none

## 3. Doctor checks

- [ ] 3.1 Add the check table and runner with exit-code rules (fail is non-zero, warn is 0); verify unit tests over fake checks
- [ ] 3.2 Implement harness version, OpenSpec version, port ownership, hook wiring, `.specwave/` modes, and server health checks, each with one remediation command; verify table tests per check with pass, warn, and fail fakes
- [ ] 3.3 Verify doctor is read-only: a test runs it with the server down and asserts no process started and no file under `.specwave/` created or changed

## 4. Tests and seam check

- [ ] 4.1 High scope on the branch: `go vet ./...`, `go test -race ./...`; verify both pass and record counts in the Review group
- [ ] 4.2 Stage 4: `specwave-qa-engineer` runs `specwave status`, `status --json`, and `doctor` against a server started with a scratch store dir and against no server; verify outputs match the spec scenarios and report what was executed versus read

## 5. Documentation

- [ ] 5.1 Update TRD §7.1 and, if accepted, add `GET /v1/status` to the TRD §7.2 table; verify with `git diff docs/TRD.md`
- [ ] 5.2 If accepted, add the `GET /v1/status` contract to ARCHITECTURE §8 and ADR-015 to §16; point §15 failure modes to `doctor`; verify §8 and TRD §7.2 list the same contract
- [ ] 5.3 Document `status` and `doctor` in the README troubleshooting section; verify every remediation command printed by the tests appears in it
- [ ] 5.4 Run the `specwave-docs-keeper` sweep; verify its report lists each file as amended or "no drift"
- [ ] 5.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 6. Review

- [ ] 6.1 Stage 5 gate (high): `specwave-qa-engineer` and `specwave-security-reviewer` on one stable snapshot; verify both return ship and the reviewer ends with `VERDICT: pass`
- [ ] 6.2 Record each loop round (findings, owning role, what was rerun or reused); verify one line per round, or "no loop"
- [ ] 6.3 Write `add-cli-diagnostics-commit.txt` and `PR-<nn>-add-cli-diagnostics.md` in the scratchpad and show both raw; verify nothing is committed or pushed

## Workflow follow-up

- Archive only after `specwave-security-reviewer` returns `VERDICT: pass` on the final state: docs-keeper archive sweep, `openspec validate add-cli-diagnostics --strict`, `openspec archive add-cli-diagnostics`, check the main spec Purpose, mark the ROADMAP row archived.
- Cleanup: stop the test server by PID, remove the scratch store dir.
