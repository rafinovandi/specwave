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
When the projection groups repeated runs of one role, the card SHALL show the run count (FR-32).

#### Scenario: Role ran three times
- **WHEN** an agent entry has `runs: 3`
- **THEN** its card shows "3 runs"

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
Selecting a card SHALL open a detail panel showing role, the exact model id (or a word for unknown), parent, start and end time, related tasks, token usage, and the agent's latest messages (FR-35, FR-30).

#### Scenario: Open by keyboard
- **WHEN** a card has focus and the user presses Enter
- **THEN** the detail panel opens and focus moves into it; Escape closes it and returns focus to the card

#### Scenario: Exact model id
- **WHEN** the detail panel opens for a card that reads "Claude Sonnet" and whose model is `claude-sonnet-4-5-20250929`
- **THEN** the panel's Model row shows `claude-sonnet-4-5-20250929`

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
