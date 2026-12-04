# npm-launcher Specification

## Purpose

Lets users start Specwave with `npx @santekno/specwave serve` on any supported platform, while guaranteeing that only a binary matching the pinned release checksum is ever executed.

## Requirements

### Requirement: Select the platform binary
The launcher SHALL map the current OS and architecture to one of darwin/arm64, darwin/amd64, linux/amd64, linux/arm64, or windows/amd64, and SHALL exit with a clear message naming the platform when it is unsupported (FR-02, FR-03).

#### Scenario: Unsupported platform
- **WHEN** the launcher runs on linux/riscv64
- **THEN** it prints that the platform is not supported, lists the supported ones, and exits non-zero without downloading anything

### Requirement: Verify SHA-256 before executing
The launcher MUST compute the SHA-256 of the binary and compare it with the checksum pinned in the package for that version and platform before executing it (FR-02).

#### Scenario: Tampered binary rejected
- **WHEN** the downloaded or cached binary's SHA-256 does not match the pinned checksum
- **THEN** the launcher deletes the file, prints an error naming the expected and actual checksums, and exits non-zero without executing it

#### Scenario: Valid binary runs
- **WHEN** the checksum matches
- **THEN** the launcher executes the binary

### Requirement: Cache verified binaries
The launcher SHALL store a verified binary under `~/.cache/specwave/<version>/` and SHALL reuse it on later runs after re-verifying its checksum, without network access (FR-02, G6).

#### Scenario: Second run offline
- **WHEN** a verified binary is cached and the network is unavailable
- **THEN** `npx @santekno/specwave` starts the binary without any download

### Requirement: Pass arguments and exit code through
The launcher SHALL pass all command-line arguments, stdio, and signals to the binary unchanged and SHALL exit with the binary's exit code (FR-02). Passing the arguments unchanged includes passing none: the launcher MUST NOT add a default subcommand, so a bare `npx @santekno/specwave` runs the binary with no arguments, and the dashboard is started with `npx @santekno/specwave serve`.

#### Scenario: Demo flag
- **WHEN** the user runs `npx @santekno/specwave --demo`
- **THEN** the binary receives `--demo` and the launcher exits with the binary's exit code

#### Scenario: No arguments
- **WHEN** the user runs `npx @santekno/specwave` with no arguments
- **THEN** the binary receives no arguments, prints its usage, and the launcher exits with the binary's exit code

### Requirement: No runtime dependencies
The npm package SHALL declare no runtime dependencies and SHALL run on Node 18 or later (G6, TRD §9).

#### Scenario: Package manifest
- **WHEN** the package manifest is inspected
- **THEN** `dependencies` is empty and `engines.node` is `>=18`

### Requirement: Download only from the release host
The launcher MUST download only over HTTPS from the project's GitHub Releases URL for the pinned version, and MUST NOT run any install script (FR-02, NFR-10).

#### Scenario: No postinstall
- **WHEN** the package is installed with `npm install @santekno/specwave`
- **THEN** no install, preinstall, or postinstall script runs
