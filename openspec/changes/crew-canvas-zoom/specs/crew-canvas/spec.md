# Spec Delta

## ADDED Requirements

### Requirement: Zoom the crew canvas
The crew canvas SHALL let the viewer zoom the crew between 25% and 200% of its normal size, with Ctrl or Cmd plus the mouse wheel and with a trackpad or touch pinch, keeping the point under the pointer (or between the fingers) in place. A plain wheel without Ctrl or Cmd MUST NOT be intercepted, so it scrolls as the browser does by default (FR-39).

#### Scenario: Ctrl plus wheel zooms around the pointer
- **WHEN** the canvas is at 100% and the viewer holds Ctrl (Cmd on macOS) and turns the wheel towards them with the pointer over a card
- **THEN** the canvas zooms out, the toolbar shows a lower percentage, and the card under the pointer stays under the pointer

#### Scenario: Plain wheel is not taken
- **WHEN** the viewer turns the wheel over the canvas without Ctrl or Cmd
- **THEN** the zoom level does not change and the wheel event is not cancelled, so the canvas or the page scrolls

#### Scenario: Pinch zooms
- **WHEN** the viewer spreads two fingers on a touch screen or pinches outward on a trackpad over the canvas
- **THEN** the canvas zooms in around the point between the fingers

#### Scenario: Clamped range
- **WHEN** the canvas is at 200% and the viewer zooms in again by any means
- **THEN** the zoom level stays at 200%; likewise it never goes below 25%

### Requirement: Zoom controls without a gesture
The canvas SHALL show a toolbar with zoom out (−), the zoom level as a percentage that resets to 100% when activated, zoom in (+), and Fit, each a keyboard-operable button with a translated accessible name. With focus inside the canvas, `+` or `=`, `-`, and `0` SHALL zoom in, zoom out, and reset, without Ctrl, Cmd, or Alt. Each change SHALL be announced politely (FR-39, FR-82, FR-84).

#### Scenario: Buttons step through levels
- **WHEN** the canvas is at 100% and the viewer activates zoom in with the keyboard
- **THEN** the level becomes the next step above 100%, the percentage button shows it, and a polite live region announces it

#### Scenario: Keys inside the canvas
- **WHEN** a card has focus and the viewer presses `-`, then `0`
- **THEN** the canvas zooms out one step, then returns to 100%, and focus stays on the card

#### Scenario: Browser shortcuts left alone
- **WHEN** the viewer presses Ctrl and `+`, or presses `+` while focus is outside the canvas
- **THEN** the canvas zoom does not change and the key event is not cancelled

#### Scenario: Limits shown on the buttons
- **WHEN** the canvas is at 25%
- **THEN** zoom out is disabled and says so to assistive technology, and zoom in stays enabled

#### Scenario: Bahasa Indonesia
- **WHEN** the dashboard language is Bahasa Indonesia
- **THEN** every toolbar name, the announced level, and the toolbar's label are in Bahasa Indonesia

#### Scenario: Exported page
- **WHEN** an exported HTML page is opened from disk and the viewer uses the zoom buttons
- **THEN** the canvas zooms as on the live dashboard and the page reports no Content-Security-Policy violation

### Requirement: Pan the crew canvas
The viewer SHALL be able to move the visible part of a zoomed crew by dragging the canvas, by holding Space and dragging, and, without dragging, through the canvas scrollbars and touch scrolling. A press that moves less than a few pixels SHALL stay a click, so selecting a card works as before (FR-39, FR-84).

#### Scenario: Drag pans
- **WHEN** the crew is larger than the canvas and the viewer presses the mouse on the canvas background and drags left by 200 px
- **THEN** the canvas content moves left by 200 px and no card is opened

#### Scenario: Drag that starts on a card
- **WHEN** the viewer presses on a card, moves the pointer 50 px, and releases
- **THEN** the canvas pans and the card's detail panel does not open

#### Scenario: Click still selects
- **WHEN** the viewer presses and releases on a card without moving the pointer
- **THEN** the card's detail panel opens as before

#### Scenario: Space and drag
- **WHEN** focus is not on a card, button, or text field and the viewer holds Space while dragging over the canvas
- **THEN** the canvas pans, and releasing Space ends pan mode

#### Scenario: Space on a card keeps its meaning
- **WHEN** a card has focus and the viewer presses Space
- **THEN** the card opens its detail panel as before and no pan mode starts

#### Scenario: Pan without dragging
- **WHEN** a viewer who cannot drag needs to reach a card outside the visible part
- **THEN** they can use the canvas scrollbars, Fit, or move keyboard focus to the card, and no part of the crew is reachable only by dragging

### Requirement: Fit the crew to the canvas
Fit SHALL set the zoom level so the whole crew is visible inside the canvas, never above 100% and never below 25%, and SHALL centre the crew. Fit applies once and SHALL NOT keep refitting as the crew changes (FR-39).

#### Scenario: Large crew
- **WHEN** a 20-agent crew is wider than the canvas at 100% and the viewer activates Fit
- **THEN** the zoom level drops to the largest level at which every card is visible, and no scrollbar is needed

#### Scenario: Small crew
- **WHEN** a crew of two cards already fits at 100% and the viewer activates Fit
- **THEN** the zoom level is 100%, not larger

#### Scenario: Crew too large for 25%
- **WHEN** the crew does not fit even at 25%
- **THEN** Fit sets 25% and shows the top of the crew, which remains reachable by scrolling

### Requirement: Focused card kept in view
When keyboard focus moves to a card, the canvas SHALL scroll by the smallest amount that shows the whole card, or its top-left part when the card is larger than the canvas, without changing the zoom level. The tree keys (arrows, Home, End, Enter, Space, Escape) SHALL behave at every zoom level as at 100% (FR-39, FR-84, FR-35).

#### Scenario: Arrow to a card off screen
- **WHEN** the canvas is at 200% and the viewer presses End on the first card
- **THEN** focus moves to the last card, the canvas scrolls until that card is fully visible, and the zoom level stays 200%

#### Scenario: Visible card does not move the canvas
- **WHEN** the viewer presses ArrowDown and the next card is already fully visible
- **THEN** the scroll position does not change

#### Scenario: Detail panel at any zoom
- **WHEN** the canvas is at 50%, a card has focus, and the viewer presses Enter, then Escape
- **THEN** the detail panel opens with focus inside it, and Escape closes it and returns focus to the card, which is in view

#### Scenario: Keyboard-only traversal while zoomed
- **WHEN** the canvas is at 25% and the user navigates with arrow keys, Home, and End only
- **THEN** every card is reachable and its level and parent are announced as at 100%

### Requirement: Viewport stays stable while the crew changes
Agents that are added, removed, or updated, and a language switch, SHALL NOT change the zoom level, and SHALL move the scroll position only when it no longer fits the crew. A change of selected change and a board-and-crew view toggle SHALL keep the zoom level. Specwave MUST NOT zoom, fit, or scroll the canvas by itself (FR-39, FR-82).

#### Scenario: Agent arrives while zoomed
- **WHEN** the canvas is at 150%, scrolled to the right, and a new sub-agent starts
- **THEN** the new card appears, and the zoom level and scroll position stay as they were

#### Scenario: Language switch
- **WHEN** the canvas is at 75% and the viewer switches the language
- **THEN** the canvas is still at 75%

#### Scenario: Back from the board view
- **WHEN** the canvas is at 50%, the viewer opens the board view, then returns to the crew view
- **THEN** the canvas is at 50%

### Requirement: Wires and hand-offs follow the zoom
At every zoom level, each wire SHALL start at its parent card and end at its child card, solid for `explicit` and dashed otherwise, and SHALL remain visible. A hand-off spark SHALL travel from the sender's card to the receiver's card as at 100%, and a hand-off whose card is scrolled out of view SHALL be skipped as before (FR-31, FR-43, FR-39).

#### Scenario: Wires at 50%
- **WHEN** the canvas is at 50%
- **THEN** every wire's ends touch its two cards' edges on screen, and inferred links are still dashed

#### Scenario: Zoom without a re-measure
- **WHEN** the viewer changes the zoom level and no card is added, removed, or resized
- **THEN** the wire paths in the page are unchanged and still meet the cards on screen

#### Scenario: Spark while zoomed
- **WHEN** the canvas is at 150% and a message from the orchestrator to a visible sub-agent arrives
- **THEN** the hand-off spark starts at the orchestrator's card and ends at the sub-agent's card

### Requirement: Cards keep their content at every zoom level
At every zoom level each card SHALL show the same content as at 100%, including the status as a visible word and an icon, and agent text as text nodes. Zoom MUST NOT replace a card with a simplified view that drops the status word (FR-85, SEC-09, FR-39).

#### Scenario: Status at 25%
- **WHEN** the canvas is at 25% and an agent's status is `blocked`
- **THEN** its card still holds the word "Blocked" and the blocked icon

#### Scenario: Markup in activity while zoomed
- **WHEN** the canvas is at 200% and an agent's activity contains `<img src=x onerror=alert(1)>`
- **THEN** the characters are displayed literally and no element is created

### Requirement: Zoom and pan without motion
Zoom and pan changes, including Fit, the reset to 100%, and scrolling a focused card into view, SHALL apply in one step without an animated transition, whatever the motion preference (NFR-09, FR-39).

#### Scenario: Fit with reduced motion
- **WHEN** `prefers-reduced-motion: reduce` is set and the viewer activates Fit
- **THEN** the new zoom level and position appear at once, with no transition or animation on the canvas

#### Scenario: Zoom with motion allowed
- **WHEN** motion is allowed and the viewer activates zoom in
- **THEN** the new level also applies at once, with no transition

### Requirement: Zoom level kept in memory only
The zoom level SHALL live in browser memory for the open page only. It MUST NOT be written to local or session storage, a cookie, the URL, or the server. A reload SHALL start at 100% (FR-39, SEC-02).

#### Scenario: Reload resets
- **WHEN** the viewer sets 50% and reloads the page
- **THEN** the canvas starts at 100%

#### Scenario: Nothing stored
- **WHEN** the viewer zooms, pans, and fits
- **THEN** local storage, session storage, cookies, and the URL fragment are unchanged, and no request is sent to the server
