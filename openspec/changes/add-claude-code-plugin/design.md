# Design

## Context

See proposal.md. ARCHITECTURE §10 gives the `hooks.json` wiring. The port is fixed at 4777 because HTTP hook `url` interpolation is undocumented (R1). Stage 4 on Claude Code 2.1.332 found two facts: HTTP `SessionStart` hooks are skipped, and a failed `SessionEnd` HTTP hook prints a `connect ECONNREFUSED` line to the user, which breaks FR-06. Both events therefore go through the `specwave hook` forwarder from `add-hook-forwarder` (ADR-028, user decision 2026-11-28).

## Goals / Non-Goals

**Goals:** two-command install; hooks that never block; launcher with no runtime beyond `sh` and `curl`, or PowerShell alone (.NET APIs, no module cmdlets).

**Non-Goals:** the real `/specwave` skill (later change); Homebrew and `curl | sh` installers; dynamic ports.

## Decisions

- **Pinned checksums in `bin/checksums.txt`**, written at release time for the five FR-03 targets by `scripts/pin-checksums.sh`, from the release's `checksums.txt` or the asset directory. Alternative: fetch `checksums.txt` from the release. Rejected: an attacker who controls the release controls both.
- **Release assets are raw binaries plus archives** (user decision 2026-11-28, owned by `add-release-pipeline`). The launchers download the raw binary `specwave_<version>_<os>_<arch>` (`.exe` on windows) from `…/releases/download/v<version>/`, so a cached copy can be re-verified against its pinned SHA-256 on every run with no `tar` or `unzip`.
- **Version from `plugin.json`**, read by the launcher with `sed` or a PowerShell regular expression to avoid a `jq` dependency. A version outside `[0-9A-Za-z.+-]` is refused.
- **Atomic cache write:** download to a temp file in the cache directory, verify, `chmod 0755`, check that it runs and reports the version, then rename.
- **SessionStart and SessionEnd through the forwarder (ADR-028).** `SessionStart` is one command, `serve --detach --quiet </dev/null; hook || true`. Handlers of one event run in parallel, so start-then-forward must be one command; `</dev/null` leaves the payload on stdin for `hook`. `SessionEnd` is `hook || true` with timeout 3, which leaves room for the launcher around the forwarder's 2 s budget. Both are prefixed with `[ -z "$CLAUDE_PROJECT_DIR" ] || cd "$CLAUDE_PROJECT_DIR" 2>/dev/null;` so `serve` and `hook` agree on the project's `.specwave/run/server.json` even after the session has changed directory. The variable is read from the environment and not substituted into the string, so a path with quotes cannot break the command. Every other FR-10 event stays an HTTP hook. The earlier "command hook first, HTTP hook second in one group" decision is withdrawn: the order is not guaranteed.
- **D1 `async` SessionStart.** Claude Code waits for synchronous `SessionStart` hooks before the first response, and a timeout would kill a first-run download. `async: true` never delays the session; the harness applies no timeout to it, so the launcher bounds its own download (`--connect-timeout 10 --max-time 300`, 100 MiB cap).
- **D2 `|| true` in every command.** The launcher `exec`s the binary, so the binary's exit code passes through. Claude needs that when it runs `specwave …` through the Bash tool, and the hook commands must never fail. The launcher itself exits 0 whenever it cannot provide a binary.
- **D3 `hook` never downloads and is silent.** For the `hook` subcommand the launcher skips the download, and it prints its failure line only with `SPECWAVE_DEBUG=1`, matching the forwarder (Claude Code shows hook stderr to the user). On macOS, with a verified binary cached, the `hook` path takes about 90 ms, far inside the 3 s `SessionEnd` timeout. The first run of a newly written binary can take about 0.7 s while the OS scans it. The first `SessionStart` downloads; a later `SessionStart` or `SessionEnd` finds the cache.
- **D5 cache path** `${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/` on every OS, Windows included. A relative `XDG_CACHE_HOME` is ignored. Directories are created `0700`, the binary is `0755`.
- **D6 `SPECWAVE_RELEASE_BASE_URL`** replaces the download base for tests and mirrors. The pinned checksums still apply. Only when it is set do the launchers accept `http`/`file` URLs; the default is HTTPS only.
- **D7 a binary on `PATH` is trusted by its version string** (`<name> <version>` from `specwave version`), not by checksum, so a user's own build works (user decision 2026-11-28). Empty and relative `PATH` entries are skipped, because they resolve against the project directory. The launcher's own directory is skipped too. The probe runs with `SPECWAVE_LAUNCHER_PROBE=1`, which makes any launcher copy exit at once, so two launchers cannot recurse.
- **D8 Windows on Arm uses the amd64 asset** under emulation; FR-03 ships no windows/arm64.
- **D9 name copies.** The name appears in `bin/specwave`, `bin/specwave.ps1`, `scripts/pin-checksums.sh`, `plugin.json`, `marketplace.json` and the `hooks.json` launcher path. `TestLauncherConstants` and the manifest tests tie them to `internal/brand.Name`, so an R6 rename cannot leave one behind.
- **D10 Windows shell.** A shell-form command hook runs through Git Bash on Windows. There `bin/specwave` hands over to `bin/specwave.ps1` with `-NoProfile -ExecutionPolicy Bypass`. Without Git Bash the command runs in PowerShell and fails. The failure is silent for the async `SessionStart`; `SessionEnd`'s failure is a non-blocking hook error. Supporting that setup needs a separate wiring decision.
- **D11 stdin.** Neither launcher reads stdin, so the forwarder receives the payload unchanged. `bin/specwave.ps1` relies on `& $bin @args` passing PowerShell's own stdin to the native child; Windows CI checks this with the `hook` stdin case.
- **D12 no `WorktreeCreate` or `WorktreeRemove` hook.** A `WorktreeCreate` hook replaces Claude Code's worktree creation and must return `worktreePath` (HTTP) or print the path (command); a failed hook makes creation fail. `WorktreeRemove` fires only for worktrees such a hook created. FR-75 uses the agent's `cwd`.
- **D13 launcher hardening (security review, loop round 4).**
  - A `PATH` candidate gets about 1 s to answer `version`, then is killed. Its output goes to a temp file, so a child it leaves running cannot hold the launcher. A newly downloaded binary gets 10 s, for a first-run OS scan.
  - `PATH` is reduced to absolute entries (fully qualified in PowerShell) before any command runs.
  - For `hook`, all stderr is discarded unless `SPECWAVE_DEBUG=1`, and the binary runs as a child so the hook exits 0 even when it cannot start.
  - The cache is used only when its `specwave/` and `<version>/` directories are real (not symlinks or junctions) and, off Windows, owned by the user without group or other write.
  - `mktemp` creates the download temp file.
  - `curl -q` ignores `~/.curlrc`. PowerShell requires the final download address to be HTTPS and caps it at 100 MiB.
  - `.gitattributes` keeps the plugin files LF.
- **D14 `$CLAUDE_PLUGIN_ROOT` in the hook commands.** Both hook files write `"$CLAUDE_PLUGIN_ROOT/bin/specwave"`, and the tests reject `${`.
  - **The plugin root is still substituted.** QA's live runs on 2.1.332 (2026-11-29) show that Claude Code substitutes the unbraced `$CLAUDE_PLUGIN_ROOT` into the command text too, as it does `${CLAUDE_PLUGIN_ROOT}`. Only `$CLAUDE_PROJECT_DIR` stays literal and is read by the shell from the environment.
  - **Effect.** The "a quote cannot break the command" guarantee covers the project directory only. The plugin root is Claude Code's own cache path, so the residual risk is a home directory whose path contains a double quote.
  - **Kept anyway.** The form works and is no worse than the braced one.
  - **Rejected: `"$(printenv CLAUDE_PLUGIN_ROOT)/bin/specwave"`.** It would read the path from the environment at run time, but that `CLAUDE_PLUGIN_ROOT` is exported to the hook process is documented and not yet proven live, and the form needs its own live run before it can replace the current one.
- **ADRs.** The launcher lookup, trust, and pinning decisions (pinned checksums, raw assets, D3, D5, D7, D13) are ARCHITECTURE ADR-029; D12 is ADR-030.
- **Field names validated** against the live hooks reference; the reference date and the facts relied on are recorded in a comment-free `hooks/README.md`.

## Flows

### HLD

The plugin files (new) between Claude Code and the specwave binary, and where the binary comes from (decisions: pinned checksums, forwarder for the session events).

```mermaid
flowchart LR
  cc["Claude Code"] -- "loads" --> pl["plugin: .claude-plugin/plugin.json, hooks/hooks.json (new)"]
  pl -- "SessionStart, SessionEnd command hooks" --> la["bin/specwave or bin/specwave.ps1 launcher (new)"]
  la -- "exec" --> sw["specwave serve --detach --quiet, then specwave hook"]
  la -- "download if missing, never for hook" --> gh["GitHub Releases raw binary"]
  la -- "verify against" --> ck[("bin/checksums.txt (new)")]
  la <--> cache[("~/.cache/specwave/version/")]
  pl -- "other events: HTTP POST /v1/hooks/claude-code" --> srv["specwave server"]
  sw -- "serve starts, hook POSTs" --> srv
  sk["skills/specwave/SKILL.md placeholder (new)"] --- pl
```

### LLD

Launcher decision path; every failure branch exits 0 (decisions: version from `plugin.json`, atomic cache write, D3, D7).

```mermaid
flowchart TD
  s["bin/specwave args"] --> v["read version from plugin.json"]
  v --> p{"specwave of this version on PATH?"}
  p -- yes --> run["exec it with args"]
  p -- no --> c{"cached binary matches pinned SHA-256?"}
  c -- yes --> run
  c -- no --> hk{"subcommand is hook?"}
  hk -- yes --> f0["exit 0, silent unless SPECWAVE_DEBUG=1"]
  hk -- no --> d{"download asset for OS and arch"}
  d -- "network error" --> f1["stderr one line, exit 0"]
  d -- ok --> h{"SHA-256 equals pinned value in bin/checksums.txt?"}
  h -- no --> f2["delete temp file, stderr mismatch, exit 0"]
  h -- yes --> mv["chmod 0755, version check, rename into cache"] --> run
```

How a session start brings the server up and forwards the event (decisions: SessionStart through the forwarder, D1).

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant L as bin/specwave
  participant S as specwave server
  CC->>L: SessionStart async command, payload on stdin
  Note over CC: session continues at once
  L->>L: cd CLAUDE_PROJECT_DIR
  L->>S: serve --detach --quiet with stdin closed
  S-->>L: /healthz up
  L->>S: hook POSTs the SessionStart payload
  alt no binary or server down
    L-->>CC: exit 0, nothing printed
  end
```

### User flow

The install experience from the engineer's side (decision: two-command marketplace install).

```mermaid
flowchart LR
  a["Engineer runs /plugin marketplace add santekno/specwave"] --> b["runs /plugin install specwave@specwave"]
  b --> c["starts a session"]
  c --> d["launcher finds or fetches verified binary"]
  d --> e["server running, /specwave available"]
  d -. "any failure" .-> f["session works without dashboard, no visible error"]
```

### System flow

Hook registration as Claude Code sees it (decision: event coverage and timeouts per FR-10, ADR-028).

```mermaid
flowchart LR
  hj["hooks/hooks.json"] --> ss["SessionStart: async command serve then hook"]
  hj --> se["SessionEnd: command hook, timeout 3"]
  hj --> obs["PreToolUse, PostToolUse, PostToolUseFailure, SubagentStart, SubagentStop, UserPromptSubmit, UserPromptExpansion, TaskCreated, TaskCompleted, Stop, Notification: HTTP timeout 2"]
  hj --> pr["PermissionRequest: HTTP timeout 150"]
  ss --> fw["specwave hook forwarder, port from .specwave/run/server.json"]
  se --> fw
  obs --> url["http://127.0.0.1:4777/v1/hooks/claude-code"]
  pr --> url
  fw --> url
```

### Data stores

Files the launcher reads and writes (decisions: atomic cache write, pinned checksums in the plugin, D5).

```mermaid
flowchart LR
  pj[("plugin.json: version")] -- read --> la["launcher"]
  ck[("bin/checksums.txt: pinned SHA-256")] -- read --> la
  gh["release raw binary"] -- download --> tmp[("cache temp file")]
  tmp -- "verify then rename" --> bin[("~/.cache/specwave/version/specwave 0755")]
  la -- "re-verify, exec" --> bin
```

## Risks / Trade-offs

- [Hook schema drift] → contract test parsing `hooks.json` against the event list; re-check on each Claude Code minor.
- [Download on first session adds latency] → the `SessionStart` command is async; the first session may miss early events, acceptable.
- [PowerShell execution policy blocks `.ps1`] → `-ExecutionPolicy Bypass` from the POSIX launcher; a Group Policy can still block it; the launcher exits 0 either way.
- [Tagged commit cannot pin its own binaries] → `add-release-pipeline` must either build reproducibly and pin before tagging, or point the marketplace at a later commit.
