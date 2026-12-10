---
name: specwave-event-model
description: Specwave CrewEvent schema, event kinds, pipeline concurrency model, projection State, and the Go/TypeScript reducer-parity rule with golden sessions. Load when writing internal/event, store, project, hub, enrichers, the web store reducer, or golden test fixtures.
---

# Event model

Sources: `docs/ARCHITECTURE.md` §5 (schema), §6 (pipeline, projection), §9 (storage), §12 (frontend).

## CrewEvent

Fields: `v` (schema version `0`, additive changes do not bump), `id` (canonical upper-case ULID
from `event.NewID` at ingest, monotonic, total order per session, SSE id; the store seeds the
generator from the last logged id with `event.FloorID` / `(*Generator).Floor`, never backwards; a floor > 24 h ahead
returns `ErrFloorAhead`; ids saturate at the max ULID, never wrap),
`ts` (adapters truncate
to whole ms at ingest; Claude Code: ingest time), `harness`, `harness_version` (from `adapter.Meta`; Claude Code hook input
has none), `session_id`, `change_id`, `agent{id,type,
parent_id,parent_source,model}`, `kind`, `stage{id,status}` (both required when present),
`payload` (raw JSON), `raw_ref`, plus Go-only `Extra map[string]json.RawMessage` (`json:"-"`) for
unknown top-level fields. `agent.id == "main"` for the orchestrator. `parent_source` ∈
`explicit | inferred | unknown`. Stage ids `explore propose specs design tasks apply verify
archive`; statuses `queued running done blocked failed`. Identifiers `harness`, `session_id`,
`change_id`, `agent.id`, `agent.parent_id` must pass `event.ValidIdent`:
`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` (`MaxIdentLen` = 128), no `..` (they name paths and CLI args).

Kinds (31, `event.Kinds()`, `event.Known(k)`): `session.start/end`, `stage.enter/exit`,
`change.sync`, `agent.spawn/stop`, `msg.brief/report/relay/followup/resume/error`,
`tool.pre/post/fail`, `workflow.run` (`run_id` and `status` required: `launched|running|done|failed|unknown`; `task_id`, `call_id`, `name`, `summary`, `error`, `script_path`; ADR-059), `task.created/completed`, `approval.request/decision`,
`steer.queued/delivered/expired/withdrawn`, `agent.pause/resume`, `worktree.create/remove`,
`usage.tokens`, `note`. Adding a kind is additive (no `v` bump).

Payload keys are harness-neutral (ARCH §5 "Payload keys"): `tool`, `call_id`, `summary` (≤ 200
chars, tool name with capture off), `input`, `output`, `error`, `interrupted`, `duration_ms`,
`child_type`, `child_id`, `background`, `status`, `prompt`, `prompt_hash`, `prompt_len`,
`request_id` (= event id on `approval.request`; `approval.decision` adds `outcome` `allow`/`deny`/`expired`/`released`,
`by` `user`/`timeout`/`no_viewer`/`viewer_left`/`cancelled`/`shutdown`/`error`, `duration_ms`), `command`, `task_id`, `subject`, `text`, `exit`,
`resumed`, `background_count`, `workflow_task_ids`, `workflow_run_id`, `workflow_link` (`explicit|inferred`), `cwd`, `permission_mode`, `source`, `reason`, `transcript_path`,
`model`. Absent keys are omitted, never empty. With capture off every content key `K` (`input`,
`output`, `error`, `prompt`, `command`, `subject`, `text`, `args`, `raw`, `raw_text`, `file`) becomes
`K_hash` + `K_len` in the adapter; `prompt_hash`/`prompt_len` are always present. `note` payloads
always have `type`: `user_prompt` (the dashboard's command panel reads it as it passes, memory only, not projected; FR-45, ADR-079), `task_notification`, `skill`, `turn_end`, `notification`
(Claude Code events with no v0 kind, ADR-032), `version_warning`, `unmapped_skill` (stage detector), `unknown_event`,
`invalid_identifier`, `decode_error`, `invalid_event`, and from ingest `queue_full`
(`dropped`, `dropped_total`), `pipeline_error` (`stage`, `count`; one per stage per event or per open), `hook_oversize` (`limit`), `unknown_harness`
(`raw_len`), `response_rejected` (`event`, `responder`). `raw_ref` from the Claude Code adapter is
`hook:<event>#<16 hex of the body's HMAC>` (no `#…` without a key); the raw body is kept only in notes.

Compatibility (NFR-07, ARCH §5, ADR-020):
- `Decode` (readers): never rejects an unknown kind (consumers use `Known` to treat it as a
  `note`); keeps unknown top-level fields in `Extra`, re-encoded after the known fields sorted by
  key; payload fields survive as raw JSON; unknown fields nested in `agent`/`stage` are dropped.
  Missing `v` reads as `0`; any other `v` on valid JSON gives `ErrUnsupportedVersion` and a zero
  event; a corrupt line is a plain decode error whatever its `v`. Field names match
  case-insensitively (last wins). `Decode` never calls `Validate`. Callers cap line length first
  (store `MaxLineBytes`, 2 MiB: 1 MiB hook limit plus 1 MiB). `FuzzDecode` covers it.
- `Validate` (producers at ingest): `*ValidationError` listing every failing field by JSON path;
  rejects unknown kinds (send `note`, FR-13), non-canonical ids, identifiers failing
  `ValidIdent`, bad enums, invalid payload or `Extra` JSON, and `Extra` keys that case-fold to a
  known field.
- `payload` and `Extra` values are held compact and HTML-escaped (`json.Marshal` form);
  `MarshalJSON` always writes that form, whatever encoder calls it. Golden and fixture tests
  compare parsed JSON, never raw bytes.

Samples: `testdata/events/kinds.jsonl` (one per kind), `testdata/events/compat/` (old-writer,
new-writer, non-compact, `v1`). OTel GenAI mapping lives in `internal/event/otel.go` only.

## Pipeline

Handler (`internal/api`): decode → normalize → non-blocking submit to the bounded queue (4096,
`internal/pipeline`) → respond; the response is written before the append, so an acknowledged event
still queued at a process kill is lost (ADR-041, TRD FR-11 as amended 2026-11-30). One dispatcher
routes by `session_id` to one goroutine per session (inbox 1,024, at most 256 live, least recently
used closed and reopened with recovery): id order → enrich → redact → fit → append → project →
publish (store before projector), each stage under `recover`. Redaction is `redact.Redactor.Event`,
built once per store with the store's hash key (`pipeline.RedactFunc`), so the log and hub hold only
`[redacted]` (ADR-038). An id not greater than the last appended gets a fresh `event.NewID` before the enrichers run, so ids
increase in log order and a `trigger_id` an enricher copies stays valid; an event over the store's line limit is shrunk by `Fit`. The first event of
any kind starts a session (cold start), and the session's log is recovered into the projection
before its first new event; `serve` warms the latest session. `Append` writes the line to
the OS at once (a process crash loses nothing acknowledged); fsync is batched per session: durable
within 100 ms (adaptive timer armed at `FlushInterval − (overhead estimate + 10 ms)`) or at 256
pending events, never blocking `Append` (ADR-035). Hub client
buffer 256; a slow client is disconnected and resumes from the log with `Last-Event-ID` (`event: resync`
only past 10,000 events, an id not in the log, or a changed current session; an id not in the log that
is the pipeline's cursor of a memory-only session goes live without replay, as does a stream without
`Last-Event-ID` on a memory-only session whose log cannot be read; ADR-048). Full channel: still 200, count drop
in a `queue_full` `note` (one per session per second). I/O enrichers (transcript tailer, OpenSpec poller) run in own goroutines and emit
ordinary events back into the pipeline.

## Projection

ARCH §6 lists every type and JSON name. `State{session, changes, agents, groups, messages,
requests, workflows, cursor, dropped{agents,changes,requests,notes,workflows}, openspec{state,reason,version,notice}}`; also `Session`, `Change`, `Agent` (incl.
`activity_call_id`, `group`, `workflow_run`, `workflow_link`, `worktree`, `branch`, `worktree_source`, `worktree_removed`), `Group`, `WorkflowRun` `{run_id, task_id, name, summary, status, error, agent_id, members, started_at, ended_at}`, `Note`, `Message` (`truncated`), `Request` (`pending | resolved`), and an
unexported request index (never encoded, rebuilt by `Apply` after decode). API: `New()`,
`Apply(State, event.Event) State`, `Fold([]event.Event) State`, deep `Clone()`. `Apply` may mutate
its input: the caller owns it, and a snapshot (`/v1/state`) is a `Clone`.

- Pure: imports only `encoding/json`, `time`, `internal/event`, no dot/blank imports; no clock or
  timer (`time.Now`, `Since`, `Until`, `Sleep`, `After`, `Tick`, `NewTimer`, `NewTicker`,
  `AfterFunc`); no local time zone (`time.LoadLocation`, `LoadLocationFromTZData`, `time.Local`,
  any `.Local` selector: call, method value `t.Local`, method expression `time.Time.Local`); no id
  generator (`event.NewID`, `FloorID`, `NewGenerator`); no `go`, `select`, or channel types; times
  only from `event.ts` (`TestProjectorIsPure`, `TestPurityCheckerFindsViolations`;
  `internal/archtest` `EventOnly`).
- Bounds: code-point limits, content 2,000 (`cwd`, activity, `tool`, `command`, request `summary`, message text) and
  identifiers 256 (event ids, `type`, `model`, `parent_*`, `harness*`, `permission_mode`,
  `end_reason`, `call_id`, `request_id`, `outcome`, `by`, `from`, `to`, `via`, `openspec.*`); envelope ids cut
  before any rule (cut value is the key); a cut string is a copy, never sharing the input's
  memory (`TestCutFieldsDoNotRetainInput`). Caps `MaxAgents` 512 (`event.MainAgentID` always
  admitted beyond it, so at most 513), `MaxChanges` 256, `MaxPendingRequests` 256 (refusal →
  `dropped.*` + 1, counts events); resolved requests 1,000, evict oldest `decided_at` (`null`
  sorts first), tie → smaller id by code point. No field names a change not in `changes`.
- Dispatch: `cursor` = event id; unknown kind (`!event.Known`) and `note` stop there (NFR-07);
  else common step (first session id/harness, latest harness_version; change created with 0-based
  `order`; agent created `queued`, latest non-empty identity and `change_id` win, `""` = Unassigned; `change.sync` skips the agent part)
  then the kind's handler from a `map[event.Kind]handler` table.
- Status (FR-34): *live* = `blocked` while the agent has any pending request, else `running`; no
  timeout. `session.start`/`agent.spawn` → live; tool events on `queued` → live; accepted request →
  `blocked`; decision → live; `agent.stop` → `failed` iff `exit` is `"error"`/`"failed"`, else
  `done`; `session.end` → its agent `done` unless `failed`. `runs` counts `agent.spawn`.
- Pause (FR-6C, `add-soft-pause`): `agent.pause` → `paused: true` only for a live agent
  (`queued`/`running`/`blocked`) while `session.ended_at` is `null`; `agent.resume` (`reason`
  `user` or `expired`) → `false`; `agent.stop` → that agent `false`; `session.end` → **every**
  agent `false` (the server drops pauses there without an event; a restart logs `agent.resume`
  `expired` for a pause the reopened log shows, held as an owed resume and retried by the expiry
  sweep when the queue is full, once; an `agent.stop`/`session.end` the hook path queued first means
  none is sent or held, so no `agent.resume` follows an end; `fix-pause-resume-retry`).
- `change.sync` (`sync.go`): each member read only when valid. `openspec` object replaces
  `State.openspec` (four strings cut to 256; non-object ignored). `completedTasks`/`totalTasks`:
  JSON integer 0..1,000,000 (`3.0` is 3). `status`: only a JSON string, cut to 256, kept as `Change.status` (`""` until set). `stages`: the eight ids by name, five statuses, `queued`
  never replaces `running`. `archived` boolean; `true` also sets stage `archive` `done`. With no
  `change_id` only `openspec` applies. Precedence (orchestrator 2026-11-30): `stage.enter/exit`
  (inferred) replace a stage only while unset, `queued` or `running`; `done`, `blocked`, `failed`
  change only by a later `change.sync`. Needs a change already in `changes`; no source is stored.
- Requests: keyed by `request_id` (else event id). Repeat while pending → ignored (first wins,
  command never changes, repeater not blocked); repeat after resolution → replaces it, from any
  agent; first decision wins; `outcome` kept as text, never interpreted.
- Activity (FR-30): `tool.pre` `summary`, else `tool`, with `activity_call_id`; cleared by the end
  event with the same `call_id` (or none on either side).
- Files touched (FR-30, ADR-077): `tool.post` adds payload `file`, else `file_hash`, cut to 256 code
  points, to `agent.files` unless empty, already listed (exact string), or 64 are held; `tool.pre` and
  `tool.fail` add none; always `[]` when none. The adapter writes `file` only for file-writing tools,
  so the projector holds no tool names. TS hazards: a path of only surrogates (made well formed
  before the cut), a 300-code-point path (code-point cut, then membership), `__proto__` as a path
  (an array and exact-string membership, never an object or map keyed by the path).
- Messages (FR-44): ring 1,000, oldest first; text cut at 2,000 Unicode code points, `truncated:
  true` only when cut.
- Run groups (FR-32): after the kind rule, a sub-agent (not `main`) with `parent_id` and `type`
  sits in `groups[id]` `{id, parent_id, type, change_id, agents, runs, latest}` keyed by its
  current (`parent_id`, `type`, `change_id`); `agent.group` names it. A key change moves it
  (empty group deleted; a group whose first member left takes `agents[0]`'s id). `runs` = sum of
  members' `runs`, `latest` = latest `started_at` (tie → later member). Sequential runs of a
  role are new agent ids with `runs: 1` each; their group has `runs: 3`.
- Workflow runs (FR-36, FR-37, ADR-059): `workflow.run` creates or updates `workflows[run_id]` (cap
  `MaxWorkflows` 256, then `dropped.workflows` + 1); `launched`/`running` → `running`, `done`/`failed`
  set `ended_at`, `unknown` may later settle; `session.end` turns `running` into `unknown`, never `done`
  from time. `agent.spawn`/`agent.stop` with `workflow_run_id` + `workflow_link` add the agent to
  `members` (an `explicit` link is never replaced by `inferred`; an unknown run is ignored). The
  correlator's rule 6 gives `inferred` only with exactly one run in flight; the adapter gives
  `explicit` from the workflow transcript path. Members keep their FR-32 group.
- Worktrees (FR-75, `worktree.go`): `worktree.create` with `path` → agent `worktree`, `branch`,
  `worktree_source: explicit`, not removed; `worktree.remove` (payload `path`, else the agent's own)
  → every agent with that `worktree` gets `worktree_removed: true`, path and branch kept.
  `agent.spawn`/`agent.stop`/`tool.*` payload `cwd`, once `session.root` is set (first non-empty
  `session.start` `cwd`, never moved by a later resume or compaction start), for a
  non-explicit agent: outside the root → worktree = cwd; inside it only `…/.worktrees/<name>` or
  `…/.claude/worktrees/<name>` (prefix up to `<name>`); root or other subdir clears an inferred one;
  same worktree changes nothing (removed stays). Strings only, `/` and `\` separate. Inferred has
  no branch.
- Usage (FR-50, FR-52): `usage.tokens` with `unavailable: true` → `peak_context` and `context_window`
  0 (hidden); else count `peak_context_tokens` ≥ 1 → `peak_context` = it, `context_window` = count
  `window` (0 if absent or invalid); latest wins. A count is a JSON whole number 0 to 2^53 − 1.
  The meter also stamps the envelope `agent.model` on a reading with numbers (latest counted turn, ADR-076);
  `agent.model` follows the latest event that sets one, so no usage rule is needed for it.
- Payload: exact key, last duplicate wins, absent or non-string → `""`.
- JSON: every field always present (`""` `0` `false` `[]` `{}`); times UTC `…T03:14:15.100Z`
  (toISOString) or `null` (zero, or UTC year < 0 or > 9999).

## Parity rule

- `web/src/state/store.ts` applies events with the same rules as `project.Apply`.
- Golden set: `testdata/sessions/<name>.events.jsonl` + `<name>.state.json` (44 sessions;
  25 generated: `message-ring-overflow`, `request-id-reuse`, `parity-hazards`, `field-limits`,
  `cap-*`, `steering-notes`, `steering-pause`, `worktree-six`, `worktree-rules` in `internal/project`; `fanout-*`, `correlate-*`, `workflow-*` in `internal/api`, with
  `-update-correlation`; `reconcile-basic|hazards|precedence` cover `change.sync` and the stage
  events; `demo` is the bundled demo session that `specwave demo` serves (FR-73, ADR-064), generated by `TestDemoSession` with `-update-demo`, its golden is `demo.expected.json` compared byte for byte, and `raw/demo.hooks.jsonl` holds its hook payloads; `utf8-replacement` is hand-written, its log holds raw invalid UTF-8). `testdata/sessions/README.md` holds the rule table and the TypeScript parity hazards
  the port must match; it is the source of truth for `store.ts`.
- The TypeScript side is `web/src/state/parity.test.ts` (every golden: fold, one event at a time,
  restart from a mid-way snapshot, `hydrate` round trip); the Go side is `internal/project`'s
  `TestGoldenSessions`.
- Go test and TS test both fold the same events and compare to the same expected JSON, as parsed
  JSON, never bytes. TS hazards: make strings well formed (lone surrogates → U+FFFD) before
  cutting; count with `Array.from`, not `.length`/`.slice`; hold maps in `Map` or
  `Object.create(null)` + `Object.hasOwn` (`__proto__`, `constructor` are ids); never spread a
  payload; read a `null` time as Go's zero time (year 1, so a year-0000 time sorts before it); a
  payload byte that is not UTF-8 reads as U+FFFD (per byte in Go, per maximal subpart in a browser;
  only the single-byte case is in a golden, `utf8-replacement`).
- Canonical log: TS reads only server-encoded events (SSE, `/v1/state`, export). The HTML export
  inlines events re-encoded via `event.Decode` + `MarshalJSON`, never raw log lines
  (`TestGoldenLogsAreCanonical`).
- Regenerate: `go test ./internal/project -run 'TestGeneratedSessionsUpToDate|TestGoldenSessions'
  -update`, then review by hand; CI runs without `-update`.
- Any projection change updates both reducers and the golden files in the same change.

## Storage

`internal/store` (ARCH §9, ADR-035…037). `<store.dir>/sessions/<session_id>/events.jsonl`
(append-only, `O_APPEND`, one canonical object per line in one `write`) + `meta.json` (harness,
versions, first/last ts, count, last id: an unsynced cache rebuilt from the log; `List` reads it).
`store.dir` defaults to `./.specwave`; `run/` always stays in the project's `./.specwave/run/`. A
`store.dir` from the project file must resolve inside the project (symlinks resolved), else a warning
and `./.specwave`; user file, env, and flag values are used as given (ARCH §9, §11).
Session ids pass `ValidIdent`; a case-only variant of an open or existing session dir gives
`ErrCaseConflict`. `Append` errors: `ErrInvalidEvent` (wrong session or id), `ErrEventTooLarge`
(> `MaxLineBytes` = 2 MiB), `ErrDegraded`.
Recovery: `OpenSessionFunc` streams events to a callback in log order (production path; index of
40 bytes per event, bounded buffers, parallel decode); `OpenSession` collects them and is test-only
(`TestCollectingOpenSessionTestOnly_NFR02`). Torn tail truncated; over-long, corrupt, `v` ≠ 0,
foreign-session, and bad-id lines skipped, counted (`Recovery.Skipped`), kept in the file. Then
`event.FloorID` with the last id; `ErrFloorAhead` is logged and ignored. `ReadAfterFunc(session, id, fn)`
streams events after `id`, all when empty or unknown (FR-83); `ReadAfter` collects them; `Has(session, id)`
tells the stream an id is unknown. `meta.json` also caches `change_ids` (first-seen, at most 256) for `/v1/sessions`.
Retention at `store.Open`: last event older than 30 days (`meta.json` `last_ts`, else dir mtime)
is removed unless `store.keep: true`, decided under the store lock. Dirs `0700`, files `0600` (set exactly); symlinks,
foreign-owned, hard-linked, non-regular entries refused (`ErrUnsafePath`, `O_NOFOLLOW`).
Degraded: a failed open, write, or fsync sets `Degraded()`; `Append` then returns `ErrDegraded`
at once; the server keeps going in memory, banner on, export off, until restart. `/v1/sessions`
lists recorded sessions only (`{"sessions":[]}` for a store unusable since open).
`.specwave/run/server.json` holds pid, host, port,
`token_hash`, started_at, version (`0600`); `.specwave/run/token` holds this start's token for
`serve --open` (`0600`, removed on stop); `.specwave/run/serve.lock` (`0600`, empty, never removed) is the
OS lock that serializes starts of one project, so overlapping starts leave one server even on port 0 (a
file system without advisory locks starts unlocked, never fails). `store.capture_content: false` keeps only
hashes and lengths of prompts, tool I/O, and message bodies, applied in the adapter (ARCH §9). Every
`K_hash` is HMAC-SHA-256 under a per-store random key (`Options.HashKey`, created by
`serve` in `.specwave/run/hash_key`, `0600`, kept across restarts); no key or a key shorter than 32 bytes means no hash, never plain SHA-256. Capture on
caps each content value at 64 KiB encoded (`K_truncated` + `K_hash` + `K_len`), so lines stay under
the store's 2 MiB cap. `decode_error`: `raw_hash`/`raw_len` over the raw bytes; `raw_text` only with
capture on. Redaction adds payload `redacted` (masked span count, only when ≥ 1) and, on failure,
`redaction_failed: true` with content keys reduced to hash and length (`event.ContentKeys`,
`event.PayloadRedacted`, `event.PayloadRedactionFailed`; ARCH §5, §11).
