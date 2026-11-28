# Design

## Context

GoReleaser produces five archives and `checksums.txt` (ARCHITECTURE §14). The plugin launcher (`bin/specwave`) uses the same cache folder, so both channels share one cached binary per version.

## Goals / Non-Goals

**Goals:**
- Never execute an unverified binary.
- Work offline after first run.

**Non-Goals:**
- Updating the binary in place or checking for new versions (NFR-10, update check off).
- Supporting Node < 18.

## Decisions

- **Checksums pinned in the package, not fetched at runtime.** `npm/checksums.json` is generated from `checksums.txt` at release and published with the package. Fetching `checksums.txt` from the same host as the binary would let one compromised host forge both. Alternative: verify the cosign signature in Node; rejected for v0.1 (would need a dependency), cosign stays available for manual verification.
- **Download on first run, not in `postinstall`.** `npx` and `--ignore-scripts` setups skip install scripts, and install scripts are a supply-chain smell. Alternative: per-platform optional packages (esbuild style); kept as a later option if download reliability is a problem.
- **Atomic cache write.** Download to a temp file in the cache folder, verify, then rename; a partial download is never visible as the binary.
- **One `NAME` constant** drives package bin name, asset prefix, and cache path (R6).
- **`child_process.spawn` with `stdio: 'inherit'`** and signal forwarding; on Windows, exec `.exe`.

## Flows

### HLD

What `npx specwave` touches; the npm package and its pinned checksums are new (decision: checksums pinned in the package).

```mermaid
flowchart LR
  user(["Engineer"]) --> npx["npx specwave"]
  npx --> reg["npm registry: specwave package NEW"]
  reg --> js["npm/bin/specwave.js NEW"]
  pin[("npm/checksums.json NEW")] --> js
  js --> cache[("~/.cache/specwave/VERSION/")]
  js --> gh["GitHub Releases asset"]
  js -->|"spawn, stdio inherit"| bin["specwave binary"]
```

### LLD

First run versus cached run (decision: atomic cache write, download on first run).

```mermaid
sequenceDiagram
  participant U as Engineer
  participant L as specwave.js
  participant C as Cache dir
  participant G as GitHub Releases
  participant B as Binary
  U->>L: npx specwave --demo
  L->>C: cached binary for this version?
  alt cached
    L->>L: SHA-256 equals pinned value
  else not cached
    L->>G: HTTPS GET release asset
    G-->>L: bytes to temp file in cache dir
    L->>L: SHA-256 equals pinned value
    L->>C: rename temp file into place
  end
  L->>B: spawn with --demo
  B-->>U: runs, exit code passed through
```

The verification decision; an unverified file is never executed (FR-02).

```mermaid
flowchart TD
  f["binary file"] --> h["compute SHA-256"]
  h --> m{"matches npm/checksums.json for this platform?"}
  m -- yes --> run["exec binary"]
  m -- no --> del["delete file"] --> err["print expected and actual, exit non-zero"]
```

### User flow

A user without the plugin manager (G1).

```mermaid
flowchart LR
  a["Run npx specwave"] --> b["First run downloads and verifies"]
  b --> c["Dashboard opens"]
  c --> d["Later runs start offline from the cache"]
```

### System flow

Order of operations inside the launcher.

```mermaid
flowchart LR
  p["map platform and arch"] --> c["check cache"]
  c --> d["download over HTTPS with proxy support"]
  d --> v["verify SHA-256"]
  v --> r["atomic rename"]
  r --> s["spawn, forward signals"]
  s --> x["exit with binary exit code"]
```

### Data stores

The artifacts and folders the launcher reads and writes.

```mermaid
flowchart LR
  rel[("GitHub Release asset and checksums.txt")] -->|"at release time"| pin[("npm/checksums.json in the package")]
  rel -->|"first run"| tmp[("temp file in ~/.cache/specwave/VERSION/")]
  tmp -->|"verified"| cached[("~/.cache/specwave/VERSION/specwave")]
  plugin["bin/specwave plugin launcher"] --> cached
  cached --> exec["exec"]
```

## Risks / Trade-offs

- [GitHub Releases unavailable or blocked by proxy] → Honour `HTTPS_PROXY`; error message names the URL so users can download manually into the cache.
- [Version skew between npm and binary] → Single SemVer for plugin, binary, and package (ARCHITECTURE §14); release job fails if versions differ.
