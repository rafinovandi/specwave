# message-stream Specification

## Purpose

Lets a viewer read every brief, report, relay, follow-up, resume, and error exchanged within a change, and see each hand-off travel between agents on the crew canvas.

## Requirements

### Requirement: Per-change message list
The dashboard SHALL show the messages of the selected change, newest first, each with its kind, sender, receiver, time, and body (FR-42).

#### Scenario: Change selected
- **WHEN** the user selects change `add-auth`
- **THEN** the messages whose `change_id` is `add-auth` are listed, newest at the top, together with the messages that have no change (the server writes a change on a message only from a stage signal, so most are unassigned); messages of other changes are not listed (amended by user decision 2026-12-02, with `add-stage-pipeline-ui`; selecting Unassigned lists only the unassigned messages)

### Requirement: Bounded DOM size
The message list SHALL keep at most the 150 newest messages in the DOM (FR-42).

#### Scenario: 200 messages
- **WHEN** a change has 200 messages in the projection
- **THEN** the list contains exactly the 150 newest message elements

### Requirement: Message kind shown with word and icon
Each message SHALL show its kind (`brief`, `report`, `relay`, `followup`, `resume`, `error`) as a visible word and an icon, never by colour alone (FR-41 display, FR-85).

#### Scenario: Relay message
- **WHEN** a `msg.relay` message is listed
- **THEN** it shows the word "Relay", its icon, and the agent it was relayed via

### Requirement: Message body rendered as text
Message bodies SHALL be rendered as text nodes only, using the projection's truncated body, with an indication when the body was truncated (FR-44, SEC-09).

#### Scenario: Truncated body
- **WHEN** a message body in the projection was truncated at 2,000 characters
- **THEN** the item shows the truncated text and a "truncated" marker

#### Scenario: Markup in body
- **WHEN** a body contains HTML markup
- **THEN** the markup is displayed literally

### Requirement: Hand-off animation
When a new message arrives, the dashboard SHALL animate a hand-off along the wire from the sender's card to the receiver's card, playing simultaneous hand-offs one after another (FR-43).

#### Scenario: Two messages at once
- **WHEN** two messages arrive in the same frame
- **THEN** their hand-offs play in arrival order, not overlapping

#### Scenario: Replay by click
- **WHEN** the user activates a message in the list by click or Enter
- **THEN** its hand-off animation plays again

### Requirement: Keyboard operation of the list
The message list SHALL be operable by keyboard alone: each message is focusable in order and activatable with Enter (FR-84).

#### Scenario: Keyboard only
- **WHEN** the user tabs into the list and moves with arrow keys
- **THEN** focus moves message by message and Enter replays the focused message's hand-off

### Requirement: Reduced motion
When `prefers-reduced-motion: reduce` is set, the dashboard SHALL NOT animate hand-offs and SHALL announce each new message through an `aria-live` region (FR-43, NFR-09).

#### Scenario: Reduced motion enabled
- **WHEN** a message arrives with reduced motion preferred
- **THEN** no spark is animated and screen readers hear the sender, receiver, and kind
