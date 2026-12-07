# Design

## Context

`.github/workflows/ci.yml` job `e2e` (check name `browser checks`) installs dependencies and Chromium, runs `make build`, then loops over `web/e2e/playwright.*.config.ts` in one shell. Measured on `main`, run 47255425529 (2026-12-04): setup 1.5 min, tests about 46 min, 16 configs, 74 projects (a project is one entry of a config's `projects` array: viewport, colour scheme, locale or reduced motion), 621 tests (617 passed, 4 skipped).

| config (file name `playwright.<name>.config.ts`) | projects | time | passed |
|---|---|---|---|
| add-approval-inbox-ui | 5 | 4.1 m | 45 |
| add-change-board | 7 | 2.5 m | 55 |
| add-crew-canvas | 5 | 3.0 m | 58 |
| add-demo-session | 2 | 6.3 m | 10 |
| add-html-export | 6 | 57 s | 36 |
| add-message-stream | 6 | 4.0 m | 54 |
| add-session-replay | 5 | 5.7 m | 41 (+4 skipped) |
| add-stage-pipeline-ui | 7 | 2.6 m | 73 |
| add-steer-composer-ui | 6 | 4.9 m | 58 |
| add-ui-i18n | 4 | 1.2 m | 24 |
| add-ui-live-state | 4 | 5.2 m | 40 |
| add-web-ui-shell | 5 | 1.2 m | 45 |
| add-workflow-runs | 3 | 1.2 m | 28 |
| add-worktree-labels | 6 | 2.8 m | 42 |
| axe-gate | 1 | 3 s | 2 |
| harden-dashboard-client | 2 | 10 s | 6 |

What the code does today, read from the repository:

- Every config calls `makeGlobalSetup(<name>)` from `web/e2e/support/server.ts` (the demo and replay configs have their own setup files). Setup builds with `make build` unless `SW_E2E_SKIP_BUILD=1`, starts `dist/<name> serve --port <free port>` from a scratch project directory under `SW_E2E_OUT`, never picks 4777, and stops it afterwards. Tests read `dist/<name>`, `testdata/sessions`, `testdata/hooks/claude-code/2.1.332` and `web/src/i18n/*.json` from the repository checkout. Nothing in `web/e2e` reads `web/dist`, `docs/`, `openspec/`, `hooks/`, `bin/`, `npm/`, `scripts/` or `.claude-plugin/`.
- The binary embeds the web bundle (`internal/web/bundle`, staged by `pnpm --dir web build`) and the demo log (`internal/demo/demo.events.jsonl`); those are the only two `go:embed` uses outside the licence check. `make build` therefore reads `web/**` (including `web/scripts`, `web/tokens`, `web/public`), `assets/logo/**` (`web/vite.config.ts`, `web/vite.export.config.ts` and `web/index.html` copy and link it), `internal/**`, `cmd/**`, `go.mod`, `go.sum`, `Makefile`, `.go-version` and `.node-version` (toolchain setup).
- Each config has one spec file, `workers: 1` (a few 2 or 4), `fullyParallel: false`, `retries: 0` and `forbidOnly: true`, and a JSON reporter that writes `<SW_E2E_OUT>/results.json`.
- Recording: the 16 configs set `use.screenshot = { mode: 'on', fullPage: true }`, `video: 'retain-on-failure'` and `trace: 'retain-on-failure'`; `retain-on-failure` records every test and deletes the files of the tests that pass. The `step()` fixture in `web/e2e/support/fixtures.ts` also takes and attaches a full-page screenshot after every step.
- `add-demo-session` has 10 tests over 2 projects, 6.3 minutes in all. "Scrub in the demo" waits for a 1x playback of the recorded session (114 s of wall time; the test asserts at least 100 s), so one test is about 2 minutes by itself.
- The workflow `on:` block is `push: branches ['**']`, `pull_request` and `workflow_call` with `require-demo` and `strict-pins`. `release.yml` calls it as job `gates` (`permissions: contents: read`), so the called workflow cannot ask for more than `contents: read`. In a called workflow `github.event_name` is the caller's event (`push` for a tag). `scripts/releasecheck/config_test.go` `TestWorkflowTriggers` asserts that `on.push` has `branches` and no `tags`, and that `workflow_call` exists.
- The merge script polls check-runs by the name `browser checks`; a check that never reports blocks the merge.
- Since PR #75 (`harden-ci-timing-flakes`, on `main` 2026-12-07) the Chromium install of job `e2e` is three steps: "Let apt retry downloads" (writes `Acquire::Retries "3"` to `/etc/apt/apt.conf.d/80-specwave-ci` with `sudo tee`), "Install Chromium for Playwright (attempt 1)" (`id: chromium1`, `timeout-minutes: 8`, `continue-on-error: true`) and "(attempt 2)" (`if: steps.chromium1.outcome != 'success'`, `timeout-minutes: 12`), both running `pnpm --dir web exec playwright install --with-deps chromium`. `TestBrowserChecksInstallBounded` in `scripts/releasecheck/browser_install_test.go` checks that shape in every job that runs `playwright install` and requires the `browser checks` job to have it; main-spec requirement "Browser dependency install is time-boxed" states it for the `browser checks` job.

## Goals / Non-Goals

**Goals:**
- Browser-check wall time on a PR that touches `web/` under 5 minutes, measured from the first browser job start to the aggregate's end; a docs-only PR costs the filter and the aggregate (seconds).
- Every project and every test still runs on every PR that runs the browser checks, exactly once.
- The check name `browser checks` still reports exactly one result per run, and a failed, cancelled or missing shard can never read as a pass.
- Local stage 4 runs keep full screenshots, video and trace on failure.
- No new action except `actions/cache` pinned by SHA, no new package, no new egress, no secret.

**Non-Goals:**
- Fewer projects or tests, edits to spec files, or speeding up the 1x playback.
- Filtering any other job of `ci.yml`.
- A cross-run duration service, a scheduled refresh, `workflow_dispatch`, or merge-script changes.
- Making the build faster than it is (the shared build is measured, not optimised).

## Decisions

**1. Unit of work: `(config, project)`, with a per-test split for heavy units.** The planner calls `playwright test -c <config> --list --reporter=json` for each config; a unit is `<config name>/<project name>`. A unit whose recorded weight is above `splitAbove` (100 s) is split into one item per test, selected with `--project <p> --grep <escaped title>`; today that is the two `add-demo-session` projects (about 3.15 min each; "Scrub in the demo" is about 2 min and cannot be split further). Every other unit stays whole, and a shard groups its whole units by config into one invocation with several `--project` flags, so each config's global setup runs once per shard that has it. *Rejected:* whole-config shards (the demo config alone is 6.3 min, so 5 min is out of reach); Playwright `--shard=k/n` (each config has one spec file and `fullyParallel: false`, so its groups are the projects; every config shards on its own, counts tests not seconds, so the 16 configs would all pile onto the low shard numbers and the demo config could not go below one project); turning on `fullyParallel` (the specs share one server and one scratch store per config and were written serially, so it risks new flakes).

**2. Packing: longest processing time first, deterministic.** Sort items by weight descending (ties by id), put each on the shard with the smallest load so far (ties on the lowest index). The weight comes from `web/e2e/durations.json`; an item with no entry weighs the median of the measured items (60 s when the table is empty). The unit list is always the `--list` result, never the table, so a missing, empty, corrupt or stale table changes only the balance. A table entry for a project that no longer exists is ignored and named in the summary. *Rejected:* round-robin (ignores weight); assigning by table only (a new project would be silently skipped).

**3. Twenty shards, one number.** The count lives in the `plan` job's `E2E_SHARDS` environment value; the plan's output `shards` is the matrix list `[1, …, N]`, and each shard reads its own assignment from the plan output. With the numbers below, 20 is the smallest count whose longest shard is dominated by the one 2-minute test; more shards cannot beat that floor. *Rejected:* a literal matrix in YAML (the count would live in two places).

**4. Build once, share `dist/`.** Job `build` runs `make build` and uploads `dist/` with `actions/upload-artifact` (already pinned in `ci.yml`, `retention-days: 1`, `if-no-files-found: error`); shards download it with `actions/download-artifact` (already pinned) and run `chmod +x dist/*`, because artifacts lose the mode. The binary embeds the web bundle, so no other build output is shared. Shards need no Go and no `make`. *Rejected:* each shard builds (about 1 minute of runner time times 20, and the build on the critical path anyway); sharing `web/dist` separately (nothing reads it outside the binary).

**5. Aggregate job keeps the old name.** Job id `e2e` keeps `name: browser checks`, `if: always()`, `needs: [e2e-changes, e2e-plan, e2e-build, e2e-shard, e2e-coverage]`, and runs `scripts/e2e-gate.sh` with the five `needs.*.result` values and `needs.e2e-changes.outputs.run`. Rules: `changes` must be `success`; when `run` is `false` the other four must all be `skipped`; when `run` is `true` all four must be `success`; any other value (`failure`, `cancelled`, `skipped` where success is required, an empty string) fails and prints every result. The script is POSIX `sh` and is covered by a table test over every combination. *Rejected:* workflow-level `paths-ignore` (a skipped workflow leaves the required check pending forever and blocks the merge); `if: success()` on the aggregate (a failed shard would skip the aggregate and the check would never report); counting only the shards (a failed `build` skips the shards, which would then read as no failure).

**6. Coverage proof as its own job.** Job `coverage` (needs `plan`) re-lists the tests with the exact flags each shard will use and compares them with the unfiltered list per config: every test exactly once, none missing, none duplicated. It needs `pnpm install` but not Chromium, runs next to `build`, and is part of the aggregate. The plan job itself checks the cheap part (every unit in exactly one shard) in memory. *Rejected:* checking inside the plan job (adds about a minute to the critical path); checking only the unit level (a `--grep` that matches two titles would still pass).

**7. Filter is an inverse allowlist in a job, not a workflow `paths` key.** Job `changes` checks out with `fetch-depth: 2` and runs `scripts/e2e-paths.sh`. On `pull_request` the checkout is GitHub's merge commit, so `git diff --name-only --no-renames HEAD^1 HEAD` is exactly the paths the PR adds to its base (`--no-renames` so a move out of `web/` still names the old path). The script prints `run` unless every path matches the skip set; keeping the event check and the diff inside the script lets the Go tests drive them in throwaway git repositories. Fail-safe rules: an event other than `pull_request` (push to `main`, or the `workflow_call` of `release.yml`), a `HEAD` that does not have two parents, a failed `git diff`, an empty list, or any unknown path gives `run`. The final skip set is in the table after the decisions. No third-party action. *Rejected:* `dorny/paths-filter` and similar (a new third-party action for ten lines of shell); a positive list of UI paths (a missed read makes UI regressions merge unchecked).

**8. Record only on failure in CI, with a targeted re-run.** One helper, `web/e2e/support/recording.ts`, returns the `use` fragment for all 16 configs: `SW_E2E_RECORD=full|failure` wins; otherwise `CI` set means `failure`, unset means `full`. `full` is exactly today's three values. `failure` is `screenshot: { mode: 'only-on-failure', fullPage: true }`, `video: 'off'`, `trace: 'off'`. The same mode switches the `step()` fixture: `full` attaches a screenshot after every step as today, `failure` attaches one only when the step's body threw. Playwright cannot record a test retroactively, and with `retries: 0` its `on-first-retry` modes never fire. A retry would also turn a flake into a green run. So the shard script, after the first pass, reads each invocation's `results.json`, and for each failed test runs `playwright test -c <config> --project <p> --grep <title>` once with `SW_E2E_RECORD=full` and a separate `SW_E2E_OUT`, with `|| true`. The first pass alone decides the shard's exit code; a re-run that passes is reported as "did not reproduce". Cost is paid only when something failed. *Rejected:* `retries: 1` with `on-first-retry` (hides flakes, changes what a green run means); `off` with no re-run (a failure with no trace or video is much harder to debug); keeping `retain-on-failure` in CI (every test records, which is the cost being removed).

**9. Chromium cache keyed on the Playwright version; every install stays time-boxed.** `build` runs `pnpm --dir web exec playwright --version`, uses the number in the key `playwright-chromium-<runner.os>-<version>`, and `actions/cache` (pinned `55cc8345863c7cc4c66a329aec7e433d2d1c52a9`, v6.1.0, MIT) restores and, on a miss, saves `~/.cache/ms-playwright` in its post step. Between the two, `build` runs the download-only `playwright install chromium` as two time-boxed attempts, the #75 shape without the apt step: attempt 1 (`id: chromium1`, `timeout-minutes: 8`, `continue-on-error: true`), attempt 2 only when attempt 1 did not succeed (`timeout-minutes: 12`). Both run on a hit too, where they download nothing in about a second, so attempt 1 needs no `if` and the step shape is the one the existing detector checks. Two attempts rather than one: a stalled CDN download on a cache miss would otherwise fail `build` and with it every shard, and one shared shape keeps one detector rule. No apt step, because a download-only install runs no `apt`. Each shard restores the folder with `actions/cache/restore` (same repository, same SHA), then runs the #75 three steps unchanged: "Let apt retry downloads", attempt 1 (`id: chromium1`, 8 min, `continue-on-error: true`) and attempt 2 (only on an attempt-1 failure, 12 min), both `playwright install --with-deps chromium`, which downloads nothing when the restored folder is complete and installs the operating-system packages with `apt` (those cannot be cached). The job limits leave room for the whole time box: `timeout-minutes: 30` for `build` and for each shard (8 + 12 minutes of install, about 3 minutes of tests or build), so a stalled mirror ends at the second install step as a failure, not as a cancelled job. `TestBrowserChecksInstallBounded` follows the steps: it requires the three-step shape in job `e2e-shard` and the two attempts with time boxes in `e2e-build`, still checks every job that runs `playwright install`, and requires the apt step only where the command has `--with-deps`. One writer avoids twenty jobs racing to save one key. Caches written by a PR are visible to that PR only, those written on `main` to every PR. *Rejected:* keying on the whole lockfile hash (any dependency bump re-downloads Chromium); caching in every shard (races); one untimed download in `build` (the #75 failure mode moved to the job every shard waits for); `playwright install-deps` as a separate shard step (a second command the detector would have to bound, for no saving).

**10. Triggers.** `push` becomes `branches: [main]`; `pull_request` and `workflow_call` stay. A branch without a PR runs nothing; its PR runs once. The concurrency group `ci-${{ github.workflow }}-${{ github.ref }}` is unchanged (a PR's ref is `refs/pull/<n>/merge`). `TestWorkflowTriggers` is tightened to require `branches == ['main']` and no `tags`. *Rejected:* `branches-ignore`, a deny list that lets a new branch name trigger.

**11. Duration table, and how it is refreshed.** `web/e2e/durations.json`: `{ "version": 1, "source": "<run id or seed>", "measured": "<date>", "units": { "<config>/<project>": <ms> }, "tests": { "<config>/<project>/<title>": <ms> } }`; `tests` holds only units above `splitAbove`. The first commit seeds `units` from run 47255425529: each config's time is spread over its projects in proportion to the tests `--list` shows per project, and the file says `"source": "seed"`. Every shard uploads `e2e-timings-<n>` (a few kilobytes of numbers, 14 days, always, the one upload that is not a failure report) and writes its planned and actual seconds to the step summary. To refresh, after a representative run on `main`: `gh run download <run-id> -p 'e2e-timings-*' -D <dir>`, then `node web/scripts/e2e-shard.mjs refresh <dir>`, review the diff, and commit it (this runs the browser checks because it is under `web/`). Refresh when a shard's actual time is more than 1.5 times its plan, when a config or project is added, or about once a month. A stale table never changes what runs. *Rejected:* a bot or scheduled workflow (new trigger and token); measuring in the plan job (it would have to run the tests).

**12. No overlap of shard setup with the build in the first version.** A shard could install and restore Chromium while `build` still runs and poll for the artifact, which would save about a minute. It needs the run's artifact list through the API, so `actions: read`, and `release.yml`'s `gates` job grants only `contents: read` to the called workflow; it would also need a failure-propagation loop for a failed build. Kept as a lever (see Risks), not built.

**Skip set (final, verified against `make build`, the e2e support code and `go:embed`).** `scripts/e2e-paths.sh` skips a PR only when every changed path matches one of these, tested in this order:

| pattern | why it is safe to skip |
|---|---|
| `scripts/e2e-*` | not skipped: the filter, gate and the checks themselves (first match, `run`) |
| `docs/*`, `openspec/*`, `site/*` | documents and prototypes; the build and e2e read none |
| `npm/*`, `bin/*`, `hooks/*`, `skills/*`, `.claude/*`, `.claude-plugin/*` | launchers, hook wiring, plugin files, agent files; not embedded, not read by e2e (`go:embed` names only `internal/web/bundle` and `internal/demo`); their own tests run in other jobs |
| `scripts/*` (after the line above) | release, install and licence scripts; `make build` and e2e call none |
| `README.md`, `CLAUDE.md`, `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`, `LICENSE` | root documents (exact names; `web/README.md` and `internal/**/*.md` still run, because `internal/web/bundle` is embedded) |
| `.gitignore`, `.gitattributes`, `.goreleaser.yaml`, `.github/dependabot.yml`, `.github/workflows/release.yml` | repository and release configuration; nothing the browser job reads |

Everything else runs the browser checks, among them `web/`, `internal/`, `cmd/`, `testdata/`, `assets/` (not skipped: `assets/logo/` is read by the web build), `Makefile`, `go.mod`, `go.sum`, `.go-version`, `.node-version`, `.github/workflows/ci.yml`, and any path not named above, so a new top-level folder runs until someone adds it to the list. The user's list of paths that must trigger is a subset of this default.

**Expected wall time, per stage (to be measured at apply; the Tests group records the measurement).**

| stage | estimate | basis |
|---|---|---|
| `changes` | 0.15 min | checkout depth 2, one `git diff`, one script |
| `plan` and `build` in parallel | 1.3 min | build: toolchains with caches 0.4, `pnpm install` 0.3, `make build` 0.5, upload 0.1; plan is shorter |
| shard setup | 1.0 min | checkout, Node and pnpm, `pnpm install` from cache, Chromium cache restore, apt retries file, time-boxed `playwright install --with-deps chromium` (apt only on a hit; attempt 2 runs only after an attempt-1 failure), download-artifact |
| shard tests | 2.1 min | see below |
| aggregate | 0.15 min | checkout and one script |
| **total** | **4.7 min** | against about 48 min today |

Test work: 45.9 min of config time today, plus about 44 extra Playwright and global-setup starts (74 units in about 60 invocations against 16) at about 5 s, is about 49.6 min; recording only on failure removes an assumed 25% (video, trace and two full-page screenshots per step and test; measured at apply on one config before and after) giving 37.2 min; over 20 shards that is 1.9 min, and the heaviest single item, "Scrub in the demo" (2.0 min), puts the longest shard at about 2.1 min. Runner time rises from about 48 to about 65 minutes (20 shards at about 3 min plus build, plan and coverage).

## Flows

### HLD

The parts the change touches: GitHub events, the new filter, plan, build, shard, coverage and aggregate jobs, the artifacts and cache between them, and the two callers of the aggregate check (the merge script and `release.yml`). New parts are marked. No runtime product part changes: no hook, adapter, store, hub or broker is involved.

```mermaid
flowchart LR
  subgraph Events
    PR["pull_request"]
    MAIN["push to main"]
    REL["release.yml gates: workflow_call"]
    BR["push to other branch: no run"]
  end
  CH["changes: path filter - new"]
  PL["plan: list, pack - new"]
  BU["build: make build once - new"]
  CO["coverage: exactly once proof - new"]
  SH["shard 1..20: run units - new"]
  AG["browser checks: aggregate - changed"]
  CACHE[("Chromium cache - new")]
  ART[("binary artifact - new")]
  TAB[("durations.json - new")]
  MERGE["merge script: polls browser checks"]
  PR --> CH
  MAIN --> CH
  REL --> CH
  CH -->|"run"| PL
  CH -->|"run"| BU
  TAB --> PL
  PL --> CO
  PL --> SH
  BU --> ART
  BU --> CACHE
  ART --> SH
  CACHE --> SH
  CH --> AG
  PL --> AG
  BU --> AG
  CO --> AG
  SH --> AG
  AG --> MERGE
  AG --> REL
```

### LLD

No runtime flow of the product changes. The four flows below are CI flows this change adds or alters. The first is the filter decision (decision 7), the second the planner (decisions 1 to 3), the third a shard with a failure and its re-run (decision 8), the fourth the aggregate rule (decision 5).

Filter decision, in `scripts/e2e-paths.sh` and the `changes` step:

```mermaid
flowchart TD
  A["event name"] -->|"not pull_request"| RUN["run=true"]
  A -->|"pull_request"| B["HEAD has two parents?"]
  B -->|"no"| RUN
  B -->|"yes"| C["git diff --name-only --no-renames HEAD^1 HEAD"]
  C -->|"git failed"| RUN
  C --> D["any paths?"]
  D -->|"none"| RUN
  D -->|"some"| E["next path"]
  E --> F{"matches scripts/e2e-* ?"}
  F -->|"yes"| RUN
  F -->|"no"| G{"matches the skip set?"}
  G -->|"no: unknown or UI path"| RUN
  G -->|"yes"| H{"more paths?"}
  H -->|"yes"| E
  H -->|"no"| SKIP["run=false"]
```

Planner, in `web/scripts/e2e-shard.mjs plan`:

```mermaid
flowchart TD
  L["playwright test --list --reporter=json, 4 configs at a time"] --> U["units config/project and their tests"]
  T["read durations.json: absent, empty or corrupt means no entries"] --> W["weight per unit: table, else median, else 60 s"]
  U --> W
  W --> X{"unit weight above splitAbove?"}
  X -->|"yes"| S["one item per test: weight from tests table or an equal share"]
  X -->|"no"| I["one item for the unit"]
  S --> P["sort by weight desc then id; put each on the lightest shard, lowest index on ties"]
  I --> P
  P --> V["every unit covered exactly once?"]
  V -->|"no"| FAIL["exit 1: names the unit"]
  V -->|"yes"| O["plan JSON output: shards, items, predicted ms; summary lists unmeasured and removed units"]
```

A shard that fails a test, in `web/scripts/e2e-shard.mjs run` (the first pass decides the verdict; the second only records):

```mermaid
sequenceDiagram
  participant J as shard job
  participant S as e2e-shard run
  participant PW as playwright test
  participant R as results.json
  participant A as upload-artifact
  J->>S: run plan item list, SW_E2E_SKIP_BUILD=1
  loop each invocation of this shard
    S->>PW: -c config --project p  (CI: failure-only recording)
    PW->>R: first-pass results
  end
  S->>S: any first-pass failure?
  alt a test failed
    S->>R: read failed project and title
    S->>PW: re-run alone, SW_E2E_RECORD=full, separate SW_E2E_OUT, ignore its exit code
    S->>S: write summary: reproduced or did not reproduce
    S-->>J: exit 1 (first pass decides)
    J->>A: upload e2e-reports-shard-n (if failure)
  else all passed
    S-->>J: exit 0, no report upload
  end
  J->>A: upload e2e-timings-n (always, a few KB)
```

Aggregate rule, in `scripts/e2e-gate.sh`:

```mermaid
flowchart TD
  A["changes result"] -->|"not success"| F["fail: print all results"]
  A -->|"success"| B{"changes output run"}
  B -->|"false"| C{"plan, build, shard, coverage all skipped?"}
  C -->|"yes"| P["pass"]
  C -->|"no"| F
  B -->|"true"| D{"plan, build, shard, coverage all success?"}
  D -->|"yes"| P
  D -->|"no: failure, cancelled, skipped or empty"| F
  B -->|"anything else"| F
```

### User flow

The engineer or reviewer, from push to merge.

```mermaid
flowchart TD
  A["engineer pushes a branch"] --> B["opens a pull request"]
  B --> C{"changed paths all in the skip set?"}
  C -->|"yes: docs only"| D["browser checks passes in seconds, no shards"]
  C -->|"no"| E["20 shards run in parallel, about 5 minutes"]
  E --> G{"any shard failed?"}
  G -->|"no"| H["browser checks passes"]
  G -->|"yes"| I["browser checks fails; the run shows the shard and its artifact e2e-reports-shard-n"]
  I --> J["engineer opens the HTML report: failure screenshot plus the re-run video and trace"]
  J --> K["fixes and pushes: the PR runs again once"]
  D --> M["merge script sees browser checks green"]
  H --> M
```

### System flow

The order of events inside one PR run on the runners.

```mermaid
flowchart TD
  A["pull_request event"] --> B["changes: checkout depth 2, git diff HEAD^1 HEAD, e2e-paths.sh"]
  B --> C["plan: pnpm install, e2e-shard plan: --list per config, read durations.json, pack"]
  B --> D["build: pnpm install, Chromium cache, time-boxed download, make build, upload dist"]
  C --> E["coverage: --list per shard selector, compare with the full list"]
  C --> F["shard n: checkout, pnpm install, cache restore, apt retries, install with deps: attempt 1 8 min, attempt 2 12 min only on failure, download dist, chmod"]
  D --> F
  F --> G["e2e-shard run: playwright per config, SW_E2E_SKIP_BUILD=1, scratch SW_E2E_OUT, free port, loopback only"]
  G --> H{"first pass failed?"}
  H -->|"yes"| I["re-run failed tests with full recording"]
  H -->|"no"| J["upload e2e-timings-n"]
  I --> K["upload e2e-reports-shard-n and timings"]
  E --> L["browser checks: e2e-gate.sh over the five results"]
  J --> L
  K --> L
```

### Data stores

What the change reads and writes. The product's own stores (events.jsonl, meta.json, server.json, the projection, the browser store) are untouched; the CI data below is new or moved.

```mermaid
flowchart LR
  CFG["web/e2e/playwright.*.config.ts"] -->|"--list"| PLAN["plan JSON: job output"]
  TAB[("web/e2e/durations.json in git")] -->|"weights"| PLAN
  PLAN -->|"items per shard"| RUN["shard: e2e-shard run"]
  PLAN -->|"same selectors"| COV["coverage job"]
  BIN[("dist: binary artifact, 1 day")] --> RUN
  CACHE[("ms-playwright cache by Playwright version")] --> RUN
  RUN -->|"SW_E2E_OUT per invocation"| OUT["scratch project, server.log, results.json, report"]
  OUT -->|"timings only"| TIM[("e2e-timings-n artifact, 14 days")]
  OUT -->|"on failure"| REP[("e2e-reports-shard-n artifact, 7 days")]
  TIM -->|"gh run download, refresh, review"| TAB
```

Rendering: every block above is rendered with the cached `@mermaid-js/mermaid-cli` (`mmdc`) before the change is finished; the result is recorded in task 1.3.

## Risks / Trade-offs

- **The 5-minute target is reachable but thin.** The floor with unlimited shards is about 0.15 + 1.3 + 1.0 + 2.0 + 0.15 = 4.6 min, because setup is serial before the one 2-minute test; 20 shards put the estimate at 4.7 min and the "failure-only recording saves 25%" assumption carries about 0.4 min. Levers, in order, if the measured median of three PR runs exceeds 5 minutes: (1) confirm the saving and the unit weights with a table refresh; (2) drop `--with-deps` from the shard install if a fresh `ubuntu-latest` already has the libraries (about 20 s; check with `ldd` on the Chromium binary, not assumed; the two time-boxed attempts stay, and the main-spec requirement "Browser dependency install is time-boxed" would need its delta edited); (3) overlap shard setup with the build (decision 12; about 1 minute; needs a `release.yml` permission change, a separate decision); (4) a separate change that shortens the playback wait in "Scrub in the demo". More than 20 shards does not help.
- **Runner concurrency.** 20 shards plus the other jobs of `ci.yml` (17 start at once, 11 more after the release snapshot) may exceed the account's concurrent-job limit (20 on the free plan), and queued shards add their wait to the wall time. Most other jobs end within 2 to 3 minutes, so the effect is a delay of the last shards, not a failure. Accepted default (a) below: no change; `E2E_SHARDS` is one value to lower.
- **A split heavy unit changes test order.** The demo tests ran in one worker, one after the other, against one server; after the split they may run on different shards. The tests read their own state, but this is checked, not assumed: task 4.4 compares the per-test results of the demo config before and after on the branch.
- **`--grep` ambiguity.** A title that is a substring of another matches both. The coverage job catches it (duplicate) before merge; the planner escapes regex characters, and if a title still needs it, adds the project and file to the pattern; the coverage job decides, not a rule written here.
- **Aggregate false pass** is the one way this change could weaken the release gate. Mutation checks in tasks 3.3 and 3.4 prove each failing input (failed, cancelled, skipped where success is required, empty) turns the check red, in the script test and on a branch run.
- **The record-on-failure re-run can fail to reproduce a flake.** Then the artifact has the first run's failure screenshot, the error context and the log, but no video or trace; the summary says so. That is the price of keeping `retries: 0`.
- **Cache and artifact limits.** The binary is under 25 MB (NFR-04), one day of retention; the Chromium cache is about 150 MB. A cache miss costs one download in the build job only.
- **Seed table is an estimate.** The first sharded run is unbalanced by the error of the seed (even split inside each config); the first refresh replaces it.
- **Name inside the release.** Called from `release.yml` the check shows as `gates / browser checks`; the called workflow's permissions stay `contents: read`; nothing in the new jobs asks for more.
- **Branch pushes without a PR stop running CI.** Intended (user decision); a developer who wants CI opens a draft PR.

## Migration Plan

1. Land the helper, the planner, the scripts and the table with the workflow still on the old loop, so each is tested alone (tasks 2 to 4).
2. Replace the `e2e` job and the triggers in `ci.yml` in one commit; the old name is kept by the aggregate, so branch protection and the merge script need no change.
3. On the PR itself, run the new workflow three times (a `web/` change, then a docs-only commit, then a deliberately failing test on a throwaway branch) and record the wall times and the aggregate results.
4. After merge, refresh `durations.json` from the first run on `main`.
5. Rollback: revert the `ci.yml` commit; the helper and scripts are inert without it, and the old job body is in git history. No data migration.

Accepted defaults (2026-12-07, orchestrator; the user may override at the PR). These were the design's open questions:

- (a) Twenty shards may queue behind the account's concurrent-job limit (GitHub Free: 20 concurrent jobs); no change. Queued shards delay the end of the run, they do not fail it; `E2E_SHARDS` is the one value to lower.
- (b) `assets/logo/` triggers the browser checks, because the web build reads it (`web/vite.config.ts`, `web/vite.export.config.ts`, `web/index.html`).
- (c) No special case for a pull request from a fork: such a run cannot write the cache, so it restores what `main` saved or downloads Chromium in `build` on a miss.
- (d) Moderate risk, stage 5 QA gate only, no `specwave-security-reviewer`: no product code, token or hook path changes.
