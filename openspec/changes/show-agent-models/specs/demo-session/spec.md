## MODIFIED Requirements

### Requirement: Bundled demo session
The binary SHALL contain one recorded demo session that includes an orchestrator, at least three sub-agents spawned in parallel, brief, report and relay messages, stage transitions from explore to archive, context usage and a model id for each agent, and at least one approval request followed by a decision (FR-73, FR-30).

#### Scenario: Demo content is complete
- **WHEN** the bundled demo log is folded into a projection
- **THEN** the projection contains at least three sub-agents with a parent, at least one relay message, one decided approval request, and a change whose archive stage is done

#### Scenario: Demo agents have models
- **WHEN** the bundled demo log is folded into a projection
- **THEN** every agent has a non-empty model, the orchestrator's names the Opus family and at least one sub-agent's names another family
