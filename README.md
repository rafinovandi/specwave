<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo/specwave-lockup-dark.svg">
    <img src="assets/logo/specwave-lockup.svg" alt="Specwave" height="52">
  </picture>
</p>

<h1 align="center">Specwave for OpenSpec</h1>

<p align="center">Watch an OpenSpec change go from explore to archive: every stage, sub-agent, hand-off and approval, live.</p>

---

> **Status: early development.** Nothing is installable yet. What builds from source today (see [Development](#development)): the `serve`, `stop`, `hook`, and `version` commands, the dashboard shell (no live data yet), the API's token and `Host`/`Origin` guard, configuration loading, and the `specwave hook` forwarder. Hook ingest, the plugin, and the rest are defined in the documents below and are still to be built.

To preview the landing page, open `site/index.html` in a browser, or enable GitHub Pages for this repository (branch `main`, folder `/`) and visit `/site/`.

Specwave for OpenSpec is a local, real-time dashboard for spec-driven development with [OpenSpec](https://github.com/Fission-AI/OpenSpec) and a crew of coding sub-agents. It is a companion plugin for your agent harness plus one small binary. Claude Code is supported first.

Specwave for OpenSpec is a companion to OpenSpec and is not affiliated with or endorsed by the OpenSpec project; OpenSpec is a project of Fission AI.

> **Not SpecWeave.** This project is unrelated to [SpecWeave](https://spec-weave.com/) (`specweave` on npm), a separate tool with a similar name. Specwave for OpenSpec is published under the `@santekno` scope: the npm package is `@santekno/specwave` and the repository is `santekno/specwave`.

## What v0.1 will include

This list mirrors the scope table in [docs/TRD.md §3.1](docs/TRD.md#31-in-scope-for-v01), one bullet per row.

- **Distribution**: a Claude Code plugin, an npm launcher (`npx @santekno/specwave`), and GitHub Release binaries.
- **Ingest**: Claude Code hooks over HTTP; `SessionStart` and `SessionEnd` through the `specwave hook` command forwarder.
- **Stage tracking**: Explore → Propose → Specs → Design → Tasks → Apply → Verify → Archive for each change, detected from skill names and Bash commands and reconciled against `openspec status --all --json`.
- **Crew**: the orchestrator and every sub-agent as a tree, with who spawned whom, status, current activity, and run count.
- **Messages**: every brief, report, relay, follow-up, resume, and error.
- **Metering**: peak context tokens per agent, read from transcripts.
- **Approvals**: approve or deny a permission request from the browser, with fallback to the terminal.
- **Steering** (experimental flag): queue a note for one running sub-agent, delivered at its next hook, or soft-pause it, without touching the terminal.
- **Change board**: every change grouped by phase, with task progress from the OpenSpec CLI.
- **Worktrees**: the worktree and branch on each agent card.
- **Output**: the live server, a redacted HTML export, replay, and a bundled demo session.
- **UI**: a single page with light and dark themes, in English and Bahasa Indonesia.

## Planned install

```bash
# inside Claude Code
/plugin marketplace add santekno/specwave
/plugin install specwave@specwave

# or
npx @santekno/specwave          # live dashboard on 127.0.0.1:4777
npx @santekno/specwave --demo   # replay a bundled session, no agent needed
```

## Development

Needs Go 1.23 or later and `make`. The web UI also needs Node 20.19 or later and pnpm (the version is pinned in `web/package.json`). Without them, `go build` still works and embeds a placeholder page instead of the dashboard.

```bash
make build                         # web UI (pnpm --dir web build), then static binary at dist/specwave (CGO_ENABLED=0)
make lint test                     # go vet, gofmt check, Go-module licence check, go test -race ./..., plus pnpm web lint and test once web/node_modules exists
make smoke                         # binary under 25 MB and GET / serves the built UI with a CSP
./dist/specwave version

# serve and stop act on the current directory; runtime files go in .specwave/
./dist/specwave serve              # foreground on 127.0.0.1:4777; Ctrl-C stops it
./dist/specwave serve --detach     # background; logs to .specwave/run/server.log
./dist/specwave serve --port 0     # pick a free port; it is recorded in .specwave/run/server.json
./dist/specwave stop
```

While `serve` runs, the dashboard shell (empty regions, no live data yet) is at `http://127.0.0.1:<port>/`, 4777 by default. A second `serve` in the same project attaches to the running server instead of starting another. `make clean` removes `dist/`, `web/dist`, and the staged copy in `internal/web/bundle/dist`. Settings come from flags, `SPECWAVE_*` variables, `./.specwave/config.yaml`, and `~/.config/specwave/config.yaml`; see [docs/CONFIG.md](docs/CONFIG.md).

### Running on another port

The default hooks are HTTP hooks fixed to port 4777, because Claude Code cannot put a variable port in a hook URL. On any other port, hooks go through `specwave hook`, a command that reads one hook payload on stdin, finds the port in `.specwave/run/server.json` in the current directory, forwards the payload to `127.0.0.1`, and prints the server's reply. It always exits 0 and prints nothing when anything goes wrong.

```bash
./dist/specwave serve --port 5900 --detach      # the port is recorded in .specwave/run/server.json
./dist/specwave hook < testdata/hooks/claude-code/2.1.332/pre-tool-use-bash-subagent.json
SPECWAVE_DEBUG=1 ./dist/specwave hook < testdata/hooks/claude-code/2.1.332/stop.json   # one diagnostic line on stderr
./dist/specwave stop
```

Run `hook` from the same directory as `serve`. Until the hook ingest route is built, the server answers a non-2xx status (no ingest route yet), so `hook` prints nothing; with `SPECWAVE_DEBUG=1` it reports `specwave hook: POST to port 5900: status …`, which shows the payload reached the server. Without a server it reports `no server for this project`.

For Claude Code, `hooks/hooks.command.json` registers every hook event as `"${CLAUDE_PLUGIN_ROOT}/bin/specwave" hook || true` (timeouts 3 s, and 160 s for `PermissionRequest`), so the plugin follows whatever port the server recorded. Each event then costs one process start (p99 under 30 ms measured). The plugin itself, with its default `hooks/hooks.json`, comes with `add-claude-code-plugin`; that file uses `specwave hook` for `SessionStart` and `SessionEnd` and HTTP hooks for every other event.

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
