# release-artifacts Specification

## Purpose

Defines what every Specwave release must contain and which checks it must pass, so all install channels can trust and verify the same artifacts.

## Requirements

### Requirement: Five platforms, raw binary and archive each
Each release SHALL contain, for darwin/arm64, darwin/amd64, linux/amd64, linux/arm64, and windows/amd64, one raw binary named `specwave_<version>_<os>_<arch>` (`.exe` on Windows) and one archive of the same binary (`.tar.gz`, `.zip` on Windows), plus `checksums.txt` (FR-03, ADR-029).

#### Scenario: Release contents
- **WHEN** a version tag is pushed and the release job finishes
- **THEN** the GitHub Release has exactly one raw binary and exactly one archive per supported platform, plus `checksums.txt` with a SHA-256 line for each of them

#### Scenario: Launcher asset names
- **WHEN** the plugin launcher for version `0.1.0` on linux/arm64 requests `…/releases/download/v0.1.0/specwave_0.1.0_linux_arm64`
- **THEN** that asset exists in the release and its SHA-256 equals the line for it in `checksums.txt`

### Requirement: Static binaries within size budget
Every release binary SHALL be built with `CGO_ENABLED=0`, SHALL have no dynamic runtime dependencies, and SHALL be smaller than 25 MB (NFR-04, NFR-08).

#### Scenario: Size gate
- **WHEN** any built binary is 25 MB or larger
- **THEN** the build fails with a message naming the binary and its size, before anything is published

#### Scenario: Runs on musl
- **WHEN** the linux/amd64 binary runs on an Alpine (musl) image
- **THEN** `specwave version` exits 0 and prints `specwave <version>`

### Requirement: Signed checksums, SBOM, and provenance
Each release SHALL publish `checksums.txt` with SHA-256 for every binary and archive, a cosign keyless signature bundle `checksums.txt.sigstore.json` issued to the release workflow, an SBOM for each archive, and a build provenance attestation for every file listed in `checksums.txt` (NFR-12).

#### Scenario: Verify a release
- **WHEN** a user runs `cosign verify-blob` on `checksums.txt` with the published bundle, the release workflow identity, and the GitHub OIDC issuer, then checks an archive's SHA-256 and runs `gh attestation verify` on it
- **THEN** all three checks succeed

#### Scenario: Signature fails
- **WHEN** the signature bundle does not verify in the release job
- **THEN** the job fails and the draft release is not published

### Requirement: Reproducible builds pinned before the tag
Release binaries SHALL depend only on the source content, the version, and the pinned toolchain (no commit, no build date, no VCS stamp), so that building the same content twice produces byte-identical binaries. The release job MUST fail before publishing when any rebuilt raw binary's SHA-256 differs from the value pinned in the tagged commit's `bin/checksums.txt` (NFR-12, ADR-039).

#### Scenario: Rebuild comparison
- **WHEN** the release job rebuilds the tagged commit
- **THEN** every raw binary's SHA-256 equals its line in `bin/checksums.txt` and in the published `checksums.txt`

#### Scenario: Not pinned
- **WHEN** a tag is pushed whose `bin/checksums.txt` has no line for `specwave_<version>_darwin_arm64`, or a different value
- **THEN** the release job fails, names the asset, the built SHA-256 and the pinned one, and publishes nothing

#### Scenario: Pin pull request
- **WHEN** a pull request adds, removes, or edits a pin line of `bin/checksums.txt` (a change to its header comment does not count)
- **THEN** CI rebuilds the snapshot and fails unless every pinned line equals the rebuilt binary

#### Scenario: Unpinned file on an ordinary pull request
- **WHEN** a pull request or branch push leaves the pin lines of `bin/checksums.txt` alone, even when the file has none yet
- **THEN** CI reports that the build is not pinned yet or that the pins describe the released build, and the pin check passes

### Requirement: One version for all channels
The plugin manifest, binary, and npm package SHALL carry the same SemVer version, and the release job MUST fail when they differ (ARCHITECTURE §14, R6).

#### Scenario: Version mismatch
- **WHEN** `plugin.json` says `0.1.0` and the tag is `v0.1.1`
- **THEN** the release job fails and names both versions

#### Scenario: Binary version
- **WHEN** the release job runs the built linux/amd64 binary with `version`
- **THEN** it prints `specwave <version>` for the tag's version, or the job fails

### Requirement: Release runs on tags only
The release workflow SHALL run only on a pushed `v<major>.<minor>.<patch>` tag (optionally with a prerelease suffix) and SHALL publish as its last step, after the gates, verification, and attestation succeed. Pushes to branches, including `main`, run only CI (NFR-12).

#### Scenario: Push to main
- **WHEN** a commit is pushed to `main`
- **THEN** only the CI workflow runs; no release, signature, or attestation is created

#### Scenario: Gate fails on a tag
- **WHEN** any CI gate fails in the release run
- **THEN** no release is published (a draft may remain for inspection)

### Requirement: Pinned CI dependencies
Every GitHub Action used by the workflows SHALL be referenced by a full 40-character commit SHA with a version comment, every container image by digest, and Dependabot SHALL propose updates for `github-actions` and `gomod` (NFR-12).

#### Scenario: Unpinned action
- **WHEN** a workflow step uses `actions/checkout@v7`
- **THEN** `make test` fails and names the file and line

### Requirement: Install test on every platform
Before publishing, CI SHALL install from the built artifact on macOS, Linux (glibc and musl), and Windows, verify the checksums, run `specwave version`, and start and stop `specwave serve` (TRD §11, NFR-08). The headless `specwave demo` replay and the comparison of its final projection with the committed expected projection are added by `add-demo-session` (user decision 2026-11-30). A non-prerelease tag MUST NOT publish while the demo replay check is missing or failing.

#### Scenario: Demo not yet bundled
- **WHEN** the install test runs for tag `v0.1.0` and no demo session is bundled
- **THEN** the job fails with a message naming the TRD §11 release gate

#### Scenario: Demo not yet bundled on a pull request
- **WHEN** the install test runs on a pull request and `specwave demo` does not exist yet
- **THEN** the demo step reports that it was skipped because `add-demo-session` is not merged, and the job's other checks decide its result

### Requirement: UI checks gate the release
CI SHALL run the Playwright flows against the built binary and an axe scan, and the release MUST NOT publish when a flow fails or axe reports a serious or critical issue (FR-84, TRD §11).

#### Scenario: Accessibility regression
- **WHEN** axe reports a serious issue on the dashboard
- **THEN** CI fails and the release is not published

### Requirement: Homebrew is optional
A release SHALL NOT need a Homebrew tap repository or token, and MUST NOT push to another repository unless a tap token is configured; the Homebrew formula is optional and follows v0.1 (user decision 2026-11-30, NFR-12).

#### Scenario: No tap token
- **WHEN** the release job runs with no `HOMEBREW_TAP_TOKEN` secret
- **THEN** no Homebrew formula or cask is pushed and the release completes

### Requirement: Checksum-verifying shell installer
The `curl | sh` installer SHALL download the archive and `checksums.txt` for the requested version and MUST refuse to install when the archive's SHA-256 does not match, and when cosign is installed it MUST refuse when the `checksums.txt` signature does not verify (NFR-12).

#### Scenario: Corrupted download
- **WHEN** the downloaded archive's checksum does not match `checksums.txt`
- **THEN** the installer deletes the archive, prints the mismatch, and exits non-zero without installing

#### Scenario: Good download
- **WHEN** the archive matches `checksums.txt`
- **THEN** the installer places `specwave` in the target directory, runs `specwave version`, and exits 0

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

### Requirement: Wall-clock checks repeat a missed run once
The fsync-bound checks (NFR-06, TRD R10) and the forwarder round-trip check (NFR-01 design measure) SHALL log a run that misses its latency bound and repeat it once on a fresh instance, in every mode, and SHALL fail only when the repeat also misses. The bounds MUST NOT change, and a missed fsync batching count MUST fail at once without a repeat.

#### Scenario: One host stall
- **WHEN** `go test -v ./internal/store/` runs and the first run of the time-bound check sees its fsync start 320 ms after the append, and the repeated run sees it start 12 ms after
- **THEN** the test log has a line naming the first run's 320 ms and the repeat, and `go test` exits 0

#### Scenario: A store that really delays fsync
- **WHEN** both runs of the time-bound check miss the bound
- **THEN** `go test` exits 1 and the failure names both measurements and the bound

#### Scenario: Forwarder slow twice
- **WHEN** the forwarder round-trip check measures p99 above its budget in the first run and in the repeated run
- **THEN** `go test ./cmd/specwave/` exits 1 and the failure names both p99 values and the budget

#### Scenario: Batching bound missed
- **WHEN** the sustained check makes more fsyncs than its batching bound allows
- **THEN** `go test` exits 1 without a repeated run

### Requirement: Stalled stream check accepts either server-side ending
The stalled stream client check (NFR-05, NFR-02) SHALL pass when the server ends the stalled `GET /v1/stream` connection by a hub eviction or by the write deadline, whichever comes first, and SHALL log which. It MUST fail when neither happens within 30 seconds or the connection stays open after the handler ends.

#### Scenario: Write deadline first on a slow runner
- **WHEN** the client stops reading, and the stream's 1-second write deadline ends the handler before the hub buffer has overflowed
- **THEN** the check logs that the write deadline ended the stream, reading the connection reaches its end, and `go test ./internal/api/` exits 0

#### Scenario: Eviction first
- **WHEN** the hub buffer overflows before the write deadline
- **THEN** the check logs the eviction, waits for the handler to end, and exits 0 once the connection reaches its end

#### Scenario: Connection left open
- **WHEN** the handler ends but the connection still holds open past the 15-second read deadline
- **THEN** `go test` exits 1 with a message that the connection is still open

### Requirement: Browser dependency install is time-boxed
The `browser checks` job SHALL let `apt` retry downloads, run `playwright install --with-deps chromium` as an 8-minute first attempt that cannot fail the job alone, and run a 12-minute second attempt only when the first did not succeed (FR-84, TRD §11). The job MUST fail, with no e2e config run, when the second attempt fails, and MUST add no new action (NFR-12).

#### Scenario: Slow mirror on the first attempt
- **WHEN** the first install attempt is still downloading after 8 minutes and the second attempt finishes in 1 minute
- **THEN** the job goes on to build and run every e2e config, and the run shows the first attempt as timed out

#### Scenario: Slow mirror on both attempts
- **WHEN** both install attempts time out
- **THEN** the job fails at the second install step about 20 minutes in, no e2e config runs, and `browser checks` is reported failed

#### Scenario: Workflow edited to drop the time box
- **WHEN** a change removes `timeout-minutes` from either install attempt, or sets `continue-on-error` on the second
- **THEN** `make test` fails in `scripts/releasecheck` and names the step
