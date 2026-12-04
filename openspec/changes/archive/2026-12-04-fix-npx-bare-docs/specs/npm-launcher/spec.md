## MODIFIED Requirements

### Requirement: Pass arguments and exit code through
The launcher SHALL pass all command-line arguments, stdio, and signals to the binary unchanged and SHALL exit with the binary's exit code (FR-02). Passing the arguments unchanged includes passing none: the launcher MUST NOT add a default subcommand, so a bare `npx @santekno/specwave` runs the binary with no arguments, and the dashboard is started with `npx @santekno/specwave serve`.

#### Scenario: Demo flag
- **WHEN** the user runs `npx @santekno/specwave --demo`
- **THEN** the binary receives `--demo` and the launcher exits with the binary's exit code

#### Scenario: No arguments
- **WHEN** the user runs `npx @santekno/specwave` with no arguments
- **THEN** the binary receives no arguments, prints its usage, and the launcher exits with the binary's exit code
