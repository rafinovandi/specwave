# Spec Delta

## MODIFIED Requirements

### Requirement: Layout regions
The page SHALL provide regions for the approval inbox, change switcher, change board, stage pipeline, crew canvas, and message stream. The agent detail is not a region: it is a drawer that opens from the crew canvas on demand and is absent from the page until a card is chosen (FR-80, FR-35).

#### Scenario: Empty session
- **WHEN** the dashboard loads with no session data
- **THEN** each region is present with a labelled empty state, and no agent detail region or empty state is present

#### Scenario: Regions numbered without a gap
- **WHEN** the dashboard loads
- **THEN** the regions carry the decorative numbers 01 to 06 in reading order, the message stream being 06, and no region reads as missing
