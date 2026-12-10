# Proposal

## Why

The plugin starts the server only from its `SessionStart` command hook. Claude Code activates a plugin's hooks as soon as it is installed mid-session, but it does not run `SessionStart` again.

The first user of v0.1.0 hit this on 2026-12-10 with Claude Code 2.1.336. They installed the plugin at 05:38:00, and the server first ran at 05:38:50, only because they ran `/specwave` themselves. Until then every event (`UserPromptSubmit`, `UserPromptExpansion`, `PreToolUse`, `PostToolUse`, `Stop`) printed `<event> hook failed: the request failed (ECONNREFUSED)` in the transcript.

The same investigation found that FR-06's acceptance claim no longer matches what users see:

- FR-06 says a killed server leaves the agent "without error output". That was checked on 2.1.332 by reading stderr of a non-interactive run.
- In the interactive UI, Claude Code reports every HTTP hook that cannot connect as a non-blocking error.
- The hooks reference documents no field that hides it: `onFailure` only chooses `continue` or `block`.

## What Changes

- **Start on the first prompt:** `hooks/hooks.json` gains a second `UserPromptSubmit` handler. It is an `async` command hook that runs `bin/specwave serve --detach --quiet` from `$CLAUDE_PROJECT_DIR` with stdin closed, stdout and stderr discarded, and `|| true`.
  - A session whose `SessionStart` hook never ran (plugin installed mid-session, `/reload-plugins`) gets a server on its first prompt.
  - A session whose server is already up attaches to it, which costs one background launcher process per prompt (FR-04). Claude Code ignores `once` in plugin hooks (task 2.1), so the command runs on every prompt and relies on `serve --detach` attaching.
  - The existing HTTP `UserPromptSubmit` hook stays. Handlers of one event run in parallel, so at most that first prompt can still show one notice.
- **FR-06 says what users actually see:**
  - While no server is listening, Claude Code may show a non-blocking `hook failed` notice for each HTTP hook.
  - The agent, its tools, and its prompts are never blocked or altered.
  - The launchers and the forwarder stay silent as before.
  - The `plugin-packaging` scenario "Server down mid-session" is corrected to match.
- **Overlapping starts leave one server (added at the stage 3 loop, 2026-12-10):** the start command often runs while the `async` `SessionStart` start is still starting a server. With port `0` each start bound a port of its own, so two servers ran and `server.json` named one. `serve` now serializes starts of one project with an OS file lock on `.specwave/run/serve.lock` (decision 7 in design.md).
- **`hooks.command.json`:** gets the same first-prompt handler, so the two files keep their `SessionStart`/`SessionEnd` parity and their behaviour matches.
- **Docs:**
  - README install steps: install, then start a new session, or run `/specwave` once in the current one.
  - `hooks/README.md` facts: `once`, and how HTTP hook failures are reported in the UI.
  - ARCHITECTURE §10 and a new ADR-075 that extends ADR-028.
  - TRD FR-06 and R1.

Out of scope:

- Silencing the notices while a server is down mid-session, after `specwave stop` or a crash. That would need every event to go through command hooks, which `hooks.command.json` already offers as opt-in. Making it the default breaks NFR-01's 20 ms budget (ARCHITECTURE §10 measured p50 49 ms). User decision 2026-12-10: keep HTTP hooks and document the notice.
- Restarting a crashed server as a feature. Because the start command runs on every prompt, a server stopped with `specwave stop` or one that crashed starts again on the next prompt (review round 1, N1); disabling the plugin keeps it off.
- Windows without Git Bash, which still needs its own wiring decision (ARCHITECTURE §10).

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `plugin-packaging`, three requirements change:
  - "Event coverage": `UserPromptSubmit` has two handlers, the HTTP hook and the first-prompt command hook.
  - "Server started and session forwarded on session start": adds a requirement and scenario for a session whose `SessionStart` did not run.
  - "Fail-open launcher": the "Server down mid-session" scenario allows the harness's non-blocking notice and still forbids any block or altered action.
- `server-lifecycle`, one requirement changes (added at the stage 3 loop):
  - "Idempotent start": overlapping starts in one project are serialized, so they leave one server on any port, `0` included.

## Impact

- **Owner:** harness-adapter (`hooks/`, plugin tests), with docs-keeper for TRD, ARCHITECTURE, README, CLAUDE.md, and skills. The start lock in `cmd/specwave` (stage 3 loop) is go-backend code, applied in this change because the new hook makes the overlap routine.
- **Depends on:** all archived:
  - 04 `add-claude-code-plugin` (2026-11-29);
  - 33 `add-hook-forwarder` (2026-12-03);
  - 34 `add-specwave-skill` (2026-12-03).
- **Covers:**
  - FR-04 (server starts on demand), FR-06 (fail open, wording corrected) and FR-10 (event coverage);
  - G1 (first-run experience), NFR-01 (no new process on HTTP-hooked events) and R1.
- **SEC:** yes. This changes `hooks/hooks.json` and `hooks/hooks.command.json`, which run the launchers. The security reviewer checks the following:
  - no new stdout that could become Claude context;
  - no download on any hook path other than the existing `serve`;
  - the command still `cd`s only to `$CLAUDE_PROJECT_DIR` and quotes it.
- **Paths:**
  - `hooks/hooks.json`, `hooks/hooks.command.json`, `hooks/README.md`;
  - `internal/adapter/claudecode/plugin/hooks_test.go`, plus the `TestHookHandlers` table and the parity test;
  - `README.md`, `docs/TRD.md`, `docs/ARCHITECTURE.md`, `CLAUDE.md`;
  - `.claude/skills/specwave-hook-contract/SKILL.md`, `.claude/skills/specwave-invariants/SKILL.md`;
  - `openspec/ROADMAP.md`;
  - added at the stage 3 loop: `cmd/specwave/serve.go`, `rundir.go`, `safefs.go`, new `startlock.go`, `startlock_flock.go`, `startlock_windows.go`, `startlock_other.go`, `startlock_test.go`, `serve_test.go`; `docs/CONFIG.md`; `.claude/skills/specwave-event-model/SKILL.md`.
- **Docs this contradicts or resolves:**
  - TRD FR-06 acceptance ("without error output"), corrected;
  - TRD FR-10 ("every event arrives as an HTTP hook except…"), still true, with a note on the extra start handler;
  - TRD §13 R1;
  - ARCHITECTURE §10: hook wiring paragraph, "Why `SessionStart` and `SessionEnd` are command hooks", hooks.command.json bullet;
  - ARCHITECTURE §16: new ADR-075, which extends ADR-028 and does not replace it;
  - README "Install";
  - CLAUDE.md "Fail open" bullet and data-flow line;
  - `specwave-hook-contract` and `specwave-invariants` skills.
- **New endpoint, config key, event kind or CLI command:** none. One new runtime file, `.specwave/run/serve.lock` (empty, `0600`, never removed).
- **Roadmap:** adds row 54 under "Post-v0.1 fixes".
