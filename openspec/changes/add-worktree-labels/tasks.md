# Tasks

## 1. Risk and gates

- Risk level: **high** — the change registers new hooks in `hooks/hooks.json` (hook endpoint path), adds adapter normalization, and alters the projection `Agent` in Go and TypeScript (replay compatibility, NFR-07).
- Roles: stage 1 `specwave-harness-adapter` (fixtures, adapter, `hooks/hooks.json`), `specwave-go-backend` (projection attribution), `specwave-frontend` (reducer mirror, label, detail); stage 2 `specwave-harness-adapter` (every worktree field used exists in a recorded fixture; responses match the hook contract); stage 3 `specwave-qa-engineer` (six-worktree golden, parity, NFR-01 load test with the new hooks); stage 4 `specwave-qa-engineer` (Playwright against a recorded six-worktree session via `specwave replay`, plus the hook seam); docs `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`.
- Skipped: none.
- Open decision: registering `WorktreeCreate`/`WorktreeRemove` needs the user's confirmation (proposal Impact); task 1.2 records it before group 2.
- Skills: `specwave-invariants`, `specwave-hook-contract`, `specwave-event-model`, `specwave-design-system`, `frontend-design`, `golang-patterns`, `golang-testing`.
- [ ] 1.1 Run preflight: `git status --short --branch` on branch `change/add-worktree-labels`, Depends on changes archived or accepted in flight, `openspec validate add-worktree-labels --strict`, `go version`, `node`/`pnpm` present, `lsof -i :4777` free, scratch `store.dir` in the session scratchpad; verify each item has a recorded result under this group
- [ ] 1.2 Record the user's answer on registering the worktree hooks (register, or `cwd`-only fallback); verify the answer is written here before group 2 starts

## 2. Adapter and hooks (`specwave-harness-adapter`)

- [ ] 2.1 Record `WorktreeCreate` and `WorktreeRemove` fixtures from a real Claude Code session into `testdata/hooks/claude-code/<version>/`; verify fixtures exist and parse
- [ ] 2.2 Normalize them to `worktree.create` / `worktree.remove` with `path` and `branch` in `internal/adapter/claudecode/`, unknown fields kept raw; verify table tests over the fixtures
- [ ] 2.3 Register both hooks in `hooks/hooks.json` with a 2 s timeout (per 1.2); verify the file validates against the plugin hooks schema used by `add-claude-code-plugin`

## 3. Projection (`specwave-go-backend`, `specwave-frontend`, `specwave-qa-engineer`)

- [ ] 3.1 Attribute worktree to agents (event > cwd outside root > none) and carry `Worktree`, `Branch`, `Removed` in `internal/project/` and `web/src/state/store.ts`; verify a golden `testdata/sessions/worktree-*.events.jsonl` with six parallel worktrees passes parity tests in both languages

## 4. UI (`specwave-frontend`)

- [ ] 4.1 Implement pure path shortening helper; verify unit tests for long, short, and Windows paths
- [ ] 4.2 Implement `WorktreeLabel.tsx` on `AgentCard` and full path in `AgentDetail`, text nodes only, with the word "removed" and no placeholder branch; verify component tests, a markup-in-branch test, and that the full path is in the accessible name
- [ ] 4.3 Move labels to `web/src/i18n/en.json` and run axe on a six-worktree fixture in light and dark themes; verify no serious or critical issues

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test`, `pnpm --dir web build`, the golden parity test in both languages, and the NFR-01 load test with worktree hooks in the mix (200 events/s, p99 < 20 ms); verify counts and pass/fail are recorded in the Review group
- [ ] 5.2 Stage 2 contract check: list every worktree field the adapter reads and confirm it in the recorded fixtures, and confirm the response for both hooks is `{}`; verify the list names fixture files
- [ ] 5.3 Stage 4 seam: POST the recorded worktree fixtures to a running `specwave serve` with a scratch store dir and confirm `{}` responses and `worktree.*` events in `events.jsonl`; verify commands and outputs are recorded
- [ ] 5.4 Stage 4 browser: write and run `web/e2e/specs/add-worktree-labels.spec.ts` against `specwave replay testdata/sessions/worktree-*.events.jsonl` on 127.0.0.1, one `test()` per browser-visible scenario titled `worktree-labels › <scenario>` with WHEN/THEN as `test.step()`, full-page screenshot per step, video and trace retain-on-failure, axe per view, light and dark theme, 1280 and 400 (card layout changes), every non-loopback request blocked and logged so any logged request fails; HTML report in `<scratchpad>/add-worktree-labels-e2e/report/` with `open: never`; list `Worktree created`, `Observational response`, and `Attribution from cwd` as `not in e2e` with their Go tests; verify the report path and results table are given to the user
- [ ] 5.5 E2E regression: grep `web/e2e/specs/` for `AgentCard`, `AgentDetail`, `CrewCanvas`, and the card `data-testid`, run only matching titles with `--grep`; verify matches are listed here or recorded as `e2e regression: none open the view`

## 6. Documentation

- [ ] 6.1 Update TRD FR-10 ingest list (per 1.2); verify with `git diff docs/TRD.md`
- [ ] 6.2 Update ARCHITECTURE §10 `hooks.json` (two registrations), §6 projection `Agent` (`Removed`), §12 frontend tree (`WorktreeLabel.tsx`); verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.3 Update `.claude/skills/specwave-hook-contract/SKILL.md` with the fixture-confirmed worktree fields; verify with `git diff .claude/skills`
- [ ] 6.4 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md, openspec/ROADMAP.md and `.claude/skills/specwave-*`; verify its report lists each file as touched or "no drift"
- [ ] 6.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` (acceptance against every delta spec scenario) and `specwave-security-reviewer` (observational responses only, no `git` spawn, harness fields confined to `internal/adapter/`, SEC-09); verify both return ship and the reviewer ends with `VERDICT: pass`
- [ ] 7.2 Record each loop round: findings, owning role, what was rerun, what was reused; verify one line per round or "no loop"
- [ ] 7.3 Write `add-worktree-labels-commit.txt` then `PR-<nn>-add-worktree-labels.md` in the session scratchpad per `operations.apply.guidance` and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters

## Workflow follow-up

- `specwave-docs-keeper` archive sweep against the final state; tick a Review line if it amends anything.
- `openspec validate add-worktree-labels --strict`, then archive; check the main spec Purpose has no TBD and mark ROADMAP row 22 archived with the date.
- Cleanup: stop the `specwave serve`/`replay` this change started by PID, remove scratch store dirs and e2e output, keep the PR body and commit message; add one ticked Review line naming what was removed.
