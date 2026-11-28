# Design

## Context

See proposal.md. `site/index.html` already defines the token set (`--status-*`, `--kind-*`, `--agent-*`, `--space-*`, `--radius-*`) with dark values under both `@media (prefers-color-scheme: dark)` and `:root[data-theme="dark"]`. ARCHITECTURE §12 fixes the component tree.

## Goals / Non-Goals

**Goals:** a build pipeline and frame every UI change reuses; tokens with one source of truth.

**Non-Goals:** live data, components with behaviour (later changes), i18n (`add-ui-i18n`).

## Decisions

- **Tokens source:** extract the token values into `web/tokens/tokens.json`; a small Node build script emits `tokens.css` with light, media-dark, and `[data-theme]` blocks. Alternative: copy CSS by hand. Rejected: the two dark blocks drift.
- **Theme override** stored in `localStorage` and applied as `data-theme` on `<html>` by the bundled module before first paint. An inline script is not allowed by CSP, so the module is loaded as the first `<script type="module">` in `<head>`.
- **go:embed of the built UI** with a committed placeholder `index.html` so `go build` works without pnpm; CI builds the real bundle first. `go:embed` cannot reach `../../web/dist`, so the web build copies `web/dist` into `internal/web/bundle/dist` (git-ignored); `internal/web` embeds `all:bundle` and serves `bundle/dist` when it has an `index.html`, otherwise `bundle/placeholder` (ADR-022).
- **Toolchain licences:** Vite 7, not 8 (Vite 8 hard-depends on `lightningcss`, MPL-2.0); an in-repo lint script instead of stylelint (Python-2.0, CC0-1.0, MIT-0 packages in its tree); esbuild JSX instead of `@preact/preset-vite`. `axe-core` (MPL-2.0) is used for e2e only, under the test-only exception the user accepted on 2026-11-28 (ADR-021).
- **CSP and other headers** (`X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`) set by one static-file handler in `internal/web`.
- **Fonts:** Inter and JetBrains Mono self-hosted as woff2 under `web/public/fonts` (SIL OFL); no Google Fonts.
- **Logo:** use `assets/logo/specwave-mark.svg` and the favicon file unchanged (docs/LOGO.md).

## Flows

### HLD

Build-time and run-time parts this change adds (new) and how the browser receives the shell (decisions: tokens source, go:embed with placeholder, one static-file handler).

```mermaid
flowchart LR
  tj[("web/tokens/tokens.json (new)")] --> gen["token build script (new)"] --> tc["web/src/tokens.css (new)"]
  src["web/src Preact shell (new)"] --> vite["Vite build"]
  tc --> vite
  vite --> dist[("web/dist")]
  dist --> emb["internal/web go:embed (new)"]
  emb --> srv["specwave server GET /"]
  srv -- "HTML, JS, CSS, fonts, CSP headers" --> br["Browser dashboard shell"]
```

### LLD

Request handling for a static asset, including headers (decision: CSP and hardening headers from one handler).

```mermaid
sequenceDiagram
  participant B as Browser
  participant H as internal/web handler
  participant FS as embedded web/dist
  B->>H: GET /
  H->>FS: open index.html
  FS-->>H: bytes
  H-->>B: 200, Content-Security-Policy, nosniff, Referrer-Policy no-referrer
  B->>H: GET /assets/app.js, tokens.css, fonts
  H-->>B: 200 with same headers
```

Theme resolution before first paint (decisions: theme override in `localStorage`, first module in head).

```mermaid
stateDiagram-v2
  [*] --> ReadOverride
  ReadOverride --> Light: override light
  ReadOverride --> Dark: override dark
  ReadOverride --> System: no override
  System --> Light: prefers-color-scheme light
  System --> Dark: prefers-color-scheme dark
  Light --> Dark: user toggles, save override
  Dark --> Light: user toggles, save override
```

### User flow

What a viewer sees on opening the dashboard before any data arrives (decision: six FR-80 regions with empty states).

```mermaid
flowchart LR
  a["Viewer opens http://127.0.0.1:4777/"] --> b["shell renders in system theme"]
  b --> c["sees six labelled empty regions"]
  c --> d["toggles theme with keyboard or mouse"]
  d --> e["reload keeps chosen theme"]
```

### System flow

Build and serve order from source to response (decision: `make build` runs the web build first).

```mermaid
flowchart LR
  mk["make build"] --> tk["generate tokens.css"]
  tk --> pn["pnpm --dir web build"]
  pn --> gb["CGO_ENABLED=0 go build with go:embed web/dist"]
  gb --> run["specwave serve"]
  run --> mux["http.ServeMux: / to internal/web"]
```

### Data stores

Where shell data lives; the only browser-side storage is the theme override (decision: no token or session data stored by the shell).

```mermaid
flowchart LR
  tj[("web/tokens/tokens.json")] -- build --> dist[("web/dist embedded in binary")]
  fonts[("web/public/fonts/*.woff2")] -- build --> dist
  logo[("assets/logo/specwave-mark.svg, favicon, unchanged")] -- copy --> dist
  dist -- serve --> br["browser"]
  br <--> ls[("localStorage: theme override only")]
```

## Risks / Trade-offs

- [Theme flash before module runs] → module is tiny and render-blocking in `<head>`; acceptable.
- [Font files grow the binary] → subset to Latin; keep under 300 KB total.
