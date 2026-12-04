## MODIFIED Requirements

### Requirement: Cache verified binaries
The launcher SHALL store a verified binary under `~/.cache/specwave/<version>/` and SHALL reuse it on later runs after re-verifying its checksum, without network access (FR-02, G6). Off Windows the cached binary SHALL be owner-only (`0700`) and MUST NOT be executed when another user owns it or group or others can write it (NFR-12, SEC-05). The cache SHALL stay shared with the plugin launchers.

#### Scenario: Second run offline
- **WHEN** a verified binary is cached and the network is unavailable
- **THEN** `npx @santekno/specwave` starts the binary without any download

#### Scenario: New cache entry is owner-only
- **WHEN** the first run downloads a binary whose SHA-256 matches the pinned value
- **THEN** the cached file has mode `0700` and the cache directories are `0700`
- **AND** no file other than the cached binary is left in the version directory

#### Scenario: Writable cached binary is refused
- **WHEN** the cached binary's mode lets group or others write it (for example `0775` or `0777`) and its content matches the pinned checksum
- **THEN** the launcher deletes it, prints an error naming the path and the mode, and exits non-zero without executing it
- **AND** running the command again downloads a fresh copy with mode `0700`

#### Scenario: Manual download is saved owner-only
- **WHEN** the download fails and the user saves the file at the cache path by hand
- **THEN** the failure message and `npm/README.md` tell the user to make it owner-only (`chmod 700 <path>`, not needed on Windows), because a copy that group or others can write (for example `0664` under `umask 002`) is deleted and not run
- **AND** after `chmod 700` the next run executes it without any download

#### Scenario: Looser mode is tightened after the checksum matches
- **WHEN** the cached binary has mode `0755` (or no execute bit) and matches the pinned checksum
- **THEN** the launcher sets its mode to `0700` and executes it without any download

#### Scenario: Tampered cached binary is still rejected first
- **WHEN** a cached binary with mode `0755` does not match the pinned checksum
- **THEN** the launcher deletes it, prints the expected and actual checksums, and exits non-zero without executing it

#### Scenario: Cache shared with the plugin launcher
- **WHEN** the plugin launcher cached a verified binary at the same path (mode `0700`)
- **THEN** `npx @santekno/specwave` runs it without any download
- **AND** a binary this launcher cached is accepted by the plugin launcher
