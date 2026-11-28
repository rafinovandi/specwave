# Design

## Context

See proposal.md. The skeleton parses only `serve` flags. Several later packages need read-only access to a resolved config at start-up; none need live reload in v0.1.

## Goals / Non-Goals

**Goals:** one immutable `config.Config` value resolved at start; source of each value recorded for `doctor`.

**Non-Goals:** hot reload, writing config files, per-session overrides.

## Decisions

- **YAML parser:** `go.yaml.in/yaml/v3` (MIT/Apache-2.0, pure Go). Alternative: a hand-written subset parser. Rejected: YAML edge cases are not worth owning. Alternative: JSON config. Rejected: TRD fixes `config.yaml`.
- **Environment mapping:** `SPECWAVE_` + key upper-cased with `.` → `_` (e.g. `SPECWAVE_STORE_CAPTURE_CONTENT`). Prefix derives from the brand constant.
- **Resolution as layered maps** merged key by key, then decoded into a typed struct; each field keeps a `Source` tag (`flag|env|project|user|default`) for `specwave doctor`.
- **Validation** in one function after merge so errors cite the winning source.

## Flows

### HLD

The sources the new `internal/config` package merges and the server that consumes the result (decisions: layered maps, per-key source tags).

```mermaid
flowchart LR
  flags["CLI flags"] --> cfg
  env["SPECWAVE_* environment"] --> cfg
  proj[("./.specwave/config.yaml")] --> cfg
  usr[("~/.config/specwave/config.yaml")] --> cfg
  def["built-in defaults, TRD §7.3"] --> cfg
  cfg["internal/config resolver (new)"] --> conf["immutable Config with Source per key (new)"]
  conf --> serve["specwave serve"]
  conf -. "later" .-> doctor["specwave doctor"]
```

### LLD

Resolution and validation order at start-up, ending either in a running server or a non-zero exit (decisions: validation after merge, unknown keys warn).

```mermaid
flowchart TD
  a["load defaults"] --> b["overlay user file if present"]
  b --> c["overlay project file if present"]
  c --> d["overlay SPECWAVE_* env"]
  d --> e["overlay parsed flags"]
  e --> f{"unknown keys?"}
  f -- yes --> w["log warning per key"] --> g
  f -- no --> g{"validate types, ranges, ui.language enum, approval.hold_seconds at most 140"}
  g -- invalid --> x["exit 1: key, winning source, allowed values"]
  g -- valid --> y["pass Config to server, start"]
```

### User flow

What the engineer does to change a setting and what they see (decision: precedence order).

```mermaid
flowchart LR
  a["Engineer wants steering on"] --> b["sets interaction.steer: true in .specwave/config.yaml"]
  b --> c["runs specwave serve"]
  c --> d{"value valid?"}
  d -- yes --> e["server starts with steering enabled"]
  d -- no --> f["sees error naming key and file, fixes it"]
```

### System flow

Call order from `main` into the loader (decision: one immutable value resolved once).

```mermaid
flowchart LR
  m["cmd/specwave main"] --> fl["flag.Parse"]
  fl --> ld["config.Load: files via yaml.v3, os.Environ"]
  ld --> mg["merge layers key by key"]
  mg --> vd["config.Validate"]
  vd --> sv["server.New with Config"]
```

### Data stores

Where configuration is read from; nothing is written (decision: no config writes in v0.1).

```mermaid
flowchart LR
  usr[("~/.config/specwave/config.yaml")] -- read --> ld["config loader"]
  proj[(".specwave/config.yaml")] -- read --> ld
  env["process environment"] -- read --> ld
  ld --> mem["in-memory Config"]
  mem --> log[(".specwave/run/server.log: unknown-key warnings")]
```

## Risks / Trade-offs

- [New third-party dependency] → license checked in CI by `go-licenses`-style allowlist added with this change.
- [Env var naming collisions with nested keys] → table-driven test over every key.
