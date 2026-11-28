# Spec Delta

## Purpose

Defines what every Specwave release must contain and which checks it must pass, so all install channels can trust and verify the same artifacts.

## ADDED Requirements

### Requirement: Five platform archives
Each release SHALL contain binaries for darwin/arm64, darwin/amd64, linux/amd64, linux/arm64, and windows/amd64 (FR-03).

#### Scenario: Release contents
- **WHEN** a version tag is pushed and the release job finishes
- **THEN** the GitHub Release has exactly one archive per supported platform plus `checksums.txt`

### Requirement: Static binaries within size budget
Every release binary SHALL be built with `CGO_ENABLED=0`, SHALL have no dynamic runtime dependencies, and SHALL be smaller than 25 MB (NFR-04, NFR-08).

#### Scenario: Size gate
- **WHEN** any built binary is 25 MB or larger
- **THEN** the release job fails before publishing

#### Scenario: Runs on musl
- **WHEN** the linux/amd64 binary runs on an Alpine (musl) image
- **THEN** `specwave version` succeeds

### Requirement: Signed checksums, SBOM, and provenance
Each release SHALL publish `checksums.txt` with SHA-256 for every archive, a cosign signature of `checksums.txt`, an SBOM, and a provenance attestation (NFR-12).

#### Scenario: Verify a release
- **WHEN** a user runs `cosign verify-blob` on `checksums.txt` with the published signature and then checks an archive's SHA-256
- **THEN** both checks succeed

### Requirement: Reproducible builds
Building the same tag twice SHALL produce byte-identical binaries (NFR-12).

#### Scenario: Rebuild comparison
- **WHEN** CI rebuilds a tagged commit in a clean environment
- **THEN** every binary's SHA-256 equals the published checksum

### Requirement: One version for all channels
The plugin manifest, binary, and npm package SHALL carry the same SemVer version, and the release job MUST fail when they differ (ARCHITECTURE §14, R6).

#### Scenario: Version mismatch
- **WHEN** `plugin.json` says `0.1.0` and the tag is `v0.1.1`
- **THEN** the release job fails and names both versions

### Requirement: Install test on every platform
Before publishing, CI SHALL install from the built artifact on macOS, Linux (glibc and musl), and Windows and run `specwave demo` headless to completion (TRD §11, NFR-08).

#### Scenario: Demo replays on Windows
- **WHEN** the install-test job runs on Windows
- **THEN** `specwave demo` starts headless and its final projection equals the committed expected projection

### Requirement: UI checks gate the release
CI SHALL run the Playwright flow against `specwave demo` and an axe scan, and the release MUST NOT publish when the flow fails or axe reports a serious or critical issue (FR-84, TRD §11).

#### Scenario: Accessibility regression
- **WHEN** axe reports a serious issue on the demo dashboard
- **THEN** CI fails and the release is not published

### Requirement: Checksum-verifying shell installer
The `curl | sh` installer SHALL download the archive and `checksums.txt` for the requested version and MUST refuse to install when the archive's SHA-256 does not match (NFR-12).

#### Scenario: Corrupted download
- **WHEN** the downloaded archive's checksum does not match `checksums.txt`
- **THEN** the installer deletes the archive, prints the mismatch, and exits non-zero without installing
