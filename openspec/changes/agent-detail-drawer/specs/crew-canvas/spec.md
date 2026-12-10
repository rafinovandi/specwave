# Spec Delta

## MODIFIED Requirements

### Requirement: Agent detail panel
Selecting a card SHALL open a detail drawer over the right edge of the crew canvas, showing role, the exact model id (or a word for unknown), parent, start and end time, related tasks, token usage, and the agent's latest messages. While it is open the canvas SHALL stay usable (FR-35, FR-30).

#### Scenario: Open by keyboard
- **WHEN** a card has focus and the user presses Enter
- **THEN** the detail drawer opens and focus moves into it; Escape closes it and returns focus to the card

#### Scenario: Open by pointer
- **WHEN** the user clicks a card
- **THEN** the drawer opens showing that agent, and keyboard focus stays on the card

#### Scenario: Another card chosen while open
- **WHEN** the drawer is open for one agent and the user chooses another card
- **THEN** the same drawer shows the other agent, and no second drawer appears

#### Scenario: The open card chosen again
- **WHEN** the drawer is open for a card and the user chooses that card again
- **THEN** the drawer stays open for it, and a keyboard choice moves focus into the drawer

#### Scenario: Canvas usable behind the drawer
- **WHEN** the drawer is open and the user moves between cards with the arrow keys
- **THEN** focus moves from card to card, and the drawer keeps showing the chosen agent until another card is chosen

#### Scenario: Exact model id
- **WHEN** the detail drawer opens for a card that reads "Claude Sonnet" and whose model is `claude-sonnet-4-5-20250929`
- **THEN** the drawer's Model row shows `claude-sonnet-4-5-20250929`

## ADDED Requirements

### Requirement: Detail drawer takes no space until opened
With no card chosen, the crew canvas SHALL span the full width of the crew region and no detail empty state SHALL be shown. The open drawer SHALL overlay the canvas area only, so the canvas controls and the area above the canvas stay uncovered (FR-35, FR-80).

#### Scenario: Nothing chosen
- **WHEN** the dashboard shows a crew and no card is chosen
- **THEN** the canvas fills the crew region's width, and no "No agent selected" text or detail region is on the page

#### Scenario: Drawer overlays the canvas
- **WHEN** the drawer opens at a 1280 px wide window
- **THEN** it covers the canvas's right edge, the canvas keeps its width, and the region heading, the zoom controls, and the command band remain visible and reachable

### Requirement: Detail drawer closes and returns focus
The drawer SHALL close with its close button and with Escape pressed inside the drawer or on a card, and then return focus to the card that opened it. When that card has gone, the drawer SHALL close and focus the canvas's current tab stop (FR-35, FR-84).

#### Scenario: Close button
- **WHEN** the user activates the close button
- **THEN** the drawer is removed and focus is on the card that opened it

#### Scenario: Escape from a card
- **WHEN** the drawer is open and focus is on a card, and the user presses Escape
- **THEN** the drawer closes and focus stays on that card

#### Scenario: Chosen agent disappears
- **WHEN** the drawer is open and the chosen agent leaves the canvas, for example after the change selection moves
- **THEN** the drawer closes and focus is on a card of the canvas, not on the page body

### Requirement: Detail drawer never hides the focused card
While the drawer is open, no focused card SHALL be entirely hidden under it: the canvas SHALL be scrollable until its last card is clear of the drawer, and moving focus to a card SHALL scroll it into the free part. Opening or closing SHALL NOT change the canvas's layout, zoom level, or scroll position (FR-84, FR-35).

#### Scenario: Card under the drawer edge
- **WHEN** the drawer is open and the user moves focus with the keyboard to a card that lies under it
- **THEN** the canvas scrolls until that card is visible beside the drawer

#### Scenario: Opening does not reflow
- **WHEN** the drawer opens and then closes
- **THEN** the cards keep their positions and rows, and the zoom level and scroll position are unchanged

### Requirement: Detail drawer on a narrow screen
At a window width of 560 px or less, the drawer SHALL be a full-width sheet that is modal: the rest of the page is inert while it is open, and Escape or the close button closes it and returns focus to the card (FR-84).

#### Scenario: Sheet at 400 px
- **WHEN** the window is 400 px wide and the user chooses a card
- **THEN** the drawer fills the window width, has a visible close button, and Tab cycles only within it

#### Scenario: Window narrows while open
- **WHEN** the drawer is open and the window changes from 800 px to 400 px wide
- **THEN** the drawer stays open for the same agent as a sheet, with focus still inside it

### Requirement: Detail drawer is a named dialog
The drawer SHALL be exposed as a dialog named by the agent's name, show the agent's status as a word and an icon, and render all agent text as text nodes. The note box, Send, Pause and Resume, and their states SHALL work as before (FR-84, FR-85, SEC-09).

#### Scenario: Name and role
- **WHEN** the drawer opens for the agent "planner"
- **THEN** a dialog named "planner" is exposed and its heading reads "planner"

#### Scenario: Status as word and icon
- **WHEN** the drawer shows a blocked agent
- **THEN** it shows the word "Blocked" and the blocked icon

#### Scenario: Axe scan
- **WHEN** an axe scan runs with the drawer open, in light and dark themes
- **THEN** it reports no serious or critical issues

#### Scenario: Markup in a message
- **WHEN** a latest message contains `<img src=x onerror=alert(1)>`
- **THEN** the characters are displayed literally in the drawer and no element is created

### Requirement: Detail drawer opens without motion when reduced motion is preferred
The drawer MAY slide in over at most 200 ms; when `prefers-reduced-motion: reduce` is set it SHALL appear without any transition. Closing SHALL NOT animate (NFR-09).

#### Scenario: Reduced motion
- **WHEN** reduced motion is preferred and a card is chosen
- **THEN** the drawer's computed transition and animation durations are zero and it is visible at once

#### Scenario: Motion allowed
- **WHEN** reduced motion is not preferred and a card is chosen
- **THEN** the drawer slides in from the right edge and ends fully visible

### Requirement: Roomier crew canvas
When the crew holds agents, the canvas SHALL be at least 24 rem tall, and it SHALL NOT be taller than 85% of the window height; a crew taller than that scrolls inside the canvas (FR-80, FR-84).

#### Scenario: Small crew
- **WHEN** the crew holds two agents at a 1280 by 800 window
- **THEN** the canvas is at least 384 px tall

#### Scenario: Large crew
- **WHEN** the crew holds twenty agents at a 1280 by 800 window
- **THEN** the canvas is at most 680 px tall and can be scrolled inside itself

### Requirement: Detail drawer state kept in memory only
Whether the drawer is open, and for which card, SHALL live in browser memory only: not in the URL, local storage, session storage, or the server. A reload starts with the drawer closed, and a language or theme switch keeps it open (FR-35).

#### Scenario: Reload
- **WHEN** the drawer is open and the page is reloaded
- **THEN** the drawer is closed, and the address and browser storage hold no trace of the chosen agent

#### Scenario: Language switch
- **WHEN** the drawer is open and the user switches from English to Bahasa Indonesia
- **THEN** the drawer stays open for the same agent with its labels in Bahasa Indonesia

#### Scenario: Replay, demo, and export
- **WHEN** the same card is chosen on `specwave replay`, `specwave demo`, or an exported page
- **THEN** the same drawer opens, with the note, pause, and decision controls as unavailable as they are today
