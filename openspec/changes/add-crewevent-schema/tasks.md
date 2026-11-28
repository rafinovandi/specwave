# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: the event schema decides replay compatibility of every log (NFR-07) and every downstream package; verify the level and reason are written here
- [ ] 1.2 Record roles: stage 1 `specwave-go-backend` (internal/event); stage 2 skipped (no harness payload or OpenSpec output is read here); stage 3 `specwave-qa-engineer` builds old/new-writer compatibility samples in `testdata/events/`; stage 4 skipped (no browser surface or runtime seam); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each role and skip reason is stated
- [ ] 1.3 Record skills: `specwave-invariants`, `specwave-event-model`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing; verify the list is in each brief
- [ ] 1.4 Run preflight: branch `change/add-crewevent-schema`, `bootstrap-go-skeleton` archived or accepted in flight, `openspec validate add-crewevent-schema --strict`, `go version`; verify results are recorded here

## 2. Types and ids

- [ ] 2.1 Add `Event`, `Agent`, `Stage`, `Kind` with ARCHITECTURE §5 JSON tags and the full kind constant list; verify a round-trip test over one sample per kind in `testdata/events/`
- [ ] 2.2 Implement the monotonic ULID generator with an injectable clock; verify tests for same-millisecond ordering, uniqueness over 1M ids, and string sort order
- [ ] 2.3 Implement unknown-field preservation and the unsupported-version error; verify the `x_future` round-trip test and that `v: 1` is reported unsupported

## 3. Validation and mapping

- [ ] 3.1 Implement `Validate()` for required fields, kind set, `parent_source`, stage id and status; verify table tests for each failing field and a passing case
- [ ] 3.2 Add `otel.go` with the GenAI mapping table; verify a test for each mapped field and that the package makes no network call
- [ ] 3.3 Add encode/decode benchmarks; verify under 5 µs per event on CI and record the number

## 4. Compatibility fixtures (stage 3)

- [ ] 4.1 Add `testdata/events/` samples for an older-style event (missing optional fields), a newer-writer event (extra fields, unknown kind), and a `v: 1` event, each test named with NFR-07; verify they decode, re-encode, or are rejected exactly as the spec says

## 5. Tests

- [ ] 5.1 Run the TEST SCOPE for high risk: `go vet ./...`, `go test -race ./...` including `internal/archtest` (package imports no repo packages); verify all pass and record counts in the Review group
- [ ] 5.2 Verify `go test -cover ./internal/event` reports ≥ 80% (NFR-11) and record the number

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §5 (kinds and types as shipped, `Extra`, additive-kind rule) and §4 (`testdata/events/`); verify every kind constant in code appears in the §5 table
- [ ] 6.2 Update TRD NFR-07 wording with the unsupported-major-version behaviour; verify it matches the test in 2.3
- [ ] 6.3 Update `.claude/skills/specwave-event-model` field and kind lists; verify they equal ARCHITECTURE §5
- [ ] 6.4 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
- [ ] 6.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 7. Review

- [ ] 7.1 Stage 5 gate (high): `specwave-qa-engineer` checks every `crew-event-schema` scenario against evidence, and `specwave-security-reviewer` checks no harness field names, no telemetry, and no new dependency licence issue; verify both return ship (security: `VERDICT: pass`) or the minimum fix set
- [ ] 7.2 Record each loop round here (findings, owner, rerun, reused); verify one line per round or "no loop"
- [ ] 7.3 Write `add-crewevent-schema-commit.txt` and `PR-06-add-crewevent-schema.md` in the session scratchpad and show both raw; verify nothing is committed until the user says so

## Workflow follow-up

- Run the archive docs-keeper sweep; tick a Review line if it moved anything.
- Cleanup before the move: scratch dirs and benchmark output in the scratchpad; add one ticked Review line.
- `openspec validate add-crewevent-schema --strict`, then archive; check `openspec/specs/crew-event-schema/spec.md` Purpose and mark row 06 archived in ROADMAP.md.
