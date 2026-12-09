# Golden sessions

Shared golden set for the state projection (ARCHITECTURE §6, §12). The Go
projector (`internal/project`) folds each log and must produce the expected
state. The TypeScript reducer (`web/src/state/store.ts`, change
`add-ui-live-state`) runs over the same files and must produce the same state.

## Files

Each session is a pair with the same `<name>`:

- `<name>.events.jsonl`: one CrewEvent per line (ARCHITECTURE §5), in log
  order, as `events.jsonl` stores them. Ids are canonical ULIDs that increase
  strictly; `ts` never goes backwards and has whole milliseconds. Every event
  of a v0 kind passes `event.Validate`. Lines of other kinds are allowed on
  purpose, to check that unknown kinds are tolerated (NFR-07).
- `<name>.state.json`: the expected `State` after folding every line, written
  by the Go projector as indented JSON.
- `<name>.expected.json` instead of `<name>.state.json` for the bundled demo
  session `demo` (FR-73, change `add-demo-session`), which is also compared
  **byte for byte**: the Go fold, written with two-space indentation and a
  final newline, must equal the file exactly on every OS (`TestGoldenSessions`,
  the `demo fold` CI job), and the install matrix compares what the release
  binary's `specwave demo` serves with it (`scripts/demo-check.sh`). One name
  may have one of the two files, never both. `raw/demo.hooks.jsonl` holds the
  hook payloads the demo's events were made from, one per line as sent.

| Session | Covers |
|---|---|
| `single-agent` | orchestrator only; change association; activity set and cleared by call id; an unknown kind with an unknown agent, change, and top-level field (only `cursor` moves); a `note`; session end |
| `two-subagents-approval` | two sub-agents, one assigned to a change and one Unassigned; parallel tool calls on `main`; approvals allow, deny, and one still pending (`blocked`); `done` and `failed` stops; a brief cut to 2,000 code points that ends in emoji; text with `<`, `>` and `&` |
| `events-before-session-start` | the `specwave hook` forwarder's `session.start` logged after the first HTTP-hook events: session id and harness from the first event, `started_at` from the late `session.start`, `main.started_at` from its first event, activity kept across `session.start` |
| `session-resume` | `session.end`, then `session.start` for resume and for compaction: first `started_at` kept, `ended_at` and `end_reason` reset, `cwd` and `permission_mode` only when non-empty, `root` kept from the first start (`/work/demo` while `cwd` moves to `/work/demo/web`), latest `harness_version`, `main` reopened; tool-name fallback for activity |
| `agent-lifecycle` | an agent first seen by a non-lifecycle event stays `queued`; respawn (`runs` 2, `started_at` reset, `ended_at` cleared); `exit` `completed`, `failed`, absent, and `Error` (case-sensitive: `done`); `agent.stop` clears activity, `agent.spawn` clears activity; stop of an agent never spawned; `session.end` keeps a failed `main` failed and leaves a running sub-agent running |
| `tool-activity-order` | one agent per activity rule: older parallel call ending first, an older call failing after a newer started, newest ending first, pre without `call_id`, end without `call_id`, another agent's end with the same `call_id`; exact key lookup (`Summary`), non-string `summary`, duplicate keys (last wins), a payload that is not an object; agent first seen by `tool.post` |
| `approval-lifecycle` | two pending requests on one agent (blocked until both resolve, tool events while blocked keep it blocked); decisions for unknown ids; `expired` and `released` outcomes; a request without `request_id` (keyed by event id, here a `Write` with a `summary`); the repeat of `req-3` carries another `summary`, which is ignored with the rest; a `request_id` repeated while pending is ignored (the first request, its command and `requested_at` stay); agent stopped while blocked stays `done`; a hold with no decision (server restart mid-hold) stays `pending`/`blocked` |
| `approval-blocked-respawn` | FR-34 `blocked` survives every "alive again" event while a request is pending: a late `session.start` (compact, then resume as the last event) keeps `main` `blocked`; a stop and respawn with a pending request leaves the sub-agent `blocked`, as do its tool events; control: a respawn after the request resolved is `running` |
| `message-truncation` | 5,000 ASCII (cut), exactly 2,000 (kept), 2,001 (cut), 2,000 CJK code points (6,000 bytes, kept), 1,999 + two emoji (cut after one emoji, so 2,001 UTF-16 units), a combining mark counted on its own, no text, non-string text, `</script>` and U+2028 kept verbatim; `via` on `msg.relay`; all six `msg.*` kinds |
| `common-fields` | a log whose first event is not `session.start`; change `order` 0, 1, 2; latest non-empty `change_id` and identity fields win; message `change_id` from the event, not the agent; an unknown kind and a `note` on a known agent (no identity, change, or version change); kinds with no rule yet (`task.*`) touch only the common fields; a `worktree.create` with `path` and `branch` sets `a1`'s worktree (explicit); an `agent.pause` on the running `a1` sets `paused: true`; a `usage.tokens` sets `a1`'s meter; one `change.sync` (`completedTasks` 3, `totalTasks` 5) sets the counts of `add-auth`; a `steer.queued` on `main` adds one queued note |
| `reconcile-basic` | `change.sync` as the OpenSpec poller writes it (`add-openspec-reconciler`): a session-level `openspec` status (available, then unavailable with a reason and a version notice, then available again); a change reported blocked, then planning done with apply `running` (3 of 8), then apply `done`, then archived (`archived: true`, `archive` stage `done`); a `queued` apply that does not lower a `running` one, and a `blocked` one that does replace it; each per-change sync carries the CLI's `status` word (`no-tasks`, `in-progress`, `complete`) beside the counts |
| `reconcile-hazards` | `change.sync` members the projector must ignore or read exactly: `openspec` that is not an object (ignored), a non-string `reason`, a 300-character `version` (cut to 256); `completedTasks` and `totalTasks` that are strings, fractional, negative, or above 1,000,000 (ignored), `3.0` and `1e1` (read as 3 and 10); duplicate keys (last wins); a `stages` that is an array, and one with unknown ids, unknown statuses, non-string values, `__proto__` and `constructor`; `explore` and `verify` accepted; `archived` that is not a boolean (ignored); `archived: false` after `true` keeps the `archive` stage; `completedTasks`, `totalTasks` and `archived` all `null` after valid values (ignored, the change keeps 3 of 8 and archived); a payload that is `{}`, an array, or `null`; `status` (FR-74): a string sets it, a number, `null` and an array leave it, a 300-character word is cut to 256, a duplicate key takes the last, `""` clears it, and a word the board does not know is kept as it came |
| `reconcile-precedence` | `stage.enter` / `stage.exit` (inferred from skills and `openspec` commands, `add-stage-detection`) against `change.sync` (the CLI): inference sets an unset, `queued` or `running` stage; a stage `done`, `blocked` or `failed` is never replaced by inference, only by a later `change.sync`; `queued` from the CLI does not lower an inferred `running`, `done` replaces it; an inferred `archive` exit then the CLI's; stage events with no `change_id` or no `stage` change nothing (unknown stage ids and statuses are covered by `TestStageEventsIgnoredWhenInvalid`, since a golden log holds only valid events); a change first seen by a stage event is created |
| `message-ring-overflow` | **generated** (`ringEvents` in `internal/project/generated_test.go`): 1,234 messages over all six kinds, two agents, tool calls in between, a 2,500-code-point message that is cut and then dropped by the ring, a 2,001 one that is kept cut, and a final unknown-kind event; only the newest 1,000 messages remain, oldest first |
| `request-id-reuse` | **generated** (`internal/project/generated_limits_test.go`, as are the five below): a `request_id` shared by two agents while pending (the repeat is ignored, the first tool and command stay, neither agent is left `blocked`); a repeat by the same agent while pending; a second decision (ignored, first wins); a repeat after resolution by another agent and by the same agent (each a new request); every `summary` follows its request, so a repeat's is ignored; an unknown outcome (`Allow please`, kept as text) |
| `parity-hazards` | TypeScript hazards: lone UTF-16 surrogates in `summary`, request `summary`, `command` and message text (read as U+FFFD, including a cut that ends on one); agent, change, request, call, `from` and `via` ids named after `Object.prototype` members (`__proto__`, `constructor`, `hasOwnProperty`, `toString`, `valueOf`); a `__proto__` payload key that must not be read through |
| `field-limits` | every projected string over its limit: content cut to 2,000 code points (`cwd`, `summary` → `activity`, request `summary`, `tool`, `command`, text), identifiers to 256 (`harness_version`, `model`, `type`, `permission_mode`, `end_reason`, `call_id`, `request_id`, `outcome`, `by`, `from`, `to`, `via`); a decision and a tool end whose ids match only after the cut |
| `cap-agents` | 515 sub-agent spawns before `main` is seen: 512 kept, then a late `session.start` still admits `main` (513 agents); a tool event and a request from agents beyond the cap (`dropped.agents` 5; the request is kept with `agent_id: ""`) |
| `cap-changes` | 258 changes: 256 kept; events naming a change beyond the cap leave an assigned agent on its change, a new agent Unassigned, and messages and requests without a change (`dropped.changes` 6) |
| `steering-notes` | **generated** (`internal/project/generated_steer_test.go`, as is `cap-notes`): notes queued, delivered at `tool.pre` and `tool.post`, delivered as a block at `agent.stop` (the stopped agent is `running` again with `ended_at` `null`, then stops `done`), withdrawn, expired at `agent.stop` and at `session.end`; events that change nothing: a second transition of a note, a repeated `note_id` (first text wins), a missing or non-string `note_id`, another agent's note, an unknown note; a capture-off note (`text_hash`/`text_len`, so `text` is `""`) and a text cut to 2,000 code points |
| `steering-pause` | **generated** (`internal/project/generated_pause_test.go`): a user pause and resume of `a1` with a note queued meanwhile (still `queued` after the paused `tool.pre`, delivered after the resume); a pause of `b1` lifted by `agent.resume` `expired`, then a resume of an agent not paused (nothing); pauses of `main` and `c1` lifted by `session.end` (a sub-agent too); a pause of `a1` lifted by its `agent.stop`; pauses that change nothing (an agent that has stopped, a session that has ended); after a resumed `session.start`, `b1` paused in the final state |
| `cap-notes` | 20 notes on one agent, two delivered and one withdrawn; the next three notes each remove the oldest note that is no longer queued; then all 20 are queued and two more are refused (`dropped.notes` 2); a delivery of a refused note changes nothing |
| `cap-requests` | 258 pending on one agent (256 kept), one more from another agent (refused, not `blocked`; `dropped.requests` 3); 1,056 resolved, so the 56 oldest by `decided_at` are removed, with a tie at the boundary broken by the smaller id (`p-0200` removed, `p-0201` kept); a last pending request leaves its agent `blocked` |
| `fanout-2` | **generated** (`TestCorrelationFanOut` in `internal/api/correlation_fanout_test.go`, as are the six below, from recorded Claude Code 2.1.332 payloads through the `claudecode` adapter and `internal/enrich/correlate`; `testdata/correlate/<name>.tree.json` holds the true tree): two parallel foreground spawns; `agent.spawn` carrying `parent_id`/`parent_source` (`inferred`), then `msg.brief` and `msg.report` (enricher-derived, `raw_ref` `event:<id>`) whose agent is the child with `parent_source` `explicit`, so the latest link wins |
| `fanout-6` | six foreground spawns of three types, starts interleaved; same-type briefs swapped by type order while every parent stays `main` |
| `fanout-20` | twenty spawns of five types, five of them background (`async_launched`, report from a `task_notification` note), capture off (messages carry `text_hash`/`text_len`, no `text`); two agents get a second brief when the background result names the call they really came from |
| `fanout-nested` | main → lead (background) → worker, reviewer; worker → helper; a main worker started out of order: two agents linked to the wrong parent at `agent.spawn` (`inferred`), corrected by the results (`explicit`); a brief from `main` to an agent whose final parent is the lead |
| `fanout-interleaved` | starts interleaved with tool calls, a background result before its agent's start (spawn already `explicit`) |
| `correlate-messages` | `msg.relay` with `via`; `msg.followup` for runs 2 and 3 of one role (three agents, `runs` 1 each); `msg.error` from a failed spawn call with no child (agent `main`, no `from`); a background agent resumed under its id (`msg.resume`, `runs` 2, a second report); a `killed` notification (`msg.error`, the agent stays `running`: no stop arrives) |
| `correlate-unmatched` | an agent no spawn call explains (`main`, `unknown`); an untyped spawn call matched to a `general-purpose` start; a call that never starts (`note` `spawn_unmatched` after 60 s) |
| `run-groups` | run grouping (FR-32): three sequential `reviewer` runs for one change under `main` (one group, `runs` 3, `latest` the third); same type for another change and under another parent (own groups); two workers grouped, then the first one's link corrected (it leaves, the group takes the second worker's id, the first starts its own group); a resume under the same id (group `runs` 2); a later `change_id` moving an agent (its old group is removed, the new one takes its id); an agent with no type until a later event names one; an agent with no parent (no group); an unknown kind and a `note` naming another parent (no move) |
| `run-groups-members` | run-group recount rules that only show in the final state when each has its own group (FR-32): two `tester` runs started in the same millisecond (`latest` the later member); a resume of the earlier `worker` run after a later one started (`latest` moves back to it, `runs` 3); a `builder` resume in the same millisecond as the other run's start (tie: `latest` stays the later member, not the resumed one); the latest of three `reviewer` runs, not the first, corrected to another parent (the group keeps its id, `runs` 2, `latest` recounted to the second run) and joining that parent's existing `reviewer` group |
| `approval-broker` | **generated** (`TestApprovalGolden` in `internal/api/approval_golden_test.go`, add-approval-broker, from the recorded Claude Code 2.1.332 `PermissionRequest` through the `claudecode` adapter and the real `internal/approval` broker; regenerate with `go test ./internal/api -run TestApprovalGolden -update-approval`): the broker's `approval.decision` events for each path, payload `request_id`, `outcome`, `by`, `duration_ms`: approved by `user` after 8 s (`duration_ms` 8000), denied by `user`, `expired` by `timeout` (120000), `released` by `viewer_left`, by `no_viewer` (same millisecond as its request, the next id), and by `shutdown`; requests from two sub-agents and `main`, capture off (`command_hash`/`input_hash` only); every agent `blocked` during its hold and live after |
| `context-meter` | `usage.tokens` (FR-50, FR-51, FR-52, `add-context-meter`): peak and window set; no `window` (unknown model) gives `context_window` 0; a zero, string, fractional, negative, above 2^53 - 1, or wrong-case `peak_context_tokens` changes nothing; `3000.0` and `2e5` are whole numbers; `unavailable: true` hides the meter (both 0), the string `"true"` does not; a lower later peak replaces the higher one (latest wins); a window of `-5` reads as 0; a payload that is not an object; duplicate keys (last wins); a reading after `agent.stop` still applies; an agent first seen by `usage.tokens` stays `queued`; 2^53 - 1 kept. A later reading for `a1` or `main` overwrites most of those, so each rule also has an agent whose last event it is (the expected state can only show the last one): `r-rejects` (100 / 200,000, then a zero, `"7"`, `2500.5`, `-3`, 2^53, wrong-case, `true`, `[7]` or `null` peak, a non-object payload, and no peak, each with `window` 1: stays 100 / 200,000), `r-whole` (`3000.0` / `2e5` after 100 / 1,000), `r-lower` (9,000 then 8,000: 8,000), `r-nowindow` (no `window`: 0), `r-negwindow` (`-5`: 0), `r-hide` (`unavailable: true`: 0 / 0), `r-hide-numbers` (`unavailable: true` with numbers in the same event: 0 / 0), `r-flag-one` (`unavailable: 1` is not the flag: 110 / 200,000) |
| `agent-models` | **hand-written** (`show-agent-models`, FR-30, FR-50, NFR-07, ADR-076): an agent's `model` is the latest non-empty `agent.model`; `main` named Opus by `session.start` and its first `usage.tokens`, then Sonnet by a reading with the same peak (a `/model` switch); `a1` spawned with no model and named Sonnet by its reading, kept through an `unavailable` reading (which names no model), its `agent.stop`, and a respawn (`runs` 2, meter hidden); `a2`'s only reading has numbers and no `agent.model`, as logged before models were reported (model stays `""`); `a3`, same type as `a1` (same run group, `runs` 3), named Haiku by its reading, so each member keeps its own model; a model on an unknown kind (`model.switch`) and on `change.sync` is not applied; `user_prompt` and `turn_end` notes naming `transcript_path` move only the cursor. `TestAgentModelsGolden_FR30` pins these cases, and `TestGoldenAgentModelIsLatestNamed_FR30` checks the model rule against every committed state |
| `workflow-one-run` | **generated** (`TestWorkflowGoldens` in `internal/api/workflow_golden_test.go`, as are the four below, from the recorded Claude Code 2.1.332 workflow payloads of `spike-workflow-hooks` through the `claudecode` adapter and `internal/enrich/correlate`; regenerate with `go test ./internal/api -run TestWorkflowGoldens -update-workflow`; add-workflow-runs, FR-36, FR-37): a `Workflow` launch (`workflow.run` `launched`), three workflow agents linked `inferred` at `agent.spawn` (one run in flight) and `explicit` at `agent.stop` (the run in the transcript path), the `completed` notification (derived `workflow.run` `done`, `ended_at` set), capture on |
| `workflow-failed-run` | a launch whose result has an `error` (`failed` at once, `ended_at` = launch, no members); a second run whose agent stops, then the main `turn_end` no longer lists it (`unknown`), then its `failed` notification (`failed`); capture off (`error_hash` only, so `error` stays `""`) |
| `workflow-two-runs` | two runs in flight: two agents start with no link, each linked `explicit` at its stop to its own run; both `completed` |
| `workflow-beside-agent` | a run in flight and a foreground `Agent` call: the `general-purpose` agent takes the `Agent` call's parent and no run link; the workflow agent is linked `inferred`; the session ends with the run still listed (`unknown`) |
| `workflow-no-end-signal` | one run, one agent linked `inferred`, `session.end` with no end signal: `unknown`, `ended_at` `null` |
| `worktree-six` | **generated** (`internal/project/generated_worktree_test.go`, add-worktree-labels, FR-75): six sub-agents in six worktrees under `.claude/worktrees/agent-<id>` (the shape recorded on Claude Code 2.1.334), each labelled from the `cwd` of its `agent.spawn` (`inferred`, no branch); three stop; `main` stays in the root with no label |
| `worktree-rules` | **generated** (same file): `cwd` before `session.start` ignored; `.worktrees/<name>`, a subdirectory of it (same worktree), a plain subdirectory of the root and the root (clear); a sibling `/work/demo-wt/…` outside the root; explicit `worktree.create` with a branch holding markup kept over later `cwd` values and replaced by a later create, which is kept over a `cwd` outside the root and one below `.worktrees/` at the end of the log; removal by another agent by path, then the same `cwd` (stays removed); explicit without a branch removed with no path; a create with no path (nothing); a removed worktree replaced by a new `cwd` (not removed); a removal of a path no agent has; `.claude/worktrees` with no name (clears); root drift: a compaction `session.start` with a subdirectory `cwd` (`session.cwd` moves, `session.root` stays `/work/demo`), then agents in the root and in a plain subdirectory (no label) and in a subdirectory of a worktree (that worktree); `main` enters a worktree, a compaction `session.start` there, `main` keeps its label inside it and loses it after leaving |
| `files-touched` | **generated** (`internal/project/generated_files_test.go`, crew-card-liveliness, FR-30, ADR-077; `TestFilesTouchedGolden_FR30` pins every agent's `files`): `main` writes a planning file; `w1` writes `/r/a.go`, `/r/b.go`, `/r/a.go` (two entries, first write first), a failed write (`tool.pre` then `tool.fail`) and a write still pending at the end add nothing, a `Bash` call adds nothing, `NotebookEdit` and `MultiEdit` writes count (the rule reads `file`, never a tool name), and the list is kept across `agent.stop` and a resume (`runs` 2); `w2` with capture off (`file_hash` only; the same file twice is one entry); `w3` reads `file` before `file_hash`, falls back to `file_hash` for an empty, number or `null` `file`, ignores a non-string `file_hash`, `File` and `FILE` keys, payloads that are an array or a string, and a `__proto__` payload key, and takes the last of duplicate keys; `w4` holds `__proto__`, `constructor`, `hasOwnProperty` and `toString` as paths, one entry for `\ud800\ud800` and `\udc00\udc00` (both U+FFFD U+FFFD), two for composed and decomposed `é`, one for two 300-code-point emoji paths that share their first 256 code points, and a cut that ends on a U+FFFD; `w5`, first seen by `tool.post`, writes 70 distinct files and keeps the first 64 (`dropped` stays 0) |
| `demo` | **generated** (`TestDemoSession` in `internal/api/demo_session_test.go`), the bundled demo session that `specwave demo` serves (FR-73; `internal/demo` embeds a copy, kept byte-identical by `TestEmbeddedLogEqualsGoldenLog`): change `add-dark-mode` from `explore` to an archived change, with an Explore agent, three apply agents spawned in parallel (`backend-engineer`, `frontend-engineer`, `test-engineer`), and a `docs-writer` briefed with a relay of the backend agent's report; the `test-engineer`'s permission request held by the approval broker and allowed by the user from the dashboard; `change.sync` from an OpenSpec 2.2.0 CLI that answers in the recorded shapes (planning artifacts, then tasks 0 to 10 of 10, then archived); `usage.tokens` for every agent. Made from the recorded Claude Code 2.1.332 payloads with synthetic content and every path under `/home/demo`, through the adapter, stage detector, correlator, OpenSpec poller, approval broker, and redactor, which masks nothing in it |
| `utf8-replacement` | **hand-written** (its log holds raw invalid UTF-8 bytes `0xFF` and `0x80`, so no Go generator writes it): payload strings read as U+FFFD for an invalid byte and for lone surrogate escapes (`summary`, request `summary`, `command`, `by`, message text, `from`, `via`); a `call_id` and a `request_id` that differ only in which lone surrogate they hold, which match after replacement (the activity is cleared, the request is resolved); a message cut at 2,000 code points right after a U+FFFD from an invalid byte; high-high-low and reversed pairs |

## Comparing

Compare **parsed JSON**, never bytes (the one exception is
`demo.expected.json`, above). `encoding/json` escapes `<`, `>` and
`&` inside strings (`\u003c`), event payloads are held in that canonical
form after `event.Decode`, and another writer may space or escape
differently. Parse both documents and compare values deeply.

## Updating

Run, from the repository root:

```bash
go test ./internal/project -run TestGoldenSessions -update
```

This rewrites every `<name>.state.json` from the current projector. Review the
diff by hand: the expected state is the contract, not a snapshot of whatever
the code does. CI runs without `-update`. Any change to the projection rules
updates both reducers and these files in the same change (ARCHITECTURE §12).

Generated logs (see the table) are rewritten from their generator first:

```bash
go test ./internal/project -run 'TestGeneratedSessionsUpToDate|TestGoldenSessions' -update
```

Without `-update`, `TestGeneratedSessionsUpToDate` fails when a generated log
differs from its generator, so edit the generator, never the log.

The correlation logs (`fanout-*`, `correlate-*`) come from recorded hook
payloads, the adapter, and the correlator, so their generator is in
`internal/api`, the only package that may import the adapter; without its flag
`TestCorrelationFanOut` fails when a log differs, and
`internal/enrich/correlate`'s `TestFanOutReplay` replays each log through the
correlator:

```bash
go test ./internal/api -run TestCorrelationFanOut -update-correlation
go test ./internal/project -run TestGoldenSessions -update
```

The demo (`demo.events.jsonl`, its embedded copy `internal/demo/demo.events.jsonl`,
`demo.expected.json`, and `raw/demo.hooks.jsonl`) is rewritten by its own
generator; without its flag `TestDemoSession` fails when any of the four
differs:

```bash
go test ./internal/api -run TestDemoSession -update-demo
```

To add a session, add `<name>.events.jsonl`, run the command above, and check
the new `<name>.state.json` event by event. A `.state.json` without a matching
log fails the test. Besides the exact match, every committed state is checked
against the requirements directly (`TestGoldenStateInvariants`: cursor, blocked
exactly while a request is pending, Unassigned or known change, message limits),
and removing unknown-kind and `note` lines from any log must change only the
cursor (`TestNFR07GoldenUnknownKindsOnlyMoveCursor`). The generated limit
sessions are checked the same way (`TestLimitGoldens`), and every log line must
already be in the form the server sends (`TestGoldenLogsAreCanonical`).

## Projection rules a port must match

`project.Apply` is the reference; these are the rules it implements.

**Shape.** Every field is always present. Strings default to `""`, numbers to
`0`, booleans to `false`, lists to `[]`, maps to `{}`, and times to `null`.
Times are UTC with exactly three fractional digits
(`2026-11-28T03:14:15.100Z`, what `Date.prototype.toISOString` writes);
sub-millisecond digits are dropped. A time whose UTC year is outside
0000–9999 is stored and written as `null`. `dropped` is
`{agents, changes, requests, notes, workflows}`, each a count of events (not of distinct
ids) whose new entry a cap refused. `openspec` is `{state, reason, version, notice}`, four
strings that stay `""` until a `change.sync` carries a status.

**Limits.** Strings are cut to a number of Unicode code points (see the
hazards below for how to count):

| Limit | Fields |
|---|---|
| 2,000 (content) | `session.cwd`, `session.root`, `agent.activity`, `request.tool`, `request.command`, `request.summary`, `message.text` (with `truncated`), note `text` (no flag) |
| 256 (identifiers) | `openspec.state`, `reason`, `version`, `notice` (payload `openspec.*`); the event's `id` (so `cursor` and `message.id`), `session_id`, `harness`, `harness_version`, `change_id`, `agent.id`, `type`, `model`, `parent_id`, `parent_source`; payload `permission_mode`, `reason` → `end_reason`, `call_id`, `request_id`, `outcome`, `by`, `from`, `to`, `via`, `note_id` |
| 2,000 (content, workflow) | payload `summary` → `workflows[*].summary`, `error` → `workflows[*].error` |
| 256 (identifiers, workflow) | payload `run_id`, `task_id`, `name`, `workflow_run_id` |
| 256 (identifiers, files) | payload `file`, else `file_hash` → each `agents[*].files` entry (two values equal after the cut are one entry) |

Envelope identifiers are cut before any rule runs, so the cut value is the map
key, and two ids equal after the cut are one entry. Payload identifiers are cut
when read, before they are compared or used as a key.

| Cap | Value | Beyond it |
|---|---|---|
| agents | 512 | a new `agent.id` creates no agent once 512 agents are held: `dropped.agents` + 1, and the event's rule runs with no agent. `main` (the orchestrator) counts toward the 512 when it arrives first (then 511 sub-agents fit), and is always admitted when it arrives after the cap is reached, so at most 513 agents |
| changes | 256 | a new `change_id` creates no change: `dropped.changes` + 1; no agent, message or request takes that change id |
| pending requests | 256 | `approval.request` adds nothing and blocks no one: `dropped.requests` + 1 |
| resolved requests | 1,000 | after a decision makes it 1,001, remove the resolved request with the oldest `decided_at` (a `null` `decided_at` is Go's zero time, year 1, so it sorts before every time except one in year 0000, which sorts before `null`), ties broken by the smaller id in code-point order (Go's byte order on UTF-8; in JavaScript compare `Array.from` code points, not `<`, which orders UTF-16 units); computed from the state alone, so a reducer resynchronised from `/v1/state` removes the same one |
| messages | 1,000 | drop the oldest (below); not counted in `dropped` |
| notes per agent | 20 | a new note first removes the agent's oldest note that is not `queued` (delivered, expired, or withdrawn); when all 20 are `queued`, the new note adds nothing: `dropped.notes` + 1 |
| workflow runs | 256 | a `workflow.run` naming a new `run_id` creates no run: `dropped.workflows` + 1; an existing run still updates |
| files per agent | 64 | a `tool.post` naming a new file adds nothing once the agent holds 64; not counted in `dropped` (the card reads a full list as "64+ files") |

**Every event.** The identifier limits above apply, and `ts` becomes its
stored form. `cursor` becomes the event's `id`. If the kind is not one of
the 31 v0 kinds, or is `note`, nothing else changes.

**Every other event** (before its kind rule):

- `session.id` and `session.harness` are set from the first event that has
  them; `session.harness_version` from the latest event that has one.
- A `change_id` creates `changes[change_id]` if absent, with `order` = the
  number of changes before it (0-based), `stages: {}`, unless the change cap
  is reached.
- An `agent.id` creates `agents[id]` if absent with `status: "queued"`,
  `notes: []`, `files: []`, `started_at` = event `ts`, unless the agent cap is reached.
  A note's events (`steer.*`) name the note's target agent, so a note is
  looked up only among that agent's `notes`, by exact `id`.
  Then `type`, `model`, `parent_id`, `parent_source` and `change_id` are each
  overwritten when the event's value is non-empty (latest non-empty wins);
  `change_id` only when that change is in `changes`. An agent without a change keeps
  `change_id: ""` (Unassigned, FR-33). An empty `agent.id` creates no agent.
  A `change.sync` is the OpenSpec poller's result, not agent activity: it takes
  only the session and change steps above and skips this one (no agent is
  created, no agent field changes), so `main` is not moved to the change
  synced last (FR-33). `stage.enter` / `stage.exit` are agent signals and do
  take it.

**Payload reading.** The payload is read as a JSON object with exact key
lookup. A field that is absent or not a JSON string reads as `""`. A payload
that is missing, not an object, or not valid JSON reads as empty. Apply never
fails. A *count* (`peak_context_tokens`, `window`) is a JSON number holding a
whole value from 1 to 2^53 - 1 (`1`, `1.0`, `1e0` alike); anything else reads
as 0. A *flag* (`unavailable`) is set only by the JSON literal `true`.

**Kind rules** (`agent` is the event's agent; skipped when there is none).
*live* means `blocked` when the agent has at least one `pending` request
(any `requests[*]` with its `agent_id` and `status: "pending"`), else
`running` (FR-34). No status rule ever sets `running` or `queued` over a
pending request. A request left pending by a server restart stays pending
until the approval broker logs its decision; the projector never times one
out:

| Kind | Rule |
|---|---|
| `session.start` | `cwd`, `permission_mode` set when non-empty; `root` = payload `cwd` while `root` is `""` (the first non-empty `cwd`, never changed after); `started_at` set only if `null`; `ended_at` → `null`, `end_reason` → `""`; agent → *live*, `ended_at` → `null` |
| `session.end` | `session.ended_at` = ts, `end_reason` = payload `reason`; every `workflows[*]` with `status: "running"` → `"unknown"` (no end signal; never `done` from time); agent → `done` unless `failed`, activity cleared, `ended_at` = ts; **every** agent of the session (not only the event's) → `paused: false` (the server drops the session's pauses here, add-soft-pause) |
| `agent.spawn` | *workflow link* (below); agent → *live*, `runs` + 1, `started_at` = ts, `ended_at` → `null`, activity cleared; then *worktree from cwd* (below) |
| `agent.stop` | *workflow link* (below); agent → `failed` if payload `exit` is exactly `"error"` or `"failed"`, else `done`; activity cleared; `ended_at` = ts; `paused: false`; then *worktree from cwd* (below) |
| `workflow.run` | `id` = payload `run_id` (identifier), `st` = payload `status`; when `id` is `""` or `st` is not one of `launched running done failed unknown`, nothing. If `workflows[id]` is absent: when 256 runs are held, nothing but `dropped.workflows` + 1; else create `{run_id: id, task_id: "", name: "", summary: "", status: "", error: "", agent_id: agent id or "", members: [], started_at: ts, ended_at: null}`. Then `task_id`, `name` (identifiers), `summary`, `error` (content) are each overwritten when the payload's value is non-empty. `status` = `running` for `launched` or `running` (and `ended_at` → `null`), `done` or `failed` (and `ended_at` = ts), or `unknown` (`ended_at` kept) |
| `tool.pre` | `activity` = payload `summary`, or `tool` when `summary` is `""`; `activity_call_id` = payload `call_id`; `queued` → *live*; then *worktree from cwd* (below) |
| `tool.post`, `tool.fail` | `tool.post` only: *files touched* (below); then, for both, clear `activity` and `activity_call_id` when the agent's `activity_call_id` is `""`, the payload `call_id` is `""`, or they are equal; `queued` → *live*; then *worktree from cwd* (below) |
| `approval.request` | `id` = payload `request_id`, or the event id when that is `""`. If `requests[id]` is **pending**, nothing (first wins: its tool, command, and summary never change, and the repeating agent is not blocked). If it is **resolved**, it is removed and the new request takes its place (whichever agent sends it). Then, if 256 requests are pending, nothing but `dropped.requests` + 1. Else `requests[id]` = `{status: "pending", agent_id: agent id or "", change_id: event change_id if in changes else "", tool, command, summary, requested_at: ts}` (`summary` is payload `summary` cut like `command`, `""` when absent; it carries the arguments of a tool with no `command`, such as Write or WebFetch, FR-63; with content capture off the adapter sets it to the tool name); agent → `blocked` |
| `approval.decision` | `requests[payload request_id]`; if absent or already resolved, nothing (first decision wins). Else `status: "resolved"`, `outcome` and `by` as text (an outcome is never interpreted: `"Allow please"` is not `allow`), `decided_at` = ts; apply the resolved-request cap; then, if `agents[request.agent_id]` is `blocked`, it → *live* (so it stays `blocked` while another request is pending) |
| `change.sync` | Each member is read from the payload only when valid; an absent or invalid member changes nothing. `openspec`: when a JSON object, replaces `openspec` with `{state, reason, version, notice}`, each a string cut to 256 code points (absent or non-string reads `""`); any other value is ignored. `completedTasks`, `totalTasks`: a JSON number (never `null`) that is an integer from 0 to 1,000,000 sets the change's `completed_tasks` / `total_tasks` (`typeof v === "number" && Number.isInteger(v) && v >= 0 && v <= 1000000`; `3.0` is 3). `stages`: when an object, for each of the eight stage ids (`explore propose specs design tasks apply verify archive`, looked up by name, never by iterating the payload) whose value is one of the five statuses, set `stages[id]`, except that `queued` never replaces `running`. `archived`: a JSON boolean (never `null`) sets `archived`; `true` also sets `stages.archive` to `done`, `false` leaves the stage. `status`: a JSON string (never `null`, a number, an array, an object, or a boolean) sets the change's `status`, cut to 256 code points (`""` is a string and clears it); anything else leaves it. It is the CLI's word from `openspec list --json` (`in-progress`, `no-tasks`, `complete`, ...), shown as text and used by the change board only as a tie-break; the projector never interprets it. The change members apply to the event's change; an event with no `change_id` takes only `openspec` |
| `stage.enter`, `stage.exit` | Inferred (the stage detector writes them from skills and `openspec` commands; the payload `source` is not read). Needs the event's `change_id` to be in `changes`, and `stage.id` one of the eight stage ids and `stage.status` one of the five statuses; otherwise nothing. Let `cur` = `stages[stage.id]` (absent reads `""`). Only when `cur` is `""`, `queued` or `running`: set `stages[stage.id]` = `stage.status`, except that `queued` does not replace `running`. A `done`, `blocked` or `failed` stage is never changed by these events, so no record of who set a status is kept and a state decoded from `/v1/state` folds like the live one |
| `steer.queued` | on the event's agent: if payload `note_id` is `""`, or the agent already has a note with that id, nothing (first wins). Else apply the notes cap, then append `{id: note_id, text, status: "queued", via: "", queued_at: ts, delivered_at: null}`; `text` is payload `text` cut to 2,000 code points (`""` when absent, as with capture off, which writes `text_hash` and `text_len` instead) |
| `steer.delivered` | the agent's note with payload `note_id`, only while it is `queued` (otherwise nothing: a note leaves `queued` once): `status: "delivered"`, `via` = payload `via`, `delivered_at` = ts. When `via` is exactly `"agent.stop"` (a block at the agent's stop sends it back to work), the agent → *live* and `ended_at` → `null`. Payload `to` (relay mode) is not projected |
| `steer.expired` | the agent's note with payload `note_id`, only while `queued`: `status: "expired"`, `via` = payload `via` (`agent.stop` or `session.end`; absent, so `""`, for a note found still queued when its session was reopened after a server restart) |
| `steer.withdrawn` | the agent's note with payload `note_id`, only while `queued`: `status: "withdrawn"` (`via` stays `""`) |
| `agent.pause` | `paused: true`, only when `session.ended_at` is `null` and the agent's status is `queued`, `running`, or `blocked` (after the common step, so an agent first seen here is `queued` and is paused); otherwise nothing. Payload `reason` is not projected |
| `agent.resume` | `paused: false`, whatever payload `reason` (`user` or `expired`) |
| `msg.brief`, `msg.report`, `msg.relay`, `msg.followup`, `msg.resume`, `msg.error` | append `{id, kind, from, to, via, change_id, text, truncated, ts}`; `kind` is the full event kind; `change_id` is the event's if that change is in `changes`, else `""`; `text` is cut to the first 2,000 **Unicode code points** (`Array.from(text)`, not `.length` or `.slice`, which count UTF-16 units) and `truncated` is `true` only when cut; keep the newest 1,000 messages, oldest first |
| `worktree.create` | `path` = payload `path` (content); when `path` is `""`, nothing. Else the agent's `worktree` = `path`, `branch` = payload `branch` (identifier, `""` when absent), `worktree_source` = `explicit`, `worktree_removed` = `false` (FR-75) |
| `worktree.remove` | `path` = payload `path` (content), or the agent's `worktree` when that is `""`; when still `""`, nothing. Else **every** agent whose `worktree` equals `path` → `worktree_removed: true`; `worktree`, `branch` and `worktree_source` stay (the card shows the word removed, FR-75) |
| `usage.tokens` | if payload `unavailable` is `true`: `peak_context` → 0, `context_window` → 0 (meter hidden, FR-52). Else, when the count `peak_context_tokens` is at least 1: `peak_context` = it, `context_window` = the count `window` (0 when absent or invalid: no denominator, FR-51); latest event wins. Else nothing |

All other v0 kinds get only the common rules until the change that owns them
adds a rule (tasks).

**Worktree from cwd (FR-75)**, inside the `agent.spawn`, `agent.stop`, `tool.pre`,
`tool.post` and `tool.fail` rules, with the agent: skipped when the agent's
`worktree_source` is `explicit`, when payload `cwd` (content) is `""`, or when
`session.root` (the root) is `""` (no `session.start` with a `cwd` yet). Else `wt` = the
worktree of `cwd` under the root, by string only (`/` and `\` both separate;
exact, case-sensitive comparison; no file system or git): `""` when `cwd`
equals the root; `cwd` itself when it is outside the root (it does not start
with the root followed by a separator, or with the root when the root ends in
one: `/repo-2` is outside `/repo`); inside the root, the prefix of `cwd` up to
and including the element after the first `.worktrees` element, or after the
first `.claude` element directly followed by `worktrees`, scanning from the
root down (`/repo/.worktrees/t3/web` → `/repo/.worktrees/t3`); `""` for any
other directory inside the root. Then: `wt` = `""` clears an `inferred`
worktree (`worktree`, `branch`, `worktree_source` → `""`, `worktree_removed`
→ `false`); `wt` equal to the agent's `worktree` changes nothing (a removed
worktree stays removed); any other `wt` sets `worktree` = `wt`, `branch` = `""`,
`worktree_source` = `inferred`, `worktree_removed` = `false`.

**Files touched (FR-30, ADR-077)**, inside the `tool.post` rule only, with
the agent (skipped when there is none): `f` = payload `file` (identifier, so
well formed and cut to 256 code points), or payload `file_hash` cut the same
way when `file` reads `""` (absent, empty, or not a string). When `f` is `""`,
when `files` already holds `f` (exact string, no case folding or Unicode
normalization), or when `files` holds 64 entries, nothing. Else append `f`.
`tool.pre` and `tool.fail` never add a file (a pending or failed write touched
none), no tool name is read (the adapter writes `file` only for file-writing
tools), and `agent.spawn`, `agent.stop` and `session.end` keep the list. A log
written before `file` existed folds to `files: []` for every agent (NFR-07).

**Workflow link (FR-37)**, inside the `agent.spawn` and `agent.stop` rules,
with the agent (skipped when there is none): `id` = payload
`workflow_run_id` (identifier), `link` = payload `workflow_link`. When
`workflows[id]` is absent, or `link` is not exactly `explicit` or
`inferred`, nothing. When the agent's `workflow_link` is `explicit` and
`link` is `inferred`, nothing (an explicit link is never replaced by an
inference). Otherwise, when the agent's `workflow_run` is not `id`: remove
the agent's id from `workflows[agent.workflow_run].members` if that run
exists (keeping order), and append it to `workflows[id].members` unless it
is already there. Then `workflow_run` = `id`, `workflow_link` = `link`. A
link naming a run that is not (yet) in `workflows` is never remembered.

**Run groups (FR-32)**, after the kind rule, for every known non-`note`
event that has an agent (the capped-out case has none). A run group is the
sub-agents with one key (`parent_id`, `type`, `change_id`); the dashboard
draws it as one card. `groups[id]` is
`{id, parent_id, type, change_id, agents, runs, latest}` and each agent's
`group` is its group's id, or `""`.

- An agent is *groupable* when its id is not `main` and its current
  `parent_id` and `type` are both non-empty. Its key is its current
  (`parent_id`, `type`, `change_id`), `change_id` `""` included.
- Its current group is `groups[agent.group]` when that exists and its
  `agents` lists the agent; otherwise it has none.
- If it is groupable and its current group has its key, it stays. On
  `agent.spawn` the group is recounted (below). Nothing else changes.
- Otherwise it leaves its current group, if any: remove it from `agents`;
  if `agents` is now empty, delete the group; else, if the group's id is no
  longer `agents[0]`, re-key the group under `agents[0]` (delete the old
  key, set `id`, and set every member's `group` to the new id); recount the
  group. Then the agent's `group` is `""`.
- Then, if it is groupable, it joins the group with its key (if several
  have it, which only a hand-built state allows, the smallest id in
  code-point order), or a new group with `id` = the agent's id, its key, and
  `agents: []`: append the agent's id to `agents`, set its `group`, recount.
- *Recount*: `runs` = the sum of the members' `runs`; `latest` = the member
  with the latest `started_at` (`null` first), a tie going to the member
  later in `agents`; members missing from `agents` are skipped. (The Go
  projector takes an O(1) path on `agent.spawn` when the new `started_at` is
  strictly later than `latest`'s; on any state the projector built, the
  result is the same.)

A group's `agents` keeps the order of joining, so its id is its oldest
remaining member. `groups` holds at most one entry per sub-agent, so the
agent cap bounds it. Parallel runs of one role share a group like
sequential ones; the card must show each member's status, not only
`latest`'s (`add-crew-canvas`).

## TypeScript parity hazards

Where JavaScript differs from Go by default. Each has a golden
(`parity-hazards`, `field-limits`, `message-truncation`, `context-meter`, `utf8-replacement`, `files-touched`).

- **Lone surrogates.** `encoding/json` reads an unpaired `\ud800`…`\udfff`
  escape (or a reversed pair) as U+FFFD; `JSON.parse` keeps the lone UTF-16
  unit. Make every payload string well formed before using it:
  `s.toWellFormed()` (ES2024), or
  `s.replace(/[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/g, "\uFFFD")`.
  Do it before cutting, so a cut can end on U+FFFD.
- **Invalid UTF-8.** A payload string may hold bytes that are not UTF-8 (the
  server forwards payloads as they were sent); Go replaces each invalid byte
  with U+FFFD, and a browser's UTF-8 decoder does the same for a single stray
  byte (`utf8-replacement`). They differ only for a truncated multi-byte
  sequence (Go writes one U+FFFD per byte, a browser one per maximal subpart),
  which no golden uses and the reducer cannot tell apart after decoding.
- **Counting.** Limits count code points: `Array.from(s).length` and
  `Array.from(s).slice(0, n).join("")`, never `.length` or `.slice`. The
  `join` also builds a new string; V8 can keep a substring's whole parent
  alive, and the projector copies every cut for the same reason (the parent
  can be a 1 MiB hook payload).
- **Envelope keys.** `event.Decode` matches top-level keys case-insensitively
  (`"Kind"` fills `kind`, last wins). The TypeScript reducer does not fold:
  it only reads events the server encoded (SSE, `/v1/state`, and the HTML
  export, which must inline events re-encoded through `event.Decode` and
  `MarshalJSON`, never the raw log), and every golden log is already in that
  form (`TestGoldenLogsAreCanonical`), so `JSON.parse` on each line is enough.
  Payload keys are exact in both languages.
- **Prototype keys.** Ids such as `__proto__`, `constructor` and
  `hasOwnProperty` are ordinary keys. Hold `agents`, `changes`, `groups`,
  `requests` and every lookup table in a `Map`, or in `Object.create(null)`
  objects with `Object.hasOwn`, never `{}` with `in` or `obj[id] ?? …`. Read payload fields
  with `Object.hasOwn(p, key) && typeof p[key] === "string"`, and never
  spread or `Object.assign` a payload: a `__proto__` key would become the
  prototype.
- **Files.** Hold an agent's `files` as an array and test membership with
  `includes` on the value after it is made well formed and cut, never as keys
  of a plain object (`__proto__` and `constructor` are paths). Well-form
  before comparing: `\ud800\ud800` and `\udc00\udc00` are one entry
  (U+FFFD U+FFFD in both languages). Cut by code points: two 300-code-point
  paths of emoji (two UTF-16 units each) that share their first 256 code
  points are one entry of 256 code points (509 UTF-16 units). Never normalize:
  composed and decomposed `é` are two entries. Agent `w4` in `files-touched`.
- **Counts.** Read a count with `typeof v === "number" &&
  Number.isSafeInteger(v) && v >= 1`, else 0; never `Number(v)` or
  `parseInt` (a string `"7"` is not a count, and `Number` would also read
  `true` as 1 and `[7]` as 7). `JSON.parse` turns `9007199254740992` into a
  number that is not a safe integer, so it reads as 0, as in Go. A flag is
  only `=== true`, never truthiness (`unavailable: 1` is not set). Agent
  `r-rejects` and `r-flag-one` in `context-meter`.
- **Times.** Compare stored times in whole milliseconds (`Date.parse`), as
  the resolved-request cap does; that is all the state keeps. A `null` time
  is Go's zero time (year 1), so it sorts before every real time except one in
  year 0000 (`0000-…`, which the projection keeps), which sorts before it. Read `null` as that instant. The
  instant `0001-01-01T00:00:00Z` is Go's zero time, so the projector stores it
  as `null`; `Date.parse` reads it as a real date, so map
  that exact instant to `null` too. Years outside 0000–9999 cannot occur in a
  log (RFC 3339 has four-digit years) but are `null` as well.
