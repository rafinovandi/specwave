# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: the JSONL log is the system of record and its format decides replay compatibility (NFR-06, NFR-07); verify the line is filled in at preflight
- [ ] 1.2 Record roles: stage 1 `specwave-go-backend`; stage 2 skipped; stage 3 `specwave-qa-engineer` (torn-line fixture, 100k recovery benchmark); stage 4 skipped; Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each named role reported
- [ ] 1.3 Record skipped stages: stage 2 (no harness payload or OpenSpec output read), stage 4 (no browser surface, no seam beyond Go calls); verify both reasons are written here
- [ ] 1.4 Record skills: `specwave-invariants`, `specwave-event-model`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing from the session catalog
- [ ] 1.5 Run preflight: `git status --short --branch` on branch `change/add-event-store`, `add-crewevent-schema` archived or accepted in flight, `openspec validate add-event-store --strict` passes, `go version` ≥ 1.23, scratch `store.dir` in the session scratchpad; record the results here

## 2. Writer

- [ ] 2.1 Create `internal/store` with a session writer that appends one JSON line per event using `O_APPEND`; verify with a unit test that three appends produce three ordered lines
- [ ] 2.2 Add batched fsync (100 ms ticker or 256 events); verify with a test using an injectable clock and a counting sync hook
- [ ] 2.3 Create directories `0700` and files `0600`; verify with a POSIX-only test that stats the created paths
- [ ] 2.4 Return a `degraded` status instead of blocking when writes fail; verify with a test on a read-only temp directory

## 3. Recovery and reads

- [ ] 3.1 Implement recovery that replays complete lines and truncates a torn final line; verify with a fixture in `testdata/sessions/torn.events.jsonl`
- [ ] 3.2 Build the id → offset index during recovery and append, and implement read-after-id; verify with table tests for known, unknown, and empty ids
- [ ] 3.3 With `specwave-qa-engineer`, add a benchmark that recovers 100,000 events; verify it runs under one second on CI hardware

## 4. Metadata and retention

- [ ] 4.1 Write and update `meta.json` (harness, versions, first/last ts, count) and implement session listing; verify with a two-session test
- [ ] 4.2 Prune sessions older than 30 days at start unless `store.keep` is set; verify with tests using back-dated `meta.json`
- [ ] 4.3 Document the on-disk layout and guarantees in the package doc comment, matching ARCHITECTURE §9; verify `go doc ./internal/store` shows it
- [ ] 4.4 Verify the dependency rule: `go list -deps ./internal/store` imports only `internal/event` from the module

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test` if `web/` exists, and the Go golden test `go test ./internal/project` (TypeScript parity is not yet available until `add-ui-live-state`; record that); verify counts are recorded in the Review group

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §9 if the shipped layout, recovery, or retention differs; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Update ARCHITECTURE §15 "Event log unwritable" to name the degraded flag; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.3 Add `store.keep` to the TRD §7.3 configuration table, matching TRD §8; verify `grep -n "store.keep" docs/TRD.md` shows both
- [ ] 6.4 Check `.claude/skills/specwave-event-model` Storage section still matches; verify with the docs-keeper report
- [ ] 6.5 Run the `specwave-docs-keeper` sweep over `docs/`, `README.md`, `CLAUDE.md`, `.claude/skills/specwave-*`; verify its report lists every file as changed or "no drift"
- [ ] 6.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` and `specwave-security-reviewer` (SEC-05 modes, no egress) both return ship; verify both verdicts are recorded here
- [ ] 7.2 Record each loop round (finding, owner, what was rerun, what was reused); verify one line per round or "no loop"
- [ ] 7.3 Write `add-event-store-commit.txt` and `PR-<nn>-add-event-store.md` in the session scratchpad per config and show them raw; verify both files exist and nothing was committed

## Workflow follow-up

- Archive only after 7.1 passes: docs-keeper sweep, `openspec validate add-event-store --strict`, `openspec archive add-event-store`, check the `event-store` main spec Purpose, mark the ROADMAP row archived.
- Cleanup per config: worktree if any, processes this change started, scratch store dirs.
