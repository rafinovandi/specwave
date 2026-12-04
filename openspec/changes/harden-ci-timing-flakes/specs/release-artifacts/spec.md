## ADDED Requirements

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
