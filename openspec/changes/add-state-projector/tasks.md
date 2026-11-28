# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: the projector defines what every view and replay shows (NFR-07, FR-72); verify the line is filled in at preflight
- [ ] 1.2 Record roles: stage 1 `specwave-go-backend`; stage 2 skipped; stage 3 `specwave-qa-engineer` (golden sessions, determinism); stage 4 skipped; Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each named role reported
- [ ] 1.3 Record skipped stages: stage 2 (no harness payload or OpenSpec output read), stage 4 (no browser surface or seam); verify both reasons are written here
- [ ] 1.4 Record skills: `specwave-invariants`, `specwave-event-model`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing from the session catalog
- [ ] 1.5 Run preflight: branch `change/add-state-projector`, `add-crewevent-schema` archived or accepted in flight, `openspec validate add-state-projector --strict` passes, `go version` ≥ 1.23; record the results here

## 2. State model

- [ ] 2.1 Define `State`, `Session`, `Change`, `Agent`, `Message`, `Request` in `internal/project` per ARCHITECTURE §6; verify `go build ./...` and JSON field names match the doc
- [ ] 2.2 Implement `Apply` with a kind → handler table and `Fold`; verify an unknown kind only advances `cursor` (unit test)

## 3. Handlers

- [ ] 3.1 Handle `session.start`/`session.end`; verify session fields in a table test
- [ ] 3.2 Handle `agent.spawn`/`agent.stop` status transitions including `failed`; verify table tests for each transition
- [ ] 3.3 Handle `tool.pre`/`tool.post`/`tool.fail` activity; verify activity set and cleared
- [ ] 3.4 Handle `approval.request`/`approval.decision` for `blocked` status and `requests`; verify blocked → running test
- [ ] 3.5 Handle `msg.*` with ring buffer (1,000) and 2,000-character truncation with `truncated: true`; verify capacity and truncation tests
- [ ] 3.6 Associate agents with `change_id`; verify the Unassigned case leaves change id empty

## 4. Golden tests

- [ ] 4.1 With `specwave-qa-engineer`, add the golden harness with `-update` flag and two hand-written sessions in `testdata/sessions/` (single agent; two sub-agents with an approval); verify `go test ./internal/project` passes without `-update`
- [ ] 4.2 Add a determinism test folding each golden session five times; verify identical bytes
- [ ] 4.3 Verify coverage ≥80% with `go test -cover ./internal/project` (NFR-11)
- [ ] 4.4 Document the golden-file format and update command in `testdata/sessions/README.md`; verify the documented command regenerates files

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test` if `web/` exists, golden parity in Go (`go test ./internal/project`); TypeScript parity starts in `add-ui-live-state`, record that; verify counts are recorded in the Review group

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §6 Projection model with the `truncated` message field and the 1,000-message ring; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Check ARCHITECTURE §12 reducer-parity text still matches the golden format; verify with the docs-keeper report
- [ ] 6.3 Confirm `testdata/sessions/README.md` exists and matches 4.4; verify the file is in the diff
- [ ] 6.4 Check `.claude/skills/specwave-event-model` Projection and Parity sections; verify with the docs-keeper report
- [ ] 6.5 Run the `specwave-docs-keeper` sweep over `docs/`, `README.md`, `CLAUDE.md`, `.claude/skills/specwave-*`; verify its report lists every file as changed or "no drift"
- [ ] 6.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` and `specwave-security-reviewer` both return ship; verify both verdicts are recorded here
- [ ] 7.2 Record each loop round (finding, owner, what was rerun, what was reused); verify one line per round or "no loop"
- [ ] 7.3 Write `add-state-projector-commit.txt` and `PR-<nn>-add-state-projector.md` in the session scratchpad per config and show them raw; verify both files exist and nothing was committed

## Workflow follow-up

- Archive only after 7.1 passes: docs-keeper sweep, `openspec validate add-state-projector --strict`, `openspec archive add-state-projector`, check the `state-projection` main spec Purpose, mark the ROADMAP row archived.
- Cleanup per config: worktree if any, scratch files.
