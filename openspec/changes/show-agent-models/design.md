# Design: show-agent-models

## Context

See proposal.md, Why. These are the facts the approach rests on, read from the code at 1152685:

- **Envelope.** `event.Agent.Model` is an optional envelope field (`internal/event/event.go`).
- **Adapter today.** The Claude Code adapter sets the model only in `sessionStart` (`internal/adapter/claudecode/normalize.go`), from `SessionStart.model`. Only an interactive `SessionStart` carries that field (RESEARCH.md, fixture `session-start-interactive.json`). The headless and worktree fixtures do not.
- **Transcripts.** Every assistant record has `message.model`. The 2.1.332 fixtures hold `claude-opus-4-5-20251101` and `claude-sonnet-4-5-20250929`, plus one `<synthetic>` record with zero usage. `claudecode.UsageFromLine` already returns it as `Usage.Model`. The tailer's `meter.add` keeps the latest non-empty model of a counted turn (context > 0), and it uses that model only for `Window`.
- **Emission today.** `usage.tokens` is queued with `event.Agent{ID: k.agent}` only, and only when the peak changes (`pending`), at most once per `MinInterval`.
- **Tail starts.** The tailer learns a path only from `session.start`, `agent.spawn`, and `agent.stop` (`Observe`). Any other event only `touch`es the agent. ARCHITECTURE §7.3 calls this "Server started mid-session (accepted limitation)".
- **Projection.** `applyCommon` runs `setIf(&ag.Model, e.Agent.Model)` for every known kind except `change.sync`, so the latest non-empty model already wins. The TypeScript reducer mirrors it (`web/src/state/store.ts`, `if (e.agent.model !== '') a.model = e.agent.model`). The brief said "first non-empty", but the code is latest-wins, and this design keeps it.
- **Export.** A redacted export keeps the whole envelope, `agent.model` included (`internal/export/sanitize.go`, FR-71). A `note` keeps only its `type`.
- **Redaction.** `transcript_path` is one of the three keys `internal/redact` never masks.
- **UI.** `AgentCard.tsx` prints `a.model` raw when it is non-empty, and `AgentDetail.tsx` has a Model row (`detail.model`, `detail.modelUnknown`).

## Goals / Non-Goals

**Goals:**

- Every agent with a readable transcript gets the model it actually runs, for sub-agents as well as `main`, and including after `/model`.
- The orchestrator's meter and model also work when `SessionStart` never reached the server.
- The log keeps the exact id. The family label is a view concern only.
- No projection rule, schema version, event kind, endpoint, or config key changes.

**Non-Goals:**

- No context windows for new model families (`models.go` is unchanged, FR-51).
- No adoption of a sub-agent's transcript before its `agent.stop` when its `agent.spawn` was missed (D3).
- No other card layout changes. Those belong to `crew-card-liveliness`.

## Decisions

### D1. The model rides on `usage.tokens` as the envelope `agent.model`

The tailer stamps `Agent.Model` on every `usage.tokens` that carries numbers. The value is the meter's latest model, cut to `event.MaxIdentLen`; the parser has already cleaned it. An unavailable reading carries no model.

- **Why:** the envelope field already means "this agent's model". The projector, reducer, export, and redaction all already treat it correctly. The change therefore needs no projector, reducer, schema, or export allowlist change, and old and new readers fold the same way.
- **Rejected: a payload key `model` on `usage.tokens`.** It would add a projector rule and a reducer rule, give one fact two homes, and need an allowlist entry.
- **Rejected: a new kind such as `agent.model`.** It breaks the closed v0 kind set that ADR-044 kept for the same kind of fact.
- **Rejected: the adapter setting `agent.model` on hook events.** Hook payloads other than an interactive `SessionStart` do not carry a model.

### D2. Latest wins, and a model change is a reading

The projection keeps the latest non-empty `agent.model` (today's rule). The tailer remembers the model it last sent (`sentModel`). `pending` becomes `peak > 0 && (peak != sentPeak || model != sentModel)`, under the same `MinInterval`.

- **Why:** a session can switch with `/model`. The transcript shows what really ran, so a later transcript reading correctly overrides an earlier `SessionStart.model`. A smaller model after a switch often never raises the peak, so without the model condition the switch would never be emitted.
- **Rejected: first non-empty wins.** It shows a stale model forever after `/model`, and it would change a projection rule (NFR-07 risk) for no gain.
- **Cost:** a model switch adds at most one event per agent per switch.

### D3. The orchestrator's transcript is adopted from its prompt and turn-end notes

The adapter puts the checked `transcript_path` on the `note`s it makes for `main` from `UserPromptSubmit` (`user_prompt`, `task_notification`) and `Stop` (`turn_end`). The check is the session shape: `transcriptOK`, clean, absolute, `.jsonl`. A path that fails is left out silently, with no `transcript_rejected`, because such a note is not a tail start.

`Tailer.Observe` gains an `opAdopt`. It applies to any event other than `session.start`, `agent.spawn`, `agent.stop`, `session.end`, and `usage.tokens` whose payload names `transcript_path`. The rule is harness-neutral: the adapter decides which events carry the key.

`opAdopt` starts a tail only when the agent has none, open or parked. It takes the same retry rule as `agent.stop`: never for an agent refused for `unsafe_path`, `missing`, `read_error`, or `version`, and allowed after `no_path` or `limit`. It never switches an open tail. It also counts as activity, like `touch`. A path that fails confinement reports `unavailable` once, like any start.

- **Why:** `UserPromptSubmit` starts every turn, so a server started mid-session meters `main` from the next prompt. The user's real session (plugin installed mid-session) is exactly this case. `Stop` covers a server started mid-turn. Both are main-only hooks, so this adds two small ops per turn.
- **Rejected: `transcript_path` on every event.** Each tool event would grow by about 150 bytes in `events.jsonl`, and the tailer's op queue would take two ops per tool call.
- **Rejected: deriving `main`'s path from `session_id` and `cwd`.** That would guess Claude Code's project-directory encoding outside the adapter.
- **Rejected: keeping the limitation.** The user's case would stay broken.
- **Sub-agents with a missed spawn stay as today:** metered and named from their `agent.stop`, which reads the transcript from its start. Covering them earlier would need the path on every sub-agent tool event, as in the first rejected option. That is recorded as a remaining limitation.

### D4. The family label is worked out in the UI only

A pure function `modelLabel(id)` lives in `web/src/components/model-label.ts`.

1. It lower-cases the id and splits it on every character that is not `a-z` or `0-9`.
2. The first token equal to `opus`, `sonnet`, `haiku`, or `fable` selects a catalog key (`card.modelFamily.opus` and so on).
3. Otherwise the function returns the id unchanged.

The card renders the result as a text node. `AgentDetail` keeps the exact id.

This handles current ids (`claude-opus-4-5-20251101`), older ids (`claude-3-5-haiku-20241022`), provider prefixes (`us.anthropic.claude-sonnet-4-5-…-v1:0`), and `[1m]` suffixes. An id like `claude-opusplan` or a non-Claude id stays as it is. The labels are product names, so EN and ID hold the same text. They live in the catalogs so the crew strings test (no literal JSX text, both catalogs agree) covers them.

- **Rejected: mapping in Go (adapter or projector).** The log, the export, and the detail panel would lose the exact id, and the projection would change in both languages.
- **Rejected: a hard-coded display table of full ids.** It goes stale with every release.

### D5. The demo shows three families

`demoSim.usage` gains a model argument:

- `main` uses `demoModel` (`claude-opus-5-5`, Opus family).
- The explorer, backend, frontend, and tester use `claude-sonnet-4-5-20250929`.
- `docs-writer` uses `claude-haiku-4-5-20251001`.

Each sub-agent's `SubagentStop` `resolvedModel` is set to that agent's model, so the recorded hook data agrees with the readings. `demo.events.jsonl`, `demo.expected.json`, and `raw/demo.hooks.jsonl` are regenerated with `-update-demo`. The `demo fold` CI job and `scripts/demo-check.sh` compare against the new files.

- **Rejected: leaving the demo without models.** The e2e spec and anyone trying `specwave demo` would see no change.

### D6. Compatibility (NFR-07)

- **Old logs:** their `usage.tokens` carry no `agent.model`, so `setIf` leaves the model alone and every existing golden folds byte-identically. The task checks this with `git diff --exit-code testdata/sessions/*.state.json` after regeneration, the new session excepted.
- **New logs read by a v0.1.0 binary:** `agent.model` on `usage.tokens` is a known envelope field. The old projector adopts it the same way, and the old UI shows the raw id.
- **New note key:** an older reader ignores it, since notes carry no projected state.
- **Schema:** no `v` bump.

### D7. Golden data

- **New hand-written session `agent-models`.** It covers:
  - `session.start` `main` with `claude-opus-4-5-20251101`;
  - `usage.tokens` `main` with the same id, then with `claude-sonnet-4-5-20250929` (a switch);
  - `a1` spawned with no model, then `usage.tokens` with Sonnet;
  - an unavailable `usage.tokens` for `a1` with no model (kept);
  - an old-shape `usage.tokens` for `a2` with no model (stays `""`);
  - a respawn of `a1` with no model (kept);
  - `a3` of the same type as `a1` with Haiku (its run group keeps its own model per member).
- **Regenerated, events only, states unchanged:**
  - the adapter goldens for `user-prompt-submit*`, `stop`, and `workflow-user-prompt-submit-*` under each version;
  - the correlation fan-out and `correlate-*` logs (`-update-correlation`);
  - the workflow run logs `workflow-*` (`-update-workflow`): they come from recorded payloads through the adapter too, so their `turn_end` and `task_notification` notes gain `transcript_path` (found at stage 3, tasks 4.2);
  - the demo.
- **README:** `testdata/sessions/README.md` gains the `agent-models` row.

### D8. Export and redaction stay as they are

The export needs no allowlist change. A test folds a log with a modelled `usage.tokens` and a `turn_end` note carrying `transcript_path` through `export.Event(e, false)`. It asserts that `agent.model` is kept, the note keeps only `type`, and no `transcript_path` appears anywhere in the redacted export. `transcript_path` stays unmasked in the log, as on `session.start`, because the tailer needs it verbatim.

### D9. ADR-076

One row in ARCHITECTURE §16 records D1 to D4: model on the `usage.tokens` envelope, latest wins, a model change is a reading, the orchestrator adopted from prompt and turn-end notes, the label in the UI only. The rejected options are recorded beside them.

## Flows

### HLD

The parts this change touches, marked NEW where behaviour changes. It applies D1, D3, and D4.

```mermaid
flowchart LR
  CC["Claude Code"] -->|"HTTP and command hooks"| ING["POST /v1/hooks/claude-code"]
  ING --> AD["claudecode adapter<br/>NEW: transcript_path on user_prompt,<br/>task_notification and turn_end notes for main"]
  AD --> PIPE["pipeline: stage, correlate, redact"]
  PIPE --> ST[("events.jsonl")]
  ST --> PR["projector<br/>unchanged: agent.model latest wins"]
  PR --> HUB["SSE hub"]
  HUB --> BR["browser store<br/>unchanged reducer"]
  BR --> UI["AgentCard and AgentDetail<br/>NEW: family label on card,<br/>exact id in detail"]
  PIPE -->|"Observe"| TL["transcript tailer<br/>NEW: adopt main tail from note,<br/>agent.model on usage.tokens,<br/>emit on model change"]
  TR[("Claude Code transcripts<br/>message.model per record")] -->|"read, confined"| TL
  TL -->|"usage.tokens via Submit"| PIPE
  ST --> EX["export: envelope kept,<br/>note transcript_path dropped"]
```

### LLD

A sub-agent's model reaches the projection through the context meter (D1). The spawn path is the one ARCHITECTURE §7.3 already draws. Only the `agent.model` on `usage.tokens` is new.

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant AD as adapter
  participant P as pipeline
  participant T as tailer
  participant F as sub-agent transcript
  participant S as projector and reducer
  CC->>AD: SubagentStart (agent_id a1, transcript_path hint)
  AD->>P: agent.spawn a1 (transcript_path .../subagents/agent-a1.jsonl)
  P->>S: apply agent.spawn (model empty)
  P->>T: Observe agent.spawn (start tail)
  loop every 250 ms
    T->>F: stat, read new bytes
    F-->>T: assistant record, model claude-sonnet-4-5-20250929, usage
  end
  T->>P: usage.tokens agent{id a1, model claude-sonnet-4-5-20250929}
  P->>S: apply usage.tokens (peak, window, model latest wins)
  Note over CC,S: no hook response changes, the tailer never answers a hook
```

The orchestrator's tail is adopted from a prompt note when `SessionStart` was missed (D3).

```mermaid
sequenceDiagram
  participant U as Engineer
  participant CC as Claude Code
  participant AD as adapter
  participant P as pipeline
  participant T as tailer
  participant F as main transcript
  Note over CC,P: plugin installed mid-session, SessionStart never reached the server
  U->>CC: types a prompt
  CC->>AD: UserPromptSubmit (transcript_path)
  AD->>P: note user_prompt for main (transcript_path when clean, absolute, .jsonl)
  AD-->>CC: 200 empty body, unchanged
  P->>T: Observe note (agent main names a path)
  alt main has no tail and was not refused for path or version
    T->>T: confine path below transcript root
    alt path passes confinement
      T->>F: open read-only, read from offset 0
      T->>P: usage.tokens main {peak, window, agent.model}
    else path refused
      T->>P: usage.tokens main {unavailable true, reason unsafe_path}
    end
  else main already tailed or refused
    T->>T: only mark main active, path ignored
  end
```

When the tailer emits a reading (D2):

```mermaid
flowchart TD
  A["record parsed from a transcript line"] --> B{"context &gt; 0?"}
  B -- "no: placeholder or synthetic" --> Z["ignored: peak and model unchanged"]
  B -- "yes" --> C["count turn, dedupe by message id,<br/>model = record model when non-empty"]
  C --> D{"peak != sent peak<br/>or model != sent model?"}
  D -- "no" --> N["nothing emitted"]
  D -- "yes" --> E{"1 s since last reading?"}
  E -- "no" --> W["wait for the next poll"]
  E -- "yes" --> F["emit usage.tokens: context, peak, window,<br/>agent.model; remember sent peak and model"]
```

How the card and the detail panel present the model (D4):

```mermaid
flowchart TD
  A["agent.model from the projection"] --> B{"empty?"}
  B -- "yes" --> X["card: no model line<br/>detail: Model row reads Unknown"]
  B -- "no" --> C["lower-case, split on every character<br/>that is not a letter or digit"]
  C --> D{"a token is opus, sonnet,<br/>haiku or fable?"}
  D -- "yes, first match" --> E["card: catalog label, e.g. Claude Sonnet"]
  D -- "no" --> F["card: the exact id as a text node"]
  E --> G["detail: exact id as a text node"]
  F --> G
```

### User flow

What an engineer or tech lead sees, including a `/model` switch (D2, D4).

```mermaid
flowchart LR
  A["Engineer or tech lead opens the dashboard"] --> B["Crew canvas shows cards"]
  B --> C{"agent has had a counted turn?"}
  C -- "no" --> D["card without a model line"]
  C -- "yes" --> E["card reads Claude Opus or Claude Sonnet"]
  E --> F["presses Enter on the card"]
  F --> G["detail panel shows the exact model id"]
  E --> H["user runs /model in Claude Code"]
  H --> I["within about 1 s of the next turn the card shows the new family"]
```

### System flow

The order from hook to card. The tailer's readings re-enter the same pipeline, and the hook response never waits on them (D1, D3).

```mermaid
flowchart TD
  H["hook POST /v1/hooks/claude-code<br/>UserPromptSubmit, Stop, SubagentStart, SubagentStop"] --> R["handler answers 200 at once, fail open"]
  H --> Q["ingest queue, dispatcher"]
  Q --> G["session goroutine: adapter events, stage, correlate, redact"]
  G --> A["append to events.jsonl"]
  A --> P["project.Apply"]
  P --> PUB["publish to hub, then tailer.Observe"]
  PUB --> SSE["GET /v1/stream SSE frame"]
  PUB --> TQ["tailer op queue: start, adopt, stop, end"]
  TQ --> TP["tailer goroutine poll 250 ms: read transcripts"]
  TP --> SUB["pipeline.Submit usage.tokens with agent.model"]
  SUB --> Q
  SSE --> BS["browser store reducer"]
  BS --> CARD["AgentCard family label"]
```

### Data stores

What is read and written, and where the exact id and the label live (D1, D4, D8). `meta.json`, `server.json`, and `config.yaml` are unchanged.

```mermaid
flowchart LR
  TR[("transcripts under the Claude projects directory<br/>read only")] -->|"message.model, usage"| MEM["tailer memory per agent:<br/>offset, peak, last 64 ids,<br/>latest model, sent peak and model"]
  MEM -->|"usage.tokens with agent.model"| LOG[("events.jsonl<br/>exact model id")]
  HK["hook payloads"] -->|"notes with transcript_path"| LOG
  LOG --> PROJ["in-memory projection<br/>agents[id].model"]
  PROJ -->|"GET /v1/state, SSE"| BST["browser store<br/>agents[id].model"]
  BST --> VIEW["card label, worked out on render, never stored"]
  LOG -->|"specwave export"| EXP[("export HTML and events.jsonl<br/>agent.model kept, note transcript_path dropped")]
  META[("meta.json")] -.->|"unchanged"| LOG
```

All eight diagrams rendered with `npx -y @mermaid-js/mermaid-cli` 11.17.1: exit 0 each, with no "Syntax error" in any SVG.

## Risks / Trade-offs

- **[Risk] An adopted path is a new trigger for a file read driven by a hook payload.**
  - Mitigation: the same confinement as every tail (§7.3): below the transcript root, no symlinks, owner checks, `O_NOFOLLOW`, regular file with one link. The adapter shape check runs first. No retry follows an `unsafe_path`. The security reviewer checks the adopt path at stage 5.
- **[Risk] A sub-agent whose spawn was missed shows no model until it stops.**
  - Mitigation: accepted and documented in §7.3 (D3).
- **[Risk] A custom `ANTHROPIC_MODEL` id (for example a Bedrock inference-profile ARN) can name a cloud account and ends up in exports.**
  - Mitigation: FR-71 already lets model ids into exports, and `session.start` already carried them. The redactor still masks secret patterns in the export pass. This is noted in TRD FR-71 by the docs-keeper.
- **[Risk] A transcript written by a mixed-model agent (for example an advisor or fallback model) makes the label flicker.**
  - Mitigation: the reading rate is at most one per second per agent, and the label follows the latest counted turn, which is what ran last.
- **[Trade-off] A family word inside an unrelated id (`my-sonnet-proxy`) gets the family label.**
  - Mitigation: the detail panel always shows the exact id.
- **[Risk] Regenerated goldens hide an unintended projection change.**
  - Mitigation: the existing `*.state.json` files must not change (`git diff --exit-code`), and only the events files and the new session differ.
- **[Risk] Sibling UI changes conflict in `AgentCard.tsx`.**
  - Mitigation: this change edits only the model line and lands first, per the order in the brief.

## Migration Plan

Nothing migrates. Logs written before the change fold as before, and logs written after it fold under v0.1.0 too (D6).

Rollback is a revert of the change. Logs written in the meantime keep `agent.model` on `usage.tokens` and `transcript_path` on notes, both of which an older binary reads correctly.

## Open Questions

None that change the specs or tasks. Whether `crew-card-liveliness` adds a "main session" suffix to the label is that change's decision.

## Accepted defaults (2026-12-10, user applied without override)

The user said "apply all" after seeing the open decisions of this proposal, so every default this design proposes is accepted as written: D1 (model on the `usage.tokens` envelope), D2 (latest wins, a model change is a reading), D3 (the orchestrator's tail adopted from `user_prompt`, `task_notification`, and `turn_end` notes; sub-agents with a missed spawn stay as today), D4 (family label in the UI only), D5 (demo models), D6 to D8 (no schema, projection, or export allowlist change), and D9 (ADR-076).
