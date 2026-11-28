# Design

## Context

Events flow handler → bounded channel → per-session pipeline (enrich → append → project → publish). Content lives in `payload` text fields. ARCHITECTURE §11 requires masking before the hub; §9 defines capture-off as hash + length.

## Goals / Non-Goals

**Goals:**
- Deterministic masking with a small, reviewed pattern set and fixtures per pattern.
- Run off the hook response path so NFR-01 is unaffected.

**Non-Goals:**
- Entropy-based detection of unknown secrets (false positives on hashes and ULIDs).
- Export-specific redaction of whole fields (`add-html-export`).

## Decisions

- **Mask in the pipeline goroutine, before append.** Secrets never reach disk or hub. Alternative: mask at publish only; rejected, the log would hold secrets.
- **Field-level application** via a list of content paths per kind in `internal/event`, so `internal/redact` stays harness-agnostic.
- **Fixed mask `[redacted]`** with no hint of length or pattern. Alternative: `[redacted:aws]`; rejected, leaks type.
- **Capture-off in the adapter**, before the event leaves `internal/adapter`, using SHA-256 of the original text; correlation compares hashes.
- **Recover from panics per event** and fall back to hash + length.

## Flows

### HLD

Where masking sits in the pipeline; new parts are marked NEW. It applies "mask in the pipeline goroutine, before append" and "capture-off in the adapter".

```mermaid
flowchart LR
  cc["Claude Code"] -->|"hook POST"| h["hook handler"]
  h --> ad["claudecode adapter, capture-off NEW"]
  ad --> ch["bounded channel"]
  ch --> en["enrichers"] --> rd["internal/redact NEW"] --> st["store append"] --> pj["projector"] --> hub["SSE hub"]
  h -->|"response written before masking"| cc
```

### LLD

The per-event decision path. It applies "field-level application", "fixed mask" and "recover from panics per event".

```mermaid
flowchart TD
  e["event from adapter"] --> c{"store.capture_content false?"}
  c -- yes --> h["adapter already dropped text, kept SHA-256 and length"] --> ap["append"]
  c -- no --> m["mask content paths declared for the kind with [redacted]"]
  m --> p{"panic?"}
  p -- no --> cnt["set masked count"] --> ap
  p -- yes --> hl["drop field, keep hash and length"] --> ap
```

### User flow

What an engineer with secrets in their session sees.

```mermaid
flowchart TD
  a["Agent runs a command containing an API key"] --> b["Dashboard shows [redacted] and a masked count"]
  b --> c["Later export contains no key"]
  d["Engineer sets store.capture_content false"] --> e["Dashboard shows sizes and hashes only"]
```

### System flow

The order inside the server for one event. It applies "run off the hook response path".

```mermaid
flowchart LR
  r["POST /v1/hooks/claude-code"] --> n["normalize"] --> q["enqueue"] --> resp["200 response"]
  q --> g["pipeline goroutine"] --> mk["redact.Mask"] --> a["append events.jsonl"] --> pr["project"] --> pub["publish SSE"]
```

### Data stores

Which stores ever see raw content. Raw secrets live only in the request buffer.

```mermaid
flowchart LR
  raw["raw hook body in memory"] --> ad["adapter"]
  cfg[("config.yaml store.capture_content")] --> ad
  ad --> rd["redact"]
  rd -->|"masked"| log[("events.jsonl")]
  log --> proj["projection"] --> bs["browser store"]
```

## Risks / Trade-offs

- [Pattern misses a new key format] → patterns table is data with fixtures; contributions add a fixture per pattern; exports are metadata-only by default anyway.
- [Over-masking hides useful text] → only secret-like key names for `.env` assignments (`*_KEY`, `*_TOKEN`, `*_SECRET`, `PASSWORD`).
- [Regex cost on 1 MiB payloads] → linear-time Go `regexp`; benchmark at 1 MiB stays under 5 ms.
