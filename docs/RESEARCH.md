# Specwave — Research & Competitive Analysis

| | |
|---|---|
| **Status** | Research complete, informs TRD v0.1 |
| **Research date** | 27–28 November 2026 |
| **Author** | Ihsan Arif Rahman (Santekno) |
| **Question** | Is a real-time orchestration dashboard for OpenSpec + sub-agents worth building, and does one already exist? |

> **How to read this document.** Every claim is tagged **[verified]** (checked against a primary source: official docs, release notes, issue tracker, npm registry, or a local install), **[reported]** (taken from an aggregator or third-party article and not re-checked), or **[inference]** (our own conclusion). This ecosystem ships weekly; re-check anything load-bearing before relying on it.

---

## 1. Summary

**The idea is relevant and the gap is real.** As of 27 November 2026 we found no open-source tool that combines all three of:

1. an **OpenSpec stage pipeline** (explore → propose → apply → verify → archive),
2. a **real-time sub-agent tree** with brief/report message flow, and
3. a **two-way approval inbox** driven from the dashboard.

Each piece exists somewhere on its own, so the product must be sharply differentiated: it is an integration gap, not a technology gap, and integration gaps are easy to copy.

Three findings change the original plan:

- **`/opsx:*` is gone.** OpenSpec 2.0.0 (11 Nov 2026) removed the `/opsx:*` slash commands in favour of skills such as `/openspec-propose`. The originally imagined `/opsx:dashboard-orchestration` syntax was obsolete before the repository existed. **[verified]**
- **Build a companion plugin, not a fork.** OpenSpec released a breaking 2.0 and two further minor versions within fifteen days. A fork would be stale immediately. **[inference]**
- **Generic agent observability is saturated.** The value is in OpenSpec domain context, not in "showing hook events". **[inference]**

**Recommendation:** ship a Claude Code plugin plus a single Go binary with an embedded UI. Target a two-week MVP whose headline feature is a replayable demo.

**Positioning (added 28 Nov).** The differentiator is real-time *interaction* with the crew: approve, steer, and pause individual sub-agents from the dashboard. Viewer features are borrowed from existing OpenSpec UIs only where they serve that (§4.5), and the mechanism is hook responses, not an embedded terminal (§5.8).

---

## 2. Upstream: the state of OpenSpec

| Item | State (Nov 2026) | Tag |
|---|---|---|
| Latest release | **2.2.0** (24 Nov 2026): a `/openspec` skill router that picks the right OpenSpec skill from a plain-language request | verified |
| 2.1.0 / 2.1.1 (17, 19 Nov) | Global skills by default for new repos (`~/.agents/skills`, symlinked to `~/.claude/skills`); 2.1.1 no longer needs Git/GitHub to install skills | verified |
| 2.0.0 (11 Nov) | Skills moved to `.agents/skills/`; **`/opsx:*` removed** (`/opsx:propose` → `/openspec-propose`, `$openspec-propose` in Codex) | verified |
| License | **MIT** | verified |
| Popularity | ~75.9k GitHub stars, ~5.2k forks | reported |
| Built-in dashboard | `openspec view`: a one-shot terminal summary that prints and exits. Shows task progress and artifact status per change | verified |
| Machine-readable state | `openspec status --change <id> --json` (artifact graph with `done / ready / blocked`, `requires`, `missingDeps`); `openspec status --all --json` (since 1.11.0); `openspec list --json` (`totalTasks`, `completedTasks`, `status`) | verified |
| Extension points | Custom schemas in `openspec/schemas/`, `openspec schema fork`, profiles, user skills in `.agents/skills/` | verified |
| Official UI roadmap | **None.** Issue #1525 (a local `openspec dashboard` server) is open without a maintainer reply | verified |

**Implications**

- OpenSpec's own skills call `openspec status --json` and `openspec list --json` at each step. Every stage transition is therefore already visible as a Bash tool event in a `PostToolUse` hook. This is a free and accurate stage signal. **[inference from verified behaviour]**
- Maintainers are pushing UI into the ecosystem rather than core. The risk of upstream absorbing an *agent orchestration layer* is low. The risk for a plain *artifact viewer* is high because that space is already crowded. **[inference]**

---

## 3. Evidence of demand

| Signal | Where | Tag |
|---|---|---|
| Request for a local dashboard because reviewing change documents is file-by-file | OpenSpec #1525 | verified |
| Users lost a human-readable progress view and asked for it back | OpenSpec #2030 (closed by PR #2031, v1.14.1) | verified |
| Request for `apply` to delegate tasks to sub-agents | OpenSpec #572 | verified |
| No way to measure per-sub-agent token consumption | Claude Code #22625 | verified |
| Hook-based tools cannot rebuild the sub-agent tree; request for `parent_agent_id` on `SubagentStart` | Claude Code #100198 | verified |
| At least eight third-party OpenSpec UIs (TUI, web, VS Code, Neovim, Emacs) | `awesome-openspec` list | verified |
| GitHub built an SDD canvas dashboard for the Copilot app | `github/spec-kit-copilot` | verified |

**Reading the signals.** Demand for "see SDD progress visually" is validated by the number of viewers that exist. Demand for "watch the sub-agent crew work, stage by stage" is unserved. The two Claude Code issues describe exactly the pain points the crew canvas addresses. **[inference]**

**Warning signal.** The oldest Claude Code observability repo (`disler/claude-code-hooks-multi-agent-observability`, ~1.6k stars) gained roughly 38 stars over 61 days in Sep–Nov 2026. **[reported]** Generic hook observability is now a commodity.

---

## 4. Competitive landscape

### 4.1 SDD and OpenSpec dashboards

| Tool | License | Real-time | Sub-agent tree | OpenSpec-aware | Install | Gap versus Specwave |
|---|---|---|---|---|---|---|
| **jixoai/openspecui** | MIT | Yes | No | Yes | `npx openspecui@latest` | Live dashboard, static export, PTY terminals. No agents, no approvals. See 4.4 for a version caveat |
| **ToruAI/openspec-ui** | MIT | Yes (kanban) | No | Yes (artifact chain) | `npx`, curl, Docker, Claude plugin | Read-only multi-repo kanban. Rust binary behind an npx launcher: a distribution pattern worth copying |
| **josephleee/spec-visualizer** | MIT | Yes (file watch) | No | Spec Kit, OpenSpec, Kiro | `npx`, Claude plugin | Read-only. Already uses the "slash command opens a dashboard" pattern |
| **OpenSpec Workbench** (`VeryComplexAndLongName/OpenSpec-UI`) | n/a | Yes | No (agent processes, not a tree) | Yes | VS Code extension + server | A launcher for agent CLIs, not a crew visual |
| **os890/openspec-workflow** | n/a | Yes | No | Yes | skill | Activity feed plus sending messages to a Claude session. A prototype in a similar direction |
| **Pimzino/spec-workflow-mcp** | **GPL-3.0** | Yes (WebSocket) | No | Own workflow (Requirements → Design → Tasks) | `npx … --dashboard` | **Has dashboard approvals.** Not OpenSpec; GPL prevents reusing its code under MIT |
| **Spec Kitty** | fork of Spec Kit | Yes (kanban lanes) | Partial (agent per lane) | Spec Kit | `pip install spec-kitty-cli` | Began as a fork to add a dashboard: evidence that forking for a UI is expensive |
| spectatui, SpecKit Companion, spec-kit-copilot canvas | MIT / GitHub | Yes | No | Spec Kit only | TUI, VS Code, Copilot app | Different ecosystem |

### 4.2 Claude Code observability and multi-agent orchestration

| Tool | License | Sub-agent tree | Approval from UI | SDD-aware | Install |
|---|---|---|---|---|---|
| disler/claude-code-hooks-multi-agent-observability | n/a | Event stream per agent, not a canvas | No | No | Clone + Bun + Python hooks (heavy) |
| **simple10/agents-observe** | MIT | Yes (derived from the event stream) | No | No | `claude plugin marketplace add simple10/agents-observe` |
| hoangsonww/Claude-Code-Agent-Monitor | n/a | Yes (agent hierarchies) | Launch/operate controls | No | npm, Node + SQLite + WebSocket |
| AOS Dashboard / Fenceline | n/a | Yes (project graph, tokens, replay) | "Needs you" guard | No | Plugin + TUI + MCP |
| **Claude Code Agent View** (native, May 2026) | Anthropic | **No**: lists background *sessions*, not sub-agents | Reply/attach to sessions needing input | No | Built in (`claude agents`) |
| Claude Squad, Conductor, Vibe Kanban, Nimbalyst | mixed | No (parallel sessions + worktrees) | No | No | tmux / Mac app / npx |

The "parallel session manager" category is consolidating: Vibe Kanban is sunsetting to community maintenance and the Conductor team was reported to have joined Meta in November 2026. **[reported]** Specwave should not compete there.

### 4.3 Is anything exactly like this?

**Not found.** The three nearest combinations:

| Nearest tool | Has | Lacks |
|---|---|---|
| agents-observe | sub-agent tree, one-line plugin install | stages, approvals |
| spec-workflow-mcp | SDD stages, approvals | OpenSpec, crew view, permissive license |
| openspecui | OpenSpec, live updates, static export | any agent awareness |

### 4.4 Verified locally: the closest competitor lags OpenSpec 2.x

Installed and inspected on 28 Nov 2026:

- `openspecui` on npm is **17.0.0**. Its README restricts support to OpenSpec CLI **`>=1.17.0 <1.18.0`** and blocks other versions by default (with a per-session skip option). **[verified]**
- `@fission-ai/openspec` on npm is **2.2.0**. **[verified]**
- `openspecui` depends on `better-sqlite3`, a native addon. On macOS arm64 with Node 20 no prebuilt binary was available and the source build failed until the toolchain was repaired. **[verified, single machine]**

Two lessons for Specwave: read state only through the public CLI JSON contract so that upstream releases do not lock users out, and ship **zero native dependencies** so that installation never invokes a compiler.

### 4.5 Feature review of OpenSpecUI: what to adopt

OpenSpecUI is the most complete OpenSpec frontend, so its feature list is the natural checklist. The rule applied here: adopt a feature only if it makes interaction with the crew clearer. **[inference throughout; feature list from openspecui.com, which still describes version 9]**

| OpenSpecUI feature | Decision | Reason |
|---|---|---|
| Change board with lanes by phase and CLI-reported progress | **Adopt** (v0.1) | The data already arrives through `openspec list --json` |
| Static export | **Already planned** | Specwave's export is also replayable |
| Git view with worktrees | **Adopt a slice** (v0.1) | Show worktree and branch on each agent card; that is what parallel apply needs |
| Artifact viewing | **Adopt read-only** (v0.2) | Only with the link that matters: click a task, see the agent working on it |
| Bearer-token protection | **Already planned** | TRD SEC-02 |
| Search | Defer (v0.3) | Useful, not a differentiator |
| Multi-tab PTY terminals; composing prompts and sending them to a live agent terminal | **Skip** | Requires owning the terminal and a native PTY dependency |
| Config workbench, agent delivery registry | **Skip** | OpenSpec setup, not orchestration |
| Native app, tray, user-level daemon | **Skip** | Conflicts with one static binary |
| Running Continue / Apply / Verify / Archive from the UI | **Skip** | Follows from not owning the terminal |

**The architectural fork.** OpenSpecUI can send text to an agent because the agent runs inside a terminal that OpenSpecUI created. Specwave attaches to a session the user started elsewhere. Matching those features would mean becoming a terminal host, competing on ground OpenSpecUI already holds, and inheriting the native-dependency install problem recorded in §4.4. Specwave instead gets its interaction from hook responses (§5.8), which no OpenSpec viewer currently uses.

---

## 5. Technical feasibility on Claude Code

All items below are from the official Claude Code documentation unless tagged otherwise.

### 5.1 Event source: hooks

- **Events available:** `SessionStart`, `UserPromptSubmit`, `UserPromptExpansion` (fires when a slash command or skill expands; matcher is the skill name), `PreToolUse`, `PermissionRequest`, `PostToolUse`, `PostToolUseFailure`, `PostToolBatch`, `SubagentStart`, `SubagentStop`, `TaskCreated`, `TaskCompleted`, `Stop`, `Notification`, `PreCompact`/`PostCompact`, `WorktreeCreate`/`WorktreeRemove`, `FileChanged`, `SessionEnd`, `Elicitation`. **[verified]**
- **Common input fields:** `session_id`, `transcript_path`, `cwd`, `permission_mode`, `agent_id`, `agent_type`. Tool events raised inside a sub-agent carry that sub-agent's `agent_id` and `agent_type`, so activity maps directly onto a crew card. **[verified]**
- **`type: "http"` hooks:** the JSON input is POSTed to a URL. Default timeout is 600 s (30 s for `UserPromptSubmit`). Failure defaults to `continue`, so a dead dashboard never breaks a session. Headers support environment interpolation via `allowedEnvVars`. Admins can restrict targets with `allowedHttpHookUrls`. **[verified]**

### 5.2 Parent/child relationships

Hooks carry **no parent field** (Claude Code #100198, checked against 2.1.292). **[verified]** Two workarounds:

1. Correlate a `PreToolUse` for the `Agent`/`Task` tool in agent X (its `tool_input` holds the brief and `subagent_type`) with the next `SubagentStart`. For parallel fan-out, match by `tool_use_id` and order. **[inference, must be tested]**
2. OpenTelemetry events carry `agent_id` and `parent_agent_id` from Claude Code 2.1.310. **[verified in docs]**

Use (1) for the MVP and (2) as optional enrichment.

### 5.3 Tokens and context per sub-agent

- Sub-agent transcripts live at `~/.claude/projects/<project>/<session>/subagents/agent-<id>.jsonl`. Sum `message.usage`, de-duplicated by `message.id`. `SubagentStop` provides `agent_transcript_path`. **[verified]**
- Claude Code 2.1.307 fixed placeholder token usage in sub-agent transcripts, so a minimum version is required. **[verified]**
- The meter should be labelled **peak context**, not spend. **[inference]**

### 5.4 Brief and report messages

- **Brief** = `tool_input.prompt` on `PreToolUse` for the Agent tool.
- **Report** = `tool_response` on `PostToolUse` for the Agent tool, or the last message in the sub-agent transcript.

The relay animation through the orchestrator can be derived from these two events alone. **[inference]**

### 5.5 Detecting OpenSpec stages (most to least reliable)

1. `UserPromptExpansion` or the `Skill` tool with an OpenSpec skill name (`openspec-explore`, `-propose`, `-apply-change`, `-verify-change`, `-archive-change`, …). Exact names must be read from `.agents/skills`. **[names unverified]**
2. `PostToolUse` Bash events running `openspec new change | status | instructions | validate | archive`.
3. Polling `openspec status --all --json` and `openspec list --json` for ground truth.
4. A change folder moving to `changes/archive/YYYY-MM-DD-<name>` marks Archive as done.

### 5.6 Two-way approvals

- **`PermissionRequest` + HTTP hook is the realistic path.** The server holds the request while a viewer is connected, then returns `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}` or `deny` with a message. With no viewer it returns an empty response and Claude falls back to the terminal prompt. Existing implementations of this pattern: cc-proxy PR #9, claude-remote-approver. **[verified pattern]**
- Pitfalls: `decision` must be an **object**, not a string; a `deny` rule in settings always beats a hook `allow`. **[verified]**
- For *semantic* approvals requested by an agent rather than a tool ("scratch DB", "production read-only"), expose an MCP tool `request_approval(scope, reason)` that blocks until the user decides. **[design inference]**

### 5.7 Packaging

- A plugin is `.claude-plugin/plugin.json` + `hooks/hooks.json` + `skills/` + `.mcp.json` + `bin/`. **[verified]**
- Install with `/plugin marketplace add owner/repo` then `/plugin install name@marketplace`; since 2.1.275 `claude plugin install <name> --marketplace owner/repo` does both. **[verified]**
- Pitfall: hooks declared on a `marketplace.json` entry do not run. They must live in the plugin's own `hooks/hooks.json`. **[verified]**

### 5.8 Talking back to agents through hook responses

Checked against the hooks reference on 28 Nov 2026 (first 100k characters of the page; the `Stop`, `SubagentStart`, and `PermissionRequest` detail sections were beyond that and were not read).

| Capability | Finding | Tag |
|---|---|---|
| Inject text into the conversation | `hookSpecificOutput.additionalContext` exists for `SessionStart`, `SubagentStart`, `UserPromptSubmit`, `UserPromptExpansion`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PostToolBatch`, `Stop`, `SubagentStop` | verified |
| Keep an agent working when it tries to stop | Top-level `decision: "block"` with `reason` on `Stop` and `SubagentStop` | verified |
| Refuse a tool call with a reason | `hookSpecificOutput.permissionDecision: "deny"` plus `permissionDecisionReason` on `PreToolUse` | verified |
| Stop processing | `continue: false` with `stopReason` | verified to exist |
| HTTP hooks can return all of the above | The response body uses the same JSON format as command hooks | verified |
| Hooks run inside sub-agents | Yes, and tool events carry the sub-agent's `agent_id` and `agent_type` | verified |
| Text returned to a **sub-agent's** hook lands in that sub-agent's conversation | Not stated | **unverified** |
| `continue: false` inside a sub-agent stops only that sub-agent | Not stated; the docs say processing stops "entirely" | **unverified** |
| `parent_agent_id` on `SubagentStart` | Not in the common input fields | unverified |
| Environment interpolation in an HTTP hook `url` | Documented for `headers` only | verified as not documented |

**What this enables.** A steer queue (a note delivered at an agent's next tool call), a "one more thing before you finish" note at `SubagentStop`, and a soft pause through `deny`. All three travel in responses to hooks Specwave already receives. The two unverified rows decide whether notes reach a sub-agent directly or must be relayed through the orchestrator, and whether a hard stop is safe to offer. Both need an experiment, not more reading.

---

## 6. Portability to other harnesses

| Harness | Hook mechanism | Effort | Tag |
|---|---|---|---|
| **Codex CLI** | `~/.codex/hooks.json` (SessionStart/End, PreToolUse, PermissionRequest, Stop); stdin JSON with `session_id`, `cwd`, `transcript_path` | Low: closest to Claude Code | verified |
| **OpenCode** | JS/TS plugins with `tool.execute.*`, `permission.asked/replied`, `session.idle`; `opencode serve` exposes SSE | Medium | verified |
| **Gemini CLI** | BeforeTool/AfterTool/BeforeAgent/AfterAgent/Notification/SessionStart/SessionEnd; product is transitioning to Antigravity | Low priority | reported |
| Copilot CLI, Cursor | Hooks exist | Later | reported |

**Shared standard.** The OpenTelemetry GenAI semantic conventions define nested `invoke_agent` spans and `gen_ai.agent.id/name`, but agent spans are still marked *Development*. **[verified]** Specwave should own its internal schema and keep the fields mappable to `gen_ai.*` rather than depend on an unstable standard.

---

## 7. Risks

| Risk | Likelihood | Mitigation |
|---|---|---|
| Anthropic adds a sub-agent tree to Agent View | Medium | Focus on the OpenSpec layer, semantic approvals, and demo replay, which Anthropic is unlikely to build |
| OpenSpec ships an official dashboard (#1525) | Low–medium | Consume the CLI JSON contract only; position as the agent layer above their viewer |
| Hook payloads change (for example `parent_agent_id` is added) | High, and beneficial | Versioned normalizer, contract tests, minimum-version check at `SessionStart` |
| Multi-harness maintenance cost | High | One `CrewEvent` schema, thin adapters; Codex first, the rest community-driven |
| Niche too narrow (OpenSpec users who also use sub-agents) | Medium | A generic mode that works on any Claude Code session; OpenSpec is a lens, not a requirement |
| Hook overhead slows sessions | Medium | Short timeouts to localhost for observational events; only `PermissionRequest` is held |
| Name confusion (see section 8) | Medium | Accepted with mitigations: scoped npm package, full name "Specwave for OpenSpec", README notice |

---

## 8. Naming check

Checked on 28 Nov 2026:

| Name | Finding | Tag |
|---|---|---|
| `specwave` on npm | Not registered | verified |
| `santekno/specwave` on GitHub | Not checked (no API access from the research environment) | — |
| **SpecWeave** (`specweave` on npm) | An MIT tool in the **same category**: spec-first planning, multi-agent teams, a local live work board. Roughly 12.9k weekly downloads | verified |
| `Cyning12/SpecWave` | A multi-host coding CLI published as `npx spec-wave` | verified |
| `codeHappyDananx/SpecWave` | Unrelated repo, ~31 stars | verified |

**Assessment.** "Specwave" is one letter from an active tool in the same space, and the exact spelling is already used by two small repos. It is usable as a working name, but it carries a real confusion and search-ranking cost. Settle the name before publishing to npm or announcing publicly. **[inference]**

**What SpecWeave is (checked 28 Nov 2026, spec-weave.com).** An MIT CLI (3.1.0) plus a free desktop app. It keeps a spec, a task ledger, and hand-off notes in git so that another agent can continue the work when one tool reaches its usage limit. It uses its own increment format, runs agents through its own coordinator, and lists ten supported tools. It is adjacent to Specwave, not the same product: it owns the workflow and the agents, where Specwave attaches to an OpenSpec session and adds live interaction. **[verified from the vendor's own page; adoption figures there are self-reported]**

**Decision (28 Nov 2026).** Keep the name, with three mitigations:

1. Publish on npm only as **`@santekno/specwave`**. The unscoped `specwave` is not used.
2. Write the full name **"Specwave for OpenSpec"** on first mention in the README, the site, and release notes.
3. Keep a visible **"Not SpecWeave"** notice in the README and the site footer.

Alternatives were surveyed (Crewwave, Stagemarshal, Stagecall, and about seventy others against npm and GitHub) and set aside. Trademark registers and domain availability were not checked. Revisit the decision if confusion appears in issues or the other project objects.

---

## 9. Not yet verified

- Whether `additionalContext` returned for a sub-agent's tool hook is inserted into that sub-agent's conversation (§5.8). This decides how steering notes are delivered.
- What `continue: false` stops when it is returned from inside a sub-agent.
- HTTP hook `url` interpolation is not documented (headers only), so the design assumes a fixed port.
- The exact OpenSpec 2.2 skill names to use as matchers.
- Accuracy of parent/child correlation under parallel fan-out.
- Star counts for several repos come from aggregators and may lag by weeks.
- "Nothing exactly like this exists" is a search result as of 27 Nov 2026, not a proof.

---

## 10. Sources

**OpenSpec**
- Changelog: https://openspec.dev/changelog/
- Releases: https://github.com/Fission-AI/OpenSpec/releases (2.0.0, 2.2.0, 1.0.0)
- CLI reference: https://openspec.dev/docs/cli · https://github.com/Fission-AI/OpenSpec/blob/main/docs/cli.md
- Issues and PRs: [#1525](https://github.com/Fission-AI/OpenSpec/issues/1525) · [#721](https://github.com/Fission-AI/OpenSpec/issues/721) · [#2030](https://github.com/Fission-AI/OpenSpec/issues/2030) · [#2031](https://github.com/Fission-AI/OpenSpec/pull/2031) · [#572](https://github.com/Fission-AI/OpenSpec/issues/572)
- Ecosystem list: https://github.com/speclib/awesome-openspec

**Claude Code**
- Hooks reference: https://code.claude.com/docs/en/hooks
- Monitoring and OpenTelemetry: https://code.claude.com/docs/en/monitoring-usage
- Plugins: https://code.claude.com/docs/en/plugins-reference · https://code.claude.com/docs/en/plugins/install · https://code.claude.com/docs/en/plugins/marketplace-reference
- Issues: [#100198](https://github.com/anthropics/claude-code/issues/100198) · [#22625](https://github.com/anthropics/claude-code/issues/22625)

**Competitors**
- https://www.openspecui.com/en/ (feature list used in §4.5)
- https://github.com/jixoai/openspecui · https://github.com/ToruAI/openspec-ui · https://github.com/josephleee/spec-visualizer · https://github.com/os890/openspec-workflow
- https://github.com/simple10/agents-observe · https://github.com/hoangsonww/Claude-Code-Agent-Monitor · https://github.com/SebTardif/agent-orchestration-standard
- https://github.com/tinesoft/spectatui · https://github.com/github/spec-kit-copilot
- Approval pattern: https://github.com/joncbenderkh/cc-proxy/pull/9
- Name check: https://www.npmjs.com/package/specweave
