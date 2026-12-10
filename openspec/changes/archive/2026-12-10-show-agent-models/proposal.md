# Proposal: show-agent-models

## Why

The crew canvas is meant to show each agent's model (FR-30, "model when known"), but in practice it never does. The adapter sets `agent.model` only from `SessionStart`, which carries `model` only in interactive sessions, so sub-agents never get one. In the user's real session of 2026-12-10 (237 events), the orchestrator, `integration-engineer`, and `backend-engineer` all had an empty model: `main`'s `SessionStart` was missed because the plugin was installed mid-session.

The data is already on disk. Every assistant record in a Claude Code transcript carries `message.model`, and the context meter (FR-50) already reads each agent's transcript and keeps the latest model id. It uses that id for the window and nothing else. The user asked on 2026-12-10 for cards that show the model ("Claude Opus", "Claude Sonnet") like their reference artifact. This change is the backend half of that request, and it can be built on its own.

## What Changes

- **The context meter reports the model.** Each `usage.tokens` reading carries the agent's latest model id in the envelope field `agent.model`. That id comes from the agent's own transcript and only from a counted turn, so `<synthetic>` zero-usage records never set it. An unavailable reading carries no model. No new event kind, payload key, or schema version is needed.
- **A model switch is reported.** The meter also emits a reading when the model changes and the peak does not, for example after `/model`. The same once-per-second limit applies.
- **The orchestrator's meter starts without `SessionStart`.** The Claude Code adapter adds the orchestrator's `transcript_path` to the notes it makes from `UserPromptSubmit` and `Stop`. The tailer starts a tail for an agent that has none when such a note names a path. That tail goes through the same confinement as any other path. It never replaces an open tail, and it never retries an agent that was refused for its path or version. This also narrows the accepted limitation in ARCHITECTURE §7.3: a server started mid-session now meters the orchestrator from its next prompt, where before it had to wait for the next `SessionStart`.
- **The projection does not change.** `agent.model` already follows the latest event that sets it, in both the Go projector and the TypeScript reducer. A new golden session pins that rule for `usage.tokens`: a model switch, a reading without a model, and an old-shape reading. Old logs fold to the same state (NFR-07).
- **The card shows a family label.** The card shows "Claude Opus", "Claude Sonnet", "Claude Haiku", or "Claude Fable", worked out from the exact id in the UI only. An id with no family word is shown as it is, as a text node. The detail panel keeps the exact id. Each label has an EN and an ID catalog entry, with the same text in both.
- **The demo shows models.** The bundled demo's context readings carry model ids: Opus for `main` and Sonnet for the sub-agents. The demo log and its byte-exact expected state are regenerated.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `context-metering`:
  - MODIFIED "Rate-limited updates": a model change also triggers a reading.
  - MODIFIED "Tailing lifecycle": a tail can be adopted from a note that names the orchestrator's transcript.
  - ADDED "Agent model reported with each reading".
- `claude-code-adapter`: ADDED "Orchestrator transcript named on each turn". The notes made from `UserPromptSubmit` and `Stop` carry the orchestrator's checked `transcript_path`.
- `state-projection`: ADDED "Agent model follows the latest event that names one". This is today's rule, now pinned in the spec and in a golden session.
- `crew-canvas`:
  - MODIFIED "One card per agent": the model is shown as a family label.
  - MODIFIED "Agent detail panel": the panel shows the exact model id.
- `demo-session`: MODIFIED "Bundled demo session": the demo includes a model for each agent.

`session-export` does not change. FR-71 already lets agent model ids into a redacted export, and the export keeps the event envelope. The new note `transcript_path` is not on the note allowlist, so a redacted export drops it. Tasks verify both.

## Impact

- **Roadmap:** row 55 `show-agent-models`. The orchestrator adds the row to `openspec/ROADMAP.md`, and this change does not edit that file.
- **Owner:** `specwave-go-backend`, for `internal/enrich/transcript`, the `internal/api` demo generator, and the golden session. Helpers:
  - `specwave-harness-adapter` for `internal/adapter/claudecode` and `testdata/hooks/claude-code/*/golden`.
  - `specwave-frontend` for `web/src/components`, `web/src/i18n`, and the e2e config.
  - `specwave-qa-engineer` for the golden session, reducer parity, and the Playwright spec.
- **Depends on:** all archived. 07 `add-claude-code-adapter`, 09 `add-state-projector`, 14 `add-context-meter`, 15 `add-ui-live-state`, 16 `add-crew-canvas`, 29 `add-html-export`, 31 `add-demo-session`, 35 `add-ui-i18n`.
- **Sibling changes:** this change is first in the order show-agent-models → `crew-card-liveliness` (56) → `crew-canvas-zoom` (57) → `crew-command-wires` (58). It touches only the model line of `AgentCard.tsx`. `crew-card-liveliness` later MODIFIES "One card per agent" again and must copy the block as this change archives it.
- **Covers:** FR-30, FR-35, FR-50, FR-51, FR-71, FR-72, FR-73, FR-82, NFR-07, SEC-09, FR-84. The behaviour is traceable to FR-30 ("model when known") and FR-50 (transcripts read per agent). No requirement outside the TRD is introduced.
- **Affected paths (ARCHITECTURE §4):**
  - `internal/adapter/claudecode/normalize.go` and the adapter goldens in `testdata/hooks/claude-code/{2.1.332,2.1.333,2.1.334}/golden/`.
  - `internal/enrich/transcript/{tailer.go,meter.go,doc.go}` and their tests.
  - `internal/api/demo_session_test.go`.
  - `testdata/sessions/{demo.events.jsonl,demo.expected.json,agent-models.*,README.md}`.
  - The correlation fan-out logs in `testdata/sessions/fanout-*` and `correlate-*`, and the workflow run logs `workflow-*`, which are regenerated. Their notes gain `transcript_path`, and their states do not change.
  - `web/src/components/{AgentCard.tsx,crew-model.ts}` and a new `model-label.ts` with its tests, plus `web/src/i18n/{en,id}.json`.
  - `web/e2e/{playwright.show-agent-models.config.ts,show-agent-models.setup.ts,specs/show-agent-models.spec.ts}` and `web/e2e/durations.json`.
- **SEC:** yes. The change touches the hook ingest path: the adapter writes a new payload key that triggers a file read. It also changes what a redacted export carries, since model ids now appear on more events. The security reviewer checks that the adopted path goes through the same confinement (§7.3), that it is never masked and never exported, and that the redacted export is unchanged apart from `agent.model`.
- **Risk:** high, under the RISK LEVEL rule: hook ingest path, export content, and event-log compatibility (NFR-07).
- **New endpoint, config key, event kind, CLI command:** none. There is one new payload key on two existing note types: `transcript_path` on `user_prompt`/`task_notification` notes and on `turn_end` notes. `agent.model` on `usage.tokens` was already allowed by the schema. No accepted ADR is contradicted.
- **ADR planned:** ADR-076 in ARCHITECTURE §16, "Agent model from the transcript, carried on `usage.tokens`".
  - The model rides on the `usage.tokens` envelope `agent.model` with latest-wins, instead of a new kind or a payload key.
  - A model change triggers a reading.
  - The orchestrator's transcript is adopted from prompt and turn-end notes.
  - The family label is worked out in the UI only, so the log keeps the exact id.
- **Docs:**
  - `docs/TRD.md`: FR-30, adding the model source, transcript or `SessionStart`. FR-50, adding "and the agent's latest model". FR-71, a note that a custom model id can name a cloud deployment. §3.1, the "Metering" row.
  - `docs/ARCHITECTURE.md`:
    - §5 "Event kinds", the `usage.tokens` row with `agent.model`.
    - §5 "Payload keys", the `agent.model` bullet and the note types table with `transcript_path` on `user_prompt`, `task_notification`, and `turn_end`.
    - §6, the common-step sentence about model sources.
    - §7.3 Polling, Emission, and "Server started mid-session".
    - §12, the `AgentCard.tsx` line about the family label.
    - §13, the `UserPromptSubmit` and `Stop` rows of the mapping table.
    - §16, the ADR-076 row.
  - `docs/RESEARCH.md` §5.3 or the hook fields section, each with a **[verified]** tag and the fixture date: transcript assistant records carry `message.model` and a zero-usage `<synthetic>` placeholder (2.1.332 fixtures), and `UserPromptSubmit`/`Stop` carry `transcript_path` (2.1.332 fixtures).
  - `README.md`: the "Metering" feature bullet, mirroring TRD §3.1.
  - `.claude/skills/specwave-hook-contract/SKILL.md`: the event table rows for `UserPromptSubmit` and `Stop`.
  - `.claude/skills/specwave-event-model/SKILL.md`: `usage.tokens` with `agent.model`, and the model latest-wins rule.
  - `CLAUDE.md`: none expected. The docs-keeper verifies this.
  - `docs/LOGO.md`: none.
- **Out of scope:**
  - Running animations, header counts, the last-message footer, files touched, task progress, and sub-cards per run belong to `crew-card-liveliness` (56).
  - Zoom and pan belong to `crew-canvas-zoom` (57).
  - Brief and report wires, the chain spark, and the prompt illustration belong to `crew-command-wires` (58).
  - A "main session" or "background" tag on the model line is left to `crew-card-liveliness`.
  - Adopting a sub-agent's transcript before its `agent.stop`, when its `agent.spawn` was missed, is not done here (design D3).
  - Context windows for new model families are not added (`models.go` is unchanged; FR-51 never guesses a window).
