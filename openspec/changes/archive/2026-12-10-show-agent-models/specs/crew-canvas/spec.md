## MODIFIED Requirements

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

### Requirement: Agent detail panel
Selecting a card SHALL open a detail panel showing role, the exact model id (or a word for unknown), parent, start and end time, related tasks, token usage, and the agent's latest messages (FR-35, FR-30).

#### Scenario: Open by keyboard
- **WHEN** a card has focus and the user presses Enter
- **THEN** the detail panel opens and focus moves into it; Escape closes it and returns focus to the card

#### Scenario: Exact model id
- **WHEN** the detail panel opens for a card that reads "Claude Sonnet" and whose model is `claude-sonnet-4-5-20250929`
- **THEN** the panel's Model row shows `claude-sonnet-4-5-20250929`
