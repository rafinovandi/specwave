# Tasks

## 1. Risk and gates

- Risk level: **high** — the change adds the `change.sync` fold to the projector in Go and TypeScript (replay compatibility, NFR-07) and a concurrent poller goroutine feeding the pipeline.
- Roles: stage 1 `specwave-openspec-integration` (`internal/enrich/openspec/`, CLI fixtures), `specwave-go-backend` (projector fold), `specwave-frontend` (TS reducer mirror); stage 2 `specwave-openspec-integration` (every CLI field used exists in the 1.17.x and 2.2.x fixtures); stage 3 `specwave-qa-engineer` (reconcile goldens, parity, load test during reconciliation); stage 4 `specwave-qa-engineer` (CLI seam against a real `openspec` 2.2 in a temp repo); docs `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`.
- Skipped: browser e2e in stage 4 — no browser surface (`add-stage-pipeline-ui` and `add-change-board` own display).
- Open decision: the `openspec --version` call needs the user's confirmation as an ADR-009 clarification (proposal Impact); task 3.5 follows the answer.
- Skills: `specwave-invariants`, `specwave-openspec-contract`, `specwave-event-model`, `golang-patterns`, `golang-testing`.
- [ ] 1.1 Run preflight: `git status --short --branch` on branch `change/add-openspec-reconciler`, Depends on changes archived or accepted in flight, `openspec validate add-openspec-reconciler --strict`, `go version`, `node`/`pnpm` present (TS reducer), `openspec --version` present for fixture capture, `lsof -i :4777` free, scratch `store.dir` in the session scratchpad; verify each item has a recorded result under this group
- [ ] 1.2 Record the user's answer on `openspec --version` (accepted as metadata, or replaced by the JSON-field fallback); verify the answer is written here before task 3.5 starts

## 2. CLI contract fixtures (`specwave-openspec-integration`)

- [ ] 2.1 Record `openspec list --json`, `openspec status --all --json`, and `openspec --version` outputs for 1.17.x and 2.2.x into `testdata/openspec/<version>/cli/`; verify each JSON file parses
- [ ] 2.2 Implement lenient decoders for both commands in `internal/enrich/openspec/`; verify table tests over both versions and a fixture with unknown fields

## 3. Poller (`specwave-openspec-integration`)

- [ ] 3.1 Implement CLI runner with 3 s timeout, cwd = session cwd, and skip-if-running; verify tests with a fake slow binary on `PATH`
- [ ] 3.2 Implement cadence: immediate on reconcile request, every `openspec.poll_seconds` while active within 60 s; verify tests with a fake clock
- [ ] 3.3 Diff CLI views and emit `change.sync` only for changed changes; verify two identical polls produce one event
- [ ] 3.4 Detect `openspec/changes/archive/YYYY-MM-DD-<id>/` folders by directory name only and emit archive completion; verify a temp-dir test and that no file inside is opened
- [ ] 3.5 Record OpenSpec missing, error, and version notices in session state per the decision in 1.2; verify tests with no binary, a failing binary, and version 3.0.0

## 4. Projection (`specwave-go-backend`, `specwave-frontend`, `specwave-qa-engineer`)

- [ ] 4.1 Fold `change.sync` in `internal/project/` and mirror it in `web/src/state/store.ts`: per-stage status from the artifact graph, apply running rule, CLI wins over inference; verify golden `testdata/sessions/reconcile-*.events.jsonl` in Go and TypeScript parity tests
- [ ] 4.2 Add a load test running reconciliation during 200 hook events/s; verify hook p99 stays under 20 ms

## 5. Tests

- [ ] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test`, the golden parity test in both languages, and the NFR-01 load test from 4.2; verify counts and pass/fail are recorded in the Review group
- [ ] 5.2 Stage 2 contract check: list every OpenSpec JSON field the decoders read and confirm it exists in both the 1.17.x and 2.2.x fixtures; verify the list is recorded with fixture file names
- [ ] 5.3 Stage 4 seam check: in a temp repo with `openspec init`, run `specwave serve` with a scratch store dir, create a change and tick a task with the real CLI, and confirm `change.sync` appears in `events.jsonl` within 5 s; then archive it and confirm the archived event; list browser scenarios as `not in e2e: no browser surface`; verify commands and outputs are recorded

## 6. Documentation

- [ ] 6.1 Update ARCHITECTURE §7.1 (diff-before-emit, archive detection by directory listing, version check), §6 (session OpenSpec notice fields), §15 (failure rows), and add the ADR-009 clarification row to §16 if 1.2 accepted it; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.2 Update RESEARCH §2 observed JSON shapes to **[verified]** with date and versions, and TRD FR-26 notice wording if it changed; verify with `git diff docs/RESEARCH.md docs/TRD.md` and that claim tags remain on every changed line
- [ ] 6.3 Update `.claude/skills/specwave-openspec-contract/SKILL.md` (`--version` use, fixture path); verify with `git diff .claude/skills`
- [ ] 6.4 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md, openspec/ROADMAP.md and `.claude/skills/specwave-*`; verify its report lists each file as touched or "no drift"
- [ ] 6.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 7. Review

- [ ] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` (acceptance against every delta spec scenario) and `specwave-security-reviewer` (fixed CLI arguments, no shell interpolation of change ids, no markdown read, fail-open on the hook path); verify both return ship and the reviewer ends with `VERDICT: pass`
- [ ] 7.2 Record each loop round: findings, owning role, what was rerun, what was reused; verify one line per round or "no loop"
- [ ] 7.3 Write `add-openspec-reconciler-commit.txt` then `PR-<nn>-add-openspec-reconciler.md` in the session scratchpad per `operations.apply.guidance` and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters

## Workflow follow-up

- `specwave-docs-keeper` archive sweep against the final state; tick a Review line if it amends anything.
- `openspec validate add-openspec-reconciler --strict`, then archive; check the main spec Purpose has no TBD and mark ROADMAP row 19 archived with the date.
- Cleanup: stop the `specwave serve` this change started by PID, remove the temp OpenSpec repo and scratch store dirs, keep the PR body and commit message; add one ticked Review line naming what was removed.
