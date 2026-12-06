# Tasks

## 1. Risk and gates

- Risk level: **moderate**. The change edits `.github/workflows/ci.yml`, which `release.yml` calls as its gate, and relaxes how four checks decide failure. A mistake would weaken a gate, which is why every repeat path gets a seam test that does not rely on a slow host (group 2) and the workflow steps get a releasecheck test (group 4). It touches no hook endpoint, auth, approval, steering, pause, redaction, export, launcher or signing step and no production code, so it is not SEC-marked.
- Roles:
  - Stage 1: `specwave-qa-engineer` owns `internal/store/flush_timing_test.go`, `internal/api/live_stage3_test.go`, `cmd/specwave/hook_stage3_test.go` and any new `_test.go` helper beside them.
  - Stage 1 helper: `specwave-release-engineer` owns `.github/workflows/ci.yml` and `scripts/releasecheck/`. The two roles work on disjoint files and may run in parallel.
  - Stage 3: `specwave-qa-engineer` (mutation checks of group 5).
  - Documentation: `specwave-docs-keeper`, alone, after stage 3.
  - Stage 5: `specwave-qa-engineer`.
- Skipped:
  - Stage 2 contract check: no hook payload or OpenSpec output is read or returned.
  - Golden parity, projector and reducer tasks: no projection change.
  - The NFR-01 hook load test and fail-open checks: the hook route, pipeline and hub code are unchanged, only tests.
  - Stage 4 browser check ("not in e2e: no view changes"). The install steps are proved by the PR's own `browser checks` run (task 5.4).
  - `specwave-security-reviewer`: not SEC-marked, no product code.
- Skills:
  - `specwave-invariants` for every role: licences, pinned actions, ADR-040 and port 4777 apply; the fail-open rules apply only as "unchanged".
  - `specwave-event-model` for the store test (batching semantics), `golang-testing` for the Go test edits.
  - Not applied (no code in their scope): `specwave-hook-contract`, `specwave-openspec-contract`, `specwave-design-system`.
  - If a skill is missing from the session, the brief and the handoff say so.
- Preflight result (propose, 2026-12-04):
  - Worktree `.claude/worktrees/harden-ci-timing-flakes` on `change/harden-ci-timing-flakes`, created from `origin/main` `a3b759a` (#72), clean apart from this change's folder and ROADMAP row 52.
  - Depends-on rows 08, 12, 33 and 37 are archived per `openspec/ROADMAP.md`.
  - `@mermaid-js/mermaid-cli` renders 7 of 7 design blocks.
  - `actionlint` and `shellcheck` are not installed on this machine: they run in CI and are recorded as not run locally.
  - Go 1.23.12 is available through `GOTOOLCHAIN=go1.23.12` for the minimum-Go check.
  - No server is started by this change.

- [x] 1.1 Run preflight at apply start and record the result under the line above:
  - `git status --short --branch`
  - `openspec validate harden-ci-timing-flakes --strict`
  - `GOTOOLCHAIN=go1.27.4 go version`
  - `lsof -nP -i :4777`

  Verified by the recorded output.
  - Apply preflight (2026-12-04, stage 1): `## change/harden-ci-timing-flakes...origin/main [ahead 1]`, clean; `Change 'harden-ci-timing-flakes' is valid`; `go version go1.27.4 darwin/arm64`; `lsof -nP -i :4777` printed nothing (exit 1, port free). `actionlint` and `shellcheck`: not run locally, run in CI.
- [x] 1.2 Render every Mermaid block of `design.md` with `mmdc` from the cached `@mermaid-js/mermaid-cli`. Verified at propose time: 7 of 7 blocks render (HLD, three LLD, user flow, system flow, data stores). Apply renders them again if the design changes.

## 2. Repeat-once timing checks (`specwave-qa-engineer`)

- [x] 2.1 `internal/store/flush_timing_test.go`:
  - Split `TestFsyncTimeBound_NFR06` into `timeBoundAttempt(tb testing.TB, mayRepeat bool) (missed bool)` on a fresh `openRealClock` store, plus a caller that repeats once when the first attempt reports a latency miss.
  - Keep `strictTiming()` choosing the bound (strict: durable ≤ `DefaultFlushInterval`; tolerant: start < `tolerantStart`, durable ≤ `tolerantDurable`).
  - Log `NFR-06 (<mode>): first run missed (<numbers>); repeating once on a fresh session` on a repeat.

  Verified by `go test -run TestFsyncTimeBound_NFR06 -count=20 ./internal/store/` passing and by task 2.4.
  - Done as `timeBoundAttempt(tb testing.TB, n int) (miss string)` and a shared `repeatOnce(tb, label, fresh, run)` in the new `internal/store/timing_repeat_test.go`. Two deviations from the sketch, same behaviour: the run number replaces `mayRepeat` (run 1 is the one that may repeat; the seam needs the number), and the attempt returns the miss text instead of a bool, so the final failure names both runs' measurements and the bound (scenario "A store that really delays fsync"). Each attempt opens a fresh store through `openRealClock` (now `testing.TB`, session opened inline; `helpers_test.go` untouched).
  - `go test -run TestFsyncTimeBound_NFR06 -count=20 ./internal/store/`: `ok ... 9.631s` (strict), and with `CI=true`: `ok ... 9.367s` (tolerant); no repeat line in either run.
- [x] 2.2 Same file: let `TestFsyncSustained200PerSecond_NFR06` repeat in strict mode too, by passing `true` instead of `!strictTiming()` for the first attempt and updating its doc comment. The batching count bound stays a failure at once. Verified by task 2.4 and by `grep -n 'never retries' internal/store/flush_timing_test.go` printing nothing.
  - `sustainedAttempt(tb, n) (miss string)` runs under `repeatOnce` in both modes. The batching count (strict `span/100ms + 3`, tolerant `span/50ms + 3`, unchanged) calls `tb.Errorf` at once; `repeatOnce` does not repeat a run that failed tb. `grep -n 'never retries' internal/store/flush_timing_test.go`: no output (exit 1).
- [x] 2.3 `cmd/specwave/hook_stage3_test.go`:
  - Move the measurement of `TestStage3ForwarderLatency` into `forwarderAttempt(tb testing.TB, mayRepeat bool) (missed bool)`, each attempt with its own `startFakeHookServer` and `t.TempDir()` runtime file.
  - Repeat once on a p99 miss, logging both p99 values.
  - A failed exit code, stdout or stderr check still fails at once.

  Verified by `go test -run TestStage3ForwarderLatency ./cmd/specwave/` and task 2.4.
  - Done as `forwarderAttempt(tb testing.TB, n int, fixtures map[string][]byte, rounds int) (miss string)` (40 rounds in the check). Each run starts its own fake server and `tb.TempDir()` runtime file through the benchmark helpers, generalised to `testing.TB` (`startFakeHookServerTB`, `writeRuntimeFileTB`, `runHookBinTB`, now with the same 20 s context as `runHookBin`). Exit code, stdout, stderr and request count stay `tb.Fatalf`.
  - `go test -run TestStage3ForwarderLatency ./cmd/specwave/` (strict): `forwarder round trip, run 1, n=1360 over 34 fixtures: ... p99 13.93475ms ... (strict=true, budget 50ms)`, `--- PASS (11.01s)`. With `-race`: `--- PASS (13.11s)`; with `CI=true`: `ok`.
- [x] 2.4 Add a test-only seam `var forceTimingMiss func(attempt int) bool` in each of the two packages (in a `_test.go` file).
  - Add `TestTimingRepeatOnce` in `internal/store` and `cmd/specwave` with these cases:
    - (a) forced miss on attempt 1 only: passes and logs the repeat;
    - (b) forced misses on both attempts: the attempt pair reports failure against a recording `testing.TB` fake whose `Errorf` is captured;
    - (c) for the sustained check, a forced batching-count miss fails without a second attempt.
  - Verified by `go test -race -run TestTimingRepeatOnce ./internal/store/ ./cmd/specwave/`.
  - Seams in `internal/store/timing_repeat_test.go` (`forceTimingMiss`, plus `forceBatchMiss` for case (c)) and `cmd/specwave/timing_repeat_test.go` (`forceTimingMiss`), each with `repeatOnce` and the recording `testing.TB` fake (`Error`/`Errorf`/`Fail`/`Failed` captured; `Fatal`, `TempDir`, `Cleanup` reach the real test). `TestTimingRepeatOnce` has a scripted `decision` table (deterministic on any host: within bound, (a), (b), (c)) and wiring cases on the real attempts: forced miss on run 1 only (two runs, the repeat line names the first run's numbers; a failure is accepted only as a real miss of the unforced repeat), forced misses on both runs (one failure naming both measurements and the bound), and in the store the sustained check with a forced batching miss (one run, no repeat, batching failure) and forced misses on both runs.
  - `go test -race -count=1 -run TestTimingRepeatOnce ./internal/store/ ./cmd/specwave/`: `ok .../internal/store 6.496s`, `ok .../cmd/specwave 6.063s`.
  - End to end in a scratch copy with the seam forced in an `init` (not committed): both runs forced → `--- FAIL: TestFsyncTimeBound_NFR06` with `NFR-06 (strict): missed on both runs: first run a lone event: fsync started 85.558ms, durable 93.052041ms after Append; ...; repeat ...`, the same for `TestFsyncSustained200PerSecond_NFR06` and `TestStage3ForwarderLatency` (`NFR-01 (design measure, strict=true): missed on both runs: first run forwarder p99 = 13.325042ms, want < 50ms; ...; repeat forwarder p99 = 12.8975ms, ...`), `go test` exit 1 for both packages; run 1 only forced → `NFR-06 (strict): first run missed (...); repeating once on a fresh session`, `--- PASS`, exit 0.

## 3. Stalled-stream check (`specwave-qa-engineer`)

- [x] 3.1 `internal/api/live_stage3_test.go` `TestStreamStalledClientConnectionEnds_NFR05`:
  - Stop the publish loop on `hub.Stats().Evicted > 0` or `ended.Load() > 0`, with the give-up at 30 s.
  - Log `ended by eviction` or `ended by write deadline` (renamed `ended without eviction (write deadline or handler return)` in stage 5 round 1, N2; the earlier evidence lines quote the old label).
  - On eviction keep the existing `writeTimeout + 15s` wait for the handler.
  - In both cases keep the 15-second read-to-end check.
  - Update the doc comment to say both endings satisfy NFR-05 and that `TestStreamStalledClient_NFR05` keeps the eviction assertion.

  Verified by `go test -race -run 'TestStreamStalledClient' -count=10 ./internal/api/`, with both log lines seen across the runs or the one seen recorded.
  - `go test -race -run 'TestStreamStalledClient' -count=10 -v ./internal/api/`: `ok ... 25.353s`, 10 of 10 `TestStreamStalledClientConnectionEnds_NFR05` passes (1.04 to 1.08 s), each logging `ended by eviction, 218 to 248 ms after the first frame`; `ended by write deadline` was not seen on this host and is shown by task 3.2. `TestStreamStalledClient_NFR05` (eviction assertion) passed 10 of 10, unchanged.
  - Stage 3 correction (2026-12-04): `TestStreamStalledClient_NFR05` holds no eviction assertion; it accepts either ending for the stalled client. The deterministic eviction check is `internal/hub` `TestSlowClientEvicted_NFR05`. The doc comment now names it (see group 7).
- [x] 3.2 Confirm the hypothesis behind 3.1: with `writeTimeout` temporarily set to 50 ms in a scratch copy (not committed), the old loop reproduces `stalled client never evicted` and the new loop passes, logging `ended by write deadline`. Verified by both outputs recorded in this line.
  - Scratch copies (`git archive HEAD`) under the session scratchpad `wf9-harden-ci-timing-flakes/{old,new}`, `const writeTimeout = 50 * time.Millisecond`. Old loop: `live_stage3_test.go:211: stalled client never evicted`, `--- FAIL: TestStreamStalledClientConnectionEnds_NFR05 (60.03s)` (the CI line of #73). New loop, `-count=3`: `ended by write deadline, 59.365167ms after the first frame (no eviction)`, `--- PASS (0.09s)` three times, `ok`.

## 4. Time-boxed Chromium install (`specwave-release-engineer`)

- [x] 4.1 `.github/workflows/ci.yml` job `browser checks`: replace the step `Install Chromium for Playwright` with three steps.
  - `Let apt retry downloads`: `echo 'Acquire::Retries "3";' | sudo tee /etc/apt/apt.conf.d/80-specwave-ci`.
  - `Install Chromium for Playwright (attempt 1)`: `id: chromium1`, `timeout-minutes: 8`, `continue-on-error: true`, the current command.
  - `Install Chromium for Playwright (attempt 2)`: `if: steps.chromium1.outcome != 'success'`, `timeout-minutes: 12`, the same command.

  The job's `timeout-minutes: 60` and every other step stay. Verified by `git diff .github/workflows/ci.yml` showing only these steps, and actionlint in CI.
  - Evidence (apply, 2026-12-04): `git diff .github/workflows/ci.yml` is one hunk in job `e2e` (`browser checks`), +16 −1: the old step `Install Chromium for Playwright` replaced by the three steps above plus a four-line comment; job `timeout-minutes: 60` and every other step unchanged; no new action or `uses:`. actionlint not run locally (not installed), runs in CI.
- [x] 4.2 `scripts/releasecheck`: add `TestBrowserChecksInstallBounded`. Parse `ci.yml` with `go.yaml.in/yaml/v3` and check:
  - the `apt` step comes before attempt 1;
  - attempt 1 has `timeout-minutes` ≤ 10 and `continue-on-error: true`;
  - attempt 2 has `timeout-minutes` ≤ 15, an `if` on `steps.chromium1.outcome`, and no `continue-on-error`;
  - no other step in the job runs `playwright install`.

  Verified by `go test -run TestBrowserChecksInstallBounded ./scripts/releasecheck/`.
  - Evidence (apply, 2026-12-04): new file `scripts/releasecheck/browser_install_test.go`. `TestBrowserChecksInstallBounded` checks every `ci.yml` job that runs `playwright install` (so shards of row 51 are covered too) and requires a job named `browser checks` among them; `TestBrowserInstallDetector` runs the rule function over 14 workflow fixtures (good, `${{ }}`-wrapped `if`, and 12 broken shapes, each expecting its message). `GOTOOLCHAIN=go1.27.4 go test -count=1 ./scripts/releasecheck/`: ok (6.8 s). `go vet ./scripts/releasecheck/` clean on go1.27.4 and go1.23.12; `gofmt -l` empty; `GOTOOLCHAIN=go1.23.12 go test -run TestBrowser`: ok.
  - Mutations on the real `ci.yml`, each restored (`cmp` against a scratch copy): drop the `if` from attempt 2 → FAIL `ci.yml job e2e (browser checks): step "Install Chromium for Playwright (attempt 2)": if = "", want "steps.chromium1.outcome != 'success'"`; add `continue-on-error: true` to attempt 2 → FAIL `... (attempt 2)": continue-on-error is set, want none (the last attempt fails the job)`; drop `timeout-minutes: 8` from attempt 1 → FAIL `... (attempt 1)": timeout-minutes = <nil>, want 1 to 10`. Restored file passes.

## 5. Tests and verification (`specwave-qa-engineer`)

- [x] 5.1 TEST SCOPE (moderate): `go test -race ./internal/store/... ./internal/api/... ./cmd/specwave/... ./scripts/releasecheck/...` and the same packages with `go test -count=1` without `-race`, once with `CI=true` and once without. Record counts. The NFR-01 load test is not in scope (task 1 group).
  - Stage 3 (2026-12-04), head `19023c8`, `GOTOOLCHAIN=go1.27.4`, `-json` output counted with `jq`. Other worktrees ran tests at the same time (load average 6 to 12 on 12 cores).
    - `env -u CI go test -race -count=1` on the four packages: exit 0 in 105 s, `ok` for all four (store 59.8 s, api 58.8 s, cmd/specwave 103.1 s, releasecheck 14.0 s). Top-level tests: 503 pass, 3 skip, 0 fail (store 64 + 2 skip, api 217, cmd/specwave 197 + 1 skip, releasecheck 25). With subtests: 1,386 pass, 3 skip, 0 fail. Under `-race`, `strictTiming()` is false whatever `CI` is, so one race run covers both values.
    - `CI=true go test -count=1` (tolerant): exit 0 in 97 s. Top-level: 504 pass, 2 skip, 0 fail (store 65 + 1 skip, api 217, cmd/specwave 197 + 1 skip, releasecheck 25). With subtests: 1,389 pass, 2 skip, 0 fail.
    - `env -u CI go test -count=1` (strict): exit 0 in 91 s, with the same counts. It also repeated once for real: `NFR-06 (strict): first run missed (event 33 durable 102.046792ms after Append, an fsync started 86.242292ms after its event; want durable <= 100ms); repeating once on a fresh session`, then run 2 had worst durable 99.323208ms and passed.
    - All skips were there before this change: `TestCrashHelperProcess` (helper process), `TestHookRefusesOtherUsersZombie` (needs another user's zombie), and `TestRecover100kRSS_NFR02` under `-race`.
    - In every run the stalled stream ended by eviction (`ended by eviction`, 85 to 278 ms after the first frame), and its handler ended 0.76 to 0.93 s later. Forwarder p99: 38.1 ms (race, budget 200 ms), 14.4 ms (CI), 17.6 ms (strict, budget 50 ms).
    - After the stage 3 test addition (group 7; only `internal/api` changed), `./internal/api/...` ran again: `-race`, `CI=true` and strict each exit 0 (53.7 s, 51.0 s, 55.6 s). Each had 218 top-level tests pass (217 plus `TestStreamStalledClientWriteDeadlineEnds_NFR05`), 561 with subtests, 0 fail. Each run logged `ended by eviction` for the 1 s check and `ended by write deadline, 60 to 78 ms after the first frame (no eviction)` for the new one.
- [x] 5.2 Minimum Go: `GOTOOLCHAIN=go1.23.12 go vet` and `go test -count=1` on the four packages. Verified by both passing.
  - Stage 3 (2026-12-04), `go version go1.23.12 darwin/arm64`. Load average was about 10 to 12, because other worktrees ran tests at the same time. Each timing failure was rerun alone once and passed.
  - `GOTOOLCHAIN=go1.23.12 go vet` on the four packages: exit 0. It is also exit 0 on go1.27.4, and `gofmt -l` on the four directories prints nothing.
  - `env -u CI GOTOOLCHAIN=go1.23.12 go test -count=1 -json` (strict), head `19023c8`: exit 1 in 113 s. Top-level: 502 pass, 2 fail, 2 skip (with subtests: 1,387 pass, 2 fail, 2 skip). The two failures:
    - `TestFsyncCountBound_NFR06` failed with `precondition: 256 appends took 12.083875ms, scenario needs < 10ms`. This change leaves that test and its precondition alone (out of scope). Alone: `256 appends in 2.619416ms`, `--- PASS`, `ok`.
    - `TestStage3ForwarderLatency` failed with `missed on both runs: first run forwarder p99 = 121.341625ms, want < 50ms; repeat forwarder p99 = 57.663375ms, want < 50ms`. The max values were 652 ms and 585 ms, which are host stalls while `internal/api` ran beside it. Alone: run 1 missed (`p99 = 51.595167ms`) and was repeated, run 2 had p99 40.710583ms, `--- PASS (37.54s)`, `ok`. The repeat absorbs one miss; sustained load on both runs still fails the strict local bound, as designed (TRD R10). CI runs the tolerant 200 ms budget.
    - The same run also repeated the sustained check for real: `first run missed (event 167 durable 104.279041ms ...)`, then run 2 at 99.346875ms passed.
  - `CI=true GOTOOLCHAIN=go1.23.12 go test -count=1 -json` (tolerant, as the `go.mod minimum Go` job runs it), after the stage 3 doc-comment fix: exit 1 in 108 s. Top-level: 503 pass, 1 fail, 2 skip (with subtests: 1,387 pass, 2 fail, 2 skip).
    - The one failure is `TestReplayStaysWithinNFR02/payload_1024B`, a test this change does not touch: `client 9: 17473 messages, unexpected EOF; want 100000`. Alone, at load 12: `--- PASS (12.16s)`, `ok`.
    - Every test this change touches passed: `TestFsyncTimeBound_NFR06`, `TestFsyncSustained200PerSecond_NFR06`, both `TestTimingRepeatOnce`, `TestStage3ForwarderLatency` (p99 62.2 ms, budget 200 ms), `TestStreamStalledClientConnectionEnds_NFR05` (`ended by eviction`), `TestBrowserChecksInstallBounded`, `TestBrowserInstallDetector`.
  - After the stage 3 test addition: `GOTOOLCHAIN=go1.23.12 go vet ./internal/api/...` exit 0, and `CI=true GOTOOLCHAIN=go1.23.12 go test -count=1 ./internal/api/...` exit 0 in 53.8 s. 218 top-level tests passed, and the new test logged `ended by write deadline, 62.528792ms after the first frame (no eviction)`.
- [x] 5.3 Mutation checks, each reverted after:
  - (a) make the store's batch timer fire at 3 × `FlushInterval`: the time-bound check fails on both attempts in tolerant mode;
  - (b) drop the `if` from install attempt 2: `TestBrowserChecksInstallBounded` fails naming the step;
  - (c) set `continue-on-error: true` on attempt 2: it fails;
  - (d) in the stalled-stream check, make the handler never end (a `writeTimeout` of 1 hour): it fails within the give-up.

  Verified by the four failures recorded.
  - Stage 3 (2026-12-04). Each mutation ran in a scratch copy (`git archive 19023c8`, session scratchpad `wf9-harden-ci-timing-flakes/mut`), so the worktree and every production file stayed untouched. After each one the file was restored (`cmp` equal to the worktree's copy) and the check passed again. Outputs: `wf9-harden-ci-timing-flakes/qa/mut-*.txt`.
    - (a) `flushDelay()` in `internal/store/session.go` returns `3 * FlushInterval`.
      - `CI=true`: `--- FAIL: TestFsyncTimeBound_NFR06 (3.11s)`, `NFR-06 (tolerant): missed on both runs: first run a lone event: fsync started 301.16175ms, durable 308.812875ms after Append; want fsync started before 300ms; repeat a lone event: fsync started 301.147541ms, durable 308.204708ms after Append; want fsync started before 300ms`, exit 1.
      - Strict: `NFR-06 (strict): missed on both runs: ... want durable <= 100ms`, exit 1.
      - Restored: `ok` in both modes.
    - (b) `if` removed from attempt 2: exit 1, `ci.yml job e2e (browser checks): step "Install Chromium for Playwright (attempt 2)": if = "", want "steps.chromium1.outcome != 'success'"`.
    - (c) `continue-on-error: true` added to attempt 2: exit 1, `... step "Install Chromium for Playwright (attempt 2)": continue-on-error is set, want none (the last attempt fails the job)`. With `ci.yml` restored: `ok`.
    - (d) The handler's write deadline set to 1 hour (`l.writeTimeout = time.Hour` in the test's `liveAPI` hook), with the test's own `writeTimeout` constant left at 1 s.
      - Exit 1 after 16.18 s, inside the 30 s give-up: `ended by eviction, 145.231291ms after the first frame`, then `handler of the stalled client still running 16.001290167s after eviction (write timeout 1s)`.
      - Only the handler's deadline is mutated. Raising the constant would also stretch the test's post-eviction wait to 1 h 15 s, because that wait is `writeTimeout + 15s` (unchanged by this change).
      - Restored: `ended by eviction`, `--- PASS (1.04s)`.
  - Extra mutations for the scenario table, same method:
    - (d′) Give-up: hub buffer `1 << 18` frames, 16-byte frames and a 1-hour handler deadline, so neither ending can happen. Exit 1: `stalled stream neither evicted nor ended by its write deadline within 30.000024125s`.
    - (e) Connection left open: `env.hub.Close()` before the publish loop, so the handler returns normally while the socket is not full, and HTTP keep-alive holds the connection. Exit 1 after the 15 s read deadline: `connection still open after the handler ended: ... i/o timeout`.
    - (f) No batching: `flushDelay()` returns 1 ms.
      - Strict: exit 1, `NFR-06 (strict): 187 fsyncs for 200 events over 994.568ms, want <= 12 (batched per window; not repeated)`.
      - `CI=true`: exit 1, `176 fsyncs ..., want <= 22`.
      - Neither run printed a `repeating once` line.
    - (g) Forwarder budget set to `time.Microsecond`: `go test ./cmd/specwave/` exit 1, `NFR-01 (design measure, strict=true): missed on both runs: first run forwarder p99 = 17.191833ms, want < 1µs; repeat forwarder p99 = 18.649125ms, want < 1µs`.
    - (h) The loop condition from before this change (`for env.hub.Stats().Evicted == 0`), run against the stage 3 test `TestStreamStalledClientWriteDeadlineEnds_NFR05`: exit 1, `stalled stream neither evicted nor ended by its write deadline within 30.000048042s`. This is the failure mode of #73. Restored: `ok`.
- [x] 5.4 On the PR's own CI run, record the `browser checks` step timings (attempt 1 time, attempt 2 skipped) and that `go.mod minimum Go` and `lint and test` passed. Verified by the run URL and step times in this line.
  - Open at stage 3 (2026-12-04): there is no PR yet.
  - PR #75, head `ac9dfbd`, `pull_request` run https://github.com/santekno/specwave/actions/runs/47316996391 (attempt 1, success; recorded at archive, 2026-12-07). `browser checks`: "Let apt retry downloads" 10:33:30 to 10:33:30, "Install Chromium for Playwright (attempt 1)" success 10:33:30 to 10:33:51 (21 s), "(attempt 2)" skipped. `go.mod minimum Go` and `lint and test`: success, no rerun. The `push` run 47316982945 also passed. Squash-merged 2026-12-04T11:18:57Z as `ca3c2b0`.
- [x] 5.5 Scenario-to-test table: one row per delta scenario of `specs/release-artifacts/spec.md`, naming the test or CI evidence that covers it. Verified by every scenario having a row.
  - The table is at the top of group 7: 10 rows for the 10 scenarios (stage 3, 2026-12-04).

## 6. Documentation (`specwave-docs-keeper`)

- [x] 6.1 `docs/TRD.md` §10 R10: add a dated line (2026-12-04, `harden-ci-timing-flakes`) saying the wall-clock checks repeat a latency miss once on a fresh instance in both modes and fail only on two misses, and that the batching count is never repeated. The status stays Open. Verified by `git diff docs/TRD.md`.
  - Evidence (apply, 2026-12-04): `docs/TRD.md` §10 R10 status cell gains an `Update 2026-12-04 (harden-ci-timing-flakes, status stays Open)` sentence: repeat once on a fresh instance in both modes, fail on two misses, bounds unchanged, batching count never repeated.
- [x] 6.2 `docs/ARCHITECTURE.md` §14 CI bullet: add, in the `browser checks` part, that the Chromium install is time-boxed (`apt` retries, attempt 1 limited to 8 minutes and allowed to fail, attempt 2 limited to 12 minutes only when needed). Verified by `git diff docs/ARCHITECTURE.md`.
  - Evidence (apply, 2026-12-04): `docs/ARCHITECTURE.md` §14 CI bullet, `browser checks` part: `apt` retries, attempt 1 at 8 minutes and allowed to fail, attempt 2 at 12 minutes only when needed, and the releasecheck test that guards it.
- [x] 6.3 `openspec/ROADMAP.md` row 52, added at propose. At archive, mark it archived with the date. Verified by `git diff openspec/ROADMAP.md` showing one added row.
  - Evidence (apply, 2026-12-04): `git diff origin/main...HEAD -- openspec/ROADMAP.md` shows one added row (52); archive marking is left to task 7.4.
- [x] 6.4 Check, with no change expected, `docs/RESEARCH.md`, `docs/LOGO.md`, `README.md`, `CLAUDE.md` and `.claude/skills/specwave-*/SKILL.md` for a claim about timing tests or the CI install step. Verified by the docs-keeper's list in task 6.5.
  - Evidence (apply, 2026-12-04): no drift in `docs/RESEARCH.md`, `docs/LOGO.md`, `README.md`, `CLAUDE.md`, `CONTRIBUTING.md`, `.claude/skills/specwave-*/SKILL.md`; none claims anything about the timing tests or the install step (grep hits are unrelated: strict CSP, `--strict` flags).
- [x] 6.5 Run the `specwave-docs-keeper` sweep over `docs/`, `README.md`, `CLAUDE.md`, `CONTRIBUTING.md` and `.claude/skills/specwave-*` for "R10", "strict", "tolerant", "playwright install" and "browser checks". Verified by its report.
  - Evidence (apply, 2026-12-04): sweep for "R10", "strict", "tolerant", "playwright install", "browser checks" over `docs/`, `README.md`, `CLAUDE.md`, `CONTRIBUTING.md`, `.claude/skills/specwave-*`: only TRD §10 R10 and ARCHITECTURE §14 carry the claims and both are updated; TRD §7.2/ARCHITECTURE §8, README and skills need nothing (no endpoint, key, event kind, command or id changed; no ADR, no RESEARCH risk change).
- [x] 6.6 Verify `git diff --stat origin/main -- assets/logo docs/LOGO.md` is empty.
  - Evidence (apply, 2026-12-04): `git diff --stat origin/main...HEAD -- assets/logo docs/LOGO.md` is empty.

## 7. Review

Scenario-to-test table (task 5.5, stage 3, 2026-12-04). The decision and seam tests ran in every 5.1 and 5.2 run. Mutation letters refer to task 5.3.

| Requirement | Scenario | Covered by | Result |
|---|---|---|---|
| Wall-clock checks repeat a missed run once | One host stall | `internal/store` `TestTimingRepeatOnce/decision` case (a): a scripted 320 ms first run gives one repeat, a line naming 320 ms, and no failure. `.../time_bound,_forced_miss_on_run_1_only`: the real `timeBoundAttempt` with run 1 forced gives one repeat and a line with run 1's numbers. Task 2.4 end to end: `--- PASS`, exit 0. Real repeats in the 5.1 strict and 5.2 runs, e.g. `first run missed (event 33 durable 102.046792ms ...)`, then the repeat at 99.3 ms passed | pass |
| | A store that really delays fsync | `TestTimingRepeatOnce/decision` case (b), and `.../time_bound,_forced_miss_on_both_runs`: one failure naming both runs. Mutation (a): exit 1, both measurements and the bound named, in both modes | pass |
| | Forwarder slow twice | `cmd/specwave` `TestTimingRepeatOnce/decision` case (b), and `.../forwarder,_forced_miss_on_both_runs`: both p99 values and the budget named. Mutation (g): `go test ./cmd/specwave/` exit 1, `missed on both runs: first run forwarder p99 = 17.191833ms, want < 1µs; repeat forwarder p99 = 18.649125ms, want < 1µs` | pass |
| | Batching bound missed | `internal/store` `TestTimingRepeatOnce/decision` case (c), and `.../sustained,_forced_batching_miss_is_not_repeated`: one run, no repeat line. Mutation (f): exit 1, `187 fsyncs ..., want <= 12 (batched per window; not repeated)`, no repeat line | pass |
| Stalled stream check accepts either server-side ending | Write deadline first on a slow runner | `internal/api` `TestStreamStalledClientWriteDeadlineEnds_NFR05`, added at stage 3: the same check (`stalledStreamEnds`) with a 50 ms write deadline and a 4,096-frame hub buffer, so the write deadline ends the stream on every host. It logged `ended by write deadline, 58.8 to 63.1 ms after the first frame (no eviction)` 20 of 20 times without `-race`, and 20 of 20 with `-race`. Mutation (h), the eviction-only loop from before this change, fails it at the give-up. Task 3.2 showed the same with the old loop failing as `stalled client never evicted`. At 1 s, `TestStreamStalledClientConnectionEnds_NFR05` evicts first on this host | pass |
| | Eviction first | Same test, eviction branch. Every 5.1 and 5.2 run logs `ended by eviction` (85 to 278 ms after the first frame), then `stalled handler ended` (0.76 to 0.93 s later), and passes. Mutation (d): a handler that never ends fails 16 s after the eviction | pass |
| | Connection left open | Same test's final read. Mutation (e): exit 1, `connection still open after the handler ended: ... i/o timeout` after the 15 s read deadline. The requirement's 30 s clause is shown by mutation (d′): exit 1 at the give-up | pass |
| Browser dependency install is time-boxed | Slow mirror on the first attempt | `scripts/releasecheck` `TestBrowserChecksInstallBounded` pins attempt 1 (`id: chromium1`, `timeout-minutes: 8`, `continue-on-error: true`, no `if`) and attempt 2 (`if: steps.chromium1.outcome != 'success'`, same command). A timed-out attempt cannot be produced locally. Task 5.4 (open, no PR yet) records the healthy path | structure pass; timeout path in CI only |
| | Slow mirror on both attempts | `TestBrowserChecksInstallBounded`: attempt 2 has `timeout-minutes: 12` (limit 15) and no `continue-on-error` (mutation (c)), so its failure fails the job. `Build static binary` and `Run every e2e config` have no `if`, so GitHub skips them after a failed step; only `Upload e2e reports` (`if: failure()`) runs. The test does not pin the `if` of those later steps, which this change leaves unchanged | structure pass; CI only |
| | Workflow edited to drop the time box | `TestBrowserChecksInstallBounded`, and `TestBrowserInstallDetector` cases `attempt 1 no time box`, `attempt 2 no time box`, `attempt 2 may fail`. Mutations (b) and (c), and task 4.2's `timeout-minutes` drop, each fail naming the step | pass |

Stage 3 correction (2026-12-04):
- Three texts named `TestStreamStalledClient_NFR05` (`internal/api/stream_test.go`) as the deterministic eviction check: design decision 3 and its Risks bullet, the proposal, and the new doc comment of `TestStreamStalledClientConnectionEnds_NFR05`.
- That test accepts either ending (`waitFor ... Viewers() == 1`) and only logs the eviction count.
- The deterministic check is `internal/hub` `TestSlowClientEvicted_NFR05` (`hub_test.go:221` `wantClosed(t, stalled, Evicted)`, `:230` `Stats().Evicted != 1`). All three texts now name it.
- No Mermaid block changed, and the risk stays mitigated.

Stage 3 addition (2026-12-04):
- The design's goal "each new path is covered by a test that does not depend on the host being slow" did not hold for the stalled stream's write-deadline ending. That ending was reached only on a slow runner, or in the uncommitted scratch run of task 3.2.
- `internal/api/live_stage3_test.go` now runs the check body as `stalledStreamEnds(t, writeTimeout, hubBuf)`, which reports the ending. `TestStreamStalledClientConnectionEnds_NFR05` calls it unchanged (1 s, default buffer, either ending).
- The new `TestStreamStalledClientWriteDeadlineEnds_NFR05` calls it with 50 ms and 4,096 frames and fails on an eviction.
- No production file changed.

- [x] 7.1 Stage 5 gate (moderate): `specwave-qa-engineer` reviews acceptance and test evidence against every delta scenario, the mutation checks of 5.3, and the CI evidence of 5.4, on one stable snapshot (record the head sha). It ends `VERDICT: ship` or `VERDICT: do-not-ship` with the minimum fix set.
  - Stage 5 round 1 (2026-12-04), head `93f84e8`, read-only except this file. Load average 7 to 14 on 12 cores (other worktrees). Mutations ran in `git archive HEAD` copies under the session scratchpad `wf9-harden-ci-timing-flakes/qa/mut-*`, outputs in `wf9-harden-ci-timing-flakes/qa/`. The worktree stayed clean through every run.
  - TEST SCOPE, the four packages, `go test -count=1 -json`:
    - `-race` (go1.27.4): exit 0, 107 s. Top-level 504 pass, 3 skip, 0 fail (1,387 pass with subtests).
    - `CI=true` (go1.27.4): exit 0, 91 s. 505 pass, 2 skip, 0 fail (1,390).
    - Strict (go1.27.4): exit 1, 113 s, load 11. Three failures:
      - `TestFsyncCountBound_NFR06`: precondition 17.9 ms (test not changed by this change).
      - `TestFsyncSustained200PerSecond_NFR06`: missed on both runs, 104.9 and 117.4 ms against 100 ms.
      - `TestStage3ForwarderLatency`: missed on both runs, p99 54.8 and 60.1 ms against 50 ms (max 800 and 492 ms).
      - Rerun alone, each passes (worst 95.6 ms; p99 30.1 ms; 1.9 ms).
    - go1.23.12: `go vet` exit 0. `CI=true` exit 0, 87 s, 505 pass, 2 skip, 0 fail (1,390). Strict exit 1, 95 s, load 14:
      - `TestFsyncCountBound_NFR06`: precondition 12.9 ms.
      - `TestTimingRepeatOnce/time_bound,_forced_miss_on_run_1_only`: `timing_repeat_test.go:223: no repeat line naming the first run's numbers`, because run 1 really became durable at 101.99 ms.
      - Both pass alone. The second is a logic defect, F1.
    - Every run logged `ended by eviction` (1 s check) and `ended by write deadline ... (no eviction)` (50 ms check).
  - Static checks:
    - Bounds are identical at `origin/main` and HEAD: tolerant 3 × and 5 × `FlushInterval`; strict 100 ms; batching span/100 ms + 3 and span/50 ms + 3; 10 ms precondition; forwarder 50 and 200 ms over 40 rounds; 1 s write timeout; `writeTimeout + 15s`; 15 s read deadline. The only change is the give-up, 60 s to 30 s, as the spec requires.
    - `ci.yml`: one hunk, +16 −1, the three steps, no `uses:`.
    - `git diff origin/main...HEAD --stat` lists no production `.go` file, and `go.mod` is unchanged.
    - `gofmt -l` prints nothing, no literal looks like a secret, and `openspec validate --strict` reports the change valid.
  - Mutations (scratch copies; each exits 1 unless noted):
    - Store timer at 3 × `FlushInterval`: `missed on both runs`, naming both measurements and the bound, in strict and `CI=true` modes.
    - Store timer at 1 ms: strict `155 fsyncs ..., want <= 12 (batched per window; not repeated)`, tolerant `136 ... want <= 22`. No repeat line in either.
    - `forward.Post` sleeping on 1 call in 16: strict (60 ms) `first run forwarder p99 = 73.4ms, want < 50ms; repeat ... 70.9ms`; tolerant (220 ms) `231.7ms ... 232.0ms, want < 200ms`.
    - Stream handler returning after one frame with no failed write, so keep-alive holds the socket: both stalled-stream checks fail with `connection still open after the handler ended: ... i/o timeout`. A hijack-and-keep mutation cannot test this, because `net/http` `chunkWriter.Write` closes the socket on a write error (server.go:388, 397).
    - Ten forbidden `ci.yml` edits, each failing `TestBrowserChecksInstallBounded` with the step named: either time box dropped or raised, `continue-on-error` added to attempt 2 or removed from attempt 1, the attempt 2 `if` dropped or set to `always()`, the apt step dropped, and the old single step. The restored file passes.
    - One host stall (run 1 slowed, run 2 normal: a 550 ms fsync, a 250 ms fake server), strict and `CI=true` modes:
      - `TestFsyncTimeBound_NFR06` logs the repeat and passes.
      - Both `forced miss on run 1 only` subtests fail: store `timing_repeat_test.go:223`, forwarder `:215`.
      - Plain `go test ./internal/store/` prints only `ok ... 3.755s`.
  - Scenario results:
    - Pass: "A store that really delays fsync", "Forwarder slow twice", "Batching bound missed", "Write deadline first on a slow runner", "Eviction first", "Connection left open", "Workflow edited to drop the time box".
    - Structure pass, timeout path checked only in CI (task 5.4): "Slow mirror on the first attempt", "Slow mirror on both attempts".
    - Behaviour pass, but the THEN as written is not met: "One host stall" (F2).
  - F1 (blocking, failing test): the two `forced miss on run 1 only` subtests fail whenever run 1 also really misses its bound.
    - Where: `internal/store/timing_repeat_test.go:222` and `cmd/specwave/timing_repeat_test.go:214` require `forced by test seam`, but `missText` (`internal/store/timing_repeat_test.go:32`) and `forwarderAttempt` (`cmd/specwave/hook_stage3_test.go:153`) drop that marker on a real miss.
    - Effect: one host stall in that run fails `go test`, in `CI=true` mode too. That is the flake class this change removes.
    - Fix: keep the marker when a forced run also misses for real, or drop that substring from the two checks.
  - F2 (blocking, scenario as written is not met): "One host stall" says that for `go test ./internal/store/`, "the test output has a line naming the first run's 320 ms".
    - A passing run prints only `ok`, because `t.Logf` shows only with `-v` or on failure. CI's `go test` runs also lack `-v`, so `design.md:253` ("visible in CI logs") does not hold.
    - `design.md:252` is also wrong: with one repeat, a regression that slows one run in ten now passes about 99% of the time, not 90%.
    - Fix (wording only): say `go test -v` (or "the test log") in the scenario, and correct `design.md:252-253`.
  - Non-blocking:
    - N1: TRD R10 (`docs/TRD.md:486`) and the `strictTiming()` comment (`flush_timing_test.go:116`) cover every `TestFsync*_NFR06`, but `TestFsyncCountBound_NFR06` repeats nothing. Name the two tests instead.
    - N2: `live_stage3_test.go:269` labels every ending without an eviction `ended by write deadline`, including a handler that simply returned.
  - VERDICT: do-not-ship. Minimum fix set: F1 and F2. All other evidence above stays valid and is reused.
  - After the fix, rerun:
    - both `TestTimingRepeatOnce` with run 1 stalled, in strict and `CI=true` modes;
    - the TEST SCOPE for `internal/store` and `cmd/specwave`;
    - `openspec validate --strict`.
  - Stage 5 round 2 (2026-12-04), head `13a23d7` (round 1 fixes in), read-only except this file. Load average 6 to 106 on 12 cores (other worktrees). Mutations ran in `git archive HEAD` copies under the session scratchpad `wf9-harden-ci-timing-flakes/qa2/m*`, outputs in `wf9-harden-ci-timing-flakes/qa2/`. The worktree stayed clean through every run.
  - TEST SCOPE, the four packages, `go test -count=1 -json`:
    - `-race` (go1.27.4): exit 0, 267 s at load 39 to 54. Top-level 504 pass, 3 skip, 0 fail (1,397 pass with subtests). The 1 s stalled-stream check took the write-deadline ending for real and passed: `ended without eviction (write deadline or handler return), 1.067056042s after the first frame` (the #73 case).
    - `CI=true` (go1.27.4): exit 0, 157 s at load 60 to 69. 505 pass, 2 skip, 0 fail (1,400).
    - Strict (go1.27.4): exit 1, 166 s at load 69 to 106. Two failures, both pass alone:
      - `TestFsyncCountBound_NFR06`: `precondition: 256 appends took 34.714667ms` (test not changed by this change). Alone: `256 appends in 3.579167ms`, pass.
      - `TestStage3ForwarderLatency`: `missed on both runs: first run forwarder p99 = 51.461708ms, want < 50ms; repeat forwarder p99 = 63.087792ms, want < 50ms`. Alone: run 1 missed (p99 66.1 ms), logged and repeated, run 2 p99 45.4 ms, `--- PASS`.
    - go1.23.12: `go vet` exit 0 (also on go1.27.4). `CI=true` exit 0, 101 s, 505 pass, 2 skip, 0 fail (1,400). Strict exit 1, 120 s, load 6 to 18: `TestFsyncSustained200PerSecond_NFR06` `missed on both runs` (112.6 and 100.5 ms against 100 ms). Alone: worst 94.9 ms, 12 fsyncs (max 12), pass.
    - Each strict failure is the strict local bound missed on both runs under sustained host load, which still fails as designed (TRD R10). The tolerant bounds that CI runs passed in every run.
  - Static checks:
    - Bounds are identical at `origin/main` and HEAD: tolerant 3 × and 5 × `FlushInterval`; strict 100 ms; batching span/100 ms + 3 and span/50 ms + 3; 10 ms precondition; forwarder 50 and 200 ms over 40 rounds with `p99 >= budget`; 1 s write timeout; `writeTimeout + 15s`; 15 s read deadline. Only the give-up changed, 60 s to 30 s, as the spec requires. `DefaultFlushInterval`, `fsyncMargin` and `hub.DefaultBuffer` are untouched.
    - `git diff origin/main...HEAD --name-only` lists no non-test `.go` file; `go.mod`, `go.sum`, `web/` and `bin/` are unchanged; both seams live only in `_test.go` files, and no changed test calls `t.Parallel`.
    - `ci.yml`: one hunk, the three steps plus a comment, no `uses:`. Only those two steps run `playwright install`, and `Build static binary` and `Run every e2e config` have no `if`.
    - `gofmt -l` prints nothing, no added line holds a secret-shaped literal, `openspec validate --strict` reports the change valid, and all 7 Mermaid blocks render (cached `mmdc`). actionlint and shellcheck: not run locally, run in CI.
  - Mutations (scratch copies; each exits 1 unless noted):
    - Store timer at 3 × `FlushInterval` (`session.go`): strict and `CI=true` both fail `missed on both runs`, naming both measurements and the bound, for the time-bound and sustained checks.
    - Store timer at 1 ms: strict `167 fsyncs for 200 events ..., want <= 12 (batched per window; not repeated)`, tolerant `171 ... want <= 22`. One run each, no repeat line.
    - `forward.Post` sleeping on about 1 call in 16: strict (60 ms) `first run forwarder p99 = 71.828292ms, want < 50ms; repeat forwarder p99 = 71.171ms, want < 50ms`; tolerant (220 ms) `232.2ms ... 234.0ms, want < 200ms`.
    - Stream handler returning after one frame with no failed write: both stalled-stream checks fail with `connection still open after the handler ended: ... i/o timeout`.
    - Neither ending (handler deadline 1 h, hub buffer 2^18, 16-byte payloads): `stalled stream neither evicted nor ended by its write deadline within 30.000178291s`.
    - `ci.yml`: dropping either `timeout-minutes`, adding `continue-on-error` to attempt 2, dropping the attempt 2 `if`, dropping the apt step, and restoring the old single step each fail `TestBrowserChecksInstallBounded`, naming the step. The restored file passes.
    - One host stall, run 1 only (fsync start delayed 240 ms in the test's recorder; every 16th fake-server reply delayed 250 ms), `go test -v`, strict and `CI=true`, exit 0 in both. `NFR-06 (strict): first run missed (a lone event: fsync started 322.311041ms, durable 329.350333ms after Append; want durable <= 100ms); repeating once on a fresh session`, and run 2 at 85.3 ms passes. The forwarder's run 1 p99 of 261 ms is logged and repeated, and run 2 passes at 16.5 ms. Both `forced miss on run 1 only` subtests pass while run 1 really misses: F1 is fixed, and the marker is kept.
  - Scenario results: all 10 pass. "Slow mirror on the first attempt" and "Slow mirror on both attempts" are structure passes whose timeout path shows only in CI (task 5.4 stays open). Round 1's F1 and F2 are fixed, and N1 and N2 are applied.
  - Non-blocking:
    - `openspec/ROADMAP.md` conflicts with the current `origin/main` (`aeb6fbd`), where #73 and #74 added rows 49 and 50 at the place of row 52; `git status -sb` shows `ahead 1, behind 2`. Keep all three rows when the branch is brought up to date before the PR (task 7.3 checks `ahead 1`). `docs/TRD.md` and `docs/ARCHITECTURE.md` merge cleanly (`git merge-tree`).
    - `design.md` decision 1 still sketches `attempt(t, mayRepeat bool) (missed bool)`; the code uses `(tb testing.TB, n int) (miss string)`, as task 2.1 records.
  - VERDICT: ship. Minimum fix set: none.
- [x] 7.2 Record each loop round: findings, owning role, what was rerun or reused. Verified by one line per round, or "no loop".
  - Round 1 (stage 5), 2026-12-04, owner `specwave-qa-engineer`, fixes F1, F2, N1, N2 of 7.1 in one pass; test files and docs only, no bound changed.
    - F1: a forced run keeps `[forced by test seam]` when it also really misses: `missText` (`internal/store/timing_repeat_test.go`) and the new `forwarderMiss` (`cmd/specwave/hook_stage3_test.go`, the end of `forwarderAttempt` moved into it). Regression subtests `TestTimingRepeatOnce/forced_run_that_really_misses_keeps_the_marker` in both packages (deterministic: the miss text table plus a scripted run 1 forced and really slow, run 2 within the bound, through `repeatOnce`). Reverting either marker case fails them: store `timing_repeat_test.go:241: missText = "m; durable 101.99ms, want within 100ms", want "... [forced by test seam]"` and `:258: no repeat line with the seam marker`; forwarder `timing_repeat_test.go:220` and `:237`, the same.
    - F1 end to end: scratch copy `wf9-harden-ci-timing-flakes/r1-stall` with run 1 slowed (550 ms in the test's `syncRecorder`, 250 ms fake hook server), run 2 normal, `go test -v -run 'TestTimingRepeatOnce/(time_bound|forwarder),_forced_miss_on_run_1_only|TestFsyncTimeBound_NFR06'`: strict and `CI=true` both `ok` for `internal/store` and `cmd/specwave`; `TestFsyncTimeBound_NFR06` logs `first run missed (a lone event: fsync started 80.3ms, durable 638.1ms after Append; want durable <= 100ms); repeating once` and passes.
    - F2: scenario "One host stall" now says `go test -v ./internal/store/` and "the test log"; `design.md` risks now say one-in-ten passes about 99% (was 90%), and that the repeat line shows only with `-v` or on a failing test, not in a passing CI log.
    - N1: TRD R10 update and the `strictTiming()` comment name `TestFsyncTimeBound_NFR06` and `TestFsyncSustained200PerSecond_NFR06`, and say `TestFsyncCountBound_NFR06` repeats nothing; the design diagram node names the two tests.
    - N2: `internal/api/live_stage3_test.go` logs `ended without eviction (write deadline or handler return)`; design.md and task 3.1 follow (earlier evidence lines quote the old label).
    - Rerun (load 8.5 to 34): `go vet ./...` exit 0 (go1.27.4 and go1.23.12); `gofmt -l .` empty; `internal/store`, `cmd/specwave`, `internal/api/...` with go1.27.4: `-race` ok (60.0 s, 102.4 s, 58.4 s), `CI=true` ok (16.5 s, 92.5 s, 53.2 s), strict ok (18.5 s, 89.8 s, 58.2 s); go1.23.12 `CI=true`: store ok 20.2 s, cmd/specwave ok 107.9 s, `internal/api` one failure in `TestReplayHoldsOnlyAnIndex_NFR02` (`recording_test.go`, not touched by this change), which passed alone (`--- PASS (10.88s)`, load 34). `openspec validate harden-ci-timing-flakes --strict`: valid. Reused: every other 7.1 result (mutations, ci.yml checks, `scripts/releasecheck`).
  - Round 2: no loop. Stage 5 round 2 (head `13a23d7`) returned `VERDICT: ship` with no fix set. After it only this file changed: `git diff --stat 13a23d7 a5c5225` lists `tasks.md` alone (the 7.1 round 2 evidence), so the gated code is the code that ships.
- [x] 7.3 Write the following to the session scratchpad and show both raw:
  - `harden-ci-timing-flakes-commit.txt`: title `test(ci): repeat a missed timing run once, time-box the apt install`, at most 72 characters; 3 to 6 bullets; no trailer.
  - `PR-harden-ci-timing-flakes.md`.

  Verify exactly one commit above `origin/main`, nothing pushed before the gate, and `git status -sb` shows `ahead 1`.
  - Finalize (2026-12-04): both files are in the session scratchpad. `harden-ci-timing-flakes-commit.txt` has the 67-character title, 5 bullets, no line over 72 characters and no trailer, and is this commit's message (`git commit --amend -F`). `PR-harden-ci-timing-flakes.md` has the five PR BODY sections; its results come from the runs below and the recorded 3.2, 5.3 and 7.1 outputs.
  - Final checks on head `a5c5225`, whose code equals the gated `13a23d7` (task 7.2), with other worktrees loading the host:
    - `openspec validate harden-ci-timing-flakes --strict`: `Change 'harden-ci-timing-flakes' is valid`. `GOTOOLCHAIN=go1.27.4 make lint WEB_CHECKS=0`: exit 0, `licensecheck: 1 module passes the licence policy`. `gofmt -l cmd internal scripts`: empty. `GOTOOLCHAIN=go1.23.12 go vet` on the four packages: exit 0.
    - `go test -race -count=1 -json` on the four packages (go1.27.4, load 19 to 37): exit 0 in 119 s; top-level 504 pass, 3 skip, 0 fail (1,397 pass with subtests).
    - `CI=true GOTOOLCHAIN=go1.23.12 go test -count=1 -json` (load 12 to 19): exit 0 in 90 s; 505 pass, 2 skip, 0 fail (1,400).
    - Strict (`env -u CI`, go1.27.4, load 9 to 13): exit 1 in 81 s; 504 pass, 1 fail, 2 skip. `TestFsyncSustained200PerSecond_NFR06` missed on both runs (worst durable 101.146ms, then 104.091958ms, want <= 100ms; 12 fsyncs each). Rerun alone: `--- PASS (1.07s)`, worst 94.166959ms, 12 fsyncs (max 12), no repeat. This is the strict local bound failing on two misses, as TRD R10 records.
    - Skips are the known three: `TestCrashHelperProcess`, `TestHookRefusesOtherUsersZombie`, and `TestRecover100kRSS_NFR02` under `-race`. Every run logged `ended by eviction` (1 s check) and `ended without eviction (write deadline or handler return)` (50 ms check).
    - The added lines of `git diff origin/main...HEAD` hold no secret-shaped literal (key, token, private-key, JWT and generic assignment patterns, and hex runs of 32 or more: no hit), and no added Go or YAML line names `4777`. No non-test `.go` file, `go.mod`, `go.sum`, `web/` or `bin/` changed, and no `uses:` was added.
  - Git: `git rev-list --count origin/main..HEAD` is 1, and the amend keeps it at one. Nothing was pushed: `git branch -r --contains HEAD` is empty and no remote-tracking ref for the branch exists.
  - `git status -sb` shows `## change/harden-ci-timing-flakes...origin/main [ahead 1, behind 2]`. `origin/main` moved to `aeb6fbd` (#73, #74) after the branch point `a3b759a`.
    - `git merge-tree --write-tree origin/main HEAD` conflicts only in `openspec/ROADMAP.md`: their rows 49 and 50 and this change's row 52 sit at the same place. `docs/TRD.md` and `docs/ARCHITECTURE.md` auto-merge.
    - Bring the branch up to date before the PR and keep all three rows. This step does not rebase.
- [x] 7.4 Archive only after the gate returns ship and the PR is merged:
  1. Docs-keeper archive sweep.
  2. `openspec validate harden-ci-timing-flakes --strict`.
  3. `openspec archive harden-ci-timing-flakes`, which merges the `release-artifacts` delta.
  4. Check the main spec keeps a real Purpose.
  5. Mark ROADMAP row 52 archived with the date.
- [x] 7.5 Cleanup:
  1. Remove scratch copies of task 3.2.
  2. Remove the worktree `.claude/worktrees/harden-ci-timing-flakes` once it is clean and its branch is merged (`git merge-base --is-ancestor`).
  3. Delete the local branch, run `git worktree prune`, and check `git worktree list` and `lsof -nP -i :4777`.
  4. Record what was removed.
  - Done at archive (2026-12-07, branch `chore/archive-batch8`): PR #75 merged as `ca3c2b0` after the gate returned ship. Docs-keeper sweep: no amendments. `openspec validate harden-ci-timing-flakes --strict` valid, then `openspec archive` merged the `release-artifacts` delta; the main spec keeps its Purpose; ROADMAP row 52 marked archived. Cleanup on 2026-12-04 after the merge: head `ac9dfbd` equal to the PR head, PR `MERGED`, worktree clean, then `git worktree remove .claude/worktrees/harden-ci-timing-flakes` and `git branch -D change/harden-ci-timing-flakes`; the remote branch is kept. Task 3.2's scratch copies lived in the session scratchpad only. No server was started by this change.
