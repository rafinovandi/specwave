# Proposal

## Why

Three CI failures on 2026-12-04 blocked merges, and no code was at fault. In each case the shared runner was slow, and either a check's bound or the job's time limit could not absorb it:

- **#70, `browser checks`, cancelled at the 60-minute job limit.** `playwright install --with-deps chromium` took 27 minutes (04:36 to 05:03 UTC). The log shows `apt` fetching 35.1 MB in 26 min 56 s (21.7 kB/s) from a slow mirror. The mirror was slow, not hung, so an `apt` connection timeout would not have fired. The e2e configs then had only 33 minutes, and every config that ran had passed.
- **#72, `go.mod minimum Go`.** `TestFsyncTimeBound_NFR06` (`internal/store`) logged `fsync started 320.772346ms after Append, want before 300ms`. That is the CI-tolerant bound (3 × `FlushInterval`). One host stall of about 220 ms before the timer goroutine ran was enough to break it, and the same commit passed on the `push` run.
- **#73, `lint and test`.** `TestStreamStalledClientConnectionEnds_NFR05` (`internal/api/live_stage3_test.go:211`) failed with `stalled client never evicted` after its 60-second give-up. The same commit passed on the `push` run. The test waits only for a hub eviction. If the runner is slow to publish 256 frames of 16 KiB, the handler's 1-second write deadline ends the stream first. The hub client is then removed without an eviction, nothing counts as evicted, and the loop spins until it gives up. The connection did end, which is what NFR-05 asks for, but the test did not accept that ending.

Two more checks fail the same way on a loaded developer machine. A plain `go test ./...` without `-race` and without `CI` runs the strict bounds, and on 2026-12-04 these two failed:
- `TestStage3ForwarderLatency`: p99 89 ms, against a 50 ms budget.
- `TestFsyncSustained200PerSecond_NFR06`: worst event durable at 107 ms, against 100 ms.

Each of these failures cost a full CI rerun (40 to 60 minutes) and a manual diagnosis. The bounds still catch real regressions. What they cannot tell apart is one host stall from a slow store, forwarder, or stream. TRD R10 already records this tension for the store and settled it by widening the bound. Widening again only moves the line, and repeating a run that missed its bound separates the two cases better.

## What Changes

- **Wall-clock checks repeat a missed run once.** Applies to:
  - `TestFsyncTimeBound_NFR06`
  - `TestFsyncSustained200PerSecond_NFR06`
  - `TestStage3ForwarderLatency`

  A run that misses its latency bound is logged with its measurement and repeated once on a fresh instance: a new store session, or a new fake server and runtime dir. The test fails only when the second run also misses. This holds in both modes:
  - **Tolerant** (`CI` set or `-race`): new for the time-bound and forwarder tests. The sustained test already does this.
  - **Strict** (local, no `-race`): new for all three.

  What does not change:
  - The bounds: strict 100 ms durable and 50 ms forwarder p99; tolerant 300 ms start, 500 ms durable, 200 ms forwarder p99.
  - The fsync batching count bound is never repeated.
  - The 10 ms precondition of `TestFsyncCountBound_NFR06` stays as it is.
- **The stalled-stream check accepts either server-side ending.** `TestStreamStalledClientConnectionEnds_NFR05` passes when the server ends the stalled stream by an eviction or by its write deadline, whichever comes first, and logs which one it saw. It still fails when:
  - the handler is still running 15 s after the write timeout, or
  - the connection stays open after the handler ends.

  The give-up drops from 60 s to 30 s. The eviction path keeps its own deterministic check, `TestSlowClientEvicted_NFR05` in `internal/hub/hub_test.go`.
- **The Chromium dependency install in `browser checks` is time-boxed and retried once.** In `.github/workflows/ci.yml`:
  - A step writes `/etc/apt/apt.conf.d/80-specwave-ci` with `Acquire::Retries "3";`.
  - `playwright install --with-deps chromium` runs as attempt 1 with `timeout-minutes: 8` and `continue-on-error: true`.
  - Attempt 2 runs only when attempt 1 did not succeed, with `timeout-minutes: 12`.

  A slow mirror then costs at most 20 minutes and a failure that names the install step, instead of eating the 60-minute job limit. The job's `timeout-minutes: 60` stays.
- **Tests guard the new behaviour:**
  - A Go test in `scripts/releasecheck` checks the three install steps in `ci.yml`: the time boxes, `continue-on-error` only on attempt 1, and the `if` on attempt 2.
  - Each repeat-once test covers both paths through a test-only seam that forces the first run to miss: the logged repeat passes, and two misses fail.
- **Docs:** TRD R10 records the repeat-once decision (it replaces nothing; the widened bounds stay), and ARCHITECTURE §14's CI bullet records the time-boxed install.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `release-artifacts`: ADDED "Wall-clock checks repeat a missed run once", "Stalled stream check accepts either server-side ending", and "Browser dependency install is time-boxed". No existing requirement changes. "UI checks gate the release" keeps its text, and this change adds no requirement to `event-store`, `hook-forwarder` or `live-stream-api`, whose behaviour does not change.

## Impact

- **Owner:** `specwave-qa-engineer` (the four Go tests, the repeat helper, the seam tests). Helper `specwave-release-engineer` owns `.github/workflows/ci.yml` and `scripts/releasecheck/`. Documentation by `specwave-docs-keeper`.
- **Depends on** (all archived):
  - 08 `add-event-store` (archived 2026-11-29)
  - 12 `add-state-stream-api` (archived 2026-12-01)
  - 33 `add-hook-forwarder` (archived 2026-12-03)
  - 37 `add-release-pipeline` (archived 2026-12-01; owns `ci.yml` and `scripts/releasecheck`)
- **Covers:** NFR-06 and TRD R10, NFR-05, NFR-01 (design measure of the forwarder), FR-84 and TRD §11 (the browser checks must finish to gate a release), NFR-12 (pinned CI; no new action).
- **Roadmap:** adds row 52 `harden-ci-timing-flakes` to `openspec/ROADMAP.md` ("Post-v0.1 fixes" table) as part of this proposal.
- **SEC:** not SEC-marked. No hook endpoint, auth, approval, steering, pause, redaction, export, launcher or signing change, and no product code changes.
- **Affected paths** (ARCHITECTURE §4):
  - `internal/store/flush_timing_test.go`
  - `internal/api/live_stage3_test.go`
  - `cmd/specwave/hook_stage3_test.go`
  - `.github/workflows/ci.yml` (job `browser checks`)
  - `scripts/releasecheck/` (new workflow test)
  - All tests and CI; no production `.go`, `web/src` or `bin/` file.
- **Documents:**
  - `docs/TRD.md` §10 R10: add the repeat-once rule beside the 29 Nov decision, still Open.
  - `docs/ARCHITECTURE.md` §14, CI bullet: the time-boxed Chromium install in `browser checks`.
  - Checked, with no change expected (the docs-keeper verifies): `docs/RESEARCH.md`, `docs/LOGO.md`, `README.md`, `CLAUDE.md`, `.claude/skills/specwave-*/SKILL.md`.
- **No ADR.** This contradicts no accepted ADR or settled constraint:
  - It adds no endpoint, config key, event kind or CLI command.
  - It adds no new dependency or action: `continue-on-error`, `timeout-minutes` and step `if` are workflow syntax, and the `apt` setting is written with the preinstalled `sudo tee`.
  - The repeat-once rule extends the orchestrator decision recorded in TRD R10, which already covers the sustained test.
  - The fail-open, never-decide and hook-response rules are untouched: no hook response is produced or changed.
- **Out of scope:**
  - Sharding, the path filter, the Chromium download cache and skipping `install-deps`: `speed-up-browser-checks` (row 51). Its shard jobs run the same `playwright install --with-deps chromium` and need the same time box, so whichever of the two changes merges second carries these three steps into each shard; the apply of row 51 must check this.
  - Other `strictTiming` copies (`internal/api/load_test.go`, `internal/redact/rules_test.go`) have not flaked and are not changed.
  - The NFR-01 hook load test is unchanged.
