# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: reads every harness payload on the hook path, owns the content-capture privacy control, and declares the decision-rendering seam; verify the level and reason are written here
- [ ] 1.2 Record roles: stage 1 `specwave-harness-adapter` (internal/adapter, testdata/hooks); stage 2 `specwave-harness-adapter` contract check of every field used against recorded fixtures; stage 3 skipped (golden fixtures and fuzzing are owned by stage 1; no projection or load test yet); stage 4 skipped (no browser surface; the HTTP seam lands in `add-hook-ingest`); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each role and skip reason is stated
- [ ] 1.3 Record skills: `specwave-invariants`, `specwave-hook-contract`, `specwave-event-model`, `golang-patterns`, `golang-testing`; note any missing; verify the list is in each brief
- [ ] 1.4 Run preflight: branch `change/add-claude-code-adapter`, `add-crewevent-schema` and `spike-hook-response-scope` archived or accepted in flight, `openspec validate add-claude-code-adapter --strict`, `go version`, `claude --version` for fixture labelling; verify results are recorded here

## 2. Interface and fixtures

- [ ] 2.1 Add the `Adapter` interface and registry in `internal/adapter/adapter.go` with `Decision` returning an empty body; verify a registry test resolves `claude-code` and a test asserts the stub returns empty
- [ ] 2.2 Import the spike payloads into `testdata/hooks/claude-code/<version>/` and add any missing FR-10 events from the hooks reference; verify one fixture per FR-10 event exists and `grep -E '/Users/|/home/|sk-'` finds nothing

## 3. Normalisation

- [ ] 3.1 Implement common-field decoding and agent attribution (`main` vs sub-agent); verify table tests for both scenarios
- [ ] 3.2 Implement the kind mapping and neutral payload fields for each FR-10 event; verify golden tests over every fixture (`go test ./internal/adapter/claudecode -run Golden`)
- [ ] 3.3 Implement unknown-event, extra-field, and malformed-JSON handling; verify tests for each and a fuzz test (`go test -fuzz=FuzzNormalize -fuzztime=60s`) that never panics
- [ ] 3.4 Implement harness version capture and the below-minimum warning note; verify tests at 2.1.300 and 2.1.307
- [ ] 3.5 Implement capture-off hashing driven by config; verify a test that no prompt or tool text appears in output and `prompt_hash` is present
- [ ] 3.6 Add a `Normalize` benchmark; verify p99 well under the 20 ms NFR-01 budget (target < 100 µs) and record the number; the end-to-end NFR-01 load test is owned by `add-hook-ingest`

## 4. Guardrails

- [ ] 4.1 Extend `internal/archtest` to forbid Claude Code field names outside `internal/adapter/`; verify it fails on a planted reference
- [ ] 4.2 Add a test that greps every rendered response for `updatedInput`, `"continue": false` and an unprompted `allow`; verify it passes

## 5. Contract check (stage 2)

- [ ] 5.1 List every payload field the adapter reads and confirm each exists in a recorded fixture; record fields confirmed only against live docs in RESEARCH §5.1 with **[verified]** and the date; verify the list is in the Review group

## 6. Tests

- [ ] 6.1 Run the TEST SCOPE for high risk: `go vet ./...`, `go test -race ./...` (adapter, archtest, event); verify all pass and record counts in the Review group
- [ ] 6.2 Verify `go test -cover ./internal/adapter/claudecode` reports ≥ 80% (NFR-11) and record the number

## 7. Documentation

- [ ] 7.1 Update ARCHITECTURE §13 (interface, stub), §9 (capture-off in adapter), §5 (neutral payload keys); verify each key in code appears in §5
- [ ] 7.2 Update RESEARCH §5.1 common fields (dated) and TRD §9 minimum-version behaviour; verify tags and wording match the tests
- [ ] 7.3 Write `testdata/hooks/README.md` with the fixture update workflow (`-update` flag, anonymisation); verify the documented command regenerates goldens
- [ ] 7.4 Update `.claude/skills/specwave-hook-contract` per-event fields as shipped; verify they match the adapter
- [ ] 7.5 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
- [ ] 7.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 8. Review

- [ ] 8.1 Stage 5 gate (high): `specwave-qa-engineer` checks every `claude-code-adapter` scenario against evidence, and `specwave-security-reviewer` checks harness-field isolation, capture-off leaks, fixture anonymisation, and the forbidden response fields; verify both return ship (security: `VERDICT: pass`) or the minimum fix set
- [ ] 8.2 Record each loop round here (findings, owner, rerun, reused); verify one line per round or "no loop"
- [ ] 8.3 Write `add-claude-code-adapter-commit.txt` and `PR-07-add-claude-code-adapter.md` in the session scratchpad and show both raw; verify nothing is committed until the user says so

## Workflow follow-up

- Run the archive docs-keeper sweep; tick a Review line if it moved anything.
- Cleanup before the move: fuzz corpus and scratch dirs in the scratchpad (keep committed fixtures); add one ticked Review line.
- `openspec validate add-claude-code-adapter --strict`, then archive; check `openspec/specs/claude-code-adapter/spec.md` Purpose and mark row 07 archived in ROADMAP.md.
