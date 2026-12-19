## ADDED Requirements

### Requirement: Detail drawer closes on a click outside
On a wide window, a pointer click on an empty area outside the open drawer SHALL close it, moving focus only when it would be lost, to the opening card without scrolling. A click on an action (a control, list option, or message row) SHALL leave it open and do only that action; a mere focus target is empty. It SHALL also stay open after a pan, a text selection, a keyboard click, or with unsent note text. Cards follow the agent detail panel; the sheet is unchanged (FR-35, FR-84).

#### Scenario: Click on empty canvas
- **WHEN** the drawer is open at a 1280 px wide window and the user clicks the canvas background away from any card
- **THEN** the drawer is removed, focus is on the card that opened it, and the zoom level and scroll position are unchanged

#### Scenario: Click elsewhere on the page
- **WHEN** the drawer is open and the user clicks the message stream's heading
- **THEN** the drawer is removed

#### Scenario: Click on a control outside the drawer
- **WHEN** the drawer is open and the user clicks a button, a link, or a message row outside it
- **THEN** the drawer stays open for the same agent and that control's own action runs

#### Scenario: Focus targets are not actions
- **WHEN** the drawer is open and the user clicks the plain text of an element that takes focus but is not a control, such as the body of an approval card, the connection status indicator, or a region heading
- **THEN** the drawer is removed, as for any other empty area

#### Scenario: Click on a change in the switcher
- **WHEN** the drawer is open for an agent and the user clicks another change in the change switcher
- **THEN** the change selection moves and the drawer stays open, unless the chosen agent leaves the canvas, in which case it closes as when the chosen agent disappears

#### Scenario: Click on another card
- **WHEN** the drawer is open for "planner" and the user clicks the card "reviewer"
- **THEN** the drawer stays open and shows "reviewer"

#### Scenario: Pan does not close
- **WHEN** the drawer is open and the user presses on the canvas background, drags 40 px, and releases
- **THEN** the canvas pans and the drawer stays open for the same agent

#### Scenario: Zoom and language controls keep it open
- **WHEN** the drawer is open and the user clicks Zoom in, then clicks "ID" in the language switcher
- **THEN** the drawer stays open for the same agent, with its labels in Bahasa Indonesia

#### Scenario: Selecting text does not close
- **WHEN** the drawer is open and the user drags across a message in the message stream to select its text
- **THEN** the text is selected and the drawer stays open

#### Scenario: Unsent note kept
- **WHEN** the drawer's note box holds "check the tests" and the user clicks the canvas background
- **THEN** the drawer stays open and the note box still holds "check the tests"

#### Scenario: Keyboard activation outside
- **WHEN** the drawer is open, focus is on a button outside it, and the user presses Enter
- **THEN** the drawer stays open

#### Scenario: Narrow sheet unchanged
- **WHEN** the window is 400 px wide and the sheet is open
- **THEN** a click on the page behind it does not close the sheet, which is still closed by its close button and Escape

#### Scenario: Closing is instant
- **WHEN** reduced motion is or is not preferred and the user clicks outside the drawer
- **THEN** the drawer is removed at once, with no closing transition

#### Scenario: Replay, demo, and export
- **WHEN** the drawer is open on `specwave replay`, `specwave demo`, or an exported page and the user clicks the canvas background
- **THEN** the drawer closes in the same way

### Requirement: Detail drawer close button is an icon
The drawer's close control SHALL be an icon-only "X" button in its top-right corner, on the row of the "Agent details" label and above the agent's name. Its accessible name SHALL be "Close agent details" in English and "Tutup detail agen" in Bahasa Indonesia. Its target SHALL be at least 32 by 32 px, or 44 by 44 px on the narrow sheet. It SHALL scroll with the drawer content (FR-35, FR-82, FR-84).

#### Scenario: Name in both languages
- **WHEN** the drawer is open in English, then the language is switched to Bahasa Indonesia
- **THEN** a button named "Close agent details" is exposed, then a button named "Tutup detail agen"

#### Scenario: Icon only
- **WHEN** the drawer is open
- **THEN** the close button shows an "X" icon and no visible text, and the icon is hidden from assistive technology

#### Scenario: Top-right placement
- **WHEN** the drawer is open at a 1280 px wide window and its content is scrolled to the top
- **THEN** the close button is on the same row as "Agent details", at the drawer's right edge, above the agent's name

#### Scenario: Target size
- **WHEN** the drawer is open at 1280 px, then as a sheet at 400 px
- **THEN** the close button is at least 32 by 32 px, then at least 44 by 44 px

#### Scenario: Keyboard
- **WHEN** focus is inside the drawer and the user tabs to the close button and presses Enter
- **THEN** the button shows a visible focus indicator, the drawer is removed, and focus is on the card that opened it

#### Scenario: Axe scan with the icon button
- **WHEN** an axe scan runs with the drawer open, in light and dark themes
- **THEN** it reports no serious or critical issues, and the close button's icon meets 3:1 non-text contrast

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
- **WHEN** the wide drawer is open for a card and the user clicks that card once more
- **THEN** the drawer stays open for the same agent, focus is on that card, and the zoom level and scroll position are unchanged

#### Scenario: The open card chosen again by keyboard
- **WHEN** the drawer is open for a card, focus is on that card, and the user presses Enter or Space
- **THEN** the drawer stays open for it and focus moves into the drawer

#### Scenario: Double click on the open card
- **WHEN** the drawer is open for a card and the user double-clicks that card
- **THEN** the drawer stays open for the same agent throughout, without being removed and shown again, and the slide-in does not play

#### Scenario: Unsent note kept on a click of the open card
- **WHEN** the drawer's note box holds "check the tests" and the user clicks the open card, then double-clicks it
- **THEN** the drawer stays open and the note box still holds "check the tests"

#### Scenario: Double click on a card
- **WHEN** the drawer is closed and the user double-clicks a card
- **THEN** the drawer opens for that card and stays open

#### Scenario: Canvas usable behind the drawer
- **WHEN** the drawer is open and the user moves between cards with the arrow keys
- **THEN** focus moves from card to card, and the drawer keeps showing the chosen agent until another card is chosen

#### Scenario: Exact model id
- **WHEN** the detail drawer opens for a card that reads "Claude Sonnet" and whose model is `claude-sonnet-4-5-20250929`
- **THEN** the drawer's Model row shows `claude-sonnet-4-5-20250929`

### Requirement: Detail drawer never hides the focused card
While the drawer is open, no focused card SHALL be entirely hidden under it: the canvas SHALL be scrollable until its last card is clear of the drawer, and moving focus to a card SHALL scroll it into the free part. Opening or closing SHALL NOT change the canvas's layout, zoom level, or scroll position, except that a horizontal scroll made while the drawer was open is clamped back when it closes, because the room it added is gone (FR-84, FR-35).

#### Scenario: Card under the drawer edge
- **WHEN** the drawer is open and the user moves focus with the keyboard to a card that lies under it
- **THEN** the canvas scrolls until that card is visible beside the drawer

#### Scenario: Opening does not reflow
- **WHEN** the drawer opens and then closes
- **THEN** the cards keep their positions and rows, and the zoom level and scroll position are unchanged

#### Scenario: Opening does not scroll the page
- **WHEN** the page is scrolled so the crew canvas is fully in view, or only partly in view with its bottom below the window, at a 1280 px wide window, and the user clicks a card or presses Enter on it, with motion allowed or reduced
- **THEN** during and after the slide-in the page's horizontal and vertical scroll positions stay unchanged and no card moves
