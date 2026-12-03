# worktree-labels Specification

## Purpose

Shows which git worktree and branch each agent is working in, so parallel sub-agents in separate worktrees can be told apart at a glance.

## Requirements

### Requirement: Worktree lifecycle events
`worktree.create` and `worktree.remove` events, from any producer, SHALL set and mark an agent's worktree; a Claude Code `WorktreeCreate` or `WorktreeRemove` payload that arrives SHALL stay an `unknown_event` note answered with `{}` (ADR-030, FR-13).

#### Scenario: Worktree created
- **WHEN** a `worktree.create` event for an agent carries a `path` and a `branch`
- **THEN** that agent's worktree is that path and its branch is that branch

#### Scenario: Claude Code worktree payload
- **WHEN** a Claude Code `WorktreeCreate` or `WorktreeRemove` payload is received
- **THEN** it is recorded as a `note` of type `unknown_event` with its raw payload, and no `worktree.create` or `worktree.remove` event is recorded

#### Scenario: Observational response
- **WHEN** a `WorktreeCreate` or `WorktreeRemove` hook is received
- **THEN** the response is `200` with `{}` and never carries a decision, `updatedInput`, or `continue: false` (NFR-05)

### Requirement: Worktree attributed to an agent
The system SHALL attribute a worktree to an agent from the worktree event's agent, or else from the agent's `cwd` when it lies outside the session root directory (FR-75).

#### Scenario: Attribution from cwd
- **WHEN** an agent's tool events report `cwd` `/repo/.worktrees/task-3` while the session root is `/repo`
- **THEN** that agent's worktree is `/repo/.worktrees/task-3`

#### Scenario: Agent in session root
- **WHEN** an agent's `cwd` equals the session root
- **THEN** no worktree is attributed to it

### Requirement: Worktree and branch on the card
Each agent card with an attributed worktree SHALL show a shortened worktree path and the branch, and SHALL expose the full path in an accessible label and in the detail panel (FR-75, FR-84).

#### Scenario: Six parallel agents
- **WHEN** six agents work in six different worktrees
- **THEN** each card shows its own shortened path, and the branch when one was reported

#### Scenario: Long path
- **WHEN** a worktree path is `/Users/a/projects/repo/.worktrees/add-auth-task-3`
- **THEN** the card shows a shortened form ending in `add-auth-task-3` and the full path is available to screen readers

#### Scenario: Full path by keyboard
- **WHEN** a card has keyboard focus
- **THEN** the full worktree path is available without a pointer hover, through the accessible name and the detail panel opened with Enter

### Requirement: Path and branch rendered as text
Worktree paths and branch names SHALL be rendered as text nodes only, never interpreted as HTML (SEC-09).

#### Scenario: Markup in branch name
- **WHEN** a branch name reported by the harness contains `<b>x</b>`
- **THEN** the card shows the characters literally and creates no element

### Requirement: Branch unknown
When a worktree is known but its branch is not, the card SHALL show the path without a branch rather than a placeholder value (FR-75).

#### Scenario: No branch reported
- **WHEN** a worktree was attributed from `cwd` only
- **THEN** the card shows the shortened path and no branch label

### Requirement: Removed worktree
When a worktree is removed, the agent card SHALL keep showing the last worktree with a "removed" marker shown as a word (FR-75, FR-85).

#### Scenario: Worktree removed after agent finished
- **WHEN** a `worktree.remove` event arrives for an agent's worktree
- **THEN** the card shows the path with the word "removed"
