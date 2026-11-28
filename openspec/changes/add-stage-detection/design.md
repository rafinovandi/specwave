# Design

## Context

ARCHITECTURE §7.1 orders signals: CLI reconciliation (1) > skill (2) > Bash (3) > filesystem (4). This change implements 2 and 3. OpenSpec 2.x skills live in `.agents/skills/`, `~/.agents/skills/`, and are symlinked into `~/.claude/skills/` (RESEARCH §2). Exact names are unverified (R3), so discovery is required. Enrichers depend on `event` only; harness fields stay in the adapter (ARCHITECTURE §4).

## Goals / Non-Goals

**Goals:**
- Deterministic mapping from event sequence to stage events, testable with golden sessions.

**Non-Goals:**
- Running the CLI (`add-openspec-reconciler`).
- Archive-folder filesystem signal (priority 4, in the reconciler).
- Reading or parsing any OpenSpec markdown.

## Decisions

- **Harness-neutral input**: the detector reads `tool.pre`/`tool.post` events with `tool: "Bash"` and `payload.command`, and skill events carrying `payload.skill` and `payload.args`. The Claude Code adapter maps `UserPromptExpansion` and the `Skill` tool to that field (additive). Reading raw harness payloads in the enricher was rejected (harness isolation).
- **Discovery by directory name prefix `openspec-`** across project and user skill roots, deduplicated. Mapping uses the name suffix (`-explore`, `-propose`, `-apply-change`, `-verify-change`, `-archive-change`) with the built-in table as fallback. Reading SKILL.md bodies was rejected: no markdown parsing.
- **Command recognition by shell tokenising** each `&&`, `;`, `|` segment and matching `openspec <sub>`; the change id is the first positional after the sub-command or the `--change` value.
- **Command → stage table**: `new change` → `propose`; `instructions <artifact>` → that artifact's stage (`proposal`→`propose`, `specs`, `design`, `tasks`); `validate` → `verify`; `archive` → `archive` (exit on successful post). `status`/`list`/`show` produce no stage event, only a reconcile request.
- **Reconcile request as an in-process signal** to the reconciler (channel, coalesced), not an event, so the log is not polluted.

## Flows

The full four-priority signal model is in ARCHITECTURE §7.1; these diagrams cover priorities 2 (skill) and 3 (Bash) and the reconcile request this change emits. Priority 1 and 4 belong to `add-openspec-reconciler`.

### HLD

Parts the change touches (marked new or altered), applying harness-neutral input and in-process reconcile signal decisions.

```mermaid
flowchart LR
  cc["Claude Code"] -->|"UserPromptExpansion, PreToolUse Skill, PostToolUse Bash"| api["POST /v1/hooks/claude-code"]
  api --> ad["claudecode adapter<br/>(altered: payload.skill, payload.args)"]
  ad --> pipe["Pipeline goroutine"]
  pipe --> det["stage detector<br/>internal/enrich/stage (new)"]
  disc["Skill discovery at session.start<br/>(new, async)"] --> det
  fs[(".agents/skills, ~/.agents/skills, ~/.claude/skills")] --> disc
  det -->|"stage.enter / stage.exit"| pipe
  det -.->|reconcile request, coalesced| rec["OpenSpec reconciler<br/>(add-openspec-reconciler)"]
  pipe --> store["JSONL store"] --> proj["Projector<br/>(altered: CLI wins)"]
```

### LLD

Detector decision for one tool or skill event, applying the command → stage table and archive-exit-on-success rule.

```mermaid
flowchart TD
  e["event from pipeline"] --> k{"kind"}
  k -->|skill event| s{"payload.skill in table?"}
  s -- yes --> se["stage.enter source skill"]
  s -- "openspec-* unknown" --> n["note event"]
  s -- other skill --> x["ignore"]
  k -->|"tool.pre / tool.post, tool Bash"| t["tokenise on && ; |"]
  t --> m{"segment matches openspec / npx openspec / pnpm openspec / path ending openspec?"}
  m -- no --> x
  m -- yes --> sub{"sub-command"}
  sub -->|new change| p["stage.enter propose"]
  sub -->|instructions artifact| a["stage.enter for artifact stage"]
  sub -->|validate| v["stage.enter verify"]
  sub -->|archive on tool.pre| ar["stage.enter archive"]
  sub -->|archive on successful tool.post| ax["stage.exit archive"]
  sub -->|status / list / show| r["no stage event"]
  se --> rq["reconcile request"]
  p --> rq
  a --> rq
  v --> rq
  ar --> rq
  ax --> rq
  r --> rq
```

Discovery at session start, applying the async and fallback-table decisions.

```mermaid
sequenceDiagram
  participant P as Pipeline
  participant D as Discovery goroutine
  participant FS as Skill roots
  participant T as Skill table
  P->>D: session.start
  P->>T: use built-in fallback table now
  D->>FS: list directory names with prefix openspec-
  FS-->>D: openspec-explore, openspec-propose, openspec-apply-change
  D->>T: replace with discovered names mapped by suffix
  Note over P,T: hooks never wait for discovery
```

### User flow

What a solo developer sees when they run an OpenSpec skill, applying the "fast signal before CLI confirms" decision.

```mermaid
flowchart TD
  a["Developer types /openspec-apply-change add-auth"] --> b["Pipeline shows apply running within 1 s"]
  b --> c["Reconciler confirms from CLI"]
  c --> d{"CLI agrees?"}
  d -- yes --> e["Stage stays running"]
  d -- no --> f["Stage corrected to CLI status"]
```

### System flow

Order from a hook to a stage event and reconcile request, applying off-hook-path detection.

```mermaid
flowchart LR
  h["PostToolUse Bash: openspec validate add-auth"] --> api["handler returns {} immediately"]
  api --> ch["ingest channel"]
  ch --> ad["adapter: tool.post, payload.command"]
  ad --> det["detector"]
  det --> ev["stage.enter verify, change add-auth, source bash"]
  ev --> app["store append"] --> proj["project.Apply"] --> hub["SSE hub"]
  det --> sig["reconcile request channel"]
```

### Data stores

What the detector reads and writes, applying directory-names-only discovery (no markdown read).

```mermaid
flowchart LR
  skills[("Skill roots: directory names only")] --> table["Skill table (memory)"]
  fallback["Built-in fallback table (binary)"] --> table
  table --> det["Detector"]
  det --> log[(".specwave/sessions/&lt;id&gt;/events.jsonl")]
  log --> proj["Projection: stage status, CLI over inference"]
  fx[("testdata/openspec/&lt;version&gt;/skills/")] -.->|tests| table
  gold[("testdata/sessions/stage-*.events.jsonl")] -.->|Go + TS parity| proj
```

## Risks / Trade-offs

- [Skill names change again upstream] → Suffix matching plus fallback table; unknown `openspec-*` skills produce a `note` event, not a wrong stage.
- [Command aliases or wrappers (`npx openspec`)] → Accept `npx openspec`, `pnpm openspec`, and an absolute path ending in `openspec`.
- [Wrong change attribution from free text] → Only accept ids that match kebab-case and, once known, the reconciler's change list.
