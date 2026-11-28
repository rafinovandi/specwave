# Design

## Context

ARCHITECTURE §6: enrichers doing I/O run in their own goroutines and feed results back as ordinary events. Sub-agent transcripts are JSONL (RESEARCH §5.3). Claude Code < 2.1.307 writes placeholder usage.

## Goals / Non-Goals

**Goals:** accurate peak, bounded CPU and file handles at 50 agents (NFR-02), no error leakage.

**Non-Goals:** spend or cost (non-goal in TRD §1.4), UI thresholds (`add-crew-canvas`), OTel usage (v0.2).

## Decisions

- **Polling tailer** (250 ms stat + read from last offset) instead of `fsnotify`. Pure stdlib, works on all platforms, fine for 50 files. Alternative: fsnotify — extra dependency and platform quirks.
- **Transcript record parsing behind the adapter** (`claudecode` exposes a `UsageFromLine` func that `internal/api` injects into the tailer as a plain function value) so `enrich/transcript` handles only offsets, dedupe, peak, and rate limiting. Keeps harness field names in `internal/adapter/` (TRD §9) and keeps `enrich` depending on `event` only (ARCHITECTURE §4 dependency rule).
- **Dedupe map per agent** keyed by message id, cleared when the agent stops.
- **Model window table** as a Go map in `internal/enrich/transcript/models.go`; matched by prefix (e.g. `claude-sonnet`).
- **Version guard:** if the harness version is below 2.1.307 the meter is marked unavailable for the session.

## Flows

### HLD

A polling tailer runs beside the pipeline and feeds `usage.tokens` back as ordinary events; the record parser stays in the adapter (injected parser decision). ARCHITECTURE §7.3 holds the formula.

```mermaid
flowchart LR
  tr[("transcripts under ~/.claude/projects")] --> tl["internal/enrich/transcript tailer<br/>NEW"]
  ad["adapter usage parser<br/>NEW"] -. injected by internal/api .-> tl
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
  alt missing file, read error, or harness below 2.1.307
    T->>P: meter unavailable
  end
  P->>T: agent.stop, release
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
