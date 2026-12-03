# dashboard-i18n Specification

## Purpose

Lets every dashboard user read Specwave in English or Bahasa Indonesia and switch between them while a session is live.

## Requirements

### Requirement: Two complete locales
The dashboard SHALL provide English and Bahasa Indonesia translations for every user-facing string, including status words, stage names, button labels, notices, aria labels, and live-region announcements (FR-82, FR-85).

#### Scenario: Locale parity
- **WHEN** the translation check runs in CI
- **THEN** it fails if any key exists in one locale and not the other

#### Scenario: No literal strings
- **WHEN** a component renders user-facing text that is not looked up from a locale file
- **THEN** the translation check fails and names the component

### Requirement: Initial language from configuration
The dashboard SHALL start in the language set by `ui.language`. With `auto`, it SHALL use the first browser preferred language that is `en` or `id`, and English otherwise (FR-82, TRD §7.3).

#### Scenario: Auto with Indonesian browser
- **WHEN** `ui.language` is `auto` and the browser's preferred languages start with `id-ID`
- **THEN** the dashboard renders in Bahasa Indonesia

#### Scenario: Unsupported browser language
- **WHEN** `ui.language` is `auto` and the browser prefers `fr-FR`
- **THEN** the dashboard renders in English

### Requirement: Runtime switching
The user SHALL be able to switch language from the dashboard header without reloading the page, losing the stream connection, or losing selection and scroll state. The choice SHALL persist in that browser (FR-82, FR-83).

#### Scenario: Switch during a live session
- **WHEN** the user switches from English to Bahasa Indonesia while events are streaming
- **THEN** all visible text changes language, the connection indicator stays connected, and the selected agent stays selected

#### Scenario: Choice remembered
- **WHEN** the user reloads the dashboard after choosing Bahasa Indonesia
- **THEN** the dashboard opens in Bahasa Indonesia

### Requirement: Agent text is never translated
Text that comes from agents, tools, or OpenSpec (briefs, reports, tool summaries, change titles, notes) MUST be shown as recorded, regardless of the selected language (SEC-09).

#### Scenario: Brief in English, UI in Indonesian
- **WHEN** the UI is in Bahasa Indonesia and a brief arrives in English
- **THEN** the brief text is displayed unchanged while its surrounding labels are in Bahasa Indonesia

#### Scenario: Markup in agent text
- **WHEN** a brief containing `<b>bold</b>` arrives while the UI is in either locale
- **THEN** the characters are shown literally as text and no element is created from them

### Requirement: Exports follow the viewer
An HTML export or replay SHALL render in the viewer's language using the same selection rules, independent of the language used while recording (FR-82, FR-70).

#### Scenario: Export opened by another user
- **WHEN** an export recorded with the UI in English is opened in a browser that prefers `id`
- **THEN** the export renders in Bahasa Indonesia

### Requirement: Language switcher is keyboard operable
The header language switcher SHALL be reachable and operable with the keyboard alone, SHALL show a visible focus indicator, and SHALL announce the new language through an `aria-live` region (FR-82, FR-84, NFR-09).

#### Scenario: Switch with the keyboard
- **WHEN** the user tabs to the switcher and selects Bahasa Indonesia with the keyboard
- **THEN** the UI changes language, focus stays on the switcher with a visible focus ring, and the live region announces the change

### Requirement: Translated statuses keep word and icon
Every agent, stage, and note status SHALL render as a translated word together with its unchanged icon in both locales, and MUST NOT be shown by colour or icon alone (FR-85).

#### Scenario: Blocked agent in Bahasa Indonesia
- **WHEN** the UI is in Bahasa Indonesia and an agent is blocked
- **THEN** its card shows the Indonesian status word next to the blocked icon
