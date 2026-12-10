## MODIFIED Requirements

### Requirement: OpenSpec version never fails the install
An OpenSpec CLI that is missing, below the floor, newer than the tested range, or of unknown version SHALL be reported as a warning, not a failure, from the same policy table the session notice uses (FR-26, ADR-082). A supported version SHALL pass and its line SHALL state the supported range and the version Specwave is tested with.

#### Scenario: Unknown OpenSpec version
- **WHEN** `openspec --version` prints a version doctor does not recognise
- **THEN** doctor prints a warning that the pipeline may be incomplete and does not count it as a failed check

#### Scenario: Supported version
- **WHEN** `openspec --version` prints 2.3.0
- **THEN** doctor passes the check and the line names the supported range 1.11 to 2.3 and the tested version 2.3.0

#### Scenario: Older supported version
- **WHEN** `openspec --version` prints 1.17.0
- **THEN** doctor passes the check and the line names the supported range and the tested version 2.3.0, without a warning

#### Scenario: Newer than tested
- **WHEN** `openspec --version` prints 2.4.0
- **THEN** doctor prints a warning that this version is newer than the range Specwave is tested with, and exits `0` when no other check failed

#### Scenario: Below the floor
- **WHEN** `openspec --version` prints 1.10.0
- **THEN** doctor prints a warning with the fix `npm install -g @fission-ai/openspec@latest`, and exits `0` when no other check failed
