# Tasks

## 1. Risk and gates

- **Risk level: high.**
  - The change edits `hooks/hooks.json` and `hooks/hooks.command.json`, which run the plugin launchers (supply chain, SEC-05), and adds a command whose stdout Claude Code would read as context.
  - The ROADMAP row is marked **SEC**.
  - The hook endpoint, hook responses, projector, schema, store, pipeline, and the binary do not change.
- **Owner per stage:**
  - Stage 1: `specwave-harness-adapter` (`hooks/`, `internal/adapter/claudecode/plugin/`).
  - Stage 2: `specwave-harness-adapter`, contract check of the `once` and `async` fields.
  - Stage 4: `specwave-qa-engineer` (launcher seam).
  - Documentation group: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- **Stages skipped:**
  - Stage 3 correlation fan-out and fake-harness approval suite: no projection, reducer, correlation, or approval change. Stage 3 itself ran on 2026-12-10 for TEST SCOPE high, the start command's fail-open checks, and its concurrency with `SessionStart` (evidence at the end of group 3); the golden parity tests ran there unchanged in both languages.
  - NFR-01 load test: the HTTP hook path and the server are unchanged. Run anyway at stage 3: pass.
  - Fail-open checks for server down, malformed JSON, and a full queue run unchanged in `go test ./...`.
  - Browser e2e: no browser surface.
- **Skills:**
  - `specwave-invariants` for all roles.
  - `specwave-hook-contract` for stages 1, 2 and 5.
  - `golang-testing` for the plugin tests, if loaded in the session (the brief says so if it is not).
  - `specwave-event-model`, `specwave-openspec-contract` and `specwave-design-system` do not apply.
- **Parallel work:**
  - `harden-dashboard-client` (row 45) and `speed-up-browser-checks` (row 51) are unarchived but edit `web/` and CI only.
  - `fix-security-nits` (row 53) is merged and awaits archive; it touches `cmd/` and `internal/doctor/`.
- **Preflight (2026-12-10, propose):**
  - Worktree `.claude/worktrees/start-server-on-first-prompt` on branch `change/start-server-on-first-prompt` at 1152685 (#86), equal to `origin/main`.
  - `GOTOOLCHAIN=go1.27.4 go version` gives go1.27.4 darwin/arm64. `openspec --version` gives 2.3.0. Claude Code is 2.1.336.
  - **Port 4777 is busy.** It is held by the user's own `specwave serve` for another project (pid 74872). Never stop it; every run uses `--port 0` or the plugin test sandbox.
  - Scratch dir: the session scratchpad `start-server-on-first-prompt/`. No run uses the real `.specwave/`, `~/.cache/specwave/`, or `~/.claude/`.

- [x] 1.1 Write the proposal, design, the `plugin-packaging` delta, this file, and the ROADMAP.md "Post-v0.1 fixes" row 54. Verify:
  - `openspec validate start-server-on-first-prompt --strict` passes;
  - every requirement text is at most 500 characters;
  - the six design diagrams render with `@mermaid-js/mermaid-cli`.
  - Evidence (2026-12-10, propose): `openspec validate start-server-on-first-prompt --strict` printed "Change 'start-server-on-first-prompt' is valid" (openspec 2.3.0). "Event coverage" is 476 characters; "Server started on the first prompt" is under 500; "Fail-open launcher" is unchanged. `@mermaid-js/mermaid-cli` rendered all six diagrams with exit 0. ROADMAP row 54 added.
- [x] 1.2 Record the user's scope decision of 2026-12-10 and verify the answer appears in this group and, at task 4.3, in ADR-075's status column. The decision: option "D + akui di FR-06". It adds the first-prompt start hook and corrects FR-06 to allow the harness's non-blocking notice, keeping HTTP hooks for NFR-01.
  - Answer recorded (2026-12-10, propose, AskUserQuestion): "D + akui di FR-06 (Recommended)". The ADR-075 status column is filled at task 4.3 (checked at finalize: "Accepted 2026-12-10 by user decision (answer: D + akui di FR-06)").
- [x] 1.3 Rerun preflight at apply start and verify by adding the result under this group:
  - `git status --short --branch`;
  - `git log --oneline origin/main -3`;
  - `lsof -i :4777`, noting the holder and never stopping it;
  - `go version`;
  - `openspec validate start-server-on-first-prompt --strict`;
  - baseline `go test -count=1 ./internal/adapter/claudecode/plugin/`.
  - Evidence (2026-12-10, apply, stage 1): `## change/start-server-on-first-prompt...origin/main [ahead 1]`, clean tree; `origin/main` at 1152685 (#86), 1b04b64 (#85), edbe521 (#79); port 4777 held by the user's `specwave` pid 74872 (never stopped; every run used `SPECWAVE_PORT=0` or `--port 0`); `go version go1.27.4 darwin/arm64` with `GOTOOLCHAIN=go1.27.4`; "Change 'start-server-on-first-prompt' is valid"; baseline plugin tests `ok` in 50.2 s.

## 2. Harness facts (`specwave-harness-adapter`, stage 2)

- [x] 2.1 Spike the undocumented `once` facts on the installed Claude Code (2.1.336). The scratch project lives in the scratchpad and its settings file registers two `UserPromptSubmit` command hooks. Each hook appends `date +%s` and `$PPID` to a scratch file; one is `"async": true, "once": true` and the other is plain. Check four things:
  - (a) whether `once` + `async` is accepted;
  - (b) whether the once-hook runs again in a second prompt of the same session (`claude -p` then `claude -p --continue`);
  - (c) whether it runs again in a new session;
  - (d) whether an exit-0, no-output async hook shows anything.

  Run with `CLAUDE_CONFIG_DIR` set to a scratch directory, so the user's `~/.claude/` is untouched. If authentication is not available there, stop and give the user the exact two commands to run, then record their output. Verify by recording the four answers with dates in this task.
  - Evidence (2026-12-10, Claude Code 2.1.336, macOS arm64): scratch project, `CLAUDE_CONFIG_DIR` and `HOME` under the session scratchpad (`spike-once/`), nothing of `~/.claude/` used. The scratch config has no credentials, so every model turn ended "Not logged in · Please run /login"; `UserPromptSubmit` hooks fire before the model call, so the hook facts were still observable, and each hook exited 0 (a "successful run" for `once`). Inputs: project `.claude/settings.json` with an `async` + `once` hook and a plain hook, each appending `<label> $(date +%s) $PPID`; then a throwaway plugin (`throwaway-plugin/`, loaded with `--plugin-dir`, never in the repo) with `async` + `once`, sync `once`, plain, and a silent `async` hook (`true >/dev/null 2>&1 || true`).
  - (a) `once` + `async` is accepted: no validation error, the hook ran (`once 1796859201 9307`).
  - (b) Same session, second prompt: the `once` hooks ran again. `claude -p` then `claude -p --continue` (same session file) ran them twice; two prompts six seconds apart in one `claude -p --input-format stream-json` process (two `result` events) logged `once-async`, `once-sync` and `plain` on both prompts, from project settings and from the plugin `hooks.json` alike. The live hooks reference (read 2026-12-10) says why: `once` is "Only honored for hooks declared in skill frontmatter; ignored in settings files and agent frontmatter".
  - (c) New session: the hooks run again (`once 1796859212 10255`).
  - (d) The silent `async` hook showed nothing: debug log "async_hook_… (UserPromptSubmit) produced no response payload — skipping attachment", and `--include-hook-events` gave `hook_response` with `outcome: "success"`, empty `stdout`, `stderr` and `output`. Non-interactive only; the interactive transcript is covered by the user's check 5.2. Also seen: each `async` hook is registered "with timeout 600000ms".
- [x] 2.2 If 2.1 shows `once` is per installation or is rejected with `async`, update design decisions 3 and 5 and the spec scenario "Runs once per session" before stage 1. Without `once` the command runs every prompt, which is still correct. Then rerun `openspec validate --strict`. Verify by recording "no change needed" or the edited lines.
  - Evidence (2026-12-10): `once` is ignored in plugin hooks, so the handler drops it and runs on every prompt (the fallback decision 3 named). Edited: design.md Context (task 2.1 answer), decision 3 (rewritten: "No `once`: an idempotent command that runs on every prompt"), decision 5 (one more launcher process per prompt), the HLD and LLD labels (no `once`, no "hook removed"), Risks (the two `once` risks merged into one confirmed line, the per-prompt cost, the Windows line), and the new "Accepted defaults" section; spec.md "Hook table" (`async` command hook that starts the server), "Server started on the first prompt" text ("On every `UserPromptSubmit`"), scenario "Runs once per session" replaced by "Later prompts attach"; proposal.md (no `once: true`, cost per prompt). `openspec validate start-server-on-first-prompt --strict`: "Change 'start-server-on-first-prompt' is valid". The six design diagrams re-rendered with `npx -y @mermaid-js/mermaid-cli`: 6 of 6, exit 0.
- [x] 2.3 Record the confirmed `once`/`async` facts in docs/RESEARCH.md §5.1 with a `[verified]` tag and the date, and in `hooks/README.md` "Facts the file relies on". Do the same for the documented facts: `onFailure` only chooses continue or block, and a connection failure is a non-blocking error the UI reports. Verify with `grep -n 'once' docs/RESEARCH.md hooks/README.md`.
  - Evidence (2026-12-10): RESEARCH.md §5.1 gains the **[verified]** bullet "`once`, `async`, and failed-hook notices" (lines 169–174: reference wording, spike, silent `async` hook, a correction of the 28 Nov "appear only in the debug log" note with the user's notice tagged **[reported]**, consequence tagged **[inference]**). hooks/README.md gains "Re-checked: 2026-12-10" under Reference and three facts (`once` ignored in plugin hooks, silent `async` hook, per-prompt cost) plus the `onFailure` and UI-notice wording on the HTTP-failure fact. `grep -n 'once' docs/RESEARCH.md hooks/README.md` lists RESEARCH.md 169–174 (and the unrelated 46, 197, 283) and hooks/README.md 10, 46, 53, 59.
- Stage 2 contract check (2026-12-10, `specwave-harness-adapter`, read-only): **pass**.
  - Handler vs `specwave-hook-contract`: in both files the start handler is `{type: command, command, async: true}`, no `timeout`, `once`, `matcher` or `onFailure`; it reads no payload (`</dev/null`), so no new payload field is relied on and no fixture is needed. Stdout and stderr go to `/dev/null` and it ends `|| true`, so it can print no JSON, no `additionalContext`, no `decision`, `continue` or `updatedInput`. The HTTP `UserPromptSubmit` handler stays first and unchanged (2 s); the hook endpoint and response contract do not change. `WiringOf` (`forwarderRun`) does not count the start command as a forwarder, so doctor still reports `UserPromptSubmit` as HTTP-only in `hooks.json`.
  - Live hooks reference re-read 2026-12-10, agrees with the recorded facts: `async` is "only available on `type: \"command\"` hooks"; an async hook's `additionalContext` and `systemMessage` reach Claude on the next turn only from its JSON stdout (discarded here); decisions of an async hook have no effect; async completion notices are hidden by default (`Ctrl+O`/`--verbose`); `once` is "only honored for hooks declared in skill frontmatter"; a connection failure is a non-blocking error; plain stdout of a `UserPromptSubmit` hook becomes context. No disagreement with `docs/` beyond the one already recorded as **[verified]** in RESEARCH §5.1 (the 28 Nov "debug log only" note, superseded).
  - Parity covers both files: `TestHookHandlers` + `TestUserPromptStartCommand` (hooks.json) and `TestHooksCommandHandlers` + `TestHooksCommandMirrorsHooksJSON` (hooks.command.json, identical decoded handler). Mutations of hooks.command.json in a scratch copy (start handler removed; `>/dev/null 2>&1` dropped; `async` removed; `once: true` added) each failed `TestHooksCommandHandlers` and `TestHooksCommandMirrorsHooksJSON`; the unmutated copy passed.
  - `GOTOOLCHAIN=go1.27.4 go test -count=1 ./internal/adapter/...`: all `ok` (plugin 53.4 s). `GOTOOLCHAIN=go1.27.4 go test -race -count=1 -run 'TestHook|TestUserPromptStart|TestForwarderHookCommands|Wiring' ./internal/adapter/claudecode/ ./internal/adapter/claudecode/plugin/`: both `ok`.

## 3. Hook wiring and tests (`specwave-harness-adapter`, stage 1)

- [x] 3.1 Add the start handler to `hooks/hooks.json` `UserPromptSubmit`. The group keeps the HTTP hook first and adds:

  ```
  { "type": "command", "command": "[ -z \"$CLAUDE_PROJECT_DIR\" ] || cd \"$CLAUDE_PROJECT_DIR\" 2>/dev/null; \"$CLAUDE_PLUGIN_ROOT/bin/specwave\" serve --detach --quiet </dev/null >/dev/null 2>&1 || true", "async": true, "once": true }
  ```

  The `once` field follows the outcome of task 2.2. Update the file's `description` to mention the first-prompt start. Verify `jq '.hooks.UserPromptSubmit[0].hooks | length' hooks/hooks.json` prints 2.
  - Evidence (2026-12-10): per task 2.2 the handler has no `"once": true`; it is `{ "type": "command", "command": "<above>", "async": true }`, after the HTTP hook. The description adds "UserPromptSubmit also starts the server in the background, for a session whose SessionStart hook did not run (plugin installed mid-session)". `jq '.hooks.UserPromptSubmit[0].hooks | length' hooks/hooks.json` prints `2`.
- [x] 3.2 Add the same handler to `hooks/hooks.command.json` `UserPromptSubmit`, after its forwarder. Verify with `jq` as in 3.1.
  - Evidence (2026-12-10): same handler, no `once`, after the forwarder; description updated likewise. `jq '.hooks.UserPromptSubmit[0].hooks | length' hooks/hooks.command.json` prints `2`, and `.hooks[1].command` is identical in both files.
- [x] 3.3 Update `internal/adapter/claudecode/plugin/hooks_test.go`. `TestHookHandlers` must accept exactly two handlers on `UserPromptSubmit` (the HTTP hook as before, and the start command with exactly the keys `type`, `command`, `async`, `once`) and still one handler on every other event. Add `TestUserPromptStartCommand`, which checks four things:
  - the command string equals the expected constant;
  - it starts with the same `$CLAUDE_PROJECT_DIR` prefix as `SessionStart`;
  - it redirects stdin from `/dev/null` and stdout and stderr to `/dev/null`;
  - it ends with `|| true`.

  Extend the `hooks.command.json` parity test to require the identical start handler. Verify with `go test -race -run 'TestHook|TestUserPromptStart|TestForwarderHookCommands' ./internal/adapter/claudecode/plugin/`: it passes, and fails when the handler is removed or its command loses `>/dev/null 2>&1`.
  - Evidence (2026-12-10): `TestHookHandlers` takes two handlers on `UserPromptSubmit` (HTTP first, then `checkStartHook`: exactly `type`, `command`, `async`, since task 2.2 dropped `once`) and one elsewhere; new constant `userPromptStart` and `TestUserPromptStartCommand` (exact text, `SessionStart` prefix and launcher, `</dev/null`, `>/dev/null 2>&1`, `|| true`, no ` hook`, no `${`). The parity test lives in `internal/adapter/claudecode/hookscommand_test.go`: `TestHooksCommandHandlers` takes the forwarder plus `checkStartCommand` on `UserPromptSubmit`, and `TestHooksCommandMirrorsHooksJSON` now requires every hooks.json command handler to have an identical handler (all keys, decoded) in hooks.command.json. `GOTOOLCHAIN=go1.27.4 go test -race -count=1 -run 'TestHook|TestUserPromptStart|Wiring' ./internal/adapter/claudecode/ ./internal/adapter/claudecode/plugin/`: both `ok`. Mutations of hooks.json, restored after: without `>/dev/null 2>&1`, `TestHookHandlers`, `TestUserPromptStartCommand` and `TestHooksCommandMirrorsHooksJSON` fail; with the handler removed, `TestHookHandlers` and `TestUserPromptStartCommand` fail.
- [x] 3.4 Add a launcher-sandbox test that runs the start command through `sh -c` with the fake release, `--port 0` replacing 4777 via the sandbox's existing port override, and an isolated `HOME`. It must check three things:
  - (a) with no server it starts one, and `server.json` names a live pid;
  - (b) run again, it attaches and leaves one server process;
  - (c) with no binary and the network unavailable, it exits 0 with empty stdout and stderr.

  The test stops its own server only. Verify `go test -race -run TestUserPromptStartSandbox ./internal/adapter/claudecode/plugin/` passes. If the sandbox has no port override, record that and cover (a) and (b) with `serve --detach --port 0` in the same test.
  - Evidence (2026-12-10): new `internal/adapter/claudecode/plugin/start_test.go` (`!windows`). The launcher sandbox has no port override of its own, but `serve` reads `SPECWAVE_PORT` (docs/CONFIG.md), so the test sets `SPECWAVE_PORT=0` in the sandbox environment and runs the exact hooks.json command text unchanged, with the shipped launcher, the real binary built at the plugin version on `PATH`, `CLAUDE_PLUGIN_ROOT`, `CLAUDE_PROJECT_DIR` (a path with a space), an isolated `HOME` and `XDG_CACHE_HOME`, and a dead release URL. (a) Starts a server: exit 0, empty stdout and stderr, `server.json` in the project names a live pid on a free port, `/healthz` 200. (b) Two more runs attach: same pid and port, `pgrep -f '<bin> serve'` counts 1. Extra case: a port held by another listener, exit 0 and silent, no server. (c) No binary, offline: exit 0, empty stdout and stderr, no `server.json`, nothing executed. The test stops only its own server (`specwave stop` in the project, then `SIGKILL` as fallback). `GOTOOLCHAIN=go1.27.4 go test -race -count=1 -v -run TestUserPromptStartSandbox ./internal/adapter/claudecode/plugin/`: PASS (8.4 s); start 1.417 s, attach 66 ms and 85 ms, offline 797 ms. No test server left afterwards (`pgrep -fl "path bin/specwave serve"` empty); the user's server on 4777 still listening.
- [x] 3.5 Run the stage 1 checks and record the exact commands and results:
  - `go vet ./internal/adapter/claudecode/plugin/`;
  - `go test -race ./internal/adapter/claudecode/plugin/`;
  - `shellcheck bin/specwave scripts/pin-checksums.sh`, where installed.
  - Evidence (2026-12-10, all with `GOTOOLCHAIN=go1.27.4`): `go vet ./internal/adapter/...` clean; `gofmt -l internal/adapter/` prints nothing; `go test -race -count=1 ./internal/adapter/... ./internal/doctor/` all `ok` (plugin 62.2 s); `go test -race -count=1 -run 'Doctor|Wiring|Hook' ./cmd/specwave/` `ok` (the doctor wiring check still treats the start command as no forwarder); `go test -count=1 ./internal/archtest/` `ok`. `shellcheck` is not installed on this machine; CI runs it, and neither launcher script changed.
- Stage 3 tests (2026-12-10, `specwave-qa-engineer`, TEST SCOPE high, every Go command with `GOTOOLCHAIN=go1.27.4`): **pass on the shipped wiring; one FR-04 defect with `port: 0`, open and reported** (last bullet).
  - `go vet ./...`: exit 0, no output. `gofmt -l` over the tracked Go files: nothing.
  - `go test -race -count=1 ./...` on the final state: exit 0 in 133 s; 27 packages `ok`, 1 without test files (`internal/adapter/codex`); 5006 tests and subtests pass (1209 top-level), 8 skip, 0 fail. The skips are by design: `TestCrashHelperProcess` (helper), `TestRecover100kRSS_NFR02` (not under `-race`), `TestFixShellParse/{fish,cmd,powershell,pwsh}` (shells absent), one `TestModesReasonName` case, `TestHookRefusesOtherUsersZombie` (needs root).
  - `go test -count=1 -v ./internal/adapter/claudecode/plugin/` (no `-race`): `ok` in 52.7 s, 163 tests and subtests pass, 0 fail, 0 skip. The launcher suite ran under `exec`, `/bin/sh` (bash on macOS) and `/bin/dash`, 38 subtests each; `pwsh` and `powershell` are not installed here (the Windows CI job runs them).
  - `pnpm --dir web test` (after `pnpm --dir web install --frozen-lockfile`): 58 files and 1327 tests pass, 1 file and 1 test skipped. Golden parity in both languages, unchanged: `pnpm --dir web exec vitest run src/state/parity.test.ts` 175 pass; `go test -count=1 -run 'TestGoldenSessions|TestGoldenLogsAreCanonical|TestGeneratedSessionsUpToDate' ./internal/project/` `ok` over the 43 golden sessions.
  - NFR-01, not required because the hook path did not move: `go test -count=1 -run '_NFR01$' ./internal/api/` without `-race`, 6 load tests pass at 200 events/s with `strict true`, end-to-end p99 2.93 to 8.67 ms (< 20 ms).
  - `openspec validate start-server-on-first-prompt --strict`: "Change 'start-server-on-first-prompt' is valid" (openspec 2.3.0). `shellcheck`: not installed here; CI runs it, and neither launcher script changed.
  - Fail-open checks of the exact start command, by hand. Setup: `env -i`, scratch `HOME`, `XDG_CACHE_HOME` and `TMPDIR`, the shipped launcher, a binary built at 0.1.0, the release URL a dead loopback port, and `SPECWAVE_PORT=0` or a held port, never 4777. Results under both `/bin/sh` and `/bin/dash`, each exit 0 with 0 B on stdout and stderr:
    - start: `server.json` live, `/healthz` 200;
    - two attaches: same pid, one server, 55 to 63 ms each;
    - port held by another process: no `server.json`; the discarded `serve` line named the Python holder;
    - no binary and offline: no `server.json`, and the cache holds only its empty `0700` directories.

    These match the three runs of task 5.1 and may be reused there. `TestUserPromptStartSandbox` runs the same cases (FR-04, FR-06).
  - "Server down mid-session" (FR-06): unchanged and passing in the race run: `TestBinaryHookNoServer`, `TestHookRefusesDeadServerPID` and `TestPostRefusedConnection` (forwarder exits 0, silent); `TestHookFailOpenCases` (malformed JSON gets `{}`); `TestHookQueueFull` (full queue still 200); `TestForwarderHookCommands` "no binary and offline" (SessionEnd silent within 3 s).
  - Gap filled, FR-04 under concurrency. `SessionStart` is `async`, so the first prompt's start command can run while `SessionStart`'s `serve` is still starting. Measured on Claude Code 2.1.336 (`claude -p`, scratch `CLAUDE_CONFIG_DIR` and `HOME`, two `async` hooks logging a timestamp): `UserPromptSubmit` hooks began 57, 60 and 94 ms after `SessionStart`, while a start took 81 to 553 ms in these runs.
    - New subtests in `TestUserPromptStartSandbox`, "SessionStart and the first prompt at once leave one server", one per order, run both exact commands at the same moment on a fixed free port.
    - They assert:
      - both commands exit 0, and the start command prints nothing;
      - `SessionStart` prints only the forwarder's JSON object;
      - exactly one new server, the one `server.json` names, which answers `/healthz` with its pid;
      - its log gets the `session.start`.
    - Results: pass under `-race`, 20 of 20 with `-count=10`. Mutated to port 0 they fail with "server processes started [30044 30045], want only the recorded pid 30045" (mutation reverted).
    - By hand, every run gave one server:
      - 10 of 10 hook-command races on a fixed port;
      - 3 of 3 first-run races (empty cache, both launchers downloading from a loopback release), each leaving one verified `0700` binary and no temp file.
  - **Defect (FR-04), fixed at loop 1 (task 3.6): with `port: 0`, two starts at once left two servers.** docs/CONFIG.md lists `0` as valid, and it suits `hooks.command.json`.
    - Cause: each start binds a free port of its own, so nothing conflicts. `server.json` names the last writer; the other server keeps running with no record, so `stop`, `status` and `doctor` never see it.
    - Reproduced 10 of 10 through the two hook commands and 3 of 3 with two bare `serve --detach --quiet --port 0`. The cause predates this change (`cmd/specwave/serve.go`).
    - This change makes the overlap routine: every `claude -p` session that starts a server, and any prompt sent during a first-run download.
    - The default wiring (fixed port 4777) is not affected.
    - The fix is a `serve` change owned by `specwave-go-backend`, outside this change's declared paths at the time; the orchestrator assigned it to this change's loop (task 3.6, design decision 7). The subtests now include port 0.
  - Doc note for `specwave-docs-keeper`: hooks/README.md and design.md quote "about 1.4 s to start a server" from one stage 1 run. These runs measured 81 to 553 ms to start and 50 to 85 ms to attach.
  - Cleanup: 41 scratch `serve` processes stopped (SIGTERM; all exited), plus the loopback fake release and the port holder. The user's server on 4777 (pid 74872) was not touched. Scripts and logs are in the session scratchpad `wfA-start-server-on-first-prompt/s3/`.
- [x] 3.6 Serialize overlapping starts of one project in `serve` (stage 3 defect, loop 1; design decision 7, `server-lifecycle` delta "Overlapping starts with port 0"). Verify that two or more `serve --detach --quiet --port 0` started at once in one project leave one server, the one `server.json` names, and that the `port: 0` repro now gives one server every run.
  - Evidence (2026-12-10, loop 1, `GOTOOLCHAIN=go1.27.4`):
    - Code: new `cmd/specwave/startlock.go` (`acquireStartLock`: `openChecked` with `O_CREATE|O_RDWR|O_NONBLOCK`, `0600`, polls every 10 ms up to 15 s, ctx-cancellable, idempotent release), `startlock_flock.go` (`syscall.Flock` `LOCK_EX|LOCK_NB`; darwin, linux, the BSDs, illumos), `startlock_windows.go` (`LockFileEx` via `kernel32`, standard library `syscall` only), `startlock_other.go` (solaris, aix: no lock, as before). `serve.go`: `runServe` takes the lock after `ensureRuntimeDir` and before `runningServer`; attach and the detached parent release it before attaching or starting the child; `serveForeground` holds it through bind, token file, `server.json` and `startIngest`, and releases it right after `go srv.Serve(ln)` (and before `reportConflict`). `rundir.go`/`safefs.go`: `run/serve.lock` joins the checked runtime files. No new dependency (`go.mod` unchanged).
    - Tests: new `startlock_test.go`: `TestStartLockSerializes` (a second acquire waits, a cancelled wait returns the context error, a waiter gets the lock on release, file `0600`), `TestStartLockRefusesUnsafeFile` (symlinked `serve.lock`: `errUnsafePath`, target not created, `ensureRuntimeDir` refuses it), `TestBinaryConcurrentStartsLeaveOneServer` (3 rounds of 4 `serve --detach --quiet --port 0` at once in one project: all exit 0 silently, one `server started` line in `server.log`, one live pid equal to the record, `/healthz` answers with it). `TestServeWritesRuntimeFile` now allows `serve.lock` and checks its `0600`. `TestUserPromptStartSandbox` gains the two port-0 orders of "SessionStart and the first prompt at once leave one server"; its `pgrep` helper retries macOS `pgrep` exit 3 (seen once under `-count=3` when a process ended mid-scan).
    - Mutation: with `tryLockFile` forced to succeed, `TestBinaryConcurrentStartsLeaveOneServer` fails with "servers started [14691 14692 14693 14694], alive [...], want only the recorded pid 14693" (reverted).
    - Runs: `go test -race -count=10 -run 'TestStartLock|TestBinaryConcurrentStarts|TestBinaryServeTwice|TestBinaryDetach|TestServePortConflict|TestServeAttaches' ./cmd/specwave/` ok; `go test -race -count=10 -run TestUserPromptStartSandbox ./internal/adapter/claudecode/plugin/` ok (40 race subtests, 20 on port 0); `go test -race -count=1 ./cmd/specwave/` and `go test -count=1 ./cmd/specwave/` ok. Cross-builds: `go vet` for darwin, linux, windows, freebsd, netbsd, openbsd, dragonfly clean, `go build` for solaris and aix/ppc64 ok, `GOOS=windows go test -c ./cmd/specwave` ok (the Windows lock itself runs only in CI; `go vet` for solaris and illumos stops on the existing `syscall.Mkfifo` in `hook_unix_test.go`, unrelated).
    - Stage 3 repro rerun with a binary built from this tree at 0.1.0 (copy of the s3 harness in the scratchpad `wfA-start-server-on-first-prompt/s3-fix/`): `race.sh zero 10` gives "new servers=1" in 10 of 10 runs (was 2 in 10 of 10), every record pid equal to the `/healthz` pid, one `session.start` each, both commands exit 0, the start command 0 B out and err; `race.sh fixed 4` 4 of 4 one server; 3 of 3 bare pairs of `serve --detach --quiet --port 0` one server. All scratch servers stopped afterwards; the user's server on 4777 untouched.
    - Docs: ARCHITECTURE §9 tree and new "Start lock" paragraph, §15 row "Starts overlap in one project", ADR-075 row; TRD FR-04 acceptance, §7.1 `serve` row, `store.dir` runtime-file list; docs/CONFIG.md runtime-file list; hooks/README.md; `specwave-hook-contract` and `specwave-event-model` skills. `openspec validate start-server-on-first-prompt --strict`: valid.

## 4. Documentation (`specwave-docs-keeper`)

- [x] 4.1 Update `docs/TRD.md`:
  - FR-06 acceptance: while no server listens, Claude Code may show a non-blocking `hook failed` notice per HTTP hook. The agent is never blocked or altered, and launchers and forwarder stay silent. Keep the dated 2026-11-28 result and add the 2026-12-10 observation on 2.1.336.
  - FR-04 note: the server also starts on the first prompt when `SessionStart` did not run.
  - §13 R1.

  Verify with `grep -n 'FR-06' docs/TRD.md`.
  - Evidence (2026-12-10, docs-keeper): TRD FR-04 note, FR-06 wording and the 2026-12-10 correction, FR-10 note, §13 R1 update added. `grep -n 'FR-06' docs/TRD.md` shows the new text.
- [x] 4.2 Update `docs/ARCHITECTURE.md` §10:
  - the hook-wiring paragraph, with the hooks.json listing showing the second `UserPromptSubmit` handler;
  - a new bullet "Why a start command on `UserPromptSubmit`";
  - the Windows bullet: without Git Bash the start command fails each prompt;
  - the `hooks.command.json` bullet;
  - the fail-open wording.

  Keep §8 unchanged, since no route changes. Verify with `grep -n 'UserPromptSubmit' docs/ARCHITECTURE.md`.
  - Evidence (2026-12-10, docs-keeper): ARCHITECTURE §1 transport row, §10 hooks.json description and listing, bullets 'Why a start command on UserPromptSubmit' and 'Fail-open wording', Windows and hooks.command.json bullets. §8 unchanged.
- [x] 4.3 Add ADR-075 to ARCHITECTURE §16: a first-prompt start command that extends ADR-028, with the FR-06 wording corrected. Record "Accepted 2026-12-10, user decision (answer: D + akui di FR-06)". Verify that ADR-075 appears once in the table.
  - Evidence (2026-12-10, docs-keeper): ADR-075 added once after ADR-074, Accepted 2026-12-10 by user decision (answer: D + akui di FR-06).
- [x] 4.4 Update `README.md` Install:
  - after `/plugin install`, start a new session or run `/specwave` once;
  - a short note that a `hook failed … ECONNREFUSED` notice means no server is running, and `/specwave status` or `specwave doctor` explains why.

  Keep the feature list mirroring TRD §3.1. Verify with `grep -n -i 'new session' README.md`.
  - Evidence (2026-12-10, docs-keeper): README 'Planned install' gains the new-session or `/specwave` note and the `hook failed` notice explanation; feature list untouched.
- [x] 4.5 Update `CLAUDE.md`:
  - the "Fail open" bullet and the data-flow line;
  - the `hooks/hooks.json` description in "What exists today".

  Update `.claude/skills/specwave-hook-contract/SKILL.md` (wiring table) and `.claude/skills/specwave-invariants/SKILL.md` (fail-open wording). Verify with `grep -n 'first prompt' CLAUDE.md .claude/skills/specwave-*/SKILL.md`.
  - Evidence (2026-12-10, docs-keeper): CLAUDE.md hooks.json bullet, data-flow line and Fail open bullet; specwave-hook-contract (new bullet, command variant, Windows) and specwave-invariants (fail-open) updated.
- [x] 4.6 Run the docs-keeper sweep over TRD, ARCHITECTURE, RESEARCH, README, CLAUDE.md, ROADMAP and skills for any remaining "exactly one hook per event" or "without error output" claim. Verify by recording `grep -rn -E 'exactly one hook|without error output|no user-visible' docs README.md CLAUDE.md .claude/skills openspec/specs` before and after.
  - Evidence (2026-12-10, docs-keeper): After: `grep -rn -E 'exactly one hook|without error output|no user-visible' docs README.md CLAUDE.md .claude/skills` matches only the TRD FR-06 text that quotes and corrects it; `openspec/specs/plugin-packaging` still says 'exactly one hook' until archive merges the delta. RESEARCH §5.1 old 'debug log only' note marked superseded in place; ROADMAP row 54 no longer says `once`.
- [x] 4.7 Verify that `git diff --stat origin/main -- assets/logo docs/LOGO.md` prints nothing.
  - Evidence (2026-12-10, docs-keeper): `git diff --stat origin/main -- assets/logo docs/LOGO.md` prints nothing.
## 5. Seam check (`specwave-qa-engineer`, stage 4)

- [x] 5.1 Run the built plugin files from this worktree against a scratch project, with `HOME` and `CLAUDE_CONFIG_DIR` in the scratchpad and the fake release or a locally built `dist/specwave` on `PATH`. Run the exact `UserPromptSubmit` start command from `hooks/hooks.json` through `sh -c`, three times:
  - once with no server;
  - once with a server already running;
  - once with no binary.

  Verify:
  - empty stdout and stderr and exit 0 each time;
  - one server process after the first two runs;
  - `server.json` with a live pid.

  Stop only the server this task started. Port 4777 is the user's, so the scratch run uses the command with `serve --port 0`, and the task records that substitution.
  - Evidence (2026-12-10, recorded at review round 1 from the stage 5 seam runs, N5, and rerun on the round 1 state): session scratchpad `wfA-start-server-on-first-prompt/s5-qa/seam.sh` (log `s5-qa/seam.log`, round 0) and the same script rerun as `r1-seam/seam.sh` (log `r1-seam/seam.log`, after the F1 fix). The exact `hooks.json` `UserPromptSubmit` start command through `sh -c` and `dash -c` under `env -i`, with scratch `HOME`, `XDG_CACHE_HOME` and `TMPDIR` (no `~/.claude/` read; no Claude Code process, so no `CLAUDE_CONFIG_DIR` is consulted), a copy of the plugin files in a path with a space, a binary built from this tree as 0.1.0 on `PATH`, the release URL a dead loopback port, and `SPECWAVE_PORT=0` in place of 4777 (command text unchanged; the recorded substitution), run from a subdirectory with `CLAUDE_PROJECT_DIR` set. Round 1 rerun, every run exit 0 with 0 B stdout and stderr:
    - no server: started in 244 ms (sh) and 86 ms (dash); `server.json` pid 51860 (sh) and 52127 (dash) live and equal to the `/healthz` pid;
    - server running: two attaches each, 69 to 78 ms, same pid, one server process;
    - no binary and offline: 86 ms, no `server.json`, 0 files in the cache;
    - also: port held by another listener gives no `server.json`; `SessionStart` and the start command at once on port 0 left one server in 5 of 5 rounds; after `specwave stop` the next prompt started a new server (pid 52035 replaced 51860, N1, now documented).

    Only the scratch servers were stopped (`scratch servers left: []`); the user's server on 4777 (pid 74872) was untouched.
- [ ] 5.2 Manual check in a real Claude Code session, run by the user and recorded here with the date:
  1. Install the plugin from this branch with `/plugin marketplace add <worktree path>` in a scratch project while a session is running.
  2. Send two prompts.
  3. Verify at most one `hook failed` notice appears, on the first prompt only, and that `specwave status` in that project reports a running server.

  If the user declines, record "not run: <reason>"; the spec scenario "Plugin installed mid-session" is then covered by 3.4 and 5.1.
  - Open: manual check by the user after merge. With no `once` (task 2.2), step 3 also confirms that later prompts show no notice while the start command runs each prompt.

## 6. Review

- [x] 6.1 Stage 5 (high), on one snapshot:
  - `specwave-qa-engineer`: acceptance against every scenario of the `plugin-packaging` delta, with the test or seam evidence;
  - `specwave-security-reviewer`: four checks:
    - no new stdout to Claude, no hook response shape, and no `continue`, `updatedInput` or decision from the new hook;
    - no download on `hook`;
    - `$CLAUDE_PROJECT_DIR` quoting unchanged;
    - SEC-05 cache rules intact, and fail open.

  Verify both end with ship or pass, and their minimum fix sets are empty or done.
  - Stage 5 QA (2026-12-10, `specwave-qa-engineer`, round 0, read-only; snapshot: HEAD 57b3fa5 plus the unstaged ROADMAP.md row 54 edit; every Go command with `GOTOOLCHAIN=go1.27.4`): **do-not-ship**, one blocking finding (F1) with its minimum fix below; every delta scenario is met by a passing test.
    - TEST SCOPE high, all pass: `go vet ./...` exit 0, no output; `gofmt -l` over the tracked Go files prints nothing; `go test -race -count=1 ./...` exit 0 in 130 s, 27 packages `ok` plus `internal/adapter/codex` without tests, 5011 tests and subtests pass (1212 top-level), 8 skip (the by-design skips listed at stage 3), 0 fail; `pnpm --dir web test` 58 files and 1327 tests pass, 1 file and 1 test skipped; parity: `vitest run src/state/parity.test.ts` 175/175, and `TestGoldenSessions`, `TestGoldenLogsAreCanonical`, `TestGeneratedSessionsUpToDate` `ok`; NFR-01 (`go test -count=1 -run '_NFR01$' ./internal/api/`, no `-race`): 6 pass at 200 events/s, end-to-end p99 1.87 to 9.15 ms; `openspec validate start-server-on-first-prompt --strict` valid (2.3.0). Repeats: `go test -race -count=5 -run 'TestStartLock|TestBinaryConcurrentStartsLeaveOneServer|TestBinaryServeTwiceLeavesOneProcess|TestServePortConflict|TestServeAttachesInProcess' ./cmd/specwave/` `ok`; `go test -race -count=3 -run 'TestUserPromptStartSandbox|TestHookHandlers|TestUserPromptStartCommand' ./internal/adapter/claudecode/plugin/` `ok`. `CGO_ENABLED=0 go build ./cmd/specwave` for windows, linux amd64 and arm64, darwin amd64, freebsd, openbsd, netbsd, dragonfly, illumos, solaris and aix/ppc64: all exit 0; `GOOS=windows go vet` and `go test -c` of `./cmd/specwave` `ok`. `go.mod`, `go.sum`, `web/package.json`, `web/pnpm-lock.yaml`, `assets/logo` and `docs/LOGO.md` unchanged; no secret-shaped literal in the added lines.
    - Seam, by hand (session scratchpad `wfA-start-server-on-first-prompt/s5-qa/seam.sh`, output in `seam.log`): the exact hooks.json start command through `sh -c` and `dash -c` under `env -i`, with scratch `HOME`, `XDG_CACHE_HOME` and `TMPDIR`, a copy of the plugin files in a path with a space, a binary built from this tree at 0.1.0 on `PATH`, the release URL a dead loopback port, and `SPECWAVE_PORT=0` in place of 4777 (command text unchanged), run from a subdirectory with `CLAUDE_PROJECT_DIR` set. Every run exited 0 with 0 B on stdout and stderr:
      - start: 221 ms (sh) and 97 ms (dash); `server.json` names a live pid equal to the `/healthz` pid;
      - two attaches each: 69 to 76 ms, same pid, one server process;
      - the recorded 2.1.332 `UserPromptSubmit` payload POSTed to that server got `200 {}`, and its `user_prompt` note was logged;
      - port held by another listener: no `server.json`;
      - no binary and offline: no `server.json`, no file in the cache;
      - `SessionStart` and the start command at once on port 0: one server in 5 of 5 rounds (one `server started` line, record pid equal to the `/healthz` pid, `session.start` logged, start command 0 B);
      - a missing launcher and project directory: exit 0 and 0 B under sh, dash, zsh and bash.

      All scratch servers were stopped; the user's server on 4777 (pid 74872) was not touched.
    - Acceptance, `plugin-packaging`:
      - "Hook table": met (`TestHookHandlers` 14 subtests, `TestHooksCoverExactlyFR10`, `TestHooksNoHTTPOnSessionEvents`, `TestHooksAgainstRecordedReference`).
      - "Offline with no cached binary": met (`TestLauncherFakeRelease/{exec,sh,dash}/offline_with_no_cache`).
      - "Forwarder without a binary": met (`TestForwarderHookCommands/no_binary_and_offline`).
      - "Server down mid-session": met (`TestBinaryHookNoServer`, `TestHookRefusesDeadServerPID`, `TestPostRefusedConnection`, `TestForwarderHookCommands`; the start command adds no output, seam).
      - "Plugin installed mid-session": met with the port-0 substitution (`TestUserPromptStartSandbox` "starts a server, then attaches to it"; seam start and the HTTP hook to it). The live Claude Code check is task 5.2, open by design.
      - "Server already running" and "Later prompts attach": met (same test; seam attaches).
      - "Nothing reaches Claude": met (`TestUserPromptStartCommand`; `checkStartHook` requires `async: true`; sandbox and seam start, attach, port held, offline).
    - Acceptance, `server-lifecycle`: "Second serve call" met (`TestBinaryServeTwiceLeavesOneProcess`, `TestServeAttachesInProcess`); "Overlapping starts with port 0" met where flock works (`TestBinaryConcurrentStartsLeaveOneServer`, the port-0 orders of `TestUserPromptStartSandbox`, seam 5 of 5).
    - F1 (blocking, FR-04, real defect): `serve` now fails closed on any lock error, so a project on a file system without advisory locks never gets a server.
      - Path: `tryLockFile` returns every flock error other than `EWOULDBLOCK`, `EAGAIN` and `EINTR` (`cmd/specwave/startlock_flock.go:23-24`; on Windows anything but `ERROR_LOCK_VIOLATION` and `ERROR_IO_PENDING`, `startlock_windows.go:36`). `acquireStartLock` turns it into an error (`startlock.go:47-50`), and `runServe` exits 1 before the record check and the bind (`serve.go:66-69`).
      - Effect: `ENOTSUP` or `EOPNOTSUPP` on some network or FUSE mounts, or `ENOLCK` on NFSv3 without lockd, stops every start, on 4777 too. 0.1.0 started a server there, and with a fixed port the race the lock fixes does not arise.
      - Shown with a scratch build overlay that forces flock to `ENOTSUP` (no file in the tree changed): `serve --detach --quiet --port 0` printed `specwave serve: lock <project>/.specwave/run/serve.lock: operation not supported`, exited 1, and wrote no `server.json`. Through the hook the failure is silent, so the dashboard just never starts.
      - Minimum fix (`specwave-go-backend`): treat a lock the file system does not support as no lock and start unserialized, as `startlock_other.go` already does. That covers `errors.Is(err, errors.ErrUnsupported)` and `ENOLCK` on Unix, and `ERROR_NOT_SUPPORTED` and `ERROR_INVALID_FUNCTION` on Windows. `openChecked`'s SEC-05 refusals stay fail-closed. Add a test that injects such an error and gets a usable release, and state the fallback in ARCHITECTURE §9 "Start lock", design decision 7 and the `server-lifecycle` delta.
    - Non-blocking (docs and bookkeeping, no re-test needed):
      - N1: a server stopped with `specwave stop`, or one that crashed, starts again on the next prompt. The seam showed it: after `stop`, the start command started a new server. design.md Non-Goals ("Restarting a crashed server") and proposal.md "Out of scope" do not reflect this. Say it in ADR-075, ARCHITECTURE §10, hooks/README.md and README (disable the plugin to keep it off), and tell the user.
      - N2: `CLAUDE.md:84` says "the first `UserPromptSubmit`", but the command runs on every prompt.
      - N3: the ARCHITECTURE §15 row "Windows without Git Bash" (`docs/ARCHITECTURE.md:1376`) still names only `SessionStart` and `SessionEnd`.
      - N4: "about 1.4 s to start a server" (ARCHITECTURE §10, hooks/README.md, design.md) comes from one stage 1 run. Stage 3 measured 81 to 553 ms, and this gate 97 to 221 ms.
      - N5: task 5.1 is unticked with no evidence under it, although the stage 3 hand runs and this gate's seam runs cover it.
      - N6: the ROADMAP.md row 54 edit is unstaged and must go into the next amend.
      - N7: the Windows lock runs in CI only through the install matrix's uncontended `serve` and `stop` (needs the PR run); its contended path has no test.
  - Stage 5 QA (2026-12-10, `specwave-qa-engineer`, round 1, read-only; snapshot: HEAD 8bcc220, clean tree; every Go command with `GOTOOLCHAIN=go1.27.4`): **ship**, minimum fix set empty. F1 is fixed, and every scenario of both deltas is met by a passing test, with the seam rerun on this snapshot. This task stays open until the security reviewer's round 1 verdict is recorded here.
    - TEST SCOPE high:
      - `go vet ./...` exit 0, no output; `gofmt -l` over the tracked Go files prints nothing.
      - `go test -race -count=1 ./...` exit 0 in 118 s: 27 packages `ok` plus `internal/adapter/codex` without tests; 5012 tests and subtests pass (1213 top-level), 8 skip (the by-design skips listed at stage 3), 0 fail.
      - `pnpm --dir web test`: the second run exit 0, 58 files and 1327 tests pass, 1 file and 1 test skipped. The first run is N10.
      - Parity: `vitest run src/state/parity.test.ts` 175/175; `TestGoldenSessions` (43 sessions), `TestGoldenLogsAreCanonical` and `TestGeneratedSessionsUpToDate` `ok`.
      - NFR-01 (the hook path did not move; run anyway, no `-race`): the 6 `_NFR01` tests pass at 200 events/s, end-to-end p99 1.83 to 10.57 ms.
      - `openspec validate start-server-on-first-prompt --strict`: valid (2.3.0).
      - `CGO_ENABLED=0 go build ./cmd/specwave` for darwin arm64 and amd64, linux amd64 and arm64, windows amd64, freebsd and solaris: all ok. `GOOS=windows go vet` and `go test -c` of `./cmd/specwave` ok.
      - `go.mod`, `go.sum`, `web/package.json`, `web/pnpm-lock.yaml`, `assets/logo` and `docs/LOGO.md` unchanged; no secret-shaped literal in the 1,895 added lines.
    - Mutation: with `tryLockFile` forced to succeed (scratch `GOFLAGS=-overlay`, no tree file changed), `TestBinaryConcurrentStartsLeaveOneServer` fails with "servers started [78958 78959 78960 78961], alive [...], want only the recorded pid 78958".
    - Seam (session scratchpad `wfA-start-server-on-first-prompt/s5-qa-r1/scripts/seam.sh`, log `s5-qa-r1/seam.log`: 21 PASS, 0 FAIL). Setup: the exact `hooks.json` start command (identical in `hooks.command.json`) through `/bin/sh -c` and `/bin/dash -c` under `env -i`, with scratch `HOME`, `XDG_CACHE_HOME` and `TMPDIR`, a copy of the plugin files in a path with a space, a binary built from this tree as 0.1.0 on `PATH`, the release URL a dead loopback port, and `SPECWAVE_PORT=0` in place of 4777 (command text unchanged), run from a subdirectory with `CLAUDE_PROJECT_DIR` set. Results:
      - start: exit 0 and 0 B on stdout and stderr, 299 ms (sh) and 59 ms (dash); `server.json` names a live pid equal to the `/healthz` pid;
      - the recorded 2.1.332 `UserPromptSubmit` payload POSTed to that server got `200 {}`, and its `user_prompt` note was logged;
      - two attaches each: 48 to 64 ms, 0 B, same pid, one server process;
      - after `specwave stop`, the next run started a new server, silently (N1, documented);
      - port held by another listener: exit 0, 0 B, no `server.json` (599 ms);
      - no binary and offline: exit 0, 0 B, no `server.json`, no file in the cache (65 ms). The launcher alone, without the redirect, prints its one stderr line, so the redirect is what keeps it from Claude;
      - `SessionStart` and the start command at once on port 0: one server in 5 of 5 rounds (one `server started` line, record pid equal to the `/healthz` pid, `session.start` logged, start command 0 B, `SessionStart` stdout empty or one JSON object);
      - symlinked `serve.lock`: `serve --detach --quiet --port 0` exits 1 with one stderr line ("unsafe runtime path: … it is a symbolic link"), no `server.json`, and the symlink target is not created;
      - flock forced to `ENOTSUP` (scratch build overlay): `serve --detach --quiet --port 0` exits 0 silently with a live record, a second call attaches to the same pid, and `stop` exits 0.

      No scratch server was left; the user's server on 4777 (pid 74872) was not touched.
    - Acceptance, `plugin-packaging`:
      - "Hook table": met (`TestHookHandlers` 14 subtests, `TestHooksCoverExactlyFR10`, `TestHooksNoHTTPOnSessionEvents`, `TestHooksAgainstRecordedReference`; HTTP handlers allow only `type`, `url` and `timeout`, so no `onFailure`).
      - "Offline with no cached binary": met (`TestLauncherFakeRelease/{exec,sh,dash}/offline_with_no_cache`).
      - "Forwarder without a binary": met (`TestForwarderHookCommands/no_binary_and_offline`).
      - "Server down mid-session": met (`TestBinaryHookNoServer`, `TestHookRefusesDeadServerPID`, `TestPostRefusedConnection`, `TestForwarderHookCommands`; the start command prints nothing, seam).
      - "Plugin installed mid-session": met with the port-0 substitution (`TestUserPromptStartSandbox` "starts a server, then attaches to it"; the seam start and the HTTP hook that reached it). The live check is task 5.2, open by design.
      - "Server already running" and "Later prompts attach": met (same subtest; seam attaches, one process).
      - "Nothing reaches Claude": met (`TestUserPromptStartCommand`; `checkStartHook` requires `async: true` and only `type`, `command` and `async`; sandbox and seam start, attach, port held and offline all exit 0 with 0 B).
    - Acceptance, `server-lifecycle`:
      - "Second serve call": met (`TestBinaryServeTwiceLeavesOneProcess`, `TestServeAttachesInProcess`).
      - "Overlapping starts with port 0": met (`TestBinaryConcurrentStartsLeaveOneServer`, the two port-0 orders of `TestUserPromptStartSandbox`, seam 5 of 5, and the mutation above).
      - "File system without advisory locks": met on Unix (`TestStartLockUnsupportedFileSystem` with `ENOTSUP`, `EOPNOTSUPP`, `ENOSYS` and `ENOLCK`, while `EIO` still fails; the seam overlay end to end; `TestStartLockRefusesUnsafeFile` and the seam symlink case for the SEC-05 clause). The Windows codes (`ERROR_NOT_SUPPORTED` 50, `ERROR_INVALID_FUNCTION` 1) are right by inspection and compile for Windows, but no test runs them (N9).
    - Round 0 findings: F1 is fixed (above). N1 to N6 are done as recorded in 6.2 round 1, checked in ADR-075, ARCHITECTURE §10 and §15, hooks/README.md, README, CLAUDE.md, design.md, proposal.md, task 5.1 and ROADMAP row 54. N7 stays open by design.
    - Non-blocking, new this round (no re-test needed):
      - N8: when no server can start, each prompt now pays what 0.1.0 paid once per session. With no verified binary cached, each prompt's launcher starts its own download (bounded by `--max-time 300`, verified, renamed atomically), and a checksum mismatch repeats the download on every prompt. With the port held by another process, each prompt spawns `serve` and its child (599 ms here) and appends one line (about 130 B) to `.specwave/run/server.log`. Optional fix: state this next to the per-prompt cost in hooks/README.md.
      - N9 (refines N7): the windows CI job runs only `./internal/adapter/claudecode/plugin/` and `TestFixShellParse`. So `TestStartLockSerializes` and `TestStartLockUnsupportedFileSystem` never run on Windows, and the PR run covers only the uncontended `LockFileEx` path (install matrix `serve` and `stop`). Optional fix: add `go test -count=1 -run '^TestStartLock' ./cmd/specwave/` to that job.
      - N10: the first `pnpm --dir web test` run on this snapshot failed only the wall-clock assertion at `web/src/state/replay.test.ts:249` (FR-72 scrub: "expected 238.39633300000014 to be less than 200"; local bound 200 ms, CI 1000 ms), at load average about 7 from parallel workflow agents. It passed alone 3 of 3 (79 to 80 ms) and in a second full run (177 ms). `web/` and `testdata/` are identical to `origin/main`, so this change cannot cause it, and the bound was not changed. It is the same flake as loop 1.
  - Stage 5 security (2026-12-10, `specwave-security-reviewer`, round 1, final state, HEAD 8bcc220): **VERDICT: pass**, minimum fix set empty. Both stage 5 gates now end with ship and pass on the round 1 state. Non-blocking nit N11: `cmd/specwave/stop.go` prints only "stopped the server (pid N)", although the start command restarts the server on the next prompt (N1). Follow-up note only; no code changed here.
- [x] 6.2 Record the loop rounds: one line per round naming the finding, the owning role, and the checks rerun, or "no loop". Verify every required gate concluded again on the final state. Tests rerun each round, high TEST SCOPE:
  - `go vet ./...`;
  - `go test -race ./...`;
  - `pnpm --dir web test`;
  - `openspec validate start-server-on-first-prompt --strict`.
  - Loop 1 (2026-12-10, stage 3 finding FR-04 P0: two overlapping `serve --detach` starts with `port: 0` left two servers; owner `specwave-go-backend` code, applied by `specwave-harness-adapter` on the orchestrator's assignment): fixed by the start lock, task 3.6. Rerun: `go vet ./...` exit 0; `gofmt -l` over the Go files nothing; `go test -race -count=1 ./...` every package `ok` (27, plus `internal/adapter/codex` without tests); `openspec validate start-server-on-first-prompt --strict` valid; `pnpm --dir web test` 1327 pass, 1 skip with `vitest run --maxWorkers=4` (web/ and testdata/ identical to origin/main). The default run, at load average 20 to 32 from parallel workflow agents, failed only the timing assertion `replay.test.ts` "scrubs a 100k-event log back from the end in under 200 ms" (306 ms; local bound 200 ms, CI 1000 ms), which passes alone 3 of 3: load, not this change. `git diff --stat origin/main -- assets/logo docs/LOGO.md` empty.
  - Round 1 (2026-12-10, stage 5 findings F1 and N1 to N7; F1 owner `specwave-go-backend`, docs `specwave-docs-keeper`, bookkeeping the orchestrator; applied in one pass):
    - F1 (blocking): `acquireStartLock` now treats a lock the file system does not support as no lock and returns a usable, idempotent release that only closes the file, so `serve` starts unserialized as in 0.1.0 (`cmd/specwave/startlock.go`, `tryLock` seam). `lockUnsupported`: `errors.ErrUnsupported` (`ENOSYS`, `ENOTSUP`, `EOPNOTSUPP`) or `ENOLCK` on Unix (`startlock_flock.go`); `ERROR_NOT_SUPPORTED`, `ERROR_INVALID_FUNCTION` or `errors.ErrUnsupported` on Windows (`startlock_windows.go`); never on other platforms (`startlock_other.go`). Any other lock error and `openChecked`'s SEC-05 refusals still exit 1. Regression test `TestStartLockUnsupportedFileSystem` (per-platform errors in `startlock_flock_test.go`, `startlock_windows_test.go`, `startlock_other_test.go`) injects each unsupported error and gets a release with no wait, checks `EIO` (Windows `ERROR_ACCESS_DENIED`) still fails, and takes the real lock afterwards; with the fallback disabled it fails ("acquire failed with lock …/serve.lock: operation not supported"). End to end, a scratch `go build -overlay` forcing flock to `ENOTSUP` (scratchpad `r1-f1/`, no tree file changed) now gives `serve --detach --port 0` exit 0, a live `server.json`, a second call attaching to the same pid, and `stop` exit 0. Docs: ARCHITECTURE §9 "Start lock" and the §15 overlap row, ADR-075, design decision 7, the `server-lifecycle` delta (requirement sentence and scenario "File system without advisory locks"), TRD FR-04, hooks/README.md, and the hook-contract and event-model skills.
    - N1: ADR-075, ARCHITECTURE §10, hooks/README.md, README, design Non-Goals, proposal "Out of scope" and the hook-contract skill now say a server stopped with `specwave stop` or crashed starts again on the next prompt, and that disabling the plugin (`/plugin`, or `claude plugin disable specwave@specwave`, checked with `claude plugin --help` on 2.1.336) keeps it off. To tell the user in the PR body and final report.
    - N2: CLAUDE.md "the first `UserPromptSubmit`" → "each `UserPromptSubmit`".
    - N3: ARCHITECTURE §15 "Windows without Git Bash" row names the async `UserPromptSubmit` start command, which fails on every prompt.
    - N4: "about 1.4 s" replaced by the measured range (81 to 553 ms to start across the stage 3 and review runs, one early run about 1.4 s; 50 to 85 ms to attach) in ARCHITECTURE §10, hooks/README.md and design.md.
    - N5: task 5.1 ticked with the seam evidence, rerun on the round 1 state.
    - N6: the ROADMAP.md row 54 edit goes into this round's amend.
    - N7: open by design, needs the PR run (Windows install matrix); the contended Windows path still has no test, and the unsupported-error classification on Windows is covered only by `GOOS=windows go vet` and the injected-error test compiled for Windows.
    - Rerun: `go vet ./...` exit 0 (also `GOOS=windows`, `GOOS=freebsd` for `./cmd/specwave`); `gofmt -l cmd internal` nothing; `go test -race -count=1 ./cmd/specwave` `ok` (97 s); `go test -race -count=1 ./...` every package `ok` (plus `internal/adapter/codex` without tests); `go test -count=1 ./internal/adapter/... ./internal/archtest/` `ok`; `pnpm --dir web exec vitest run --maxWorkers=4` 1327 pass, 1 skip; `openspec validate start-server-on-first-prompt --strict` valid; seam rerun (5.1) all PASS; `git diff --stat origin/main -- assets/logo docs/LOGO.md go.mod go.sum web/package.json web/pnpm-lock.yaml` empty. All with `GOTOOLCHAIN=go1.27.4`.
  - Stage 5 concluded again on the round 1 state: QA ship, security pass (6.1). Loop closed.
- [x] 6.3 Write the commit message (`start-server-on-first-prompt-commit.txt`) and the PR body (`PR-<nn>-start-server-on-first-prompt.md`) in the session scratchpad, per `openspec/config.yaml`. Neither carries an attribution trailer. Nothing is committed, pushed, or tagged by this change's roles; the orchestrator does that. Verify both files exist.
- [x] 6.4 Archive-time steps after merge (2026-12-10, orchestrator): PR #87 merged 402039c, CI 53 checks pass; the docs-keeper sweep found nothing to amend (`grep -rn -E 'exactly one hook|without error output|no user-visible'` matches only the TRD FR-06 text that quotes and corrects it, and the main `plugin-packaging` spec, which this archive merges); ADR-075 is Accepted; `specwave-security-reviewer` VERDICT: pass on the final state (6.1); worktree and branch cleanup per the archive guidance, no servers left. Task 5.2 stays open: the user's manual live Claude Code check.

## Workflow follow-up

- Non-blocking follow-up (N11): `cmd/specwave/stop.go` could say that the next prompt starts the server again (and that disabling the plugin keeps it off). Not changed in this change.
- Open, PR run: N7 and N9 (the Windows lock path runs only in the install matrix); task 5.2 stays a manual check by the user after merge.

- After merge, archive the change with a `specwave-security-reviewer` pass on the final state (SEC), and update ROADMAP row 54 to "archived".
- The new hook ships to users only with the next plugin release (0.1.1 or later). That needs a release branch, pins and a tag, each with the user's approval.
