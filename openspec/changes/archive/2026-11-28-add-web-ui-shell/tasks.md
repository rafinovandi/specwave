# Tasks

## 1. Risk and gates

- [x] 1.1 Record risk level **moderate**: new view and build pipeline in one area; CSP header specified but no token, hook, or projection path; verify the level and reason are written here
- [x] 1.2 Record roles: stage 1 `specwave-frontend` (web/, internal/web), `specwave-release-engineer` (Makefile and CI pnpm step); stage 2 skipped (no harness payload or OpenSpec output); stage 3 skipped (no golden sessions or parity: no reducer yet); stage 4 `specwave-qa-engineer` Playwright + axe on the shell; Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer`; verify each skip reason is stated
- [x] 1.3 Record skills: `specwave-invariants`, `specwave-design-system`, `frontend-design`; note any missing; verify the list is in each brief
- [x] 1.4 Run preflight: branch `change/add-web-ui-shell`, `bootstrap-go-skeleton` archived or accepted in flight, `openspec validate add-web-ui-shell --strict`, `go version`, `node --version` ≥ 18, `pnpm --version`, `lsof -i :4777` free; verify results are recorded here
  - Preflight 2026-11-28: worktree `.claude/worktrees/add-web-ui-shell` on `change/add-web-ui-shell`, clean; `bootstrap-go-skeleton` merged to main (PR #5, archive pending); validate --strict pass; go1.24.1, node v20.19.0, pnpm 10.33.4, port 4777 free. Skills listed are present in the session.

## 2. Web project

- [x] 2.1 Scaffold `web/` with Preact, TypeScript, Vite, pnpm lockfile; verify `pnpm --dir web build` emits `web/dist/index.html`
  - Evidence: `web/` (Preact 10.29.8, Vite 7.3.8, TypeScript 5.9.3, pnpm 10.33.4, `web/pnpm-lock.yaml`); `pnpm --dir web build` wrote `web/dist/index.html` (11 files, 130.9 KB; JS 8.4 KB gzip). Vite 7 rather than 8: Vite 8 hard-depends on lightningcss (MPL-2.0).
- [x] 2.2 Extract tokens from `site/index.html` into `web/tokens/tokens.json` and generate `tokens.css`; verify generated light and both dark blocks match the prototype values with a diff script
  - Evidence: `web/tokens/tokens.json` -> `web/scripts/tokens.mjs` -> `web/src/tokens.css` (both dark blocks rendered from one list). `pnpm --dir web tokens:diff-prototype`: "tokens match ../site/index.html: light 58, media dark 40, data-theme dark 40 declarations"; same diff runs in `scripts/tokens.test.mjs`, which also proves a planted drift is caught.
- [x] 2.3 Add a stylelint rule forbidding colour literals in `web/src/components`; verify it fails on a planted literal
  - Evidence: dependency-free rule in `web/scripts/lint-lib.mjs` (`pnpm --dir web lint`), not stylelint: stylelint 17 pulls argparse (Python-2.0), mdn-data (CC0-1.0) and MIT-0 packages. Planted `src/components/planted.css` with `#ff0000`, `rgb()`, `hsl()` -> 3 problems, exit 1; removed -> exit 0. Unit tests cover hex, rgb(a), hsl, oklch, named, custom-property literals.
- [x] 2.4 Build the layout with the six FR-80 regions and labelled empty states, mark and favicon from `assets/logo/` unchanged; verify a component test renders every region
  - Evidence: `src/components/App.tsx` + `ApprovalInbox`, `ChangeSwitcher` (nav), `ChangeBoard`, `StagePipeline`, `CrewCanvas` with `Agent details` (aside), `MessageStream`; mark and favicon imported from `assets/logo/` unchanged. `src/components/App.test.tsx` (7 tests) renders every region as a named landmark with heading, empty text, and control.

## 3. Theme and accessibility

- [x] 3.1 Implement system theme plus persisted override toggle with an accessible name and state word; verify component tests for system dark, override light, reload persistence, and the announced state
  - Evidence: `src/theme.ts`, `src/components/ThemeToggle.tsx` (name "Theme: Light|Dark"); `src/theme.test.tsx` (9 tests): system dark -> `--bg` #0F1115, override light under dark OS -> #FAFAFA, reload keeps light, announced state word, live system change, invalid stored value, storage failure, only the theme key stored.
- [x] 3.2 Add a global `prefers-reduced-motion` rule zeroing transitions and animations; verify a component test under the emulated media query
  - Evidence: `@media (prefers-reduced-motion: reduce)` in `src/styles/global.css`; `src/motion.test.tsx` emulates the media query (happy-dom) and asserts computed animation and transition durations are 0s on every shell control; control case shows 120ms/160ms without the preference.
- [x] 3.3 Self-host Inter and JetBrains Mono (subset, under 300 KB); verify the built bundle references no external font URL (`grep -r 'fonts.googleapis' web/dist` is empty)
  - Evidence: Inter and JetBrains Mono variable Latin subsets (normal style) in `web/public/fonts` with `OFL-Inter.txt`, `OFL-JetBrainsMono.txt`, 86.6 KB of the 300 KB budget (enforced by `scripts/check-dist.mjs`). `grep -r fonts.googleapis web/dist` printed nothing (exit 1). Headless Chrome against `specwave serve`: no console or CSP messages.
- [x] 3.4 Add focus styles and keyboard order; verify a component test tabs through the toggle and empty-state controls
  - Evidence: global `:focus-visible` outline in `--focus` (contrast >= 5.5:1 both themes, asserted in `scripts/tokens.test.mjs`); `src/keyboard.test.tsx` (4 tests): Tab order theme toggle -> 7 empty-state controls in reading order -> body; Enter and Space toggle the theme; Enter/Space open and close a hint.

## 4. Embedding

- [x] 4.1 Add `internal/web` with `go:embed` and a committed placeholder dist; verify `go build` works without running pnpm
  - Evidence: `internal/web/web.go` embeds `all:bundle`; committed `internal/web/bundle/placeholder/` is served until `pnpm --dir web build` copies `web/dist` to git-ignored `internal/web/bundle/dist`. Clean copy (tracked files only, no node_modules, no dist): `CGO_ENABLED=0 go build ./cmd/specwave`, `go vet ./...`, `go test -race ./...` all pass ("built UI embedded: false").
- [x] 4.2 Serve `/` with CSP, `nosniff`, and `Referrer-Policy`; verify a Go handler test asserts the exact CSP string on `/` and on an asset
  - Evidence: `internal/web/web_test.go` asserts the exact CSP string (one header value), `nosniff`, `Referrer-Policy: no-referrer` on `/`, on JS/CSS/SVG/font assets, on 404/405/304, and on the embedded bundle; `internal/api` test confirms `GET /` has the CSP and `GET /healthz` is still JSON. `go test -race ./internal/web/... ./internal/api/...` ok.
  - Loop round 1 (stage 5 SEC-08 finding): `internal/api` now mounts `mux.Handle("/", web.Handler())` for every method, so `POST /`, `OPTIONS /`, `PUT /assets/x.js` get the web handler's 405 with the exact CSP, `nosniff`, `no-referrer`, and `Allow: GET, HEAD` (previously the mux's bare 405). `TestDashboardRoute` asserts this per method and fails against the old `GET /` mount; `/healthz` still returns its JSON. `go test -race -count=1 ./internal/api/ ./internal/web/` ok.
- [x] 4.3 Update `make build` and CI to run the token and web build first (owner `specwave-release-engineer`); verify CI produces a binary that serves the real bundle
  - 2026-11-28: PR #7 CI "lint and test" green (push + pull_request), including pnpm install/lint/test, make build and make smoke ("GET / serves the built UI with a CSP").
  - Done (local): `Makefile` `web` installs with `--frozen-lockfile` when `web/node_modules` is missing, then `pnpm --dir web build` (tokens, tsc, Vite, check-dist, stage into `internal/web/bundle/dist`); `make lint`/`make test` add `pnpm --dir web lint`/`test` only when `web/package.json` and `web/node_modules` exist (`WEB_CHECKS=0` skips them); `make clean` also removes `web/dist` and `internal/web/bundle/dist`; new `make smoke` checks the binary is under 25 MB and that `serve` answers `GET /` with `web/dist/index.html` byte-for-byte plus a CSP header. `ci.yml`: pnpm/action-setup@v4 (version from `packageManager`), setup-node@v4 Node 22 with pnpm cache on `web/pnpm-lock.yaml`, `pnpm --dir web install --frozen-lockfile`, `pnpm --dir web lint`, `pnpm --dir web test`, `make lint test WEB_CHECKS=0`, `make build`, `make smoke`.
  - Local evidence 2026-11-28: `make clean && make build` ok, then `make smoke` "dist/specwave is 6759938 bytes ... GET / serves the built UI with a CSP"; `make lint test` ok (web 107 tests); the CI step sequence under Node v22.23.5 in a fresh copy ok; fresh copy without `web/node_modules`: `make lint test` skips web and passes, `make build` installs (69 packages) then builds and smoke passes; copy without `web/`: `make lint test` and `make build` pass on the placeholder; negative check: placeholder binary fails `make smoke` ("GET / is not web/dist/index.html"); `ruby -ryaml` parses `ci.yml`.
  - Pending: CI run on the branch after the PR is opened; tick when the `Smoke test the binary` step passes there.

## 5. Browser check (stage 4)

- [x] 5.1 Write `web/e2e/specs/add-web-ui-shell.spec.ts` with one test per `dashboard-shell` scenario the browser can show (titles `dashboard-shell › <scenario>`, WHEN/THEN as steps, screenshot per step), run against `specwave serve` on 127.0.0.1 with a scratch store dir, at 1280 and 400 (layout change), light and dark, reduced motion, axe per view, non-loopback requests blocked and failing the run; verify the run passes and the report is written to the session scratchpad
  - Evidence 2026-11-28: `web/e2e/specs/add-web-ui-shell.spec.ts`, `web/e2e/playwright.add-web-ui-shell.config.ts`, `web/e2e/add-web-ui-shell.setup.ts`, `web/e2e/support/{server,fixtures}.ts`. Global setup runs `make build`, then `dist/specwave serve --port <free port, never 4777>` from a scratch project under `$SW_E2E_OUT/project` (its own `.specwave`), and stops it after the run (SIGTERM, exit 0). 9 scenarios x 5 projects (`1280-light`, `1280-dark`, `400-light`, `400-dark`, `1280-light-reduced-motion`), Chromium 159 headless shell: "45 passed (28.3s)"; 60 axe scans, 0 violations (color-contrast "incomplete" on the crew canvas dot field, so the Axe scan test also measures it: worst 4.70:1, needs 4.5); blocked non-loopback requests: 0. Negative controls: a planted external navigation fails the test and global teardown (exit 1); a planted inline script is caught as a CSP violation. HTML report in the session scratchpad `add-web-ui-shell-e2e/report/` (open: never). Dev deps `@playwright/test` 1.65.1 (Apache-2.0), `@axe-core/playwright` 4.14.1 + `axe-core` 4.14.1 (MPL-2.0, test-only, user decision 2026-11-28); not in `web/dist`.
  - e2e regression: none open the view (no other spec under `web/e2e/specs/`).
  - Not in e2e: "Lint for literal colours" (build-time lint; `web/scripts/lint.test.mjs`, `pnpm --dir web lint`, task 2.3); "Header present", exact CSP string (Go `TestCSPConstant`, `TestHandlerServesFilesWithHeaders` in `internal/web/web_test.go`, `TestDashboardRoute` in `internal/api/api_test.go`, task 4.2; the e2e "No CSP violations" test also asserts the exact header as its precondition).
- [x] 5.2 Record "e2e regression: none open the view" (first UI change); list "not in e2e: exact CSP string — covered by Go test 4.2"; give the user the results table and `npx playwright show-report <dir>`; verify the user has had the report
  - 2026-11-28: results table and report path shown to the user in chat; no review findings returned.

## 6. Tests

- [x] 6.1 Run the TEST SCOPE for moderate risk: `pnpm --dir web test` (shell, theme, layout files), `pnpm --dir web lint`, `go test -race ./internal/web/...`; verify all pass and record counts in the Review group
  - Evidence (stage 1, web and internal/web): `pnpm --dir web test` 7 files, 107 tests passed; `pnpm --dir web lint` ok (3 stylesheets, 18 source files, index.html, tsc, tokens up to date); `go test -race ./internal/web/...` 7 tests (22 with subtests) ok; full `go vet ./...` and `go test -race ./...` ok.

## 7. Documentation

- [x] 7.1 Update ARCHITECTURE §4, §11, §12, §14 (token source, `internal/web` handler, extra headers, web build step); verify grep finds `tokens.json` in §12
  - Evidence 2026-11-28: §4 tree (`internal/web/bundle/{placeholder,dist}`, `web/{tokens/tokens.json,scripts,public/fonts,e2e}`, CI line) plus a paragraph on the staged embed and the `web/src/brand.ts` name copy; §8 Others row `GET /`; §11 CSP row amended (every response, lint and dist check) and a new `nosniff` / `Referrer-Policy` row; §12 tree rewritten to the shipped shell (App, Header, Region, EmptyState, ThemeToggle, theme.ts, brand.ts; `state/`, SteerComposer, AgentCard, StatusBadge marked planned) and bullets for tokens, theme (`specwave.theme`), fonts, build, serving; §14 `web` target steps, web toolchain, `web-install`/`web-lint`/`web-test`/`smoke` targets, `WEB_CHECKS`, `clean`, three name copies, CI pnpm steps; §15 placeholder-binary row; §16 ADR-021 (MPL-2.0 test-only exception, user decision) and ADR-022 (UI build). `grep -n tokens.json docs/ARCHITECTURE.md` hits lines 666, 668, 699, 708 inside §12 (lines 661-715).
- [x] 7.2 Update TRD §14 font note (self-hosted); verify the wording matches the shipped fonts
  - Evidence: TRD §14 Fonts bullet names variable-weight Latin subsets, normal style only, fontsource 5.3.0, `web/public/fonts` with OFL texts, no Google Fonts; matches `web/public/fonts/README.txt` and the two `.woff2` files. Same bullet list gains the MPL-2.0 test-only exception (ADR-021). TRD §7.2 gains the `GET /` row to stay in step with ARCHITECTURE §8.
- [x] 7.3 Update CLAUDE.md "Landing page prototype" and `.claude/skills/specwave-design-system` to name `web/tokens/tokens.json` as token source; verify grep finds it in both
  - 2026-11-28 orchestrator applied the drafted CLAUDE.md patch (MPL-2.0 test-only exception is the user's own decision from 2026-11-28; `--text-faint` and token-source notes).
  - Done: `.claude/skills/specwave-design-system/SKILL.md` (token source, generator and prototype diff, lint, `--text-faint` below 4.5:1 never for text, shell components, theme key, headers, fonts, i18n status); `grep -n tokens.json` hits lines 3, 8, 14. `.claude/skills/specwave-invariants/SKILL.md` Licensing (MPL-2.0 test-only exception), name copies, headers.
- [x] 7.4 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
  - Evidence: sweep report returned to the orchestrator 2026-11-28, one line per file. Touched: ARCHITECTURE, TRD, README (Development commands), CONTRIBUTING (licence exception), ROADMAP row 05, design-system and invariants skills, this change's proposal and design. No drift: RESEARCH (no risk resolved, no new claim), README feature list vs TRD §3.1, TRD §13, event-model / hook-contract / openspec-contract skills, `site/index.html`. ADR numbering: ADR-021/020 are next on this branch; the in-flight `add-crewevent-schema` worktree also uses ADR-021/020, so whichever merges second renumbers.
- [x] 7.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing
  - Evidence: `git diff --stat -- assets/logo docs/LOGO.md` and `git diff --stat main -- assets/logo docs/LOGO.md` both print nothing; no untracked files under `assets/logo`.

## 8. Review

- [x] 8.1 Stage 5 gate (moderate): `specwave-qa-engineer` checks every `dashboard-shell` scenario against unit and e2e evidence; verify ship or do-not-ship with the minimum fix set
  - 2026-11-28 `specwave-qa-engineer`: round 0 do-not-ship (mux 405 without CSP, SEC-08); after round 1 VERDICT ship, 11/11 scenarios, 8/8 requirements, e2e 45/45 (10 rerun + 35 reused), vitest 107/107, licences clean.
- [x] 8.2 Record each loop round here (findings, owner, rerun, reused); verify one line per round or "no loop"
  - Round 1: QA found mux 405 lacked CSP/Referrer-Policy; frontend mounted web.Handler at "/" and table-tested every method; reran Go api/web tests, smoke, live probe, 2 e2e titles; other evidence reused. ADRs renumbered 019/020 → 021/022 at merge (main took 019/020 from add-crewevent-schema).
- [x] 8.3 Write `add-web-ui-shell-commit.txt` and `PR-05-add-web-ui-shell.md` in the session scratchpad and show both raw; verify nothing is committed until the user says so
  - Commit message and PR body written to the session scratchpad delivery folder and shown with the PR.
- [x] 8.4 Archive sweep 2026-11-28: CLAUDE.md "Current state" paragraph that this change extended was rewritten to cover every merged change (the shell is still described as six labelled empty regions with no live data); README status line now lists the shell among what builds today.

## Workflow follow-up

- Run the archive docs-keeper sweep; tick a Review line if it moved anything.
- Cleanup before the move: servers and Vite dev servers started (by PID), Playwright output and scratch store dirs in the scratchpad (keep PR body and commit message); add one ticked Review line.
- `openspec validate add-web-ui-shell --strict`, then archive; check `openspec/specs/dashboard-shell/spec.md` Purpose and mark row 05 archived in ROADMAP.md.
