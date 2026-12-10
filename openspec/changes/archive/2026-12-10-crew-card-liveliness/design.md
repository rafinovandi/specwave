# Design

## Context

See proposal.md (Why) for the motivation. The specs are `specs/crew-canvas`, `specs/state-projection`, and `specs/claude-code-adapter`.

What the code holds today (main at `1152685`):

- **Cards.** `AgentCard.tsx` draws the following, all from `buildCrew` in `crew-model.ts`, which is a pure function of the scoped `State`:
  - type, and model when non-empty;
  - `StatusBadge`, steer badges, and the member status counts of a run group;
  - activity, worktree, and the peak-context meter;
  - a "N runs" footer.

  A card is a `treeitem` with explicit `aria-level`, `aria-posinset`, and `aria-setsize`, and a roving tab stop. `data-status` already holds the shown status (`displayStatus`: a paused queued or running agent reads `paused`).
- **Motion.** The only motion is `sw-agent-in` and `sw-fade-in` (180 ms) in `crew.css`, plus the hand-off spark (`HandoffSpark.tsx`, Web Animations API). A global `prefers-reduced-motion: reduce` rule in `styles/global.css` sets every animation and transition to `0s` with one iteration. `motion.test.tsx` checks computed durations.
- **CSP.** `default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'` (`internal/web/web.go`). It has no `style-src`, so `default-src 'self'` applies. A `style="…"` attribute in served markup would be refused. Preact's `style={{…}}` writes through the CSSOM, which the CSP allows. `ContextMeter` and `ChangeCard` use this for a bar width, and nothing else does. This change needs no inline style at all.
- **State.** The TypeScript `State` mirrors `internal/project.State`:
  - `messages` is a ring of 1,000, oldest first, with `from`, `to`, `kind`, `text`, and `ts`.
  - `changes[id]` holds `completed_tasks` and `total_tasks`, from `change.sync`, which comes from `openspec list --json` `completedTasks`/`totalTasks` (`internal/enrich/openspec/decode.go`; fixtures `testdata/openspec/1.17.0`, `2.2.0`).
  - `groups[id].agents` lists a run group's members in join order, with `latest`.
  - State keeps no tool history. `activity` is only the call in flight, so a files-touched count cannot be derived in the browser.
- **Tool events.** `tool.pre`, `tool.post`, and `tool.fail` carry `tool`, `call_id`, `summary`, and `input` (a content key). `file_path` and `notebook_path` exist only inside `input`. The projector reads `summary`, `tool`, and `call_id` only (ARCHITECTURE §5, §6).
- **Hand-off spark.** `wireGeometry.ts` finds cards by `data-agent-id` (or `data-agent-members`).

## Goals / Non-Goals

**Goals:**

- Every new card fact is a pure function of the projection, so live, replay, and export show the same thing.
- No inline style attributes, no colour literals, and no new dependency.
- The running animations cost no JavaScript per frame and stop entirely under reduced motion.
- Keyboard tree navigation reaches every run.
- The backend slice is the smallest that keeps harness names out of the projector.

**Non-Goals:**

- Counting edits per file.
- Showing file paths.
- Inferring an agent's current task from brief text.
- Changing the hand-off spark's targets.
- Per-change running counts in the change switcher.
- Zoom (`crew-canvas-zoom`, merged), wire light and illustration (`crew-command-wires`), and models (`show-agent-models`, merged).

## Decisions

### 1. Run groups become a head card and run sub-cards (ADR-077)

`buildCrew` gains run cards. For an agent card whose group has two or more `members` (workflow run members are already excluded, FR-37), it creates one `Card` per member:

- key `run:<agent id>` (agent ids never hold a colon, `event.ValidIdent`, like the `wf:` prefix);
- `runOf` set to the head key, and `runIndex` 1-based in group join order;
- `agent` set to the member, and `members` set to `[member]`.

Run cards are created after the workflow-collapse step, so a hidden head has no runs.

**Cap.** Only the newest `MAX_RUN_CARDS = 6` members get run cards. The head gets `earlierRuns = members.length - 6`, drawn as one text line ("2 earlier runs"). The head's detail panel already lists every member (`sw-detail__members`).

**Tree order.**

- In `order`, a head's run cards come right after the head.
- `head.children` is `[runs…, spawned children…]`.
- `posinset` and `setsize` count over that list.
- A run card's `depth` is `head.depth + 1`, so `aria-level` is one below the head.
- The existing key handler needs no new branch: ArrowRight goes to the first child (Run 1), ArrowLeft to the parent (the head), and ArrowDown and ArrowUp follow `order`.
- Enter or Space on a run card opens `AgentDetail` for that card. The panel's parent is the head's parent card (the agent that spawned the run), not the head.

**Rendering.**

- `CrewCanvas` renders a head with runs as a column wrapper `.sw-agent-stack`: the `AgentCard`, then the new `RunCard.tsx` children, then the earlier-runs line.
- A run card shows:
  - "Run i · <type>";
  - `StatusBadge` (with the running ring);
  - activity (with the band);
  - the files count and `ContextMeter`.

  It has no footer and no change tasks.
- The head:
  - replaces the member status-count badges with the runs;
  - shows "<type> · N runs" in its name line (the `agent-runs` test id moves there);
  - prefixes its activity with "Run i of n:" (`card.runOf`).
- The elbow from the head to each run is CSS: a `::before` with `border-left` and `border-bottom` in `var(--wire)` in the stack's left gutter. It is not an SVG edge, so it scales with the zoom transform of the merged `crew-canvas-zoom` (it sits inside `sw-crew__stage`) and costs the router nothing.

**Wires.**

- `useWires` measures the `.sw-agent-stack` element as the head's box, through a second ref map `boxEls`. Focus keeps using `cardEls`.
- So the router treats head and runs as one obstacle, and a wire from the head to a spawned child leaves below the last run.
- The `signature` adds `#runs` per head, so a new run re-measures. The `ResizeObserver` on the stack also catches it.

**Spark and announcements.**

- Run cards carry `data-run-agent` instead of `data-agent-id`, so `wireGeometry` still resolves a member to its head card, as today (crew-command-wires may refine this).
- The `role="status"` announcement (`useAnnouncement`) keys by agent id rather than card key, so one agent's change is announced once. It uses the run label when the agent has a run card ("backend-engineer, run 2: Done").

**Rejected:**

- (a) Keeping only the member status counts. The user wants each run's work and status visible, which counts cannot give.
- (b) One top-level card per run. This undoes FR-32 grouping, multiplies wires and rows, and repeats the role name.
- (c) Runs as non-focusable content inside the head treeitem. A run could not be reached or opened by keyboard (FR-84), and the head's accessible name would read every run.
- (d) SVG wires to run cards. They add edges to the router for a fixed, local shape that CSS draws exactly.

The projection does not change. Groups already hold members. ADR-043 ("run groups are a projection step") stands.

### 2. Running animations in CSS keyed on `data-status="running"`

All three animations are plain CSS keyframes, selected by the existing `data-status="running"` on `.sw-agent` and on the new `.sw-run`. A paused, blocked, queued, done, or failed card matches nothing.

- **Twinkle.** `.sw-agent[data-status="running"] .sw-agent__mark i` runs `sw-twinkle`: opacity 0.25 → 1 → 0.25 over 1.6 s, ease-in-out, infinite. Six `:nth-child()` rules set `animation-delay` from 0 to 600 ms in 120 ms steps. The mark has six squares. The workflow card's three-bar mark (`.sw-wfrun__mark i`) uses the same keyframes when its run is running.
- **Ring.**
  - `StatusBadge` gains an optional `spin` prop. With `spin` and `status === 'running'`, it renders one extra `<span class="sw-status__ring" aria-hidden="true">` after the unchanged running icon: a 10 px circle with a transparent border segment in `currentColor`.
  - The ring rotates 360° in 1 s, linear, infinite (`transform`).
  - Only crew cards pass `spin`. The switcher, pipeline, and board badges are untouched.
  - The play icon itself never rotates, so its shape (FR-85) stays readable.
- **Band.**
  - `.sw-agent__act` and `.sw-run__act` get `position: relative; isolation: isolate; overflow: hidden`.
  - On a running card, the `::after` pseudo-element draws a band behind the text (`z-index: -1`). It is `linear-gradient(90deg, transparent, color-mix(in srgb, var(--ac) 14%, transparent), transparent)`, 40% wide, and is moved with `transform: translateX(-100% → 250%)` over 2.4 s, linear, infinite.
  - The band sits behind the text, so text colour and contrast never change. The token contrast test gets the pair `--text-strong` on `--surface` mixed with 14% of the darkest accent in both themes.
- **Reduced motion.**
  - Besides the global rule, `crew.css` adds `@media (prefers-reduced-motion: reduce) { … animation-name: none }` for the three selectors, and `display: none` for `.sw-status__ring` and the band.
  - Without this block, the global rule's single `0s` iteration would leave the squares at their resting opacity, and the ring at rest would still look like a spinner.
  - `motion.test.tsx` extends to a running card: computed `animation-name` is `none` for the mark squares, and ring and band are not displayed.
- **CSP and tokens.** No `style` attribute or CSSOM write is needed. The delays are static `:nth-child` rules. Colours are `var(--ac)`, `currentColor`, `color-mix` with `transparent`, and the `--wire` token. `pnpm --dir web lint` (colour literals) and `check-dist.mjs` stay green.
- **Performance.**
  - Only `opacity` and `transform` animate, so the compositor runs them without layout or paint per frame, and no JavaScript, timer, or `requestAnimationFrame` is added.
  - Browsers do not render frames for a hidden tab, so nothing needs pausing by hand.
  - The worst common case is the 20-agent fan-out, all running: 20 × (6 squares + 1 ring + 1 band) = 160 small animated elements.
  - `crew-perf.test.tsx` gains that case to prove the render budget is unchanged (CSS does not run in jsdom, so the test guards render work).
  - The Playwright spec records a trace on the 20-agent recording and fails if any long task over 50 ms appears while it idles for 3 s.
  - `will-change` is not set, so no layer stays allocated per card.

**Rejected:**

- The Web Animations API, as `HandoffSpark` uses: per-card JavaScript, start and stop bookkeeping on every status change, and cleanup on unmount.
- SVG SMIL: no CSS reduced-motion hook, and it is deprecated in places.
- Animated images: `data:` assets are banned (`assetsInlineLimit: 0`) and images cannot use tokens.
- Rotating the running icon itself: a spinning triangle no longer reads as "running".

### 3. Crew counts in the canvas heading

- `CrewCanvasView` computes the counts from `scoped`, the same scoped state the canvas draws:
  - total = `Object.keys(scoped.agents).length`;
  - running = agents whose `displayStatus` is `running`, so a paused agent is not counted;
  - blocked = agents whose status is `blocked`.

  Counting per agent rather than per card counts each run of a group once and counts no workflow run card.
- `Region` gains an optional `meta` child, rendered after the `h2` inside `.sw-region__head`. The counts are a `<p class="sw-crew__counts" data-testid="crew-counts">` with three spans joined by " · ", numbers through `formatNumber`. The strings are:
  - `crew.count.running` "{n} running" / "{n} berjalan";
  - `crew.count.blocked` "{n} blocked" / "{n} terblokir";
  - `crew.count.agents.one`/`.other` "{n} agent(s)" / "{n} agen".
- The words are the status vocabulary in lower case. The reference's "working" and "held" are not used.
- The counts are not `aria-live`. During a fan-out they would announce on every frame. Status changes are already announced in the canvas's `role="status"` region, and the counts are read with the heading.
- The counts take no tab stop and are hidden while the canvas shows its empty state.

**Rejected:**

- Counts in the top `Header`, session-wide: they would disagree with the canvas, which is scoped to the selected change.
- A live region for the counts: too chatty.
- The reference's words "working" and "held": a second vocabulary beside `Running` and `Blocked` (design-system skill, status vocabulary).

### 4. Last message to the agent, derived in the browser

- A memo keyed on `state.messages` (identity changes only when a message is applied) walks the ring newest to oldest once and builds a `Map<to, Message>` of the newest message per receiver, O(1,000).
- `AgentCard` reads `lastTo.get(card.agent.id)`. For a head card that is the latest run's agent.
- The footer `.sw-agent__last` (`data-testid="agent-last-message"`) shows a decorative `↳`, the sender's name, and the body:
  - The sender is `crew.orchestrator` for `main`, else the sender agent's `type`, else its id.
  - The body is cut to 140 code points with `Array.from`, plus "…" when cut.
  - It is a text node, with two lines clamped in CSS.
- `card.lastMessage` "{from}: " / "{from}: " carries the separator. With an empty body (capture off), `card.lastMessageKind` "{from} · {kind}" uses `kindWord` (`stream.kind.*`).
- The cut keeps the treeitem's accessible name (name from content) bounded. The detail panel keeps the full projected body.
- A message that has left the 1,000 ring is not shown. That is an honest absence, the same as the detail panel's "latest messages".
- Run cards have no footer, which keeps them compact.

**Rejected:** A projected `last_message_in` per agent. The ring already holds the data, and a new field would need Go, TypeScript, golden, and parity work for nothing.

### 5. Files touched: neutral adapter key, bounded projection list (ADR-077)

- **Adapter (`internal/adapter/claudecode`).**
  - A table maps the file-writing tools to their input key: `Edit`, `Write`, and `MultiEdit` → `file_path`; `NotebookEdit` → `notebook_path`.
  - For `tool.pre`, `tool.post`, and `tool.fail` of these tools, the adapter writes the string as payload `file` through the same content path as `prompt` and `command`:
    - capture on: the text, cut at the 64 KiB content cap;
    - capture off: `file_hash` and `file_len` only;
    - a missing or non-string value: absent.
  - The tool names and input key names stay in the adapter (TRD §9). The hook response path is not touched.
  - `MultiEdit` and `NotebookEdit` are not in the 2.1.332 fixtures (only `Edit` and `Write` are, in the demo raw hooks). Stage 2 confirms their input keys against recorded payloads or live documentation and records the source in RESEARCH.md with [verified] and the date. `notebook_path` is already one of the adapter's summary keys.
- **Event package.**
  - `file` joins `contentKeys` in `internal/event/content.go`.
  - So redaction's fail-closed path reduces it to hash and length, and capture-off handling treats it as content.
  - `internal/export` keeps only allowlisted members, so a redacted export drops `file` and `file_hash` with no code change. A test pins it.
- **Projector (`internal/project`) and reducer (`web/src/state/store.ts`).**
  - `Agent.Files []string` (`json:"files"`, always `[]`) and `MaxFilesPerAgent = 64`.
  - On `tool.post`: value = `p.text("file")`, else `p.text("file_hash")`, cut to `MaxIdentText` (256) code points.
  - It is skipped when empty, already present, or when the list is full. Otherwise it is appended.
  - `tool.pre` and `tool.fail` add nothing: a denied or failed write touched no file.
  - The TypeScript reducer mirrors this: well-formed string, code-point cut, exact-string membership on an array, never a map keyed by the path.
  - `testdata/sessions/README.md` gains the rule and a parity-hazard line: a path of only surrogates, a 300-code-point path, and `__proto__` as a path.
  - **Goldens.** Every `*.state.json` and `demo.expected.json` gains `"files": []` (or the demo's real files) per agent, regenerated with `go test ./internal/project -update` and `TestDemoSession -update-demo` after the adapter change. A new `files-touched.events.jsonl` / `.state.json` covers distinct, repeated, failed, pre-only, hash-only, cap, 256-cut merge, and `__proto__` cases.
- **Bounds.** The list holds at most 64 entries of at most 256 code points each. That is at most 8.4 M code points over 513 agents, the same order as the notes cap (20 per agent × 2,000). The UI shows "64+ files" when the list is full, which reads as "at least 64".

**Rejected:**

- (a) The projector reading `tool == "Edit"` and `input.file_path`. This puts Claude Code vocabulary into `internal/project` and the TypeScript reducer, against TRD §9, and v0.2 Codex would need a second branch in both.
- (b) A stateful enricher writing a `file_new: true` marker, with the projector only counting. The enricher's memory is lost on restart unless it is rebuilt from the log, which would double count, and it adds a pipeline stage.
- (c) Counting in the browser from streamed events. A `/v1/state` snapshot has no history, so a reload, replay, and export would disagree (the event log is the truth).
- (d) Entries of 2,000 code points, or no cap: a hostile log could grow `State` by tens of millions of code points.

### 6. Change task progress from the CLI only

- `AgentCard` reads `get(state.changes, agent.change_id)` and shows `card.changeTasks` "{done}/{total} change tasks" / "{done}/{total} tugas perubahan" when `total_tasks > 0`.
- It is not shown for the orchestrator (it spans changes; the detail panel also hides it), run cards, Unassigned agents, or an unknown change.
- The value moves only when a `change.sync` arrives ("CLI output wins over inference"). There is no per-agent task label, because hooks never name a task. Reading "task 3.2" from a brief would be inference, and the user's brief rules it out.
- `AgentCard` receives the change through a new `change` prop resolved in `CrewCanvasView`, so the card stays a pure function of its props.

**Rejected:** Parsing the task number from brief text: it is inference, unlabelled, and often wrong.

### 7. Card anatomy and strings

The order inside `.sw-agent` is:

1. mark and name ("<type> · N runs" for a group);
2. model (when known; the merged `sw-agent__meta` line from `show-agent-models`, kept as is);
3. status badge with ring, and steer badges;
4. activity ("Run i of n:" prefix on a head);
5. facts line `.sw-agent__facts` (`data-testid="agent-facts"`): "N files" · "x/y change tasks", each part absent when it has no value;
6. worktree;
7. meter;
8. last-message footer.

The new keys go in both `en.json` and `id.json`:

- `crew.count.running`, `crew.count.blocked`, `crew.count.agents.one`/`.other`;
- `card.runOf`, `card.runLabel` ("Run {n} · {type}" / "Proses {n} · {type}"), `card.earlierRuns.one`/`.other`;
- `card.files.one`/`.other`, `card.filesFull` ("{n}+ files");
- `card.changeTasks`, `card.lastMessage`, `card.lastMessageKind`;
- `crew.announce.run`.

`pnpm --dir web lint` checks that the two locales hold the same keys and slots.

### 8. Tests and browser check

- **Web unit tests:**
  - `crew-model.test.ts`: run cards, order, levels, setsize, cap, collapse, workflow members.
  - `AgentCard`/`RunCard` tests: name, prefix, facts, footer, text nodes, `spin` only on running.
  - `CrewCanvas` keyboard tests: Right, Left, Down, Enter, and Escape on runs.
  - A counts test.
  - `motion.test.tsx` (running card under reduce).
  - `crew-perf.test.tsx` (20 running).
  - `parity.test.ts` (new golden).
- **Go tests:** `internal/adapter/claudecode` (file key, capture off, other tools, hook response unchanged), `internal/project` (rule, cap, cut, older log), `internal/export` (redacted drops `file`), `internal/event` (content key list), and `internal/demo`.
- **E2E.** A new `web/e2e/playwright.crew-card-liveliness.config.ts` with `crew-card-liveliness.setup.ts` and `specs/crew-card-liveliness.spec.ts`.
  - Recordings are served with `specwave replay` on a free loopback port, never 4777:
    - `run-groups` and an extended run-group recording with 8 members;
    - `files-touched`;
    - `fanout-20`;
    - the demo for change tasks and messages.
  - Projects: 1280 light, 1280 dark, 1280 light with reduced motion, and 400 (the stack changes layout).
  - One `test()` per browser-visible scenario, an axe scan per view, and non-loopback requests blocked.
  - The shard planner discovers the config by name. `durations.json` gets its measured entry.

## Flows

The flows follow ARCHITECTURE §6 (pipeline) and §12 (frontend). Only the parts this change alters are drawn in detail.

### HLD

The parts this change touches, from the hook to the card. New parts are highlighted: the adapter's `file` key and the projected `Agent.files` (Decision 5), and the crew model and canvas (Decisions 1 to 4, 6).

```mermaid
flowchart LR
  CC["Claude Code session"] -->|"PreToolUse / PostToolUse / PostToolUseFailure"| HK["POST /v1/hooks/claude-code"]
  HK --> AD["claudecode adapter<br/>NEW: payload key file on Edit, Write, MultiEdit, NotebookEdit"]
  AD --> EN["enrichers: stage, correlate, transcript (unchanged)"]
  EN --> RD["redact: masks file like any content key"]
  RD --> ST[("events.jsonl")]
  RD --> PJ["project.Apply<br/>NEW: Agent.files from tool.post"]
  OS["OpenSpec CLI: openspec list --json"] --> PO["openspec poller: change.sync (unchanged)"]
  PO --> RD
  PJ --> HB["hub: GET /v1/stream (SSE)"]
  HB --> BS["browser store: TS reducer<br/>NEW: Agent.files"]
  BS --> CM["crew-model: buildCrew<br/>NEW: run sub-cards"]
  CM --> CV["CrewCanvas + AgentCard<br/>NEW: counts, running animation, last message, files, change tasks, RunCard"]
  ST --> EX["specwave export: redacted drops file"]
  classDef new fill:#fff3c4,stroke:#b38600,color:#222;
  class AD,PJ,BS,CM,CV new;
```

### LLD

A completed file write, from `PostToolUse` to the files count on the card. The hook response is unchanged, and redaction and capture-off apply to `file` as to any content key (Decision 5).

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant H as hook handler (internal/api)
  participant A as claudecode adapter
  participant Q as ingest queue
  participant P as session goroutine (enrich, redact, store, project)
  participant B as browser (store.ts, AgentCard)
  CC->>H: POST /v1/hooks/claude-code PostToolUse Edit (tool_input.file_path)
  H->>A: Normalize
  A-->>H: tool.post {tool, call_id, summary, input, file}
  H-->>CC: 200 {} or empty body (unchanged)
  H->>Q: enqueue (drop when full, fail open)
  Q->>P: tool.post
  P->>P: redact masks file, capture off keeps file_hash and file_len only
  P->>P: append to events.jsonl, then Apply adds file to Agent.files when new and under 64
  P->>B: SSE event crew (tool.post)
  B->>B: apply mirrors Go, card shows "N files"
```

The projector rule for `Agent.files`, which Go and TypeScript implement identically: only `tool.post`, `file` before `file_hash`, a 256-code-point cut, distinct values, and at most 64 (Decision 5).

```mermaid
flowchart TD
  E["event applied for agent X"] --> K{"kind is tool.post?"}
  K -- "no (tool.pre, tool.fail, other)" --> N["files unchanged"]
  K -- yes --> V{"payload file non-empty?"}
  V -- yes --> C["value = file cut to 256 code points"]
  V -- no --> H{"payload file_hash non-empty?"}
  H -- no --> N
  H -- yes --> C2["value = file_hash cut to 256 code points"]
  C --> D{"value already in X.files?"}
  C2 --> D
  D -- yes --> N
  D -- no --> L{"len X.files below 64?"}
  L -- no --> N
  L -- yes --> A["append value to X.files"]
```

When a card animates: only while its shown status is `running` and motion is allowed. Pause, any other status, and reduced motion leave the card still, with its word and icon (Decision 2).

```mermaid
stateDiagram-v2
  [*] --> Still
  Still --> Animating: shown status becomes running and motion allowed
  Animating --> Still: status done, failed, queued, or blocked
  Animating --> Still: agent.pause (shown status paused)
  Animating --> Still: prefers-reduced-motion reduce
  Still --> Still: running under reduced motion (word Running and icon only)
  state Animating {
    [*] --> Twinkle
    Twinkle: mark squares fade 1.6 s, staggered 120 ms
    Ring: ring beside running icon turns 1 s
    Band: band sweeps behind activity 2.4 s
  }
```

How the crew model turns a run group into a head card and run sub-cards, with the cap of six and the head and stack measured as one box for wires (Decision 1).

```mermaid
flowchart TD
  G["agent card for a run group (FR-32)"] --> M{"members outside workflow runs at least 2?"}
  M -- no --> One["single card, no sub-cards, no Run i of n prefix"]
  M -- yes --> Head["head card: type with N runs, latest run status, activity prefixed Run i of n"]
  Head --> Cap{"more than 6 members?"}
  Cap -- no --> All["one sub-card per member, key run:agent-id, in join order"]
  Cap -- yes --> Six["sub-cards for the newest 6, one line: k earlier runs"]
  All --> Tree["treeitems at head level + 1, before the head's spawned children in order"]
  Six --> Tree
  Tree --> Box["head and stack measured as one box: child wires leave below the stack"]
```

Keyboard movement between a head card, its run sub-cards, and the detail panel, using the existing tree keys (Decision 1).

```mermaid
stateDiagram-v2
  [*] --> HeadFocused
  HeadFocused --> Run1: ArrowRight (first child is Run 1)
  Run1 --> Run2: ArrowDown
  Run2 --> Run1: ArrowUp
  Run1 --> HeadFocused: ArrowLeft
  Run2 --> HeadFocused: ArrowLeft
  Run2 --> NextCard: ArrowDown after the last run
  Run1 --> RunDetail: Enter or Space
  RunDetail --> Run1: Escape (focus returns)
  HeadFocused --> HeadDetail: Enter or Space (all runs listed)
  HeadDetail --> HeadFocused: Escape
```

### User flow

What an engineer, presenter, or tech lead does with the livelier canvas, from opening the link to knowing who works on what (Decisions 1 to 4, 6).

```mermaid
flowchart TD
  U["Engineer or tech lead opens the dashboard link"] --> S["picks a change in the switcher, or the selection follows activity"]
  S --> C["crew heading reads N running, N blocked, N agents"]
  C --> R{"a card animates?"}
  R -- yes --> W["that agent is running: word Running and icon, twinkle, ring, band"]
  R -- "no or reduced motion" --> X["reads status words and icons only"]
  W --> F["reads the card: last message to the agent, N files, x/y change tasks"]
  X --> F
  F --> G{"role ran more than once?"}
  G -- yes --> K["ArrowRight into the run sub-cards, Enter opens one run's detail"]
  G -- no --> D["Enter opens the agent's detail panel"]
  K --> O["knows who is working on what and how far the change is"]
  D --> O
```

### System flow

The system path in order: hook, route, adapter, response, queue, session goroutine, redact, store, projector, hub, SSE, and browser render. The OpenSpec poller feeds the change task counts (Decisions 2, 5, 6).

```mermaid
flowchart TD
  A["PostToolUse hook from Claude Code"] --> B["POST /v1/hooks/claude-code: Host, Origin, loopback guard"]
  B --> C["claudecode adapter: tool.post with file"]
  C --> D["hook response 200 with {} or empty body (no change)"]
  C --> E["ingest queue, drops when full"]
  E --> F["per-session goroutine: stage detector, correlator, context meter"]
  F --> G["redact: masks file, capture off file_hash and file_len"]
  G --> H["store append to events.jsonl, batched fsync"]
  H --> I["project.Apply: Agent.files"]
  I --> J["hub publish: SSE event crew"]
  P["openspec poller: openspec list --json"] --> Q["change.sync: completed and total tasks"] --> G
  J --> K["browser: GET /v1/stream with bearer token, store.ts apply"]
  K --> L["one render per animation frame: buildCrew, counts, last message map"]
  L --> M["cards render; CSS keyframes run on data-status running"]
```

### Data stores

The stores this change reads or writes, and how `file`, `Agent.files`, messages, and task counts move between them. Counts, last message, and run sub-cards are derived in the browser and never stored (Decisions 3 to 5).

```mermaid
flowchart LR
  CFG[("config.yaml: store.capture_content")] -->|"decides file or file_hash"| AD["adapter"]
  KEY[(".specwave/run/hash_key")] -->|"keys file_hash"| AD
  AD --> LOG[("events.jsonl: tool.* payload file / file_hash")]
  LOG -->|"fold at start and per event"| PRJ[("in-memory projection: Agent.files (64 x 256), messages ring 1000, changes tasks")]
  PRJ -->|"GET /v1/state snapshot"| BRS[("browser store: same State")]
  LOG -->|"GET /v1/stream events"| BRS
  BRS -->|"derived, never stored: counts, last message per agent, run sub-cards"| VIEW["crew canvas view state"]
  LOG -->|"specwave export, redacted"| EXP[("export.html and events.jsonl without file")]
  META[("meta.json")] -. "unchanged" .- LOG
  SJ[("server.json")] -. "unchanged" .- AD
```

All nine diagrams render without error with `npx -y @mermaid-js/mermaid-cli` (checked 2026-12-10).

## Risks / Trade-offs

- [Golden churn] Every `testdata/sessions/*.state.json` and `demo.expected.json` gains `files`, and `show-agent-models` (merged) already regenerated goldens. → This branch is rebased on it. Goldens are regenerated once, on top of it, with `-update`. The diff is reviewed for `files` only, plus the demo's real file lists.
- [Projection change, NFR-07] An older log has no `file`. → Its agents fold to `files: []`, and the "Older log" scenario plus the existing goldens prove everything else is unchanged. No `v` bump.
- [Hook path] The adapter runs inside the hook handler. → The change is a table lookup and one string copy per file tool, with the response untouched. The NFR-01 load test (200 events/s, p99 < 20 ms) and the fail-open checks run.
- [Content leakage] `file` is model-written text. → It is a content key: masked by redaction, hashed with capture off, and dropped by the redacted export. A `file_hash` identity in `State` is the keyed HMAC already present in event payloads streamed to the same viewer.
- [Bounded list] With a 256-code-point cut, two paths that share their first 256 code points count once. → This is documented in the rule table and tested in the golden. Real paths rarely reach that length.
- [Message ring eviction] In a long session the newest message to a quiet agent can leave the 1,000 ring. → The footer is then absent, never wrong. The detail panel behaves the same.
- [Animation cost] Many running cards animate at once. → CSS `opacity` and `transform` only, no JavaScript, no `will-change`. The 20-agent trace check and perf test guard this, and a hidden tab renders nothing.
- [Contrast of the band] → It sits behind the text (`z-index: -1`, `isolation`), and a token test pair covers the worst accent in both themes.
- [Accessible name length] Card text grows. → The footer is cut to 140 code points, and the facts are short words. The level and parent stay in `aria-describedby` as today.
- [Sibling overlap] `crew-canvas-zoom` (merged) already owns the viewport, sizer, and scaled stage in `CrewCanvas.tsx` and `crew.css`; `crew-command-wires` edits them next. → This change keeps the stack wrapper and CSS elbows inside the stage, so wires and sparks stay under the transform and the resting-box measurement (zoom-independent) covers the head and stack as one box. Run cards keep `data-run-agent` so the wire change can target them on purpose. Zoom tests (`CrewCanvas.zoom.test.tsx`, the zoom e2e spec) must stay green.
- [Spec of `MultiEdit`/`NotebookEdit` input keys] They are not in recorded fixtures. → Stage 2 confirms them and records the source. If a key differs, only the adapter table changes.

## Migration Plan

- No data migration. Older logs fold with empty file lists, and new events carry `file` from the first hook after upgrade.
- Rollback is a revert of the change. Logs written meanwhile keep `file` payload keys, which an older projector ignores (unknown payload members are ignored), so they replay unchanged.
- The redacted export never carries `file`, so no export contract moves.

## Accepted defaults (2026-12-10, user applied without override)

The user said "apply all" after seeing the open decisions of this proposal, so every default this design proposes is accepted: the head-and-run-cards model with newest 6 runs, CSS-only twinkle, ring, and band, the 140-code-point last-message footer, `Agent.files` (distinct, `tool.post` only, at most 64 of 256 code points), the labelled change task progress, and the neutral `file` content key with no new endpoint, key, kind, or command. Ordering: 55 and 57 are merged and this branch builds on them.

## Open Questions

- The exact accent used for the band in the dark theme (14% of `--ac`, or a dedicated token) is settled by the token contrast test during apply. It changes no spec or task.
