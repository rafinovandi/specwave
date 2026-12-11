<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo/specwave-lockup-dark.svg">
    <img src="assets/logo/specwave-lockup.svg" alt="Specwave" height="52">
  </picture>
</p>

<h1 align="center">Specwave for OpenSpec</h1>

<p align="center">Watch an OpenSpec change go from explore to archive: every stage, sub-agent, hand-off and approval, live.</p>

---

> **Status: pre-release.** Every v0.1 feature below builds from source (see [Development](#development)), but nothing is installable from a release yet: no version has been tagged, `bin/checksums.txt` pins no binary, and the npm package is unpublished. From a checkout you get the `serve`, `stop`, `hook`, `status`, `doctor`, `export`, `replay`, `demo`, and `version` commands; hook ingest into a local event log; the live dashboard (crew canvas, message stream, stage pipeline, change board, worktree labels, approval inbox, the steering composer behind `interaction.steer`, replay, HTML export, English and Bahasa Indonesia); and the Claude Code plugin files (manifests, `hooks/hooks.json`, the `/specwave` skill, and the `bin/` launchers), which can be tried from a checkout.

To preview the landing page, open `site/index.html` in a browser, or enable GitHub Pages for this repository (branch `main`, folder `/`) and visit `/site/`.

Specwave for OpenSpec is a local, real-time dashboard for spec-driven development with [OpenSpec](https://github.com/Fission-AI/OpenSpec) and a crew of coding sub-agents. It is a companion plugin for your agent harness plus one small binary. Claude Code is supported first.

Specwave for OpenSpec is a companion to OpenSpec and is not affiliated with or endorsed by the OpenSpec project; OpenSpec is a project of Fission AI.

> **Not SpecWeave.** This project is unrelated to [SpecWeave](https://spec-weave.com/) (`specweave` on npm), a separate tool with a similar name. Specwave for OpenSpec is published under the `@santekno` scope: the npm package is `@santekno/specwave` and the repository is `santekno/specwave`.

## What v0.1 will include

This list mirrors the scope table in [docs/TRD.md §3.1](docs/TRD.md#31-in-scope-for-v01), one bullet per row.

- **Distribution**: a Claude Code plugin, an npm launcher (`npx @santekno/specwave`), and GitHub Release binaries.
- **Ingest**: Claude Code hooks over HTTP; `SessionStart` and `SessionEnd` through the `specwave hook` command forwarder.
- **Stage tracking**: Explore → Propose → Specs → Design → Tasks → Apply → Verify → Archive for each change, detected from skill names and Bash commands and reconciled against `openspec status --all --json`.
- **Crew**: the orchestrator and every sub-agent as a tree, with who spawned whom, status, current activity, files touched, change task progress, the last message to the agent, a light animation on running cards, running and blocked counts, a run group as a head card with a sub-card per run, and Claude Code workflow runs as groups; zoom, pan, and fit; agent detail as a drawer over a roomier canvas.
- **Messages**: every brief, report, relay, follow-up, resume, and error; hand-offs animated along the drawn wires, card by card, for messages and for agent starts and finishes; the latest prompt with the agents it started.
- **Metering**: peak context tokens and the model per agent, read from transcripts.
- **Approvals**: approve or deny a permission request from the browser, with fallback to the terminal.
- **Steering** (experimental flag): queue a note for one running sub-agent, delivered at its next hook, or soft-pause it, without touching the terminal.
- **Change board**: every change grouped by phase, with task progress from the OpenSpec CLI.
- **Worktrees**: the worktree and branch on each agent card.
- **Output**: the live server, a redacted HTML export, replay, and a bundled demo session.
- **UI**: a single page with light and dark themes, in English and Bahasa Indonesia. Switch language from the header (the choice is remembered in that browser); `ui.language` (`en`, `id`, or `auto`, default `auto`) sets the start language.

## Install

To try it from a checkout instead, see [Trying the plugin from a checkout](#trying-the-plugin-from-a-checkout).

```bash
# inside Claude Code
/plugin marketplace add santekno/specwave
/plugin install specwave@specwave

# or
npx @santekno/specwave serve    # live dashboard on 127.0.0.1:4777
npx @santekno/specwave --demo   # replay a bundled session, no agent needed
specwave demo                   # the same with an installed binary (read-only, on a free port)

# or, on macOS and Linux: the binary into ~/.local/bin, checked against the release's checksums.txt
curl -fsSL https://raw.githubusercontent.com/santekno/specwave/main/scripts/install.sh | sh
```

A bare `npx @santekno/specwave` passes no arguments, so the binary prints its usage and exits `2`; add `serve` for the dashboard or `--demo` for the demo.

Every release carries a raw binary and an archive per platform, `checksums.txt`, a cosign signature, SBOMs, and a provenance attestation; [docs/RELEASING.md](docs/RELEASING.md#verifying-a-release-users) shows how to verify them.

On the next session start the plugin's launcher downloads the binary for your platform once, checks its SHA-256 against the value pinned in the plugin, caches it in `~/.cache/specwave/<version>/` (or under `$XDG_CACHE_HOME`), and starts the server in the background. A `specwave` of the same version already on your `PATH` is used instead. If anything goes wrong the session carries on without the dashboard; set `SPECWAVE_DEBUG=1` to see why. On Windows the plugin's hooks need Git Bash.

Claude Code does not run `SessionStart` again for a plugin installed during a session. After `/plugin install`, start a new session, or run `/specwave` once in the current one; otherwise the first prompt starts the server in the background (a `UserPromptSubmit` hook runs `serve --detach --quiet`, and attaches when one already runs). While no server listens, Claude Code may show a non-blocking `<event> hook failed … (ECONNREFUSED)` notice: your agent is never blocked or altered, and `/specwave status` or `specwave doctor` tells you why no server is running. Because that hook runs on every prompt, a server you stop with `specwave stop` (or one that crashed) starts again on your next prompt; to keep it off, disable the plugin with `/plugin` or `claude plugin disable specwave@specwave`. After you upgrade the plugin, the same hook replaces a server of an older version on its own: it stops that server, as `specwave stop` does, and starts the new one, so there is nothing to stop by hand (a server of the same or a newer version, or a local `make build`, is kept; if the old one cannot be stopped it stays, and `specwave status` or `specwave doctor` says it is older). Open the dashboard link from `specwave serve --open` again afterwards, because the new server has a new token.

To uninstall:

```bash
# inside Claude Code
/plugin uninstall specwave@specwave
/plugin marketplace remove specwave
```

Removing the marketplace also uninstalls the plugin. The cached binary stays in `~/.cache/specwave/` (or `$XDG_CACHE_HOME/specwave/`); delete that directory to remove it too.

### Using the skill

In Claude Code, run `/specwave:specwave` (or `/specwave` while no other command has that name). It reads `specwave status --json` and offers three actions; you can name one directly:

```text
/specwave dashboard   # start or attach to the server, print the dashboard link, open the browser
/specwave export      # write a redacted HTML export of the latest session
/specwave status      # server, session, and one line per change with its stage
```

The export leaves out prompts, tool input and output, and message text unless you ask for them in the same request. All three work with no OpenSpec change active. If the binary is missing the skill says so and the session carries on.

## Compatibility

- **OpenSpec CLI:** 1.11 to 2.3 is supported; Specwave is tested with 2.3.0 (recorded output of 1.11.0, 1.17.0, 2.2.0, and 2.3.0). 1.11 is the floor because it is the first release with `openspec status --all --json`. One table in the binary holds the range; `specwave doctor` and the dashboard read the same one.
- **Notices** (never a refusal; the crew view always works and every field the CLI prints is still read): `version_below_supported` (older than 1.11: stages may be missing or wrong), `version_above_tested` (2.4 or later: shown as the command reports them), `version_unknown` (the version could not be read). A supported version shows no notice.
- **Claude Code:** 2.1.307 or later.

## Troubleshooting

If the dashboard shows nothing, run these from the project directory. Both only read: they never start the server, change a setting, edit a hook file, or write to the event log.

```bash
specwave status          # running or not, port, pid, version, dashboard URL, current session and event count, each change's current stage
specwave status --json   # the same as one JSON object: running, port, pid, version, url, session, changes
specwave doctor          # one line per check; each failure prints its reason and one command that fixes it
```

`status` never prints the token: the URL it shows has no `#token=` part, so run `specwave serve --open` for a signed-in tab. To show the session and changes it reads the token from `.specwave/run/token`, only when that file and its directories are private to you, and sends it to the server on `127.0.0.1` only. With no server it says so within a second.

`doctor` checks the Claude Code version (2.1.307 or later), the OpenSpec CLI (1.11 to 2.3 supported; a missing, older, newer, or unknown OpenSpec is only a warning, the crew view works without it), who holds the port, that the plugin's hooks are registered for every event Specwave needs, the modes under `.specwave/`, and the server's health. It exits 1 when a check failed. The commands it can print:

| Check | Fix it prints |
|---|---|
| Claude Code too old | `claude update` |
| OpenSpec missing or older than 1.11 (warning) | `npm install -g @fission-ai/openspec@latest` |
| Port held by another process or another project's server | `kill <pid>` (Windows: `taskkill /PID <pid>`), or when the OS does not name the process, or names another process than the pid another server's `/healthz` claims, `lsof -nP -iTCP:<port> -sTCP:LISTEN` (Windows: `netstat -ano -p TCP \| findstr :<port>`) |
| Hooks not registered | `claude plugin marketplace add santekno/specwave`, `claude plugin install specwave@specwave`, `claude plugin enable specwave@specwave`, or `claude plugin update specwave@specwave`, whichever applies |
| HTTP hooks send to port 4777 but `port` is another value (warning) | none; set `port: 4777`, or wire the command hooks of `hooks/hooks.command.json`, which reach any port |
| `.specwave/` open to other users | `chmod -R go-rwx .specwave` (Windows: `icacls .specwave /inheritance:r /grant:r %USERNAME%:(OI)(CI)F`) |
| `.specwave/config.yaml` readable by other users (warning; writable by them fails) | `chmod 600 .specwave/config.yaml` |
| `.specwave/` entry that is a symlink or not a directory or file, or an unusable server record (including one that names a host that is not an address of this machine, which is never contacted) | `rm -f <path>` with the path relative to the project, only when it is letters, digits, `.`, `_`, `-`, `/`, or a space (on Windows also `\`, and no path part may end in a space or a dot) and does not start with `-`, in quotes only when it holds a space (Windows: `del "<path>"`, or `rmdir "<path>"` for a link to a directory); for a name that cannot be printed safely, `find .specwave ! -type d ! -type f -exec rm -f {} +` (Windows: `dir /AL /S .specwave`, which lists the links). The reason line shows a name as it is only when it is on that allowlist with no space and at most 160 characters; any other name is escaped and double-quoted, and cut at 160 characters with `...`. No reason prints the project path (except as the start of another path, such as a sibling `<project>-claude/settings.json`, shown as it is), the text of `.specwave/config.yaml`, or a run of spaces, so a reason cannot pass for a fix line |
| Server check refuses `.specwave/`, `run/`, or a run file (a symlink, the wrong type, owned by another user, or hard-linked) | the same remove command for that entry, never a `chmod`; `rm -r '<path>'` for a directory, with `sudo` when another user owns it (Windows: `rmdir /S "<path>"`) |
| No server, or a stale record | `specwave serve --open` |
| A server record that could not be checked, because this machine's interfaces could not be listed while its pid runs (`serve` and `stop` keep it) | `specwave doctor` (run it again once they can be listed; nothing is removed) |
| A check that could not run | `specwave doctor` (run it again) |

The Windows fixes are Command Prompt (cmd.exe) commands. Run them there, not in PowerShell, where `del` and `rmdir` mean `Remove-Item`.

## Development

Needs Go 1.23 or later and `make`. The web UI also needs Node 20.19 or later and pnpm (the version is pinned in `web/package.json`). Without them, `go build` still works and embeds a placeholder page instead of the dashboard.

```bash
make build                         # web UI (pnpm --dir web build), then static binary at dist/specwave (CGO_ENABLED=0)
make lint test                     # go vet, gofmt check, Go-module licence check, go test -race ./..., plus pnpm web lint and test once web/node_modules exists
make smoke                         # binary under 25 MB and GET / serves the built UI with a CSP
make release-snapshot              # GoReleaser snapshot of a release into dist/release/assets (needs goreleaser v2; never signs or publishes)
./dist/specwave version

# serve and stop act on the current directory; runtime files go in .specwave/
./dist/specwave serve              # foreground on 127.0.0.1:4777; Ctrl-C stops it
./dist/specwave serve --detach     # background; logs to .specwave/run/server.log
./dist/specwave serve --port 0     # pick a free port; it is recorded in .specwave/run/server.json
./dist/specwave stop
```

While `serve` runs, the live dashboard is at `http://127.0.0.1:<port>/`, 4777 by default. It needs the token in the `#token=…` link that a foreground `serve`, or `serve --open`, prints; without it the page shows offline. `./dist/specwave demo` shows it with the bundled demo session, no agent needed. A second `serve` in the same project attaches to the running server instead of starting another. `make clean` removes `dist/`, `web/dist`, `web/dist-export`, and the staged copies in `internal/web/bundle/dist` and `internal/web/bundle/export/dist`. Settings come from flags, `SPECWAVE_*` variables, `./.specwave/config.yaml`, and `~/.config/specwave/config.yaml`; see [docs/CONFIG.md](docs/CONFIG.md).

### Running on another port

The default hooks are HTTP hooks fixed to port 4777, because Claude Code cannot put a variable port in a hook URL. On any other port, hooks go through `specwave hook`, a command that reads one hook payload on stdin, finds the port in `.specwave/run/server.json` in the current directory, forwards the payload to `127.0.0.1`, and prints the server's reply. It always exits 0 and prints nothing when anything goes wrong.

```bash
./dist/specwave serve --port 5900 --detach      # the port is recorded in .specwave/run/server.json
./dist/specwave hook < testdata/hooks/claude-code/2.1.332/pre-tool-use-bash-subagent.json
SPECWAVE_DEBUG=1 ./dist/specwave hook < testdata/hooks/claude-code/2.1.332/stop.json   # one diagnostic line on stderr
./dist/specwave stop
```

Run `hook` from the same directory as `serve`. The server answers `200` with an empty body or `{}`, so `hook` prints nothing for an observational event; with `SPECWAVE_DEBUG=1` it reports the request it made, which shows the payload reached the server. Without a server it reports `no server for this project`.

For Claude Code, `hooks/hooks.command.json` registers every hook event as `"$CLAUDE_PLUGIN_ROOT/bin/specwave" hook || true`, run from the project root (`$CLAUDE_PROJECT_DIR`), with timeouts 3 s, and 160 s for `PermissionRequest`. The plugin then follows whatever port the server recorded. Each event then costs one process start (p99 under 30 ms measured). The plugin's default `hooks/hooks.json` uses `specwave hook` only for `SessionStart` and `SessionEnd`, run from the project root (`$CLAUDE_PROJECT_DIR`), and HTTP hooks to port 4777 for every other event.

### Trying the plugin from a checkout

No release exists yet, so the launcher (`bin/specwave`) cannot download a binary; it uses a `specwave` on your `PATH` whose version matches `.claude-plugin/plugin.json`. Build one with that version and add a local marketplace:

```bash
make build VERSION=0.2.0                 # must match "version" in .claude-plugin/plugin.json
export PATH="$PWD/dist:$PATH"            # in the shell you start Claude Code from
claude plugin marketplace add "$PWD"
claude plugin install specwave@specwave
claude                                   # each session start runs serve --detach, then forwards SessionStart
claude plugin uninstall specwave@specwave
claude plugin marketplace remove specwave
```

The launcher prints nothing on stdout, exits 0 when it cannot provide a binary, and for `hook` stays silent unless `SPECWAVE_DEBUG=1`. Plain `make build` stamps a `git describe` version, which the launcher skips on purpose.

## Documents

| Document | What it covers |
|---|---|
| [docs/RESEARCH.md](docs/RESEARCH.md) | Demand, competitors, feasibility, naming check |
| [docs/TRD.md](docs/TRD.md) | Requirements, scope, milestones |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | System design, schema, algorithms, API, security |
| [docs/CONFIG.md](docs/CONFIG.md) | Configuration keys, defaults, `SPECWAVE_*` variables, file locations, precedence |
| [docs/LOGO.md](docs/LOGO.md) | Logo files and usage rules |
| [openspec/ROADMAP.md](openspec/ROADMAP.md) | The v0.1 changes in wave order, with owners and dependencies |
| [site/index.html](site/index.html) | Landing page prototype with a scripted, interactive crew demo |

## Contributing and security

- [CONTRIBUTING.md](CONTRIBUTING.md): the OpenSpec change workflow, the roadmap, ownership, the dependency licence policy, and the release checklist.
- [SECURITY.md](SECURITY.md): report a vulnerability privately; never in a public issue.
- [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md): Contributor Covenant 2.1.

## Principles

- **Local only.** Binds to `127.0.0.1`. No telemetry. Exports are redacted by default.
- **Fails open.** If Specwave stops, your agent session carries on untouched.
- **Never decides for you.** It can relay your approval; it cannot approve by itself.
- **No native dependencies.** One static binary; installing never runs a compiler.

## License and attribution

[MIT](LICENSE) © 2026 Santekno and Specwave contributors.

Specwave for OpenSpec is an independent project. It is not affiliated with, endorsed by, or sponsored by Fission AI or the OpenSpec project, and it is not related to SpecWeave. "OpenSpec" is used only to describe compatibility. The interface fonts are Inter and JetBrains Mono, both under the SIL Open Font License 1.1.
