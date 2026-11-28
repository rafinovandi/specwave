# Tasks

## 1. Risk and gates

- [x] 1.1 Record risk level **moderate**: new process lifecycle and loopback bind in one package set, no hook path, no projection, not SEC-marked; verify the level and reason are written here before stage 1
- [x] 1.2 Record roles: stage 1 `specwave-go-backend` (cmd/, internal/), `specwave-release-engineer` (Makefile, `.github/workflows/ci.yml`); stage 2 skipped (no harness payload or OpenSpec output); stage 3 skipped (no golden sessions, parity, or load test needed); stage 4 skipped (no browser surface; CLI seams are covered by stage 1 integration tests); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer`; verify each skip reason is stated
- [x] 1.3 Record skills: `specwave-invariants`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing from the session; verify the list is in the brief to each role
- [x] 1.4 Run preflight: `git status --short --branch` on branch `change/bootstrap-go-skeleton`, `openspec validate bootstrap-go-skeleton --strict`, `go version` ≥ 1.23, `lsof -i :4777` free, scratch store dir in the session scratchpad; verify results are recorded here
  - Preflight 2026-11-28: branch `change/bootstrap-go-skeleton` clean; validate --strict pass; go1.24.1 darwin/arm64; port 4777 free; scratch store `<scratchpad>/bootstrap-go-skeleton/store`. Skills present in session: all four.

## 2. Module and build

- [x] 2.1 Create `go.mod` (Go 1.23), `cmd/specwave/main.go`, and empty packages from ARCHITECTURE §4; verify `CGO_ENABLED=0 go build ./...` succeeds
- [x] 2.2 Add `internal/brand` with the single name constant and use it for binary, directory, and messages; verify `grep -rn '"specwave"' internal cmd` only hits `internal/brand`
- [x] 2.3 Add `Makefile` targets `build`, `test`, `lint` with `-trimpath -ldflags "-s -w -X main.version=…"` (owner `specwave-release-engineer`); verify `make build` produces a static binary under 25 MB (`file` and `ls -l`)
- [x] 2.4 Add `internal/archtest` enforcing the adapter import rule; verify it fails on a deliberate bad import and passes on the clean tree
- [x] 2.5 Add `.github/workflows/ci.yml` running `make lint test` on push and PR (owner `specwave-release-engineer`); verify the workflow passes on the branch
  - 2026-11-28: PR #5 CI "lint and test" passed (push 48 s, pull_request 55 s).

## 3. Commands

- [x] 3.1 Implement `specwave version` with version, commit, date; verify a unit test on the output format and a manual run
- [x] 3.2 Implement `.specwave/` creation with `0700`/`0600` modes and `.git/info/exclude` update; verify unit tests cover first run, repeat run (no duplicate line), non-git directory, and `.gitignore` unchanged
- [x] 3.3 Implement `serve` with loopback bind, `--port`, `--unsafe-bind` warning, and `server.json`; verify tests for default bind, refused non-loopback bind, and no plaintext token in `server.json`
- [x] 3.4 Implement attach detection and stale-file replacement; verify an integration test that two `serve` calls leave one process
- [x] 3.5 Implement port-conflict message with best-effort owner lookup; verify a test that occupies the port and asserts the message and exit code
- [x] 3.6 Implement `--detach` and `--quiet`; verify `serve --detach` returns after `/healthz` answers and logs go to `run/server.log`
- [x] 3.7 Implement `specwave stop`; verify tests for running and not-running cases and that `server.json` is removed

## 4. Health endpoint

- [x] 4.1 Add `GET /healthz` on the server mux; verify a handler test for status, body fields, and no token requirement
- [x] 4.2 Measure cold start to `/healthz` on CI; verify it stays under 300 ms and record the number in the PR body
  - 2026-11-28 user decision: closed on the passing CI assertion (`TestBinaryColdStartToHealthz`, median < 300 ms, green on every main run since PR #5) plus local numbers (median ~7 ms, first exec ~211 ms); printing the CI number moves to add-release-pipeline.
  - 2026-11-28: CI passes `TestBinaryColdStartToHealthz` (median under 300 ms asserted) but CI runs without -v, so no number is printed; local median 7.4 ms, first exec 211 ms. Open until CI logs the number (follow-up: run that test with -v in CI and assert the first sample).

## 5. Tests

- [x] 5.1 Run the TEST SCOPE for moderate risk: `go vet ./... && go test -race ./cmd/specwave/... ./internal/brand/... ./internal/archtest/... ./internal/api/...` (only packages with code in this change); verify all pass and record counts in the Review group
  - 2026-11-28: 47 top-level tests, 76 subtests pass, 0 fail, 0 skip (cmd/specwave 41, internal/api 1, internal/archtest 4, internal/brand 1).

## 6. Documentation

- [x] 6.1 Update ARCHITECTURE §4 layout with `internal/brand` and `internal/archtest`, and §14 with the real Makefile targets; verify `grep -n 'internal/brand' docs/ARCHITECTURE.md` hits §4
  - 2026-11-28: grep hits line 168 (§4, after the layout tree) and line 712 (§14 Name bullet); §14 lists build, web, test, lint (vet + fmt-check), clean, all, `dist/` output, CI as shipped.
- [x] 6.2 Align TRD §7.1 `serve`/`stop`/`version` rows with the shipped flags; verify each documented flag exists in `specwave serve -h`
  - 2026-11-28: `go run ./cmd/specwave serve -h` lists `-detach -host -port -quiet -unsafe-bind`, all in TRD §7.1; `--open` stays, marked not implemented (comes with `add-specwave-skill`, FR-91); exit codes 0/1/2 match `cmd/specwave/main.go`.
- [x] 6.3 Add a README "Development" section with build, test, and serve commands; verify each documented command runs as written
  - 2026-11-28, scratch copy of the tree: `make build` 0 (dist/specwave 6.5 MB), `make lint test` 0, `version` 0, `serve` fg (run with `--port 0`, SIGINT) exited and removed server.json, `serve --detach` (`--port 0`) 0, second `serve` attached 0, `stop` 0, `make clean` removed dist/; no server left (`pgrep` empty).
- [x] 6.4 Update CLAUDE.md "Commands" to drop the "not yet available" note for `make build`; verify the command runs as written
  - 2026-11-28, scratch copy: `make build`, `make lint`, `make test`, `make clean`, `go test -race -run '^TestWriteVersion$' ./cmd/specwave`, `serve --port 0 --detach` + `stop` all exit 0.
- [x] 6.5 Update `.claude/skills/specwave-invariants` to say the name constant lives in `internal/brand`; verify grep finds it
  - 2026-11-28: `grep -n internal/brand .claude/skills/specwave-invariants/SKILL.md` hits line 43 (Structure: name constant plus the Makefile `NAME` copy).
- [x] 6.6 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md, ROADMAP and `.claude/skills/specwave-*` against the diff; verify its report lists every file as touched or "no drift"
  - 2026-11-28: report lists all 13 swept files (touched: ARCHITECTURE, TRD, README, CLAUDE.md, ROADMAP, invariants, event-model skills, this change's proposal and design; no drift: RESEARCH, hook-contract, openspec-contract, design-system skills); `openspec validate bootstrap-go-skeleton --strict` still valid.
- [x] 6.7 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing
  - 2026-11-28: empty output, exit 0; `git status --short -- assets docs/LOGO.md` empty.

## 7. Review

- [x] 7.1 Stage 5 gate (moderate): `specwave-qa-engineer` checks acceptance against every `server-lifecycle` scenario and the recorded test evidence; verify it returns ship or do-not-ship with the minimum fix set
  - 2026-11-28 `specwave-qa-engineer`: VERDICT ship, 11/11 scenarios covered, 47 tests + 76 subtests pass, 0 fail; minimum fix set none. Follow-ups (non-blocking): assert first cold-start sample, add TRD id tags to tests, Windows paths need CI matrix.
- [x] 7.2 Record each loop round here: findings, owning role, what was rerun and what was reused; verify one line per round (or "no loop")
  - No loop.
- [x] 7.3 Write `bootstrap-go-skeleton-commit.txt` and `PR-01-bootstrap-go-skeleton.md` in the session scratchpad per `operations.apply.guidance` and show both raw; verify nothing is committed or pushed until the user says so
- [x] 7.4 Archive sweep 2026-11-28: CLAUDE.md "Current state: Go skeleton (M0)" heading and paragraph rewritten for everything merged since (no more "empty `internal/` packages"), and the layout line no longer says "first source files"; ROADMAP sub-agent table aligned with `openspec/config.yaml` ownership.

## Workflow follow-up

- Run the archive docs-keeper sweep; if it amends anything, add and tick a Review line naming what moved.
- Cleanup before the move: worktree (if any, only when clean and merged), servers this change started (by PID), scratch store dirs; add one ticked Review line naming what was removed and left.
- `openspec validate bootstrap-go-skeleton --strict`, then archive.
- After archive, check `openspec/specs/server-lifecycle/spec.md` has a real Purpose and mark row 01 archived in ROADMAP.md.
