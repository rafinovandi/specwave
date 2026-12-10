## MODIFIED Requirements

### Requirement: Version tolerance
The system SHALL keep one OpenSpec version policy table (floor 1.11.0, tested through 2.3) and classify the version from `openspec --version`, read once per session, as below the floor (`version_below_supported`), supported (no notice), above the tested minor (`version_above_tested`), or unreadable (`version_unknown`). No band refuses to start, disables a feature, or changes how CLI JSON is read (FR-26, ADR-047).

#### Scenario: Newest tested version
- **WHEN** the CLI reports version 2.3.0 and its JSON equals the recorded 2.3.0 output
- **THEN** the session state carries version `2.3.0` and no notice, and every change, artifact status, and task count is read

#### Scenario: Patch of the tested minor
- **WHEN** the CLI reports version 2.3.7
- **THEN** the session state carries no notice

#### Scenario: Unknown newer version
- **WHEN** the CLI reports version 2.4.0 and adds unknown JSON fields
- **THEN** reconciliation proceeds using known fields and the session state carries the notice `version_above_tested` and version `2.4.0`

#### Scenario: Newer major
- **WHEN** the CLI reports version 3.0.0
- **THEN** the session state carries the notice `version_above_tested` and reconciliation still runs

#### Scenario: Below the floor
- **WHEN** the CLI reports version 1.10.9
- **THEN** the session state carries the notice `version_below_supported` and reconciliation is still attempted, so a CLI that cannot answer `status --all --json` shows the reason `exit_error` and nothing else is blocked

#### Scenario: Unreadable version
- **WHEN** `openspec --version` prints text with no version number
- **THEN** the session state carries the notice `version_unknown` and no version

#### Scenario: Recorded versions
- **WHEN** the recorded CLI output of 1.11.0, 1.17.0, 2.2.0, and 2.3.0 is reconciled
- **THEN** every change, artifact status, and task count is read from each, and each of the four versions is classified supported

#### Scenario: Doctor and poller agree
- **WHEN** the same version string is classified by the poller and by `specwave doctor`
- **THEN** both use the one policy table and name the same band

### Requirement: Archive detection
The system SHALL mark a change archived when a change it was tracking leaves the CLI's change list and the archive holds `YYYY-MM-DD-<change-id>`. It SHALL read directory names only when the CLI's root is the session directory or an ancestor; for any other root (a registered store) it SHALL NOT read a directory and SHALL use `openspec list --archived --json` names instead (FR-24, ADR-009, ADR-082).

#### Scenario: Change archived
- **WHEN** `add-auth` leaves the CLI's list and `openspec/changes/archive/2026-11-28-add-auth/` exists
- **THEN** change `add-auth` is marked archived and its `archive` stage is `done`

#### Scenario: Folder contents not read
- **WHEN** the archived change's folder cannot be read
- **THEN** the change is still marked archived, because only the directory name is used

#### Scenario: Change archived in a store
- **WHEN** the CLI reports `root.source` `declared` with a root outside the session directory, `add-auth` leaves its list, and `openspec list --archived --json` names `2026-12-10-add-auth`
- **THEN** change `add-auth` is marked archived, and no directory outside the session directory was listed

#### Scenario: Store root and an older CLI
- **WHEN** the root is outside the session directory and `openspec list --archived --json` exits with an error
- **THEN** the change is not reported archived, nothing else is affected, and no reason replaces the pipeline
