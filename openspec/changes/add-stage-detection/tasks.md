# Tasks

## 1. Risk and gates

- Risk level: **high** — the change alters the projector (CLI-over-inference precedence in Go and TypeScript, replay compatibility NFR-07) and adds payload fields in the harness adapter.
- Roles: stage 1 `specwave-openspec-integration` (`internal/enrich/stage/`, skill fixtures), `specwave-harness-adapter` (adapter payload fields and hook fixtures), `specwave-go-backend` (projector rule), `specwave-frontend` (TS reducer mirror); stage 2 `specwave-harness-adapter` (skill-event fields exist in recorded `UserPromptExpansion` and `Skill` fixtures) and `specwave-openspec-integration` (skill directory names in 1.17.x and 2.2.x fixtures); stage 3 `specwave-qa-engineer` (stage goldens and parity); stage 4 `specwave-qa-engineer` (hook seam: POST recorded fixtures to a running server); docs `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`.
- Skipped: browser e2e in stage 4 — no browser surface in this change (`add-stage-pipeline-ui` owns display).
- Skills: `specwave-invariants`, `specwave-openspec-contract`, `specwave-event-model`, `specwave-hook-contract`, `golang-patterns`, `golang-testing`.
- [ ] 1.1 Run preflight: `git status --short --branch` on branch `change/add-stage-detection`, Depends on changes archived or accepted in flight, `openspec validate add-stage-detection --strict`, `go version`, `node`/`pnpm` present (TS reducer), `openspec --version` present for fixture capture, `lsof -i :4777` free, scratch `store.dir` in the session scratchpad; verify each item has a recorded result under this group

## 2. Inputs (`specwave-harness-adapter`, `specwave-openspec-integration`)

- [ ] 2.1 Confirm or add the additive `payload.skill` / `payload.args` fields for skill invocations in the Claude Code adapter; verify adapter fixture tests for `UserPromptExpansion` and the `Skill` tool show the fields
- [ ] 2.2 Add skill directory fixtures under `testdata/openspec/<version>/skills/` for OpenSpec 1.17.x and 2.2.x layouts; verify fixtures list the expected names

## 3. Skill discovery and mapping (`specwave-openspec-integration`)

- [ ] 3.1 Implement discovery across project and user skill roots by directory name only, with the built-in fallback table in `internal/enrich/stage/`; verify unit tests for found, missing, and duplicated skills, and a test that fails if a SKILL.md file is opened
- [ ] 3.2 Run discovery asynchronously at `session.start`; verify a test with a blocked filesystem read shows hooks unaffected and fallback used

## 4. Signal detection (`specwave-openspec-integration`)

- [ ] 4.1 Implement skill invocation → `stage.enter` with `source: "skill"` and change attribution; verify table tests per stage
- [ ] 4.2 Implement shell segment tokenising and `openspec` sub-command mapping, including `npx`/`pnpm` and absolute paths; verify table tests including pipelines and `--change`
- [ ] 4.3 Emit `stage.exit` for `archive` on a successful post event only; verify tests for success and failure
- [ ] 4.4 Emit a coalesced reconcile request after each signal; verify a test counts one request per burst

## 5. Projection and goldens (`specwave-go-backend`, `specwave-frontend`, `specwave-qa-engineer`)

- [ ] 5.1 Keep CLI-sourced stage status over inferred status in `internal/project/` and mirror the rule in `web/src/state/store.ts`; verify a golden session where a late skill signal does not override `change.sync`
- [ ] 5.2 Add `testdata/sessions/stage-*.events.jsonl` goldens for a full explore → archive run; verify Go and TypeScript parity tests pass

## 6. Tests

- [ ] 6.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test`, the golden parity test in both languages; verify counts and pass/fail are recorded in the Review group
- [ ] 6.2 Stage 2 contract check: confirm every adapter field the detector relies on exists in `testdata/hooks/claude-code/<version>/` fixtures and every skill name in the 1.17.x and 2.2.x skill fixtures; verify the check lists each field and fixture file
- [ ] 6.3 Stage 4 seam check: run `specwave serve` with a scratch store dir, POST the recorded `UserPromptExpansion` and `PostToolUse` Bash fixtures to `/v1/hooks/claude-code`, and confirm each response is `{}` and `events.jsonl` holds the expected `stage.enter`/`stage.exit`; list the browser scenarios as `not in e2e: no browser surface` with their Go tests; verify the commands and outputs are recorded

## 7. Documentation

- [ ] 7.1 Update ARCHITECTURE §7.1 (discovery by prefix and suffix, command → stage table, in-process reconcile request) and §5 (additive `skill`/`args` payload fields); verify with `git diff docs/ARCHITECTURE.md`
- [ ] 7.2 Update RESEARCH §5.5 and §9 skill-name claims to **[verified]** with the fixture date and OpenSpec versions, and TRD R3 with the outcome; verify with `git diff docs/RESEARCH.md docs/TRD.md` and that claim tags remain on every changed line
- [ ] 7.3 Update `.claude/skills/specwave-openspec-contract/SKILL.md` (command table, fixture path); verify with `git diff .claude/skills`
- [ ] 7.4 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md, openspec/ROADMAP.md and `.claude/skills/specwave-*`; verify its report lists each file as touched or "no drift"
- [ ] 7.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 8. Review

- [ ] 8.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` (acceptance against every delta spec scenario) and `specwave-security-reviewer` (fail-open on the hook path, no markdown read, harness field names confined to `internal/adapter/`); verify both return ship and the reviewer ends with `VERDICT: pass`
- [ ] 8.2 Record each loop round: findings, owning role, what was rerun, what was reused; verify one line per round or "no loop"
- [ ] 8.3 Write `add-stage-detection-commit.txt` then `PR-<nn>-add-stage-detection.md` in the session scratchpad per `operations.apply.guidance` and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters

## Workflow follow-up

- `specwave-docs-keeper` archive sweep against the final state; tick a Review line if it amends anything.
- `openspec validate add-stage-detection --strict`, then archive; check the main spec Purpose has no TBD and mark ROADMAP row 18 archived with the date.
- Cleanup: stop the `specwave serve` this change started by PID, remove scratch store dirs, keep the PR body and commit message; add one ticked Review line naming what was removed.
