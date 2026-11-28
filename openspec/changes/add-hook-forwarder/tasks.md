# Tasks

## 1. Risk and gates

- Risk level: **high**. Carries every hook response, including approval decisions and steering notes, between the harness and the server; any non-empty non-JSON stdout or non-zero exit would break fail-open (NFR-05).
- Stage 1: `specwave-harness-adapter` owns `cmd/specwave hook`, `internal/forward/`, and `hooks/hooks.command.json`. Stage 2: `specwave-harness-adapter` confirms every response shape passed through matches the `specwave-hook-contract` table and `hook_event_name` exists in each FR-10 fixture. Stage 3: `specwave-qa-engineer` runs the fail-open checks and the forwarder latency benchmark. Stage 4: `specwave-qa-engineer` exercises the command-hook seam end to end. Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- Skipped: none. No browser surface.
- Skills: `specwave-invariants`, `specwave-hook-contract`, `golang-patterns`, `golang-testing`.
- Preflight result: _recorded at apply_.

- [ ] 1.1 Run preflight: `git status --short --branch` on `change/add-hook-forwarder`; `add-hook-ingest` archived; `openspec validate add-hook-forwarder --strict` passes; `go version` present; ports 4777 and 5900 free; scratch `store.dir`. Verify by filling the preflight line above

## 2. Forwarder command

- [ ] 2.1 Implement `specwave hook` reading ≤ 1 MiB stdin, resolving the port from `server.json`, and POSTing to `127.0.0.1`; verify an integration test with a server on port 5900 receives the payload byte for byte
- [ ] 2.2 Pass the response through only when it is empty or a JSON object; verify table tests for `{}`, `additionalContext`, decision object, empty body, and non-JSON body
- [ ] 2.3 Pick the timeout from `hook_event_name` (2 s observational, `approval.hold_seconds` + 30 s for `PermissionRequest`); verify tests with a slow fake server for both kinds
- [ ] 2.4 Make every failure path print nothing and exit 0, with stderr diagnostics only under `SPECWAVE_DEBUG=1`; verify tests for missing runtime file, refused connection, oversized payload, and a non-loopback host in `server.json`

## 3. Wiring

- [ ] 3.1 Add `hooks/hooks.command.json` mirroring every event in `hooks/hooks.json` through `${CLAUDE_PLUGIN_ROOT}/bin/specwave hook`; verify a test asserts both files register the same events and matchers

## 4. Tests and seam check

- [ ] 4.1 High scope on the branch: `go vet ./...`, `go test -race ./...`; verify both pass and record counts in the Review group
- [ ] 4.2 Stage 3: benchmark the forwarder round trip and run the fail-open checks (server down, malformed JSON, full queue) through the forwarder; verify p99 < 50 ms on localhost and that the fake harness never sees a non-zero exit or a non-JSON stdout
- [ ] 4.3 Stage 4: run a recorded Claude Code session wired with `hooks.command.json` against a server on port 5900; verify the dashboard state matches the HTTP-hook run of the same session and report what was executed versus read

## 5. Documentation

- [ ] 5.1 Update TRD §7.1 (`specwave hook`) and TRD §13 R1 (fallback exists); verify with `git diff docs/TRD.md`
- [ ] 5.2 Document `hooks/hooks.command.json` and custom ports in ARCHITECTURE §10; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 5.3 Add the custom-port steps to the README; verify the documented steps run end to end against a server on port 5900
- [ ] 5.4 Update the forwarder timeouts in `.claude/skills/specwave-hook-contract/SKILL.md`; verify with `git diff .claude/skills`
- [ ] 5.5 Run the `specwave-docs-keeper` sweep; verify its report lists each file as amended or "no drift"
- [ ] 5.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 6. Review

- [ ] 6.1 Stage 5 gate (high): `specwave-qa-engineer` and `specwave-security-reviewer` on one stable snapshot; verify both return ship and the reviewer ends with `VERDICT: pass`
- [ ] 6.2 Record each loop round (findings, owning role, what was rerun or reused); verify one line per round, or "no loop"
- [ ] 6.3 Write `add-hook-forwarder-commit.txt` and `PR-<nn>-add-hook-forwarder.md` in the scratchpad and show both raw; verify nothing is committed or pushed

## Workflow follow-up

- Archive only after `specwave-security-reviewer` returns `VERDICT: pass` on the final state: docs-keeper archive sweep, `openspec validate add-hook-forwarder --strict`, `openspec archive add-hook-forwarder`, check the main spec Purpose, mark the ROADMAP row archived.
- Cleanup: stop test servers on 4777 and 5900 by PID, remove the scratch store dir.
