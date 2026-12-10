# dashboard-shell Specification

## Purpose

Defines the single-page dashboard frame served by the specwave binary: its layout regions, theming, design tokens, and the security headers it is delivered with.

## Requirements

### Requirement: Embedded single page
The server SHALL serve the dashboard from assets embedded in the binary at `/`, with no network fetch to any other origin (G6, NFR-10).

#### Scenario: Offline load
- **WHEN** the dashboard is opened with the machine disconnected from the internet
- **THEN** the page renders fully and the browser records no request to a non-loopback origin

### Requirement: Layout regions
The page SHALL provide regions for the approval inbox, change switcher, change board, stage pipeline, crew canvas, and message stream. The agent detail is not a region: it is a drawer that opens from the crew canvas on demand and is absent from the page until a card is chosen (FR-80, FR-35).

#### Scenario: Empty session
- **WHEN** the dashboard loads with no session data
- **THEN** each region is present with a labelled empty state, and no agent detail region or empty state is present

#### Scenario: Regions numbered without a gap
- **WHEN** the dashboard loads
- **THEN** the regions carry the decorative numbers 01 to 06 in reading order, the message stream being 06, and no region reads as missing

### Requirement: Theme selection
The page SHALL follow the system colour scheme by default and SHALL offer a manual light/dark override that persists across reloads (FR-81).

#### Scenario: System dark mode
- **WHEN** the OS prefers dark and no override is set
- **THEN** the page renders with dark tokens

#### Scenario: Manual override persists
- **WHEN** the user selects light while the OS prefers dark and reloads the page
- **THEN** the page renders with light tokens

### Requirement: Token-only colours
UI components SHALL take colours, spacing, radii, and shadows only from design tokens; no component stylesheet MAY contain a literal colour value (FR-84, ARCHITECTURE §12).

#### Scenario: Lint for literal colours
- **WHEN** the CSS lint runs over `web/src/components`
- **THEN** it reports no hex, rgb, or hsl literals

### Requirement: Content Security Policy
Every dashboard response SHALL carry `Content-Security-Policy: default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'`, with no inline scripts, inline event handlers, or `eval` in the bundle (SEC-08).

#### Scenario: Header present
- **WHEN** a client requests `/`
- **THEN** the response includes exactly that CSP header

#### Scenario: No CSP violations
- **WHEN** the page loads in a browser
- **THEN** the console reports no CSP violations

### Requirement: Accessible baseline
The shell SHALL show a visible focus indicator on every interactive element, meet WCAG 2.2 AA contrast in both themes, and pass an axe scan with no serious issues (FR-84, NFR-09).

#### Scenario: Axe scan
- **WHEN** axe runs against the empty shell in light and dark themes
- **THEN** it reports no serious or critical issues

#### Scenario: Keyboard-only operation
- **WHEN** a keyboard-only user presses Tab from the top of the page
- **THEN** focus reaches the theme toggle and every region's empty-state control in reading order with a visible indicator, and Enter or Space toggles the theme

### Requirement: Reduced motion honoured
When the user prefers reduced motion, the shell SHALL disable transitions and animations globally, so later components inherit the setting (NFR-09, FR-43).

#### Scenario: Reduced motion preference
- **WHEN** the browser reports `prefers-reduced-motion: reduce`
- **THEN** computed transition and animation durations on shell elements are zero

### Requirement: Theme state named in words
The theme toggle SHALL expose its current state as text and an accessible name, not by colour alone (FR-85).

#### Scenario: Toggle announces state
- **WHEN** a screen reader focuses the theme toggle
- **THEN** it announces the control name and the current theme as a word (light or dark)
