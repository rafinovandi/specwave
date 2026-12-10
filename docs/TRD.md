# Specwave — Technical Requirements Document

| | |
|---|---|
| **Version** | 0.1 (MVP), document revision 2 |
| **Status** | Draft for implementation |
| **Date** | 28 November 2026 |
| **Owner** | Ihsan Arif Rahman (Santekno) |
| **Repository** | `github.com/santekno/specwave` |
| **License** | MIT |
| **Related** | [RESEARCH.md](./RESEARCH.md) · [ARCHITECTURE.md](./ARCHITECTURE.md) |

> **Naming (decided 28 Nov 2026).** The name stays. The full name is **Specwave for OpenSpec**, used on first mention everywhere. The npm package is scoped: `@santekno/specwave`. The README carries a notice that this is not SpecWeave. See RESEARCH.md §8.

---

## 1. Overview

### 1.1 Problem

Running spec-driven development with OpenSpec and a crew of sub-agents happens almost entirely inside a terminal. A person watching, whether the engineer, a tech lead, or a client in a training session, cannot see:

- which OpenSpec stage each change is in,
- which sub-agents exist, who spawned them, and what each one is doing,
- what the orchestrator and sub-agents told each other,
- how much context each sub-agent has consumed, or
- which action is waiting for human permission.

Existing tools show either OpenSpec artifacts *or* agent events. None join them (RESEARCH.md §4.3).

### 1.2 Product statement

Specwave is a local, real-time dashboard that shows an OpenSpec change moving from explore to archive, with every sub-agent, hand-off, and approval, for a coding-agent session. It is a companion to OpenSpec and is not affiliated with or endorsed by the OpenSpec project.

**The differentiator is real-time interaction with the crew**, not artifact viewing. A person can approve, steer, and pause individual sub-agents from the dashboard while they work. Features that existing OpenSpec viewers already do well are adopted only where they make that interaction clearer (RESEARCH.md §4.5).

**Specwave attaches; it does not own the terminal.** The agent keeps running wherever the user started it. Specwave listens through hooks and answers through hook responses. This is what keeps installation to two commands, and it rules out embedded terminals by design.

### 1.3 Goals

| ID | Goal |
|---|---|
| G1 | A first-time user sees a live dashboard within **two commands** and under **60 seconds**. |
| G2 | Stage status is derived from OpenSpec's own CLI output, never guessed from markdown. |
| G3 | The crew tree, message stream, and context meters update within **1 second** of the underlying event. |
| G4 | A permission request can be approved or denied from the dashboard, with safe fallback to the terminal. |
| G5 | Any session can be exported and **replayed offline** for demos and training. |
| G6 | Installation never compiles native code and requires no runtime other than the binary. |
| G7 | A person can send a note to one running sub-agent and see it delivered, without touching the terminal. |

### 1.4 Non-goals (v0.1)

- Forking, patching, or re-implementing OpenSpec.
- Editing OpenSpec artifacts from the UI.
- Launching or managing agent sessions, worktrees, or terminals. No embedded PTY, now or later.
- Running OpenSpec actions (continue, apply, verify, archive) from the UI. The agent runs them; Specwave shows them.
- A configuration workbench, a skill/agent delivery registry, a native desktop app, or a tray daemon.
- Remote or multi-user access; hosted dashboards.
- Harnesses other than Claude Code (the design must allow them; see §9).
- Cost accounting in currency.

### 1.5 Personas

| Persona | Need | Primary surface |
|---|---|---|
| **Presenter / trainer** | Show a room what the agents are doing; replay a known-good run | Live view, replay, export |
| **Tech lead running parallel apply** | Know which of six sub-agents is blocked and why | Crew canvas, approval inbox |
| **Solo developer** | Glance at progress without reading scrollback | Stage pipeline, counts |

---

## 2. Glossary

| Term | Meaning |
|---|---|
| **Change** | An OpenSpec change folder under `openspec/changes/<id>/`. |
| **Stage** | A step in a change's lifecycle: `explore`, `propose`, `specs`, `design`, `tasks`, `apply`, `verify`, `archive`. |
| **Orchestrator** | The main agent session. |
| **Sub-agent** | An agent spawned by the orchestrator or by another sub-agent. |
| **Crew** | The orchestrator plus all sub-agents working on a change. |
| **Workflow run** | One run of a Claude Code workflow (the `Workflow` tool): a named group of background sub-agents with a status, shown as one card. |
| **Brief / Report** | The prompt given to a sub-agent / the result it returns. |
| **Relay** | The orchestrator passing one sub-agent's output to another. |
| **Harness** | The agent runtime (Claude Code, Codex CLI, …). |
| **CrewEvent** | Specwave's normalized, harness-independent event record. |
| **Projection** | The current state derived by folding CrewEvents. |

---

## 3. Scope

### 3.1 In scope for v0.1

| Area | Included |
|---|---|
| Distribution | Claude Code plugin, npm launcher (`npx @santekno/specwave`), GitHub Release binaries |
| Ingest | Claude Code hooks over HTTP; `SessionStart` and `SessionEnd` through the `specwave hook` command forwarder |
| Stage tracking | Skill name + Bash command detection, reconciled against `openspec status --all --json` |
| Crew | Tree with parent inference, status, current activity, files touched, change task progress, last message to the agent, running animation, crew counts, a run group as a head card with a sub-card per run, workflow runs as groups; zoom, pan, and fit; agent detail as a drawer over a roomier canvas |
| Messages | Brief, report, relay, follow-up, resume, error; hand-offs animated along the drawn wires, card by card, for messages and for agent starts and finishes; the latest prompt with the agents it started |
| Metering | Peak context tokens and the model per agent, from transcripts |
| Approvals | `PermissionRequest` hold with terminal fallback |
| Steering | Notes queued for one agent and delivered at its next hook; soft pause per agent (experimental flag) |
| Change board | All changes grouped by phase, with task progress from the CLI |
| Worktrees | Worktree and branch shown on each agent card |
| Output | Live server, redacted HTML export, replay, bundled demo session |
| UI | Single page, light and dark themes, English and Bahasa Indonesia |

### 3.2 Deferred

| Area | Target |
|---|---|
| Codex CLI adapter | v0.2 |
| MCP `request_approval` for semantic approvals | v0.2 |
| Read-only artifact viewer linked to agents (click a task, see who is working on it) | v0.2 |
| Hard stop of one agent (`continue: false`). Its scope was confirmed per sub-agent on 2.1.332 (R8); v0.2 must also tell the orchestrator why the agent stopped | v0.2 |
| Search across changes, messages, and agents | v0.3 |
| OpenTelemetry receiver (`parent_agent_id`, cost) | v0.2 |
| Custom pipelines (`specwave.yaml`, OpenSpec custom schemas) | v0.3 |
| SQLite index, multi-session history, multi-repo | v0.3 |
| OpenCode and Gemini adapters | community |

---

## 4. User flows

### 4.1 Install and first run

```bash
# Inside Claude Code
/plugin marketplace add santekno/specwave
/plugin install specwave@specwave
# the next session's SessionStart hook fetches the verified binary once and starts the server

# Remove it again
/plugin uninstall specwave@specwave
/plugin marketplace remove specwave

# Or without the plugin manager
npx @santekno/specwave serve      # starts the server on 127.0.0.1:4777 and opens the browser
npx @santekno/specwave --demo     # replays a bundled session; needs no agent at all
```

The first `npx` run downloads the binary for the platform over HTTPS, checks its SHA-256 against the value pinned in the package, and caches it in `${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/`, the folder the plugin launcher also uses; later runs need no network. A binary that fails the check is deleted, never run, and the command exits 1 with the expected and actual values (ARCHITECTURE §10, §14, ADR-046). The package ships no install script, so `npx` and `--ignore-scripts` behave the same. `--demo` is passed to the binary as `specwave --demo`, which serves the bundled demo session (§7.1, FR-73). The launcher passes every argument unchanged and adds no default subcommand (FR-02), so a bare `npx @santekno/specwave` passes no arguments: the binary prints its usage and exits `2`, and the launcher exits with that code (corrected 2026-12-03, `fix-npx-bare-docs`).

### 4.2 Live session

```text
/openspec-explore add passwordless login
/specwave                      → [1] Live dashboard   [2] Export HTML   [3] Status
/openspec-apply-change add-auth   "run 6 in parallel using worktrees"
```

The dashboard shows the change entering `apply`, six sub-agent cards appearing under the orchestrator, briefs travelling down the wires, and reports travelling back.

### 4.3 Approval

1. A sub-agent attempts an action that needs permission.
2. A card appears in **Needs your permission** with the tool, the command, and the requesting agent.
3. The user clicks **Approve** or **Deny**. The agent continues or receives the denial reason.
4. If no dashboard is open, or nobody answers within the hold window, the normal terminal prompt appears.

### 4.4 Steering a sub-agent

1. The user selects an agent card and types a note: "Use the scratch database, not staging."
2. The note shows as **Queued** on the card.
3. At that agent's next tool call the note is injected into its context and the card shows **Delivered** with the time.
4. If the agent finishes before the note is delivered, the note is marked **Expired** on the card and the user is told; the dashboard offers to resend it, and only after the user confirms is it sent as a new note to the orchestrator, never automatically (ARCHITECTURE §7.5, ADR-016, SEC-11).

**Pause** works the same way: while an agent is paused, its tool calls are denied with the reason "Paused from Specwave" until the user resumes it. A sub-agent that meets the pause may end its turn instead of waiting (RESEARCH.md §5.8).

### 4.5 Export and replay

```bash
specwave export --session latest -o run.html        # redacted by default
specwave export --session latest --include-content  # explicit opt-in
specwave replay run.events.jsonl --speed 4
```

---

## 5. Functional requirements

Priority: **P0** = required for v0.1, **P1** = should ship in v0.1, **P2** = may slip.

### 5.1 Installation and lifecycle

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-01 | Installable as a Claude Code plugin from a GitHub marketplace repo. The repository is its own marketplace (`.claude-plugin/marketplace.json`, install id `specwave@specwave`); the plugin is `.claude-plugin/plugin.json`, `hooks/hooks.json`, `skills/specwave/`, and the `bin/` launchers, which find or download a checksum-verified binary (ARCHITECTURE §10, ADR-029). | P0 | Two commands on a clean machine produce a working `/specwave` skill. Status 2026-11-28 (`add-claude-code-plugin`): both commands, with a local path as the marketplace source, install the plugin in a clean Claude Code 2.1.332 profile with Skills (1) and Hooks (14), and `uninstall` and `marketplace remove` undo it; the `/specwave` skill shipped in `add-specwave-skill`, and a clean machine gets a binary only after the first release pins its checksums (`add-release-pipeline`). |
| FR-02 | Installable through `npx @santekno/specwave`, which downloads the platform binary and verifies its SHA-256 before executing. | P0 | Tampered binary is rejected with a clear error. |
| FR-03 | Prebuilt binaries for darwin/arm64, darwin/amd64, linux/amd64, linux/arm64, windows/amd64. | P0 | Release contains all five plus `checksums.txt`. |
| FR-04 | The server starts on demand and is idempotent: a second start attaches to the running instance, unless that instance is an older version of Specwave, which the start replaces. | P0 | Two `specwave serve` calls leave one process, also when they overlap and with port `0` (a start lock serializes them, ARCHITECTURE §9; on a file system without advisory locks the start goes ahead unlocked rather than fail). Also on demand from the first prompt: a session whose `SessionStart` hook never ran (plugin installed mid-session, which Claude Code does not re-run) gets its server from an `async` `UserPromptSubmit` command hook that runs `serve --detach --quiet` and attaches when one is already up (ARCHITECTURE §10, ADR-075). An upgrade replaces the old server (ADR-083, `replace-older-server`): when this project's recorded live server reports, on `/healthz`, a version strictly older than the binary's (SemVer 2.0.0 precedence, a prerelease below its release), `serve` (foreground, `--detach`, and the hook-started one) stops it through the verified path of `specwave stop` (ADR-071 checks, SIGTERM, a wait of 5 s, kill only after it) under the start lock, then starts its own server, on the port the old one held unless `--port`, `SPECWAVE_PORT`, or a config file sets one, so a plugin upgrade never keeps the old server and its UI. A same or newer version, `dev`, or one that does not parse attaches and replaces nothing (never a downgrade), and so does a local build on either side: a version stamped by `git describe` (`make build`, for example `v0.2.0-1-g8a7bed4`, `v0.2.0-1-g8a7bed4-dirty`, or `v0.2.0-dirty`), which sorts below the tag it is usually newer than. Fail open (FR-06, NFR-05): a stop that fails leaves the old server in place and `serve` attaches and exits as an attach does, silent with `--quiet`; a held `PermissionRequest` answers empty and undelivered notes are lost, as on any `stop`. A server on the port that this project's record does not name is never stopped. |
| FR-05 | `specwave doctor` reports harness version, OpenSpec version, port, hook wiring, and the reason for any failed check. | P1 | Each failed check prints one remediation command. |
| FR-06 | If the server is not running, hooks fail open and the agent session is unaffected: nothing is blocked or altered, though Claude Code may show its own non-blocking `<event> hook failed … (ECONNREFUSED)` notice for each HTTP hook that cannot connect (ADR-075). The plugin launchers exit 0 whenever they cannot provide a verified binary, and for `specwave hook` they print nothing unless `SPECWAVE_DEBUG=1` (ARCHITECTURE §10). | P0 | Kill the server mid-session; the agent continues, every tool call runs, and the session exits 0; the launchers and the forwarder print nothing. Passed 2026-11-28 on Claude Code 2.1.332 (`add-claude-code-plugin` stage 4): after `kill -9` of the server between two tool calls, both calls ran, the session exited 0, and stderr of that non-interactive run had no line; with no binary at all, the same. **Corrected 2026-12-10 (`start-server-on-first-prompt`, Claude Code 2.1.336):** the interactive UI does show a non-blocking `hook failed: the request failed (ECONNREFUSED)` notice for each HTTP hook that cannot connect, and no hook field hides it (`onFailure` only picks `continue` or `block`; RESEARCH §5.1). The claim "without error output" held for stderr only; the acceptance is now that the agent is never blocked or altered. |

### 5.2 Event ingest

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-10 | Accept Claude Code hook payloads at `POST /v1/hooks/{harness}` for: `SessionStart`, `SessionEnd`, `UserPromptSubmit`, `UserPromptExpansion`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `SubagentStart`, `SubagentStop`, `TaskCreated`, `TaskCompleted`, `PermissionRequest`, `Stop`, `Notification`. Every event arrives as an HTTP hook except `SessionStart` and `SessionEnd`, which reach the endpoint through a command hook running `specwave hook` (§7.1): Claude Code 2.1.332 skips HTTP hooks on `SessionStart` and shows the user a failure line for a failed `SessionEnd` HTTP hook (RESEARCH.md §5.1, ARCHITECTURE ADR-028). `UserPromptSubmit` has a second handler, an `async` command that only starts the server and forwards nothing (ADR-075). | P0 | Recorded fixtures for each event normalize without loss. |
| FR-11 | Normalize every payload to `CrewEvent` and append it to a durable log. The hook response is written before the append (NFR-01; ARCHITECTURE §6, ADR-041). | P0 | A crash after the event is appended loses nothing; acknowledged events still in the queue are lost on a process crash. A `stop` that reaches its time limit ends the process like a crash, so that loss falls under this wording (the orchestrator's reading, an interpretation the user may revisit). (User decision 2026-11-30, option (a).) |
| FR-12 | Observational hooks are answered in **under 20 ms p99** on localhost. | P0 | Load test at 200 events/s. |
| FR-13 | Unknown events and unknown fields never cause an error response. An unknown event is stored as a `note` with its raw payload (with `store.capture_content: false`, the payload's hash, length, and identifier-shaped top-level key names). Unknown fields on a known event are ignored for mapping and covered by the event's `raw_ref` (a hash of the body); the raw body is stored only in `note` events (ARCHITECTURE §5). | P0 | A fixture with extra fields is accepted and maps to the same fields; a `FutureEvent` payload gives one `note` and no error. |
| FR-14 | Detect the harness version at `SessionStart` and warn in the UI when it is below the supported minimum. Claude Code puts no version in any hook payload, so the version comes from the undocumented `AI_AGENT=claude-code_<ver>_harness` variable that command hooks inherit: the `specwave hook` forwarder sends it to the server as a request header, and the hook handler passes it to the adapter (user decision 2026-11-28, ARCHITECTURE ADR-033). The adapter records it as `harness_version` and adds a `note` of type `version_warning` naming the minimum (§9). An unknown version gives no warning and never blocks ingest. | P1 | Adapter: a `SessionStart` at 2.1.300 yields a `version_warning` note naming 2.1.307, and 2.1.307 yields none (`add-claude-code-adapter`). End to end: the forwarder header and the handler wiring are in place (`add-hook-ingest`), so a `SessionStart` from an old Claude Code puts the `version_warning` note in the log; the UI banner that shows it comes with the dashboard changes. |

### 5.3 OpenSpec stage tracking

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-20 | Detect stage entry from OpenSpec skill invocations. | P0 | Invoking each OpenSpec skill moves the change to the matching stage. |
| FR-21 | Detect stage progress from `openspec …` Bash commands observed in tool events. | P0 | `openspec archive <id>` marks Archive running, then done. |
| FR-22 | Reconcile with `openspec status --all --json` and `openspec list --json` on stage-relevant events and at most every 5 s while a session is active. The CLI output is the source of truth when it disagrees with inference: its `done`, `blocked`, and `failed` replace an inferred status, and its `queued` never lowers a `running` stage. | P0 | Manually editing `tasks.md` updates the task count within 5 s (the timer ticks at a fixed rate and a run in progress finishes first, so the bound is 5 s plus about 0.1 s with the real CLI); a poll that changes nothing emits no event. |
| FR-23 | Show per-change: id, title, current stage, per-stage status (`queued / running / done / blocked / failed`), and `completedTasks / totalTasks`. | P0 | Matches `openspec list --json`. |
| FR-24 | Mark a change archived when it leaves `openspec list` and its folder `YYYY-MM-DD-<id>` appears under `changes/archive/` (detected by directory name; no file is read. For a store root, a CLI `root.path` outside the session directory, the archived names come from `openspec list --archived --json` instead, never from a directory outside the project). | P0 | `openspec archive <id>` marks the change archived and its Archive stage done within one poll. A change archived while the server was down is not reported (R12). |
| FR-25 | Work without OpenSpec installed: show the crew and messages, hide the pipeline, and say why. | P1 | Generic session renders with an explanatory notice. The server reports `openspec.state` `unavailable` with a reason (`cli_missing`, `no_openspec_root`, `timeout`, …) and recovers when the CLI answers. |
| FR-26 | Support OpenSpec 1.11 (the floor: first release with `status --all --json`) through 2.3 (tested through that minor, latest tested 2.3.0). One version table in `internal/enrich/openspec` is the only source of the range; the poller and `specwave doctor` both read it (ADR-082). Four bands: supported (1.11 to 2.3.x, no notice), below the floor (`version_below_supported`), above the tested minor (`version_above_tested`, 2.4 and later), unreadable (`version_unknown`). Never refuse to start because of an OpenSpec version, and no band switches a feature on or off: every field the CLI prints is still read. `openspec --version` is read once per session as metadata only (ADR-047). | P0 | Decoders pass recorded CLI output of 1.11.0, 1.17.0, 2.2.0, and 2.3.0 (`testdata/openspec/`); a test keeps the recorded versions inside the range and the notice strings equal to it; the poller and `doctor` classify the same versions the same way. |

### 5.4 Crew

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-30 | Show one card for the orchestrator and one per sub-agent, with type, model when known, status, and current activity. The model comes from the agent's own transcript (its latest counted turn), or from `SessionStart` when the harness sends one; the card shows a family label (for example "Claude Opus") and the detail drawer the exact id. A card also shows, as plain text and never as a claim about a task: the number of distinct files the agent has written (from the neutral payload key `file` of its completed file-writing calls, at most 64, "64+" beyond; ADR-077), the task progress of its change from the OpenSpec CLI ("3/10 change tasks", never a task per agent), and the newest message sent to it (cut to 140 code points). A running card animates (twinkling mark, turning ring beside the status icon, a light band behind the activity), and none of it animates under `prefers-reduced-motion`. The canvas heading shows how many agents are running, blocked, and in all. | P0 | — |
| FR-31 | Infer each sub-agent's parent by correlating the spawning tool call with the next `SubagentStart`. Mark the link `inferred` when it was not matched by an explicit id. | P0 | A recorded six-way parallel fan-out reconstructs the correct tree (v0.1: accepted on re-addressed recorded fixtures, user decision 30 Nov 2026; live recording is a follow-up, R2). |
| FR-32 | Group repeated runs of the same role under one head card with a run count, and show each run (the newest 6) as a sub-card under it with its own status, activity, files, and peak context; older runs are summed up in a line and listed in the detail drawer (ADR-077). | P1 | — |
| FR-33 | Associate each agent with a change when one can be determined; otherwise show it under "Unassigned". | P0 | — |
| FR-34 | Agent status transitions: `queued → running → done / failed`, plus `blocked` while an approval is pending. | P0 | `blocked` exactly while the agent has a pending request, until the agent ends (`done` or `failed`), with no timeout in the projection; checked on every golden session in `testdata/sessions` (ARCHITECTURE §6). |
| FR-35 | Selecting a card (click, Enter, or Space) opens a detail drawer over the right edge of the crew canvas, with role, parent, timing, tasks, token usage, and the last messages. It takes no space until opened, so with no card chosen the canvas spans the full width of the crew region. On a wide window it is non-modal: another card updates it, and the zoom, pan, and tree keys keep working. At 560 px or less it is a full-width modal sheet. An icon close button in its top-right corner and Escape close it and return focus to the card that opened it. On a wide window only a pointer click on an empty area outside it closes it, and so does a pointer click on the open card (a single click; the second click of a double-click does not, and Enter or Space on the open card keeps it open). A click on any action (a control, a list option, a message row) keeps it open and only does that action; the end of a pan, a text selection, a click the keyboard made, and an unsent note in the note box keep it open too; the empty-area click only closes, and focus that would be lost returns to the opening card without scrolling. A keyboard open moves focus into it. It never hides the focused card, and its state lives in browser memory only. | P1 | The drawer is a named `dialog` (FR-84); it slides in for 160 ms and appears at once under `prefers-reduced-motion` (NFR-09). Scenarios in the `crew-canvas` spec (`agent-detail-drawer`; ARCHITECTURE §12, ADR-080). |
| FR-36 | Show each Claude Code workflow run (the `Workflow` tool) as one group card with its name, status (`running`, `done`, `failed`, or `unknown`, as a word and an icon), and member count. A status changes only on a harness signal (the tool result, a task notification, the background-task list), never from elapsed time; a run with no end signal is `unknown`. | P1 | Golden sessions `workflow-*` in `testdata/sessions` fold identically in Go and TypeScript; `workflow-no-end-signal` ends `unknown`; the hook answer for a `Workflow` hook is `{}` (ARCHITECTURE §5, §6, §12, ADR-059). |
| FR-37 | Link a sub-agent to a workflow run only on evidence: `explicit` when the harness names the run on the agent's hooks, `inferred` only when exactly one run is in flight and no pending `Agent` call explains the agent, otherwise no link. Inferred links are drawn dashed. | P1 | Two runs in flight give no link; an `Agent` call during a run keeps its own parent (`workflow-two-runs`, `workflow-beside-agent`; ARCHITECTURE §7.2, R2, R11). |
| FR-39 | Zoom, pan, and fit the crew canvas. Zoom runs from 25% to 200% with Ctrl or Cmd plus the wheel, a pinch, the buttons (−, the level as a percentage that resets to 100%, +, and Fit), or the keys `+`, `-`, `0` inside the canvas, around the pointer; a plain wheel is never captured. Pan by dragging, Space plus drag, the scrollbars, or touch. Fit shows the whole crew, never above 100%. The focused card scrolls into view whole. Nothing zooms or jumps by itself when the crew changes, wires and hand-off sparks stay on the cards at every level, and the level lives in browser memory only (a reload starts at 100%). | P1 | Zoom and pan never animate (NFR-09); every control has a name in English and Bahasa Indonesia and every drag has a non-drag alternative (FR-84, WCAG 2.5.7); cards keep their status word and icon at every level; the export page has the same controls. Scenarios in the `crew-canvas` spec (`crew-canvas-zoom`; ARCHITECTURE §12, ADR-078). |

### 5.5 Messages

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-40 | Derive `brief` from the spawn tool input and `report` from its result. | P0 | — |
| FR-41 | Classify `relay`, `followup`, `resume`, and `error` messages. | P1 | — |
| FR-42 | Show a per-change message stream, newest first, limited to the latest 150 in the DOM. | P0 | — |
| FR-43 | Animate a hand-off along the drawn wires, card by card, from the sender up to the nearest shared parent card and down to the receiver; each card the light reaches glows briefly in the hand-off's kind colour. An agent's start (parent to agent) and finish, `done` or `failed` (agent to parent), play like a brief and a report; one that matches a message for the same two agents in the same direction within 5 s plays once, under the message's kind while the start or finish still waits or is held; once it has played, the later message plays none. Playback and Step in a replay or the demo animate by the recorded clock, shortened at 4× and 8×; a scrub, a seek, opening an export, and a snapshot's history play none. Clicking a message replays its animation. | P1 | Honours `prefers-reduced-motion`: no travel and no glow, and each hand-off, a start or finish included, is announced in a polite live region (sender, receiver, kind). At most 20 hand-offs wait; the list still shows every message (`crew-command-wires`, ADR-079). |
| FR-45 | A command panel at the top of the crew canvas shows the latest user prompt the orchestrator received, as text, followed by the agents and workflow runs it started after the prompt, each with its status as a word and an icon. The text is the first 120 code points with whitespace collapsed and a leading slash command shown as its own token, as stored and already masked (SEC-06); with `store.capture_content: false` the panel shows only the prompt's length, and a default (redacted) export says the text is not in the export. A new prompt plays the panel once (type, send, wires to the started agents); history shows the final frame. The prompt is read from `note` `user_prompt` events as they pass, kept in browser memory only, and is not projected, so a reload shows no prompt until the next one. | P1 | Prompt text is a text node (SEC-09); nothing is stored, put in the URL, or requested (SEC-10); no configuration key. Reduced motion shows the final frame. Accessible name and status words (FR-84, FR-85). User decision 2026-12-10 (ADR-079). |
| FR-44 | Message bodies are truncated to 2,000 characters (Unicode code points) in the projection and marked `truncated`; the full text stays in the event log. | P0 | The projection keeps the newest 1,000 messages (ARCHITECTURE §6). |

### 5.6 Context metering

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-50 | Read sub-agent transcripts and compute peak context tokens and the latest model per agent, de-duplicated by message id. | P0 | Within 2% of a manual sum on a fixture. |
| FR-51 | Label the meter "peak context", show it against the model's context window, and switch to warning at 80% and critical at 95%. | P0 | — |
| FR-52 | When a transcript cannot be read, hide the meter instead of showing zero. | P0 | — |

### 5.7 Approvals

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-60 | Hold a `PermissionRequest` while at least one dashboard client is connected, up to a configurable window (default 120 s, at most 140 s; §7.3). | P0 | — |
| FR-61 | With no connected client, respond immediately with an empty body so the terminal prompt appears. | P0 | Verified with the browser closed. |
| FR-62 | On timeout, respond with an empty body. Specwave never auto-approves and never auto-denies. | P0 | — |
| FR-63 | Show tool, command or arguments, requesting agent, change, and age. | P0 | — |
| FR-64 | Decisions require the session token and are recorded as events with timestamp and outcome. | P0 | A request without the token is rejected with 401. |
| FR-65 | A denial may include a reason that is returned to the agent. | P1 | — |
| FR-66 | Keep a collapsed list of decided requests. | P2 | — |

### 5.8 Steering and pause

Enabled with `interaction.steer: true`. The default is `false` in v0.1. The M0 spike confirmed delivery inside sub-agents on Claude Code 2.1.332 (R7). Delivery is direct only: there is no `steer.delivery` key (user decision 2026-12-01, ADR-050). `add-steering-queue` ships the queue, the notes routes, and delivery; `add-soft-pause` ships the pause routes and the pause refusal; changing the default is a separate decision.

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-67 | Queue a text note for one agent from its card. Notes require the session token, are limited to 2,000 characters, and are stored as events. | P1 | A note without the token is rejected with 401. |
| FR-68 | Deliver the oldest queued note for an agent in the response to that agent's next `PreToolUse` or `PostToolUse` hook, as `hookSpecificOutput.additionalContext`. The response must still meet NFR-01. | P1 | In a recorded session the agent's next turn references the note. |
| FR-69 | If an agent reaches `SubagentStop` with notes still queued, respond with `decision: "block"` and the note as `reason` at most once per agent, so the agent handles it before finishing. | P1 | The agent continues, then stops normally on the next attempt. |
| FR-6A | Show each note's state on the card: `queued`, `delivered` (with time), `expired`, or `withdrawn` (the user withdrew it while queued, `DELETE /v1/agents/{id}/notes/{note_id}`, §7.2). Notes for an agent that has ended are marked expired and surfaced to the user. | P1 | — |
| FR-6B | Delivered text is prefixed with a fixed line identifying it as a note from the user via Specwave, so the agent and the transcript show its origin. | P1 | — |
| FR-6C | Soft pause: while an agent is paused, answer its `PreToolUse` hooks with `permissionDecision: "deny"` and a fixed reason. Resume clears it. A pause expires automatically after 10 minutes. | P2 | A paused agent's tool calls are refused with the reason; after resume its hooks get normal responses again. A paused sub-agent may end its turn instead of waiting (RESEARCH.md §5.8), so resume does not guarantee it continues. The report hand-back of an auto-mode sub-agent (Claude Code's `SubagentHandback` tool) is never denied, so a paused sub-agent's report still arrives (user decision 2026-12-01, ARCHITECTURE §7.5). |
| FR-6D | Steering never changes a tool's input and never approves anything. `updatedInput` is not used. | P0 | Code review check; no code path sets it. |

### 5.9 Change board and worktrees

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-74 | In the "All changes" view, group changes into lanes by phase: no tasks, in progress, complete, archived. Counts and task progress come from `openspec list --json`. | P1 | Matches the CLI output. |
| FR-75 | Show the worktree path (shortened) and branch on each agent card when the harness reports them, through the agent's `cwd`; a `worktree.create` or `worktree.remove` event from any producer also sets and marks it (the branch only comes from such an event). The plugin does not register `WorktreeCreate`: a hook on it replaces Claude Code's worktree creation and must return the path (ARCHITECTURE §10, ADR-030). | P1 | Six parallel agents in six worktrees each show their own. |
| FR-76 | Selecting a change on the board opens its crew view. | P1 | — |

### 5.10 Export, replay, demo

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-70 | Export a session as one self-contained HTML file plus an `events.jsonl`. | P0 | Opens from `file://` with no network. |
| FR-71 | Exports are **redacted by default**: tool names, paths, stages, timings, statuses, and token counts only, plus the ids and labels that carry no content (agent type and model, skill and workflow names, reason codes, call and request ids; a custom model id can name a cloud deployment, and it appears on more events since the context meter reports it). The transcript path a note carries is not on the allowlist. Prompts, tool input, tool output, and message bodies require `--include-content`. | P0 | Grep of a default export finds no fixture secret. |
| FR-72 | Replay any `events.jsonl` at 1×, 2×, 4×, 8× with pause and scrub. | P0 | Final state equals the live final state. |
| FR-73 | Ship one bundled demo session (multi-agent, with an approval) that runs with `--demo`. | P0 | Works on a machine with no agent installed. |

### 5.11 User interface

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-80 | One page with: approval inbox, change switcher with counts, change board, stage pipeline, crew canvas with a note composer in the agent detail drawer (opened from a card, not a permanent region), message stream. | P0 | The numbered regions are the approval inbox, change switcher, change board, stage pipeline, crew canvas, and message stream (01 to 06). |
| FR-81 | Light and dark themes following the system setting, with a manual override. | P0 | — |
| FR-82 | English and Bahasa Indonesia, switchable at runtime from the header without a reload. The start language is `ui.language` (§7.3); `auto` uses the first browser-preferred language that is `en` or `id`, else English. A choice made in the browser is remembered there and wins. Exports follow the viewer. | P1 | A key present in one locale and not the other fails `pnpm --dir web lint`. |
| FR-83 | Live connection indicator with automatic reconnect and state resync. | P0 | A dropped connection, or a server that comes back with the same token, recovers without a page reload. A restarted server issues a new per-start token (SEC-02), so the old page shows offline with an instruction to open the new link and stops retrying (ADR-052; amended 2026-11-30 by `add-ui-live-state`, user decision 2026-12-01). |
| FR-84 | Full keyboard operation and WCAG 2.2 AA contrast, per the Specwave design system. | P0 | Axe reports no serious issues. |
| FR-85 | Status is never conveyed by colour alone; every status has a word and an icon. | P0 | — |

### 5.12 The `/specwave` skill

| ID | Requirement | Pri | Acceptance |
|---|---|---|---|
| FR-90 | Offers: open live dashboard, export HTML, show status. | P0 | `/specwave` with no argument lists the three; an argument (`dashboard`, `export`, `status`) runs one. It reads `specwave status --json` first and runs only `serve --detach --open`, `export --session latest` (redacted unless the user asks for content), and `status`, all through `bin/specwave`; ARCHITECTURE §10. |
| FR-91 | Prints the local URL and, when possible, opens the browser. | P0 | `serve --detach --open` prints the `specwave dashboard:` link; if the browser cannot open, the skill says so and asks the user to open the link. |
| FR-92 | Works whether or not an OpenSpec change is active. | P0 | All three actions run with no change active and without OpenSpec installed (the skill notes the hidden stage pipeline); a missing binary gets one message and the session goes on. |

---

## 6. Non-functional requirements

| ID | Category | Requirement |
|---|---|---|
| NFR-01 | Performance | Hook acknowledgement p99 < 20 ms; event-to-pixel < 1 s. |
| NFR-02 | Scale | 50 concurrent sub-agents, 100k events per session, 10 SSE clients, with RSS < 150 MB. |
| NFR-03 | Startup | Cold start to listening < 300 ms. |
| NFR-04 | Footprint | Binary < 25 MB; no runtime dependencies; `CGO_ENABLED=0`. |
| NFR-05 | Reliability | Fail open: no Specwave failure may block or alter an agent session, except an explicit user denial. |
| NFR-06 | Durability | Append-only event log with fsync batching (≤ 100 ms); crash-safe recovery by replay. The bound is from `Append` to fsync finished, not started. As built (`add-event-store`, ARCHITECTURE §9, ADR-035): every line reaches the OS at `Append`, so a process crash (SIGKILL mid-write, torn write) loses no acknowledged event; at a sustained 200 events/s the worst append-to-durable time measured 98.5 ms (M2 Pro); 100k events recover in 59–67 ms (64-byte payloads) to 149–183 ms (1 KiB), adding about 40–46 MB RSS (NFR-02). fsync spikes beyond the timer's headroom can still push one event past 100 ms under heavy load (R10). |
| NFR-07 | Compatibility | Additive schema evolution; `CrewEvent.v` bumps only for breaking changes; logs from older and newer v0 writers remain replayable, keeping unknown kinds and unknown top-level and payload fields. A reader reports an event with an unsupported `v` (for v0, any value but `0`) as unsupported instead of misinterpreting it (ARCHITECTURE §5). |
| NFR-08 | Portability | macOS 13+, Linux (glibc and musl), Windows 10+. |
| NFR-09 | Accessibility | WCAG 2.2 AA; reduced-motion support; visible focus. |
| NFR-10 | Privacy | No telemetry. No network egress except the optional update check, which is off by default, and the launchers' download of the pinned release binary when no verified copy is cached or on `PATH` (plugin `bin/` launchers, FR-01; npm launcher, FR-02). |
| NFR-11 | Maintainability | Unit coverage ≥ 80% for normalizers and projectors; fixtures for every supported hook event. |
| NFR-12 | Supply chain | Reproducible builds via GoReleaser; signed checksums; SBOM; provenance attestation. |

---

## 7. External interfaces

### 7.1 CLI

| Command | Purpose |
|---|---|
| `specwave serve [--port 4777] [--host 127.0.0.1] [--unsafe-bind] [--detach] [--quiet] [--open]` | Start the server for this project, or attach to the one already running; a running server of an older version is stopped first and replaced, on the port it held unless a port is set (FR-04, ADR-083; a `dev` or `git describe` build on either side attaches). `--port 0` picks a free port and records it in `.specwave/run/server.json`. Starts that overlap in one project are serialized by a lock on `.specwave/run/serve.lock`, so one starts the server and the others attach, `--port 0` included. `--host` takes an IP address (or `localhost`); a non-loopback one needs `--unsafe-bind` and prints a warning (SEC-01). `--detach` runs in the background, logs to `.specwave/run/server.log`, and returns once `/healthz` answers. `--quiet` prints nothing on success except warnings on stderr (config warnings, the `--unsafe-bind` warning) and the `--open` link. `--open` prints `specwave dashboard: http://127.0.0.1:<port>/#token=<token>` and opens it in the default browser. It works on a fresh start, after `--detach`, and on attach. If no browser opener is available, it still prints the link, writes a one-line note to stderr, and exits 0 (FR-91, SEC-02). Without `--open`, an interactive foreground `serve` (no `--detach`, no `--quiet`), including one that attaches, behaves as if `--open` was given while `open_browser` is `true`, the default (§7.3); `--open=false` turns that off for one run. While this machine's interface addresses cannot be listed, a `server.json` naming an IP literal that is not loopback, link-local, multicast, or the wildcard, with a port and a pid that is a running process of the user, is kept: `serve` dials nothing, starts nothing, prints one stderr line naming no host or path (`specwave serve: the server record could not be checked: this machine's interfaces could not be listed to confirm its address, so it is kept; run "specwave doctor"`), and exits 1 (ARCHITECTURE ADR-073). Interrupted (SIGINT or SIGTERM) while it probes a recorded server, or while it waits for an older one to stop, it removes nothing more, starts nothing, prints nothing, and exits 1. Replacing an older server prints nothing with `--quiet`, and otherwise one stdout line before the usual one (`specwave: stopped version <old> (pid <pid>), starting <new>`); when that server cannot be stopped it attaches and exits 0, silent with `--quiet`, else with one stderr line naming both versions and `specwave stop`. A server on the port that is not this project's record is never stopped: it is a port conflict that names its version. |
| `specwave stop` | Stop the server for this project. Prints a message and exits 0 when nothing is running. A record kept because the interface list failed (as for `serve`) is not signalled: one stderr line, exit 1. Interrupted while it probes the recorded server, or while it waits for the server to exit, it signals and removes nothing more, prints nothing, and exits 1. `serve` runs the same stop sequence to replace an older server (FR-04, ADR-083). |
| `specwave status [--json]` | Show server, session, and change state, read-only. Reads `.specwave/run/server.json` and asks `/healthz`; with a healthy server it reads this start's token from `.specwave/run/token` (only when the run directory and the file are private to the user and not symlinks, and the token hashes to `token_hash`) and calls the token-gated `GET /v1/state` and `GET /v1/sessions` on loopback (user decision 2026-12-01, ADR-051). Prints running or not, port, PID, version, the dashboard URL without the token, the current session id and event count, and each change's id with its current stage (the furthest started stage in workflow order) and that stage's status. `--json` prints one object with `running`, `port`, `pid`, `version`, `outdated` (`true` only when both versions parse, neither is a local `git describe` build (FR-04), and the server's is strictly older than the binary's; `version` is `unknown` when `/healthz` answers anything but a plain version of ASCII letters, digits, `.`, `+`, and `-`; the text form then adds `outdated: the binary is <version>; run "specwave serve" to replace this server`), `url`, `session` (`{"id","events"}` or `null`), and `changes` (`[{"id","stage","status"}]`). The token never appears in any output. With no server it says so, names `specwave serve --open`, and returns within 1 s; a stale `server.json` is reported and left in place, and a record that names a host that is not an address of this machine is reported unusable (`running` false, `url` `""`) and never contacted (ADR-073). A token file it cannot use (missing, not private to the user, or not matching `token_hash`) leaves the session unknown (`null`) and still exits 0; a symlinked or foreign-owned runtime entry, `run/token` included, makes it exit 1 as for `serve` and `stop` (ARCHITECTURE §15). An unusable record is printed on stderr as `specwave status: ` and the reason `doctor`'s server health check prints for it, and a failed session read as a fixed cause (`unknown: the token file cannot be used: <cause>`, `unknown: the runtime directory cannot be used: <cause>` for `.specwave/` or `.specwave/run`, a route error, or `the cause is not shown, as it could name a path`), so no line holds a path or the project directory's name (SEC-05). The session read's connection is checked again at connect time (ADR-073). A record that `serve` and `stop` keep because the interface list failed is printed as `specwave status: the server record could not be checked: …` (`running` false, exit 1) with `check it with: specwave doctor`, never with the start hint. |
| `specwave export [--session <id\|latest>] [-o file] [--include-content]` | Write one session as a self-contained HTML page and the events file beside it (`<name>.events.jsonl`), from `store.dir`, with no running server (FR-70, `add-html-export`). `--session` defaults to `latest`; `-o` defaults to `specwave-<session>.html` in the current directory. Redacted by default: tool names, paths, stages, timings, and token counts only; prompts, tool input and output, and message bodies need `--include-content`, and `export.redact: false` never includes content by itself (a stderr line says so). Secrets stay masked either way. Prints the session id, event count, and both paths. Exit `1` for an unknown session, an empty store, or an I/O error; `2` for a usage error. |
| `specwave replay <events.jsonl> [--speed n] [--port n] [--open[=false]]` | Serve a recorded session read-only on `127.0.0.1` and print the dashboard link `http://127.0.0.1:<port>/#token=<token>&replay=<speed>`, which opens the dashboard in replay mode (FR-72). `--speed` is `1`, `2`, `4`, or `8` (default `1`); flags may follow the file. `--port` defaults to `0` (a free port, never the live server's). The link is always printed; it is opened in the browser when `open_browser` is `true` or `--open` is given. The file is read with `event.Decode`; lines that do not decode are skipped and counted on stderr. The server keeps an offset index of the file and the folded state, not the events: each stream request reads the file again, so a 100k-event recording with 10 viewers stays within NFR-02. It writes no file and needs no running server. Exit `1` for a missing or non-regular file, a file over 256 MiB, or a file with no valid event (each message names the file), or a port in use (the message names the address); `2` for a usage error (no file, a speed other than 1, 2, 4, 8). Mutating routes answer `409` (§7.2). |
| `specwave demo [--speed n] [--port n] [--open[=false]]` | Serve the bundled demo session read-only on `127.0.0.1` through the replay path (FR-73, ADR-064): same link, `--speed`, `--port` (default `0`, a free port, never the live server's), and `open_browser` rules as `specwave replay`. Also reached as `specwave --demo` (what `npx @santekno/specwave --demo` runs) and `specwave serve --demo`. It reads no hook, runs no OpenSpec CLI, reads no transcript, makes no outbound request, and writes no file; the decision, note, and pause routes answer `409` as in replay mode. It stops on interrupt. |
| `specwave hook [--harness claude-code]` | Command-hook forwarder. Reads one hook payload (≤ 1 MiB) on stdin, reads the port and pid from `.specwave/run/server.json` in the working directory, and POSTs the payload unchanged to `http://127.0.0.1:<port>/v1/hooks/<harness>` only while that pid is a running process of the user who runs the forwarder; a record with no pid, a pid of 0 or below or above 2147483647, an exited or zombie pid, or another user's pid sends nothing (a crashed server's port may be held by another process; ARCHITECTURE ADR-066, ADR-071). On macOS and Linux the process is read from the kernel's record and its uid compared with the forwarder's for every caller, root included; on other Unix (not release targets) the check is `kill(pid, 0)`, so a zombie passes and a root forwarder checks only that the pid is running. Connects to `127.0.0.1` only: no proxy, no redirects, any host in the file ignored. Refuses a `server.json` or runtime directory that is a symlink, not a regular file or directory, foreign-owned, hard-linked, or group/other-accessible, and reads it without blocking (SEC-05). Prints the reply only when it is empty or exactly one JSON object that is a contract response for the payload's event (never `continue`, `updatedInput`, or `updatedPermissions`); otherwise prints nothing. Budget: 2 s, or `approval.hold_seconds` + 5 s for `PermissionRequest` (hold clamped to 1–140, so at most 145 s). Always exits 0; writes to stderr only with `SPECWAVE_DEBUG=1` (or for `-h`). Wired for `SessionStart` and `SessionEnd` by the plugin's `hooks/hooks.json`, through the `bin/specwave` launcher and from `$CLAUDE_PROJECT_DIR` when it is set, and for every event by `hooks/hooks.command.json` when the port is not 4777 (ARCHITECTURE §10). |
| `specwave doctor` | Diagnose the installation, read-only: harness version (Claude Code ≥ 2.1.307, from `claude --version`), OpenSpec CLI presence and version (`openspec --version`; a supported version passes and names the range and the version tested with; missing, below 1.11, above the tested 2.3 minor, or unknown is a warning, never a failure, FR-26, ADR-082), port ownership (free, this project's server, another Specwave server, or another process named when the OS says), hook wiring for every FR-10 event (Claude Code settings and the enabled plugin), `.specwave/` modes (`0700` directories, `0600` files; a `config.yaml` readable by others is a warning, writable by others a failure), and server health (a server older than this binary is a warning, never a failure, with the one fix `specwave serve`, which replaces it; a same, newer, `dev`, or unparseable version, or a local `git describe` build on either side, passes; a record that names a host that is not an address of this machine fails it, is never contacted, and gets the same remove fix as any unusable record; a record that `serve` and `stop` keep because the interface list failed fails it as one that could not be checked, never contacted, with the fix `specwave doctor`, which removes nothing; ADR-073). Events wired only by HTTP hooks to a port other than the configured one are a wiring warning. One line per check; each failure prints its reason and exactly one remediation command, and a command that names a `.specwave/` entry prints it relative to the project only when every character is an ASCII letter, digit, `.`, `_`, `-`, `/`, a space, or on Windows the `\` separator, the name does not start with `-`, and on Windows no path part ends in a space or a dot; any other name (a quote, a backslash on POSIX, a typographic quote, a non-ASCII character, a Windows part such as `x.` that Win32 would trim) gets a fix that names no entry (SEC-05). A reason shows a `.specwave/` name as it is only when it is on that allowlist with no space and at most 160 characters; any other name is shown double-quoted with every space, control, layout, and non-ASCII character escaped and cut at 160 characters with `...`, and an error cause in a reason (the `.specwave/` walk's, the `server health` check's, and the version probes', which show an exit status, a signal, a timeout, or the OS cause alone) names no path; no reason prints the project path except as the start of a sibling path outside the project, such as `<project>-claude/settings.json`, which it shows as it is (the hooks check names a project settings file relative to the project), the text of `.specwave/config.yaml` (the `port` check only says the configuration could not be read), or a run of spaces (doctor folds each run into one space) (SEC-05). Exits `1` when a check failed, `0` otherwise (FR-05). Starts nothing and writes nothing. |
| `specwave version` | Print version, commit, and build date. |

Exit codes: `0` success, including attaching to a running server and `stop` with nothing running; `1` runtime failure (port in use, I/O error, background server did not answer, `--open` found no token file matching the running server, an invalid value in a config file or `SPECWAVE_*` variable); `2` usage error (unknown command or flag, a flag value of the wrong type or out of range, refused non-loopback bind).

`serve` prints the session token only with `--open`, inside the dashboard link, and never logs it. The token is kept in server memory and in `.specwave/run/token` (`0600`, removed on stop), which lets an attaching `serve --open` rebuild the link. `server.json` holds only its SHA-256 (`token_hash`). The browser keeps the token in memory only (SEC-02, ARCHITECTURE §8, ADR-023).

### 7.2 HTTP API (summary)

Every request on every route passes the `Host` check, then the `Origin` check (SEC-03; `403` `{"error":"forbidden"}`), then the token check on token-required routes (SEC-02; `401` `{"error":"unauthorized"}` with `WWW-Authenticate: Bearer`, no side effect). "Requires the token" means `Authorization: Bearer <token>`. No CORS headers are sent.

| Method | Path | Purpose |
|---|---|---|
| `POST` | `/v1/hooks/{harness}` | Ingest a hook payload. No token (SEC-04 compensates); loopback peer only, body ≤ 1 MiB. Always `200` with an empty body or a JSON object, except `403` for a foreign `Host`/`Origin` or a non-loopback peer (ARCHITECTURE §8). |
| `GET` | `/` and static assets | The embedded dashboard and its static assets, with the CSP (SEC-08). No token; `Host` and `Origin` are still checked. |
| `GET` | `/v1/state` | Full projection snapshot of the current session, or `?session=<id>`; `404` for an unknown id. Carries a read-only `settings` block: `settings.ui.language` and `settings.interaction.steer`. Requires the token. |
| `GET` | `/v1/stream` | Server-Sent Events; resumes from `Last-Event-ID` exactly once and in order, or sends `event: resync` (then refetch `/v1/state`). Requires the token, as a header or `?token=`; the only route that accepts a query token. |
| `POST` | `/v1/approvals/{id}/decision` | Approve (`{"outcome":"allow"}`) or deny (`{"outcome":"deny","message":"…"}`, message optional). Requires the token. `200`, `400` (malformed body), `401`, `404` (unknown id), `409` (already decided, expired, or released) (ARCHITECTURE §8). |
| `POST` | `/v1/agents/{id}/notes` | Queue a steering note for one agent, optionally in the session named by `?session=<id>` (without it, an id live in more than one session gets `409`). `201`, `400`, `401`, `403` (while `interaction.steer` is off), `409` (agent not running, ambiguous without a session, or queue full), `503` (busy: retry) (ARCHITECTURE §8). Requires the token. |
| `DELETE` | `/v1/agents/{id}/notes/{note_id}` | Withdraw a note that is still queued. `204`, `401`, `403`, `409` (not queued), `503` (busy) (ARCHITECTURE §8). Requires the token. |
| `PUT` / `DELETE` | `/v1/agents/{id}/pause` | Pause or resume one agent, optionally in the session named by `?session=<id>` (as for notes; a resume without it lifts the agent's pauses in every session). `204`, `400`, `401`, `403` (while `interaction.steer` is off), `409` (pause only: agent not running, ambiguous without a session, or 4,096 agents paused), `503` (busy: retry) (ARCHITECTURE §8). Requires the token. |
| `GET` | `/v1/sessions` | List recorded sessions, newest first, with change ids and a `current` flag. Requires the token. |
| `GET` | `/v1/export` | Download an HTML export of one session (`?session=<id\|latest>`, `?content=0\|1`; `400` `invalid_export`, `404`, `503` `export_unavailable`; ARCHITECTURE §8). Redacted unless `content=1`. Requires the token (header only). |
| `GET` | `/healthz` | Liveness and version. No token. |

`/v1/state`, `/v1/sessions`, and `/v1/export` change nothing, but they return session data, so they require the token too. This extends SEC-02 beyond mutating endpoints and the stream (`add-api-auth-guard`, 2026-11-28). Only `127.0.0.1:<port>` and `localhost:<port>` are accepted as `Host`, so the dashboard cannot be used over a `::1` or LAN bind.

**Replay mode (user decision 2026-12-01, ARCHITECTURE §8, ADR-058).** Under `specwave replay`, and under `specwave demo` (the bundled recording, FR-73, ADR-064), the same server serves a recording read-only. `POST /v1/approvals/{id}/decision`, `POST`/`DELETE /v1/agents/{id}/notes…`, and `PUT`/`DELETE /v1/agents/{id}/pause` answer `409` `{"error":"read-only replay"}` (after the token check; `401` without it) and change nothing. `GET /v1/stream` sends every event of the file as a `crew` message from the start, with no resync limit, and then closes; `GET /v1/state` is the fold of the file; `POST /v1/hooks/{harness}` answers `200` with `{}`, or an empty body for `PermissionRequest` (SEC-07), and records nothing. No new route exists. The demo adds no route, key, or event kind.

Full contracts are in ARCHITECTURE.md §8.

### 7.3 Configuration

Precedence, per key: flags > environment (`SPECWAVE_*`) > `./.specwave/config.yaml` (project file) > user file > defaults. The user file is `$XDG_CONFIG_HOME/specwave/config.yaml` when `XDG_CONFIG_HOME` is an absolute path, otherwise `$HOME/.config/specwave/config.yaml` (`%USERPROFILE%` stands in for an unset `HOME` on Windows). The full reference, with an example file, is [CONFIG.md](CONFIG.md).

| Key | Default | Environment | Meaning |
|---|---|---|---|
| `port` | `4777` | `SPECWAVE_PORT` | Listen port on `127.0.0.1`, `0`–`65535`; `0` picks a free port. Flag: `serve --port`. |
| `open_browser` | `true` | `SPECWAVE_OPEN_BROWSER` | Open the dashboard on start. Applies to an interactive foreground `serve` (also `npx @santekno/specwave serve`) and `specwave replay` (which also takes `--open`, and always prints its link): `serve --detach` and `serve --quiet` never open a browser unless `--open` is passed, so the plugin's `SessionStart` hook (`serve --detach --quiet`) never does (user decision 2026-11-28). While it is `true`, such a `serve` behaves as if `--open` was given, also when it attaches; `--open` always opens and `--open=false` never does (§7.1). |
| `approval.hold_seconds` | `120` | `SPECWAVE_APPROVAL_HOLD_SECONDS` | Maximum hold for a permission request, `1`–`140`. A larger value stops `serve` with a message citing the 150 s `PermissionRequest` hook timeout; it is never clamped (user decision 2026-11-28, ARCHITECTURE §7.4). |
| `interaction.steer` | `false` | `SPECWAVE_INTERACTION_STEER` | Enable steering notes and pause. |
| `interaction.pause_max_seconds` | `600` | `SPECWAVE_INTERACTION_PAUSE_MAX_SECONDS` | A pause lifts by itself after this long, `1`–`86400`. |
| `openspec.poll_seconds` | `5` | `SPECWAVE_OPENSPEC_POLL_SECONDS` | Reconciliation interval while active, `1`–`3600`. |
| `store.dir` | `./.specwave` | `SPECWAVE_STORE_DIR` | Where session event logs go (`<store.dir>/sessions/`); a non-empty path without NUL, relative to the project directory. Runtime files (`run/server.json`, `run/token`, `run/hash_key`, `run/server.log`, `run/serve.lock`) always stay in the project's `./.specwave/run/`, because `specwave hook` finds the server from the working directory (ARCHITECTURE §9, ADR-037). The event store takes it as `store.Options.Dir`; `serve` passes it from `add-hook-ingest`. Set in the project file, it is confined to the project directory (symlinks resolved; outside it, `serve` warns and uses `./.specwave`; ARCHITECTURE §9, §11). |
| `store.capture_content` | `true` | `SPECWAVE_STORE_CAPTURE_CONTENT` | Store prompts and tool I/O locally. Set `false` to record metadata only. Either way, known secret patterns are replaced by `[redacted]` before an event is stored or sent to the dashboard (SEC-06). |
| `store.keep` | `false` | `SPECWAVE_STORE_KEEP` | `true` keeps every session: no 30-day retention prune at start (§8). The event store takes it as `store.Options.Keep`; `serve` passes it from `add-hook-ingest`. |
| `export.redact` | `true` | `SPECWAVE_EXPORT_REDACT` | Redact exports unless overridden per export. |
| `ui.language` | `auto` | `SPECWAVE_UI_LANGUAGE` | `en`, `id`, or `auto` (the browser's preferred `en` or `id`, else `en`). The dashboard reads it from the `/v1/state` session settings (`add-state-stream-api`); a language chosen in the header is stored in that browser and wins. |

Environment names are `SPECWAVE_` plus the key upper-cased with `.` replaced by `_`; an empty value counts as unset. Files are YAML 1.2 read strictly (`yes` is a string, not a boolean), at most 1 MiB, with keys nested (`approval:` / `hold_seconds:`) or dotted (`approval.hold_seconds:`). Unknown keys, in a file or as a `SPECWAVE_*` name, are logged as a warning that suggests the closest known key or variable name within 2 edits, when there is one, and never stop the server. Three `SPECWAVE_*` names are reserved for the forwarder and the plugin launchers, are not keys, and are ignored without a warning: `SPECWAVE_DEBUG`, `SPECWAVE_RELEASE_BASE_URL`, `SPECWAVE_LAUNCHER_PROBE` (CONFIG.md, ARCHITECTURE §10). A value of the wrong type or out of range stops `serve` with a message naming the key, the value, its source (file and line, variable, or flag), and the allowed values: exit `2` when a flag holds it, `1` for a file or the environment (§7.1). The configuration is read once at start; there is no reload.

---

## 8. Data requirements

- **Event log:** one append-only JSONL file per session at `<store.dir>/sessions/<session_id>/events.jsonl`, one `CrewEvent` per line, at most 2 MiB a line. This is the system of record. Beside it, `meta.json` (harness, versions, first and last event time, event count) is a cache rebuilt from the log. Session ids that differ only in letter case are refused, so case-insensitive file systems never merge two sessions. Recovery truncates a torn final line and skips, counts, and keeps unreadable lines (ARCHITECTURE §9).
- **Projection:** in memory, rebuilt by replaying the log; `session`, the collections `changes`, `agents`, `messages`, `requests`, and `cursor` (ARCHITECTURE §6).
- **Retention:** sessions whose last event is older than 30 days are pruned on start unless `store.keep` is `true` (§7.3). The age is `meta.json`'s `last_ts`, or the session directory's modification time when that is missing. Nothing leaves the machine.
- **Git hygiene:** `specwave serve` adds `.specwave/` to `.git/info/exclude` when it creates the directory. It never edits `.gitignore`.

The `CrewEvent` schema is specified in ARCHITECTURE.md §5.

---

## 9. Compatibility

| Component | Minimum | Tested | Notes |
|---|---|---|---|
| Claude Code | 2.1.307 | 2.1.332 | Needs correct sub-agent transcript token usage. The context meter (FR-52) is hidden with `reason: "version"` below it when the version is known; an unknown version never hides it. 2.1.310+ enables optional OTel parent ids. Hook-response scope (R7, R8) and `Workflow` run hooks (R11) verified on 2.1.332; fixtures in `testdata/hooks/claude-code/2.1.332/`. 2.1.332 runs only command (and `mcp_tool`) hooks on `SessionStart`, so `SessionStart` and `SessionEnd` use command hooks (FR-10). The minimum is enforced as a warning only: a version below it gives a `version_warning` note (FR-14), never a refusal. Hook payloads carry no version; it comes from the command-hook environment (FR-14). On Windows those command hooks need Git Bash; without it they fail (silently for `SessionStart`) and no server starts (ARCHITECTURE §10). |
| OpenSpec CLI | 1.11.0 | 1.11.0, 1.17.0, 2.2.0, 2.3.0 | Optional. Read through `--json` output only, plus `openspec --version` as metadata for a notice (ADR-047). Recorded output in `testdata/openspec/`. |
| Browsers | last 2 versions of Chrome, Edge, Firefox, Safari | | SSE and CSS `color-mix()` required. |
| Go (build) | 1.23 | | Not needed by users. |
| Node (launcher) | 18 | 20, 22, 24 | Only for `npx`; the server itself does not use Node. `npm/package.json` sets `engines.node` to `>=18`. |

**Harness independence.** All harness-specific code lives behind an adapter that converts native payloads to `CrewEvent`. No package outside `internal/adapter/` may reference a harness-specific field name. `internal/archtest` enforces this for Claude Code hook field names in string literals and struct tags of non-test Go files (ARCHITECTURE §4).

---

## 10. Security and privacy requirements

| ID | Requirement |
|---|---|
| SEC-01 | Bind to `127.0.0.1` only. Non-loopback binds require an explicit `--unsafe-bind` flag and print a warning. |
| SEC-02 | Generate a random 256-bit token per server start. All mutating endpoints, the SSE stream, and every endpoint that returns session data (`/v1/state`, `/v1/sessions`, `/v1/export`; read routes added 2026-11-28 by `add-api-auth-guard`) require it. The token is delivered only in the URL fragment of a dashboard link: the one printed by `serve --open`, or the one `specwave replay` prints for its own per-run token (ADR-058). It is kept in browser memory only, and never logged. On disk only `.specwave/run/token` (`0600`, removed on stop) holds it; `server.json` holds its hash. |
| SEC-03 | Validate `Host` (`127.0.0.1:<port>` or `localhost:<port>`) and `Origin` (when present, the same host and port over `http`) on every request to defeat DNS rebinding and cross-site requests. Emit no CORS headers. |
| SEC-04 | The hook endpoint accepts loopback connections only and enforces a 1 MiB body limit. |
| SEC-05 | Runtime files are created with mode `0600`, directories `0700`. |
| SEC-06 | Redact by default on export (FR-71). Apply secret-pattern masking (API keys, bearer tokens, private keys, `.env` values, credentials in URLs) to captured content before it is stored or reaches the UI (ARCHITECTURE §11). |
| SEC-07 | Never auto-approve. A dashboard decision is a human action tied to the token. Settings-level `deny` rules are never overridden. Structural: the hook handler never asks a responder about a `PermissionRequest`, so only the approval broker, after a token-gated decision, can return a decision body; timeout, no viewer, last viewer leaving, shutdown, and any error answer with an empty body (ARCHITECTURE §7.4, ADR-049). |
| SEC-08 | Serve the UI with a strict Content-Security-Policy: no remote scripts, no inline event handlers, no `eval`, and no framing by another origin (`frame-ancestors 'none'`). |
| SEC-09 | All agent-originated text is rendered as text, never as HTML. |
| SEC-10 | No telemetry, analytics, or remote logging. |
| SEC-11 | Steering notes are text typed by the token holder, nothing else. Specwave never composes, rewrites, or auto-sends a note, and never forwards one agent's output as a note. Every note and its delivery is logged. |
| SEC-12 | Pause can only deny. No interaction feature can grant a permission, change tool input, or bypass a settings-level rule. |

---

## 11. Testing and acceptance

| Layer | Approach |
|---|---|
| Normalizers | Table tests over recorded hook fixtures per harness version. |
| Projector | Golden-file tests: `events.jsonl` in, projection JSON out, from the shared set in `testdata/sessions` that the TypeScript reducer also runs. Replay must be deterministic. |
| Correlation | Synthetic and recorded parallel fan-outs (2, 6, 20 agents; nested spawns; interleaved starts). |
| Approval | Integration test with a fake harness: hold, approve, deny, timeout, no-viewer, server restart mid-hold. |
| API | Contract tests for auth, Origin/Host checks, body limits, and SSE resume. |
| UI | Component tests plus one Playwright flow against the demo session; axe accessibility scan. |
| Install | CI matrix that installs from the release artifact on Linux (amd64, arm64, musl), macOS (arm64, amd64) and Windows: checksums, `scripts/install.sh`, `specwave version`, `serve`/`stop`, and `specwave demo` headless (the demo step, `scripts/demo-check.sh`, compares the served projection and event stream with `testdata/sessions/demo.*`; it is required for a non-prerelease tag, `SPECWAVE_REQUIRE_DEMO=1`). Release binaries are reproduced on the tag and must equal the checksums pinned in the plugin before it (ARCHITECTURE §14, `docs/RELEASING.md`). |

**Release gate for v0.1.** All P0 requirements pass; the demo session replays identically on all five platforms; a clean-machine install meets G1.

---

## 12. Milestones

| Milestone | Days | Deliverable |
|---|---|---|
| **M0 Skeleton and spikes** | 1–2 | Repo, CI, GoReleaser, `serve`, `/healthz`, embedded placeholder UI, plugin manifest. Two spikes: does `additionalContext` returned to a sub-agent's tool hook reach that sub-agent, and what does `continue: false` stop |
| **M1 Ingest and store** | 3–4 | Hook endpoint, normalizer, JSONL store, projector, `/v1/state`, SSE |
| **M2 Crew and messages** | 5–7 | Parent correlation, agent cards, message stream, transcript meter |
| **M3 Stages** | 8–9 | Skill and Bash detection, OpenSpec reconciliation, pipeline UI, change board, worktree labels |
| **M4 Approvals and steering** | 10–11 | Hold, decision API, inbox UI, fallback paths; note queue and delivery behind the experimental flag |
| **M5 Export, replay, demo** | 12–13 | Redacted export, replay controls, bundled demo |
| **M6 Release** | 14 | npm launcher, docs, README GIF, v0.1.0 |

---

## 13. Risks and open questions

| # | Item | Plan |
|---|---|---|
| R1 | The hooks reference documents environment interpolation for HTTP hook `headers` only, not for `url` (checked 28 Nov 2026). A dynamic port cannot be assumed. | **Fallback exists (`add-hook-forwarder`, 28 Nov 2026).** HTTP hooks keep fixed port 4777 in v0.1 (ADR-007). Anyone who must use another port, or whose admin restricts HTTP hook targets with `allowedHttpHookUrls`, points the plugin at `hooks/hooks.command.json`, where every event runs the `specwave hook` forwarder (§7.1), which reads the port from `.specwave/run/server.json`. Measured cost: forwarder round trip p99 19–28 ms with process spawn (ARCHITECTURE §10). Parity checked 2 Dec 2026 (`add-hook-forwarder` task 4.3): the 34 recorded 2.1.332 payloads sent through `hooks.command.json` on port 5900 give the same logs and `/v1/state` as the same payloads over HTTP hooks; not yet checked with a live Claude Code session. **Update 2026-12-10 (`start-server-on-first-prompt`, ADR-075):** both files start the server on the first prompt through an `async` `UserPromptSubmit` command, so a plugin installed mid-session gets a server without `SessionStart`; keeping HTTP hooks as the default (NFR-01) means Claude Code may show a non-blocking `hook failed` notice per HTTP hook while no server listens (FR-06). |
| R2 | Parent inference may be wrong under heavy parallel fan-out. | **Measured (`add-parent-correlation`, 30 Nov 2026).** Links start `inferred` by type order and become `explicit` from the spawn call's `child_id` (ARCHITECTURE §7.2). On re-addressed recorded fixtures (7 sessions, 46 agents) every final parent is right; at `agent.spawn` 44/46 parents and 23/46 briefs (paired with their own call) are right, and a corrected link stays unseen until the report (follow-up for `add-crew-canvas`). A live six-way recording is a follow-up. Remaining plan: adopt OTel `parent_agent_id` in v0.2; adopt a native hook field if one ships. |
| R3 | OpenSpec skill names changed between 1.x and 2.x and may change again. | Names recorded from the real CLI on 2026-11-30 (1.17.0, 2.2.0) and 2026-12-10 (2.3.0, unchanged). The stage detector reads directory names from the installed skills at start, maps them by suffix, falls back to a built-in table, and notes an unknown `openspec-*` name instead of guessing (`add-stage-detection`). |
| R4 | Hook latency may be felt in long sessions. | Enforce NFR-01; make every hook except `PermissionRequest` return immediately. |
| R5 | Upstream or the harness vendor ships an overlapping feature. | Keep the differentiators in §1: OpenSpec awareness, approvals, replay. |
| R6 | Name is one letter from SpecWeave, an active tool in a neighbouring category, and matches two small "SpecWave" repos. | **Accepted with mitigations:** publish only as `@santekno/specwave`, never the unscoped name; write "Specwave for OpenSpec" on first mention; keep the "Not SpecWeave" notice in the README and on the site. Revisit if confusion shows up in issues or if the other project objects. The binary and package name remain a single constant so a rename stays cheap. **Checkpoint:** the first npm publish is blocked until the maintainer re-confirms this decision, per the release checklist in `CONTRIBUTING.md` (and `docs/RELEASING.md` once it exists). |
| R7 | `additionalContext` is documented for tool hooks, and hooks run inside sub-agents, but the docs do not state that context returned to a sub-agent's hook lands in that sub-agent's conversation. | **Resolved, passed (M0 spike, Claude Code 2.1.332, 28 Nov 2026).** `additionalContext` returned to a sub-agent's `PreToolUse`/`PostToolUse` lands in that sub-agent's conversation only, for foreground and background sub-agents (RESEARCH.md §5.8). Notes are delivered directly to the target agent (ARCHITECTURE §7.5). The orchestrator relay is kept only for notes that expire when their agent ends (ADR-016). `interaction.steer` still defaults to `false`; changing it is a separate user decision (§5.8). |
| R8 | The scope of `continue: false` inside a sub-agent is undocumented: it may stop the whole session. | **Resolved (M0 spike, Claude Code 2.1.332, 28 Nov 2026).** It stops only the issuing sub-agent; the sibling and the orchestrator continue. But it is silent: the tool call on `PreToolUse` still runs, no `SubagentStop` fires, and the orchestrator sees `status: "completed"` with an empty report (RESEARCH.md §5.8). Still not used in v0.1 (ADR-013). Pause uses `permissionDecision: "deny"`. |
| R9 | Scope creep toward a general OpenSpec UI. | The adopt/skip table in RESEARCH.md §4.5 is the boundary. New viewer features need a link to an interaction use case. |
| R10 | NFR-06's 100 ms bound includes the fsync itself. The store arms its batch timer early by a running estimate of flush overhead plus a 10 ms margin (ADR-035), but an fsync spike larger than that headroom (about 13 ms or more on an M2 Pro under heavy host load) can still make one event durable after 100 ms. The wall-clock tests that check the bound (`TestFsync*_NFR06` in `internal/store`) may be sensitive on shared CI runners. | **Open (`add-event-store`, 28 Nov 2026).** Measured 90/90 passes locally at the 10 ms margin, worst 98.5 ms at 200 events/s; a process crash loses nothing either way, only power loss within the window is at stake. The timing tests run in `make test` (with `-race`) on the `ubuntu-latest` CI job. **Decision (orchestrator, on QA's recommendation, loop round 3, 29 Nov 2026): relax the CI tolerance, not the margin.** When the test binary has `-race` or `CI` is set, `TestFsync*_NFR06` assert only properties that survive a slow shared host: every fsync starts within 3 × `FlushInterval` (300 ms) of its event, every event is durable within 5 × `FlushInterval` (500 ms), and the sustained run makes at most span/(`FlushInterval`/2) + 3 fsyncs. These bounds catch a dead or late-armed timer; they were widened from 1× and 2× after a GitHub runner stalled 133 ms before an fsync and made an event durable at 213 ms under `-race` (PR #15, 29 Nov 2026). They still log the strict measurement. Local runs without `-race` keep the strict bounds (durable ≤ 100 ms; at most span/100 ms + 3 fsyncs). The 100k recovery time and RSS bounds (NFR-02) are asserted only without `-race`, and until `add-release-pipeline` CI ran only `-race`, so they were local-only checks. Since 2026-11-30 the `lint and test` job also runs `go test -count=1 ./...` without `-race`, so CI now asserts them. **Update 2026-12-04 (`harden-ci-timing-flakes`, status stays Open):** a CI run still failed `TestFsyncTimeBound_NFR06` at 320 ms against the 300 ms tolerant bound (PR #72), one host stall of about 220 ms. The bounds do not change. In both modes the wall-clock checks (`TestFsyncTimeBound_NFR06`, `TestFsyncSustained200PerSecond_NFR06`, and the forwarder latency check, NFR-01) now repeat a latency miss once on a fresh instance and fail only on two misses; a miss that repeats still fails. The batching count bound (at most span/(`FlushInterval`/2) + 3 fsyncs, strict span/100 ms + 3) is never repeated, and `TestFsyncCountBound_NFR06` repeats nothing. |
| R11 | Workflow agents (`Workflow` tool, `/workflows`) cannot be linked to their run by a harness field: on Claude Code 2.1.332 `SubagentStart` carries no run id, task id, phase, or label, and the run id appears only in the `agent_transcript_path` of `SubagentStop`. A script that sets `agentType` also makes a workflow agent look like an `Agent` spawn. | **Recorded (`spike-workflow-hooks`, 1 Dec 2026, Claude Code 2.1.332; RESEARCH §5.2).** `add-workflow-runs` creates a run from the `Workflow` `PostToolUse` (`runId`, `taskId`), links agents explicitly at `SubagentStop` from the transcript path, links at `SubagentStart` only by inference (exactly one run in flight and no pending `Agent` spawn), shows the end from the `<task-notification>`, and shows a run that leaves `background_tasks` with no notification as no longer reported. Labels and phases are not in hooks and stay out of v0.1. **Applied (`add-workflow-runs`, 1 Dec 2026, FR-36, FR-37, ADR-059):** the run kind is `workflow.run`; cloud `remote_launched` runs carry no `runId` (reported, RESEARCH §5.2) and get no run card. Ask Anthropic for a native run field. Fixtures: `testdata/hooks/claude-code/2.1.332/workflow-*.json`. |
| R12 | A change archived while the server is down, or before the session first listed it, is never reported archived: the poller recognises an archive only for a change it has listed, and forgets a change after three cycles absent from the CLI's list. OpenSpec may also change its CLI JSON or archive folder naming. | **Accepted limitation (`add-openspec-reconciler`, user decision 1 Dec 2026).** The change keeps its last known state. Decoders are lenient (unknown fields ignored, missing ones degrade the view), a version outside 1.11 to 2.3 only adds a notice (ADR-082), and the four recorded versions agree on every field read. Re-record fixtures and edit the version table when OpenSpec ships a new minor. A change archived in a store root is reported through `openspec list --archived --json` (`support-openspec-2-3`); a CLI that rejects `--archived` (1.11.0) leaves it unreported. |

---

## 14. Licensing and trust

- **License:** MIT, matching OpenSpec and most of the surrounding ecosystem.
- **Dependencies:** MIT, BSD, Apache-2.0, or ISC only. No GPL or AGPL code may be copied in; this excludes reuse of `spec-workflow-mcp` source. `make lint` checks every Go module compiled into the binary or its tests (`scripts/licensecheck`, reviewed exceptions pinned per version in `scripts/licensecheck/allowlist.txt`). The first third-party Go module is `go.yaml.in/yaml/v3` v3.0.6 (MIT and Apache-2.0, pure Go), approved by the user 2026-11-28.
  - **Exception (user decision, 28 Nov 2026; ARCHITECTURE ADR-021):** MPL-2.0 is allowed for test-only tools that are never distributed, today `axe-core` and `@axe-core/playwright` in the browser checks under `web/e2e`. The exception does not extend to runtime or build-time dependencies or to anything that ends up in `web/dist` or the binary. Related exception (user decision, 30 Nov 2026, ARCHITECTURE ADR-021): non-permissive licences, for example MPL-2.0, are allowed for release and CI tools that are never distributed and whose code never enters the binary, `web/dist`, or a release asset; their outputs, such as SBOM files, are data. Today that is Syft (Apache-2.0, with MPL-2.0 and other licences in its Go dependency tree), which writes the SBOMs, installed from Anchore's cosign-verified release.
  - **Exception (user decision, 30 Nov 2026; ARCHITECTURE ADR-040):** a GPL-licensed tool may run in CI only, and only the copy preinstalled on the GitHub-hosted runner image; it is never vendored, downloaded into the repository or by a workflow, linked, imported, or distributed, and nothing it outputs ships. Today that is ShellCheck (GPL-3.0) on `ubuntu-latest`, which lints `bin/specwave` and `scripts/*.sh`, directly and through actionlint. AGPL is not covered. OS images and system packages in CI test environments (the Alpine musl leg's BusyBox `sh` and `apk` packages, Playwright's apt system packages) are not dependencies of Specwave, provided nothing from them ships in the binary, `web/dist`, or a release (user decision, 30 Nov 2026).
- **Fonts:** Inter and JetBrains Mono, both SIL OFL 1.1, self-hosted in the binary: variable-weight Latin subsets (normal style only; italic is synthesised) from fontsource 5.3.0, under `web/public/fonts` with their OFL texts. The dashboard loads no font from Google Fonts or any other origin (NFR-10, SEC-08).
- **Attribution:** the README states that Specwave for OpenSpec is an independent project, that OpenSpec is a project of Fission AI, and that it is not related to SpecWeave.
- **Package name:** `@santekno/specwave` on npm. The unscoped name `specwave` is not used.
- **Repository hygiene expected before v0.1.0:** `LICENSE`, `SECURITY.md` with a private reporting channel, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, signed release checksums, and an SBOM attached to each release.
  - Present: `LICENSE` (MIT), `SECURITY.md` (GitHub private vulnerability reporting, enabled on the repository 28 Nov 2026), `CONTRIBUTING.md` (including the R6 release checkpoint), `CODE_OF_CONDUCT.md` (Contributor Covenant 2.1). `add-project-hygiene-docs` added the last three and checked `LICENSE`.
  - Signed release checksums (cosign keyless bundle), an SBOM per archive, and a provenance attestation are produced by `release.yml` on every tag (`add-release-pipeline`, `docs/RELEASING.md`); the first release that carries them is v0.1.0.
