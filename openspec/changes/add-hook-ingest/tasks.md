# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: SEC-marked hook endpoint, every hook response, and pipeline concurrency (NFR-01, NFR-05, SEC-04); verify the line is filled in at preflight
- [ ] 1.2 Record roles: stage 1 `specwave-go-backend`; stage 2 `specwave-harness-adapter` (fixtures used by tests exist, responses match the hook contract); stage 3 `specwave-qa-engineer` (NFR-01 load test, fail-open checks, crash recovery); stage 4 `specwave-qa-engineer` (hook-response seam with a fake harness); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each named role reported
- [ ] 1.3 Record skipped stages: e2e browser run inside stage 4 (no browser surface; hook responses are covered by Go tests, listed as "not in e2e"); verify the reason is written here
- [ ] 1.4 Record skills: `specwave-invariants`, `specwave-hook-contract`, `specwave-event-model`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing from the session catalog
- [ ] 1.5 Run preflight: branch `change/add-hook-ingest`, `add-claude-code-adapter`, `add-event-store`, `add-state-projector` archived or accepted in flight, `openspec validate add-hook-ingest --strict` passes, `go version` ≥ 1.23, `lsof -i :4777` free, scratch `store.dir`; record the results here

## 2. Handler

- [ ] 2.1 Add `POST /v1/hooks/{harness}` with 1 MiB limit, loopback check, and deferred recover writing `{}`; verify with httptest cases for valid, malformed, oversized, unknown harness, and panic
- [ ] 2.2 Add the responder interface and default `{}` body; verify a test responder's JSON is returned and absence yields `{}`
- [ ] 2.3 Add the responder output guard that discards a body containing `updatedInput` or `continue: false`, answers `{}`, and records a `note`; verify with a test responder returning each forbidden field
- [ ] 2.4 Record parse, oversize, and unknown-harness problems as `note` events; verify via store contents in tests

## 3. Pipeline

- [ ] 3.1 Implement the bounded ingest channel (4,096), dispatcher, and per-session goroutine running enrich → append → project → publish; verify ordering with a 3-event test per session
- [ ] 3.2 Implement drop counting and rate-limited `note` emission when the queue is full; verify with a test using a capacity-1 channel
- [ ] 3.3 Wrap each pipeline stage with recover; verify a panicking enricher leaves later events processed
- [ ] 3.4 Wire the pipeline in `cmd/specwave` serve; verify a posted fixture appears in `events.jsonl`
- [ ] 3.5 Add a crash test: post, receive 200, kill the process, restart, confirm the event is recovered (FR-11)

## 4. Performance and fail-open

- [ ] 4.1 With `specwave-qa-engineer`, add a load test (200 events/s, 60 s, 20 agents, recorded fixtures) reporting p99; verify p99 < 20 ms and zero non-2xx (NFR-01, FR-12)
- [ ] 4.2 With `specwave-qa-engineer`, add fail-open checks with a fake harness: server down, malformed JSON, full queue; verify the harness never sees a non-2xx or a non-JSON non-empty body
- [ ] 4.3 Verify FR-06 manually against Claude Code: stop the server mid-session and confirm the agent continues without hook errors; record the result in this task
- [ ] 4.4 Document the endpoint's response cases and the responder guard in the `internal/api` package doc, matching ARCHITECTURE §8; verify `go doc`

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test` if `web/` exists, Go golden test `go test ./internal/project`, and the NFR-01 load test from 4.1; verify counts and p99 are recorded in the Review group

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §6 Concurrency model with the dispatcher between the global channel and per-session goroutines; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Update ARCHITECTURE §8 `POST /v1/hooks/{harness}` with the responder output guard; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.3 Check ARCHITECTURE §15 "Ingest queue full" matches the drop-and-note behaviour; verify with the docs-keeper report
- [ ] 6.4 Check `.claude/skills/specwave-hook-contract` and `.claude/skills/specwave-event-model` Pipeline still match; verify with the docs-keeper report
- [ ] 6.5 Run the `specwave-docs-keeper` sweep over `docs/`, `README.md`, `CLAUDE.md`, `.claude/skills/specwave-*`; verify its report lists every file as changed or "no drift"
- [ ] 6.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` and `specwave-security-reviewer` (SEC-04, NFR-05, FR-6D, no `updatedInput`/`continue: false`) both return ship and `VERDICT: pass`; verify both verdicts are recorded here
- [ ] 7.2 Record each loop round (finding, owner, what was rerun, what was reused); verify one line per round or "no loop"
- [ ] 7.3 Write `add-hook-ingest-commit.txt` and `PR-<nn>-add-hook-ingest.md` in the session scratchpad per config and show them raw; verify both files exist and nothing was committed

## Workflow follow-up

- SEC change: archive only after `specwave-security-reviewer` returns `VERDICT: pass` on the final state.
- Archive: docs-keeper sweep, `openspec validate add-hook-ingest --strict`, `openspec archive add-hook-ingest`, check the `hook-ingest` main spec Purpose, mark the ROADMAP row archived.
- Cleanup per config: servers this change started (by PID), load-test output, scratch store dirs.
