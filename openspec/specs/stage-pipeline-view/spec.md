# stage-pipeline-view Specification

## Purpose

Shows where the selected OpenSpec change is in its lifecycle, stage by stage, and lets the viewer switch which change the dashboard is focused on.

## Requirements

### Requirement: Eight-stage pipeline per change
For the selected change the dashboard SHALL show the stages `explore`, `propose`, `specs`, `design`, `tasks`, `apply`, `verify`, `archive` in order, each with its status from the projection (FR-23).

#### Scenario: Change in apply
- **WHEN** the selected change has planning stages done and `apply` running
- **THEN** the pipeline shows four done stages, `apply` running and marked current, and the rest queued

### Requirement: Stage status with word and icon
Each stage SHALL show its status (`queued`, `running`, `done`, `blocked`, `failed`) as a word and an icon, never by colour alone (FR-23, FR-85).

#### Scenario: Blocked stage
- **WHEN** the `tasks` stage is blocked
- **THEN** it shows the word "Blocked" and the blocked icon

### Requirement: Task progress on apply
The `apply` stage SHALL show `completedTasks / totalTasks` as reported by the projection (FR-23).

#### Scenario: Progress shown
- **WHEN** the projection reports 3 completed of 8 tasks
- **THEN** the `apply` stage shows "3 / 8"

### Requirement: Change switcher
The dashboard SHALL list known changes with their current stage and show counts of active and archived changes; selecting a change SHALL scope the pipeline, crew canvas, and message stream to it (FR-80).

#### Scenario: Switch change
- **WHEN** the user selects `add-billing` in the switcher
- **THEN** the pipeline, crew canvas, and message stream show `add-billing`

#### Scenario: Default selection
- **WHEN** the dashboard loads with several changes
- **THEN** the change with the most recent activity is selected

### Requirement: OpenSpec unavailable notice
When the session state reports OpenSpec as unavailable, the dashboard SHALL hide the pipeline and show a notice with the reason, while the crew canvas and message stream remain available (FR-25).

#### Scenario: CLI missing
- **WHEN** the session state says the OpenSpec CLI was not found
- **THEN** the pipeline region shows a notice explaining that and the crew canvas still renders

#### Scenario: Reason rendered as text
- **WHEN** the unavailable reason contains markup characters from CLI error output
- **THEN** the notice shows them literally and creates no element (SEC-09)

### Requirement: Version notice
When the session state carries an OpenSpec version notice, the dashboard SHALL show it without blocking any other view (FR-26).

#### Scenario: Untested version
- **WHEN** the session state reports an untested OpenSpec version
- **THEN** a dismissible notice names the version and all panels remain usable

### Requirement: Keyboard and contrast
The pipeline and switcher SHALL be operable by keyboard alone and meet WCAG 2.2 AA contrast in light and dark themes (FR-84, NFR-09).

#### Scenario: Keyboard switch
- **WHEN** the switcher has focus and the user uses arrow keys and Enter
- **THEN** the selected change changes without a pointer

### Requirement: Reduced motion on stage changes
When `prefers-reduced-motion: reduce` is set, stage status changes SHALL NOT animate and SHALL be announced through an `aria-live` region (NFR-09).

#### Scenario: Stage advances with reduced motion
- **WHEN** `apply` changes from `running` to `done` with reduced motion preferred
- **THEN** the step updates without a transition and screen readers hear the new status
