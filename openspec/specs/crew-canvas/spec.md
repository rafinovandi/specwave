# crew-canvas Specification

## Purpose

Shows the orchestrator and every sub-agent of a change as a tree of cards, so a viewer can see who spawned whom, what each agent is doing, and how much context it has used.

## Requirements

### Requirement: One card per agent
The crew canvas SHALL show one card for the orchestrator and one card per sub-agent role in the selected change, each showing agent type, model when known, status, and current activity (FR-30). The model SHALL be shown as its family label ("Claude Opus", "Claude Sonnet", "Claude Haiku", "Claude Fable") when the id names one of those families, else as the exact id, as a text node; with no model the line is absent (FR-30, FR-82, SEC-09).

#### Scenario: Six-way fan-out
- **WHEN** the projection holds an orchestrator and six running sub-agents for change `add-auth`
- **THEN** the canvas shows seven cards, each with its type, status, and activity

#### Scenario: Family labels
- **WHEN** the projection holds `main` with model `claude-opus-4-5-20251101`, `a1` with `us.anthropic.claude-sonnet-4-5-20250929-v1:0`, `a2` with `claude-3-5-haiku-20241022`, and `a3` with `claude-sonnet-4-5[1m]`
- **THEN** their cards read "Claude Opus", "Claude Sonnet", "Claude Haiku", and "Claude Sonnet"

#### Scenario: Unknown model id shown as text
- **WHEN** an agent's model is `<b>custom-model</b>`
- **THEN** its card shows the characters `<b>custom-model</b>` literally and no element is created

#### Scenario: No model
- **WHEN** an agent's model is empty
- **THEN** its card has no model line and its status word and icon are shown as before

#### Scenario: Label in both languages
- **WHEN** the user switches the dashboard language from English to Bahasa Indonesia
- **THEN** a card with model `claude-opus-4-5-20251101` still reads "Claude Opus"

### Requirement: Parent links drawn as wires
The canvas SHALL draw a wire from each sub-agent card to its parent card, solid when `parent_source` is `explicit` and dashed when it is `inferred` or `unknown` (FR-31 display, ARCHITECTURE §7.2).

#### Scenario: Inferred parent
- **WHEN** an agent has `parent_source: "inferred"`
- **THEN** its wire is dashed and the detail panel labels the parent as inferred

#### Scenario: Unknown parent
- **WHEN** an agent has `parent_source: "unknown"`
- **THEN** its card is attached under the orchestrator with a dashed wire

### Requirement: Grouped runs show a run count
When the projection groups repeated runs of one role, the canvas SHALL show one head card with the run count and, for two or more members, one sub-card per run beneath it (the newest six; older runs summed in one line). Each sub-card shows its run number, status as a word and an icon, activity, and peak-context meter. The head SHALL show the latest run's status and activity prefixed "Run i of n" (FR-32, ADR-077).

#### Scenario: Role ran three times
- **WHEN** an agent entry has `runs: 3`
- **THEN** its card shows "3 runs"

#### Scenario: Three runs of one role
- **WHEN** the run group of `backend-engineer` has three members, the first two `done` and the third `running` with activity `go test ./...`
- **THEN** the head card reads "backend-engineer · 3 runs", shows the word "Running" with the running icon and the activity "Run 3 of 3: go test ./..."
- **AND** beneath it three sub-cards read "Run 1 · backend-engineer" and "Run 2 · backend-engineer" with the word "Done" and the done icon, and "Run 3 · backend-engineer" with the word "Running" and the running icon

#### Scenario: One run has no sub-card
- **WHEN** a run group has a single member
- **THEN** its card shows no sub-card and no "Run i of n" prefix

#### Scenario: More than six runs
- **WHEN** a run group has eight members
- **THEN** the sub-cards for runs 3 to 8 are shown, one line beneath them reads "2 earlier runs", and the head's detail panel lists all eight runs

#### Scenario: Keyboard reaches each run
- **WHEN** the head card has focus and the user presses ArrowRight, then ArrowDown, then ArrowLeft
- **THEN** focus moves to the "Run 1" sub-card, announced one level below the head, then to "Run 2", then back to the head
- **AND** pressing Enter on a sub-card opens the detail panel for that run's agent, and Escape returns focus to the sub-card

#### Scenario: Child wires leave below the runs
- **WHEN** a run of the group spawned a child agent
- **THEN** the child's wire starts below the last sub-card of the head and crosses no sub-card

#### Scenario: Workflow members stay under their run
- **WHEN** a member of a run group belongs to a workflow run
- **THEN** it is drawn under the workflow run card and has no sub-card under the run group's head

#### Scenario: Run text rendered as text
- **WHEN** a run's activity is `<b>x</b>`
- **THEN** its sub-card shows the characters `<b>x</b>` literally and no element is created

### Requirement: Unassigned agents
Agents with no determinable change SHALL appear in an "Unassigned" group rather than being hidden (FR-33).

#### Scenario: Agent without change
- **WHEN** an agent has an empty `change_id`
- **THEN** it appears under "Unassigned" in the crew view

### Requirement: Status shown with word and icon
Every agent status (`queued`, `running`, `blocked`, `done`, `failed`, and paused) SHALL be shown with a visible word and an icon, never by colour alone (FR-34, FR-85).

#### Scenario: Blocked agent
- **WHEN** an agent's status is `blocked`
- **THEN** its card shows the word "Blocked" and the blocked icon

### Requirement: Peak context meter
Each card SHALL show peak context tokens against the model's context window, labelled "peak context", with a warning state at 80% and a critical state at 95%, each with a word as well as colour (FR-51, FR-52).

#### Scenario: Warning threshold
- **WHEN** an agent's peak context is 82% of its window
- **THEN** the meter shows the warning state and the word "Warning"

#### Scenario: Window unknown
- **WHEN** the model's context window is unknown
- **THEN** the meter shows the token count without a denominator or percentage

#### Scenario: Meter unavailable
- **WHEN** the projection has no context data for an agent
- **THEN** the meter is hidden rather than showing zero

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

### Requirement: Agent text rendered as text
All agent-originated text on the canvas and detail panel SHALL be rendered as text nodes, never interpreted as HTML (SEC-09).

#### Scenario: Markup in activity
- **WHEN** an agent's activity contains `<img src=x onerror=alert(1)>`
- **THEN** the characters are displayed literally and no element is created

### Requirement: Accessible canvas
The canvas SHALL be fully keyboard operable, meet WCAG 2.2 AA contrast in light and dark themes, and expose the parent relationship to assistive technology (FR-84, NFR-09).

#### Scenario: Axe scan
- **WHEN** an axe scan runs against the canvas with a fixture session
- **THEN** it reports no serious or critical issues

#### Scenario: Keyboard-only traversal
- **WHEN** the user navigates with arrow keys, Home, and End only
- **THEN** every card is reachable and its level and parent are announced

### Requirement: Reduced motion on the canvas
Card and wire updates on the canvas SHALL NOT animate when `prefers-reduced-motion: reduce` is set (NFR-09).

#### Scenario: Reduced motion
- **WHEN** a new agent card appears with reduced motion preferred
- **THEN** the card and its wire appear without a transition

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

### Requirement: Running cards animate
A crew card or run sub-card whose shown status is `running` SHALL twinkle its mark, show a turning ring beside its unchanged running icon, and sweep a light band behind its activity line. No other status animates. The status word and icon SHALL stay as they are, and with `prefers-reduced-motion: reduce` none of the three SHALL animate (FR-30, FR-85, NFR-09).

#### Scenario: Running card animates
- **WHEN** an agent's status is `running` and motion is allowed
- **THEN** its card's mark, status ring, and activity band animate, and the card still shows the word "Running" with the running icon

#### Scenario: Paused card is still
- **WHEN** a running agent is paused
- **THEN** its card shows the word "Paused" with the paused icon and nothing on the card animates

#### Scenario: Held card is still
- **WHEN** an agent's status is `blocked`
- **THEN** its card shows the word "Blocked" with the blocked icon and nothing on the card animates

#### Scenario: Reduced motion
- **WHEN** `prefers-reduced-motion: reduce` is set and an agent is `running`
- **THEN** the card's mark, status ring, and activity band have no running animation, and the card shows the word "Running" with the running icon

### Requirement: Crew counts in the canvas heading
The crew canvas heading SHALL show how many agents on the canvas are running, how many are blocked, and how many there are, as "N running · N blocked · N agents" in the status words of the current language. It SHALL count agents, not cards, and a paused agent SHALL NOT count as running. The counts SHALL update in place without an `aria-live` announcement, and SHALL be absent while the canvas is empty (FR-30, FR-34, FR-82).

#### Scenario: Fan-out counts
- **WHEN** the canvas shows the orchestrator, five running sub-agents, and one blocked sub-agent
- **THEN** the heading reads "5 running · 1 blocked · 7 agents"

#### Scenario: Run group members count one by one
- **WHEN** a run group of three members, one of them running, is the only sub-agent card beside the orchestrator
- **THEN** the heading counts 4 agents and 1 running

#### Scenario: Paused agent is not counted as running
- **WHEN** one of two running agents is paused
- **THEN** the running count is 1

#### Scenario: Counts in Bahasa Indonesia
- **WHEN** the user switches the language to Bahasa Indonesia
- **THEN** the counts use the Indonesian status words without a reload

#### Scenario: Keyboard order unchanged
- **WHEN** the user tabs through the crew region
- **THEN** the counts take no tab stop and the crew tree keeps its single tab stop

### Requirement: Last message to the agent on its card
An agent card SHALL show in its footer the newest message in the projection whose receiver is that agent: the sender's name and the body cut to 140 code points. The body SHALL be rendered as text. With no body, the footer SHALL show the sender and the message kind word. With no such message, the footer SHALL be absent. The full body stays in the detail panel (FR-30, FR-35, FR-44, SEC-09).

#### Scenario: Brief from the orchestrator
- **WHEN** the newest message to agent `a1` is a `msg.brief` from `main` with text `Implement the login form`
- **THEN** `a1`'s card footer reads "↳ Orchestrator: Implement the login form"

#### Scenario: Report to the orchestrator
- **WHEN** the newest message to `main` is a `msg.report` from a `backend-engineer` agent
- **THEN** the orchestrator card's footer names "backend-engineer" and shows the report text

#### Scenario: Long body cut on the card
- **WHEN** the newest message to an agent is 600 code points long
- **THEN** the footer shows its first 140 code points followed by "…", and the detail panel shows the projected body

#### Scenario: Markup in a brief
- **WHEN** the newest brief to an agent is `<img src=x onerror=alert(1)>`
- **THEN** the footer shows those characters literally and no element is created

#### Scenario: Body not captured
- **WHEN** the newest message to an agent has an empty body because content capture is off
- **THEN** the footer shows the sender and the word "Brief", and no body

#### Scenario: No message yet
- **WHEN** no message in the projection names the agent as receiver
- **THEN** its card has no last-message footer

### Requirement: Files touched on the card
An agent card and a run sub-card SHALL show how many distinct files the agent has written, from the projection's file list for that agent, as "N files". It SHALL show "64+ files" when the list is full, and SHALL show no count when the agent has written none (FR-30).

#### Scenario: Three files written
- **WHEN** an agent's completed writes named `a.go`, `b.go`, `a.go`, and `c.go`
- **THEN** its card shows "3 files"

#### Scenario: Nothing written
- **WHEN** an agent only read files
- **THEN** its card shows no files count

#### Scenario: Full list
- **WHEN** an agent has written 70 distinct files
- **THEN** its card shows "64+ files"

#### Scenario: Redacted export
- **WHEN** a session is exported redacted and the export page is opened
- **THEN** no card shows a files count, because the redacted export carries no file names

### Requirement: Change task progress on the card
An agent card whose agent has a change SHALL show that change's task progress from the OpenSpec CLI as "done/total change tasks". The label SHALL name the change's progress and never claim a task for the agent. It SHALL be absent for the orchestrator, run sub-cards, Unassigned agents, and a change with no task count (FR-30, FR-22, FR-23).

#### Scenario: Change with tasks
- **WHEN** an agent of change `add-auth` is shown and the CLI reported 3 of 10 tasks done for `add-auth`
- **THEN** its card shows "3/10 change tasks"

#### Scenario: Progress follows the CLI
- **WHEN** a later `change.sync` reports 4 of 10 tasks done for `add-auth`
- **THEN** the card shows "4/10 change tasks" without a reload

#### Scenario: Unassigned agent
- **WHEN** an agent has no change
- **THEN** its card shows no task progress

#### Scenario: No task count
- **WHEN** the agent's change has a total of 0 tasks
- **THEN** its card shows no task progress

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
