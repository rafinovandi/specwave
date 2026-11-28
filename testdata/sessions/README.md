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

| Session | Covers |
|---|---|
| `single-agent` | orchestrator only; change association; activity set and cleared by call id; an unknown kind with an unknown agent, change, and top-level field (only `cursor` moves); a `note`; session end |
| `two-subagents-approval` | two sub-agents, one assigned to a change and one Unassigned; parallel tool calls on `main`; approvals allow, deny, and one still pending (`blocked`); `done` and `failed` stops; a brief cut to 2,000 code points that ends in emoji; text with `<`, `>` and `&` |
| `events-before-session-start` | the `specwave hook` forwarder's `session.start` logged after the first HTTP-hook events: session id and harness from the first event, `started_at` from the late `session.start`, `main.started_at` from its first event, activity kept across `session.start` |
| `session-resume` | `session.end`, then `session.start` for resume and for compaction: first `started_at` kept, `ended_at` and `end_reason` reset, `cwd` and `permission_mode` only when non-empty, latest `harness_version`, `main` reopened; tool-name fallback for activity |
| `agent-lifecycle` | an agent first seen by a non-lifecycle event stays `queued`; respawn (`runs` 2, `started_at` reset, `ended_at` cleared); `exit` `completed`, `failed`, absent, and `Error` (case-sensitive: `done`); `agent.stop` clears activity, `agent.spawn` clears activity; stop of an agent never spawned; `session.end` keeps a failed `main` failed and leaves a running sub-agent running |
| `tool-activity-order` | one agent per activity rule: older parallel call ending first, an older call failing after a newer started, newest ending first, pre without `call_id`, end without `call_id`, another agent's end with the same `call_id`; exact key lookup (`Summary`), non-string `summary`, duplicate keys (last wins), a payload that is not an object; agent first seen by `tool.post` |
| `approval-lifecycle` | two pending requests on one agent (blocked until both resolve, tool events while blocked keep it blocked); decisions for unknown ids; `expired` and `released` outcomes; a request without `request_id` (keyed by event id); a `request_id` repeated while pending is ignored (the first request, its command and `requested_at` stay); agent stopped while blocked stays `done`; a hold with no decision (server restart mid-hold) stays `pending`/`blocked` |
| `approval-blocked-respawn` | FR-34 `blocked` survives every "alive again" event while a request is pending: a late `session.start` (compact, then resume as the last event) keeps `main` `blocked`; a stop and respawn with a pending request leaves the sub-agent `blocked`, as do its tool events; control: a respawn after the request resolved is `running` |
| `message-truncation` | 5,000 ASCII (cut), exactly 2,000 (kept), 2,001 (cut), 2,000 CJK code points (6,000 bytes, kept), 1,999 + two emoji (cut after one emoji, so 2,001 UTF-16 units), a combining mark counted on its own, no text, non-string text, `</script>` and U+2028 kept verbatim; `via` on `msg.relay`; all six `msg.*` kinds |
| `common-fields` | a log whose first event is not `session.start`; change `order` 0, 1, 2; latest non-empty `change_id` and identity fields win; message `change_id` from the event, not the agent; an unknown kind and a `note` on a known agent (no identity, change, or version change); kinds with no rule yet (`stage.enter`, `worktree.create`, `steer.queued`, `agent.pause`, `change.sync`, `usage.tokens`, `task.*`) touch only the common fields |
| `message-ring-overflow` | **generated** (`ringEvents` in `internal/project/generated_test.go`): 1,234 messages over all six kinds, two agents, tool calls in between, a 2,500-code-point message that is cut and then dropped by the ring, a 2,001 one that is kept cut, and a final unknown-kind event; only the newest 1,000 messages remain, oldest first |
| `request-id-reuse` | **generated** (`internal/project/generated_limits_test.go`, as are the five below): a `request_id` shared by two agents while pending (the repeat is ignored, the first tool and command stay, neither agent is left `blocked`); a repeat by the same agent while pending; a second decision (ignored, first wins); a repeat after resolution by another agent and by the same agent (each a new request); an unknown outcome (`Allow please`, kept as text) |
| `parity-hazards` | TypeScript hazards: lone UTF-16 surrogates in `summary`, `command` and message text (read as U+FFFD, including a cut that ends on one); agent, change, request, call, `from` and `via` ids named after `Object.prototype` members (`__proto__`, `constructor`, `hasOwnProperty`, `toString`, `valueOf`); a `__proto__` payload key that must not be read through |
| `field-limits` | every projected string over its limit: content cut to 2,000 code points (`cwd`, `summary` → `activity`, `tool`, `command`, text), identifiers to 256 (`harness_version`, `model`, `type`, `permission_mode`, `end_reason`, `call_id`, `request_id`, `outcome`, `by`, `from`, `to`, `via`); a decision and a tool end whose ids match only after the cut |
| `cap-agents` | 515 sub-agent spawns before `main` is seen: 512 kept, then a late `session.start` still admits `main` (513 agents); a tool event and a request from agents beyond the cap (`dropped.agents` 5; the request is kept with `agent_id: ""`) |
| `cap-changes` | 258 changes: 256 kept; events naming a change beyond the cap leave an assigned agent on its change, a new agent Unassigned, and messages and requests without a change (`dropped.changes` 6) |
| `cap-requests` | 258 pending on one agent (256 kept), one more from another agent (refused, not `blocked`; `dropped.requests` 3); 1,056 resolved, so the 56 oldest by `decided_at` are removed, with a tie at the boundary broken by the smaller id (`p-0200` removed, `p-0201` kept); a last pending request leaves its agent `blocked` |

## Comparing

Compare **parsed JSON**, never bytes. `encoding/json` escapes `<`, `>` and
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
`{agents, changes, requests}`, each a count of events (not of distinct ids)
whose new entry a cap refused.

**Limits.** Strings are cut to a number of Unicode code points (see the
hazards below for how to count):

| Limit | Fields |
|---|---|
| 2,000 (content) | `session.cwd`, `agent.activity`, `request.tool`, `request.command`, `message.text` (with `truncated`) |
| 256 (identifiers) | the event's `id` (so `cursor` and `message.id`), `session_id`, `harness`, `harness_version`, `change_id`, `agent.id`, `type`, `model`, `parent_id`, `parent_source`; payload `permission_mode`, `reason` → `end_reason`, `call_id`, `request_id`, `outcome`, `by`, `from`, `to`, `via` |

Envelope identifiers are cut before any rule runs, so the cut value is the map
key, and two ids equal after the cut are one entry. Payload identifiers are cut
when read, before they are compared or used as a key.

| Cap | Value | Beyond it |
|---|---|---|
| agents | 512 | a new `agent.id` creates no agent: `dropped.agents` + 1, and the event's rule runs with no agent. `main` (the orchestrator) is always admitted, so at most 513 agents |
| changes | 256 | a new `change_id` creates no change: `dropped.changes` + 1; no agent, message or request takes that change id |
| pending requests | 256 | `approval.request` adds nothing and blocks no one: `dropped.requests` + 1 |
| resolved requests | 1,000 | after a decision makes it 1,001, remove the resolved request with the oldest `decided_at` (a `null` `decided_at` sorts before every time), ties broken by the smaller id in code-point order (Go's byte order on UTF-8; in JavaScript compare `Array.from` code points, not `<`, which orders UTF-16 units); computed from the state alone, so a reducer resynchronised from `/v1/state` removes the same one |
| messages | 1,000 | drop the oldest (below); not counted in `dropped` |
| notes per agent | set by `add-steering-queue` | **Requirement for `add-steering-queue`:** when it fills `agent.notes`, it must cap notes per agent (dropping the oldest delivered, expired, or withdrawn note first, and counting refusals in a new `dropped.notes`) and cut note `text` to 2,000 code points in the projection, even though the API already rejects longer notes. Until then `notes` is always `[]` |

**Every event.** The identifier limits above apply, and `ts` becomes its
stored form. `cursor` becomes the event's `id`. If the kind is not one of
the 30 v0 kinds, or is `note`, nothing else changes.

**Every other event** (before its kind rule):

- `session.id` and `session.harness` are set from the first event that has
  them; `session.harness_version` from the latest event that has one.
- A `change_id` creates `changes[change_id]` if absent, with `order` = the
  number of changes before it (0-based), `stages: {}`, unless the change cap
  is reached.
- An `agent.id` creates `agents[id]` if absent with `status: "queued"`,
  `notes: []`, `started_at` = event `ts`, unless the agent cap is reached.
  Then `type`, `model`, `parent_id`, `parent_source` and `change_id` are each
  overwritten when the event's value is non-empty (latest non-empty wins);
  `change_id` only when that change is in `changes`. An agent without a change keeps
  `change_id: ""` (Unassigned, FR-33). An empty `agent.id` creates no agent.

**Payload reading.** The payload is read as a JSON object with exact key
lookup. A field that is absent or not a JSON string reads as `""`. A payload
that is missing, not an object, or not valid JSON reads as empty. Apply never
fails.

**Kind rules** (`agent` is the event's agent; skipped when there is none).
*live* means `blocked` when the agent has at least one `pending` request
(any `requests[*]` with its `agent_id` and `status: "pending"`), else
`running` (FR-34). No status rule ever sets `running` or `queued` over a
pending request. A request left pending by a server restart stays pending
until the approval broker logs its decision; the projector never times one
out:

| Kind | Rule |
|---|---|
| `session.start` | `cwd`, `permission_mode` set when non-empty; `started_at` set only if `null`; `ended_at` → `null`, `end_reason` → `""`; agent → *live*, `ended_at` → `null` |
| `session.end` | `session.ended_at` = ts, `end_reason` = payload `reason`; agent → `done` unless `failed`, activity cleared, `ended_at` = ts |
| `agent.spawn` | agent → *live*, `runs` + 1, `started_at` = ts, `ended_at` → `null`, activity cleared |
| `agent.stop` | agent → `failed` if payload `exit` is exactly `"error"` or `"failed"`, else `done`; activity cleared; `ended_at` = ts |
| `tool.pre` | `activity` = payload `summary`, or `tool` when `summary` is `""`; `activity_call_id` = payload `call_id`; `queued` → *live* |
| `tool.post`, `tool.fail` | clear `activity` and `activity_call_id` when the agent's `activity_call_id` is `""`, the payload `call_id` is `""`, or they are equal; `queued` → *live* |
| `approval.request` | `id` = payload `request_id`, or the event id when that is `""`. If `requests[id]` is **pending**, nothing (first wins: its tool and command never change, and the repeating agent is not blocked). If it is **resolved**, it is removed and the new request takes its place (whichever agent sends it). Then, if 256 requests are pending, nothing but `dropped.requests` + 1. Else `requests[id]` = `{status: "pending", agent_id: agent id or "", change_id: event change_id if in changes else "", tool, command, requested_at: ts}`; agent → `blocked` |
| `approval.decision` | `requests[payload request_id]`; if absent or already resolved, nothing (first decision wins). Else `status: "resolved"`, `outcome` and `by` as text (an outcome is never interpreted: `"Allow please"` is not `allow`), `decided_at` = ts; apply the resolved-request cap; then, if `agents[request.agent_id]` is `blocked`, it → *live* (so it stays `blocked` while another request is pending) |
| `msg.brief`, `msg.report`, `msg.relay`, `msg.followup`, `msg.resume`, `msg.error` | append `{id, kind, from, to, via, change_id, text, truncated, ts}`; `kind` is the full event kind; `change_id` is the event's if that change is in `changes`, else `""`; `text` is cut to the first 2,000 **Unicode code points** (`Array.from(text)`, not `.length` or `.slice`, which count UTF-16 units) and `truncated` is `true` only when cut; keep the newest 1,000 messages, oldest first |

All other v0 kinds get only the common rules until the change that owns them
adds a rule (stage, change sync, steering, pause, worktree, usage, tasks).

## TypeScript parity hazards

Where JavaScript differs from Go by default. Each has a golden
(`parity-hazards`, `field-limits`, `message-truncation`).

- **Lone surrogates.** `encoding/json` reads an unpaired `\ud800`…`\udfff`
  escape (or a reversed pair) as U+FFFD; `JSON.parse` keeps the lone UTF-16
  unit. Make every payload string well formed before using it:
  `s.toWellFormed()` (ES2024), or
  `s.replace(/[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/g, "\uFFFD")`.
  Do it before cutting, so a cut can end on U+FFFD.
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
  `hasOwnProperty` are ordinary keys. Hold `agents`, `changes`, `requests` and
  every lookup table in a `Map`, or in `Object.create(null)` objects with
  `Object.hasOwn`, never `{}` with `in` or `obj[id] ?? …`. Read payload fields
  with `Object.hasOwn(p, key) && typeof p[key] === "string"`, and never
  spread or `Object.assign` a payload: a `__proto__` key would become the
  prototype.
- **Times.** Compare stored times in whole milliseconds (`Date.parse`), as
  the resolved-request cap does; that is all the state keeps, and `null`
  sorts first. The instant `0001-01-01T00:00:00Z` is Go's zero time, so the
  projector stores it as `null`; `Date.parse` reads it as a real date, so map
  that exact instant to `null` too. Years outside 0000–9999 cannot occur in a
  log (RFC 3339 has four-digit years) but are `null` as well.
