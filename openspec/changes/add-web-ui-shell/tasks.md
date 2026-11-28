# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **moderate**: new view and build pipeline in one area; CSP header specified but no token, hook, or projection path; verify the level and reason are written here
- [ ] 1.2 Record roles: stage 1 `specwave-frontend` (web/, internal/web), `specwave-release-engineer` (Makefile and CI pnpm step); stage 2 skipped (no harness payload or OpenSpec output); stage 3 skipped (no golden sessions or parity: no reducer yet); stage 4 `specwave-qa-engineer` Playwright + axe on the shell; Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer`; verify each skip reason is stated
- [ ] 1.3 Record skills: `specwave-invariants`, `specwave-design-system`, `frontend-design`; note any missing; verify the list is in each brief
- [ ] 1.4 Run preflight: branch `change/add-web-ui-shell`, `bootstrap-go-skeleton` archived or accepted in flight, `openspec validate add-web-ui-shell --strict`, `go version`, `node --version` ≥ 18, `pnpm --version`, `lsof -i :4777` free; verify results are recorded here

## 2. Web project

- [ ] 2.1 Scaffold `web/` with Preact, TypeScript, Vite, pnpm lockfile; verify `pnpm --dir web build` emits `web/dist/index.html`
- [ ] 2.2 Extract tokens from `site/index.html` into `web/tokens/tokens.json` and generate `tokens.css`; verify generated light and both dark blocks match the prototype values with a diff script
- [ ] 2.3 Add a stylelint rule forbidding colour literals in `web/src/components`; verify it fails on a planted literal
- [ ] 2.4 Build the layout with the six FR-80 regions and labelled empty states, mark and favicon from `assets/logo/` unchanged; verify a component test renders every region

## 3. Theme and accessibility

- [ ] 3.1 Implement system theme plus persisted override toggle with an accessible name and state word; verify component tests for system dark, override light, reload persistence, and the announced state
- [ ] 3.2 Add a global `prefers-reduced-motion` rule zeroing transitions and animations; verify a component test under the emulated media query
- [ ] 3.3 Self-host Inter and JetBrains Mono (subset, under 300 KB); verify the built bundle references no external font URL (`grep -r 'fonts.googleapis' web/dist` is empty)
- [ ] 3.4 Add focus styles and keyboard order; verify a component test tabs through the toggle and empty-state controls

## 4. Embedding

- [ ] 4.1 Add `internal/web` with `go:embed` and a committed placeholder dist; verify `go build` works without running pnpm
- [ ] 4.2 Serve `/` with CSP, `nosniff`, and `Referrer-Policy`; verify a Go handler test asserts the exact CSP string on `/` and on an asset
- [ ] 4.3 Update `make build` and CI to run the token and web build first (owner `specwave-release-engineer`); verify CI produces a binary that serves the real bundle

## 5. Browser check (stage 4)

- [ ] 5.1 Write `web/e2e/specs/add-web-ui-shell.spec.ts` with one test per `dashboard-shell` scenario the browser can show (titles `dashboard-shell › <scenario>`, WHEN/THEN as steps, screenshot per step), run against `specwave serve` on 127.0.0.1 with a scratch store dir, at 1280 and 400 (layout change), light and dark, reduced motion, axe per view, non-loopback requests blocked and failing the run; verify the run passes and the report is written to the session scratchpad
- [ ] 5.2 Record "e2e regression: none open the view" (first UI change); list "not in e2e: exact CSP string — covered by Go test 4.2"; give the user the results table and `npx playwright show-report <dir>`; verify the user has had the report

## 6. Tests

- [ ] 6.1 Run the TEST SCOPE for moderate risk: `pnpm --dir web test` (shell, theme, layout files), `pnpm --dir web lint`, `go test -race ./internal/web/...`; verify all pass and record counts in the Review group

## 7. Documentation

- [ ] 7.1 Update ARCHITECTURE §4, §11, §12, §14 (token source, `internal/web` handler, extra headers, web build step); verify grep finds `tokens.json` in §12
- [ ] 7.2 Update TRD §14 font note (self-hosted); verify the wording matches the shipped fonts
- [ ] 7.3 Update CLAUDE.md "Landing page prototype" and `.claude/skills/specwave-design-system` to name `web/tokens/tokens.json` as token source; verify grep finds it in both
- [ ] 7.4 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
- [ ] 7.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 8. Review

- [ ] 8.1 Stage 5 gate (moderate): `specwave-qa-engineer` checks every `dashboard-shell` scenario against unit and e2e evidence; verify ship or do-not-ship with the minimum fix set
- [ ] 8.2 Record each loop round here (findings, owner, rerun, reused); verify one line per round or "no loop"
- [ ] 8.3 Write `add-web-ui-shell-commit.txt` and `PR-05-add-web-ui-shell.md` in the session scratchpad and show both raw; verify nothing is committed until the user says so

## Workflow follow-up

- Run the archive docs-keeper sweep; tick a Review line if it moved anything.
- Cleanup before the move: servers and Vite dev servers started (by PID), Playwright output and scratch store dirs in the scratchpad (keep PR body and commit message); add one ticked Review line.
- `openspec validate add-web-ui-shell --strict`, then archive; check `openspec/specs/dashboard-shell/spec.md` Purpose and mark row 05 archived in ROADMAP.md.
