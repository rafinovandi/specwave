# Design

## Context

See proposal.md, "Why". These are the current facts the approach depends on.

- **Hand-offs today** (ARCHITECTURE §12, Motion).
  - `MessageStream` calls `feedHandoffs(store, queue)`, which diffs `State.messages` once per frame and pushes messages whose id is new and whose `ts` is within 15 s of `Date.now()` (`FRESH_MS`).
  - `HandoffSpark`, rendered inside the message stream region, pops the queue one hand-off at a time. It moves a fixed-position `<span class="sw-spark">` with the Web Animations API along `WireGeometryContext.path(from, to)`. No provider is mounted, so the path is always `domGeometry`, a straight line between two card centres in viewport coordinates.
  - The queue holds at most 20 (`HANDOFF_CAP`), and with 5 or more waiting each plays in half its time (`BUSY`).
  - Under reduced motion each hand-off is announced in a polite live region (`data-testid="stream-live"`).
- **Replay and export do not animate today.** The recorded `ts` of a replayed or exported event is days old, so the wall-clock freshness check drops every message. The demo therefore shows no hand-off.
- **Brief and report already exist as messages** (`internal/enrich/correlate`, ARCHITECTURE §7.2).
  - `msg.brief` (or `relay`, `followup`, `resume`) is emitted in the same `Enrich` call as the `agent.spawn` that a spawn call explains.
  - `msg.report` (or `error`) is emitted at the spawn call's `tool.post`, after the child's `agent.stop`.
  - An agent with no matching spawn call gets parent `main`, source `unknown`, and no brief. The user's session of 2026-12-10 had such agents.
- **The user's prompt is a `note` of type `user_prompt`.**
  - Its payload holds `prompt`, `prompt_hash`, and `prompt_len` (ARCHITECTURE §5; ADR-032). Neither projector folds notes (`project.Apply` and `store.ts` skip `note`), so prompt text is only in the log and in the SSE frames.
  - The store's `observe(listener)` sees every event applied by `apply` or `applyAll`, but not `replace`. That is how `steer.ts` keeps the lifted-pause notice, with `rebuildPauseNotices(shown)` on a replay seek.
- **Replay seeks.** In `replay.ts`, `show(target)` applies events forward with `applyAll` and goes backward with `replace` plus `onSeek(shown)`. An export opens with `seek(length)`. A play tick and Step call `apply` or `applyAll`.
- **Crew DOM.**
  - Cards carry `data-key`, `data-agent-id`, and, for a run group, `data-agent-members`.
  - Wires are `<path class="sw-wire" data-from data-to>` in one SVG at `inset: 0` of `.sw-crew__stage`, so path coordinates are stage coordinates.
  - The CSP is `default-src 'self'` with no `unsafe-inline`, so inline style attributes are blocked. CSSOM and the Web Animations API are allowed.
- **Siblings:** `crew-canvas-zoom` (row 57) is merged and archived (#89): a transform on the stage inside a zoom viewport. `crew-card-liveliness` (row 56) is in PR #96 (auto-merge pending), and this change builds on its head card and run sub-card layout and on the `CrewCanvas` zoom structure. This design depends only on the attributes above, not on their internals.

## Goals / Non-Goals

**Goals:**

- The light follows the drawn wires, card to card, in live, replay, and demo, under any scroll or zoom, with no new coordinate maths.
- Agents with no paired brief or report still show a hand-off, without duplicates when the message also exists.
- The latest prompt and the agents it started are shown without a projection, schema, API, or export change.
- Reduced motion shows the same information with zero running animations.

**Non-Goals:**

- Showing the prompt after a page reload. That needs a projection field and is a possible follow-up with its own ADR.
- A looping illustration, or a "replay last 30" button.
- Walking a relay through its `via` agent. A relay walks from its sender to its receiver like any message.
- Any server change. The correlator, `internal/export`, and `internal/redact` are untouched.

## Decisions

### D1. One hand-off feed from observed events

The feed moves from diffing `State.messages` to `store.observe`. It reads three kinds of event:

- **`msg.*`:** `from` and `to` from the payload, and the message kind.
- **`agent.spawn`:** a start hand-off from `agent.parent_id`, or `main` when it is empty, to `agent.id`. `main` itself is skipped.
- **`agent.stop`:** a finish hand-off from `agent.id` to the parent the store's State records for it.

The `Handoff` record gains the kinds `start`, `finish`, and `prompt` (light only), and the event `ts`. It still carries no body.

Freshness:

- A `replace` (snapshot, resync, backward seek) is not observed, so history never plays.
- In the live view, an observed event older than `FRESH_MS` on the wall clock (a reconnect catch-up) is history.
- In replay and export, an event applied while `replay.ts` reports a seek is history, and any other applied event is fresh, whatever its recorded `ts`.

Coalescing, keyed by sender, receiver, and direction within `COALESCE_MS = 5000` of recorded time:

- A message whose start or finish twin is still waiting, or is held by the player (taken out of the queue, not yet animated or announced), replaces that hand-off's kind in place.
- The player holds a start or finish for `HOLD_MS = 60` of wall clock before it animates or is announced (stage 3 fix, 2026-12-10). The server flushes each SSE frame on its own and the stream applies each read chunk as one batch, so a spawn and its `msg.brief` often arrive as two batches. The hold keeps them one hand-off under the brief. A `Handoff.phase` of `held` or `played` tells the feed which twin may still change.
- A hand-off whose twin has already played, or is playing, within the window is dropped. The list still shows the message.
- A click or Enter replay from the list bypasses coalescing.

The feed is started once in `live.ts`, beside `trackPauseNotices`, for live, replay, and export alike, so walks no longer depend on `MessageStream` being mounted.

*Rejected alternatives:*

- *Diffing State for new agents and status changes:* it cannot tell a seek or snapshot from new events without heuristics, it loses the order within a frame, and it scans every agent every frame.
- *Having the correlator emit a `msg.brief` for every spawn:* this would fabricate briefs the spawn input never carried (FR-40), change the log, and need Go, golden, and parity work for a visual effect.

### D2. Walk the rendered wire chain

A new `state/wireWalk.ts` replaces `wireGeometry.ts`. Its default DOM walker works as follows:

1. It resolves each agent to its card: an exact `data-agent-id` first, else a card whose `data-agent-members` lists the agent, as today. It then reads the card's `data-key`.
2. It climbs parents through `path.sw-wire[data-to=<key>]`, reading `data-from` on each.
3. It joins the two climbs at their lowest common card.
4. For each hop it samples the wire's own `<path>` with `getTotalLength` and `getPointAtLength`, in stage coordinates, at most 48 points per hop. An upward hop is reversed.

The walker returns `{ points, stops }`, where `stops` lists each card key with its length offset. Fallbacks:

- Two endpoints with no common card get a straight segment between their wire anchors.
- Where `getTotalLength` is unavailable (jsdom), the walker samples the path's end points.
- If either card is not drawn, the walker returns `null`, and the hand-off is skipped silently as today.
- Sender and receiver on one card (two runs of one group) light that card only.

A walk that ends on a run sub-card from `crew-card-liveliness` follows that sub-card's wire when it carries `data-from` and `data-to`, and otherwise ends at the group head card. The walker is injected through a context, `WireWalkContext`, so unit tests pass a fixed walker.

*Rejected alternatives:*

- *A straight line between centres (today):* it crosses cards and ignores the router.
- *Computing the chain from `buildCrew`:* the player would need the model, and the DOM already says what is drawn, including collapsed runs and the change scope.

### D3. The spark and the live region move into the crew stage

`HandoffSpark` is rendered by `CrewCanvas`:

- The spark element sits inside `.sw-crew__stage`, above the wires and cards, positioned in stage coordinates.
- Its reduced-motion live region keeps `data-testid="stream-live"` and its wording, and sits in the crew region, so it is always mounted with the crew view.

Effects of this placement:

- The scroll box clips the light exactly as it clips the wires.
- The `crew-canvas-zoom` transform scales the light with no mapping.
- The `unclipped` and `translation` viewport heuristics are no longer needed for the spark. `translation` stays for `useWires`.

On mount, and when the tab becomes visible again, the player drops whatever was waiting, so a hidden crew view or tab never replays a backlog. `MessageStream` keeps the list and pushes a click or Enter replay onto the same queue.

*Rejected alternatives:*

- *Keeping the fixed viewport layer and mapping points through `getScreenCTM()` or the stage box:* this is fragile under the zoom transform, and the light draws over other regions when the canvas is scrolled.

### D4. Card glow as a class

When the light reaches a card, including the sender at the start and the receiver at the end, the player sets `data-lit="<kind>"` on that card element and removes it after `GLOW_MS = 1400`. If the card is lit again, the player removes the attribute, forces a reflow, and sets it again to restart.

`crew.css` gives the lit card's `::after` a floor gradient built from the kind token (`--kind-brief`, `--kind-report`, and so on, with `--primary` for `start`, `finish`, and `prompt`). Its opacity animates 1 to 0 over 1.4 s. The glow uses no colour literal, and the global reduced-motion rule also zeroes it. Under reduced motion the player never sets the attribute. The glow is decorative: status stays a word and an icon.

*Rejected alternatives:*

- *Inline styles:* blocked by the CSP.
- *Web Animations API on a pseudo-element:* uneven browser support, and the glow would no longer fall under the global CSS rule.

### D5. Pacing

The pacing numbers:

- `HOP_MS = 700` (today's `SPARK_MS`) per hop.
- A whole walk takes at most `WALK_MAX_MS = 2100`.
- With 5 or more waiting (`BUSY`), the time is halved.
- In replay, the time is divided by the speed.
- No hop is shorter than `HOP_MIN_MS = 120`, except that at 4× and above a walk never takes longer than a quarter of its 1× time (stage 3 fix, 2026-12-10, so the replay promise of a quarter at 8× holds for deep walks too). Only a walk of 5 or more wires reaches that cap: 5 wires at 8× take 525 ms, not 600.
- The light moves at constant speed by length (the existing `frames()`), with ease-in-out over the walk.
- The glow timers are scheduled at each stop's offset and cancelled on unmount.
- At 8× a single-hop walk takes 120 ms, under a quarter of its 1× time. The cap of 20 bounds the backlog.

### D6. Replay marks seeks

`replay.ts` exposes `isSeeking()`. It is true while `show()` folds events for a seek, a scrub, or the initial seek of an export, and false for a play tick and for Step. The driver's current speed is read from its view. Observers read the flag synchronously inside `applyAll`.

`live.ts` passes `onSeek` to both pause notices and the command prompt rebuild. `exported.ts` gets the same treatment, so a backward scrub in an export rebuilds the prompt.

*Rejected alternative:* resetting the feed's "last seen" mark on every view change. That cannot tell a forward seek from a burst of ticks.

### D7. Command panel data: a notice, not state

`state/command.ts` keeps `latestPrompt`, an observable of `{ session, id, ts, text, len, fresh }`, in memory only:

- `trackPrompts(store)` updates it from observed `note` events whose `payload.type` is `user_prompt`.
- `rebuildPrompt(shown)` updates it on a seek.
- `fresh` is false for history (D1 rules), and the panel then shows the final frame.
- The panel shows the prompt only when `session` equals `state.session.id`.
- `exportContent`, which `exported.ts` sets to the export's `content` flag, tells "not in this export" apart from "not available".

The agents started by the prompt come from a pure `startedAfter(state, ts)`:

- the agents with `parent_id === 'main'` and `started_at >= ts`;
- the workflow runs with `agent_id === 'main'` and `started_at >= ts`;
- merged by start time, ties broken by id;
- capped at 8, plus a count of the rest.

The list is session-wide and not scoped to the selected change, because a prompt is session-wide. It is memoised on `agents`, `workflows`, and the prompt's `ts`.

*Rejected alternatives:*

- *A projected `State.prompt`:* this is a Go, TypeScript, and golden parity change, it changes the `/v1/state` document, and it carries prompt text in every snapshot. It is kept as a follow-up for the reload case.
- *Reading `/v1/export` or the log from the page:* this needs another request and still hits the redaction.

### D8. Prompt text privacy default (accepted 2026-12-10)

`promptView(text)`, a pure function:

- It collapses every whitespace run to one space and trims the result.
- It splits off a leading `/[A-Za-z0-9:_-]+` as the command token.
- It keeps the first 120 code points (`Array.from`) and adds `…` when it cuts.

Both parts render as text nodes (SEC-09). The text has already been through `internal/redact` on the server. When the event has no text:

- with `prompt_len` (capture off): "Prompt text not stored (N characters)";
- with no `prompt_len` and an export without content: "Prompt text is not in this export";
- otherwise: "Prompt text not available".

Nothing is written to storage, the URL, or a request (SEC-10).

Why this is the default:

- The dashboard is local and token-gated.
- The same session's briefs, which usually quote the prompt, are already shown in full in the message stream.
- `store.capture_content: false` already removes the text at the source.

Accepted defaults (2026-12-10, user applied without override): the 120-code-point default above stands, with no configuration key. The alternatives that were offered:

- (b) the command token only, falling back to "Prompt sent (N characters)";
- (c) the length only.

Either one changes only `promptView`, three strings, and the scenarios of the `command-panel` "Latest prompt shown as text" requirement. No configuration key is added, because one would need TRD §7.3, docs/CONFIG.md, and a user decision.

### D9. Panel placement, structure, and motion

The panel is a compact band, `.sw-command`, at most about 120 px tall, placed in the crew region:

- below the crew header line added by `crew-card-liveliness`;
- above the zoom viewport of `crew-canvas-zoom`, outside its transform.

On narrow screens it stacks. Its structure:

- a `<div role="group" aria-labelledby="command-title">` with a visible `<h3>`, "Latest command";
- the prompt pill, holding the command token, the text, and the time, followed by a decorative send button (`aria-hidden`, not focusable);
- a `<ul>` of entries, one per started agent or workflow run, each with an `aria-hidden` initials badge, the name as text, and the existing `StatusBadge` (word and icon), followed by the "+N more" text;
- dashed connectors from the pill to the entries, drawn as CSS dashed borders in `--wire` in an `aria-hidden` layer, so nothing is measured.

When `fresh` is true and motion is allowed, the panel plays once with the Web Animations API:

1. The text wrapper reveals with `clip-path: inset(...)` using `steps()` over at most 900 ms.
2. The send button presses with a 160 ms scale.
3. The orchestrator card lights: a `prompt` light-only item is pushed to the queue.
4. Each connector reveals in 300 ms, and each entry pops in 200 ms, as its agent starts.

There is no loop. WCAG 2.2.2 needs no pause control, because all motion ends within about 2.5 s.

*Rejected alternatives:*

- *`role="img"` with an `aria-label`:* it would hide the real prompt and statuses from assistive technology.
- *SVG wires measured to the real cards:* they would couple to scroll and zoom.
- *Placing the panel in the empty detail aside:* it would vanish when an agent is selected.

### D10. Strings

New keys in `en.json` and `id.json`, plural forms through `tn` where needed:

- `command.title`, `command.empty`, `command.sent`, `command.started`, `command.none`, `command.more.one`, `command.more.other`, `command.notStored`, `command.notInExport`, `command.unavailable`;
- `handoff.kind.start` and `handoff.kind.finish`, used by `announcement()` for start and finish hand-offs.

The Indonesian wording needs a native-speaker check, as row 35 records for other words. The `pnpm --dir web lint` key, slot, and literal checks apply.

### D11. Performance and safety

- One walk runs at a time.
- A walk samples at most 2 × depth wire paths, with at most 48 points each.
- The feed does O(1) work per observed event and causes no render. The panel re-renders only on a prompt or State change.
- `crew-perf.test.tsx` and the NFR-01 store burst budget are unchanged.
- No new runtime dependency. Preact, the Web Animations API, and CSS are enough.

## Flows

### HLD

The parts this change touches, new or changed ones highlighted. The server side is unchanged, and the browser gains the observed feed, the wire walker, the stage-mounted player, and the command panel (D1, D2, D3, D7).

```mermaid
flowchart LR
  CC[Claude Code session] -->|hooks: UserPromptSubmit, SubagentStart, SubagentStop, PreToolUse, PostToolUse| AD[adapter claudecode]
  AD --> CO[correlator: agent.spawn parent, msg.*]
  CO --> RD[redact]
  RD --> ST[(events.jsonl)]
  ST --> PR[projector]
  PR --> HB[hub SSE]
  HB -->|GET /v1/stream| LD[stream.ts live driver]
  ST -->|specwave replay / demo / export| RP[replay.ts driver, seeking flag NEW]
  LD --> BS[browser store: fold + observe]
  RP --> BS
  BS -->|observe msg.*, agent.spawn, agent.stop| HF[hand-off feed NEW]
  HF --> Q[hand-off queue cap 20]
  Q --> PL[HandoffSpark player in crew stage CHANGED]
  PL --> WW[wire walker: rendered wires NEW]
  WW --> CV[crew canvas: spark + card glow]
  BS -->|observe note user_prompt| CM[command.ts latest prompt NEW]
  BS -->|State agents, workflows| CP[CommandPanel NEW]
  CM --> CP
  CP -->|light main card| Q
  classDef new fill:#e8f0ff,stroke:#3355cc,stroke-width:2px;
  class HF,PL,WW,CM,CP,RP new;
```

### LLD

A live start and its brief arrive together and become one walk, with the reduced-motion branch (D1, D2, D4, D5).

```mermaid
sequenceDiagram
  participant S as stream.ts or replay tick
  participant B as browser store
  participant F as hand-off feed
  participant Q as queue
  participant P as HandoffSpark player
  participant W as wire walker
  participant C as crew cards
  S->>B: apply(agent.spawn qa-engineer, parent main)
  B->>F: observe(agent.spawn)
  F->>F: history? (seeking, or live and older than 15 s) then skip
  F->>Q: push start main to qa-engineer
  S->>B: apply(msg.brief main to qa-engineer)
  B->>F: observe(msg.brief)
  F->>Q: same pair waiting within 5 s: upgrade kind to brief
  Q-->>P: subscribe, pump one at a time
  alt prefers-reduced-motion
    P->>P: announce main to qa-engineer: Brief (aria-live polite)
  else motion allowed
    P->>W: walk(main, qa-engineer)
    W->>C: card keys via data-agent-id, parents via wire data-from/data-to
    W-->>P: points along each wire path and stop offsets
    P->>C: light main card (sw-lit, 1.4 s floor glow)
    P->>P: animate spark (Web Animations API), 700 ms per hop, at most 2.1 s
    P->>C: light each card at its stop offset
  end
```

The life of one queued hand-off, with the drop, coalesce, skip, and announce outcomes (D1, D3, D5).

```mermaid
stateDiagram-v2
  [*] --> Waiting: push (msg.*, start, finish, prompt light)
  Waiting --> Dropped: more than 20 waiting (oldest)
  Waiting --> Dropped: crew view hidden or tab hidden then shown
  Waiting --> Upgraded: message for same pair and direction within 5 s
  Upgraded --> Waiting
  Waiting --> Announced: reduced motion
  Waiting --> Skipped: a card is not drawn
  Waiting --> Walking: motion allowed
  Walking --> Walking: next hop, light reached card
  Walking --> Done: receiver reached
  Announced --> [*]
  Skipped --> [*]
  Dropped --> [*]
  Done --> [*]
```

Replay play and step against forward and backward seeks, for the feed and the prompt notice (D6, D7).

```mermaid
sequenceDiagram
  participant U as viewer
  participant R as replay.ts
  participant B as browser store
  participant F as hand-off feed
  participant M as command.ts
  U->>R: Play or Step
  R->>B: apply(event) with seeking false
  B->>F: observe: fresh by recorded clock, push
  B->>M: observe note user_prompt: set prompt, animate
  U->>R: drag scrubber forward
  R->>R: seeking true
  R->>B: applyAll(events up to target)
  B->>F: observe: history, nothing pushed
  B->>M: observe: set prompt, final frame
  R->>R: seeking false
  U->>R: drag scrubber backward
  R->>B: replace(fold of prefix)
  R->>M: onSeek(shown): rebuild latest prompt, final frame
```

How the panel decides what prompt text to show and whether to animate (D7, D8, D9).

```mermaid
flowchart TD
  E[note event observed] --> T{payload.type is user_prompt?}
  T -- no --> X[ignore: task_notification, skill, turn_end]
  T -- yes --> S{session_id is the session shown?}
  S -- no --> X
  S -- yes --> P{prompt text present?}
  P -- yes --> V[collapse whitespace, first 120 code points, ellipsis, leading slash command as token, text node]
  P -- no --> L{prompt_len present?}
  L -- yes --> NS[Prompt text not stored, N characters]
  L -- no --> EX{export without content?}
  EX -- yes --> NE[Prompt text is not in this export]
  EX -- no --> NA[Prompt text not available]
  V --> H{history or reduced motion?}
  NS --> H
  NE --> H
  NA --> H
  H -- yes --> FF[final frame]
  H -- no --> AN[type into pill, press send, light main card, reveal wires as agents start]
```

### User flow

The engineer's and the presenter's path from a prompt or a recording to reading the crew's work (D1, D6, D9).

```mermaid
flowchart TD
  A[Engineer types a prompt in Claude Code] --> B[Command panel shows the prompt as text with its time]
  B --> C[Orchestrator card lights]
  C --> D[Orchestrator spawns sub-agents]
  D --> E[Light walks each wire to the new cards, cards light as reached]
  E --> F[Panel lists each started agent with status word and icon]
  F --> G[Agents finish]
  G --> H[Light walks back to the parent card]
  H --> I[Engineer sees who did what and in which order]
  A -.reduced motion.-> R[Final frame at once, hand-offs announced in the live region]
  R --> I
  P[Presenter opens specwave demo or replay] --> Q[Play or Step animates the same walks]
  Q --> I
  P --> S[Scrub or open export: final frame, no walks]
  S --> I
```

### System flow

From the hook to the browser, in order. Only the last two steps are new, and the hook response is untouched (D1, D7).

```mermaid
flowchart TD
  H1[Hook UserPromptSubmit or SubagentStart or SubagentStop] --> R1[POST /v1/hooks/claude-code]
  R1 --> A1[adapter: note user_prompt, agent.spawn, agent.stop]
  A1 --> Q1[ingest queue, session goroutine]
  Q1 --> C1[correlator adds parent and msg.brief or msg.report]
  C1 --> X1[redact masks secrets in prompt and bodies]
  X1 --> S1[(append events.jsonl)]
  S1 --> P1[project.Apply, note not folded]
  P1 --> H2[hub publishes event: crew]
  R1 --> O1[hook response 200 with empty body, unchanged]
  H2 --> G1[GET /v1/stream SSE]
  G1 --> B1[stream.ts applies the frame to the store]
  B1 --> F1[store observers: hand-off feed and command.ts]
  F1 --> U1[HandoffSpark walk and CommandPanel render in the browser]
```

### Data stores

Where prompt text and hand-offs come from and where they stay. The latest prompt and the queue live in browser memory only, and a redacted export carries no prompt text (D7, D8).

```mermaid
flowchart LR
  CFG[(config.yaml store.capture_content)] -->|false keeps only prompt_hash and prompt_len| EV
  EV[(events.jsonl per session)] -->|read| PROJ[(in-memory projection, server)]
  PROJ -->|GET /v1/state snapshot, replace, not observed| BST[(browser store State)]
  EV -->|SSE frames, applied and observed| BST
  EV -->|replay and demo stream| BST
  EV -->|specwave export, redacted by default: note keeps only type| EXP[(export HTML data block)]
  EXP -->|replay driver seek, history| BST
  BST -->|observe| HQ[(hand-off queue, memory, cap 20)]
  BST -->|observe| LP[(latest prompt notice, memory only)]
  BST -->|agents, workflows| PANEL[CommandPanel view]
  LP --> PANEL
  HQ --> SPARK[spark and glow in crew stage]
  NOSTORE[(localStorage, URL fragment)] -.never written by this change.- LP
```

All eight diagrams were rendered with `npx -y @mermaid-js/mermaid-cli` without error.

## Risks / Trade-offs

- [The sibling changes alter the card or wire DOM] → The walker depends only on `data-agent-id`, `data-agent-members`, `data-key`, and the wires' `data-from` and `data-to`. Task 2.1 rechecks these attributes against the row 56 head and sub-cards and the row 57 stage, and the e2e spec walks a workflow chain and a zoomed canvas.
- [Moving the feed to `observe` drops hand-offs that arrived only through a resync snapshot] → A resync is history by design. The list still shows every message.
- [Prompt text visible on a shared screen] → The default is 120 code points, already masked. The user accepted it on 2026-12-10 (D8). `capture_content: false` removes the text at the source.
- [A reload loses the prompt until the next one] → The panel says so in its empty state. A projected prompt is the follow-up if the user wants it.
- [A background tab or hidden crew view builds a backlog] → The cap is 20, and the queue is dropped on mount and when the tab becomes visible again (D3).
- [Existing message-stream e2e asserts centre-to-centre viewport keyframes] → Task 5.2 updates it to the stage-coordinate wire walk, and the regression run (task 5.3) covers it.
- [Glow and panel motion add cost on large crews] → One walk at a time, at most 2 × depth paths per walk, a class toggle per card, and CSS-dashed connectors with no measuring.
- [Indonesian wording] → A native-speaker check is tracked with the existing i18n item.

## Migration Plan

UI only, embedded in the binary. No data, configuration, API, or log change, so recordings and exports made before this change replay with walks too. Rollback is reverting the change; nothing persists in the browser.

## Open Questions

Accepted defaults (2026-12-10, user applied without override): every default this design and the proposal propose is accepted, including the 120-code-point prompt text (D8), no configuration key for it, and ADR-079 as planned.

- The exact Indonesian wording of the new strings, for native-speaker review. It does not change the specs or the tasks.
