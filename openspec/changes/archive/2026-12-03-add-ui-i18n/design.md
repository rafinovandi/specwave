# Design

## Context

The UI is Preact with a 4 KB runtime budget (ARCHITECTURE §3). Exports inline the UI bundle (§12), so locale files ship inside every export.

## Goals / Non-Goals

**Goals:**
- Two locales, complete, checked in CI.
- Runtime switch without touching the event store.

**Non-Goals:**
- Pluralisation engines, RTL, or a third locale.
- Translating agent or OpenSpec content.

## Decisions

- **Flat JSON key files plus a ~40-line lookup with `{name}` interpolation.** Alternative: an i18n library (i18next, lingui); rejected for bundle size and dependency surface. Plural cases needed are few and handled with explicit keys (`agents.one`, `agents.other`) and `Intl.PluralRules`.
- **Locale held in a module-level value with a `useLang()` hook, not in the CrewEvent store.** `App` calls the hook, so a switch re-renders every label without touching state; the stream and selection are unaffected. No signals library: Preact is the only UI dependency. A component that skips re-rendering calls `useLang()` itself. (Revised at apply: the first draft said "signal"; the implementation is a 30-line subscribe/notify pair.)
- **Persist in `localStorage` under `specwave.lang`.** `ui.language` sets the default; a stored choice wins in that browser. Alternative: write back to config; rejected (UI must not change server config).
- **Dates and numbers through `Intl` with the active locale**, via `formatNumber`, `formatDateTime`, `formatTime`, and `formatRelativeTime` in `i18n/index.ts`. The lint script rejects `toLocale*String` and `new Intl.*` outside `i18n/` so components cannot bypass the active language.
- **Switcher is two native buttons (EN, ID) in a labelled group** with `aria-pressed`, a check icon on the active one, and a polite live region. Alternative: a `<select>`; rejected because every interactive element in the shell is a native button and a select would add a second interaction model. The accessible name starts with the visible code ("ID: Bahasa Indonesia", WCAG 2.5.3).
- **`ui.language` reaches the UI through `setConfiguredLang()`.** The stream client passes the `settings` block of each `/v1/state` snapshot to `onSettings`, and `live.ts` calls `setConfiguredLang(settings.ui.language)` (the server sends `""` for `auto`); until the first snapshot the setting is `auto`, which is also what an export uses, so an export follows the viewer's browser.
- **Status words and stage names are catalogue keys** (`status.*`, `stage.*`); `StatusBadge` renders the word beside an icon. Stage ids stay untranslated (`stage.explore` is `explore` in both files).
- **Lint check as a small script** that diffs key sets and scans JSX text nodes for literals.

## Flows

### HLD

The parts language selection touches; the i18n module, locale files and the header switcher are new (decision: flat JSON plus a small lookup).

```mermaid
flowchart LR
  cfg[("config.yaml ui.language")] --> srv["server"]
  srv --> state["GET /v1/state session settings"]
  subgraph web["embedded UI"]
    i18n["i18n/index.ts NEW"]
    en[("i18n/en.json NEW")]
    id[("i18n/id.json NEW")]
    sw["header language switcher NEW"]
    comps["components"]
  end
  state --> i18n
  en --> i18n
  id --> i18n
  ls[("localStorage specwave.lang")] <--> i18n
  sw --> i18n --> comps
```

### LLD

How the initial language is resolved (decision: `ui.language` sets the default, a stored choice wins).

```mermaid
flowchart TD
  s["page load"] --> st{"specwave.lang in localStorage?"}
  st -- yes --> use["use stored en or id"]
  st -- no --> cfg{"ui.language"}
  cfg -- en --> en["English"]
  cfg -- id --> id["Bahasa Indonesia"]
  cfg -- auto --> nav{"first navigator.languages entry starting en or id?"}
  nav -- id --> id
  nav -- en --> en
  nav -- none --> en
```

Runtime switch without touching the event store (decision: locale held in a module-level value with a useLang() hook, not in the CrewEvent store).

```mermaid
sequenceDiagram
  participant U as User
  participant H as Header switcher
  participant L as Locale value
  participant C as Components
  participant S as EventSource
  U->>H: choose Bahasa Indonesia with keyboard
  H->>L: set id, write specwave.lang
  L->>C: re-render labels
  Note over S: stream stays connected, selection kept
```

### User flow

A trainer switching language during a live session (FR-82).

```mermaid
flowchart LR
  a["Open dashboard, browser prefers id-ID"] --> b["UI shows Bahasa Indonesia"]
  b --> c["Switch to English from the header"]
  c --> d["Labels change, agent text unchanged, stream connected"]
  d --> e["Reload: English is remembered"]
```

### System flow

From configuration to rendered labels.

```mermaid
flowchart LR
  conf["config.yaml ui.language"] --> load["server config loading"]
  load --> snap["/v1/state session settings"]
  snap --> resolve["i18n resolve"]
  resolve --> t["t(key) lookup with Intl"]
  t --> render["component text nodes"]
```

### Data stores

Where locale data lives; agent text never passes through the lookup (SEC-09).

```mermaid
flowchart LR
  bundle[("locale JSON in the UI bundle and in every export")] --> lookup["i18n lookup"]
  ls[("localStorage specwave.lang")] --> lookup
  cfg[("config.yaml")] --> api["/v1/state"] --> lookup
  events[("events and projection")] --> agent["agent text rendered as recorded"]
  lookup --> labels["labels, statuses, aria text"]
```

## Risks / Trade-offs

- [Indonesian translations of technical terms read awkwardly] → Keep OpenSpec stage ids and tool names untranslated; translate only labels; review by a native speaker before v0.1.0.
- [Longer Indonesian strings break layouts] → Playwright screenshot pass in both locales at the minimum supported width.
