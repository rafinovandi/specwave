# steer-composer Specification

## Purpose

Gives the person watching a session a way to write a note to one agent, follow its delivery, and pause or resume that agent from its detail panel.

## Requirements

### Requirement: Compose a note for the selected agent
The agent detail panel SHALL include a note box accepting up to 2,000 characters that posts the text, unchanged, to `/v1/agents/{id}/notes` with the session token when the user submits it (FR-67, FR-80).

#### Scenario: Send a note
- **WHEN** the user types "Use the scratch database, not staging." and submits
- **THEN** the UI posts exactly that text and the note appears as Queued once `steer.queued` arrives

#### Scenario: Over the limit
- **WHEN** the text exceeds 2,000 characters
- **THEN** submit is disabled and a character count explains why

### Requirement: Note state is visible
Each note SHALL show its state, Queued, Delivered with time, Expired, or Withdrawn, with a word and an icon, on the agent card and in the detail panel (FR-6A, FR-85).

#### Scenario: Delivered
- **WHEN** a `steer.delivered` event arrives for a note
- **THEN** the note shows Delivered with the delivery time and the `via` hook

### Requirement: Withdraw a queued note
A queued note SHALL offer a Withdraw action that sends the DELETE request; delivered or expired notes MUST NOT offer it (FR-6A).

#### Scenario: Too late to withdraw
- **WHEN** Withdraw returns 409 because the note was just delivered
- **THEN** the note shows Delivered and the Withdraw action disappears

### Requirement: Expired notes are surfaced
When a note expires, the UI SHALL announce it and offer to resend the same text to the orchestrator, sending only after the user confirms (FR-6A, SEC-11).

#### Scenario: Resend to orchestrator
- **WHEN** a note expires and the user chooses Resend to orchestrator
- **THEN** the composer for the orchestrator opens pre-filled with the text and nothing is sent until the user submits

### Requirement: Pause toggle
The detail panel SHALL offer Pause and Resume for the selected agent, show Paused with a word and an icon on its card, and show when a pause lifted because it expired (FR-6C, FR-85).

#### Scenario: Pause expires
- **WHEN** `agent.resume` with `reason` `expired` arrives
- **THEN** the card shows that the pause lifted automatically

### Requirement: Disabled state explains itself
When steering is disabled (403), the server is disconnected, or the agent has ended, the composer and pause toggle SHALL be disabled with a message stating the reason (TRD §5.8; ARCHITECTURE §7.5).

#### Scenario: Flag off
- **WHEN** the server reports `interaction.steer` is `false`
- **THEN** the composer is disabled with text explaining how to enable `interaction.steer`

### Requirement: Composer only sends what the user typed
The UI MUST NOT pre-fill, compose, or auto-send a note from agent output, messages, or tool results; the only pre-fill is the user's own expired note on resend (SEC-11).

#### Scenario: No auto-send
- **WHEN** a report message arrives for the agent
- **THEN** the composer content is unchanged and no note request is made

### Requirement: Composer is keyboard operable
The note box, submit, Withdraw, Resend and Pause/Resume controls SHALL be reachable and operable by keyboard with visible focus (FR-84).

#### Scenario: Keyboard-only note
- **WHEN** a keyboard user tabs into the detail panel, types a note, and presses the submit shortcut or activates Send
- **THEN** the note is posted and focus stays in the composer with the new Queued note announced

### Requirement: Note and agent text rendered as text
Note text, agent names, and any agent-originated text shown in the composer or on the card MUST be rendered as text nodes, never as HTML (SEC-09).

#### Scenario: Markup in a note
- **WHEN** a delivered note contains `<b>now</b>`
- **THEN** the panel shows the literal characters and creates no element

### Requirement: Reduced motion for note state changes
When `prefers-reduced-motion` is set, note state changes and pause changes SHALL update without animation and be announced through an `aria-live` region (NFR-09).

#### Scenario: Delivered with reduced motion
- **WHEN** reduced motion is preferred and `steer.delivered` arrives
- **THEN** the note changes to Delivered without a transition and the live region announces the delivery
