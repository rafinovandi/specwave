# change-board Specification

## Purpose

Gives an overview of every OpenSpec change in the project grouped by phase, with CLI-reported task progress, and a way into each change's crew view.

## Requirements

### Requirement: Lanes by phase
The "All changes" view SHALL group changes into the lanes "No tasks", "In progress", "Complete", and "Archived", using the status and task counts reported by `openspec list --json` and the archive state (FR-74).

#### Scenario: Mixed changes
- **WHEN** the projection holds one change with 0 tasks, one with 3 of 8 done, one with 8 of 8 done, and one archived
- **THEN** each lane contains exactly one of them

#### Scenario: Archived wins
- **WHEN** an archived change also reports all tasks complete
- **THEN** it appears only in "Archived"

### Requirement: Lane counts match the CLI
Each lane SHALL show the number of changes it contains, and the counts SHALL match the reconciled CLI data (FR-74).

#### Scenario: Counts after reconciliation
- **WHEN** a reconciliation moves a change from in progress to complete
- **THEN** both lane counts update without a page reload

### Requirement: Change card content
Each change card SHALL show the change id, its current stage as word and icon, task progress as `completedTasks / totalTasks` with a progress bar, and the number of running agents (FR-74, FR-85).

#### Scenario: Card content
- **WHEN** change `add-auth` has 3 of 8 tasks done, stage `apply`, and two running agents
- **THEN** its card shows "add-auth", "Apply", "3 / 8", and "2 agents"

#### Scenario: Title rendered as text
- **WHEN** a change title reported by the CLI contains markup characters
- **THEN** the card shows them literally and creates no element (SEC-09)

### Requirement: Open crew view from the board
Selecting a change card SHALL open that change's crew view with its pipeline, crew canvas, and message stream (FR-76).

#### Scenario: Keyboard selection
- **WHEN** a change card has focus and the user presses Enter
- **THEN** the dashboard shows the crew view for that change

### Requirement: Accessible board
The board SHALL be operable by keyboard alone, expose lane names and counts to assistive technology, and meet WCAG 2.2 AA contrast in light and dark themes (FR-84, NFR-09).

#### Scenario: Axe scan
- **WHEN** an axe scan runs on the board with a four-lane fixture
- **THEN** it reports no serious or critical issues

#### Scenario: Keyboard-only traversal
- **WHEN** the user tabs through the board
- **THEN** each lane heading with its count and each card is reachable in lane order without a pointer

### Requirement: Reduced motion on lane moves
When `prefers-reduced-motion: reduce` is set, a card moving between lanes SHALL NOT animate and the move SHALL be announced through an `aria-live` region (NFR-09).

#### Scenario: Change completes with reduced motion
- **WHEN** a change moves from "In progress" to "Complete" with reduced motion preferred
- **THEN** the card appears in the new lane without a transition and screen readers hear the move
