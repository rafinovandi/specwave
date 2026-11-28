# Tasks

## 1. Risk and gates

- [x] 1.1 Record risk level **high**: the event schema decides replay compatibility of every log (NFR-07) and every downstream package; verify the level and reason are written here
- [x] 1.2 Record roles: stage 1 `specwave-go-backend` (internal/event); stage 2 skipped (no harness payload or OpenSpec output is read here); stage 3 `specwave-qa-engineer` builds old/new-writer compatibility samples in `testdata/events/`; stage 4 skipped (no browser surface or runtime seam); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each role and skip reason is stated
- [x] 1.3 Record skills: `specwave-invariants`, `specwave-event-model`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing; verify the list is in each brief
- [x] 1.4 Run preflight: branch `change/add-crewevent-schema`, `bootstrap-go-skeleton` archived or accepted in flight, `openspec validate add-crewevent-schema --strict`, `go version`; verify results are recorded here
  - Preflight 2026-11-28: worktree `.claude/worktrees/add-crewevent-schema` on `change/add-crewevent-schema`, clean; `bootstrap-go-skeleton` merged to main (PR #5, archive pending); validate --strict pass; go1.24.1. Skills listed are present in the session.

## 2. Types and ids

- [x] 2.1 Add `Event`, `Agent`, `Stage`, `Kind` with ARCHITECTURE §5 JSON tags and the full kind constant list; verify a round-trip test over one sample per kind in `testdata/events/`
  - Evidence: `TestKindSamplesRoundTrip` passes over `testdata/events/kinds.jsonl` (30 lines, one per kind, each decodes, validates, re-encodes to the same JSON, second decode DeepEqual); `TestRoundTripFieldForField`, `TestKinds` (30 kinds) pass.
- [x] 2.2 Implement the monotonic ULID generator with an injectable clock; verify tests for same-millisecond ordering, uniqueness over 1M ids, and string sort order
  - Evidence: `TestSameMillisecondOrdering` (1,000 ids, fixed clock), `TestMillionUniqueSorted` (1,000,000 ids, sorted and strictly increasing), `TestGeneratorClockAndEntropy` (clock backwards, overflow carry, entropy failure), `TestGeneratorConcurrent` pass under `-race`. In-package, no module added.
- [x] 2.3 Implement unknown-field preservation and the unsupported-version error; verify the `x_future` round-trip test and that `v: 1` is reported unsupported
  - Evidence: `TestExtraFieldPreserved` (`x_future` survives decode and re-encode), `TestUnknownKindRoundTrips`, `TestUnsupportedVersion` (`v: 1`, reshaped v1, `v: 2`, `v: -1` all match `ErrUnsupportedVersion`, zero event returned) pass.

## 3. Validation and mapping

- [x] 3.1 Implement `Validate()` for required fields, kind set, `parent_source`, stage id and status; verify table tests for each failing field and a passing case
  - Evidence: `TestValidate` (7 passing cases, 15 single-field failures incl. `session_id`, `agent.parent_source: "guessed"`, `stage.id: "deploy"`, plus one case listing all 11 failing fields) and `TestValidationMessages` pass.
- [x] 3.2 Add `otel.go` with the GenAI mapping table; verify a test for each mapped field and that the package makes no network call
  - Evidence: `TestOTelAttribute` (`agent.id`, `agent.type` -> `gen_ai.agent.name`), `TestOTelSpanFor` (only `agent.spawn`/`agent.stop` -> `invoke_agent`), `TestPackageImports` (sources and tests import only the standard library, no `net`, `net/*`, `os/exec`, `syscall`) pass.
- [x] 3.3 Add encode/decode benchmarks; verify under 5 µs per event on CI and record the number
  - Evidence (user decision 2026-11-28, recorded in design.md Risks): budget is < 5 µs per typical event and ≤ 8 µs for events with unknown fields or non-compact input; CI numbers to be logged when `add-release-pipeline` adds benchmarks to CI. Local numbers after loop round 2 meet it: typical decode 4.6–4.8 µs, encode 3.4–4.2 µs; unknown-field decode 5.2–5.7 µs; non-compact decode ~7 µs. Ticked on that decision.
  - Benchmarks added (`bench_test.go`). Local only, Apple M2 Pro, go1.24.1, `-count 3`: Encode ~3.7 µs, Decode ~4.6 µs; with two unknown fields Encode ~4.5 µs, Decode ~5.4 µs; Validate ~0.28 µs; NewID ~70 ns. Plain `encoding/json` into the struct alone is ~4.1 µs on the same machine. CI number not yet recorded.
  - After loop round 1 (`-count 5`, same machine): Encode ~3.4-3.7 µs, Decode ~4.5-4.9 µs; with two unknown fields Encode ~4.2-4.6 µs, Decode ~5.2-5.7 µs. An indented (non-compact) line with unknown fields, which takes the compaction path, decodes in ~6.7-7.3 µs. Still local only.
  - After loop round 2 (`-count 3`, same machine): Encode ~3.4-4.2 µs, Decode ~4.6-4.8 µs; with two unknown fields Encode ~4.3-4.4 µs, Decode ~5.2-5.7 µs; Validate ~0.35 µs (identifier and Extra checks added); NewID ~70 ns. Still local only.

## 4. Compatibility fixtures (stage 3)

- [x] 4.1 Add `testdata/events/` samples for an older-style event (missing optional fields), a newer-writer event (extra fields, unknown kind), and a `v: 1` event, each test named with NFR-07; verify they decode, re-encode, or are rejected exactly as the spec says
  - Stage 3 (2026-11-28): fixtures in `testdata/events/compat/` (`old-writer.jsonl` 8, `new-writer.jsonl` 6, `non-compact.jsonl` 3, `v1.jsonl` 2), tests in `internal/event/compat_test.go`. Pass: `TestNFR07OldWriterSamples`, `TestNFR07NewWriterSamples`, `TestNFR07NewWriterEscapedKey`, `TestNFR07UnsupportedVersionSamples`, `TestNFR07MixedLogReplay`. Not ticked: `TestNFR07NonCompactWriterRoundTrip` fails, `second decode differs from first payload "{\"text\": \"Implement the login form.\"}" -> "{\"text\":\"Implement the login form.\"}"` (same for an `Extra` value). `Decode` keeps raw bytes as written and `MarshalJSON` compacts them, so decode, encode, decode is not field-for-field equal for a writer that puts whitespace in its JSON. Fix belongs in non-test code (stage 1).
  - Loop round 1 fix (stage 1, 2026-11-28): `Decode` now holds `Payload` and each `Extra` value in the form `json.Marshal` writes (compacted, `<` `>` `&` U+2028 U+2029 escaped), copying as is when already in that form. Rerun `go test -race -count=1 -v -run NFR07 ./internal/event`: 6/6 top-level NFR-07 tests pass (25 PASS lines with subtests, 0 FAIL), including `TestNFR07NonCompactWriterRoundTrip`. Full package: 42 top-level tests, 201 PASS lines, 0 FAIL; coverage 99.7%.

## 5. Tests

- [x] 5.1 Run the TEST SCOPE for high risk: `go vet ./...`, `go test -race ./...` including `internal/archtest` (package imports no repo packages); verify all pass and record counts in the Review group
  - Evidence (stage 1, rerun after loop round 3, 2026-11-28): `make lint` clean, `go vet ./...` clean, `go test -race -count=1 ./...` all ok (cmd/specwave, api, archtest, brand, event); `internal/event` 54 top-level tests and fuzz targets, 296 PASS lines with subtests and seeds, 0 FAIL (NFR-07 compat: 6 top-level, 25 PASS lines); `go test -shuffle=on` ok; `FuzzDecode` 30 s (round 2): 4,642,032 execs, no failure; 20 s (round 3): 3,052,785 execs, 486 corpus entries, no failure; `go list -deps ./internal/event` lists no repo package but itself; `CGO_ENABLED=0 go build ./...` ok. Counts to be copied into Review by stage 5.
- [x] 5.2 Verify `go test -cover ./internal/event` reports ≥ 80% (NFR-11) and record the number
  - Evidence: `coverage: 98.9% of statements` after loop round 3 (uncovered: error branches in `UnmarshalJSON`/`MarshalJSON` that valid JSON cannot reach).

## 6. Documentation

- [x] 6.1 Update ARCHITECTURE §5 (kinds and types as shipped, `Extra`, additive-kind rule) and §4 (`testdata/events/`); verify every kind constant in code appears in the §5 table
  - Evidence (docs-keeper, 2026-11-28): §5 field table gains `ts` (adapters round to ms at ingest), `stage`, canonical-ULID `id`, `v` decode rule; kinds note (closed for `Validate`, open for `Decode`, additive); Go types add `Extra`, `Stage`, `SchemaVersion`, `Decode`/`Validate`/`NewID`; new "Compatibility (NFR-07)" subsection (Decode rules, nested agent/stage fields not kept, canonical raw form, compare parsed JSON) and `testdata/events/` samples; §4 tree adds `testdata/events/`; §16 adds ADR-019 (in-package ULID) and ADR-020 (strict producers, lenient readers). Kind check: 30 `Kind` constants in `kind.go` diffed against the §5 table, identical.
  - Loop round 2 (docs-keeper, 2026-11-28): §5 `id` row adds `FloorID`/`(*Generator).Floor` seeding; new identifier row (`ValidIdent`, `MaxIdentLen` = 128, `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`, no `..`, for `harness`, `session_id`, `change_id`, `agent.id`, `agent.parent_id`); Go types add `MaxIdentLen`, `ErrUnsupportedVersion`, `MarshalJSON`, `ValidIdent`, `ValidID`, `FloorID`, `NewGenerator`, `New`, `Floor`; Compatibility: `ErrUnsupportedVersion` only for valid JSON (corrupt line is a decode error), case-insensitive field names, callers cap line length (1 MiB plus margin), `FuzzDecode`; `Validate` adds identifiers, `Extra` JSON validity and case-folded `Extra` keys; `MarshalJSON` always canonical. §9 Recovery: line cap before `Decode`, `FloorID` seeding. §11: identifier threat row. ADR-019 and ADR-020 amended in place (this change's own rows; no new ADR number). Kind check rerun: 30 constants, identical to §5.
- [x] 6.2 Update TRD NFR-07 wording with the unsupported-major-version behaviour; verify it matches the test in 2.3
  - Evidence: NFR-07 now says older and newer v0 logs replay keeping unknown kinds and unknown top-level and payload fields, and a reader reports any `v` but `0` as unsupported. Matches `TestUnsupportedVersion` (`v: 1`, reshaped v1, `v: 2`, `v: -1` all `ErrUnsupportedVersion`).
- [x] 6.3 Update `.claude/skills/specwave-event-model` field and kind lists; verify they equal ARCHITECTURE §5
  - Evidence: CrewEvent section lists the §5 fields plus `Extra`, stage enums, the same 30 kinds, Decode/Validate rules, compare-parsed-JSON rule, and `testdata/events/` samples; field and kind lists equal ARCHITECTURE §5.
  - Loop round 2: adds `FloorID`/`Floor` seeding, the `ValidIdent` rule, valid-JSON-only `ErrUnsupportedVersion`, case-insensitive names, line cap, `FuzzDecode`, `Validate` `Extra` checks, always-canonical `MarshalJSON`; Storage line adds line cap and `FloorID`. Matches ARCHITECTURE §5 and §9.
- [x] 6.4 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
  - Evidence: sweep done; touched ARCHITECTURE (§4, §5, §16), TRD (§6 NFR-07), event-model skill, ROADMAP row 06, design.md (LLD, user flow, data stores, decisions); no drift in README, RESEARCH, TRD §3.1/§7/§13, ARCHITECTURE §8/§10/§15, other `specwave-*` skills, site demo kinds. `openspec validate add-crewevent-schema --strict` valid.
  - Loop round 2 sweep (2026-11-28): touched ARCHITECTURE (§5, §9, §11, §16 ADR-019/020 amended), event-model skill, design.md (Decisions, LLD, Risks with the 3.3 budget decision), tasks.md (3.3, 6.x). No drift: TRD (NFR-07 still true; no new FR/NFR/SEC id; §3.1, §7, §13 untouched by this diff), README, RESEARCH, ARCHITECTURE §8/§10/§15, ROADMAP row 06, other `specwave-*` skills, `site/` demo kinds. `openspec validate add-crewevent-schema --strict` valid.
- [x] 6.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing
  - Evidence: `git diff --stat -- assets/logo docs/LOGO.md` and `git status --short` on the same paths print nothing (rerun after loop round 2, 2026-11-28: still nothing).

## 7. Review

- [x] 7.1 Stage 5 gate (high): `specwave-qa-engineer` checks every `crew-event-schema` scenario against evidence, and `specwave-security-reviewer` checks no harness field names, no telemetry, and no new dependency licence issue; verify both return ship (security: `VERDICT: pass`) or the minimum fix set
  - 2026-11-28: `specwave-qa-engineer` VERDICT ship (10/10 scenarios, 42 tests then, coverage 99.7%); `specwave-security-reviewer` VERDICT pass (round 0), pass after round 2, pass after round 3. Final: 54 top-level tests, 296 PASS lines, 0 FAIL, coverage 98.9%, fuzz clean.
- [x] 7.2 Record each loop round here (findings, owner, rerun, reused); verify one line per round or "no loop"
  - Round 1 (qa stage 3): non-compact writer round trip; go-backend canonicalised Payload/Extra; reran compat suite. Round 2 (gates): id rule, corrupt-line error, canonical MarshalJSON, Extra validation, UTF-8 keys, FuzzDecode, Floor, line-cap note; reran security. Round 3 (security nits): ULID saturation + far-future floor, quoted Extra field names; reran security. QA evidence reused for rounds 2–3 (no scenario-level behaviour changed). Docs-keeper updated after round 2; orchestrator added round-3 API lines.
- [x] 7.3 Write `add-crewevent-schema-commit.txt` and `PR-06-add-crewevent-schema.md` in the session scratchpad and show both raw; verify nothing is committed until the user says so
  - Commit message and PR body written to the session scratchpad delivery folder and shown with the PR.
- [x] 7.4 Archive sweep 2026-11-28: CLAUDE.md "What exists today" now lists `internal/event` (the `CrewEvent` schema) and `testdata/events/`, which it had omitted.

## Workflow follow-up

- Run the archive docs-keeper sweep; tick a Review line if it moved anything.
- Cleanup before the move: scratch dirs and benchmark output in the scratchpad; add one ticked Review line.
- `openspec validate add-crewevent-schema --strict`, then archive; check `openspec/specs/crew-event-schema/spec.md` Purpose and mark row 06 archived in ROADMAP.md.
