# approval-inbox Specification

## Purpose

Gives the person watching a session one place to review each pending permission request with its context and approve or deny it from the browser.

## Requirements

### Requirement: Pending requests are listed with context
The dashboard SHALL show every pending permission request in a "Needs your permission" region with tool, command or arguments, requesting agent, change, and age that updates at least once per second (FR-63, FR-80).

#### Scenario: Request arrives
- **WHEN** an `approval.request` event is received on the stream
- **THEN** a card appears in the inbox within 1 second showing tool, command, agent, change, and age

### Requirement: Approve and deny actions
Each pending card SHALL offer Approve and Deny actions that post the decision with the session token, and SHALL disable both actions while the post is in flight (FR-64).

#### Scenario: Approve
- **WHEN** the user activates Approve on a pending card
- **THEN** the UI posts `{"outcome":"allow"}` to `/v1/approvals/{id}/decision` and the card moves to the decided list when `approval.decision` arrives

#### Scenario: Conflict from another tab
- **WHEN** the decision post returns 409
- **THEN** the card shows that the request was already resolved and moves to the decided list

### Requirement: Denial reason
Deny SHALL let the user enter an optional reason of up to 2,000 characters that is sent as `message` (FR-65).

#### Scenario: Deny with reason
- **WHEN** the user denies with the reason "Use the scratch database instead."
- **THEN** the posted body is `{"outcome":"deny","message":"Use the scratch database instead."}`

### Requirement: Decided requests collapse
Decided and expired requests SHALL be kept in a collapsed list showing outcome, who decided, and time to decide (FR-66).

#### Scenario: Expired request
- **WHEN** an `approval.decision` with outcome `expired` arrives
- **THEN** the card leaves the pending region and appears in the collapsed list labelled "Expired, sent to terminal"

### Requirement: Agent text is rendered as text
Command, arguments, and any agent-originated text in the inbox MUST be rendered as text nodes, never as HTML (SEC-09).

#### Scenario: Markup in a command
- **WHEN** a request's command contains `<img src=x onerror=alert(1)>`
- **THEN** the card shows the literal characters and no element is created

### Requirement: Keyboard and status accessibility
The inbox SHALL be fully operable by keyboard with visible focus, and each status SHALL be conveyed by a word and an icon, not colour alone (FR-84, FR-85).

#### Scenario: Keyboard-only decision
- **WHEN** a keyboard user tabs to a pending card and presses Enter on Deny then submits the reason
- **THEN** the decision is posted and focus moves to the next pending card or the inbox heading

#### Scenario: Status as word and icon
- **WHEN** a request is pending, approved, denied, or expired
- **THEN** its card shows the matching status word with an icon, and the status remains readable with colour removed

### Requirement: Reduced motion in the inbox
When `prefers-reduced-motion` is set, new and resolved cards SHALL appear and leave without animation, and each new pending request SHALL be announced through an `aria-live` region (NFR-09, FR-84).

#### Scenario: Request arrives with reduced motion
- **WHEN** reduced motion is preferred and an `approval.request` event arrives
- **THEN** the card appears without a transition and the live region announces the tool and the requesting agent
