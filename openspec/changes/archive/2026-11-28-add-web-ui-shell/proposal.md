# Proposal

## Why

The dashboard is the product surface (FR-80). Later UI changes (crew canvas, inbox, pipeline, board) need a built, embedded, CSP-safe shell with design tokens and themes in place, served by the Go binary with no runtime dependency (G6, NFR-04).

## What Changes

- `web/` Preact + TypeScript + Vite project; production build to `web/dist`.
- `web/src/tokens.css` generated from the design-system tokens already prototyped in `site/index.html` (colour, status, kind, agent, spacing, radii, shadows; light and both dark blocks).
- Page layout with empty regions for: approval inbox, change switcher, change board, stage pipeline, crew canvas with detail panel, message stream (FR-80).
- Light/dark theme following `prefers-color-scheme` with a persisted manual override (FR-81).
- `internal/web` embedding `web/dist` via `go:embed`, served at `/` with a strict Content-Security-Policy (SEC-08) and the Specwave favicon.
- `make build` runs the web build before `go build`.

## Capabilities

### New Capabilities
- `dashboard-shell`: the served single-page dashboard frame: layout regions, theme, design tokens, and the security headers it is delivered with.

### Modified Capabilities
<!-- none -->

## Impact

- **Owner sub-agent:** `specwave-frontend`; CI pnpm step with `specwave-release-engineer`; e2e with `specwave-qa-engineer`
- **Depends on:** `bootstrap-go-skeleton` (not yet archived)
- **SEC:** no (SEC-08 CSP header is specified and checked at the gate, but the change is not SEC-marked in ROADMAP)
- **Covers:** FR-80 (layout), FR-81, FR-84 (focus and contrast baseline), FR-85 (status token pairs), SEC-08, NFR-04, NFR-09, ARCHITECTURE §12
- **Affected paths:** `web/` (new), `web/tokens/`, `internal/web/`, `Makefile`, `.github/workflows/ci.yml` (pnpm build)
- **Dependencies:** Preact 10 (MIT), the only package bundled into `web/dist`. Build and test only: Vite 7 (MIT; Vite 8 rejected because it hard-depends on `lightningcss`, MPL-2.0), TypeScript (Apache-2.0), Vitest, happy-dom, Testing Library (MIT). JSX goes through esbuild's automatic runtime, so no `@preact/preset-vite`. E2e only, never distributed: `@playwright/test` (Apache-2.0), `@axe-core/playwright` and `axe-core` (MPL-2.0, allowed by the user decision of 2026-11-28 recorded as ADR-021 and in TRD §14). Fonts: Inter and JetBrains Mono from fontsource 5.3.0 (SIL OFL 1.1). No Go module added; the Go side uses the standard library only.
- **Docs:** ARCHITECTURE §4 and §12 (`web/tokens/tokens.json` as token source, `internal/web` handler, extra hardening headers); ARCHITECTURE §11 (headers row lists `nosniff` and `Referrer-Policy`); ARCHITECTURE §14 (`make build` web step, web toolchain, `smoke`, CI pnpm steps); ARCHITECTURE §15 (placeholder binary row); ARCHITECTURE §16 (ADR-021 MPL-2.0 test-only exception, ADR-022 UI build); TRD §14 (self-hosted fonts, licence exception); CONTRIBUTING.md licence policy; README Development commands; `.claude/skills/specwave-invariants` (Licensing, name copies, headers); CLAUDE.md "Landing page prototype" (tokens now generated from `web/tokens/tokens.json`; `site/index.html` stays a prototype); `.claude/skills/specwave-design-system` (token source moves to `web/tokens/tokens.json`). LOGO: logo files used unchanged.
- **Non-TRD additions (flagged):** `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer` headers, a persisted theme override in `localStorage` (key `specwave.theme`, nothing else stored), and an in-repo, dependency-free lint (`web/scripts/lint-lib.mjs`, run by `pnpm --dir web lint`) for colour literals, HTML-string sinks, `eval`, and inline HTML. Stylelint was planned but dropped: its tree pulls argparse (Python-2.0), mdn-data (CC0-1.0), and MIT-0 packages. Also `make smoke` (binary size and served bundle check). All tighten SEC-08 / FR-81 / FR-84 / NFR-04 without changing their meaning.
- **Out of scope:** live data and the reducer (`add-ui-live-state`), components with behaviour (crew canvas, inbox, pipeline, board changes), i18n (`add-ui-i18n`), Playwright CI wiring (`add-release-pipeline`).
