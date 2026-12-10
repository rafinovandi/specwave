# command-panel Specification

## Purpose

Lets a viewer see the command that set the crew to work: the latest prompt the user sent to the orchestrator and the agents and workflow runs the orchestrator started after it. A short illustration plays once when the prompt arrives. Prompt text is shown only as it was stored and redacted.

## Requirements

### Requirement: Latest prompt shown as text
The crew canvas SHALL show a command panel with the latest prompt the user sent to the orchestrator in the session shown (a `note` event of type `user_prompt`, never `task_notification`), with its time of day. The panel shows the first 120 code points of the prompt with whitespace runs collapsed to one space, followed by an ellipsis when cut. A leading slash command is shown as its own token (FR-45).

#### Scenario: Prompt sent
- **WHEN** a `note` event of type `user_prompt` with prompt `Fix the login bug` arrives for the session shown
- **THEN** the command panel shows the text `Fix the login bug` in its prompt pill and the event's time of day

#### Scenario: Long prompt
- **WHEN** a prompt of 300 code points with line breaks arrives
- **THEN** the pill shows its first 120 code points with every whitespace run as one space, followed by `…`

#### Scenario: Slash command
- **WHEN** the prompt is `/openspec-apply add-dark-mode`
- **THEN** the pill shows `/openspec-apply` as a separate command token followed by the text `add-dark-mode`

#### Scenario: Background agent result is not a prompt
- **WHEN** a `note` event of type `task_notification` arrives after a prompt
- **THEN** the panel still shows the earlier prompt

#### Scenario: Newer prompt
- **WHEN** a second `user_prompt` note arrives
- **THEN** the panel shows the second prompt only

#### Scenario: Another session
- **WHEN** the dashboard switches to a session whose prompts it has not seen
- **THEN** the panel shows its empty state, not the earlier session's prompt

### Requirement: Prompt rendered as text
The prompt SHALL be rendered as a text node only: markup, markdown, and URLs in it are shown literally and never interpreted or turned into links (SEC-09, FR-45).

#### Scenario: Markup in a prompt
- **WHEN** the prompt is `<img src=x onerror=alert(1)> **bold**`
- **THEN** the pill shows those characters literally, no element is created from them, and no script runs

### Requirement: Prompt text privacy
The panel SHALL show only the prompt text the event carries, after the server's secret masking. With no text, it shows the prompt's length when the event has one, and otherwise a notice that the text is not available, such as in a default export. The panel MUST NOT write prompt text to storage, the URL, a request, or an export (FR-71, SEC-06, SEC-09, SEC-10).

#### Scenario: Secret in a prompt
- **WHEN** the user's prompt contained an API key that the server replaced with `[redacted]`
- **THEN** the pill shows `[redacted]` in its place

#### Scenario: Capture off
- **WHEN** `store.capture_content` is `false` and a prompt of 42 characters arrives
- **THEN** the pill shows no prompt text and says the text was not stored, with the length 42

#### Scenario: Default export
- **WHEN** a session exported without `--include-content` is opened and it contains a `user_prompt` note
- **THEN** the panel says the prompt text is not in this export and shows no prompt text, and the export file contains no prompt text

#### Scenario: Export with content
- **WHEN** a session exported with `--include-content` is opened
- **THEN** the panel shows the latest prompt's masked text as in the live view

#### Scenario: Nothing persisted
- **WHEN** a prompt is shown and the page is inspected
- **THEN** neither `localStorage`, `sessionStorage`, nor the address bar holds any of its text, and the page has made no request carrying it

### Requirement: Agents started by the prompt
The panel SHALL list the sub-agents the orchestrator started at or after the latest prompt's time, and the workflow runs it launched in that time, in start order. Each entry shows its name and its status as a word and an icon. At most 8 entries are listed, followed by a count of the rest (FR-45, FR-30, FR-36, FR-85).

#### Scenario: Three agents started
- **WHEN** after a prompt the orchestrator starts `backend-engineer`, `frontend-engineer` and `qa-engineer`, and `backend-engineer` finishes
- **THEN** the panel lists the three in that order, `backend-engineer` with the word "Done" and its icon and the others with "Running" and its icon

#### Scenario: Many agents
- **WHEN** 12 agents are started after the prompt
- **THEN** the panel lists the first 8 and the text "+4 more"

#### Scenario: Agents of an earlier prompt
- **WHEN** an agent was started before the latest prompt
- **THEN** it is not listed in the panel

#### Scenario: Nothing started yet
- **WHEN** a prompt has arrived and no agent has started since
- **THEN** the panel says that no agent has started yet

### Requirement: Command illustration plays once
When a new prompt arrives, the panel SHALL play once and not loop: the prompt types into the pill, the send button presses, the orchestrator's card lights, and a dashed wire reveals to each listed agent as it starts. A prompt that is shown from history, such as an export being opened, a replay scrub or seek, or a recovered session, appears in its final frame with no animation (FR-45, FR-43).

#### Scenario: Live prompt
- **WHEN** a prompt arrives while the dashboard is open and motion is allowed
- **THEN** the prompt text is revealed in the pill, the send button presses, and the orchestrator card lights once; within 3 s no animation of the panel is still running

#### Scenario: Agent joins later
- **WHEN** an agent starts 20 s after the prompt
- **THEN** only its own wire and entry animate in, and the rest of the panel does not play again

#### Scenario: Export opened
- **WHEN** an export that contains a prompt is opened
- **THEN** the panel shows the final frame and no animation runs

### Requirement: Reduced motion in the command panel
When `prefers-reduced-motion: reduce` is set, the panel SHALL show its final frame at once: no typing, no button press, no wire reveal, no entry pop, and no card glow. Every word it shows is the same as with motion (NFR-09, FR-45).

#### Scenario: Reduced motion
- **WHEN** a prompt arrives and agents start with reduced motion preferred
- **THEN** the prompt text and the agent entries appear at once, `document.getAnimations()` lists no running animation, and the entries keep their status words and icons

### Requirement: Command panel empty state
With no prompt seen for the session shown, the panel SHALL show a single line saying no prompt has been seen yet and that the next prompt sent to the orchestrator will appear there. A page reload shows the empty state until the next prompt, because the panel reads prompts as events arrive (FR-45).

#### Scenario: Fresh page
- **WHEN** the dashboard opens on a session and no `user_prompt` note arrives
- **THEN** the panel shows the empty-state line and no pill or agent list

### Requirement: Accessible command panel
The panel SHALL be a group labelled by a visible heading. Its prompt, time, and agent entries are readable text in reading order, and its decorative wires and motion are hidden from assistive technology. It adds no tab stop, so the crew tree keeps its single tab stop. Every string is in English and Bahasa Indonesia, and contrast meets WCAG 2.2 AA in both themes (FR-84, FR-82, NFR-09).

#### Scenario: Screen reader
- **WHEN** a screen reader reads the panel
- **THEN** it hears the heading, the prompt text, the time, and each agent with its status word, and nothing for the decorative wires

#### Scenario: Keyboard only
- **WHEN** a keyboard user tabs through the crew region with a prompt shown
- **THEN** no element of the command panel takes focus, and the crew tree still has exactly one tab stop

#### Scenario: Language switch
- **WHEN** the user switches the language to Bahasa Indonesia
- **THEN** the panel's heading, empty state, notices, and status words are in Indonesian, and the prompt text and agent names stay as written

#### Scenario: Axe and themes
- **WHEN** an axe scan runs on the crew view with a prompt shown in the light and dark themes
- **THEN** it reports no serious issues
