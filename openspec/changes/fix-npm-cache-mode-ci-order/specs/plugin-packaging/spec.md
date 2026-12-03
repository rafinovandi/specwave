## MODIFIED Requirements

### Requirement: Verified download
When the launcher downloads a binary it SHALL verify its SHA-256 against the checksum pinned for the plugin version and MUST refuse to execute a binary that does not match (ARCHITECTURE §10, §11, NFR-12). Off Windows the cached binary SHALL be owner-only (`0700`) and MUST NOT be executed when another user owns it or group or others can write it (SEC-05).

#### Scenario: Tampered asset
- **WHEN** the downloaded asset's SHA-256 differs from the pinned value
- **THEN** the launcher deletes it, does not execute it, prints one stderr line naming the mismatch, and exits 0

#### Scenario: Cached binary reused
- **WHEN** a binary of the plugin's version exists in `~/.cache/specwave/<version>/` and matches its pinned checksum
- **THEN** the launcher executes it without network access

#### Scenario: Downloaded binary is owner-only
- **WHEN** the launcher downloads and verifies a binary
- **THEN** the cached file has mode `0700` and no `.specwave.download.*` file is left in the cache directory

#### Scenario: Writable cached binary is not run
- **WHEN** the cached binary's mode lets group or others write it and its content matches the pinned checksum
- **THEN** the launcher deletes it and does not execute it
- **AND** a subcommand other than `hook` downloads a fresh verified copy with mode `0700`, while `hook` makes no network request, prints nothing on stdout (and nothing on stderr without `SPECWAVE_DEBUG=1`), and exits 0

#### Scenario: Looser mode is tightened after the checksum matches
- **WHEN** the cached binary has mode `0755` and matches the pinned checksum
- **THEN** the launcher sets its mode to `0700` and executes it without network access
