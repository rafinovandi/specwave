# Spec Delta

## MODIFIED Requirements

### Requirement: Hand-off animation
When a new message arrives, the dashboard SHALL animate a hand-off on the crew canvas. A light travels along the drawn wires from the sender's card to the receiver's card, passing card by card through every card between them on the tree, and each card it reaches lights briefly. Simultaneous hand-offs play one after another. History, whether in a snapshot or applied by a replay seek, plays none (FR-43).

#### Scenario: Two messages at once
- **WHEN** two messages arrive in the same frame
- **THEN** their hand-offs play in arrival order, not overlapping

#### Scenario: Replay by click
- **WHEN** the user activates a message in the list by click or Enter
- **THEN** its hand-off animation plays again

#### Scenario: Light follows the wire
- **WHEN** a brief goes from the orchestrator to a sub-agent whose wire bends around other cards
- **THEN** the light starts where the wire leaves the orchestrator's card, follows each bend of that wire, and ends where it enters the sub-agent's card

#### Scenario: Walk through the chain
- **WHEN** a brief goes from the orchestrator to a member of a workflow run, whose card hangs under the run's card
- **THEN** the light travels the orchestrator-to-run wire and then the run-to-member wire, and the orchestrator card, the run card, and the member card each light in that order

#### Scenario: Report up the chain
- **WHEN** an agent two levels below the orchestrator reports to its parent
- **THEN** the light travels only the wire between those two cards, from the child's card to the parent's

#### Scenario: Card not on the canvas
- **WHEN** the receiver's card is not drawn, because it belongs to another change, is inside a collapsed workflow run, or the board view is shown
- **THEN** no light plays and nothing else on the page changes

#### Scenario: History does not play
- **WHEN** the dashboard loads a session that already holds messages
- **THEN** no hand-off plays until a new event arrives

#### Scenario: Scrolled or zoomed canvas
- **WHEN** the crew canvas is scrolled or zoomed and a hand-off plays
- **THEN** the light stays on the drawn wires at that scroll position and zoom level, and is clipped by the canvas like the wires

### Requirement: Reduced motion
When `prefers-reduced-motion: reduce` is set, the dashboard SHALL NOT animate hand-offs or light cards. It SHALL announce each new hand-off, whether a message, an agent start, or an agent finish, through an `aria-live` region with the sender, the receiver, and the kind as words (FR-43, NFR-09).

#### Scenario: Reduced motion enabled
- **WHEN** a message arrives with reduced motion preferred
- **THEN** no spark is animated and screen readers hear the sender, receiver, and kind

#### Scenario: Start announced
- **WHEN** an agent `backend-engineer` starts under `main` with reduced motion preferred and no brief is paired with it
- **THEN** no card lights, `document.getAnimations()` lists no running animation, and the live region reads the sender `main`, the receiver `backend-engineer`, and the word "Start"

## ADDED Requirements

### Requirement: Start and finish hand-offs
When an agent other than the orchestrator starts, the dashboard SHALL play a hand-off from its parent's card to its card, and when it finishes (`done` or `failed`), from its card to its parent's card. A start or finish and a message between the same two agents in the same direction within 5 s of recorded time SHALL play once, under the message's kind while the start or finish still waits or is held; once it has played, the later message plays none (FR-43, FR-40, FR-34).

#### Scenario: Start with no paired brief
- **WHEN** an `agent.spawn` arrives for `backend-engineer` with parent `main` and the correlator derived no brief for it
- **THEN** a hand-off plays from the orchestrator's card to `backend-engineer`'s card

#### Scenario: Start with a brief
- **WHEN** an `agent.spawn` for `qa-engineer` and the `msg.brief` from `main` to `qa-engineer` arrive together
- **THEN** exactly one hand-off plays from the orchestrator's card to `qa-engineer`'s card, in the brief's kind colour, and the announcement under reduced motion says "Brief"

#### Scenario: Finish then report
- **WHEN** `qa-engineer` stops and its `msg.report` to `main` arrives 2 s of recorded time later
- **THEN** exactly one hand-off plays from `qa-engineer`'s card to the orchestrator's card

#### Scenario: Failed agent
- **WHEN** an agent's status becomes `failed`
- **THEN** a hand-off plays from its card to its parent's card, and the agent's card still shows the word "Failed" and its icon

### Requirement: Hand-off backlog stays bounded
At most 20 hand-offs SHALL wait to play; past that, the oldest waiting one is dropped. With 5 or more waiting, each plays in half its time. A burst MUST NOT delay the message list, which lists every message (FR-43, FR-42, NFR-01).

#### Scenario: Burst of messages
- **WHEN** 30 messages arrive within one second
- **THEN** the message list shows all 30 at once, at most 20 hand-offs wait to play, and the oldest waiting ones are dropped
