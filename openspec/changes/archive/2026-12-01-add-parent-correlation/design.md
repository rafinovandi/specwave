# Design

## Context

ARCHITECTURE §7.2 gives the algorithm. The enricher runs inside the per-session pipeline goroutine, so its state needs no locks. Explicit parent ids (OTel, v0.2) bypass it via the adapter.

Facts from the merged adapter (`add-claude-code-adapter`, fixtures in `testdata/hooks/claude-code/2.1.332/`) that this design builds on, recorded at apply (2026-11-30) because the first draft predates them:

- `SubagentStart` (`agent.spawn`) carries only the agent id and type and a transcript path: no call id, no prompt. Rules 1 and 2 of the match never fire on 2.1.332.
- The spawn call's `tool.pre`, `tool.post`, and `tool.fail` carry the same `call_id`; `tool.post` adds `child_id` (the started agent's id) and `status`. That is the harness's own call → agent link, so it makes the link `explicit`.
- A background call's `tool.post` arrives at once with `status: "async_launched"`; its result is a `note` of type `task_notification` with `call_id`, `child_id`, `status`, and `text`, never user input. The same agent may notify again after a resume.
- `agent.stop` always has `exit: "done"` and carries the agent's last text, which equals the report body of the spawn call's result.
- `prompt_hash` is the adapter's keyed HMAC (ARCHITECTURE §5), present with capture on or off.

## Goals / Non-Goals

**Goals:** correct trees for 2, 6, 20 agent fan-outs, nested spawns, interleaved starts; deterministic replay.

**Non-Goals:** OTel receiver (v0.2), UI wires (`add-crew-canvas`), message stream view (`add-message-stream`).

## Decisions

- **Enricher emits derived events into the log** (`msg.*`, parent fields on `agent.spawn`) rather than deriving in the projector (ADR-043). Replay then reproduces the same tree without rerunning heuristics, keeping `Apply` simple and the TS reducer small. The projector already keeps the latest `parent_id`/`parent_source` per agent (common step) and records messages (`msg.*` handler), so links need no projector rule. Alternative: infer in the projector — duplicates heuristics in Go and TS.
- **Enricher signature.** `(*correlate.Correlator).Enrich(e event.Event) []event.Event`: the result is `e` (possibly enriched) followed by derived events with fresh ids from `Options.NewID`, `e`'s `ts`, session, and harness, and `raw_ref` `event:<e.id>`. The pipeline appends all of them in order. No shared `internal/enrich` interface file is added, so the parallel enrichers (`add-stage-detection`, `add-context-meter`) do not conflict; `add-hook-ingest` defines the consumer-side interface (`interface{ Enrich(event.Event) []event.Event }`). Alternative: a callback that appends — couples the enricher to the store.
- **Explicit link from the spawn result.** Because `agent.spawn` names no call, the first link comes from type order (`inferred`). When the spawn call's `tool.post` (`child_id`) or `task_notification` note arrives, the link is set `explicit` with the caller as parent, which corrects a type-order guess that picked another parent's call. The correction rides on the `msg.report`/`msg.error` event, whose envelope agent is the child with its current link. Alternative: a dedicated link event — needs a new event kind (user decision); see Open questions.
- **Report text.** The `msg.report` text is the child's last `agent.stop` text (foreground) or the `task_notification` text (background), not the `tool.post` `output`: `output` is the harness's structured response, and reading its inner fields would put harness field names outside the adapter. On 2.1.332 both carry the same report body.
- **Pending intents** are one FIFO across agents (oldest first), each remembering its caller; spawn tools are `Agent` and `Task`, or any `tool.pre` whose payload names a `child_type`. The prompt hash compared is the adapter's keyed `prompt_hash`, so `store.capture_content: false` still correlates; the correlator only compares it for equality. An Agent call with no sub-agent type is matched last, to a spawn of any type (rule 4). When a background result shows that a started agent came from call A while it had taken call B by type order, A's brief is sent then and B goes back among the pending intents (it will brief its own agent). A brief already sent with the wrong prompt stays: the log is append-only.
- **Relay check** keeps recent reports to `main` (64, at most 90 s back) and looks for a common run of ≥ 80 code points with a Rabin-Karp search over code points, each hash hit confirmed by comparison. It needs captured text: with capture off no brief is a relay. Alternative: full LCS — too slow for 64 KiB bodies at fan-out.
- **Time source** is event `ts`, not wall clock, so expiry is replay-safe. An intent expires when an event of the session arrives more than 60 s after it.
- **Run grouping** key = (parent id, agent type, change id). A brief to a new run of a group whose earlier run has reported is `msg.followup`; a start of an agent id that has stopped is `msg.resume` (it never takes an intent by type order).
- **Run groups in the projection (FR-32).** A run-group step in `project.Apply`, after the kind rule, places the event's agent by its current key: `groups[id]` `{id, parent_id, type, change_id, agents, runs, latest}`, `agent.group`. Only sub-agents with a parent and a type are grouped, never `main`. A key change (a corrected link, a later `change_id`, a type named later) moves the agent; an emptied group is deleted, and a group whose first member left takes the next member's id, so `id == agents[0]` always. `runs` is the members' sum (a resume under one id adds to it) and `latest` the member with the latest `started_at`, ties to the later member; an `agent.spawn` whose start is later than `latest`'s takes an O(1) path, anything else recounts. Groups are bounded by the agent cap, so no new cap. The key follows the agent's current fields, so replay of a corrected link regroups the same way live and in replay. Alternatives rejected: changing `agents` to one entry per group (loses per-run status and breaks every `agent.id` lookup in the log); a UI-only rule in `add-crew-canvas` (two reducers would still need the same grouping for export, and the TS reducer is the place a rule must be mirrored anyway); grouping only sequential runs (needs time windows the projector cannot know).
- **Bounded memory.** Intents 1,024, calls 4,096, agents 8,192, groups 4,096, reports 64; the oldest goes first (an over-cap intent is dropped with a `spawn_unmatched` note). Texts are dropped once a message has carried them (a call's brief when it is both briefed and reported, an agent's stop text after the report of the call the harness named it for), so a finished run keeps only its link record; the text still waiting is capped at 8 MiB per session (`MaxHeldText`, oldest dropped first, its message then carrying `text_truncated` and `text_len` instead of `text`). Stage 3 finding F1: before this, the record of every finished run kept both texts until the agent cap evicted it (up to 148 KB per run with 64 KiB texts, about 1.2 GB per session at the cap), against NFR-02.
- **Fan-out fixtures** are made from recorded 2.1.332 payloads, re-addressed into multi-agent sessions, through the real adapter and correlator. The generator is a test in `internal/api`, because `internal/archtest` forbids any other package, test imports included, to import the adapter. It writes `testdata/sessions/<name>.events.jsonl` (the projector's goldens) and `testdata/correlate/<name>.tree.json` (the true tree); `internal/enrich/correlate` replays the logs with event-only imports.

## Flows

Render check: `npx -y @mermaid-js/mermaid-cli` was not run at apply (2026-11-30): the session did not permit the package download. The six diagrams below need that check before archive.

### HLD

The correlator is a new enricher inside the session pipeline; it writes derived events into the log so replay needs no heuristics (derived-events decision). ARCHITECTURE §7.2 holds the algorithm.

```mermaid
flowchart LR
  ad["adapter events"] --> cor["internal/enrich/correlate<br/>NEW"]
  cor -->|agent.spawn with parent, msg.*| st["store"]
  st --> pj["projector<br/>common step: parent links; msg.* handler<br/>run-group step NEW: groups"]
  pj --> ui["crew canvas, later"]
```

### LLD

Matching one sub-agent start to a spawn intent (preference order decision).

```mermaid
sequenceDiagram
  participant X as Agent X
  participant C as Correlator
  participant S as Sub-agent S
  X->>C: tool.pre Agent, call_id K, child_type T, prompt
  C->>C: push intent K under X
  S->>C: agent.spawn, type T, no call id on 2.1.332
  alt spawn names call_id K
    C->>C: parent X, explicit
  else prompt_hash matches
    C->>C: oldest hash match, inferred
  else type matches
    C->>C: oldest intent of T, inferred
  else untyped intent pending
    C->>C: oldest untyped intent, inferred
  else none
    C->>C: parent main, unknown
  end
  C-->>C: emit msg.brief X to S
  alt foreground
    X->>C: tool.post K, child_id S, status completed
    C-->>C: link explicit, emit msg.report S to X with S's stop text
  else background
    X->>C: tool.post K, child_id S, status async_launched
    C->>C: link explicit, no report yet
    X->>C: note task_notification K, S, text
    C-->>C: emit msg.report S to X
  end
```

Classification of a brief (relay check and run-grouping decisions).

```mermaid
flowchart TD
  b["brief to B"] --> w{"from main, report from another agent A to main within 30 s?"}
  w -- no --> fu{"B or its run group ran before?"}
  w -- yes --> ov{"shares 80 or more code points with the report? text captured only"}
  ov -- yes --> rel["msg.relay via A"]
  ov -- no --> fu
  fu -->|"same id, stopped before"| res["msg.resume"]
  fu -->|"new run, group already reported"| fol["msg.followup"]
  fu -- no --> br["msg.brief"]
```

### User flow

A tech lead watches six parallel agents and can tell who spawned whom (FR-31).

```mermaid
flowchart LR
  t["Tech lead asks for parallel apply"] --> o["orchestrator spawns 6 agents"] --> tree["tree shows 6 children of main"] --> m["briefs and reports listed per agent"]
```

### System flow

Events in and out of the correlator for one spawn.

```mermaid
flowchart LR
  p["PreToolUse Agent"] --> i["intent"]
  s["SubagentStart"] --> mt["match"] --> sp["agent.spawn with parent"] --> mb["msg.brief"]
  q["PostToolUse Agent"] --> mr["msg.report"]
  qb["PostToolUse Agent async_launched"] --> lk["explicit link"]
  tn["UserPromptSubmit task-notification"] --> mr
  f["PostToolUseFailure Agent"] --> me["msg.error"]
  i --> exp["60 s expiry, note spawn_unmatched"]
```

### Data stores

Correlator state lives in memory and is rebuilt only from live events; replay reads the derived events (replay-safe decision).

```mermaid
flowchart LR
  pend["pending intents in memory"] <--> cor["correlator"]
  last["last report per agent, 30 s, in memory"] <--> cor
  cor -->|"via pipeline append"| ev[("events.jsonl")]
  ev --> st["State: parent_id, runs, groups, messages"]
  ev --> gold[("testdata/sessions fanout-* and correlate-* goldens")]
  gold --> tree[("testdata/correlate trees")]
```

## Risks / Trade-offs

- [Wrong match under same-type parallel fan-out with no ids] → Links marked `inferred` and drawn dashed; the spawn call's result makes them `explicit` and correct; fixtures cover interleaved starts; R2 tracked. Measured on the fixtures: every final parent right; at `agent.spawn` the nested fixture had 3 of 5 parents right, and same-type briefs were swapped (fan-out-6: 2 of 6 briefs paired with their own call at start).
- [A wrong brief cannot be withdrawn] → The log is append-only; the brief carries `call_id` and the later report names the right child.
- [Correction shown late for a foreground agent] → Its result arrives when it finishes; until then the link stays `inferred`.
- [Run grouping hides per-run detail] → Detail panel lists runs; card shows the latest and each member's status, since parallel runs of one role share a group.
- [Residual R2 case: a failed spawn call after a same-type swap] → `tool.fail` carries no `child_id`, so the correlator cannot correct the link from it: when type order swapped two same-type calls, the `msg.error` goes to the child type order paired with the failed call (`toolFail` in `internal/enrich/correlate/correlate.go`), which may be the other call's child. Accepted for v0.1; a later `tool.post` or `task_notification` of the other call still sets that child's link right.
- [Nested background report not classified as a relay] A nested background sub-agent that outlives its spawner reports to the main conversation (Claude Code sub-agents docs, read 2026-11-30), but `reportMsg` (`correlate.go:650-670`) sends the `msg.report` `to` the spawner, not `main`. When main then quotes it, the brief is not classified `msg.relay`. Minor; from the docs, not a recording. Follow-up.
- [Worst-case regrouping cost] → An event checks its agent's membership in O(members); a spawn is O(1) when ts moves forward. `BenchmarkRunGroupSpawns` (100,000 spawns in one 512-member group) took 80 ms per fold under host load ~30 (2026-11-30), `BenchmarkFold100k` unchanged in shape (no grouped agents).
- [Correlator state across a reopen] → The correlator lives in memory per session goroutine; a restart or a least-recently-used eviction (`internal/pipeline`, 256 live sessions) reopens the session with an empty correlator, which does not re-read the log. A spawn call pending at that moment gets no brief; its `tool.post` (or `task_notification`) still links the child `explicit` and logs the report, without text if the child stopped before the reopen. Accepted for v0.1 (wired 2026-11-30, task 3.4).
- [Derived ids and log order] → Derived events take ids from `Options.NewID` when the pipeline enriches. If ingest assigns ids in the handler, an event already queued has a smaller id than one derived from an earlier event, and log order would not be id order; `add-hook-ingest` should assign ids (or pass the generator) in the pipeline goroutine so ids increase along the log (testdata/sessions/README.md rule). Resolved at wiring (task 3.4): the session goroutine gives an out-of-order event its fresh id before the enrichers run, so `raw_ref` `event:<id>` names the logged id and derived ids follow it (`TestEnricherSeesLoggedID`, `TestHookCorrelation`).

## Open questions

- Spec wording of "Three runs" (FR-32): reworded 2026-11-30 to the run group (one `reviewer` group with `runs: 3`, the three runs as members, the third as `latest`).
- Visible link correction, decided by the user 2026-11-30: a correction stays invisible until the child's `msg.report`/`msg.error` carries it; no brief or other event is logged at link time in v0.1. Follow-up for `add-crew-canvas`: show an `inferred` link as provisional until the report arrives, and consider a link-correction event at the `async_launched` result (a new event kind, needs a user decision).
- A resumed agent's second `SubagentStart` under the same id is assumed, not recorded (the `task_notification` text says an agent "may notify more than once" after a resume).
- Mermaid rendering: see the note under Flows.
