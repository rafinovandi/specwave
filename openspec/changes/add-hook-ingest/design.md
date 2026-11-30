# Design

## Context

ARCHITECTURE §6 fixes the pipeline and concurrency model. The adapter (`internal/adapter/claudecode`, §13), the event store (`internal/store`, §9), and the projector (`internal/project`, §6) are on main as libraries; nothing runs them. The request guard (`internal/api`, §8) is on main and already lists `POST /v1/hooks/{harness}` as public. The `specwave hook` forwarder (`internal/forward`, `cmd/specwave/hook.go`) is on main and already reads `approval.hold_seconds` from the project configuration for held events (holds of 121–140 s are honoured), so that follow-up needs no code here. Approvals (`add-approval-broker`) and steering (`add-steering-queue`) answer through this handler later; the SSE hub (`add-state-stream-api`) and the enrichers (`add-parent-correlation`, `add-stage-detection`, `add-context-meter`, `add-openspec-reconciler`) consume the pipeline in parallel changes. Secret redaction (`add-secret-redaction`) merged first (user decision 2026-11-28; main `7e4936b`), and this change wires it in.

Preflight corrections (2026-11-30), because main moved after these artifacts were written: the dependencies are archived; the store, hash key, version header, capture, truncation, cold-start, and test-flake follow-ups of the merged changes are folded in; the output guard uses the forwarder's contract check instead of a two-key blacklist; `PermissionRequest` without a decision answers an empty body (ARCHITECTURE §8); the non-loopback answer is `403`, the second named exception to always-2xx; the crash scenario is restated against the append (FR-11 amended by user decision 2026-11-30, option (a)).

## Goals / Non-Goals

**Goals:** fail-open handler, bounded queue, single writer per session, increasing ids in log order, publish and snapshot seams for SSE, enricher and submit seams, the redaction stage (`internal/redact` wired in), store wiring with recovery, hash key, harness version header, NFR-01 load test.

**Non-Goals:** SSE endpoints and the hub (`add-state-stream-api`), token auth (hooks carry none), permission holds, steering lookups, the redaction rules, any enricher.

## Decisions

- **Handler flow:** guard (Host → Origin, existing) → loopback peer check → read at most 1 MiB (+1 to detect more; a larger body is drained up to 16 MiB and discarded) → adapter `Normalize` with `Meta{Now, HarnessVersion: X-Specwave-Harness-Version}` → non-blocking `Submit` of each event → ask responders → write. `recover()` around the handler, the adapter, and each responder; any panic or adapter error answers the event's default answer (`{}`, or an empty body for `PermissionRequest`, so the terminal prompt appears) and records a `pipeline_error` note. Alternative: synchronous append before responding — puts redaction (about 10 ms for a 1 MiB event, ADR-038) and the disk write on the hook path, against NFR-01 and the redaction wiring rule. Consequence: see the FR-11 contradiction in the proposal.
- **New package `internal/pipeline`** rather than code in `internal/api`: it needs `event`, `store`, `project` but never `adapter`, so the dependency rule holds and the hub and enrichers can be tested against it without HTTP. `internal/api` composes it (`Ingest`).
- **One global bounded channel (4,096) feeding one dispatcher that fans out to per-session goroutines**, each with an inbox of 1,024. The dispatcher blocks on a slow session's inbox; the global queue absorbs that and drops past 4,096, so the handler never waits. Alternative: one channel per session at the handler — unbounded session count; non-blocking dispatch to inboxes — drops events while the global queue still has room.
- **Live sessions capped at 256, least recently used closed.** The dispatcher closes the victim's inbox and waits until it has drained and closed its log before starting the new session (stage 5: without the wait, 4,000 session ids held 3,206 files open), so goroutines and file descriptors stay at most 256 against a flood of session ids; the victim reopens with recovery on its next event.
- **Recovery and cold start:** a session goroutine first calls `store.OpenSessionFunc` with `project.Apply` as the callback, then processes events; any event kind may be first. `serve` warms the most recently active session (`store.List`, latest `last_ts`) so it is in memory at start. A store error leaves the session in memory (degraded store, refused id such as a Windows device name).
- **Id order:** two hooks of one session can be normalized concurrently and enqueued in the other order, so a session goroutine gives an event whose id is not greater than the last one it appended a fresh `event.NewID()` (larger, by the monotonic generator). Log order, projection cursor, and SSE ids then agree, which `ReadAfter` and the SSE resume rely on. A payload `request_id` keeps the birth id. Alternative: assign ids at enqueue under a lock — the adapter assigns ids, and `approval.request` uses its id as `request_id` before the event is queued.
- **Stage order in the session goroutine:** enrich (per-session instances from factories, so their state needs no locks) → redact → id order → `Fit` → `store.Append` → `project.Apply` → `Publisher.Publish(e, line)`. Store before projector (ARCHITECTURE §6). With a degraded store the event is still projected and published (memory mode, §15); an event the store refuses for another reason is not projected, so replay never differs from the live view.
- **Redaction stage:** `pipeline.RedactFunc func(event.Event) (event.Event, failed bool)`, the shape of `redact.Redactor.Event` with `Result.Failed`, so `internal/pipeline` keeps importing only `event`, `store`, and `project`. `internal/api.redactorFor(key)` builds one `redact.Redactor` per store with the store's hash key (safe for concurrent use by every session goroutine). Failures are counted (`Stats.RedactionFailed`); the redactor's fail-closed event is stored. If no stage is present (a guard; the built-in build always has one), capture is forced off with one warning, so capture-on content never reaches the log unmasked. Alternative: call `internal/redact` from `internal/pipeline` directly — ties the pipeline to one redactor and makes the stage untestable with a stand-in.
- **`Fit` before append:** adapters cap content at 64 KiB, but an enricher or a later producer could exceed the store's 2 MiB line (JSON escaping grows `<` six times). `Fit` replaces payload values over 4 KiB, largest first, with `K_truncated: true` until the line fits, then drops `Extra`, then reduces the payload to `{"truncated": true}` (keeping a note's `type`). The marshalled line is the one published.
- **Drop accounting:** `Submit` on a full queue counts per session (map capped at 1,024 keys, the rest under `unknown`); the dispatcher records one `queue_full` note per session per second with `dropped` (since the last note) and `dropped_total`, routed straight to the session so it is never dropped itself.
- **Project-file `store.dir` is confined (stage 5, SEC-05):** a `store.dir` whose origin is the project file is used only when its symlink-resolved path (symlinks in the longest existing prefix resolved, a dangling one refused) is strictly inside the resolved project directory; otherwise `serve` logs one warning and uses `./.specwave`. User, environment, and flag values are used as given. The store also tightens only directories it created plus `sessions/` and session directories, and retention removes only directories holding this store's `events.jsonl` (regular, owned, one link) or a `meta.json` naming the directory. Alternative: refuse to start on such a value — a cloned repository would then disable Specwave for the session instead of only losing its setting.
- **Stage panics are noted without re-entering the failing stage (stage 5):** every recovered panic (enrich, the enricher factory, redact, append, project, publish) is recorded in a `pipeline_error` note naming the stage, at most one per stage per event or per open with a `count` (stage 5 re-gate: one note per recovered line made each open append a batch the next open recovered again), committed after the event (or after open) by a path that skips the failing stage and never redacts or enriches (the note holds only a stage name); a panic while a note is committed is counted and logged only, so a stage that fails on every event gives one note per event and cannot recurse.
- **Eviction waits for the victim (stage 5):** the dispatcher closes the least recently used session's inbox and waits until it has drained and closed its log before starting the new one, so live session goroutines and open logs never exceed `MaxSessions` (`Stats.PeakSessions`). `Submit` never waits; the global queue absorbs the pause and drops past its capacity.
- **Foreign session directories (stage 5 re-gate; partial, user decision 2026-11-30):** `store` refuses to open an existing, non-empty session directory that holds neither `events.jsonl` nor `meta.json` (`ErrNotSessionDir`, the store not degraded; the session runs in memory with one warning), and `List`, hence `serve`'s warm-up, skips it. A directory that holds a file of either name is adopted whatever its owner or content, and retention removes an adopted directory with `os.RemoveAll` after 30 idle days only when its `events.jsonl` is a regular, single-link file owned by this user (`internal/store/safefs.go:33` `checkEntry`) or its `meta.json` names the session. That is reachable only through a user-chosen `store.dir` (environment, user file, or flag) whose `sessions/` another tool also uses, or through a race; project-file values are confined to the project. Follow-up, not in this change (security recommendation, not required): adopt and list only directories whose entries are all store-owned names, require an existing `meta.json` to decode as this store's meta with a matching `session_id` and an existing `events.jsonl` to start with a CrewEvent of this session, and make retention remove only the store's own files and then `os.Remove(dir)`, skipping with a warning a directory that still holds anything else (`internal/store/session.go:698`, `:706`, `store.go:281`, `:326`).
- **Server timeouts (stage 5):** `ReadHeaderTimeout` 5 s, `ReadTimeout` 10 s (a whole request, body included, from a local process), `IdleTimeout` 60 s; no `WriteTimeout`, because the `PermissionRequest` hold is on the write side.
- **Responder interface** `Respond(ctx, Hook) ([]byte, bool)`, first contributor wins in registration order (`Ingest.SetResponders`). `Hook` carries the harness, its event name, the raw body, the normalized events, and whether all were enqueued. Alternative: hard-code branches in the handler — couples it to every feature.
- **Responder output guard:** a contributed body passes only if it is empty or exactly one JSON object that `claudecode.ResponseAllowed` accepts for the hook's event, the same check the forwarder applies before printing (ADR-012, ADR-013). That rules out `updatedInput`, `continue`, `updatedPermissions`, `permissionDecision` `allow`/`ask`, extra keys, and a mismatched `hookEventName`. A rejected body is replaced by the default answer and a `response_rejected` note. The broker's `allow` passes the shape check; that it comes from a token-authenticated decision is the broker change's assertion. Alternative: the two-key blacklist of the original design — misses `updatedPermissions`, `allow` from steering, and non-JSON.
- **Default answer:** `{}`, or an empty body for a held event (`PermissionRequest`), matching ARCHITECTURE §8 "not held or expired".
- **Loopback check** on `RemoteAddr` (`IsLoopback()`), independent of the bind address; a non-loopback peer gets `403 {"error":"forbidden"}` and nothing is read. With the default bind it never happens.
- **Hash key:** `.specwave/run/hash_key`, 32 bytes from `crypto/rand` written as 64 hex digits, `0600`, created with `O_EXCL` after the listener is bound (so only the start that owns the port creates it), read through the private-file reader (no symlink, owner, one link, no group or other bits). Not a key → replaced (older hashes stop matching, logged). A symlink, foreign owner, non-regular file, or second hard link makes `serve` refuse to start, exactly as for `server.json`, `token`, and `server.log` (`checkRuntimeFiles`; hooks then fail open as for "server not running"). Group or other permission bits → the file is not read, written, or changed, `serve` still starts and logs one warning, and the adapter then writes no hashes (fail closed; `TestStartIngestUnsafeKeyWritesNoHashes`). Kept across restarts and `stop`; never logged. Alternative: in `store.dir` — the ARCHITECTURE §9 decision puts it in `run/`.
- **Harness version header** `X-Specwave-Harness-Version` (derived from `brand.Name`), sent by the forwarder only when the value is digits and dots of at most 64 bytes, so it can never break the request; `claudecode.VersionFromEnviron` reads `AI_AGENT` from the forwarder's environment through `api.HookForwarder.Version`, keeping the variable name in the adapter. The handler ignores a value over 64 bytes; the adapter parses the rest.
- **Store wiring:** `serve` resolves `store.dir` against the project directory and opens the store with `store.keep`, after the listener and `server.json`, before serving; `Ingest.Close` (pipeline, then store) runs after `http.Server.Shutdown`, so a graceful stop drains what it can within its 5 s limit; with a backlog spread over many distinct sessions (about 76–130 evictions/s), events still queued past the limit are lost.
- **Test timing:** `TestBinaryDetachOpen` polls the fake opener's log (the opener may outlive `serve` by `openerWait`); `TestStage3ForwarderLatency` and the new load test assert wall-clock bounds only in strict mode (`!race && CI == ""`), as `internal/store` does, and log them otherwise.

## Flows

### HLD

The hook route, the pipeline package, the hash key, and the version header are new; adapter, store, and projector come from earlier changes; the hub, redactor, broker, steering, and enrichers plug into the seams (responder-seam, global-channel, and redaction-seam decisions).

```mermaid
flowchart LR
  cc["Claude Code"] -->|"HTTP hooks"| h["POST /v1/hooks/claude-code<br/>NEW"]
  cc -->|"command hooks"| fw["specwave hook<br/>+ version header NEW"] --> h
  h --> ad["claudecode adapter"]
  h --> rs["responders<br/>NEW seam, empty here"]
  rs -.-> br["approval broker, steering<br/>later"]
  ad --> q["global queue 4096<br/>NEW"] --> dp["dispatcher<br/>NEW"] --> sg["session goroutine<br/>NEW"]
  sg --> en["enrichers<br/>seam, later"]
  sg --> rd["redactor<br/>internal/redact, wired here"]
  sg --> st[("store events.jsonl")]
  sg --> pj["projector State"]
  sg --> hub["hub publish<br/>seam, add-state-stream-api"]
  key[("run/hash_key<br/>NEW")] --> ad
  key --> rd
```

### LLD

Handler path for one hook, with the fail-open branches and the responder output guard (handler-flow, default-answer, and output-guard decisions).

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant G as Request guard
  participant H as Hook handler
  participant A as Adapter
  participant P as Pipeline queue
  participant R as Responders
  CC->>G: POST /v1/hooks/claude-code
  alt foreign Host or Origin
    G-->>CC: 403 forbidden
  else
    G->>H: request
    alt peer not loopback
      H-->>CC: 403 forbidden
    else body over 1 MiB
      H->>P: note hook_oversize
      H-->>CC: 200 {}
    else no adapter for harness
      H->>P: note unknown_harness
      H-->>CC: 200 {}
    else
      H->>A: Normalize(raw, Now, X-Specwave-Harness-Version)
      A-->>H: events (decode_error or unknown_event notes for bad input)
      H->>P: Submit each, never waits
      alt queue full
        P->>P: drop and count per session
      end
      H->>R: Respond(hook) in order
      alt a body that is a contract shape
        H-->>CC: 200 body
      else a body that is not
        H->>P: note response_rejected
        H-->>CC: 200 {} or empty for PermissionRequest
      else nothing contributed
        H-->>CC: 200 {} or empty for PermissionRequest
      end
    end
  end
```

Per-session goroutine, with recover around each stage and the id-order rule (stage-order, id-order, and Fit decisions).

```mermaid
flowchart TD
  open["first event or Warm: OpenSessionFunc folds the log into State"] --> loop["next event from the inbox"]
  loop --> e["enrichers"]
  e -->|panic| n1["note pipeline_error, event kept"]
  e --> r["redact"]
  r -->|failed| c1["count RedactionFailed, keep the fail-closed event"]
  r --> id{"id greater than last appended?"}
  id -- no --> nid["fresh event.NewID"] --> fit
  id -- yes --> fit["Fit to 2 MiB"]
  fit --> a["store.Append"]
  a -->|ok or degraded| p["project.Apply"] --> pub["Publisher.Publish e, line"]
  a -->|refused for another reason| skip["not projected"]
  pub --> loop
```

Dispatcher, drop notes, and the live-session cap (global-channel, drop-accounting, and LRU decisions).

```mermaid
stateDiagram-v2
  [*] --> Routing
  Routing --> Routing: event, send to session inbox (create or reopen session)
  Routing --> Notes: tick 1 s
  Notes --> Routing: queue_full note per session with drops
  Routing --> Evict: new session at 256 live
  Evict --> Routing: close least recently used inbox
  Routing --> Draining: queue closed by Close
  Draining --> [*]: every session drained, logs closed
```

### User flow

An engineer keeps working whether Specwave is fast, slow, full, or down (FR-06, NFR-05), and sees a version warning for an old Claude Code (FR-14).

```mermaid
flowchart LR
  e["Engineer starts Claude Code"] --> ss["SessionStart command hook: serve --detach, then hook with AI_AGENT version"]
  ss --> w{"version below 2.1.307?"}
  w -- yes --> vw["version_warning note in the log"]
  w -- no --> t["tool calls fire HTTP hooks"]
  vw --> t
  t --> up{"Specwave up?"}
  up -- "yes" --> ack["200 within 20 ms, session continues"]
  up -- "queue full" --> drop["200 at once, drop counted, session continues"]
  up -- "no" --> fo["hook fails open, session continues"]
```

### System flow

Order of work from hook to published event (respond-before-append and stage-order decisions).

```mermaid
flowchart LR
  p["POST"] --> g["Host, Origin guard"] --> lb["loopback peer"] --> l["1 MiB limit"] --> n["Normalize"] --> q["Submit"] --> r["responders and guard"] --> w["write 200"]
  q --> d["dispatcher"] --> s["session goroutine"] --> en["enrich"] --> rd["redact"] --> f["id order and Fit"] --> a["append"] --> j["project"] --> h["publish"]
```

### Data stores

What ingest reads and writes, and how data moves between them (store-wiring, hash-key, and drop-accounting decisions).

```mermaid
flowchart LR
  cfg[("config.yaml, SPECWAVE_* : store.dir, store.keep, store.capture_content")] --> serve["serve"]
  serve --> key[("run/hash_key 0600")]
  serve --> sj[("run/server.json")]
  key --> ad["adapter and redactor"]
  hk["hook payload"] --> ad --> q["queue in memory"]
  q --> cnt["drop counts in memory"] --> note["queue_full note"]
  q --> ev[("store.dir/sessions/id/events.jsonl")]
  note --> ev
  ev --> meta[("meta.json")]
  ev -->|recovery| st["State in memory"]
  q --> st
  st -->|snapshot| api["/v1/state later"]
  ev -->|publish line| hub["hub later"]
  sj --> fw["specwave hook reads the port"]
```

Mermaid check: rendering of the seven diagrams was not verified in this session (`npx -y @mermaid-js/mermaid-cli` was denied by the permission system; recorded in tasks 1.5).

## Risks / Trade-offs

- [An acknowledged event still in the queue is lost if the process is killed] → The window is the queue latency (sub-millisecond idle; the backlog under load). TRD FR-11 states this (user decision 2026-11-30, option (a); ADR-041 Accepted). A graceful stop drains the queue within `stop`'s 5 s limit; with a backlog spread over many distinct sessions, eviction drains about 76–130 sessions/s (each victim closes its log before the next opens), so `stop` can reach its limit and lose events still queued, which FR-11 option (a) allows. Reading (orchestrator's, an interpretation the user may revisit): a `stop` that reaches its time limit ends the process like a crash, so that loss falls under FR-11 option (a) (user decision 2026-11-30).
- [Up to 100 ms of appended events lost on power failure] → Accepted per NFR-06.
- [A slow session (recovering a large log, a slow enricher) delays other sessions through the blocking dispatcher] → Bounded by the inbox (1,024) and the global queue (4,096); beyond that events drop and are counted. NFR-02 recovery figures (100k events in 59–183 ms) keep this short.
- [A responder that blocks would break NFR-01] → Responders other than the approval broker's hold must be O(1); documented on the interface and covered by the load test.
- [A panic in a stage kills a session goroutine] → Each stage under recover; recorded as a note; the goroutine continues.
- [Redaction costs about 11.6 ms per MiB of JSON content (ADR-038)] → It runs on the session goroutine after the response is written, so it never reaches NFR-01; a slow mask backs up the session inbox and, past the queue, drops and counts. The 60 s load test runs the real redactor on its 4 KiB secret bodies; its 1 MiB secret bodies exceed the adapter's 64 KiB content cap and are hashed by the adapter before redaction, so the per-MiB masking cost is ADR-038's benchmark, not the load test's.
- [Follow-up, not in this change: the responder output guard is stateless] → It accepts a `PermissionRequest` `allow` decision from any responder and any free text in `additionalContext`, `reason`, and `permissionDecisionReason`. `add-approval-broker` must make SEC-07 structural (only the broker may contribute a `PermissionRequest` decision, and only from a token-authenticated human decision), and `add-steering-queue` and `add-soft-pause` must make SEC-11 structural (note and pause bodies carry the fixed envelope with the verbatim note, built by one function, not free text). Recorded at the stage 5 gate, 2026-11-30.
- [Follow-up, test hygiene] → The `TestTwoStagesPanicOnEveryEventTerminates` recorder should count or cap notes, so an `inNote` regression does not spike test memory (1.94 GB) on CI.
- [Wall-clock tests on a shared host] → Strict bounds only locally without `-race`; numbers always logged.
