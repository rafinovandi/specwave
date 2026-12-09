## MODIFIED Requirements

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

## ADDED Requirements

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
