## ADDED Requirements

### Requirement: Export template tested as built
CI SHALL run the export template test (`TestExportTemplate`: one executable script, a Content-Security-Policy that allows exactly that script by hash and no other script source, the data marker once) against the built export page, after the web build, and MUST fail when the test saw only the committed placeholder (FR-70, SEC-08, ADR-061). The job that builds the web bundle SHALL do so before it runs the Go tests.

#### Scenario: Built page checked
- **WHEN** CI has built the web bundle and runs the export template test
- **THEN** the test reports that it checked the built page and passes only if the built page has exactly one executable script and its CSP hash matches it

#### Scenario: Only the placeholder was seen
- **WHEN** the export template test runs in strict mode and the export bundle was not built
- **THEN** the test fails with a message telling the reader to run the web build
- **AND** the same test without strict mode still passes on the placeholder, so `go test ./...` keeps working on a checkout without Node

#### Scenario: Built script no longer matches its hash
- **WHEN** the built export page's script is changed without updating the CSP hash
- **THEN** CI fails in the export template check
