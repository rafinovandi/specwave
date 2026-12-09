# Proposal

## Why

On 2026-12-10 the user asked for the crew canvas to show a command travelling "like a cable from card 1 to the other cards", as their reference artifact does. Today a hand-off plays only for a `msg.*` event, as a dot on a straight line between two card centres, and it never plays in a replay or the demo (the 15 s freshness check uses the wall clock). The canvas also never shows the prompt that started the work, so a viewer sees agents appear without seeing why.

## What Changes

- The hand-off light follows the drawn wires and walks the card chain: from the sender's card up to the nearest shared parent card and down to the receiver's card, hop by hop. Each card it reaches lights briefly with a floor glow in the hand-off's kind colour.
- Hand-offs also play for an agent's start (parent to agent) and finish, `done` or `failed` (agent to parent). The correlator pairs a brief or report only when it sees the spawn call, so the user's session of 2026-12-10 had agents with no brief. A start or finish and a message for the same two agents in the same direction within 5 s play once, under the message's kind while the start or finish still waits or is held; once it has played, the later message plays none.
- Hand-offs play during replay playback and stepping, judged by the recorded clock, and are shortened at 4× and 8×. A scrub, a seek, opening an export, and a snapshot's history play none.
- A command panel at the top of the crew canvas shows the latest user prompt the orchestrator received. The prompt appears as text in a prompt pill, followed by the agents and workflow runs the orchestrator started after it, each with its status as a word and an icon. When a new prompt arrives, the panel plays once: the prompt types into the pill, the send button presses, dashed wires reveal to each started agent, and the orchestrator card lights. With reduced motion, or for history, it shows the final frame.
- The panel reads `note` events of type `user_prompt` as they pass, as the lifted-pause notice reads `agent.resume`. The projection, the event schema, the API, and the export are unchanged.
- **Prompt text privacy default (accepted 2026-12-10, user applied without override):** the panel shows the first 120 code points of the prompt with whitespace collapsed. A leading slash command such as `/openspec-apply` is shown as its own token. The text is a text node (SEC-09) and has already been masked by `internal/redact`. With `store.capture_content: false` the panel shows only the prompt's length. A default (redacted) export carries no prompt text, so its panel says the text is not in the export. The alternatives offered are (b) the slash command or skill name only, or (c) no prompt text at all. The proposal adds no configuration key for this; one would need a TRD §7.3 entry and a user decision.
- Reduced motion: no travel, no glow, no typing. Each hand-off, including a start or finish, is announced in the polite live region, and the panel shows its final frame.

## Capabilities

### New Capabilities

- `command-panel`: the crew canvas's panel that shows the latest user prompt, as text and within the privacy rules above, and the agents and workflow runs the orchestrator started after it. It also covers the panel's one-time illustration, its empty state, and its accessibility.

### Modified Capabilities

- `message-stream`: MODIFIED "Hand-off animation" (the light walks the wire chain card by card, reached cards light, history never plays) and "Reduced motion" (no glow, start and finish announced). ADDED "Start and finish hand-offs" (an agent's start and finish play like a brief and a report, coalesced with the message) and "Hand-off backlog stays bounded".
- `session-replay`: ADDED "Hand-offs play during playback" (play and step animate by the recorded clock, shortened at 4× and 8×; scrub, seek, and export open do not).

## Impact

- **Roadmap:** row 58 (crew canvas upgrade, after rows 55 to 57), in `openspec/ROADMAP.md` after row 57.
- **Owner:** `specwave-frontend`. Helpers: `specwave-qa-engineer` for the stage 4 Playwright specs and the stage 5 gate, `specwave-docs-keeper` for the Documentation group, and `specwave-security-reviewer` for a read-only privacy check of the prompt display (SEC-09, FR-71), requested even though the change is not SEC-marked.
- **Depends on:**
  - `crew-card-liveliness`, row 56: in PR #96 (auto-merge pending, 2026-12-10); this change builds on its head card and run sub-card layout. It shares `CrewCanvas.tsx`, `crew.css`, and `AgentCard.tsx`, and adds run sub-cards that a walk may end on.
  - `crew-canvas-zoom`, row 57: merged and archived (#89). It shares `CrewCanvas.tsx` and `crew.css` and adds the stage transform that the light must follow.
  - `show-agent-models`, row 55: independent; no ordering needed.
  - Built on these archived changes: 16 `add-crew-canvas`, 17 `add-message-stream`, 13 `add-parent-correlation`, 30 `add-session-replay`, 29 `add-html-export`, 31 `add-demo-session`, 40 `add-workflow-runs`, 35 `add-ui-i18n`.
- **Covers:**
  - FR-43, amended: the chain walk, start and finish hand-offs, the card glow, and replay playback.
  - FR-45, **new, proposed**: the command panel. No TRD id covers it today, so it is flagged here. The id is picked to avoid FR-38, which a sibling crew change may take; the orchestrator checks for a collision.
  - FR-40, FR-41, FR-72, FR-71 (relied on, unchanged), FR-82, FR-84, FR-85, NFR-01, NFR-09, SEC-06, SEC-09, SEC-10.
- **SEC marking:** none. The change touches no hook endpoint, auth, approval, steering, pause, redaction, export, launcher, or signing code. It displays prompt text that is already stored and already sent to the dashboard, so a security read is requested as a helper check.
- **New endpoint, config key, event kind, or CLI command:** none. No new runtime dependency.
- **ADR:** ADR-079 is planned for ARCHITECTURE.md §16. It records three decisions: hand-offs come from observed `msg.*`, `agent.spawn`, and `agent.stop` events and walk the rendered wire chain; replay plays them by the recorded clock; and the command panel shows the latest user prompt as text, read from `note` `user_prompt` events as a notice and not projected, with the 120-code-point default. The user accepted the privacy default on 2026-12-10, so the ADR may be accepted.
- **Affected paths** (ARCHITECTURE.md §4 and §12):
  - `web/src/components/{HandoffSpark.tsx,CrewCanvas.tsx,MessageStream.tsx,crew.css,stream.css,messageText.ts}`
  - New: `web/src/components/CommandPanel.tsx`, `web/src/components/command.css`
  - `web/src/state/{handoffQueue.ts,wireGeometry.ts,replay.ts,live.ts,exported.ts}`
  - New: `web/src/state/command.ts`
  - `web/src/i18n/{en,id}.json`
  - Tests beside each file.
  - `web/e2e/specs/crew-command-wires.spec.ts`, `web/e2e/playwright.crew-command-wires.config.ts`, `web/e2e/crew-command-wires.setup.ts`, `web/e2e/durations.json`, and updates to `web/e2e/specs/add-message-stream.spec.ts`.
  - No Go code changes.
- **Docs:**
  - `docs/TRD.md`:
    - §3.1 Messages row: hand-offs animated along the wires, and the latest prompt with the agents it started.
    - §5.5: FR-43 text and acceptance amended; FR-45 added.
    - §10: no change. SEC-09 is already covered, and a sentence under FR-45 states that the panel shows prompt text only as stored and redacted.
  - `docs/ARCHITECTURE.md`:
    - §12: the frontend tree gains `CommandPanel.tsx` and `state/command.ts`; the `wireGeometry.ts` and `HandoffSpark.tsx` lines are updated.
    - §12 Motion bullet: the chain walk, the glow, start and finish hand-offs, the observed feed, replay by the recorded clock, and the pacing numbers.
    - §12 One reducer, three drivers: seeks are history.
    - §5: the `note` `user_prompt` row gains a pointer saying the dashboard reads it as a notice.
    - §11: a sentence that the dashboard shows the latest prompt as text.
    - §16: ADR-079.
  - `README.md` "What v0.1 will include", Messages bullet, mirroring TRD §3.1.
  - `CLAUDE.md` "Current state": the dashboard list gains the command panel, and the hand-off sparks become chain walks.
  - `.claude/skills/specwave-design-system/SKILL.md`: the component list (`CommandPanel`), the Accessibility motion line (glow and panel final frame under reduced motion), and the prompt shown as a text node.
  - `.claude/skills/specwave-event-model/SKILL.md`: the store `observe` notices also feed hand-offs and the command panel. The docs-keeper verifies whether this needs a change.
  - `docs/RESEARCH.md`, `docs/LOGO.md`, `site/index.html`: no change expected. The docs-keeper verifies this.
- **Out of scope:**
  - Running animations, header counts, card footers, files touched, task progress, and run sub-cards belong to `crew-card-liveliness` (row 56).
  - Zoom, pan, and fit belong to `crew-canvas-zoom` (row 57).
  - Model labels belong to `show-agent-models` (row 55).
  - A "replay last 30 messages" button, as in the reference, is not planned.
  - Showing the latest prompt after a page reload would need a projection change (Go, TypeScript, and goldens) and is not planned.
  - A configuration key to hide prompt text is not planned without a user decision.
  - Parsing a task id out of a brief is inference and stays out of scope.
