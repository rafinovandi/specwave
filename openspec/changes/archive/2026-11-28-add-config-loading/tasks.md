# Tasks

## 1. Risk and gates

- [x] 1.1 Record risk level **moderate**: ordinary behaviour change in one new package plus a new third-party dependency; no hook path, projection, or SEC surface; verify the level and reason are written here
- [x] 1.2 Record roles: stage 1 `specwave-go-backend` (internal/config, cmd wiring), `specwave-release-engineer` (licence allowlist in `make lint`); stage 2 skipped (no harness payload or OpenSpec output); stage 3 skipped (table tests in stage 1 cover precedence); stage 4 skipped (no browser surface or seam); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer`; verify each skip reason is stated
- [x] 1.3 Record skills: `specwave-invariants`, `golang-patterns`, `golang-testing`; note any missing; verify the list is in each brief
- [x] 1.4 Run preflight: branch `change/add-config-loading`, `bootstrap-go-skeleton` archived or accepted in flight, `openspec validate add-config-loading --strict`, `go version`; verify results are recorded here
  - Preflight 2026-11-28: worktree `.claude/worktrees/add-config-loading` on `change/add-config-loading`, clean; `bootstrap-go-skeleton` merged (PR #5); validate --strict pass; go1.24.1; port 4777 free; yaml dependency `go.yaml.in/yaml/v3` approved by the user 2026-11-28.
- [x] 1.5 Resolve the hold-window mismatch with `add-approval-broker` with the user; verify the agreed rule is written in both changes — Decided by the user 2026-11-28: values above 140 s are rejected at start (no clamp), recorded in both proposals

## 2. Loader

- [x] 2.1 Add `internal/config` with the typed struct and TRD §7.3 defaults; verify a test that an empty environment yields exactly the defaults
  - 2026-11-28: `TestDefaultsMatchTRD` (literal TRD values) and `TestLoadEmptyYieldsDefaults` (zero options, nil environ, temp HOME without files; every origin `default`) pass under `-race`.
- [x] 2.2 Add `go.yaml.in/yaml/v3` and a licence allowlist check in `make lint`; verify lint fails on a GPL module and passes on the tree
  - 2026-11-28 (go-backend, dependency half only): `go.yaml.in/yaml/v3 v3.0.6` pinned in go.mod/go.sum (`go mod verify`: all modules verified); LICENSE is MIT + Apache-2.0, pure Go, no `import "C"`, no transitive requirements. Licence allowlist in `make lint` is still open for `specwave-release-engineer`; not ticked.
  - 2026-11-28 (release-engineer, licence half): `make lint` now runs `license-check` = `go run ./scripts/licensecheck` (stdlib only, no new tool). It lists modules from `go list -deps -test -json ./...`, classifies every LICENSE/LICENCE/COPYING/UNLICENSE file by full-text templates (MIT, ISC, BSD-2/3-Clause, Apache-2.0 body/header) and SPDX lines, scans NOTICE files for forbidden names, and fails on anything else; reviewed exceptions live in `scripts/licensecheck/allowlist.txt` pinned to `module@version` (yaml v3.0.6 as `MIT AND Apache-2.0`); allowlist entries cannot name, or waive, a non-allowed licence. Scratch copy with a planted GPL-3.0 module (`replace` to a local dir, imported from `internal/brand`): `make lint` exit 2, `FAIL example.com/gplmod@v0.0.0`; an allowlist line for it is rejected as not waiving a forbidden licence; a stale yaml allowlist version fails. Worktree: `GOPROXY=off make lint test` exit 0, `licensecheck: 1 module passes`; `scripts/licensecheck` 12 tests + 33 subtests pass under `-race`. Calibrated against 1,774 cached module versions: 1,581 pass, 137 need review, 56 fatal (MPL-2.0, GPL, CC); no passing file mentions a non-allowed licence. npm side is `pnpm licenses list` in `add-web-ui-shell`.
- [x] 2.3 Implement file, environment, and flag layers with per-key source tracking; verify table tests for every precedence pair in the spec
  - 2026-11-28: `TestPrecedenceEveryPair` (all 6 ordered pairs of user/project/env/flag, each beating default, all four set), `TestPrecedenceSpecScenarios` (the 3 spec scenarios verbatim, origins checked), `TestEveryKeyThroughEverySource` (11 keys x dotted/nested file, env, flag; env names unique) pass.
- [x] 2.4 Implement validation (types, ranges, `ui.language` enum, hold window at most 140 s, rejecting larger values) and unknown-key warnings; verify tests for each spec scenario
  - 2026-11-28: `TestInvalidValues` ("Invalid language", "Hold window too long", type and range cases, all problems reported), `TestHoldAtLimit` (140 unchanged), `TestUnknownKeysWarn` ("Typo in a key": defaults plus warning naming `aproval.hold_seconds`), `TestFileShapes` pass; `internal/config` coverage 99.2%.

## 3. Wiring

- [x] 3.1 Load config in `cmd/specwave` before `serve` and pass it to the server; verify `serve --port` still works and a bad project file stops start-up with the spec message
  - 2026-11-28: all pre-existing serve/stop/integration tests pass unchanged in behaviour; `TestServePortFromConfigSources` (project file, env, user file, flag beats file/env), `TestServeRejectsBadConfig` (exit 1 naming `ui.language`, the project file, `en, id, auto`; hold 200 message; bad flag exit 2; no runtime dir created), `TestServeWarnsOnUnknownKey`, `TestBinaryConfig` (real binary reads `$HOME/.config/specwave/config.yaml`; `serve --detach` uses the project-file port) pass.
  - Rebase onto main (auth guard, 2026-11-28): `open_browser` wired per the user decision. `--open` maps to `open_browser` as a flag value; `wantOpen` opens an interactive foreground serve (also on attach) by default, never with `--detach`/`--quiet` unless `--open` is explicit; the detached child always gets `--open=false`. `TestWantOpen`, `TestServeOpenBrowserDefault`, `TestServeOpenBrowserAttach`, `TestServeOpenBrowserDetach` pass with the stub opener only; in-process helpers and binary children default to `open_browser: false`.

## 4. Tests

- [x] 4.1 Run the TEST SCOPE for moderate risk: `go test -race ./internal/config/... ./cmd/specwave/...` and `make lint`; verify all pass and record counts in the Review group
  - 2026-11-28: `go test -race -count=1` scope: internal/config 19 tests + 112 subtests pass, cmd/specwave 47 tests + 72 subtests pass, 0 fail, 0 skip; `make lint` (vet + gofmt) exit 0. Counts to be copied into the Review group at stage 5; rerun `make lint` once 2.2's licence check lands.

## 5. Documentation

- [x] 5.1 Write `docs/CONFIG.md` (keys, defaults, `SPECWAVE_*` names, precedence) and link it from README; verify the example file in the doc loads without warnings
  - Evidence (docs-keeper, 2026-11-28): `docs/CONFIG.md` covers sources and precedence, user-file location (XDG absolute, `$HOME/.config`, `USERPROFILE`), all 11 keys with default, env name, range and meaning, file format (strict YAML 1.2, 1 MiB, nested or dotted, duplicates rejected), env/flag value parsing, unknown-key warnings and invalid-value errors with exit 2 (flag) / 1 (file, env). Linked from README (Development and Documents table). Check: binary built `CGO_ENABLED=0` into the scratchpad; the doc's YAML block copied verbatim to a scratch project's `.specwave/config.yaml`, `serve --port 0 --detach` with an empty `HOME`: exit 0, `server.log` has only `server started`, no `WARN`; stopped. The doc's two sample messages match real output (`ui.language: fr` on line 3 → exit 1; `aproval.hold_seconds` → WARN with the suggestion); also `hold_seconds: 200` → exit 1 with the 150 s message, `--port 70000` → exit 2.
- [x] 5.2 Update TRD §7.3 with the environment naming and `store.keep`; verify every key in `internal/config` appears in the table
  - Evidence: §7.3 table gains an Environment column, ranges, `store.keep` (boolean, default `false`), the `open_browser` rule (user decision 2026-11-28), the `store.dir` not-yet-used note, the hold ≤ 140 rule; paragraphs below give env naming, strict YAML, 1 MiB, warnings, exit codes, no reload; precedence line names the user-file location. Also §7.1 exit codes (1 for file/env, 2 for flag values) and the `--open` owner (`add-api-auth-guard`), §8 retention (`store.keep` is `true`), FR-60 (at most 140 s), §14 (licence check, yaml module approval). Check: the 11 `Key*` constants in `internal/config/config.go` each appear once in the §7.3 table and in `docs/CONFIG.md` with the matching `SPECWAVE_*` name.
- [x] 5.3 Update ARCHITECTURE §7.4 hold-window rule to cite the config check; verify the wording matches the agreed limit
  - Evidence: §7.4 rule cites `internal/config`, `MaxHoldSeconds` 140, `PermissionHookTimeoutSeconds` 150, reject above with the hook-timeout message, never clamped (user decision 2026-11-28, ADR-024). Matches `config.go` and the `hold_seconds: 200` run in 5.1.
- [x] 5.4 Update CLAUDE.md document list with `docs/CONFIG.md` and `.claude/skills/specwave-invariants` with the lint licence check; verify grep finds both
  - Evidence: `grep -c docs/CONFIG.md CLAUDE.md` → 1; `grep -c licensecheck .claude/skills/specwave-invariants/SKILL.md` → 2. CLAUDE.md also lists `internal/config`, the yaml module, `scripts/licensecheck/`, and the `make lint` licence step.
- [x] 5.5 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
  - Evidence (2026-11-28): touched TRD (§5.7 FR-60, §7.1, §7.3, §8, §14), ARCHITECTURE (§4 `internal/config/`, `scripts/licensecheck/`; §7.4; §9 config.yaml and retention; §10 no browser from the hook; §14 `license-check` and licence-check bullet; §15 two config rows; §16 ADR-024 to ADR-027), new `docs/CONFIG.md`, README (Development, Documents), CLAUDE.md, CONTRIBUTING (licence check), skills `specwave-invariants`, `specwave-hook-contract` (hold ≤ 140), `specwave-event-model` (retention and `store.keep`), ROADMAP row 02, design.md (Decisions, Risks, Data stores), proposal.md (ADR reference). ADR numbers: first written as ADR-019 to ADR-022 on this branch; renumbered to ADR-024 to ADR-027 at the rebase onto main (2026-11-28), where ADR-019 to ADR-023 belong to `add-crewevent-schema`, `add-web-ui-shell`, and `add-api-auth-guard`. No drift: TRD §3.1 (so README feature list), §7.2, §13; ARCHITECTURE §5, §8; RESEARCH.md; skills `specwave-openspec-contract` (`openspec.poll_seconds` default 5 still right), `specwave-design-system` (`ui.language` values still right); `site/`. `openspec validate add-config-loading --strict` valid; `GOPROXY=off make lint test` exit 0 (`licensecheck: 1 module passes`).
- [x] 5.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing
  - Evidence: `git diff --stat -- assets/logo docs/LOGO.md` and `git status --short` on the same paths print nothing (2026-11-28).

## 6. Review

- [x] 6.1 Stage 5 gate (moderate): `specwave-qa-engineer` checks every `configuration` scenario against test evidence; verify ship or do-not-ship with the minimum fix set
  - 2026-11-28 `specwave-qa-engineer`: round 0 do-not-ship (foreground --quiet dropped unknown-key warnings); after round 1 VERDICT ship, 8/8 scenarios, 78 tests + 217 subtests, coverage 99.2%, licence check passes.
- [x] 6.2 Record each loop round here (findings, owner, rerun, reused); verify one line per round or "no loop"
  - Round 1: QA found --quiet foreground discarded config warnings; go-backend now writes them to stderr, added detach-quiet binary test; reran cmd/specwave + internal/config tests, lint, live typo checks; orchestrator fixed TRD §7.1 wording and the --quiet flag help; rest reused.
- [x] 6.3 Write `add-config-loading-commit.txt` and `PR-02-add-config-loading.md` in the session scratchpad and show both raw; verify nothing is committed until the user says so
  - Commit message and PR body written to the session scratchpad delivery folder and shown with the PR.
- [x] 6.4 Archive sweep 2026-11-28: ROADMAP sub-agent table now gives `specwave-go-backend` `internal/config` (and `internal/enrich/{correlate,transcript}`), matching `openspec/config.yaml` and CONTRIBUTING.

## Workflow follow-up

- Run the archive docs-keeper sweep; tick a Review line if it moved anything.
- Cleanup before the move (worktree if clean and merged, own processes, scratch dirs); add one ticked Review line.
- `openspec validate add-config-loading --strict`, then archive; check `openspec/specs/configuration/spec.md` Purpose and mark row 02 archived in ROADMAP.md.
