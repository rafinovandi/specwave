# Design

## Context

Five checks fail on a slow host while the code under test is correct. Evidence from 2026-12-04:

| Check | Where | Observed | Bound |
|---|---|---|---|
| `TestFsyncTimeBound_NFR06` | CI `go.mod minimum Go`, PR #72, run 47285891786 | fsync start 320.8 ms | tolerant < 300 ms (3 × `FlushInterval`) |
| `TestStreamStalledClientConnectionEnds_NFR05` | CI `lint and test`, PR #73, run 47293783948 | `stalled client never evicted` after 60 s | eviction expected |
| `browser checks` install step | CI, PR #70, run 47267766498 attempt 1 | `Fetched 35.1 MB in 26min 56s (21.7 kB/s)` | job `timeout-minutes: 60` |
| `TestStage3ForwarderLatency` | local `go test ./...`, Go 1.23.12, no `-race` | p99 89 ms | strict < 50 ms |
| `TestFsyncSustained200PerSecond_NFR06` | same local run | worst durable 107 ms | strict ≤ 100 ms |

The same commits passed on the parallel `push` runs (#72, #73), and after reruns.

**Code as it is:**
- `internal/store/flush_timing_test.go`:
  - `strictTiming()` is `!raceEnabled && os.Getenv("CI") == ""`.
  - `TestFsyncSustained200PerSecond_NFR06` already repeats a tolerant-mode latency miss once, through `sustainedAttempt(t, retry)`, and never repeats in strict mode or for the batching count.
  - `TestFsyncTimeBound_NFR06` has no repeat.
- `cmd/specwave/hook_stage3_test.go`:
  - has its own `strictTiming()`;
  - `forwarderP99Budget` is 50 ms and `forwarderP99Tolerant` is 4 × 50 ms;
  - the test fails on one p99 measurement over 1,360 samples.
- `internal/api/live_stage3_test.go:191`:
  - sets `writeTimeout` to 1 s;
  - publishes 16 KiB frames every 200 µs until `hub.Stats().Evicted > 0`, giving up after 60 s;
  - then waits for the handler to end (the `tick` stop func counts it) and for the connection to close.
- `.github/workflows/ci.yml` job `browser checks` runs `pnpm --dir web exec playwright install --with-deps chromium` as one step under the job's `timeout-minutes: 60`.

**Constraints:**
- Fail-open and the hook contract are untouched; no product code changes.
- No new action or dependency (NFR-12, `scripts/releasecheck` checks pins).
- GPL tools in CI only when preinstalled (ADR-040). This design uses none beyond the shell the job already runs.
- Port 4777 is never used.
- `speed-up-browser-checks` (row 51, proposed, not applied) rewrites the same job into shards.

## Goals / Non-Goals

**Goals:**
- A single host stall no longer fails a merge.
- A store, forwarder or stream that is really slow still fails, on both runs.
- A slow `apt` mirror costs at most about 20 minutes and a failure that names the install step, not the whole 60-minute job.
- Each new path is covered by a test that does not depend on the host being slow.

**Non-Goals:**
- Changing any NFR bound, `FlushInterval`, the 10 ms timer margin of ADR-035, or the hub's 256-frame buffer.
- Sharding, the path filter, the Chromium cache and skipping `install-deps` (row 51).
- The other `strictTiming` copies in `internal/api/load_test.go` and `internal/redact/rules_test.go`, which have not flaked.
- Marking timing tests to skip in CI. They stay in `make test` and the non-race `go test -count=1 ./...` run.

## Decisions

**1. Repeat a missed latency run once, in both modes.**
- A shared helper in each package keeps the existing `sustainedAttempt` shape: `attempt(t, mayRepeat bool) (missed bool)`.
  - With `mayRepeat` set, a latency miss is logged with its numbers and returned, without `t.Errorf`.
  - The caller runs one more attempt with `mayRepeat` false on a fresh instance: a new store session through `openRealClock`, or a new fake server and `t.TempDir()` runtime file for the forwarder.
- For the sustained test, the one change is that strict mode may repeat too.
- The batching count bound and the count-flush precondition fail at once, because a repeat could hide a timer that never batches.
- *Rejected:*
  - Widening the bounds again: 3 × and 5 × `FlushInterval` already came from a stall, and the next stall would be larger.
  - `-count=N` or a retry wrapper around the whole package: it hides every failure, not only timing ones.
  - Skipping on CI: it drops the only check that the timer is armed.
  - Repeating more than once: two independent misses in a row are already rare on a healthy store and common on a broken one.

**2. A test seam forces a miss, so the repeat path is tested without a slow host.**
- Each check gets a package-level hook, nil in production code paths because it lives only in `_test.go` files: `var forceTimingMiss func(attempt int) bool`.
- When it returns true for an attempt, that attempt's measurement is treated as a miss.
- Seam tests cover two cases: a forced miss on attempt 1 only passes and logs the repeat, and forced misses on both attempts fail. The second case is checked by running the attempt function against a recording `testing.TB` fake, so the outer test does not fail.
- *Rejected:* sleeping inside the fsync recorder to cause a real miss. It is slow, and on a fast host it still depends on scheduling.

**3. The stalled-stream check ends on eviction or on the write deadline.**
- The loop stops on the first of:
  - `hub.Stats().Evicted > 0`;
  - `ended.Load() > 0`, meaning the handler returned, which on a slow runner is the 1-second write deadline;
  - a 30-second give-up.
- It logs `ended by eviction` or `ended without eviction` (the write deadline, or a handler that returned). On eviction it then waits, as today, up to `writeTimeout + 15s` for the handler to end. In both cases it then reads the connection to its end under a 15-second read deadline.
- NFR-05 asks that a stalled client never holds the server; both endings satisfy it.
- The eviction itself stays covered by `TestSlowClientEvicted_NFR05` (`internal/hub/hub_test.go`, 1,000 events: the stalled client is closed with reason `Evicted` and `Stats().Evicted` is 1). `TestStreamStalledClient_NFR05` (`internal/api/stream_test.go`, 2-second write timeout, 1,000 events) asserts the other client receives all of them and already accepts either ending for the stalled one.
- *Rejected:*
  - A longer `writeTimeout` in the test: it only moves the race.
  - Publishing without the 200 µs pause: the socket would not fill first, so the write deadline path would vanish locally and appear only on slow runners.

**4. Time-box the Chromium install with two step-level attempts.**
- The first new step writes `Acquire::Retries "3";` to `/etc/apt/apt.conf.d/80-specwave-ci` with `sudo tee`, which helps when a download errors.
- The next step, `id: chromium1`, runs the same install command as today with `timeout-minutes: 8` and `continue-on-error: true`.
- A third step runs it again with `if: steps.chromium1.outcome != 'success'` and `timeout-minutes: 12`.
- A healthy install takes about 25 s (typical runs before #70). Eight minutes leaves a wide margin for a merely slow mirror, and a second attempt opens new connections, which often reach a different mirror host behind `azure.archive.ubuntu.com`.
- *Rejected:*
  - The GNU `timeout` command in a shell loop: it works, but step limits are native, visible in the run UI, and need no ADR-040 reasoning.
  - Low-speed `apt` options (`Acquire::http::Timeout`): the #70 mirror was slow, not silent, so it would not trigger.
  - A third-party retry action: a new pinned dependency for two lines of YAML.
  - Raising the job limit: it would make a stall cost even longer.

**5. A releasecheck test pins the three steps.**
- `scripts/releasecheck` gains `TestBrowserChecksInstallBounded`. It reads `ci.yml` as YAML with `go.yaml.in/yaml/v3`, the module's existing dependency, and checks that the `browser checks` job has:
  - the `apt` step before the install;
  - attempt 1 with `timeout-minutes` ≤ 10 and `continue-on-error: true`;
  - attempt 2 with `timeout-minutes` ≤ 15, the `if` on `steps.chromium1.outcome`, and no `continue-on-error`;
  - no other step running `playwright install`.
- When row 51 replaces the job with shards, its apply must extend this test to the shard job. The proposal's out-of-scope line records that.

**6. TRD R10 records the rule; no ADR.**
- R10 stays **Open**, with an added dated decision line for the repeat-once rule.
- ARCHITECTURE §14's CI bullet gains one sentence for the install time box.
- Neither contradicts an accepted ADR.

## Flows

### HLD

Shows the parts this change touches: CI jobs and Go test files only. No runtime part of Specwave (hooks, adapter, store at runtime, hub, broker) changes. New parts are marked (decisions 1 to 5).

```mermaid
flowchart LR
  PR[Pull request] --> CI[ci.yml]
  CI --> LT[lint and test]
  CI --> MG[go.mod minimum Go]
  CI --> BC[browser checks]
  LT --> GT[go test ./...]
  MG --> GT
  GT --> ST["store: TestFsyncTimeBound_NFR06,<br/>TestFsyncSustained200PerSecond_NFR06<br/>(NEW repeat once)"]
  GT --> AP["api: TestStreamStalledClientConnectionEnds_NFR05<br/>(NEW either ending)"]
  GT --> FW["cmd/specwave: TestStage3ForwarderLatency<br/>(NEW repeat once)"]
  GT --> RC["releasecheck: TestBrowserChecksInstallBounded<br/>(NEW)"]
  BC --> APT["apt retries step (NEW)"]
  APT --> I1["install attempt 1, 8 min (NEW)"]
  I1 --> I2["install attempt 2, 12 min, if needed (NEW)"]
  I2 --> E2E[make build, e2e configs]
  RC -. reads .-> CI
```

### LLD

No runtime flow of the product changes. The flows below are the changed test and CI flows.

Repeat-once decision for one wall-clock check (decisions 1 and 2):

```mermaid
stateDiagram-v2
  [*] --> Attempt1
  Attempt1 --> Pass: within bound
  Attempt1 --> FailNow: count bound or precondition missed
  Attempt1 --> Logged: latency bound missed
  Logged --> Attempt2: fresh session or fake server
  Attempt2 --> Pass: within bound
  Attempt2 --> Fail: latency bound missed again
  Attempt2 --> FailNow: count bound missed
  Pass --> [*]
  Fail --> [*]
  FailNow --> [*]
```

Stalled-stream check with either ending (decision 3):

```mermaid
sequenceDiagram
  participant T as test
  participant C as stalled TCP client
  participant H as GET /v1/stream handler
  participant B as hub
  C->>H: GET /v1/stream, Bearer token
  H->>B: subscribe
  loop every 200 us, up to 30 s
    T->>B: Publish 16 KiB tool.post frame
    B->>H: frame
    H->>C: write, deadline 1 s
  end
  alt hub buffer overflows first
    B-->>T: Stats().Evicted = 1
    T->>T: log "ended by eviction", wait for handler end
  else write deadline first
    H-->>T: handler returned, stop func counted
    T->>T: log "ended without eviction"
  end
  T->>C: read to end, deadline 15 s
  C-->>T: EOF (pass) or timeout (fail)
```

Chromium install in `browser checks` (decision 4):

```mermaid
flowchart TD
  A[Install web dependencies] --> R["write /etc/apt/apt.conf.d/80-specwave-ci<br/>Acquire::Retries 3"]
  R --> I1["playwright install --with-deps chromium<br/>id chromium1, timeout 8 min, continue-on-error"]
  I1 -->|success| B[Build static binary]
  I1 -->|failure or timeout| I2["playwright install --with-deps chromium<br/>timeout 12 min"]
  I2 -->|success| B
  I2 -->|failure or timeout| F[job fails, no e2e config runs]
  B --> E[Run every e2e config]
```

### User flow

An engineer opens a PR, CI runs, and a slow host no longer forces a rerun (decisions 1, 3 and 4).

```mermaid
flowchart TD
  E[Engineer pushes a PR] --> C[CI runs all jobs]
  C --> S{Runner stalls once?}
  S -->|no| G[All checks green]
  S -->|timing test| R1[Test logs the miss and repeats once]
  R1 --> G
  S -->|slow apt mirror| R2[Install attempt 2 after 8 min]
  R2 --> G
  S -->|real regression| X[Check fails twice, names both measurements]
  X --> F[Engineer fixes the code]
  G --> M[Squash merge]
```

### System flow

The order inside one CI run for the touched jobs (decisions 1 to 5). There is no hook event, route or SSE flow in the product.

```mermaid
flowchart LR
  T[pull_request event] --> J1[lint and test]
  T --> J2[go.mod minimum Go]
  T --> J3[browser checks]
  J1 --> G1["make test: go test -race ./..."]
  G1 --> G2["go test -count=1 ./... (CI set: tolerant bounds)"]
  J2 --> G3["go test ./... on the go.mod Go version"]
  G2 --> RC[releasecheck reads ci.yml]
  J3 --> P1[apt retries] --> P2[install 1] --> P3[install 2 if needed] --> P4[make build] --> P5[e2e loop] --> P6[upload reports]
```

### Data stores

The files each changed check reads or writes. All of them are temporary test data or CI configuration; no `events.jsonl`, `meta.json`, `server.json`, `config.yaml`, transcript, projection or browser store of a real session is touched (decisions 1 to 5).

```mermaid
flowchart LR
  subgraph TMP[t.TempDir per attempt]
    EJ["store/sessions/timing/events.jsonl<br/>(fsync timing)"]
    SJ[".specwave/run/server.json<br/>(fake server port and pid)"]
  end
  ST[TestFsync*_NFR06] -->|append, fsync| EJ
  FW[TestStage3ForwarderLatency] -->|writes| SJ
  FW -->|runs built binary| BIN[specwave hook]
  BIN -->|reads| SJ
  BIN -->|POST /v1/hooks/claude-code| FS[fake server on a free port]
  AP[TestStreamStalledClientConnectionEnds_NFR05] -->|in-memory hub| HUB[hub buffers]
  RC[TestBrowserChecksInstallBounded] -->|reads| CIY[.github/workflows/ci.yml]
  CIJ[browser checks job] -->|writes| APTC[/etc/apt/apt.conf.d/80-specwave-ci/]
```

## Risks / Trade-offs

- **[A real but intermittent regression passes once in a while]**
  - Mitigation: a regression that slows every run fails both attempts.
  - One that slows one run in ten now passes about 99% of the time instead of 90%: a single run caught it one time in ten, and with one repeat the test fails only when both runs miss, one time in a hundred.
  - The repeat line is a `t.Logf`, so it shows only in the test log of `go test -v` or of a failing test. CI's `go test -race ./...` and `go test -count=1 ./...` run without `-v`, so a passing CI log does not show repeats; a pattern of repeats is visible only by running the checks with `-v`.
- **[Strict mode repeating changes the R10 decision for local runs]**
  - Strict bounds are unchanged; only a single miss is forgiven, which matches what CI already does for the sustained test.
  - R10 records it.
- **[The write-deadline ending hides a hub that never evicts]**
  - `TestSlowClientEvicted_NFR05` (`internal/hub`) still asserts the eviction (`Stats().Evicted` is 1). `TestStreamStalledClient_NFR05` (`internal/api`) does not: it accepts either ending, as it did before this change.
  - The changed test logs which ending it saw.
- **[Two install attempts on a slow mirror still fail the job]**
  - That costs about 20 minutes instead of 60, and the failed step is named, so a rerun is the clear next step.
  - Removing `apt` from the critical path is lever (2) of row 51, out of scope.
- **[Conflict with row 51]**
  - Both edit `browser checks`.
  - The second to merge rebases and moves the three steps into each shard; `TestBrowserChecksInstallBounded` fails until it does, which forces the move.
- **[Mermaid rendering]**
  - Every block is rendered with `@mermaid-js/mermaid-cli` at propose time (tasks 1.3).

## Migration Plan

- One commit, one PR.
- Rollback is a revert: it restores the single install step and the single-run checks, with no state or data to migrate.

## Open Questions

None that need a user decision. The repeat-once rule is an orchestrator-level test policy under TRD R10, and the install time boxes (8 and 12 minutes) are tunable in review.
