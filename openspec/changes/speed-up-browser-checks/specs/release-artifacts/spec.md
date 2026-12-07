# Spec Delta

## MODIFIED Requirements

### Requirement: UI checks gate the release
CI SHALL run the Playwright flows against the built binary and an axe scan, and the release MUST NOT publish when a flow fails or axe reports a serious or critical issue (FR-84, TRD §11). The flows run as shards behind one check named `browser checks`, which fails unless every part succeeded or the path filter skipped them all; the run called by `release.yml` is never filtered.

#### Scenario: Accessibility regression
- **WHEN** axe reports a serious issue on the dashboard
- **THEN** CI fails and the release is not published

#### Scenario: A shard fails
- **WHEN** one shard job ends with a failed test, a failed setup step, or a cancelled run while the other shards pass
- **THEN** the job named `browser checks` fails and prints the result of every upstream job (`failure` or `cancelled` for the shard group), and the release is not published

#### Scenario: A skipped part is not a pass
- **WHEN** the filter says the browser checks must run and the build, plan, coverage or shard group ends `skipped`
- **THEN** `browser checks` fails

#### Scenario: Release run is never filtered
- **WHEN** `release.yml` calls `ci.yml` for a version tag
- **THEN** the filter reports `run`, every shard runs, and `browser checks` passes only when every shard passed

### Requirement: Browser dependency install is time-boxed
Each browser shard job (`e2e-shard`) SHALL let `apt` retry downloads, then, after the Chromium cache restore, run `playwright install --with-deps chromium` as an 8-minute first attempt that cannot fail the job alone and a 12-minute second attempt only when the first did not succeed; the build job's download-only `playwright install chromium` SHALL use the same two attempts (FR-84, TRD §11). A shard MUST fail, with no e2e config run, when its second attempt fails (NFR-12).

#### Scenario: Slow mirror on the first attempt
- **WHEN** a shard's first install attempt is still downloading after 8 minutes and the second attempt finishes in 1 minute
- **THEN** the shard goes on to run every e2e config of its share, and the run shows the first attempt as timed out

#### Scenario: Slow mirror on both attempts
- **WHEN** both install attempts of a shard time out
- **THEN** the shard fails at the second install step about 20 minutes in, within its job limit, no e2e config runs in it, and `browser checks` is reported failed

#### Scenario: Slow Chromium download in the build job
- **WHEN** the Chromium cache misses and both download attempts of the build job time out
- **THEN** the build job fails, no shard runs, and `browser checks` is reported failed

#### Scenario: Workflow edited to drop the time box
- **WHEN** a change removes `timeout-minutes` from either install attempt of a shard or of the build job, removes the shard's `apt` retry step, or sets `continue-on-error` on a second attempt
- **THEN** `make test` fails in `scripts/releasecheck` and names the job and the step

## ADDED Requirements

### Requirement: Browser checks run as shards behind one check
CI SHALL build the binary once, share it with the shard jobs as an artifact, and run the Playwright configs `web/e2e/playwright.*.config.ts` in parallel shards with `SW_E2E_SKIP_BUILD=1`. Every project of every config, and every test the full run lists, MUST run exactly once across the shards, whether or not the recorded duration table has an entry for it (FR-84, NFR-08). The aggregate job MUST be named `browser checks`.

#### Scenario: A PR touching web runs every project
- **WHEN** a pull request changes a file under `web/`
- **THEN** the filter reports `run`, and the shards together run every project of every config (74 projects, 621 tests on the reference run), each exactly once

#### Scenario: A heavy project is split
- **WHEN** a project's recorded duration is above the split size (100 s)
- **THEN** its tests are spread over shards one by one, and each test still runs exactly once

#### Scenario: Coverage check names a gap or a duplicate
- **WHEN** the tests listed by the unfiltered `playwright test --list` differ from the union of the tests listed for every shard's selectors, or a test appears in two shards
- **THEN** the coverage job fails and prints each missing or duplicated test, and `browser checks` fails

#### Scenario: Duration table missing or stale
- **WHEN** `web/e2e/durations.json` is absent, empty, or lacks an entry for a project that exists, or holds an entry for a project that was removed
- **THEN** the plan still assigns every listed unit to exactly one shard, treats an unmeasured unit as the median of the measured ones, ignores a removed unit, and says so in the run summary

#### Scenario: Same plan every time
- **WHEN** the planner runs twice on the same configs, the same table, and the same shard count
- **THEN** both runs produce the same assignment

### Requirement: Shard jobs stay local-only
Shard jobs MUST NOT use port 4777, MUST keep the block on non-loopback requests, and MUST NOT add network egress beyond downloading the pinned browser, packages and CI artifacts (NFR-10).

#### Scenario: Non-loopback request in a shard
- **WHEN** a test in a shard makes a request to a non-loopback host
- **THEN** the request is blocked, the test fails, and `browser checks` fails

#### Scenario: Free port
- **WHEN** a shard starts a server for a config
- **THEN** the server listens on a free loopback port other than 4777

### Requirement: Chromium is cached by Playwright version
CI SHALL cache the Playwright Chromium download keyed on the `@playwright/test` version resolved from `web/pnpm-lock.yaml`, written by one job and only restored by the shards, with an action pinned by commit SHA (NFR-12).

#### Scenario: Chromium cached
- **WHEN** a run starts and the cache holds the Chromium build for the locked `@playwright/test` version
- **THEN** the shards restore it and do not download the browser again

#### Scenario: Version changes
- **WHEN** a pull request bumps `@playwright/test` in the lockfile
- **THEN** the cache misses, the build job downloads Chromium once and saves it, and the shards restore that copy

### Requirement: Browser checks skip changes that cannot affect them
CI SHALL skip the build, plan, coverage and shard jobs only when every path a pull request changes is in the documented non-UI set, computed with `git diff` between the merge commit and its first parent; any other case MUST run them, and a skipped run MUST still report `browser checks` as passed (NFR-12, TRD §11).

#### Scenario: Docs-only PR skips the shards
- **WHEN** a pull request changes only `docs/ARCHITECTURE.md`, `openspec/ROADMAP.md` and `README.md`
- **THEN** the build, plan, coverage and shard jobs do not run, `browser checks` passes, and the browser work costs the filter and aggregate jobs only

#### Scenario: Other non-UI paths are skipped
- **WHEN** a pull request changes only paths under `site/`, `npm/`, `bin/`, `hooks/`, `skills/`, `.claude/`, `.claude-plugin/` or `scripts/` (except `scripts/e2e-*`), or only root documents and `.github/workflows/release.yml`
- **THEN** the filter reports `skip`

#### Scenario: One UI path forces the run
- **WHEN** a pull request changes `docs/TRD.md` and `web/src/state/store.ts`, or any of `internal/demo/demo.events.jsonl`, `testdata/sessions/demo.expected.json`, `assets/logo/specwave-mark.svg`, `cmd/`, `Makefile`, `go.mod`, `go.sum`, `.go-version`, `.node-version`, `.github/workflows/ci.yml`
- **THEN** the filter reports `run`

#### Scenario: Unknown path or unreadable diff
- **WHEN** a pull request changes a file the set does not name, the checkout is not a two-parent merge commit, `git diff` fails, or the path list is empty
- **THEN** the filter reports `run` and names the reason

#### Scenario: Push to main
- **WHEN** a commit is pushed to `main`
- **THEN** the filter reports `run` regardless of the paths

### Requirement: CI records artifacts only on failure
In CI (the `CI` environment variable set) the Playwright configs SHALL record a screenshot only for a failed test, no video and no trace, and the `step()` helper SHALL attach a screenshot only for a step that threw; a failed test SHALL be re-run once, alone, with full recording, and the re-run MUST NOT change the verdict. `retries` stays `0` (FR-84).

#### Scenario: CI run with no failure
- **WHEN** a shard runs in CI and every test passes
- **THEN** the configs and `step()` write no screenshot, video, trace or step screenshot (a screenshot a spec takes itself as part of its own check is kept), no report is uploaded (only the timings file, a few kilobytes of numbers), and the shard passes

#### Scenario: CI run with a failure
- **WHEN** a test fails in a shard in CI
- **THEN** the shard fails, and the failed test is re-run alone with screenshots, video and trace into a separate folder

#### Scenario: Re-run passes
- **WHEN** the re-run of a failed test passes
- **THEN** the shard still fails and the summary says the failure did not reproduce

### Requirement: Failure reports are uploaded per shard
Every shard SHALL upload its reports on failure under an artifact name that includes the shard number, so no two shards share a name (FR-84).

#### Scenario: Two shards fail
- **WHEN** shards 3 and 7 fail
- **THEN** the run holds two artifacts, `e2e-reports-shard-3` and `e2e-reports-shard-7`, each with that shard's first-run failure screenshot and the re-run recording

### Requirement: Local runs record as before
Outside CI the Playwright configs SHALL record a full-page screenshot on every test and every step and keep video and trace for failures, as today, unless `SW_E2E_RECORD` says otherwise; one shared helper sets this for every config (FR-84).

#### Scenario: Local run records as today
- **WHEN** a developer runs a config without `CI` set
- **THEN** every test has a full-page screenshot, every step an attached screenshot, and video and trace are kept for failures

#### Scenario: Forced full recording in CI
- **WHEN** `SW_E2E_RECORD=full` is set inside CI
- **THEN** the run records as a local run does

### Requirement: CI runs once per change
`ci.yml` SHALL run on pushes to `main`, on pull requests, and when called by `release.yml`, and MUST NOT run on pushes to other branches or on tags (NFR-12).

#### Scenario: Push to a non-main branch
- **WHEN** a commit is pushed to a branch other than `main`
- **THEN** no CI run starts for that push, and the pull request for that branch runs CI once per update

#### Scenario: Release call unchanged
- **WHEN** `release.yml` calls `ci.yml` with `require-demo` and `strict-pins`
- **THEN** the same inputs apply and every job, including the browser shards, runs
