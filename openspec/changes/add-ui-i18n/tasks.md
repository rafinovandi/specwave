# Tasks

## 1. Risk and gates

- Risk level: **moderate**. Touches every component's strings and adds a header control; no projection, schema, or server behaviour change beyond exposing `ui.language` in session settings.
- Stage 1: `specwave-frontend` owns `web/src/i18n/`, the switcher, and string extraction; `specwave-go-backend` exposes `ui.language` in `/v1/state` session settings (one small task, disjoint files). Stage 2: skipped, no harness or OpenSpec field is read. Stage 3: skipped, no golden or parity change (locale is outside the CrewEvent store). Stage 4: `specwave-qa-engineer` (Playwright, browser surface, layout changes). Stage 5: `specwave-qa-engineer`.
- Skipped: Stages 2 and 3, reasons above.
- Skills: `specwave-invariants`, `specwave-design-system`, `frontend-design`.
- Preflight result: _recorded at apply_.

- [ ] 1.1 Run preflight: `git status --short --branch` on `change/add-ui-i18n`; `add-ui-live-state` archived; `openspec validate add-ui-i18n --strict` passes; `node`, `pnpm`, `go version` present; `lsof -i :4777` free; scratch `store.dir`. Verify by filling the preflight line above

## 2. Locale infrastructure (specwave-frontend; 2.3 specwave-go-backend)

- [ ] 2.1 Add `web/src/i18n/index.ts` with lookup, `{name}` interpolation, `Intl.PluralRules`, and a locale signal; verify unit tests for lookup, missing-key fallback to English, and plurals
- [ ] 2.2 Resolve the initial language from `ui.language` and browser preferences with a `localStorage` `specwave.lang` override; verify unit tests for `en`, `id`, `auto` with `id-ID`, `auto` with `fr-FR`, and a stored choice
- [ ] 2.3 Expose `ui.language` in `/v1/state` session settings; verify `go test ./internal/api/...` asserts the field for each config value

## 3. Translations

- [ ] 3.1 Extract every user-facing string, including status words and aria labels, into `en.json`; verify the literal-string check passes on all components
- [ ] 3.2 Write `id.json` with full coverage, keeping stage ids and tool names untranslated; verify the key-parity check passes
- [ ] 3.3 Add the translation check script (key parity and literal scan) to CI; verify it fails on a fixture with a missing key and on one with a literal string

## 4. Switcher and behaviour

- [ ] 4.1 Add the header language switcher, keyboard operable with a visible focus ring and an `aria-live` announcement; verify a component test switches with the keyboard and keeps the selected agent and stream connection
- [ ] 4.2 Render translated status words next to their unchanged icons; verify a component test for each status in both locales
- [ ] 4.3 Keep agent-originated text untouched and rendered as text; verify a component test renders an English brief and a brief containing `<b>bold</b>` under the Indonesian locale and asserts literal text and no created element

## 5. Tests

- [ ] 5.1 Run only the affected tests: `pnpm --dir web test` for `web/src/i18n/**` and every component file that imports `i18n` (found by grep over `web/src`), plus `go test -race ./internal/api/...`; verify all pass and record counts in the Review group

## 6. Browser check (stage 4)

- [ ] 6.1 Write `web/e2e/specs/add-ui-i18n.spec.ts` against `specwave demo` on `127.0.0.1`: one `test()` per browser-visible scenario titled `dashboard-i18n › <scenario>`, each WHEN/THEN a `test.step()` with a full-page screenshot; `screenshot: 'on'`, video and trace retain-on-failure; axe per view in both locales; light and dark; 1280 and 400 (layout changes with longer Indonesian strings); every non-loopback request blocked and failing the run; report to the scratchpad `add-ui-i18n-e2e/report/` with `open: 'never'`. "Locale parity" and "No literal strings" are `not in e2e: CI script, covered by 3.3`. Verify the run passes with no overflow and no serious axe issue
- [ ] 6.2 Grep `web/e2e/specs/` for the header and any component whose strings moved, and run only matching titles with `--grep`; verify each match is listed here by file and title, or record `e2e regression: none open the view`
- [ ] 6.3 Give the user the e2e table (scenario, viewport, theme, pass/fail, absolute video and screenshot paths) and the report `index.html` path with `npx playwright show-report <dir>`; verify the user has received it before stage 5

## 7. Documentation

- [ ] 7.1 Align TRD §5.11 FR-82 and §7.3 `ui.language` with the shipped values; verify with `git diff docs/TRD.md`
- [ ] 7.2 Describe the i18n module and `specwave.lang` in ARCHITECTURE §12; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 7.3 Document `ui.language` and the switcher in the README; verify the documented values match TRD §7.3
- [ ] 7.4 Update the i18n section of `.claude/skills/specwave-design-system/SKILL.md`; verify with `git diff .claude/skills`
- [ ] 7.5 Run the `specwave-docs-keeper` sweep; verify its report lists each file as amended or "no drift"
- [ ] 7.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 8. Review

- [ ] 8.1 Stage 5 gate (moderate): `specwave-qa-engineer` checks evidence against every delta-spec scenario on one stable snapshot; verify it returns ship
- [ ] 8.2 Record each loop round (findings, owning role, what was rerun or reused); verify one line per round, or "no loop"
- [ ] 8.3 Write `add-ui-i18n-commit.txt` and `PR-<nn>-add-ui-i18n.md` in the scratchpad and show both raw; verify nothing is committed or pushed

## Workflow follow-up

- Archive after the gate returns ship: docs-keeper archive sweep, `openspec validate add-ui-i18n --strict`, `openspec archive add-ui-i18n`, check the main spec Purpose, mark the ROADMAP row archived.
- Have a native Indonesian speaker review `id.json` before v0.1.0.
- Cleanup: stop `specwave demo` and the Playwright web server by PID, remove the scratch store dir and e2e output.
