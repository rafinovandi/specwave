# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: SEC-marked token and Host/Origin guard (SEC-02, SEC-03); verify the line is filled in at preflight
- [ ] 1.2 Record roles: stage 1 `specwave-go-backend`; stage 2 skipped; stage 3 skipped; stage 4 `specwave-qa-engineer` (HTTP contract seam: rebinding Host, cross-site Origin, 401 paths against a running server); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each named role reported
- [ ] 1.3 Record skipped stages: stage 2 (no harness payload or OpenSpec output read), stage 3 (contract tests are owned by stage 1; no golden, load, or fan-out work), e2e browser run (UI token handling ships in `add-ui-live-state`); verify the reasons are written here
- [ ] 1.4 Record skills: `specwave-invariants`, `specwave-hook-contract` (hook route stays token-free), `golang-patterns`, `golang-pro`, `golang-testing`; note any missing from the session catalog
- [ ] 1.5 Run preflight: branch `change/add-api-auth-guard`, `bootstrap-go-skeleton` archived or accepted in flight, `openspec validate add-api-auth-guard --strict` passes, `go version` ≥ 1.23, `lsof -i :4777` free, scratch `store.dir`; record the results here

## 2. Token

- [ ] 2.1 Generate a 256-bit token at start and write its SHA-256 hash to `.specwave/run/server.json` (`0600`); verify with a test reading the file
- [ ] 2.2 Print and open the dashboard URL with the token in the fragment; verify the URL format in a CLI test and that `server.log` never contains the token
- [ ] 2.3 Redact `Authorization` and `token` query values in the request logger; verify with a log capture test

## 3. Middleware

- [ ] 3.1 Implement Host and Origin validation middleware for all routes; verify table tests for valid hosts, rebinding host, cross-site origin, `Origin: null`, and missing Origin
- [ ] 3.2 Implement a token-required wrapper (header for all routes, query only for `/v1/stream`) with constant-time compare; verify 401 cases and no side effects
- [ ] 3.3 Assert no `Access-Control-Allow-*` header on any route, including `OPTIONS`; verify with a contract test
- [ ] 3.4 Document which routes are token-required in the `internal/api` package doc, matching ARCHITECTURE §8; verify `go doc`

## 4. Seam check

- [ ] 4.1 With `specwave-qa-engineer`, run `specwave serve` on a scratch store and exercise it with curl: `Host: evil.example:4777` → 403, `Origin: https://evil.example` → 403, mutating route without token → 401, `/v1/hooks/claude-code` without token → 200; verify the four responses are recorded here

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test` if `web/` exists, Go golden test `go test ./internal/project`; verify counts are recorded in the Review group

## 6. Documentation

- [ ] 6.1 Update the ARCHITECTURE §8 auth paragraph with the final list of token-required routes; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Check ARCHITECTURE §11 threat table and §9 `server.json` description match the shipped guard; verify with the docs-keeper report
- [ ] 6.3 Check TRD SEC-02 and SEC-03 wording matches (token in fragment, kept in browser memory); verify with the docs-keeper report
- [ ] 6.4 Check `.claude/skills/specwave-invariants` Security section; verify with the docs-keeper report
- [ ] 6.5 Run the `specwave-docs-keeper` sweep over `docs/`, `README.md`, `CLAUDE.md`, `.claude/skills/specwave-*`; verify its report lists every file as changed or "no drift"
- [ ] 6.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` and `specwave-security-reviewer` (SEC-02, SEC-03, constant-time compare, token never logged) both return ship and `VERDICT: pass`; verify both verdicts are recorded here
- [ ] 7.2 Record each loop round (finding, owner, what was rerun, what was reused); verify one line per round or "no loop"
- [ ] 7.3 Write `add-api-auth-guard-commit.txt` and `PR-<nn>-add-api-auth-guard.md` in the session scratchpad per config and show them raw; verify both files exist and nothing was committed

## Workflow follow-up

- SEC change: archive only after `specwave-security-reviewer` returns `VERDICT: pass` on the final state.
- Archive: docs-keeper sweep, `openspec validate add-api-auth-guard --strict`, `openspec archive add-api-auth-guard`, check the `api-security` main spec Purpose, mark the ROADMAP row archived.
- Cleanup per config: the `specwave serve` process started in 4.1 (by PID), scratch store dirs.
