# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **moderate**: ordinary behaviour change in one new package plus a new third-party dependency; no hook path, projection, or SEC surface; verify the level and reason are written here
- [ ] 1.2 Record roles: stage 1 `specwave-go-backend` (internal/config, cmd wiring), `specwave-release-engineer` (licence allowlist in `make lint`); stage 2 skipped (no harness payload or OpenSpec output); stage 3 skipped (table tests in stage 1 cover precedence); stage 4 skipped (no browser surface or seam); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer`; verify each skip reason is stated
- [ ] 1.3 Record skills: `specwave-invariants`, `golang-patterns`, `golang-testing`; note any missing; verify the list is in each brief
- [ ] 1.4 Run preflight: branch `change/add-config-loading`, `bootstrap-go-skeleton` archived or accepted in flight, `openspec validate add-config-loading --strict`, `go version`; verify results are recorded here
- [x] 1.5 Resolve the hold-window mismatch with `add-approval-broker` with the user; verify the agreed rule is written in both changes — Decided by the user 2026-11-28: values above 140 s are rejected at start (no clamp), recorded in both proposals

## 2. Loader

- [ ] 2.1 Add `internal/config` with the typed struct and TRD §7.3 defaults; verify a test that an empty environment yields exactly the defaults
- [ ] 2.2 Add `go.yaml.in/yaml/v3` and a licence allowlist check in `make lint`; verify lint fails on a GPL module and passes on the tree
- [ ] 2.3 Implement file, environment, and flag layers with per-key source tracking; verify table tests for every precedence pair in the spec
- [ ] 2.4 Implement validation (types, ranges, `ui.language` enum, hold window at most 140 s, rejecting larger values) and unknown-key warnings; verify tests for each spec scenario

## 3. Wiring

- [ ] 3.1 Load config in `cmd/specwave` before `serve` and pass it to the server; verify `serve --port` still works and a bad project file stops start-up with the spec message

## 4. Tests

- [ ] 4.1 Run the TEST SCOPE for moderate risk: `go test -race ./internal/config/... ./cmd/specwave/...` and `make lint`; verify all pass and record counts in the Review group

## 5. Documentation

- [ ] 5.1 Write `docs/CONFIG.md` (keys, defaults, `SPECWAVE_*` names, precedence) and link it from README; verify the example file in the doc loads without warnings
- [ ] 5.2 Update TRD §7.3 with the environment naming and `store.keep`; verify every key in `internal/config` appears in the table
- [ ] 5.3 Update ARCHITECTURE §7.4 hold-window rule to cite the config check; verify the wording matches the agreed limit
- [ ] 5.4 Update CLAUDE.md document list with `docs/CONFIG.md` and `.claude/skills/specwave-invariants` with the lint licence check; verify grep finds both
- [ ] 5.5 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
- [ ] 5.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 6. Review

- [ ] 6.1 Stage 5 gate (moderate): `specwave-qa-engineer` checks every `configuration` scenario against test evidence; verify ship or do-not-ship with the minimum fix set
- [ ] 6.2 Record each loop round here (findings, owner, rerun, reused); verify one line per round or "no loop"
- [ ] 6.3 Write `add-config-loading-commit.txt` and `PR-02-add-config-loading.md` in the session scratchpad and show both raw; verify nothing is committed until the user says so

## Workflow follow-up

- Run the archive docs-keeper sweep; tick a Review line if it moved anything.
- Cleanup before the move (worktree if clean and merged, own processes, scratch dirs); add one ticked Review line.
- `openspec validate add-config-loading --strict`, then archive; check `openspec/specs/configuration/spec.md` Purpose and mark row 02 archived in ROADMAP.md.
