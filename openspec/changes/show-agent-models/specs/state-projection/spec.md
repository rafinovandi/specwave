## ADDED Requirements

### Requirement: Agent model follows the latest event that names one
An agent's projected `model` SHALL be the `agent.model` of the latest applied event for that agent that has a non-empty one, whatever its kind (`session.start`, `usage.tokens`, or any other kind applied to agents; a `note`, `change.sync`, or an unknown kind leaves it unchanged), and an event without one MUST leave it unchanged. The Go projector and the TypeScript reducer SHALL agree on it for every golden session (FR-30, FR-72, NFR-07).

#### Scenario: Model switch
- **WHEN** `session.start` for `main` with `agent.model` `claude-opus-4-5-20251101` is applied, then `usage.tokens` for `main` with `agent.model` `claude-sonnet-4-5-20250929`
- **THEN** `main`'s model is `claude-sonnet-4-5-20250929`

#### Scenario: Reading without a model
- **WHEN** a `usage.tokens` with `unavailable: true` and no `agent.model` is applied to an agent whose model is `claude-sonnet-4-5-20250929`
- **THEN** the agent's model stays `claude-sonnet-4-5-20250929`

#### Scenario: Log written before models were reported
- **WHEN** a golden session recorded before this change, whose `usage.tokens` events carry no `agent.model`, is folded
- **THEN** the result equals its committed expected state unchanged

#### Scenario: Reducer parity
- **WHEN** the golden session `agent-models` is folded by the Go projector and by the TypeScript reducer
- **THEN** both produce its committed expected state
