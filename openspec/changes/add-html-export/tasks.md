# Tasks

## 1. Risk and gates

- Risk: **high**. This change covers export and redaction (SEC-marked in ROADMAP) and adds a new token-gated route and a new CLI command.
- Roles:
  - Stage 1: `specwave-go-backend` (export, cmd, api) and `specwave-frontend` (export entry).
  - Stage 3: `specwave-qa-engineer` (secret fixture export, determinism).
  - Stage 4: `specwave-qa-engineer` (offline Playwright).
  - Docs: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- Skipped:
  - Stage 2: no harness payload or OpenSpec field is read directly; export reads stored events only.
- Skills: specwave-invariants, specwave-event-model, specwave-design-system, golang-patterns, golang-testing, frontend-design.
- [ ] 1.1 Preflight:
  - `git status --short --branch` on branch `change/add-html-export`.
  - `add-ui-live-state` and `add-secret-redaction` are archived, or the user accepts them as in flight. Note whether `add-session-replay` is present.
  - `openspec validate add-html-export --strict` passes.
  - `go`, `node` and `pnpm` are present.
  - `lsof -i :4777` is empty.
  - A scratch `store.dir` is set.

  Verify: results recorded under this task.
- [ ] 1.2 Get the user's decision on the export CSP (a meta tag with one script hash; proposal Impact "Pending user decision") before task 2.1. Verify: answer recorded in proposal Impact.

## 2. Export bundle (`specwave-frontend`)

- [ ] 2.1 Add an `export.html` Vite entry with inlined assets and the CSP meta tag approved in 1.2, embedded through `internal/web`. Verify: the built file contains exactly one script and the CSP hash matches it.
- [ ] 2.2 Bootstrap the store from an inline JSON events block using the shared reducer: the replay driver when available, otherwise fold to the final state. Verify: the final state equals the projector golden output.

## 3. Assembly and redaction (`specwave-go-backend`)

- [ ] 3.1 Implement `internal/export` with a per-kind metadata allowlist for redacted mode, and escape `<` when inlining. Verify: tests show a fixture with secrets and prompts yields no match in either output file.
- [ ] 3.2 Implement content mode: keep the masked content and show a visible "includes content" label. Verify: golden test.
- [ ] 3.3 Make output deterministic for identical inputs. Verify: two runs produce identical bytes.

## 4. Entry points (`specwave-go-backend`)

- [ ] 4.1 Add `specwave export [--session] [-o] [--include-content]`, writing the HTML file and `events.jsonl`. Verify: CLI tests for latest, an explicit id and an unknown id.
- [ ] 4.2 Add the token-gated `GET /v1/export?session=&content=0|1`. Verify: contract tests for 200 and 401.
- [ ] 4.3 Require a per-export opt-in even when `export.redact: false`. Verify: test.

## 5. Tests (`specwave-qa-engineer`)

- [ ] 5.1 TEST SCOPE high. Run on the branch and record the counts in the Review group:
  - `go vet ./...`
  - `go test -race ./...`
  - `pnpm --dir web test`
  - the golden parity test

  The hook path is unchanged, so record "NFR-01 load test: not run, hook path unchanged".
- [ ] 5.2 Grep a default export of the secret fixture session for every fixture secret and every prompt string. Verify: zero matches.

## 6. Browser check (`specwave-qa-engineer`)

- [ ] 6.1 Write `web/e2e/specs/add-html-export.spec.ts` that opens the export from `file://`.
  - One `test()` per spec scenario the browser can show, titled `session-export › <scenario>`.
  - A screenshot after every step.
  - An axe scan.
  - Light and dark themes.
  - Viewport 1280; 400 skipped because the layout is unchanged.
  - Every network request is blocked and logged; any logged request fails the run.

  Verify: report at `<scratchpad>/add-html-export-e2e/report/`.
- [ ] 6.2 E2E regression: grep `web/e2e/specs/` for the export entry and the views it renders, then run only the matching titles. Verify: list recorded, or "e2e regression: none open the view".
- [ ] 6.3 Give the user the result table and the report path. List the HTTP-only scenarios as `not in e2e: <reason>`, each with its Go test. Verify: table shown.

## 7. Documentation (`specwave-docs-keeper`)

- [ ] 7.1 Check TRD §4.5, §7.1 `specwave export`, §7.2 `/v1/export` and §7.3 `export.redact` against the CLI and contract tests. Verify: diff or "no drift".
- [ ] 7.2 Update ARCHITECTURE §8 Others, §11 CSP row (export variant) and §12 export driver. Add the export-CSP ADR row in §16. Verify: diff.
- [ ] 7.3 Check the README "Replay and export" bullet. Verify: diff or "no drift".
- [ ] 7.4 Add the export CSP note to `.claude/skills/specwave-design-system`. Verify: diff.
- [ ] 7.5 Run the docs-keeper sweep. Verify: sweep report.
- [ ] 7.6 Check that `git diff --stat -- assets/logo docs/LOGO.md` is empty.

## 8. Review

- [ ] 8.1 Stage 5 gate: `specwave-qa-engineer` returns ship. Verify: verdict recorded here.
- [ ] 8.2 Stage 5 gate: `specwave-security-reviewer` returns `VERDICT: pass` for SEC-06, SEC-08, SEC-09 and FR-71. Verify: verdict recorded here.
- [ ] 8.3 Record each loop round, or "no loop". Verify: lines present.
- [ ] 8.4 Write `add-html-export-commit.txt` and `PR-<nn>-add-html-export.md` in the scratchpad and show both raw. Verify: both shown; nothing committed.

## Workflow follow-up

- Archive after the security reviewer passes: run the docs-keeper sweep, then `openspec validate add-html-export --strict`, then archive.
- After archive, confirm the main spec has a Purpose and mark the ROADMAP row archived.
- Clean up only this change's worktree, servers, exports and e2e output.
