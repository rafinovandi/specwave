# Proposal

## Why

On 2026-12-10 the maintainer compared the crew canvas with a hand-made orchestrator dashboard and found it static and thin. A running card looks the same as an idle one. Nothing says how many agents are working or held. A card does not show what the agent was asked to do, how much it has changed, or how far its change has got. Repeated runs of a role are folded into one card, so the work of each run cannot be seen. The user wants the canvas to show this at a glance, without opening the detail panel.

## What Changes

- **Running animation.** A card whose status is `running` animates three ways: its mark twinkles, its status badge gets a turning ring beside the unchanged running icon, and a light band sweeps behind its activity line. CSS animates only `opacity` and `transform`. All three stop under `prefers-reduced-motion: reduce`. Status is still shown as a word and an icon. A paused, blocked, queued, done, or failed card does not animate.
- **Crew counts.** The crew canvas heading shows "N running · N blocked · N agents" for the agents on the canvas. The counts use the existing status words, count agents rather than cards, and are plain text, not a live region.
- **Last message to the agent.** A card footer shows the newest message the projection holds whose receiver is the agent: "↳ Orchestrator: <text>". The text is a text node, cut to 140 code points on the card; the full text stays in the detail panel. With capture off there is no body, so the footer shows the sender and the kind word.
- **Files touched.** A card shows how many distinct files the agent has written ("3 files"). The count covers the agent's completed calls of file-writing tools. It needs a small backend slice:
  - The Claude Code adapter writes a neutral payload key `file` on the `tool.pre`, `tool.post`, and `tool.fail` events of `Edit`, `Write`, `MultiEdit`, and `NotebookEdit`. `file` is a content key: redaction masks it, capture off turns it into `file_hash`/`file_len`, and a redacted export drops it.
  - The projector and the TypeScript reducer keep each agent's distinct files in a new `Agent.files` list. A file enters the list from its `tool.post`. The list holds at most 64 entries of at most 256 code points each. From 64 the card shows "64+ files".
- **Change task progress.** A card whose agent has a `change_id` shows that change's task progress from the OpenSpec CLI (`change.sync`, `completed_tasks`/`total_tasks`), labelled as the change's tasks: "3/10 change tasks". It never claims a task for the agent, because hooks do not say which task an agent works on.
- **Sub-cards per run (modifies FR-32, ADR-077).**
  - A run group with two or more members keeps one head card. The head shows the role name with "· N runs", and the latest run's status and activity prefixed "Run i of n:". The member status-count badges are replaced.
  - Beneath the head, each run gets a compact sub-card (newest 6; older runs are summed up in one line and listed in the detail panel). Each sub-card shows "Run i · <type>", its own status badge, activity, files, and peak-context meter. A CSS elbow joins it to the head.
  - Sub-cards are `treeitem`s one level below the head. They come before the head's spawned children in keyboard order. Enter on a sub-card opens that run's detail panel.
  - Wires from the head to its children leave from below the sub-card stack.
- **Copy.** New English and Bahasa Indonesia strings for every word above.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `crew-canvas`:
  - MODIFIED "Grouped runs show a run count": FR-32 now shows a head card plus one sub-card per run (ADR-077).
  - ADDED "Running cards animate".
  - ADDED "Crew counts in the canvas heading".
  - ADDED "Last message to the agent on its card".
  - ADDED "Files touched on the card".
  - ADDED "Change task progress on the card".
- `state-projection`: ADDED "Files touched per agent". `Agent.files` is a bounded, distinct list folded from `tool.post` `file` (or `file_hash`), the same in Go and TypeScript.
- `claude-code-adapter`: ADDED "File target of file-writing tool calls". The neutral `file` payload key is a content key, and hook responses are unchanged.

## Impact

- **Roadmap.** New row 56, added by the orchestrator (this proposal does not edit `openspec/ROADMAP.md`).
- **Owner.** `specwave-frontend`. Helpers:
  - `specwave-harness-adapter`: adapter `file` key, hook fixtures and goldens.
  - `specwave-go-backend`: `event.ContentKeys`, projector `Agent.files`, export and demo tests.
  - `specwave-qa-engineer`: golden sessions, reducer parity, NFR-01 load test, Playwright and axe spec.
  - `specwave-docs-keeper`: documentation sweep.
- **Depends on.**
  - Archived: 16 `add-crew-canvas`, 17 `add-message-stream`, 40 `add-workflow-runs`, 09 `add-state-projector`, 07 `add-claude-code-adapter`, 19 `add-openspec-reconciler`, 28 `add-secret-redaction`, 29 `add-html-export`, 35 `add-ui-i18n`.
  - Merged (2026-12-10): 55 `show-agent-models` (#88, archived) and 57 `crew-canvas-zoom` (#89). This branch is rebased onto both. This change builds on the model label in `AgentCard.tsx` (`sw-agent__meta`, from `model-label.ts`), and on the zoom structure of `CrewCanvas.tsx`: the `sw-crew__scroll` viewport, the `sw-crew__sizer`, and the `sw-crew__stage` that carries the scale transform, with wires and sparks inside the stage. Goldens are regenerated on top of the merged `agent-models` session.
  - Sibling 58 `crew-command-wires` comes after this change and builds on its card and stack layout.
- **Covers.**
  - FR-30 (amended: card facts, running animation, crew counts) and FR-32 (amended: sub-cards per run).
  - FR-33, FR-34, FR-35, FR-36 (workflow cards keep their own members), FR-84, FR-85, FR-82, NFR-09.
  - SEC-06 (new content key masked), SEC-08 (no inline style attributes), SEC-09 (text nodes).
  - FR-71 (redacted export drops `file`), NFR-07 (older logs fold unchanged with an empty `files`), NFR-01 (adapter on the hook path).
  - The crew counts, last message, files, and change tasks are new behaviour. The TRD does not have them yet, so the TRD gets them through the FR-30 amendment below.
- **SEC.** The change adds a content key that redaction, capture-off hashing, and the redacted export must treat as content (SEC-06, FR-71). Hook responses do not change.
- **Affected paths** (ARCHITECTURE §4):
  - `web/src/components/{AgentCard.tsx, RunCard.tsx (new), CrewCanvas.tsx, crew-model.ts, crew.css, StatusBadge.tsx, Region.tsx, AgentDetail.tsx}` and their tests.
  - `web/src/state/{store.ts, types.ts}`, `web/src/i18n/{en,id}.json`.
  - `web/e2e/{playwright.crew-card-liveliness.config.ts, crew-card-liveliness.setup.ts, specs/crew-card-liveliness.spec.ts}`, `web/e2e/durations.json`.
  - `internal/adapter/claudecode/normalize.go` and its tests, and `testdata/hooks/claude-code/2.1.332/` goldens.
  - `internal/event/content.go`, `internal/project/{state.go, handlers.go}` and their tests, `internal/export` tests.
  - `testdata/sessions/*.state.json`, `demo.events.jsonl`, `demo.expected.json`, the new `files-touched.events.jsonl` and `.state.json`, and `testdata/sessions/README.md`.
  - `internal/demo` (it embeds the regenerated demo).
- **New dependency.** None. CSS keyframes and Preact only.
- **API, config, kinds, and CLI.** No new endpoint, config key, event kind, or CLI command. There is one new payload key (`file`) on existing tool kinds, which is additive (no `v` bump), and one new projected field (`Agent.files`).
- **ADR.** Plan ADR-077 in ARCHITECTURE §16, user decision 2026-12-10. It records two decisions:
  - FR-32 run groups are drawn as a head card with one sub-card per run.
  - Files touched come from a neutral adapter key `file` and a bounded `Agent.files` projection, not from Claude Code tool names in the projector.

  No accepted ADR is contradicted. ADR-043's "run groups are a projection step" stands, and only the drawing changes.
- **Docs.**
  - `docs/TRD.md`:
    - FR-30 amended (files touched, change task progress, last message to the agent, running animation, crew counts).
    - FR-32 amended (head card plus a sub-card per run, ADR-077).
    - §3.1 Crew row.
  - `docs/ARCHITECTURE.md`:
    - §5: the tool row gains `file`, and the Payload keys content-key list gains `file`.
    - §6: `Agent.files` in the State listing and a projection rule.
    - §12: the Layout bullet (sub-cards, stack box for wires, counts in the heading), the Motion bullet (running animations, reduced motion), and the component list (`RunCard.tsx`, `Region` meta slot).
    - §12 export bullet: a redacted export has no file counts.
    - §16 ADR-077.
  - `README.md`: the Crew feature line, mirroring TRD §3.1.
  - `CLAUDE.md`: the "What exists today" crew canvas line.
  - `.claude/skills/specwave-design-system/SKILL.md`: the crew canvas and motion paragraphs (running animations, counts, sub-cards).
  - `.claude/skills/specwave-event-model/SKILL.md`: the `Agent.files` projection rule and the parity rule for it.
  - `.claude/skills/specwave-hook-contract/SKILL.md`: the `file` payload key on tool events. Hook responses are unchanged.
  - `docs/RESEARCH.md`: none expected. `MultiEdit` and `NotebookEdit` field names are confirmed at stage 2. A name confirmed only against live docs gets a [verified] line.
  - `docs/LOGO.md`: none. The card mark is not the logo.
- **Out of scope.**
  - Model labels on cards and filling `agent.model` for sub-agents: 55 `show-agent-models` (merged).
  - Zoom, pan, and fit on the canvas: 57 `crew-canvas-zoom` (merged). This change adds nothing to the viewport; its stack and elbows live inside the scaled stage.
  - The brief and report hand-off light, the chain walk with the card floor glow, and the "agent team" prompt illustration: 58 `crew-command-wires`.
  - Per-change running counts in the change switcher.
  - A list of file paths in the detail panel.
  - Showing repeated runs in the bundled demo session.
  - Changes to the hand-off spark targeting. It still finds a group by its head card.
