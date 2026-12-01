# Design

## Context

ARCHITECTURE §7.1 orders signals: CLI reconciliation (1) > skill (2) > Bash (3) > filesystem (4). This change implements 2 and 3. OpenSpec 2.x skills live in `.agents/skills/` and `~/.agents/skills/`, symlinked into `~/.claude/skills/` (RESEARCH §2). Names were captured from the real CLI on 2026-11-30 (1.17.0: 12 skills plus 12 `/opsx:*` commands; 2.2.0: 12 skills plus the `openspec` router, no commands), but upstream renames them between majors (R3), so discovery stays required. Enrichers depend on `event` only; harness fields stay in the adapter (ARCHITECTURE §4).

## Goals / Non-Goals

**Goals:**
- Deterministic mapping from event sequence to stage events, testable with golden sessions.

**Non-Goals:**
- Running the CLI (`add-openspec-reconciler`).
- Folding stage events and `change.sync` in the projector and the TypeScript reducer, and their goldens (`add-openspec-reconciler`).
- Archive-folder filesystem signal (priority 4, in the reconciler).
- Reading or parsing any OpenSpec markdown.

## Decisions

- **Harness-neutral input** (corrected 2026-11-30 against the merged adapter): the detector reads `note` events with `payload.type: "skill"` (`skill`, `args`; from `UserPromptExpansion`), `tool.pre` with `tool: "Skill"` (`payload.input.skill`, `payload.input.args`), and `tool.pre`/`tool.post`/`tool.fail` with `tool: "Bash"`. The Bash command is `payload.input.command` (capture on), else a neutral `payload.command`, else `payload.summary` (the first line, when the input was too large to keep). No adapter change is needed. Reading raw harness payloads in the enricher was rejected (harness isolation); `internal/enrich` imports `internal/event` only.
- **API for the pipeline** (wired by this change into the `add-hook-ingest` pipeline: `api.IngestOptions.Stage`, first enricher of every session): `stage.New(stage.Options{NewID, ReadDir, Home, ProjectDirs}) *Detector`; `(*Detector).Observe(event.Event) []event.Event` is called in the session's pipeline goroutine for each event after it has its id, and the returned events are appended right after it (enrich step). `Observe` is CPU-only and non-blocking, recovers from panics, and drops any derived event that fails `Validate`. `NewID` must be the generator that ids ingested events (`event.NewID`, the default), so a derived id sorts after its trigger; the pipeline puts the trigger's id in log order before the enrichers run, so `trigger_id` names the id the trigger keeps in the log. `(*Detector).Requests()` is the reconcile-request channel (below). `(*Detector).Wait()` waits for discovery goroutines (tests, shutdown). One `Detector` serves all sessions (state keyed by session id, capped at 512, dropped on `session.end`).
- **Discovery by directory name**, from `<cwd>/.agents/skills`, `<cwd>/.claude/skills`, `~/.agents/skills`, `~/.claude/skills` (cwd from `session.start` `payload.cwd`, accepted only when absolute, clean, not a UNC or network path, and equal to or inside the server's project directory (`Options.ProjectDirs`: the directory as given and with symlinks resolved) or the home directory (a file system root as either base trusts nothing); any other cwd is ignored and only the home roots are listed, because the payload needs no token and must not choose which directories the server opens), via an injected `ReadDir`, so no file can be opened (a source-scan test enforces it). Entries that are directories or symlinks (`~/.claude/skills` links to `~/.agents/skills` in 2.x) named `openspec` or `openspec-*` count. The discovered names are mapped by suffix and overlaid on the built-in table. Reading SKILL.md bodies was rejected: no markdown parsing.
- **Suffix rules**: `-explore` explore; `-propose`, `-new-change`, `-ff-change` propose; `-apply-change` apply; `-verify-change` verify; `-archive-change`, `-bulk-archive-change` archive; `-continue-change`, `-sync-specs`, `-update-change`, `-onboard` and the `openspec` router start no stage but still request a reconciliation. The built-in table is exactly the 13 names captured from OpenSpec 1.17.0 and 2.2.0 plus the 1.x `opsx:<verb>` commands. Any other `openspec-*` name is unmapped: one `note` type `unmapped_skill` per session and name. The name is noted only when it passes `event.ValidIdent` (at most 128 bytes) and is stored as the model wrote it, not lower-cased, because the name comes from the model's Skill call and lower-casing defeats the redactor's upper-case-only AWS key rule (SEC-06).
- **Change attribution**: for a skill, the first argument counts when it is kebab-case and hyphenated, or already known (named by an earlier command or a `change.sync`), or the only argument of an apply, verify or archive skill; free text never attributes. For a command, the `--change` value or the first positional (`new change <name>`, `validate <name>`, `archive <name>`). An id must also pass an injected `Options.Secret` test (`internal/api` sets it to the redactor's rules): the envelope `change_id` is never masked, and kebab-case text can be a Slack, Databricks, GitLab or `sk-` secret, so a flagged id is treated as no change (not learned, entered, requested, or logged).
- **Command recognition by shell tokenising** each `&&`, `||`, `;`, `|`, `&`, newline, parenthesis and backtick segment (quotes honoured, comments skipped, `bash -c` read two levels deep), skipping env assignments and `env`/`command`/`exec`/`time`/`nohup`, and matching `openspec`, a path ending `openspec`, `npx`/`pnpx`/`bunx`, or `npm`/`pnpm`/`yarn`/`bun` followed by an optional `exec`/`dlx`/`run` and the package `openspec` or `@fission-ai/openspec[@version]`.
- **Command → stage table**: `new change` → `propose`; `instructions <artifact>` → `proposal`→`propose`, `specs`, `design`, `tasks`, `apply`, `archive`; `validate <name>` → `verify` (bulk forms `--all --changes --specs --archived` and `--type spec` give no stage); `archive` → `archive`; `status`, `list`, `show`, `view` give no stage, only a reconcile request. Enter is emitted on `tool.pre`; when the pre event was missed (no earlier pre with the same `call_id`) the post event emits it. `archive` additionally emits `stage.exit` (status `done`) on the `tool.post` only, and not when the post says `interrupted`; a `tool.fail` emits nothing.
- **One transition, one event**: a signal naming the same stage as the last signal for that change is not recorded again (a skill and the `openspec instructions apply` it runs are one transition). An archive exit clears the memory.
- **Reconcile request as an in-process signal**, not an event, so the log is not polluted: `Requests` coalesces by session and change; `Ready()` signals, `Take()` returns one `Request{SessionID, ChangeIDs}` per session and clears them. `ChangeIDs` empty means reconcile every change. It never blocks the pipeline.
- **Capture off degrades**: with `store.capture_content: false` the adapter writes no command (`input_hash`, `input_len`, `summary` = `Bash`), so Bash signals are not detected and no request is made (a request per Bash call would spawn the CLI for every tool call); the 5 s poll of `add-openspec-reconciler` covers them. Skill signals still work: the skill name is short metadata, kept; the change is lost when the arguments are only hashed.

## Cross-change contract with `add-openspec-reconciler` (row 19)

Agreed 2026-11-30 so the two parallel changes meet without editing each other's files.

- **Stage events I emit**: kind `stage.enter` (`stage.status` `running`) or `stage.exit` (`done`, archive only); `change_id` set when attributed, `""` otherwise; `agent` and `ts` of the triggering event; `payload` `{source: "skill" | "bash", signal, trigger_id}`. `source: "cli"` is reserved for the reconciler's output, which is `change.sync` (its own payload). The projector fold treats `stage.*` events with `source` `skill` or `bash` as inferred (priority 2 and 3) and `change.sync` as authoritative (priority 1): an inferred event never replaces a stage status a `change.sync` has set for the same change and stage, and is replaced by the next `change.sync` that covers it. This fold, the reducer mirror, and their goldens are in row 19, not here.
- **Reconcile request**: `stage.Request{SessionID string, ChangeIDs []string}` through `(*stage.Detector).Requests()`. The reconciler cannot import `internal/enrich/stage` without coupling the two enrichers, so `internal/api` (the wiring) adapts: read `Ready()`, call `Take()`, and pass each request to the poller's own trigger. The poller already skips a cycle while one runs and so coalesces further.
- **Known changes**: the detector learns change ids from `change.sync` events (`change_id`) passing through `Observe`, so the reconciler's output makes plain single-word names attributable. No extra API.
- **Not agreed here**: the poller's trigger signature; row 19 defines it, and the wiring in `internal/api` is written by whichever of rows 10, 18, 19 lands last.

## Flows

The full four-priority signal model is in ARCHITECTURE §7.1; these diagrams cover priorities 2 (skill) and 3 (Bash) and the reconcile request this change emits. Priority 1 and 4 belong to `add-openspec-reconciler`.

### HLD

Parts the change touches (marked new or altered), applying harness-neutral input and in-process reconcile signal decisions.

```mermaid
flowchart LR
  cc["Claude Code"] -->|"UserPromptExpansion, PreToolUse Skill, PostToolUse Bash"| api["POST /v1/hooks/claude-code"]
  api --> ad["claudecode adapter<br/>(unchanged: note skill, tool input)"]
  ad --> pipe["Pipeline goroutine"]
  pipe --> det["stage detector<br/>internal/enrich/stage (new)"]
  disc["Skill discovery at session.start<br/>(new, async)"] --> det
  fs[(".agents/skills, ~/.agents/skills, ~/.claude/skills")] --> disc
  det -->|"stage.enter / stage.exit, derived events"| pipe
  det -.->|reconcile request, coalesced| rec["OpenSpec reconciler<br/>(add-openspec-reconciler)"]
  pipe --> store["JSONL store"] --> proj["Projector<br/>(CLI wins: add-openspec-reconciler)"]
```

### LLD

Detector decision for one tool or skill event, applying the command → stage table and archive-exit-on-success rule.

```mermaid
flowchart TD
  e["event from pipeline"] --> k{"kind"}
  k -->|"note skill, or tool.pre Skill"| s{"skill in table?"}
  s -- yes --> se["stage.enter source skill"]
  s -- "openspec-* unmapped" --> n["note unmapped_skill, once"]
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
  h["PreToolUse Bash: openspec validate add-auth"] --> api["handler returns {} immediately"]
  api --> ch["ingest channel"]
  ch --> ad["adapter: tool.pre, payload.input.command"]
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
  log --> proj["Projection: stage status, CLI over inference (add-openspec-reconciler)"]
  fx[("testdata/openspec/&lt;version&gt;/skills/")] -.->|tests| table
  gold[("testdata/openspec/stage-detection/full-run.in.jsonl, .out.jsonl")] -.->|detector golden| det
```

## Risks / Trade-offs

- [Skill names change again upstream] → Suffix matching plus fallback table; unknown `openspec-*` skills produce a `note` event, not a wrong stage.
- [Command aliases or wrappers (`npx openspec`)] → Accept `npx openspec`, `pnpm openspec`, and an absolute path ending in `openspec`; an alias or shell function named otherwise is not seen, and the poll covers it.
- [The `Skill` tool input field names are unrecorded] → Read `payload.input.skill`/`args`, **[reported]**; if absent, the event is ignored and `UserPromptExpansion` still covers typed skills.
- [Archive exit assumes a Claude Code `tool.post` means success] → Claude Code sends a failing Bash call as `PostToolUseFailure` (`tool.fail`); an interrupted post is excluded; the reconciler corrects a wrong exit.
- [Wrong change attribution from free text] → Only accept ids that match kebab-case and are hyphenated, known from the CLI, or the sole argument of an apply, verify or archive skill; a wrong guess is corrected by the next `change.sync`.
