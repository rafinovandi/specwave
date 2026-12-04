# Tasks

## 1. Risk and gates

- Risk level: **low**. Documents plus one launcher test; no code behaviour, endpoint, config key, event kind, hook response or CLI command changes. User decision 2026-12-03: keep the code, change the documents.
- Roles: stage 1 `specwave-release-engineer` (npm launcher test, `npm/README.md`) and `specwave-docs-keeper` (README.md, TRD, CONFIG, ARCHITECTURE, ROADMAP) on disjoint files. No role edits another's files.
- Skipped: stage 2 (no hook payload or OpenSpec output is read or returned); stage 3 (no golden session, parity, load or fail-open test is needed, stage 1 owns the one test; the workflow still ran a stage 3 QA pass on 2026-12-03: task 3.3 and the end of group 5); stage 4 (no browser surface; the seam, a bare `npx` call, is covered by the launcher test through the real entry point, "not in e2e: the launcher has no browser surface"). Stage 5: the stage 1 evidence (low).
- Skills: `specwave-invariants`. Not applied (no code in their scope): `specwave-hook-contract`, `specwave-event-model`, `specwave-openspec-contract`, `specwave-design-system`.
- Preflight result: 2026-12-03, worktree `.claude/worktrees/fix-npx-bare-docs` on `change/fix-npx-bare-docs` at `origin/main` `25226ea`, clean; `go1.27.4` (GOTOOLCHAIN), Node v20.19.0; `lsof -i :4777` printed nothing (free); no server is started by this change.

- [x] 1.1 Run preflight: `git status --short --branch`, Depends on changes archived (`add-npm-launcher` #26, `add-config-loading`), `openspec validate fix-npx-bare-docs --strict` passes, `go version`, `node --version`, `lsof -i :4777`, `mmdc` of the cached `@mermaid-js/mermaid-cli` is present; verify by the preflight line above
  - Proposal 2026-12-03: `git status --short --branch` → `## change/fix-npx-bare-docs...origin/main`; both Depends on changes are archived (`openspec/changes/archive/2026-12-03-add-npm-launcher`, `2026-11-28-add-config-loading`); toolchain and port as in the preflight line. `openspec validate` and the Mermaid render are recorded under 1.2 and 1.3.
- [x] 1.2 `openspec validate fix-npx-bare-docs --strict` passes after the artifacts are written; verify the command prints `Change 'fix-npx-bare-docs' is valid`
  - 2026-12-03 (openspec 2.2.0): `openspec validate fix-npx-bare-docs --strict` → `Change 'fix-npx-bare-docs' is valid`.
- [x] 1.3 Render the five Mermaid diagrams of design.md (HLD, LLD, user flow, system flow, data stores) with `mmdc` (the cached `npx -y @mermaid-js/mermaid-cli`); verify no render error, or record here that the tool is unavailable
  - 2026-12-03: all five rendered to SVG with the cached `mmdc` (`-p` puppeteer config `--no-sandbox`), no error output; files in the session scratchpad `wf6-fix-npx-bare-docs/d0.svg` to `d4.svg`.

## 2. Launcher test (specwave-release-engineer)

- [x] 2.1 `npm/spec/launcher.test.js`: add a test titled after the scenario "No arguments" that runs the launcher with `argv: []`, with the spawn stub, and asserts the spawn got `[]` (not `['serve']`, not `undefined`) and that the result carries the binary's exit code; verify `node --test npm/spec/launcher.test.js` passes with the new test counted and fails when the launcher is changed to add a default argument (mutation check, reverted)
  - 2026-12-03 (Node v20.19.0): `launcher.test.js` › "No arguments: the binary gets none and the launcher returns its exit code" runs `run()` with `argv: []` and a spawn stub that exits 2; asserts the spawn args `deepEqual []` (an array, not `['serve']`, not `undefined`), `{ code: 2, signal: null }`, `stdio: 'inherit'`. `node --test npm/spec/*.test.js` → 63 tests, 63 pass, 0 fail, 0 skipped (61 before). Mutation (reverted with `git checkout -- npm/lib/launcher.js`): `args.length ? args : ['serve']` in `start()` makes this test fail (`not ok 22`), 31 pass 2 fail in the two files.
- [x] 2.2 `npm/spec/cli.test.js`: add a test through the real entry point (`node bin/specwave.js` with no arguments, copied package, fake binary) that asserts the binary saw no arguments (the fake prints `fake:` and nothing after it) and the exit code is the binary's; verify `node --test npm/spec/cli.test.js` passes, skipped only on a machine that is not a release target
  - 2026-12-03: `cli.test.js` › "No arguments: the binary sees none and the launcher exits with its exit code" runs `node bin/specwave.js` with `[]` in a copied package, fake binary, local HTTPS host and `FAKE_EXIT=2`; asserts stdout is exactly `fake:\n` (no argument seen), exit code 2, no signal. Passes on darwin/arm64; fails under the same mutation (`not ok 2`). Skipped on `win32` only (its fake is `cmd.exe`, which starts a shell with no arguments); `launcher.test.js` covers zero-argument spawn on every platform, so Windows is covered by the launcher-level test, and the ticked wording "skipped only on a machine that is not a release target" is narrowed to that one reason.
- [x] 2.3 Confirm no file under `cmd/`, `internal/`, `npm/lib/` or `npm/bin/` changed; verify `git diff --stat origin/main...HEAD -- cmd internal npm/lib npm/bin` prints nothing
  - `git diff --stat origin/main...HEAD -- cmd internal npm/lib npm/bin` and `git diff --stat -- cmd internal npm/lib npm/bin` print nothing (the mutation was reverted).

## 3. Tests

- [x] 3.1 Run `node --test npm/spec/*.test.js` (the launcher suites, `package.test.js` included); record the pass and skip counts. Go packages: none run, no Go file changed; `go test -race ./scripts/releasecheck/...` is not needed because `npm/package.json`, `npm/checksums.json` and the package file list are unchanged (`git diff --stat` shows only `npm/README.md` and `npm/spec/*`); if `scripts/releasecheck` pins the `npm/README.md` content, run `go test -race ./scripts/releasecheck/` with `GOTOOLCHAIN=go1.27.4` and record it
  - `node --test npm/spec/*.test.js` → tests 63, pass 63, fail 0, skipped 0 (`package.test.js` included). `scripts/releasecheck` pins `npm/README.md` by name only (package file list), so `GOTOOLCHAIN=go1.27.4 go test -race -count=1 ./scripts/releasecheck/` was run: ok (8.5 s). No other Go package run: no Go file changed.
- [x] 3.2 Run `make lint test WEB_CHECKS=0` pieces that read the touched files: `gofmt -l` prints nothing; `go test -race ./internal/archtest/` is not needed (no Go file changed). Record "no web file changed: web tests not run"
  - `gofmt -l .` prints nothing; `go vet ./scripts/...` clean. No web file changed: web tests not run. `go test -race ./internal/archtest/` not needed (no Go file changed).
- [x] 3.3 Stage 3 QA pass (workflow request, `specwave-qa-engineer`): `make lint WEB_CHECKS=0`, the toolchain's `gofmt -l .`, `go test -race -count=1 ./...` without the heavy timing tests, `node --test npm/spec/*.test.js`, a scenario-to-test map, mutation checks of the two new tests, and a run of the real binary through the npm entry point; verify each run is recorded with counts at the end of group 5
  - 2026-12-03: every run green, nothing failed; counts, scenario map, mutants and seam run are at the end of group 5. Test change, comments only: both new tests now name FR-02 like their neighbours, and the `cli.test.js` comment says that one empty argument prints the same `fake:` line (mutant M3), which the launcher test pins. `node --test npm/spec/*.test.js` rerun → 63 of 63.

## 4. Documentation (specwave-docs-keeper; `npm/README.md` by specwave-release-engineer)

- [x] 4.1 README.md: change the `npx @santekno/specwave` line of the Install block to `npx @santekno/specwave serve`, comment "live dashboard on 127.0.0.1:4777"; keep the `--demo` line; add what a bare call does (prints the usage, exit 2); verify `grep -n 'npx @santekno/specwave' README.md`
  - README.md line 51 `npx @santekno/specwave serve    # live dashboard on 127.0.0.1:4777`; `--demo` and `specwave demo` lines kept; a paragraph after the block says a bare call passes no arguments, prints the usage, exits `2`. Line 28 (distribution list) names the package only, no claim.
- [x] 4.2 `npm/README.md` (Use block): same correction and the bare-call sentence; verify `grep -n 'npx @santekno/specwave' npm/README.md`
  - `npm/README.md` line 10 now `serve`; line 15 new paragraph: a bare call passes no arguments, the binary prints its usage and exits 2, the launcher exits with that code.
- [x] 4.3 docs/TRD.md §4.1: first `npx` line becomes `npx @santekno/specwave serve`; the paragraph after it says a bare call passes no arguments and prints the usage (exit 2); verify `grep -n 'npx @santekno/specwave' docs/TRD.md`
  - docs/TRD.md line 140 `npx @santekno/specwave serve`; the paragraph after the block ends with the bare-call sentence (FR-02, no default subcommand, usage, exit 2, "corrected 2026-12-03, `fix-npx-bare-docs`"). Lines 96 and 191 name the package only.
- [x] 4.4 docs/TRD.md §7.3 `open_browser` row: "`npx @santekno/specwave serve`" in place of "`npx @santekno/specwave`"; verify by grep. §7.1 needs no change
  - docs/TRD.md §7.3 `open_browser` row (line 384): "an interactive foreground `serve` (also `npx @santekno/specwave serve`) and `specwave replay`". §7.1 unchanged.
- [x] 4.5 docs/CONFIG.md `open_browser` row: same; verify by grep
  - docs/CONFIG.md line 25: "an interactive foreground `specwave serve` (also `npx @santekno/specwave serve`) or `specwave replay`".
- [x] 4.6 docs/ARCHITECTURE.md §10 "No browser from the hook" and the ADR-027 row: corrected command; the ADR-027 row ends with the note "corrected 2026-12-03 (fix-npx-bare-docs): a bare npx call prints usage; the dashboard is `npx @santekno/specwave serve`"; its decision text and "Accepted 2026-11-28" status stay; verify `git diff docs/ARCHITECTURE.md` shows only those two lines
  - `git diff docs/ARCHITECTURE.md` shows two changed lines: line 1086 (§10 "No browser from the hook") and line 1442 (ADR-027): `serve` (also `npx @santekno/specwave serve`), and the status cell ends "Accepted 2026-11-28 by user decision (`add-config-loading`); corrected 2026-12-03 (fix-npx-bare-docs): a bare npx call prints usage; the dashboard is `npx @santekno/specwave serve`". Decision text and status unchanged. Lines 92 and 1109 name the package only.
- [x] 4.7 Grep `site/`, `skills/`, `.claude/skills/`, `.claude/agents/`, `npm/`, `scripts/`, CLAUDE.md, docs/RESEARCH.md for a bare-`npx` dashboard claim and record the result: expected none (`site/index.html` says `--demo` only, `scripts/install.sh` names the package as an install route); verify by the grep output pasted here
  - 2026-12-03 grep of `npx` over `site/`, `skills/`, `.claude/skills/`, `.claude/agents/`, `npm/bin`, `npm/lib`, `scripts/`, CLAUDE.md, docs/RESEARCH.md, docs/RELEASING.md, docs/LOGO.md: no bare-`npx` dashboard claim. `site/index.html` 442 and 543 say `--demo` (true); `skills/specwave/SKILL.md:16` says `npx @santekno/specwave` fills the cache on Windows (true: the launcher downloads before it runs the binary); `scripts/install.sh` 19 and 76 name it as an install route; `npm/bin/specwave.js:4` is a comment `npx @santekno/specwave [args...]`; `scripts/npm-install-test.sh` tests `version`, `serve`, `--demo`; docs/RESEARCH.md `npx` hits are other projects. No file changed for this task.
- [x] 4.8 `openspec/ROADMAP.md`: new section "Post-v0.1 fixes" (after Wave 6, before "Release gate") with a row for `fix-npx-bare-docs` (capability `npm-launcher`, owner release-engineer + docs-keeper, depends on 36 and 11's `add-config-loading`); verify `grep -n 'fix-npx-bare-docs' openspec/ROADMAP.md`; mark it archived with the date at archive
  - `openspec/ROADMAP.md` already has "Post-v0.1 fixes" (line 108, between Wave 6 and "Release gate" at 116) with row 41 `fix-npx-bare-docs` from the proposal commit; no edit needed now. Archived mark waits for 5.4.
- [x] 4.9 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md and `.claude/skills/specwave-*`; verify its report lists each file as amended or "no drift"; the sweep reports, not edits, anything outside the documents named in the proposal Impact
  - Docs-keeper sweep, done by the stage 1 owner over docs/, README.md, CLAUDE.md and `.claude/skills/specwave-*`: README.md, `npm/README.md`, docs/TRD.md, docs/CONFIG.md, docs/ARCHITECTURE.md amended; docs/RESEARCH.md, docs/RELEASING.md, docs/LOGO.md, CLAUDE.md, `.claude/skills/specwave-*`, `site/`, `skills/`: no drift (grep above). The stage 5 sweep can confirm; nothing outside the proposal Impact was edited.
- [x] 4.10 Verify `git diff --stat origin/main...HEAD -- assets/logo docs/LOGO.md` prints nothing, and that no ADR or TRD risk row was added (`grep -c '^| ADR-' docs/ARCHITECTURE.md` equals the count on `origin/main`, ADR-064 is the last; R12 is the last risk)
  - `git diff --stat origin/main...HEAD -- assets/logo docs/LOGO.md` prints nothing; `grep -c '^| ADR-' docs/ARCHITECTURE.md` is 58 on the branch and on `origin/main`, ADR-064 is the last (line 1473); R12 is the last risk row (docs/TRD.md line 488). `openspec validate fix-npx-bare-docs --strict` → valid.

## 5. Review

- [x] 5.1 Stage 5 gate (low): stage 1 evidence on one stable snapshot: the launcher test run, the mutation check, the grep results of 4.1 to 4.7, `openspec validate fix-npx-bare-docs --strict`; verify each line is recorded
  - 2026-12-03, stage 5 gate (`specwave-qa-engineer`, read-only except this file). Snapshot `24cdb99`, one commit above `origin/main` `25226ea`, tree clean (the amend that records this evidence changes only this file). `GOTOOLCHAIN=go1.27.4`, Node v20.19.0, openspec 2.2.0. Scripts and output are in `<scratchpad>/wf6-fix-npx-bare-docs/qa5/`. Verdict: **ship**.
  - `openspec validate fix-npx-bare-docs --strict` → `Change 'fix-npx-bare-docs' is valid`.
  - TEST SCOPE (low; no Go file changed):
    - `node --test npm/spec/*.test.js` (HOME and XDG_CACHE_HOME in the scratchpad) → tests 63, pass 63, fail 0, skipped 0. The new tests are `cli.test.js` ok 2 and `launcher.test.js` ok 42.
    - The Go packages whose tests read a changed file: `go test -race -count=1 -skip TestPowerShellLauncherTiming ./internal/config/ ./internal/adapter/claudecode/plugin/ ./scripts/releasecheck/` → 3 packages ok; 57 top-level tests and 229 subtests pass, 0 fail, 0 skip. `TestReservedEnvIgnored` reads docs/CONFIG.md, `TestSkill` reads README.md, and `TestNPMPackageDryRun` packs npm/README.md.
    - Heavy tests not run: the change touches no hook, store, redact or launcher-script path (and this machine has no pwsh).
  - Acceptance against the delta `specs/npm-launcher/spec.md`:
    - "Demo flag": `launcher.test.js` ok 41, `cli.test.js` ok 1, `TestDemoServesTheBundledSession` PASS, and seam step 2. Met.
    - "No arguments": `launcher.test.js` ok 42 (spawn args `[]`, `{ code: 2, signal: null }`), `cli.test.js` ok 2 (stdout `fake:\n`, exit 2), `TestRunDispatch/no_command` PASS (exit 2, `Usage: specwave` on stderr), and seam step 1. Met.
  - Seam (`qa5/seam.sh`). Setup: the worktree's binary, built with `-X main.version=0.1.0`, is pinned in a scratch copy of `npm/`; HOME, cache and project dir are in the scratchpad, and downloads point at a closed loopback port.
    1. `node bin/specwave.js` with no arguments → exit 2, stdout empty, stderr `Usage: specwave <command> [flags]`. The stderr is byte-identical to the binary run directly (also exit 2), and no `.specwave/` is created.
    2. `--demo --port 0 --open=false` → healthz 200; after SIGINT, exit 0, the same as the binary run directly.
    3. `serve --port 0 --detach --quiet --open=false` → exit 0, healthz 200, `GET /` 200. Then `stop` → exit 0, `server.json` removed, port closed, no process left.
    - `lsof -i :4777` was empty before and after; `~/.cache/specwave` was absent before and after.
  - Mutation check, on scratch copies of `npm/`, running `node --test spec/launcher.test.js spec/cli.test.js`:
    - Control: 33 of 33 pass.
    - M1: `start()` spawns `['serve']` when there are no arguments → both new tests fail and nothing else does (31 pass).
    - M5: the entry point adds `serve` to empty arguments → the `cli.test.js` "No arguments" test fails (32 pass).
  - Greps for 4.1 to 4.7, rerun over the whole tree (`git grep 'npx @santekno/specwave'` without the subcommand forms, archive excluded): no bare-`npx` dashboard claim is left.
    - The remaining hits name the package or the install route: README.md:28, ARCHITECTURE.md:92 and 1109, TRD.md:96 and 191, scripts/install.sh:19 and 76, and lines 5 and 32 of the npm-launcher main spec.
    - The others are the new bare-call sentences (README.md:59, npm/README.md:15, TRD.md:144) and comments in the tests.
    - The ADR-027 row carries the dated note word for word; its decision and status are unchanged.
  - Invariants and hygiene:
    - `git diff --stat origin/main...HEAD -- cmd internal npm/lib npm/bin web bin hooks .claude-plugin` prints nothing.
    - No secret-shaped literal in the 275 added lines.
    - ADR rows: 58 on main and on the branch, ADR-064 last. Risk rows: 12 and 12, R12 last. Logo untouched.
    - The commit has no trailer.
    - The design.md Mermaid blocks are byte-identical to the five rendered at 1.3, so that render evidence is reused.
  - Follow-ups, not blocking:
    - (a) docs/TRD.md:144 cites ADR-047 for the npm checksum exit 1; it should be ADR-046 (already wrong on origin/main).
    - (b) docs/TRD.md:349: the list for exit code `2` does not name "no command".
    - (c) proposal.md:12 says the bare-call sentence goes "in the same places", but the `open_browser` rows and ARCH §10 only name `serve`. The docs are correct; the proposal wording overstates.
    - (d) design.md:20 quotes "including none"; the delta says "includes passing none".
    - (e) skills/specwave/SKILL.md:16 tells Windows users to run a bare `npx @santekno/specwave` to fill the cache. That is true, but it prints the usage and exits 2; `npx @santekno/specwave version` fills the cache and exits 0.
    - (f) Line 5 of the npm-launcher main spec (Purpose) says "start Specwave with `npx @santekno/specwave`"; it can name a command at archive.
- [x] 5.2 Record each loop round (findings, what was rerun); verify one line per round, or "no loop"
  - Loop: no loop. The gate returned ship with six non-blocking follow-ups. At finalize, (a) TRD.md:144 now cites ADR-046 for the npm checksum exit 1, (c) proposal.md:12 names the three places the bare-call sentence goes (README.md, `npm/README.md`, TRD §4.1), and (d) design.md:20 quotes the delta's "includes passing none". Left as they are: (b) the TRD §7 exit-code `2` list stays as on main; (e) `skills/specwave/SKILL.md:16` stays, a bare call does fill the cache and exits 2 as documented, and the skill is tested by `TestSkill`; (f) the Purpose of the `npm-launcher` main spec can name a command at archive. Rerun after the edits: `openspec validate fix-npx-bare-docs --strict` valid; `node --test npm/spec/*.test.js` 63 pass, 0 fail, 0 skipped; `go test -race -count=1 -skip TestPowerShellLauncherTiming ./internal/config/ ./internal/adapter/claudecode/plugin/ ./scripts/releasecheck/` 3 packages ok; `gofmt -l .` empty; no file under cmd, internal, npm/lib, npm/bin, web, bin, hooks or .claude-plugin changed; ADR rows 58 on main and on the branch; added lines grepped for secret-shaped literals, none.
- [x] 5.3 Write `fix-npx-bare-docs-commit.txt` and `PR-<nn>-fix-npx-bare-docs.md` in the scratchpad and show both raw; verify nothing is pushed or tagged
  - Written to `<scratchpad>/fix-npx-bare-docs-commit.txt` and `<scratchpad>/PR-fix-npx-bare-docs.md`; the commit is amended locally with `git commit --amend -F`. Nothing is pushed, merged or tagged.
- [x] 5.4 Archive (after the gate returns ship and the user agrees): docs-keeper archive sweep, `openspec validate fix-npx-bare-docs --strict`, `openspec archive fix-npx-bare-docs`, check the `npm-launcher` main spec Purpose is not TBD, mark the ROADMAP row archived with the date
  - Archive docs sweep (2026-12-04, archive-batch6): docs/, README.md, npm/README.md, CLAUDE.md, `.claude/skills/specwave-*` and `skills/specwave` against main: no bare-`npx` dashboard claim left except `skills/specwave/SKILL.md:16` (follow-up (e) of 5.1), amended to say `npx @santekno/specwave version` fills the cache and a bare call prints usage and exits 2. The skill tests pass. The npm-launcher Purpose names `npx @santekno/specwave` as the package, so it stays.
- [x] 5.5 Archive cleanup: remove the worktree `.claude/worktrees/fix-npx-bare-docs` only when clean and its branch merged, delete the local branch, `git worktree prune`; stop any server this change started (none expected); remove scratch dirs; verify with `git worktree list` and `lsof -i :4777`
  - Archive cleanup (2026-12-04): the worktree `.claude/worktrees/fix-npx-bare-docs` and branch `change/fix-npx-bare-docs` were already removed after the merge (#62); `git worktree list` shows neither. No server started (`lsof -i :4777` empty). Left: worktrees of other in-flight changes, which are not this change's.

Stage 3 evidence (2026-12-03, `specwave-qa-engineer`, snapshot `5675bac` plus the 3.3 comment edits and this tasks.md; `GOTOOLCHAIN=go1.27.4`, Node v20.19.0, openspec 2.2.0; scripts and output in `<scratchpad>/wf6-fix-npx-bare-docs/qa3/`; every mutant ran on a scratch copy, and `git status --short` showed no change after any step):

- Runs:
  - `node --test npm/spec/*.test.js` (HOME and XDG_CACHE_HOME in the scratchpad) → tests 63, pass 63, fail 0, skipped 0. The new tests are `cli.test.js` ok 2 and `launcher.test.js` ok 42.
  - `go test -race -count=1 -skip '_NFR01|_NFR06|Recover100k|ForwarderLatency|NormalizeLatency|LauncherTiming|HostileEventLinear|HostileInputLinear|HookRealTimeouts' ./...` → exit 0. 28 packages: 27 ok, 1 without tests (`internal/adapter/codex`). 1103 top-level tests passed (3223 subtests), 1 skipped (`TestCrashHelperProcess`, a child-process helper), 0 failed. 83 s, load 4.3 → 17.5.
    - The pattern leaves out 20 heavy tests: NFR-01 load, store fsync timing, forwarder latency and the real 2 s budget, redact linear time, 100k recovery, PowerShell launcher timing.
    - It also matched the two store crash tests, which do not measure time, so they ran alone: `go test -race -count=1 -run 'TestCrashKillMidAppendLoop_FR11_NFR06$|TestCrashTornWriteSIGKILL_FR11_NFR06$' ./internal/store/` → both PASS.
  - `make lint WEB_CHECKS=0` → exit 0: `go vet ./...`, the gofmt check, `licensecheck: 1 module passes the licence policy`, `pin-npm-checksums: npm/checksums.json matches …/bin/checksums.txt`, web lint skipped. The go1.27.4 toolchain's `gofmt -l .` → empty.
  - `openspec validate fix-npx-bare-docs --strict` → `Change 'fix-npx-bare-docs' is valid`.

Scenario map (delta `specs/npm-launcher/spec.md`, requirement "Pass arguments and exit code through"):

| Scenario | npm launcher tests | Go | Seam | Result |
|---|---|---|---|---|
| Demo flag | `launcher.test.js` › Demo flag: the binary gets the arguments and the launcher returns its exit code; `cli.test.js` › npx-style run: downloads once, verifies, passes args and exit code, then runs offline (`--demo`, `a b`, exit 3) | `TestDemoServesTheBundledSession` (the binary serves the demo for `--demo`) | not rerun: `scripts/npm-install-test.sh` step 6, install matrix | pass |
| No arguments | `launcher.test.js` › No arguments: the binary gets none and the launcher returns its exit code (spawn args `[]`, `{ code: 2, signal: null }`); `cli.test.js` › No arguments: the binary sees none and the launcher exits with its exit code (real entry point, stdout `fake:\n`, exit 2; skipped on win32, where the launcher test covers it) | `TestRunDispatch/no_command` (exit 2, stderr has `Usage: specwave`) | seam step 1 | pass |

The requirement text adds one claim that is not a scenario: "the dashboard is started with `npx @santekno/specwave serve`". `scripts/npm-install-test.sh` step 5 covers it in the install matrix, and seam step 3 ran it here.

- Mutation check, one mutant per fresh copy of `npm/`, running `node --test spec/launcher.test.js spec/cli.test.js` (control: 33 of 33 pass):
  - M1: `lib/launcher.js` adds `serve` when there are no arguments → both new tests fail, and nothing else does (31 pass, 2 fail). Before this change no test caught a default subcommand.
  - M2: `undefined` instead of `[]` → the launcher test fails; the entry-point test passes, because Node spawns with no arguments either way.
  - M3: `[""]` instead of `[]` → the launcher test fails. The entry-point test passes: the fake prints `fake:` followed by `"$*"`, the same line for no argument and for one empty argument. The launcher test's `deepEqual(args, [])` covers this case.
  - M4: `start()` returns `code: 0` → both new tests fail, with 5 existing ones.
  - M5: `bin/specwave.js` adds `serve` to an empty `process.argv.slice(2)` → only the entry-point test fails (32 pass, 1 fail). The launcher test calls `run()` and never sees the entry point.
  - M6: `bin/specwave.js` always exits 0 → the entry-point test fails, with 2 existing ones.
  - The binary half, through `go test -overlay` (worktree untouched): usage written to stdout (G1) and `exitOK` for no arguments (G2) each fail `TestRunDispatch/no_command` (`stderr "" does not contain "Usage: specwave"`, `exit = 0, want 2`). The control passes.
- Seam (`qa3/seam.sh`). Setup: the worktree's binary, built with `go build -trimpath -X main.version=0.1.0`, sits in a scratch cache (`XDG_CACHE_HOME/specwave/0.1.0/specwave`). A scratch copy of the package pins it in `checksums.json`, and its `bin/specwave.js` runs under `env -i` from a scratch project dir. `SPECWAVE_RELEASE_BASE_URL` points at a closed loopback port, so no download could leave the machine.
  1. No arguments → exit 2, stdout empty, stderr first line `Usage: specwave <command> [flags]`; the usage lists `serve` and `demo`; no `.specwave/` is created.
  2. `version` → exit 0, `specwave 0.1.0 (commit none, built unknown, go1.27.4 darwin/arm64)`.
  3. `serve --port 0 --detach --quiet --open=false` → exit 0 on port 55857; `GET /healthz` 200, `GET /` 200.
  4. `stop` → exit 0, `server.json` removed, the port closed. No process left; `lsof -i :4777` empty before and after; the real `~/.cache/specwave` absent before and after.
- Not added: a bare-call step in `scripts/npm-install-test.sh` (release assets, install matrix). The launcher test, the entry-point test, `TestRunDispatch` and the seam run cover the path, and the script belongs to the release engineer.
- Follow-up (not blocking, for stage 5 or the docs-keeper): already on `origin/main`, not from this change, the paragraph this change extends in TRD §4.1 (line 144) cites ADR-047 for the npm launcher's checksum exit 1. That ADR is ADR-046; ADR-047 is the `openspec --version` clarification.
