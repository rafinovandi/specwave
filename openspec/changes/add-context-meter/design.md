# Design

## Context

ARCHITECTURE §6: enrichers doing I/O run in their own goroutines and feed results back as ordinary events. Sub-agent transcripts are JSONL (RESEARCH §5.3). Claude Code < 2.1.307 writes placeholder usage.

## Goals / Non-Goals

**Goals:** accurate peak, bounded CPU and file handles at 50 agents (NFR-02), no error leakage.

**Non-Goals:** spend or cost (non-goal in TRD §1.4), UI thresholds (`add-crew-canvas`), OTel usage (v0.2).

## Decisions

- **Polling tailer** (250 ms stat + read from last offset) instead of `fsnotify`. Pure stdlib, works on all platforms, fine for 50 files. Alternative: fsnotify — extra dependency and platform quirks.
- **Transcript record parsing behind the adapter** (`claudecode.UsageFromLine`) so `enrich/transcript` handles only offsets, dedupe, peak, and rate limiting. Keeps harness field names in `internal/adapter/` (TRD §9) and keeps `enrich` depending on `event` only (ARCHITECTURE §4 dependency rule). Alternative rejected: parser in `enrich/transcript` — it would name Claude Code record fields outside the adapter (archtest field guard) and tie the tailer to one harness.
- **Injected per-harness `Format`** (`transcript.Format{Root, Parse, VersionOK}`, keyed by `event.Harness`). `internal/api.TranscriptFormats(home)` builds the Claude Code entry from `claudecode.TranscriptRoot`, `claudecode.UsageFromLine` (converted to the neutral `transcript.Record`), and `claudecode.UsageVersionOK`. The adapter and the tailer never import each other; `internal/api` is the only meeting point. Alternative rejected: a `UsageFromLine` method on `adapter.Adapter` — an interface change for every adapter (Codex stub) for one optional feature; can be revisited in v0.2.
- **Dedupe window per agent** keyed by message id, latest record wins, cleared when the agent's tail is released. The last 64 ids are kept (a harness writes a turn's records next to each other); evicted turns still count toward the peak, so memory per agent is constant. Alternative rejected: an unbounded map per agent (grows with every turn of a long session).
- **Zero-size turns are no measurement.** Claude Code writes `<synthetic>` assistant records with all-zero usage (recorded on 2.1.332); they are ignored, so a peak is never 0 and no `usage.tokens` carries 0.
- **Model window table** as a Go map in `internal/enrich/transcript/models.go`, the only place windows are defined (orchestrator decision 2026-11-30: never guess a window; unlisted ids, the Claude 5 family included, get no `window`). `TestWindowTableEntries` fails for an entry that prefixes no id in `knownModelIDs` (documented ids with their windows, cited in the test). Follow-up: extend the table from a cited source (Anthropic models overview) for newer families; matched by prefix at a `-`/`@` boundary, longest prefix wins, provider prefixes (`us.anthropic.`) stripped, `[1m]` suffix = 1,000,000. Only families whose window is known are listed (Claude 3, Opus 4, Sonnet 4, Haiku 4: 200,000); others omit `window`. When the peak exceeds the table value (1M beta under the same id), `window` is omitted rather than shown above 100%.
- **Meter unavailable is a `usage.tokens` payload, not a new kind** (ADR-044): `{"unavailable": true, "reason": "<no_path|unsafe_path|missing|read_error|version|limit>"}`, no numbers. The projector sets `peak_context` and `context_window` to 0, and 0 means "hidden" to the UI (FR-52 hides the meter instead of showing zero). Alternatives rejected: a new event kind (closed v0 set; needs a TRD change) or a `note` (notes carry no projected state, so a previously shown meter could not be hidden); a new `State` field (`context_available`) would change every golden state and the TypeScript reducer for no visible difference.
- **Missing file waits.** A transcript that does not exist yet is polled silently while the agent runs (the projected meter is already hidden); `missing` is emitted only if it is still absent `Linger` (1 s) after `agent.stop`/`session.end`.
- **Transcript root** (orchestrator decision 2026-11-30): `$CLAUDE_CONFIG_DIR/projects` when `CLAUDE_CONFIG_DIR` is a clean absolute path, else `~/.claude/projects`; a relative or unclean value is ignored. `claudecode.TranscriptRoot(home, configDir)` holds the rule and `claudecode.ConfigDirEnv` the variable name; `api.TranscriptFormats(home, os.Getenv)` passes the environment in, so no harness variable name appears outside the adapter.
- **Confinement** (ARCHITECTURE §7.3, security follow-up from the adapter gate): the root is resolved once with `EvalSymlinks` (a dotfiles-managed `~/.claude` works); a path must be clean, absolute, `.jsonl`, 2 to 6 components below the configured or the resolved root; every directory component below the root is `Lstat`ed (no symlink, a directory, owned by this user); the file is opened `O_RDONLY|O_NOFOLLOW|O_NONBLOCK` and its descriptor must be a regular file owned by this user with one hard link and `os.SameFile` as the path. The helpers are a copy of `internal/store/safefs*.go` (dependency rule). Bounded reads: at most 1 MiB per file per poll, lines over 2 MiB skipped without being held, at most 256 tails. Alternative rejected: `os.Root` (Go 1.24; `go.mod` says 1.23).
- **Version guard:** if the session's harness version is known and `VersionOK` is false (Claude Code below 2.1.307), every meter of the session is unavailable (`reason: "version"`). An unknown version never disables the meter (FR-14).
- **`agent.stop` takes a path again** (stage 5 QA F2, F3). It starts a tail for an agent with none: its spawn was not seen, or was refused only for `no_path` or `limit`; an agent refused for `unsafe_path`, `missing`, `read_error`, or `version` is not tried again (loop round 1, D1), and a retried agent is not reported unavailable a second time. An open tail switches to a different path that `agent.stop` names when it passes confinement (`rel`), reads it from its start, and keeps its peak and dedupe; a refused stop path is ignored and the open file kept. On Claude Code 2.1.332 the stop path equals the derived spawn path, so the switch is a guard against drift.
- **Final peak respects the rate limit.** After `agent.stop`, the tail lingers 1 s, reads to the end (including a last line without a newline), and holds a changed final peak until the 1 s interval since the previous emission has passed, then emits it and releases.
- **Idle timeout** (orchestrator decision 2026-11-30): a tail with no new bytes and no event for its agent for 10 minutes is parked: file and line buffer freed (an unfinished line is rewound so it is read whole later), offset, peak and dedupe kept, **nothing emitted**. Chosen over `unavailable` with reason `idle`: the last peak is still true, and hiding it would make a long-running quiet agent (a slow build) look unmetered. Any later event for the agent re-arms the tail where it stopped (no re-read, no repeated event); `agent.stop` and `session.end` re-arm it to read the rest and release it. Parked tails do not count toward the 256 open tails; at most 1,024 are kept, beyond that the least recently active is forgotten. `Observe` therefore also notes activity for every other kind (a bounded set drained each poll), except `usage.tokens`. Alternative rejected: releasing the tail fully (a later event could not re-arm it without its path).
- **Server started mid-session (accepted limitation, orchestrator 2026-11-30).** The tailer learns paths only from `session.start`, `agent.spawn` and `agent.stop`. A server started after a session began meters the orchestrator only from its next `session.start` (resume, compact, or a new session), and a running sub-agent only from its `agent.stop` (read to the end, final peak). Until then those meters stay hidden; no zero is shown.
- **Orchestrator ignores sidechain records.** For `agent.id == "main"` records the parser marks as sidechain are skipped (older releases wrote sub-agent records into the main transcript).
- **No new module.** Standard library only.

### Wiring into the ingest pipeline (`add-hook-ingest`, merged)

As built on top of `add-hook-ingest` (#19): `serve` calls `api.TranscriptFormats(home, os.Getenv)` (`meterFormats` in `cmd/specwave/ingest.go`) and passes it as `api.IngestOptions.Transcripts`. `api.NewIngest` then builds one tailer with `Emit` = `pipeline.Submit` (non-blocking; a full queue drops and counts the event and the session gets a `queue_full` note, like a hook event), wraps the configured `pipeline.Publisher` so `Observe` runs first for every event after it is appended and projected (all kinds: other kinds count as agent activity for the idle timeout; a panic in `Observe` is recovered and logged and never reaches the next publisher), and runs `Run` in its own goroutine. Recovery (`session.open`, `Warm`) folds the log without publishing, so recovered events are never observed and finished sessions are not re-tailed; a live `session.start` re-arms the orchestrator's meter. `Ingest.Close` stops the tailer (closing its files; a final peak still lingering is not emitted) before it closes the pipeline. No `pipeline.Enricher` is used: the tailer does I/O, so it runs beside the session goroutines and feeds back through `Submit` (ARCHITECTURE §6). Nil or empty formats run no meter, which the existing tests that build an `Ingest` keep.

## Preflight corrections (2026-11-30)

Main moved since these artifacts were written; the contradictions found and how they were resolved:

- `PeakContext`/`ContextWindow` already exist in `project.Agent` (`add-state-projector`); this change adds only the `usage.tokens` handler. "Meter unavailable" has no State field and none is added (decision above).
- Three golden sessions (`single-agent`, `tool-activity-order`, `common-fields`) already carry `usage.tokens` events that were "common fields only"; their expected states now show the meter. `testdata/sessions/README.md` rows and rule table updated; new golden `context-meter`.
- The adapter already derives the sub-agent `transcript_path` on `agent.spawn` and drops non-conforming paths with `transcript_rejected: true` (`add-claude-code-adapter`); the tailer reads only those neutral keys and confines reads itself.
- `harness_version` reaches events only once ADR-033 wiring lands (`add-hook-ingest`); until then the version guard is inert (unknown version accepted). Landed with `add-hook-ingest` (ADR-042): the forwarder's `X-Specwave-Harness-Version` reaches the tailer (`TestIngestMeterVersionGuard`).
- The web reducer (`web/src/state/store.ts`) does not exist yet (`add-ui-live-state`); the golden rule table is its contract.
- `internal/archtest.ClaudeCodeFields` gains the transcript fields `cache_creation_input_tokens`, `cache_read_input_tokens`, `isSidechain` so they stay inside the adapter.

## Flows

### HLD

A polling tailer runs beside the pipeline and feeds `usage.tokens` back as ordinary events; the record parser stays in the adapter (injected parser decision). ARCHITECTURE §7.3 holds the formula.

```mermaid
flowchart LR
  tr[("transcripts under ~/.claude/projects")] --> tl["internal/enrich/transcript tailer<br/>NEW"]
  ad["claudecode.UsageFromLine<br/>NEW"] -. "Format injected by internal/api" .-> tl
  tl -->|usage.tokens| ch["ingest channel"] --> sg["session goroutine"] --> pj["projector: PeakContext, ContextWindow<br/>NEW"]
```

### LLD

Lifecycle and dedupe for one agent's transcript (polling and dedupe decisions).

```mermaid
sequenceDiagram
  participant P as Pipeline
  participant T as Tailer
  participant F as agent transcript
  P->>T: agent.spawn with transcript path
  loop every 250 ms
    T->>F: stat
    alt size grew
      T->>F: read from offset
      T->>T: parse lines, dedupe by message id, update peak
      alt peak changed and 1 s since last emit
        T->>P: usage.tokens
      end
    end
  end
  alt unsafe path, read error, harness below 2.1.307, or file still missing 1 s after agent.stop
    T->>P: usage.tokens unavailable true and reason
  end
  P->>T: agent.stop
  T->>F: read to end after 1 s linger
  T->>P: final usage.tokens if the peak changed
  T->>T: release file and dedupe state
```

### User flow

A tech lead spots an agent close to its context limit (FR-50, FR-51 rendered later).

```mermaid
flowchart LR
  t["Tech lead watches the crew"] --> m["each card shows peak context"] --> w["one agent near the window"] --> a["lead steers or lets it finish"]
```

### System flow

Order of work from a transcript line to the projection.

```mermaid
flowchart LR
  l["new transcript line"] --> p["adapter parser"] --> d["dedupe by id"] --> s["sum input plus cache tokens"] --> pk["peak check"] --> r["rate limit 1 per s"] --> e["usage.tokens event"] --> ap["Apply"]
```

### Data stores

Files read and in-memory state kept by the tailer (model window table shipped in the binary).

```mermaid
flowchart LR
  ot[("orchestrator transcript_path")] --> tl["tailer"]
  st[("subagents/agent-id.jsonl")] --> tl
  mod["model window table in binary"] --> tl
  off["offsets and dedupe map in memory"] <--> tl
  tl --> ev[("events.jsonl usage.tokens")] --> state["State per agent"]
  fx[("testdata/transcripts fixtures")] --> tests["parser tests"]
```

## Risks / Trade-offs

- [Transcript format change] → Parser in the adapter with fixtures per harness version; parse failures disable the meter, not the session.
- [Polling 50 files every 250 ms] → Stat only; reads happen on size change.
- [Peak counts cache tokens that cost less] → Labelled "peak context", not spend (FR-51).
