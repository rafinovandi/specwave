<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo/specwave-lockup-dark.svg">
    <img src="assets/logo/specwave-lockup.svg" alt="Specwave" height="52">
  </picture>
</p>

<h1 align="center">Specwave for OpenSpec</h1>

<p align="center">Watch an OpenSpec change go from explore to archive: every stage, sub-agent, hand-off and approval, live.</p>

---

> **Status: design phase.** Nothing is installable yet. The documents below define what will be built.

To preview the landing page, open `site/index.html` in a browser, or enable GitHub Pages for this repository (branch `main`, folder `/`) and visit `/site/`.

Specwave for OpenSpec is a local, real-time dashboard for spec-driven development with [OpenSpec](https://github.com/Fission-AI/OpenSpec) and a crew of coding sub-agents. It is a companion plugin for your agent harness plus one small binary. Claude Code is supported first.

> **Not SpecWeave.** This project is unrelated to [SpecWeave](https://spec-weave.com/) (`specweave` on npm), a separate tool with a similar name. Specwave for OpenSpec is published under the `@santekno` scope: the npm package is `@santekno/specwave` and the repository is `santekno/specwave`.

## What it will show

- **Stage pipeline** per change: Explore → Propose → Specs → Design → Tasks → Apply → Verify → Archive, read from `openspec status --json`.
- **Crew canvas**: the orchestrator and every sub-agent, who spawned whom, what each is doing, and how much context it has used.
- **Message stream**: every brief, report and relay, replayable.
- **Approval inbox**: approve or deny a permission request from the browser, with fallback to the terminal.
- **Steering** (experimental): send a note to one running sub-agent, or pause it, without touching the terminal.
- **Change board**: every change by phase, with task progress and the worktree each agent is in.
- **Replay and export**: turn any session into a self-contained HTML file for demos and training.

## Planned install

```bash
# inside Claude Code
/plugin marketplace add santekno/specwave
/plugin install specwave@specwave

# or
npx @santekno/specwave          # live dashboard on 127.0.0.1:4777
npx @santekno/specwave --demo   # replay a bundled session, no agent needed
```

## Documents

| Document | What it covers |
|---|---|
| [docs/RESEARCH.md](docs/RESEARCH.md) | Demand, competitors, feasibility, naming check |
| [docs/TRD.md](docs/TRD.md) | Requirements, scope, milestones |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | System design, schema, algorithms, API, security |
| [docs/LOGO.md](docs/LOGO.md) | Logo files and usage rules |
| [site/index.html](site/index.html) | Landing page prototype with a scripted, interactive crew demo |

## Principles

- **Local only.** Binds to `127.0.0.1`. No telemetry. Exports are redacted by default.
- **Fails open.** If Specwave stops, your agent session carries on untouched.
- **Never decides for you.** It can relay your approval; it cannot approve by itself.
- **No native dependencies.** One static binary; installing never runs a compiler.

## License and attribution

[MIT](LICENSE) © 2026 Santekno and Specwave contributors.

Specwave for OpenSpec is an independent project. It is not affiliated with, endorsed by, or sponsored by Fission AI or the OpenSpec project, and it is not related to SpecWeave. "OpenSpec" is used only to describe compatibility. The interface fonts are Inter and JetBrains Mono, both under the SIL Open Font License 1.1.
