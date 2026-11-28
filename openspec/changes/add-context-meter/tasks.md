# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: adds a projector handler and an I/O goroutine feeding the pipeline (NFR-02, NFR-07); verify the line is filled in at preflight
- [ ] 1.2 Record roles: stage 1 `specwave-go-backend` (tailer, projection) and `specwave-harness-adapter` (usage parser in `internal/adapter/claudecode`), disjoint files; stage 2 `specwave-harness-adapter` (transcript fields exist in `testdata/transcripts/` fixtures for the tested Claude Code versions); stage 3 skipped; stage 4 skipped; Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each named role reported
- [ ] 1.3 Record skipped stages: stage 3 (fixture accuracy and golden owned by stage 1; no fan-out, load, or parity-only work), stage 4 (no browser surface or seam; meter rendering ships in `add-crew-canvas`); verify the reasons are written here
- [ ] 1.4 Record skills: `specwave-invariants`, `specwave-event-model`, `specwave-hook-contract`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing from the session catalog
- [ ] 1.5 Run preflight: branch `change/add-context-meter`, `add-hook-ingest` archived or accepted in flight, `openspec validate add-context-meter --strict` passes, `go version` ≥ 1.23; record the results here

## 2. Parsing

- [ ] 2.1 `specwave-harness-adapter`: add a usage-line parser in `internal/adapter/claudecode` returning message id, model, and the three token counts; verify table tests over `testdata/transcripts/` fixtures including partial records
- [ ] 2.2 Add the model → window table with prefix matching; verify known and unknown model tests

## 3. Tailer

- [ ] 3.1 Implement the polling tailer with offsets, start on `agent.spawn`/`session.start`, and release after `agent.stop`; verify with a test that appends to a temp file
- [ ] 3.2 Implement dedupe by message id, peak tracking, and once-per-second `usage.tokens` emission; verify with a fake clock burst test
- [ ] 3.3 Mark the meter unavailable on missing file, read error, or harness < 2.1.307, and skip corrupt lines; verify tests that no zero-valued `usage.tokens` is emitted
- [ ] 3.4 Verify fixture accuracy within 2% of a manual sum (FR-50)

## 4. Projection

- [ ] 4.1 Add projector handling for `usage.tokens` and meter unavailability (`PeakContext`, `ContextWindow`); verify a golden session
- [ ] 4.2 Verify `internal/enrich/transcript` imports nothing from `internal/adapter` (the parser is injected by `internal/api`) using `go list -deps`
- [ ] 4.3 Document the metering formula and limits in the package doc, matching ARCHITECTURE §7.3; verify `go doc`

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test` if `web/` exists, Go golden parity `go test ./internal/project` (and the TypeScript parity test if `add-ui-live-state` is archived); verify counts are recorded in the Review group

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §7.3 with the polling tailer and injected parser; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Add `testdata/transcripts/` to the ARCHITECTURE §4 layout; verify `grep -n "testdata/transcripts" docs/ARCHITECTURE.md`
- [ ] 6.3 Check RESEARCH §5.3 transcript path and dedupe claims against the fixtures and update tags if checked; verify with `git diff docs/RESEARCH.md` or the docs-keeper "no drift" line
- [ ] 6.4 Check TRD §9 minimum version and `.claude/skills/specwave-hook-contract`; verify with the docs-keeper report
- [ ] 6.5 Run the `specwave-docs-keeper` sweep over `docs/`, `README.md`, `CLAUDE.md`, `.claude/skills/specwave-*`; verify its report lists every file as changed or "no drift"
- [ ] 6.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` and `specwave-security-reviewer` (transcripts read only, no egress, harness field names only in the adapter) both return ship; verify both verdicts are recorded here
- [ ] 7.2 Record each loop round (finding, owner, what was rerun, what was reused); verify one line per round or "no loop"
- [ ] 7.3 Write `add-context-meter-commit.txt` and `PR-<nn>-add-context-meter.md` in the session scratchpad per config and show them raw; verify both files exist and nothing was committed

## Workflow follow-up

- Archive only after 7.1 passes: docs-keeper sweep, `openspec validate add-context-meter --strict`, `openspec archive add-context-meter`, check the `context-metering` main spec Purpose, mark the ROADMAP row archived.
- Cleanup per config: worktree if any, scratch files.
