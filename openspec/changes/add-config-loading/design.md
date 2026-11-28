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
- **Validation** in one function after merge so errors cite the winning source. Ranges: `port` 0–65535, `approval.hold_seconds` 1–140 (rejected above, no clamp; user decision 2026-11-28), `interaction.pause_max_seconds` 1–86400, `openspec.poll_seconds` 1–3600, `store.dir` non-empty without NUL, `ui.language` `en|id|auto`. A bad flag value exits 2 (usage error, TRD §7.1); a bad file or environment value exits 1.
- **Strict YAML 1.2 typing** (`yes` is a string, not a bool; a quoted number is a string), files capped at 1 MiB, nested or dotted keys, duplicate keys rejected. Unknown keys and `SPECWAVE_*` names warn with the closest known name.
- **User file location:** `$XDG_CONFIG_HOME/specwave/config.yaml` when `XDG_CONFIG_HOME` is absolute, else `$HOME/.config/specwave/config.yaml` (`USERPROFILE` on Windows when `HOME` is unset).
- **`store.keep`** is a boolean, default `false` (TRD §8 named it without a type). `store.dir` is parsed and validated, but runtime files keep using `./.specwave` until `add-event-store` reads it.
- **`open_browser`** (user decision 2026-11-28) applies only to an interactive foreground `serve` or `npx @santekno/specwave`; `--detach` and `--quiet` never open a browser unless `--open` is passed. Wired at the rebase onto `add-api-auth-guard`: `--open` maps to `open_browser` as a flag value, so an explicit `--open` or `--open=false` wins; otherwise `wantOpen` applies `open_browser` only without `--detach` and `--quiet`. The detached child always gets `--open=false`, so the link never reaches `server.log`.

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
  mem --> log[("server log: unknown-key warnings (stderr in the foreground, .specwave/run/server.log with --detach)")]
```

## Risks / Trade-offs

- [New third-party dependency] → licence checked in `make lint` (so in CI) by `scripts/licensecheck`, a standard-library check over every module in `go list -deps -test`, with reviewed `module@version` exceptions in `scripts/licensecheck/allowlist.txt` (ADR-026), instead of `go-licenses`.
- [Env var naming collisions with nested keys] → table-driven test over every key.
