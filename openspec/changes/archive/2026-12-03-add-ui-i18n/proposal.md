# Proposal

## Why

Specwave is used in training sessions in Indonesia as well as in English-speaking teams. FR-82 requires English and Bahasa Indonesia, switchable at runtime, and TRD §7.3 defines `ui.language` (`en`, `id`, `auto`).

## What Changes

- Add `web/src/i18n/en.json` and `web/src/i18n/id.json` with every user-facing string of the dashboard (statuses, stage names, panel titles, buttons, notices, aria labels, live-region announcements).
- Add a language switcher in the dashboard header that changes language without reload and remembers the choice per browser.
- Resolve the initial language from `ui.language`; `auto` follows the browser's preferred languages, falling back to English.
- Exports and replays use the viewer's language, not the recorder's.
- A CI check fails when a key exists in one locale but not the other, or when a component renders a literal string.

## Capabilities

### New Capabilities
- `dashboard-i18n`: locale selection, translation coverage, and runtime switching for the dashboard.

### Modified Capabilities
- None.

## Impact

- **Owner sub-agent:** `specwave-frontend`
- **Depends on:** `add-ui-live-state` (not yet archived)
- **Covers:** FR-82, TRD §7.3 `ui.language`, FR-85 (status words translated with their icons), NFR-09 (translated aria labels)
- **Affected paths:** `web/src/i18n/{en,id}.json`, new `web/src/i18n/{index,locale}.ts`, `web/scripts/i18n-lib.mjs` (translation check, run by `pnpm --dir web lint`), `StatusBadge`, `LanguageSwitcher`, header component, all components under `web/src/components/`, config exposure through `/v1/state` session settings
- **Dependencies:** none new (no i18n library).
- **SEC:** no. Agent text stays text nodes and is never passed through translation (SEC-09).
- **Docs:** TRD §5.11 (FR-82), TRD §7.3 (`ui.language`), ARCHITECTURE §12 (`i18n/{en,id}.json`), README usage section, `.claude/skills/specwave-design-system` (i18n section).
- **Out of scope:** a third locale, RTL, translating agent or OpenSpec content, the components themselves (each owned by its UI change; this change only moves their strings).
