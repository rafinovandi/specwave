# Design

## Context

ARCHITECTURE §12: "One reducer, three drivers." An export is the UI bundle plus an inlined `events.jsonl` driven by `replay.ts`. Secrets are already masked in the log (`add-secret-redaction`); export redaction removes whole content fields.

## Goals / Non-Goals

**Goals:**
- Same components and reducer as live; no export-only renderer.
- Byte-for-byte deterministic output for the same session and flags (testable).

**Non-Goals:**
- Video or GIF export.
- Uploading or hosting exports (NFR-10).

## Decisions

- **Separate Vite entry `export.html`** built with inlined JS/CSS, embedded in the binary; the Go side injects events into a `<script type="application/json">` block. Alternative: single-file plugin at runtime; rejected, no Node at runtime.
- **CSP via `<meta http-equiv>`** with a hash for the one bootstrap script, since `file://` cannot send headers. Event data uses a JSON script element, not executable script.
- **Field stripping by schema**: content paths per kind (shared with redaction) are removed when `content=0`, so new kinds default to stripped once their paths are declared. Unknown `note` payloads are dropped entirely in redacted exports.
- **Fonts**: system font stack fallback; Inter / JetBrains Mono embedded only if size budget allows (< 300 KB added).
- **`export.redact: false` does not imply content**: per-export opt-in is always required, matching FR-71's "explicit opt-in".

## Flows

### HLD

The parts an export crosses; new parts are marked NEW. It applies "separate Vite entry export.html" and "one reducer, three drivers".

```mermaid
flowchart LR
  cli["specwave export NEW"] --> ex["internal/export NEW"]
  http["GET /v1/export, token NEW"] --> ex
  ex -->|"read"| log[("events.jsonl")]
  ex -->|"template"| tpl["export.html in binary NEW"]
  ex --> out["run.html and run.events.jsonl"]
  out -->|"file://"| br["Browser offline"]
```

### LLD

Building one export. It applies "field stripping by schema" and "export.redact false does not imply content".

```mermaid
sequenceDiagram
  participant U as User
  participant CLI as specwave export
  participant X as internal/export
  participant S as Store
  U->>CLI: export --session latest -o run.html
  CLI->>X: Build(session, includeContent)
  X->>S: read events.jsonl
  alt includeContent
    X->>X: keep masked content, add content label
  else default
    X->>X: keep metadata allowlist per kind, drop unknown note payloads
  end
  X->>X: escape less-than, inline JSON block, CSP meta with script hash
  X-->>CLI: run.html, run.events.jsonl
  CLI-->>U: exit 0
```

How the exported page starts offline. It applies "CSP via meta http-equiv".

```mermaid
sequenceDiagram
  participant B as Browser
  participant P as run.html
  B->>P: open from file://
  P->>B: CSP meta, one hashed bootstrap script
  B->>P: parse application/json events block
  alt replay driver present
    P->>B: replay.ts drives store
  else
    P->>B: fold to final state
  end
  B->>B: render with no network request
```

### User flow

How a presenter shares a run.

```mermaid
flowchart TD
  a["Presenter runs specwave export"] --> b{"include content?"}
  b -- no --> c["Redacted file"]
  b -- "explicit include-content flag" --> d["File with masked content and a visible label"]
  c --> e["Share file"]
  d --> e
  e --> f["Viewer opens it offline"]
```

### System flow

Server or CLI calls in order.

```mermaid
flowchart LR
  in["CLI flags or GET /v1/export?session&content"] --> auth["token guard for HTTP"]
  auth --> load["load session log"] --> strip["allowlist or content mode"]
  strip --> inl["inline into template"] --> write["write files or stream download"]
```

### Data stores

What an export reads and writes.

```mermaid
flowchart LR
  log[("events.jsonl, already masked")] --> ex["internal/export"]
  cfg[("config.yaml export.redact")] --> ex
  emb["embedded export.html"] --> ex
  ex --> html[("run.html")]
  ex --> jsonl[("run.events.jsonl")]
```

## Risks / Trade-offs

- [New event kind leaks content in redacted export] → redacted export keeps an allowlist of metadata fields per kind, not a denylist; test fails on any undeclared field.
- [Large sessions produce huge HTML] → gzip-free plain JSON; warn when output exceeds 20 MB.
- [Escaping `</script>` inside JSON] → escape `<` as `<` when inlining.
