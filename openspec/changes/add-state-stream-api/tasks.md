# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: hub fan-out concurrency and gap-free resume (NFR-02, NFR-05, FR-83); verify the line is filled in at preflight
- [ ] 1.2 Record roles: stage 1 `specwave-go-backend`; stage 2 skipped; stage 3 `specwave-qa-engineer` (10-client load profile, exactly-once resume); stage 4 `specwave-qa-engineer` (SSE seam against a running server with curl); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each named role reported
- [ ] 1.3 Record skipped stages: stage 2 (no harness payload or OpenSpec output read), e2e browser run (client reconnect ships in `add-ui-live-state`); verify the reasons are written here
- [ ] 1.4 Record skills: `specwave-invariants`, `specwave-event-model`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing from the session catalog
- [ ] 1.5 Run preflight: branch `change/add-state-stream-api`, `add-hook-ingest` and `add-api-auth-guard` archived or accepted in flight, `openspec validate add-state-stream-api --strict` passes, `go version` ≥ 1.23, `lsof -i :4777` free, scratch `store.dir`; record the results here

## 2. Hub

- [ ] 2.1 Implement `internal/hub` with per-session client registry, bounded buffers (256), non-blocking publish, and slow-client eviction; verify with a test where one client never reads
- [ ] 2.2 Add viewer count and change notification; verify connect/disconnect counting test

## 3. Endpoints

- [ ] 3.1 Implement `GET /v1/state` with snapshot via the session goroutine and `?session=` for recorded sessions (fold from store); verify 200 and 404 cases
- [ ] 3.2 Implement `GET /v1/stream` framing (`id`, `event: crew`, `data`), flush per frame, `: ping` every 15 s; verify with an httptest client and fake clock
- [ ] 3.3 Implement gap-free `Last-Event-ID` resume (subscribe, replay, dedupe) and the `resync` event past 10,000 events; verify with a test that ingests during replay and checks exactly-once delivery
- [ ] 3.4 Implement `GET /v1/sessions`; verify with a two-session fixture
- [ ] 3.5 Apply the token guard to all three routes (`?token=` on stream only); verify 401 contract tests

## 4. Integration

- [ ] 4.1 Add an integration test: post a hook fixture, observe the SSE message within 1 s (G3); verify in CI
- [ ] 4.2 With `specwave-qa-engineer`, add a test with 10 concurrent stream clients during the NFR-01 load profile; verify hook p99 stays < 20 ms (NFR-02)
- [ ] 4.3 With `specwave-qa-engineer`, run `specwave serve` on a scratch store, `curl -N` the stream with a token, post a fixture, and reconnect with `Last-Event-ID`; verify the captured frames show no gap and no duplicate
- [ ] 4.4 Document the stream format, resume rules, and the `resync` event in the `internal/hub` package doc, matching ARCHITECTURE §8; verify `go doc`

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test` if `web/` exists, Go golden test `go test ./internal/project`, and the NFR-01 load test with 10 stream clients from 4.2; verify counts and p99 are recorded in the Review group

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §8 `GET /v1/stream` with the `resync` event and 10,000-event threshold; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Check ARCHITECTURE §6 hub description and TRD §7.2 routes match; verify with the docs-keeper report
- [ ] 6.3 Check `.claude/skills/specwave-event-model` Pipeline section; verify with the docs-keeper report
- [ ] 6.4 Run the `specwave-docs-keeper` sweep over `docs/`, `README.md`, `CLAUDE.md`, `.claude/skills/specwave-*`; verify its report lists every file as changed or "no drift"
- [ ] 6.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` and `specwave-security-reviewer` (token on all three routes, query token only on stream, no CORS) both return ship; verify both verdicts are recorded here
- [ ] 7.2 Record each loop round (finding, owner, what was rerun, what was reused); verify one line per round or "no loop"
- [ ] 7.3 Write `add-state-stream-api-commit.txt` and `PR-<nn>-add-state-stream-api.md` in the session scratchpad per config and show them raw; verify both files exist and nothing was committed

## Workflow follow-up

- Archive only after 7.1 passes: docs-keeper sweep, `openspec validate add-state-stream-api --strict`, `openspec archive add-state-stream-api`, check the `live-stream-api` main spec Purpose, mark the ROADMAP row archived.
- Cleanup per config: servers this change started (by PID), load-test output, scratch store dirs.
