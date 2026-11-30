# Tasks

## 1. Risk and gates

- Risk level: **moderate**. New CLI mode and a bundled data file; the projector and event schema do not change, and mutating routes reuse the replay read-only path.
- Stage 1: `specwave-qa-engineer` owns `testdata/sessions/demo.*`; `specwave-go-backend` owns `cmd/specwave` (`demo`, `--demo`) and the embed. Stage 2: skipped, no new harness payload or OpenSpec field is read (the recording is converted by the existing adapter). Stage 3: `specwave-qa-engineer` (golden + parity). Stage 4: `specwave-qa-engineer` (Playwright, browser surface). Stage 5: `specwave-qa-engineer`.
- Skipped: Stage 2, reason above. `specwave-security-reviewer` not required (not SEC); the redaction grep still runs in 2.2.
- Skills: `specwave-invariants`, `specwave-event-model`, `golang-testing`, `golang-patterns`.
- Preflight result: _recorded at apply_.

- [ ] 1.1 Run preflight: `git status --short --branch` on `change/add-demo-session`; `add-approval-broker` and `add-session-replay` archived; `openspec validate add-demo-session --strict` passes; `go version`, `node`, `pnpm` present; `lsof -i :4777` free; scratch `store.dir` in the session scratchpad. Verify by filling the preflight line above

## 2. Demo session data

- [ ] 2.1 Record a Claude Code session running an OpenSpec change from explore to archive with a 3+ way parallel apply and one permission request; save raw hook payloads under `testdata/sessions/raw/`; verify the files exist and each parses as JSON
- [ ] 2.2 Convert, trim, and scrub the recording into `testdata/sessions/demo.events.jsonl` with fixed timestamps and ULIDs and paths rewritten to `/home/demo/...`; verify `go test ./internal/redact/...` over the file finds no secret pattern and `grep -c "$HOME" testdata/sessions/demo.events.jsonl` is 0
- [ ] 2.3 Generate `testdata/sessions/demo.expected.json` by folding the log with `project.Apply`; verify a golden test asserts ≥ 3 sub-agents with a parent, one relay, one decided approval, and archive done

## 3. Demo command

- [ ] 3.1 Embed the demo log with `go:embed`; verify a unit test asserts the embedded size is ≤ 500 KB
- [ ] 3.2 Add `specwave demo` and `serve --demo` serving the replay driver on `127.0.0.1`; verify an integration test with no `openspec` on `PATH` reaches the expected final projection through `/v1/state`
- [ ] 3.3 Answer decision, note, and pause endpoints with `409` and a read-only message in demo mode, through the same path `add-session-replay` uses; verify API contract tests for all three routes

## 4. Tests

- [ ] 4.1 Add the demo log to the reducer-parity golden set and run only the affected tests: `go test -race ./internal/project/... ./cmd/specwave/...` and the web parity test file for `testdata/sessions`; verify both languages match `demo.expected.json` and record counts in the Review group
- [ ] 4.2 Add a CI job that folds the demo log on darwin, linux, and windows and compares bytes to `demo.expected.json`; verify it passes on all three runners
- [ ] 4.3 Wire the install matrix demo check (moved from `add-release-pipeline`, user decision 2026-11-30): replace step 6 of `scripts/install-test.sh` so it runs `specwave demo` headless from the installed binary on every matrix leg (macOS arm64 and amd64, Linux amd64 and arm64, Alpine musl, Windows) and compares the final projection with `testdata/sessions/demo.expected.json`; the release-tag `SPECWAVE_REQUIRE_DEMO=1` check (`ci.yml` input `require-demo`, passed by `release.yml` for non-prerelease tags) then passes only on a real replay; verify the step fails when the projection is altered, the PR CI install legs pass, and the "demo replay skipped" note no longer appears

## 5. Browser check (stage 4)

- [ ] 5.1 Write `web/e2e/specs/add-demo-session.spec.ts` against `specwave demo` on `127.0.0.1` with a scratch store dir: one `test()` per scenario, titled `demo-session › <scenario>` (Demo content is complete, Demo on a clean machine, No egress, Scrub in the demo, Approval card in demo), each WHEN/THEN a `test.step()` with a full-page screenshot; `screenshot: 'on'`, video and trace retain-on-failure; axe per view; light and dark; 1280 only (400 skipped: no layout change); every non-loopback request blocked with `page.route` and failing the run; HTML report to the scratchpad `add-demo-session-e2e/report/` with `open: 'never'`. "Cross-platform golden check" is listed as `not in e2e: CI fold, covered by 4.2`. Verify the run passes and the report exists
- [ ] 5.2 Grep `web/e2e/specs/` for views the demo opens (crew canvas, approval inbox, stage pipeline, replay controls) and run only matching titles with `--grep`; verify each match is listed here by file and title, or record `e2e regression: none open the view`
- [ ] 5.3 Give the user the e2e table (scenario, viewport, theme, pass/fail, absolute video and screenshot paths) and the report `index.html` path with `npx playwright show-report <dir>`; verify the user has received it before stage 5

## 6. Documentation

- [ ] 6.1 Update TRD §4.1 and §7.1 for `specwave demo` / `--demo` if wording differs from the shipped flags; verify with `git diff docs/TRD.md`
- [ ] 6.2 Add the demo and replay read-only `409` rule to ARCHITECTURE §8 and the demo as a replay input to §12; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.3 Document `specwave demo` in the README install section; verify `specwave demo --help` output matches the README text
- [ ] 6.4 Note the demo in the golden set described by `.claude/skills/specwave-event-model/SKILL.md`; verify with `git diff .claude/skills`
- [ ] 6.5 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md and `.claude/skills/specwave-*`; verify its report lists each file as amended or "no drift"
- [ ] 6.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 7. Review

- [ ] 7.1 Stage 5 gate (moderate): `specwave-qa-engineer` checks acceptance and test evidence against every delta-spec scenario on one stable snapshot; verify it returns ship
- [ ] 7.2 Record each loop round (findings, owning role, what was rerun or reused); verify one line per round, or "no loop"
- [ ] 7.3 Write `add-demo-session-commit.txt` and `PR-<nn>-add-demo-session.md` in the scratchpad per the config shape and show both raw; verify nothing is committed or pushed

## Workflow follow-up

- Archive after the gate returns ship: docs-keeper archive sweep, `openspec validate add-demo-session --strict`, `openspec archive add-demo-session`, check the main spec Purpose, mark the ROADMAP row archived with the date.
- Cleanup: stop `specwave demo` and the Playwright web server by PID, remove the scratch store dir and e2e output; keep the PR body and commit message.
