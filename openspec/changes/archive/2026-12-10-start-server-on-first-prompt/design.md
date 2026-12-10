# Design

## Context

See proposal.md, section "Why". Today `hooks/hooks.json` starts the server only from the `async` `SessionStart` command (`serve --detach --quiet`, then `hook`). Every other FR-10 event except `SessionEnd` is an HTTP hook to `127.0.0.1:4777` (ARCHITECTURE §10, ADR-028).

Facts from the Claude Code hooks reference (read 2026-12-10, on the user's Claude Code 2.1.336):

- **Fields:** HTTP hooks accept `url`, `headers`, `allowedEnvVars`, `onFailure`, `if`, `timeout`, `statusMessage` and `once`.
- **Failures:** a connection failure is a non-blocking error. `onFailure` decides only whether the action goes ahead (`continue` or `block`). No field hides the notice.
- **`once: true`:** removes a hook "after its first successful run".
- **Silent success:** a command hook that exits 0 with no output shows nothing in the transcript.
- **Mid-session install:** a plugin installed during a session registers its hooks, but `SessionStart` has already fired. The docs do not say that `/reload-plugins` runs it again.
- **Not documented:**
  - whether `once` applies per session or per installation;
  - whether `once` and `async` can be combined;
  - whether a Claude Code version that predates `once` ignores the field.

  Task 1 checks these on the installed Claude Code before any wiring changes.

  Answered at task 2.1 (2026-12-10, Claude Code 2.1.336): the reference says `once` is "only honored for hooks declared in skill frontmatter; ignored in settings files and agent frontmatter", and a throwaway plugin showed plugin `hooks.json` ignores it too, with or without `async`. Decision 3 is revised accordingly.

## Accepted defaults (2026-12-10, user applied without override)

The user said "apply all" after seeing the open decisions, so every default this design proposes is accepted:

- Decision 1: the start handler sits on `UserPromptSubmit` only.
- Decision 2: it is `async`.
- Decision 3: the command is idempotent. Its fallback for a Claude Code that ignores `once` applies, because task 2.1 found plugin hooks ignore it: no `once`, the command runs on every prompt.
- Decision 4: the command text, with stdin closed, stdout and stderr discarded, and `|| true`.
- Decision 5: `hooks.command.json` gets the identical handler, after its forwarder.
- Decision 6: FR-06 is corrected to allow the harness's non-blocking notice, recorded as ADR-075 (the user's scope answer "D + akui di FR-06").
- Decision 7 (added at the stage 3 loop, 2026-12-10, under the same "apply all"): `serve` serializes starts of one project with an OS file lock. No new dependency, endpoint, config key, event kind, or CLI command; the only addition is the runtime file `.specwave/run/serve.lock`.

## Goals / Non-Goals

**Goals:**
- A session that skipped `SessionStart` gets a server on its first prompt, with no action by the user.
- The new hook adds no latency to a prompt, writes nothing Claude can read, and never fails visibly.
- FR-06 and the `plugin-packaging` spec describe what users really see.

**Non-Goals:**
- Hiding Claude Code's own notice while no server listens.
- Restarting a crashed server as a feature. Because the start command runs on every prompt (decision 3), a server stopped with `specwave stop` or one that crashed does start again on the next prompt (review round 1, N1); that is a consequence, not a goal, and disabling the plugin keeps the server off. Stated in ADR-075, ARCHITECTURE §10, hooks/README.md, and the README.
- Changing the port strategy (R1).
- Changing Windows wiring without Git Bash.

## Decisions

1. **Add a second handler on `UserPromptSubmit`, not on `PreToolUse` or every event.**
   - It is the first event of every interactive turn, so it covers the earliest point after a mid-session install.
   - `PreToolUse` would miss sessions that never use a tool.
   - Rejected: adding the command to every event, which costs a launcher process each time and breaks NFR-01.
2. **`async: true`.** The prompt never waits for a launcher, a first-run download, or the server's `/healthz` wait. This is the same reasoning as `SessionStart`.
3. **No `once`: an idempotent command that runs on every prompt** (revised at task 2.2, 2026-12-10).
   - In a session that already has a server, `serve --detach` attaches and exits 0. Running it on every prompt is therefore correct, at the cost of one background launcher process per prompt, with no prompt latency because the hook is `async`. Measured by `TestUserPromptStartSandbox`: about 66 to 85 ms to attach.
   - The proposal planned `once: true`. Task 2.1 found that Claude Code 2.1.336 honours `once` only in skill frontmatter and ignores it in settings files and plugin `hooks.json` (hooks reference, and a throwaway-plugin spike: the `once` hook ran on both prompts of one session). Setting an ignored field would only mislead, so the handler leaves it out. This is the fallback this decision already named: "if a Claude Code version ignores `once`, behaviour stays correct".
   - Rejected: a marker file in `.specwave/run/` to emulate `once`. It needs its own staleness rules and a SEC-05 check, and the attach path already makes repeated runs harmless.
4. **Command text:**

   ```
   [ -z "$CLAUDE_PROJECT_DIR" ] || cd "$CLAUDE_PROJECT_DIR" 2>/dev/null; "$CLAUDE_PLUGIN_ROOT/bin/specwave" serve --detach --quiet </dev/null >/dev/null 2>&1 || true
   ```

   - The `cd` prefix and the quoting are identical to the `SessionStart` and `SessionEnd` commands, so the contract test's quoting rules apply unchanged.
   - Stdout is discarded because plain stdout from a `UserPromptSubmit` command hook becomes Claude context.
   - Stderr is discarded because the launcher prints one stderr line when it cannot provide a binary, and `serve` prints one when port 4777 belongs to another process.
   - `|| true` keeps the exit code 0, so the hook can never be reported as failed.
   - Rejected: forwarding the `UserPromptSubmit` payload through `hook`, as `SessionStart` does. The HTTP handler already sends that event, and sending it twice would duplicate it in the log.
5. **`hooks.command.json` gets the same handler.**
   - In that file `UserPromptSubmit` is already a command forwarder, so the extra handler adds one more launcher process per prompt (decision 3), in the background.
   - Keeping both files' `UserPromptSubmit` start handler identical lets the parity test cover it.
   - Rejected: leaving it out. A mid-session install with `hooks.command.json` would then never start a server, although its forwarder is silent.
6. **Correct FR-06 rather than claim more than the harness gives.**
   - The guarantee becomes: never blocked, never altered, launchers and forwarder silent. A notice the harness prints for a failed HTTP hook is allowed.
   - This is the user's decision of 2026-12-10, recorded as ADR-075. ADR-075 extends ADR-028 and does not replace it: the HTTP transport stays.
7. **Serialize starts of one project in `serve` (stage 3 loop, 2026-12-10).**
   - Stage 3 measured `UserPromptSubmit` 57 to 94 ms after `SessionStart` under `claude -p` (2.1.336), inside an 81 to 553 ms start, so the start command routinely overlaps the `SessionStart` start. With a fixed port the loser's bind fails and it attaches. With `port: 0` (valid per docs/CONFIG.md, and a natural fit for `hooks.command.json`) each start bound its own port: 10 of 10 overlapping hook-command runs and 3 of 3 bare `serve --detach --port 0` pairs left two servers, and `server.json` named only one, so `stop`, `status` and `doctor` never saw the other. The cause predates this change; this change makes it routine.
   - `serve` takes an exclusive OS lock on `.specwave/run/serve.lock` (`syscall.Flock` on the Unix release targets and the BSDs, `LockFileEx` through `kernel32` on Windows, standard library only) before it reads `server.json`, and holds it through the bind, the token file, `server.json` and the store open, until `Serve` runs. A waiting start then finds a record whose `/healthz` answers and attaches. A detached parent takes the lock only for its own record check and releases it before starting the child.
   - Waits poll every 10 ms for up to 15 s (the hold includes store recovery); then `serve` exits 1 with one stderr line and starts nothing. A cancelled wait exits 1 silently.
   - A file system without advisory locks (review round 1, F1: `ENOTSUP`, `EOPNOTSUPP`, `ENOSYS`, or `ENOLCK` on Unix, as on some network and FUSE mounts and NFSv3 without `lockd`; `ERROR_NOT_SUPPORTED` or `ERROR_INVALID_FUNCTION` on Windows) is treated as no lock: `serve` starts unserialized, as in 0.1.0 and as on platforms with no lock, so the lock never stops a start that worked before. Only overlapping `--port 0` starts stay unguarded there; with a fixed port the loser's bind fails and it attaches. Any other lock error, and `openChecked`'s SEC-05 refusals, still exit 1.
   - The kernel drops the lock when the holder exits, so a crashed start leaves nothing stale and no staleness rule is needed. The file is empty, `0600`, checked like the other runtime files (no symlink, owned, one link), and never removed: removing a lock file reopens the race.
   - `stop`, `status`, `doctor` and `hook` do not take the lock; their behaviour is unchanged.
   - Rejected: documenting the limit or restricting `port: 0`, which would need a user decision and leaves `hooks.command.json` users exposed; an `O_EXCL` lock file, which needs staleness rules and a SEC-05 check of its own; a new dependency such as `golang.org/x/sys`.

## Flows

### HLD

The parts this change touches. The new handler and its path are marked NEW.

```mermaid
flowchart LR
  CC[Claude Code session] -->|SessionStart command, async| L[bin/specwave launcher]
  CC -->|"UserPromptSubmit command, async (NEW)"| L
  CC -->|HTTP hooks: UserPromptSubmit, PreToolUse, ...| API[serve: POST /v1/hooks/claude-code]
  L -->|serve --detach --quiet| S[specwave serve on 127.0.0.1:4777]
  S --- API
  API --> P[adapter, enrich, redact, store, projector, hub]
  P --> B[Browser dashboard]
```

### LLD

The first prompt after a mid-session install, applying decisions 1–4. Handlers of one event run in parallel, so the HTTP hook of that same prompt may still fail.

```mermaid
sequenceDiagram
  participant U as User
  participant CC as Claude Code
  participant L as bin/specwave (launcher)
  participant S as specwave serve
  U->>CC: /plugin install specwave@specwave
  Note over CC: hooks registered, SessionStart already fired, no server
  U->>CC: first prompt
  par HTTP handler
    CC->>S: POST /v1/hooks/claude-code (UserPromptSubmit)
    S--xCC: ECONNREFUSED, non-blocking notice, prompt goes ahead
  and start handler (async)
    CC->>L: serve --detach --quiet (stdin closed, output discarded)
    L->>S: start detached server, wait for /healthz
    L-->>CC: exit 0, no output
  end
  U->>CC: next prompt, tool calls
  CC->>S: POST /v1/hooks/claude-code
  S-->>CC: 200 {}
```

The start handler's decision path, applying decisions 3 and 4: every branch exits 0 silently.

```mermaid
flowchart TD
  A[UserPromptSubmit start handler] --> B{verified binary?}
  B -- no, download fails --> Z[exit 0, output discarded]
  B -- yes --> C{server.json names a live server of this user?}
  C -- yes --> D[attach, exit 0] --> Z
  C -- no --> E{port 4777 free?}
  E -- yes --> F[start detached server, wait for /healthz] --> Z
  E -- no --> G[serve exits 1 naming the holder] --> Z
```

### User flow

An engineer installs the plugin in a running session, applying decision 1.

```mermaid
flowchart LR
  I[Install plugin in running session] --> P[Type first prompt]
  P --> N{server listening?}
  N -- no --> O[At most one hook-failed notice on this prompt]
  N -- yes --> Q[No notice]
  O --> R[Later prompts: no notice, events reach dashboard]
  Q --> R
  R --> D[Open dashboard with /specwave]
```

### System flow

The order of work for the first prompt, applying decisions 2 and 4.

```mermaid
flowchart TD
  E[UserPromptSubmit fires] --> H1[HTTP hook POST to 127.0.0.1:4777]
  E --> H2[command hook, async]
  H2 --> CD[cd to CLAUDE_PROJECT_DIR]
  CD --> LA[launcher: PATH, verified cache, or pinned download]
  LA --> SV[serve --detach: daemon process, writes .specwave/run/server.json]
  SV --> HZ[wait for /healthz, exit 0]
  H1 --> R{connected?}
  R -- no --> NB[non-blocking error, prompt proceeds]
  R -- yes --> PL[ingest queue, pipeline, events.jsonl, SSE hub]
```

### Data stores

The stores the start handler reads and writes, applying decision 4. The HTTP path's stores are unchanged (ARCHITECTURE §6, §9).

```mermaid
flowchart LR
  C[~/.cache/specwave/version/specwave] -->|launcher verifies SHA-256| SV[serve --detach]
  SJ[.specwave/run/server.json] -->|read: attach if live| SV
  SV -->|write on start| SJ
  SV -->|write| TK[.specwave/run/token]
  SV -->|open, append| EV[.specwave/sessions/id/events.jsonl and meta.json]
```

Mermaid check: all six diagrams rendered without error with `npx -y @mermaid-js/mermaid-cli` (2026-12-10). Re-render after any edit.

## Risks / Trade-offs

- [`once` is ignored in plugin hooks] → Confirmed at task 2.1 on 2.1.336. The handler has no `once` and runs on every prompt, which is correct (decision 3).
- [One extra launcher process per prompt] → It is `async`, so the prompt never waits. Measured at task 3.4 (50 to 85 ms to attach; 81 to 553 ms to start a server across the stage 3 and review runs, one early stage 1 run about 1.4 s) and recorded in hooks/README.md.
- [Windows without Git Bash: the command fails in PowerShell on every prompt] → In that setup the HTTP hooks already fail on every event, because no server is started at all. This change adds at most one notice per prompt. The ARCHITECTURE §10 Windows note is updated to say so.
- [Two starts overlap in one project] → Serialized by the start lock (decision 7); covered by `TestBinaryConcurrentStartsLeaveOneServer` (4 at once, port 0) and the port-0 cases of `TestUserPromptStartSandbox`.
- [Another project's server holds 4777] → `serve` exits 1 silently because of the output redirection. `specwave doctor` and `/specwave status` still explain it.
- [The FR-06 wording now allows notices] → This is the user's decision. It is recorded in TRD FR-06, ADR-075, and the README, so nobody later reads the old claim as a regression test.

## Migration Plan

Ships with the next plugin version. A user on 0.1.0 who updates the plugin gets the new `hooks.json` when the session reloads plugins. Nothing to migrate.

Rollback: revert `hooks/hooks.json` and `hooks/hooks.command.json`. The binary is unchanged.
