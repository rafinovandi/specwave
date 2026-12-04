# Tasks

## 1. Risk and gates

- Risk level: **moderate**. This is an ordinary behaviour change in one package (`internal/doctor`). Only the text of one remediation changes, and no hook path, response, projector, schema, or concurrency is touched. It is a security follow-up and `cli-diagnostics` is marked **SEC** in ROADMAP.md, so stage 5 adds `specwave-security-reviewer` to the moderate gate. That adds a gate and skips none.
- Owner per stage: stage 1 is `specwave-go-backend` (`internal/doctor/checks.go`, `internal/doctor/checks_test.go`). Stage 4 (CLI seam) is `specwave-qa-engineer`. The Documentation group is `specwave-docs-keeper`. Stage 5 is `specwave-qa-engineer` and `specwave-security-reviewer`.
- Stages skipped:
  - Stage 2 (contract check): the change reads no harness payload and no OpenSpec output.
  - Stage 3 (golden sessions, parity, load, fail-open): no projection, reducer, hook path, or correlation change. Stage 1 owns the tests.
  - Browser e2e: no browser surface. Stage 4 runs as a CLI seam check only.
  - NFR-01 load test: the hook endpoint is not touched.
- Skills: `specwave-invariants` (all roles). `golang-patterns`, `golang-testing`, and `golang-pro` for stage 1 if loaded in the session (the brief says so if they are not). `specwave-hook-contract`, `specwave-event-model`, `specwave-openspec-contract`, and `specwave-design-system` do not apply.
- Preflight (2026-12-03, propose):
  - Worktree `.claude/worktrees/fix-doctor-remove-quoting` on branch `change/fix-doctor-remove-quoting` from `origin/main` 25226ea.
  - `add-cli-diagnostics` is archived (2026-12-03, #36).
  - `GOTOOLCHAIN=go1.27.4 go version` gives `go1.27.4 darwin/arm64`; `openspec --version` gives 2.2.0.
  - `lsof -i :4777` shows the port free.
  - `sh`, `dash`, `bash`, and `zsh` are present. fish, `pwsh`, and `powershell` are absent on this machine.
  - The scratch dir is the session scratchpad `wf6-fix-doctor-remove-quoting/`.
  - `openspec validate fix-doctor-remove-quoting --strict` passes (task 1.1).

- [x] 1.1 Write proposal, design, the `cli-diagnostics` delta, this file, and the ROADMAP.md "Post-v0.1 fixes" row; verify `openspec validate fix-doctor-remove-quoting --strict` passes (a first run warned that the requirement text was over 500 characters; the name-free forms moved into scenarios) and the five design diagrams render with `@mermaid-js/mermaid-cli` (exit 0 each)
  - Evidence (2026-12-03): `openspec validate fix-doctor-remove-quoting --strict` printed "Change 'fix-doctor-remove-quoting' is valid". `mmdc` 11.15.0 from the local npm cache rendered all five diagrams with exit 0 and no error text in the SVGs.
- [x] 1.2 Rerun preflight at apply start (`git status --short --branch`, `lsof -i :4777`, `go version`, `openspec validate --strict`); verify by adding the result under this group
  - Evidence (2026-12-03, apply, stage 1): `git status --short --branch` gave `## change/fix-doctor-remove-quoting...origin/main [ahead 1]` and no changes; `lsof -i :4777` printed nothing (exit 1, port free); `GOTOOLCHAIN=go1.27.4 go version` gave `go1.27.4 darwin/arm64`; `openspec validate fix-doctor-remove-quoting --strict` printed "Change 'fix-doctor-remove-quoting' is valid". `sh`, `dash`, `bash`, `zsh` present; fish, `pwsh`, `powershell` absent.

## 2. Remove fix allowlist (`specwave-go-backend`)

- [x] 2.1 Add `printableName(rel string) bool` in `internal/doctor/checks.go`. It returns false for an empty `rel` or one starting with `-`, otherwise true only if every rune is in `A-Z a-z 0-9 . _ - /`, the space, or `\` when `goos == "windows"`. Use a rune switch with no regular expression (design D1 to D4). Verify with a table test `TestPrintableName` covering each allowed class, backslash on POSIX, `'`, `"`, U+2018 to U+201B, U+201C to U+201E, `%`, `!`, `$`, a backtick, `[`, `]`, `;`, `*`, `~`, `+`, a non-ASCII letter, a control character, U+202E, a leading `-`, and the empty string, on both `linux` and `windows`.
  - Evidence (2026-12-03): `printableName` added in `internal/doctor/checks.go` as a rune switch (no regular expression). `TestPrintableName` runs 36 shared cases on `linux`, `darwin`, and `windows` (each class, `'`, `"`, U+2018 to U+201E, `%`, `!`, `$`, backtick, `[`, `]`, `;`, `*`, `~`, `+`, `é`, U+00A0, U+FF0F, a control character, tab, newline, U+202E, an invalid UTF-8 byte, leading `-`, empty) plus 7 separator cases (`\` refused on linux and darwin, accepted on windows). Passes.
- [x] 2.2 Make `removeFix` and `removeDirFix` return their existing name-free fix (`find .specwave ! -type d ! -type f -exec rm -f {} +` / `dir /AL /S .specwave`, and `inspectFix` for directories) when `printableName` fails. Remove the `oneLine(rel) != rel` and `windowsUnquotable` tests and the `windowsUnquotable` constant. Reduce `shellQuote` to "bare without a space, single-quoted with one", with no `'\''` replacement, and drop `plainArg` or narrow it to the allowlist. Update the doc comments to describe the allowlist. Verify `grep -n "windowsUnquotable\|'\\\\''" internal/doctor/checks.go` prints nothing, and that `go vet ./internal/doctor/` is clean.
  - Evidence (2026-12-03): `removeFix` and `removeDirFix` call `printableName` first and return the name-free fix otherwise; the `oneLine(rel) != rel` and `windowsUnquotable` tests, the `windowsUnquotable` constant, and `plainArg` are gone; `shellQuote` is "bare without a space, single-quoted with one". `grep -n "windowsUnquotable\|'\\\\''" internal/doctor/checks.go` printed nothing (exit 1); `GOTOOLCHAIN=go1.27.4 go vet ./internal/doctor/` clean.
- [x] 2.3 Update `TestRemoveFix` (goos switch as now) so every case states the expected fix:
  - linux: `.specwave/x\'`, `.specwave/a\\b`, `.specwave/it's`, and `.specwave/a"b` give the `find` fix.
  - linux: `.specwave/a b` still gives `rm -f '.specwave/a b'`.
  - linux: `.specwave/a;echo x;#` and `-x` give the `find` fix (the old `rm -f '-x'` case changes, design D3).
  - windows: `.specwave\a“b”` (U+201C/U+201D), `.specwave\a„b` (U+201E), and `.specwave\a‘b’` (U+2018/U+2019), with `dir` both true and false, give `dir /AL /S .specwave`.
  - windows: `.specwave\a b` gives `del ".specwave\a b"`.
  - The existing `%`, `!`, `$`, backtick, `[]`, and U+202E cases stay.
  - Add the same name classes to `TestRefusedFix` for directories (`ls -laR .specwave` / `dir /AL /S .specwave`).
  - Verify with `GOTOOLCHAIN=go1.27.4 go test -race -run 'TestRemoveFix|TestRefusedFix|TestPrintableName' ./internal/doctor/`.
  - Evidence (2026-12-03): `TestRemoveFix` has 36 cases, each with its expected fix, and also asserts that the fix is name-free exactly when `printableName` fails. Linux `x\'`, `a\b`, `a\\b` (one and two backslashes), `it's`, `a"b`, `a;echo x;#`, `-x`, empty, `café`, U+201C/U+201D, and `+` give the `find` fix; `a b` gives `rm -f '.specwave/a b'`. Windows U+201C/U+201D, U+201E, U+2018/U+2019 (each with `dir` true and false), U+201A/U+201B, `'`, and leading `-` give `dir /AL /S .specwave`; `.specwave\a b` gives `del ".specwave\a b"` (and `rmdir` with `dir`). The `%`, `!`, `$`, backtick, `[]`, and U+202E cases stay. One existing case changed beyond the list above: `.specwave\a & echo x` on Windows used to give `del ".specwave\a & echo x"` and now gives `dir /AL /S .specwave`, because `&` is off the allowlist (as the delta requirement says). `TestRefusedFix` gains 15 rows (backslash, `'`, `"`, `$`, backtick, `é`, leading `-` directories → `ls -laR .specwave`; a `'` file → `find`; Windows typographic quotes and `é` → `dir /AL /S .specwave`; `.specwave\a b` → `rmdir /S ".specwave\a b"`). `GOTOOLCHAIN=go1.27.4 go test -race -count=1 -run 'TestRemoveFix|TestRefusedFix|TestPrintableName' ./internal/doctor/` gave `ok`.
- [x] 2.4 Extend `TestModesHostileName` with names holding a backslash, a backslash before a quote (`x\'`), and a double quote. Each must give the name-free fix, and running that fix in `sh` must remove the link and nothing else. Also parse the fix with every shell found on `PATH` among `sh`, `dash`, `bash`, `zsh`, and `fish`, skipping absent ones. For an allowlisted name such as `a b`, each shell must yield exactly `rm`, `-f`, `<rel>`. Verify with `GOTOOLCHAIN=go1.27.4 go test -race -run TestModesHostileName -v ./internal/doctor/` and record which shells ran.
  - Evidence (2026-12-03): `TestModesHostileName` adds `g\`, `h\'`, `i\\j`, `k"l`, U+201C/U+201D, and the allowlisted `a b` and `plain-name_1.x`. Every name off the allowlist (the six old names included) must give exactly the `find` fix with no part of the name. Allowlisted names are parsed with `printf '<%s>\n' <fix>` in every shell found (`posixShells`: `sh -c`, `dash -c`, `bash --norc --noprofile -c`, `zsh -f -c`, `fish --no-config -c`), and each must yield exactly `rm`, `-f`, `<rel>`. Every fix then runs in `sh` and must remove the link, leave its target alone, and run nothing injected. `GOTOOLCHAIN=go1.27.4 go test -race -count=1 -run TestModesHostileName -v ./internal/doctor/` passed all 13 subtests and logged `shells: sh dash bash zsh`. fish is absent on this machine, so the fish parse was skipped. The security reviewer or CI should rerun it where fish is installed.

## 3. Tests (`specwave-go-backend`, TEST SCOPE moderate)

- [x] 3.1 Run `GOTOOLCHAIN=go1.27.4 go vet ./...`, `GOTOOLCHAIN=go1.27.4 go test -race ./internal/doctor/...`, `GOTOOLCHAIN=go1.27.4 go test -race -run 'Doctor|Status|Diag' ./cmd/specwave`, and `GOTOOLCHAIN=go1.27.4 go test -race ./internal/archtest`; verify all pass and `gofmt -l internal/doctor` prints nothing. Record the counts in the Review group. No golden session, web test, fixture, or e2e spec is affected (`grep -rn doctor web/src` matches no imported module).
  - Evidence (2026-12-03): `GOTOOLCHAIN=go1.27.4 go vet ./...` clean; `gofmt -l internal/doctor cmd` printed nothing; `GOTOOLCHAIN=go1.27.4 go test -race -count=1 ./internal/doctor/... ./internal/archtest` gave `ok` for both (243 passing tests and subtests in `internal/doctor` with `-v`); `GOTOOLCHAIN=go1.27.4 go test -race -count=1 -run 'Doctor|Status|Diag' ./cmd/specwave` gave `ok` (35 passing with `-v`). No package outside `internal/doctor` asserts a fix string (`grep -rn -e "rm -f '" -e "ls -laR" -e "find .specwave" -e "dir /AL" cmd internal` outside `internal/doctor` matched nothing).
- [x] 3.2 Coverage: `GOTOOLCHAIN=go1.27.4 go test -cover ./internal/doctor/`; verify coverage does not drop below the value on `origin/main` for that package, and record both numbers
  - Evidence (2026-12-03): `GOTOOLCHAIN=go1.27.4 go test -cover ./internal/doctor/` gave 96.3% before the change (the branch at the proposal commit, whose Go code equals `origin/main`) and 96.4% after.
- [x] 3.3 Stage 3 QA (`specwave-qa-engineer`): run `go vet ./...`, `gofmt -l .`, `go test -race -count=1 -short ./...` without the heavy timing tests, and `make lint WEB_CHECKS=0`, and mutation-check the new tests (revert the fix, then one mutation at a time, restore); verify everything passes except timing failures in packages this change does not touch that pass when rerun alone, and that every mutation turns a test red
  - Evidence (2026-12-03): all green apart from two load-induced timing failures in the untouched `internal/enrich/openspec`, which pass alone. M0 (the fix reverted) and M1 to M14 are all killed. Counts and commands are in the Review group (Stage 3 record). `npm/` is untouched, so the npm launcher tests were not run.
- [x] 3.4 Map every delta scenario to a test (Review group, Stage 3 record); verify each scenario's WHEN/THEN is asserted by a passing test
  - Earlier (2026-12-03): not ticked, because two scenarios said "the output does not contain that name" while doctor's reason line names the entry (finding F1).
  - Evidence (2026-12-03, loop round 1): the owner reworded both scenarios to "the remediation does not contain that name", the wording the last scenario and task 4.1 use; the reason text is unchanged (design non-goal, and the user needs the name to remove the link by hand). All seven scenarios now map to passing tests (table below). `openspec validate fix-doctor-remove-quoting --strict` gives `Change 'fix-doctor-remove-quoting' is valid`; `GOTOOLCHAIN=go1.27.4 go test -race -count=1 ./internal/doctor/... ./internal/archtest` gives `ok` for both, and `-run 'Doctor|Status|Diag' ./cmd/specwave` gives `ok`.

## 4. CLI seam check (`specwave-qa-engineer`)

- [x] 4.1 Build `dist/specwave` (`CGO_ENABLED=0 go build`). In a scratch project under the session scratchpad, create `.specwave/` with mode 0700 and, one at a time, symbolic links named `x\'`, `it's`, `a"b`, and `a b`. For each, run `specwave doctor` from that project. Verify the runtime-files line fails with `find .specwave ! -type d ! -type f -exec rm -f {} +` for the first three and `rm -f '.specwave/a b'` for the last, that the output never contains the hostile name inside a command, and that `sh -c "<fix>"` removes only the link. Start no server, use no port 4777, and do not touch the real `.specwave/`. Record "Windows seam not run: no Windows host; covered by `TestRemoveFix` windows cases".
  - Evidence (2026-12-03, stage 5, `specwave-qa-engineer`, on 326e9b5): the binary was built with `CGO_ENABLED=0 GOTOOLCHAIN=go1.27.4 go build -trimpath` into the session scratchpad (`wf6-fix-doctor-remove-quoting/stage5/bin/specwave`), not `dist/`, so the stage 5 snapshot stayed read-only.
    - As written (`stage5/seam-noserver.sh`): no server, a scratch project and `HOME`, and `SPECWAVE_PORT=0`.
      - Each of `x\'`, `it's`, and `a"b` gave `FAIL  runtime files: .specwave/<name> is a symbolic link, which the server refuses to use` and `fix: find .specwave ! -type d ! -type f -exec rm -f {} +`, with exit 1. No `fix:` line held the name.
      - `a b` gave `fix: rm -f '.specwave/a b'`, with exit 1.
      - Each time, `sh -c "<fix>"` removed only the link and left the target unchanged. doctor created nothing under `.specwave/`.
    - Exit-code check (`stage5/seam.sh`): a second scratch project ran `serve --port 0 --detach` on port 54762 (never 4777), with fake `claude` 2.1.333 and `openspec` 2.2.0 and a wired scratch `HOME`.
      - The baseline gave `all 6 checks passed`, exit 0.
      - The same four links, plus a U+201C/U+201D name and `.specwave/run/a b`, each gave `1 of 6 checks failed`, exit 1, and the expected fix. The last one gave `rm -f '.specwave/run/a b'`.
      - `printf '<%s>\n' <fix>` gave exactly `<rm> <-f> <rel>` in sh, dash, bash, zsh, and ksh. The run files survived the `find` fix, and doctor was back to exit 0 after each fix.
      - `specwave stop` stopped pid 2581, and the port was closed afterwards.
    - Windows seam not run: no Windows host; covered by `TestRemoveFix` windows cases and the stage 5 overlay probe (a) in 6.1.

## 5. Documentation (`specwave-docs-keeper`)

- [x] 5.1 `docs/TRD.md` §7.1, `specwave doctor` row: replace "prints it relative to the project and shell-quoted" with the allowlist rule and the name-free fallback; verify with `git diff docs/TRD.md`
- [x] 5.2 `docs/ARCHITECTURE.md` §15, failure-modes row "Dashboard shows nothing": reword "prints it relative to the project and shell-quoted, since a cloned repository can choose those names" the same way. Keep the note that the Windows fixes are cmd.exe commands. Verify with `git diff docs/ARCHITECTURE.md`, and that TRD §7.1 and ARCHITECTURE §15 say the same thing.
- [x] 5.3 Run the docs-keeper sweep over `docs/`, `README.md`, `CLAUDE.md`, and `.claude/skills/specwave-*/SKILL.md` for "shell-quoted", "quoted", and "remediation" near `doctor`; verify its report lists each file as amended or "no drift" (the proposal claims README, CLAUDE.md, RESEARCH, LOGO, CONFIG, and skills need no change)
- [x] 5.4 Verify `git diff --stat origin/main -- assets/logo docs/LOGO.md` is empty
  - Evidence (2026-12-03, docs sweep): `docs/TRD.md` §7.1 and `docs/ARCHITECTURE.md` §15 amended with the same allowlist rule; README line 92, CLAUDE.md, `skills/specwave/SKILL.md`, `.claude/skills/specwave-*`, `docs/CONFIG.md`, RESEARCH: no drift (no mention of doctor quoting); ROADMAP row matches (go-backend, depends on 32); no ADR or risk added; `git diff --stat origin/main -- assets/logo docs/LOGO.md` is empty.

## 6. Review

- [x] 6.1 Stage 5 gate (moderate + security follow-up): `specwave-qa-engineer` (acceptance against the seven delta scenarios, test evidence) and `specwave-security-reviewer` (SEC-05 remediation text, no escaping path left, fish and PowerShell reasoning, `CGO_ENABLED=0`, no new dependency) on one stable snapshot; verify both return ship and the reviewer ends with `VERDICT: pass`
  - Stage 5 QA (`specwave-qa-engineer`, 2026-12-03, `GOTOOLCHAIN=go1.27.4`): verdict **ship**.
    - Not ticked, because this task also needs `specwave-security-reviewer` to return ship with `VERDICT: pass`.
    - Snapshot 326e9b5 with a clean worktree. The SHA-256 of `checks.go`, `checks_test.go`, `modes.go`, the delta spec, TRD, and ARCHITECTURE was the same at the start and the end of the gate.
  - TEST SCOPE rerun (moderate):
    - `openspec validate fix-doctor-remove-quoting --strict`: valid.
    - `go vet ./...`: exit 0, no output. `gofmt -l .`: empty.
    - `go test -race -count=1 -v ./internal/doctor/...`: `ok`, with 243 PASS, 0 FAIL, and 0 SKIP. That includes `TestRemoveFix` 1+36, `TestRefusedFix` 1+29, `TestPrintableName` 1+115, and `TestModesHostileName` 1+13, which logged `shells: sh dash bash zsh`.
    - `go test -race -count=1 ./internal/archtest`: `ok`.
    - `go test -race -count=1 -v -run 'Doctor|Status|Diag' ./cmd/specwave`: `ok`, with 35 PASS and 0 FAIL.
    - `make lint WEB_CHECKS=0`: exit 0 (`licensecheck: 1 module passes the licence policy`).
    - Coverage: 96.4%, with `removeFix`, `printableName`, `removeDirFix`, `inspectFix`, `refusedFix`, and `shellQuote` at 100%.
    - Not run: web tests, parity, NFR-01 load, and forwarder latency. No web module, golden session, or hook path changed.
  - Probes through `go test -overlay` (scratch test files in `stage5/`; nothing was written to the worktree):
    - (a) Scenario "Typographic quote in a name on Windows", end to end. With `goos` set to `windows`, a real symbolic link named with each of U+2018 to U+201E, with both a file and a directory target, gave `Modes` FAIL, a fix of exactly `dir /AL /S .specwave` without the name, and `ExitCode` 1 through `Run`. All 14 passed.
    - (b) `printableName`, checked against every Unicode scalar value, accepts exactly 67 runes on linux and darwin (`A-Z a-z 0-9 . _ - /` and the space) and 68 on windows (plus `\`).
    - (c) 400 allowlisted names parse as exactly `rm`, `-f`, `<name>` in sh, dash, bash, zsh, and ksh. The set is 12 edge cases (leading, trailing, and double spaces, `--x`, `..a`, nested spaces) plus 388 seeded random names.
    - (d) The fixes for the fixed runtime paths are byte-identical to `origin/main` (132 lines; design goal 3). The paths are `.specwave`, `run`, and the four run files, each as a file, a link to a directory, a directory, and a foreign-owned entry, on linux, darwin, and windows.
  - Mutations:
    - Stage 3's M0 to M14 are reused. Since bf518a1, only `checks_test.go` changed (literals became `\u` escapes with the same values), and `checks.go` is unchanged.
    - Overlay spot checks: allowing the typographic quotes on Windows fails 33 subtests, allowing `\` everywhere fails 7, and allowing a leading `-` fails 10. None survived.
  - Scan: no secret-shaped literal in any added line. No invisible or bidi character in any added line, and the changed Go files are ASCII only.
  - Scenario acceptance, 7 of 7:
    - Hooks not wired: `TestDoctorHooksNotWired`, `TestHooks`.
    - Port owned by another process: `TestDoctorPortOwnedByOther`, `TestPort`.
    - Refused entry with a plain name: task 4.1 `.specwave/run/a b` and `TestRemoveFix`. fish is absent here, so the fish half rests on fish's quoting rule: `\'` and `\\` are the only escapes inside single quotes, and the allowlist admits neither.
    - Backslash or quote in a name on POSIX: task 4.1, `TestRemoveFix`, `TestModesHostileName`.
    - Typographic quote in a name on Windows: `TestRemoveFix`, `TestRefusedFix`, `TestPrintableName`, and probe (a). No Windows host.
    - Name starting with a dash: `TestRemoveFix` `-x`. The CLI cannot produce such a path, since a project-relative entry always starts with `.specwave`.
    - Refused directory with an unprintable name: `TestRefusedFix`, through `ServerHealth`.
  - Follow-ups (none blocking):
    - F2 stays open for the security reviewer. On Windows, `printableName` accepts `.specwave\run.` (a trailing dot) and `.specwave\run ` (a trailing space), giving for example `del ".specwave\run."`, which Win32 resolves to `.specwave\run`.
      - origin/main already had this, and Git for Windows refuses such paths on checkout.
      - Minimum fix, if wanted: on Windows, refuse a path element that ends in `.` or a space (`internal/doctor/checks.go:356`).
    - F6 still open: `internal/doctor/modes.go:30` still says "a fix that names one quotes it".
    - F4 still open: fish and PowerShell never ran. CI runs `internal/doctor` on ubuntu only. `pwsh`, which is MIT-licensed and preinstalled on GitHub runners, could parse the Windows fix when present.
    - Docs nit: `README.md:108` says `rm -f '<path>'` "relative to the project and quoted". It is still accurate, since the name-free fix is "for a name that cannot be printed safely". But the docs sweep evidence under 5.4 says README has no mention of doctor quoting.
  - Stage 5 security review (`specwave-security-reviewer`, 2026-12-03): returned **ship** with `VERDICT: pass` on the same snapshot, reported to the workflow. F2 probe (`secgate/main.go` in the session scratchpad, rerun at finalize with `GOTOOLCHAIN=go1.27.4 go run`): `.specwave\run\hash_key.` and `.specwave\...` were already named on origin/main and still are; only a trailing-space element (`.specwave\x `) is newly named on Windows (origin/main's `oneLine` trimmed it). Accepted as residual risk: the effect stays inside `.specwave\`, the sibling is an entry the walk already accepted, and Git for Windows refuses such names on checkout. Follow-ups, not blocking: F2 (refuse a Windows path element ending in `.` or a space), F4 (no fish or PowerShell parse in CI), F6 (`internal/doctor/modes.go` comment "a fix that names one quotes it").
  - Finalize rerun (2026-12-03, `GOTOOLCHAIN=go1.27.4`): `go vet ./...` exit 0; `gofmt -l .` empty; `go test -race -count=1 -cover ./internal/doctor/... ./internal/archtest`: `ok` (doctor 96.4%, archtest 96.7%); `go test -race -count=1 -run 'Doctor|Status|Diag' ./cmd/specwave`: `ok`; `openspec validate fix-doctor-remove-quoting --strict`: `Change 'fix-doctor-remove-quoting' is valid`. Secret-shaped and non-ASCII scan of every added line of `git diff origin/main...HEAD`: no match.
- [x] 6.2 Record each loop round (findings, owning role, what was rerun or reused); verify one line per round, or "no loop"
  - Loop round 1 (2026-12-03): F1 (spec wording), owner `specwave-go-backend`; reworded the two delta scenarios in `specs/cli-diagnostics/spec.md` to "the remediation does not contain that name" (no Go change); reran `openspec validate --strict`, `go test -race -count=1 ./internal/doctor/... ./internal/archtest` and `-run 'Doctor|Status|Diag' ./cmd/specwave` (all `ok`); reused the stage 3 mutation and full-suite results, since no code changed.
  - Round 2 (stage 5 follow-up, 2026-12-03): F2 and F6, owner `specwave-go-backend`. F2: on Windows `printableName` now refuses a path whose part (between `\` or `/`) ends in a space or a dot, so `.specwave\x ` and `.specwave\x.` (and `..` parts) get `dir /AL /S .specwave` instead of a `del`/`rmdir` that Win32 resolves to the neighbour; POSIX unchanged. New cases in `TestRemoveFix` (12), `TestRefusedFix` (5), `TestPrintableName` (11), and the delta scenario "Trailing space or dot in a name on Windows" (design D2a, TRD §7.1, ARCHITECTURE §15 updated). With the check reverted once, 18 subtests fail (`TestRemoveFix` 8, `TestRefusedFix` 4, `TestPrintableName` 6); restored, all pass. F6: the `Modes` doc comment in `internal/doctor/modes.go` now states the allowlist rule. Reran `openspec validate fix-doctor-remove-quoting --strict` (valid), `go vet ./...` (exit 0), `gofmt -l .` (empty), `go test -race -count=1 -cover ./internal/doctor/... ./internal/archtest` (`ok`, doctor 96.4%, 271 PASS 0 FAIL in `-v`), `go test -race -count=1 -run 'Doctor|Diag|Status' ./cmd/specwave` (`ok`). F4 (no fish or PowerShell parse) stays open, not blocking.
- [x] 6.3 Write `fix-doctor-remove-quoting-commit.txt` and `PR-<nn>-fix-doctor-remove-quoting.md` in the session scratchpad and show both raw; verify nothing is pushed or merged before the user says so
  - Evidence (2026-12-03): written as `fix-doctor-remove-quoting-commit.txt` and `PR-fix-doctor-remove-quoting.md` in the session scratchpad (PR number not yet known); the commit was amended with the message file; nothing pushed, no PR opened, nothing merged.
- [x] 6.4 Final-state security review (2026-12-04): fix-doctor-remove-quoting: security-reviewer on the final state in origin/main (2026-12-04): no blocking finding; follow-ups (reason line shows the raw name — taken up by change fix-doctor-reason-line; README.md:110 says "quoted"; fish/PowerShell never run by tests — taken up by test-doctor-fix-shell-parse). VERDICT: pass.
- [x] Archive docs sweep (2026-12-04, archive-batch6): docs/, README.md, npm/README.md, CLAUDE.md, `.claude/skills/specwave-*`, and `skills/specwave` checked against main. TRD §7.1 and ARCHITECTURE §15 already carry the allowlist rule; `skills/specwave/SKILL.md:16` amended (the fix belongs to the sibling change fix-npx-bare-docs, which this batch archives); no other drift. README.md:110 still says "quoted" and is left to change fix-doctor-reason-line. Logo files untouched.
- [x] Archive cleanup (2026-12-04): the worktree `.claude/worktrees/fix-doctor-remove-quoting` and its local branch were already removed after the merge (#64); `git worktree list` shows neither. Nothing started a server (`lsof -i :4777` empty). Left: the worktrees of other in-flight changes (fix-doctor-reason-line, fix-forwarder-zombie-pid, fix-npm-cache-mode-ci-order, fix-pause-resume-retry, harden-dashboard-client, test-doctor-fix-shell-parse), which are not this change's.

- Stage 3 record (`specwave-qa-engineer`, 2026-12-03, `GOTOOLCHAIN=go1.27.4`, on `bf518a1` plus the stage 3 edit to `internal/doctor/checks_test.go`):
  - `go vet ./...` is clean and `gofmt -l .` prints nothing. `make lint WEB_CHECKS=0` exits 0 (`licensecheck: 1 module passes the licence policy`, and the npm pins match `bin/checksums.txt`).
  - Full suite: `go test -race -count=1 -short -skip '^(TestHostileInputLinear|TestHostileEventLinear|TestFsyncTimeBound_NFR06|TestFsyncCountBound_NFR06|TestFsyncSustained200PerSecond_NFR06|TestRealClockFlush|TestPowerShellLauncherTiming)$' -json ./...` (1:35 wall, load average about 12).
    - Packages: 26 ok, 1 failed, and 1 without test files (`internal/adapter/codex`).
    - Top-level tests: 1,099 pass, 17 are skipped (the `-short` heavy set), and 2 fail. All 3,377 subtests pass.
    - The two failures are `TestExecRunnerTimeoutLeavesNoProcess_FR22` and `TestExecRunnerTimeoutKillsChild_FR22` in `internal/enrich/openspec` ("the fake binary wrote 0 pids" under load). This change does not touch that package, and rerun alone with `-race -count=1` both pass (`ok`, 1.5 s).
  - `go test -race -count=1 -v ./internal/doctor/`: 243 tests and subtests pass and none fail, both before and after the stage 3 edit, with the same subtest names. `TestModesHostileName` logged `shells: sh dash bash zsh` (fish is absent).
  - Stage 3 edit (test source only): `TestPrintableName` held two invisible literal characters.
    - A literal U+202E (right-to-left override). It was the only one in any Go file in the repository.
    - A literal U+00A0 that displays as `{"a b", false}`, which reads as if the plain space were refused (design D2 allows it).
    - Both, and the other non-ASCII inputs in that table, are now `\u` escapes with a comment. The values, and so the subtest names, are unchanged.
  - Mutations: each one was applied to `internal/doctor/checks.go` from a backup and run without `-race` on `TestRemoveFix|TestRefusedFix|TestPrintableName|TestModesHostileName`. The file was then restored and checked by SHA-256. None survived:
    - M0, the fix reverted (`checks.go` from `origin/main`, plus a temporary test-only `printableName` that returns the old predicate so the tests compile): 106 subtests fail (`TestRemoveFix` 21, `TestRefusedFix` 14, `TestPrintableName` 71). `TestModesHostileName` stays green on this machine, because the old `'\''` quoting parses correctly in sh, dash, bash, and zsh, and fish, where it breaks, is absent. The explicit expectations in `TestRemoveFix` and `TestPrintableName` are what catch the fish and PowerShell cases.
    - M1, `\` allowed on every OS: 7 fail (`TestRemoveFix`, `TestRefusedFix`, `TestPrintableName`, `TestModesHostileName`).
    - M2, `'` allowed: 8 fail. M11, `"` allowed: 6 fail. M14, `+` allowed: 4 fail.
    - M3, U+2018 to U+201E allowed: 33 fail. M5, any non-ASCII rune allowed: 54 fail.
    - M4, leading `-` allowed: 10 fail. M10, empty name allowed: 4 fail. M6, space refused: 11 fail.
    - M7, `removeFix` skips the allowlist on Windows: 17 fail. M13, the same on POSIX: 24 fail. M8, `removeDirFix` skips it: 14 fail (`TestRefusedFix`).
    - M9, `shellQuote` never quotes: 5 fail. M12, `shellQuote` uses double quotes: 4 fail.
  - CLI evidence for F1:
    - Setup: a scratch project, the built binary, `SPECWAVE_PORT=0`, and a scratch `HOME`. No server was started and port 4777 was not touched.
    - A symbolic link `.specwave/it's` gives `FAIL  runtime files: .specwave/it's is a symbolic link, which the server refuses to use` and `fix: find .specwave ! -type d ! -type f -exec rm -f {} +`, with exit 1.
    - Task 4.1 is still open; this run used one name only.

  | Scenario (cli-diagnostics) | Tests | Result |
  |---|---|---|
  | Hooks not wired | `TestDoctorHooksNotWired` (CLI, exit 1), `TestHooks` | pass (unchanged) |
  | Port owned by another process | `TestDoctorPortOwnedByOther` (CLI), `TestPort` | pass (unchanged) |
  | Refused entry with a plain name | `TestRemoveFix` `linux .specwave/run/a b` → `rm -f '.specwave/run/a b'`; `TestModesHostileName/"a b"` (a real link: `Modes` fails, the fix parses as exactly `rm`, `-f`, `.specwave/a b` in sh, dash, bash, and zsh, and running it removes only the link); exit 1 for a failed check: `TestRunAndExitCode`, `TestDoctorRefusedRuntimeEntry` | pass; the fish parse was skipped (fish absent) |
  | Backslash or quote in a name on POSIX | `TestRemoveFix` linux `x\'`, `a\b`, `a\\b`, `it's`, `a"b` → the `find` fix; `TestModesHostileName` `g\`, `h\'`, `i\\j`, `k"l`, `b' ; touch INJECTED ; '` (exactly the `find` fix with no part of the name, and running it removes only the link); `TestRefusedFix` `.specwave/it's` file → `find` | pass ("the remediation does not contain that name", reworded in loop round 1; before that the "output" wording failed on the reason line, F1) |
  | Typographic quote in a name on Windows | `TestRemoveFix` windows U+201C/U+201D, U+201E, U+2018/U+2019 (each with `dir` true and false), U+201A/U+201B → `dir /AL /S .specwave`; `TestPrintableName` windows U+2018 to U+201E → false; `TestRefusedFix` windows typographic rows | pass (goos switch, no Windows host; wording fixed with F1 in loop round 1) |
  | Name starting with a dash | `TestRemoveFix` `linux -x` → `find`, `windows -x` → `dir /AL /S .specwave`; `TestRefusedFix` `linux -x` directory → `ls -laR .specwave`; `TestPrintableName` `-x`, `-`, `-\x` → false | pass |
  | Refused directory with an unprintable name | `TestRefusedFix` (through `ServerHealth`) linux `$x`, a backtick, `café`, U+009B → `ls -laR .specwave`; windows `$(x)`, `café`, typographic quotes → `dir /AL /S .specwave` | pass |

  - Findings:
    - F1 (blocker, spec text): the two scenarios marked above say "the output does not contain that name".
      - The runtime-files reason has named the entry since `add-cli-diagnostics` (`rel(path)` in `Modes`). The user needs that name to find the link by hand after the Windows `dir /AL /S .specwave` fix.
      - The remediation lines are name-free and pass.
      - Two ways out: say "the remediation does not contain that name", as the last scenario ("it does not contain that path") and task 4.1 do, or stop naming the entry in the reason. This needs an owner decision, so stage 3 did not reword it.
      - Fixed in loop round 1 (owner `specwave-go-backend`): both scenarios now say "the remediation does not contain that name"; the reason still names the entry.
    - F2 (residual risk, for the stage 5 security review): on Windows, Win32 path normalization drops a trailing `.` or space from a path element.
      - So an allowlisted name such as `.specwave\run.` gets `del ".specwave\run."`, which acts on the sibling `.specwave\run`.
      - Limits: Git for Windows refuses such paths by default (`core.protectNTFS`). `WalkDir` visits the sibling first, so it is a real file or directory the walk accepted. `del` asks before deleting a directory's files, and the effect stays inside `.specwave\`.
      - Refusing a Windows path element that ends in `.` or a space would close it. The delta's "only when" wording already allows that.
    - F3 (fixed in stage 3): the literal U+202E and U+00A0 in `TestPrintableName`, described above.
    - F4 (evidence gap): fish, `pwsh`, and `powershell` are absent here.
      - CI cannot install fish, which is GPL-2.0; ADR-040 allows only GPL tools preinstalled on the runner. So the fish parse in `TestModesHostileName` stays unexecuted.
      - The fish and PowerShell claims rest on their documented quoting rules and on the explicit `TestRemoveFix` and `TestPrintableName` expectations.
    - F5 (open, not stage 3): the Documentation group is not done. `docs/TRD.md` §7.1 and `docs/ARCHITECTURE.md` §15 still say "shell-quoted".
    - F6 (nit, owner): the `Modes` doc comment in `internal/doctor/modes.go` still says "a fix that names one quotes it". With the allowlist, a fix names an entry only when `printableName` accepts it.

## Workflow follow-up

- Archive: docs-keeper sweep against the final state, then `openspec validate fix-doctor-remove-quoting --strict` and `openspec archive fix-doctor-remove-quoting`. Check that the `cli-diagnostics` main spec keeps its Purpose, and mark the ROADMAP.md "Post-v0.1 fixes" row as archived with the date and PR.
- SEC: archive only after `specwave-security-reviewer` returned `VERDICT: pass` on the final state.
- Cleanup: remove this change's worktree (clean, merged), its local branch, the scratch project, and the scratch build output. Keep the PR body and commit message. Verify with `git worktree list` and `lsof -i :4777`.
