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

- **Checksums pinned in the package, not fetched at runtime.** `npm/checksums.json` is written by `scripts/pin-npm-checksums.sh` from `bin/checksums.txt` in the same pin pull request (build → pin → tag, ADR-039), so the package carries values fixed before the tag. `make lint` and CI fail when it differs from `bin/checksums.txt`, and `release.yml` requires it to equal the release's `checksums.txt` (all five lines) before the release is published and again before `npm publish`. Fetching `checksums.txt` from the same host as the binary would let one compromised host forge both. Alternatives: generate it inside the release job (the tagged tree would not carry its own pins, ADR-039's argument against committing from the tag job); verify the cosign signature in Node (would need a dependency, so cosign stays available for manual verification, `npm/README.md`).
- **Download on first run, not in `postinstall`.** `npx` and `--ignore-scripts` setups skip install scripts, and install scripts are a supply-chain smell. The manifest has no `scripts` at all, and `npm publish` runs with `--ignore-scripts`. Alternative: per-platform optional packages (esbuild style); kept as a later option if download reliability is a problem.
- **Atomic cache write.** Download to a `0600` temp file in the cache folder (`wx`, so no planted name is followed), hash while writing, compare, `chmod 755`, rename; a partial download is never visible as the binary. The cache folder is `${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/specwave[.exe]`, the plugin launchers' path, used only when `specwave/` and `<version>/` are real directories of this user that others cannot write (the rule of `bin/specwave`, ARCHITECTURE §10); a cached binary is re-hashed on every run.
- **Fail closed, unlike the plugin launchers.** `npx @santekno/specwave` is a command a person runs, not a hook, so a checksum mismatch (downloaded or cached) deletes the file, prints expected and actual values, and exits 1 (spec). The plugin launchers stay fail-open (ADR-029); nothing in this change touches them. A cached mismatch is not silently re-downloaded: the next run fetches a fresh copy, after the user has seen the error.
- **HTTPS only, proxy through `CONNECT`.** The first request and every redirect must be HTTPS and TLS is never relaxed (no `rejectUnauthorized`, no downgrade); at most 5 redirects, 100 MiB, 30 s idle, 5 min total. `HTTPS_PROXY`/`NO_PROXY` are honoured with a hand-rolled `CONNECT` tunnel because Node 18 has no proxy support and a dependency is excluded (G6). `SPECWAVE_RELEASE_BASE_URL` (reserved since ADR-029, not a config key) replaces the base for tests and mirrors, still HTTPS, pins still apply; `NODE_EXTRA_CA_CERTS` is how the tests trust their local CA.
- **One `NAME` constant** (`npm/lib/constants.js`) drives the bin name, asset prefix and cache path; the package name `@santekno/<NAME>` is in `package.json`. `scripts/releasecheck` fails when either differs from `internal/brand.Name` (R6). The scoped name is the TRD R6 decision (ADR-015). The proposal and the delta spec were first written with the unscoped `npx specwave` and `npm install specwave`; on 2026-12-01 the user approved renaming them to `npx @santekno/specwave` and `npm install @santekno/specwave` (delta spec lines 5, 32, 38 and 52), so all three artifacts, the README and the code now agree.
- **`child_process.spawn` with `stdio: 'inherit'`**, signals (`SIGINT`, `SIGTERM`, `SIGHUP`) forwarded to the binary on macOS and Linux, and on Windows only listened for and not forwarded (the console already sends Ctrl-C, Ctrl-Break and a console close to the binary, and Node's `child.kill()` there is `TerminateProcess`, which would cut its graceful shutdown short), the binary's exit code returned, and a signal death re-raised on the launcher; a signal during the first download aborts it, deletes the temp file, and ends the launcher with that signal; on Windows the asset and the cached file end in `.exe`. Windows on Arm runs the amd64 asset, as `bin/specwave.ps1` does.
- **Publishing is gated three times** (ADR-046): a separate `npm` job that needs the public release, the `npm` environment with required reviewers, and the repository variable `NPM_PUBLISH`, which is set only after the R6 naming checkpoint. The signing job never runs npm. A dry run (`make release-snapshot npm-dry-run`, CI's snapshot job) packs the package with pins generated from the build, checks the tarball contents and runs `npm publish --dry-run`.
- **Tests** use only `node:test`, a local HTTPS release host with a certificate built from Node's `crypto` (no openssl), and a local `CONNECT` proxy; nothing leaves 127.0.0.1. The suite lives in `npm/spec/` (not `test/`, which Node's runner treats as all-tests) and runs as `node --test npm/spec/*.test.js` (a directory argument fails on Node 22 and later).

## Flows

### HLD

What `npx @santekno/specwave` touches; the npm package and its pinned checksums are new (decision: checksums pinned in the package).

```mermaid
flowchart LR
  user(["Engineer"]) --> npx["npx @santekno/specwave"]
  npx --> reg["npm registry: @santekno/specwave NEW"]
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
  U->>L: npx @santekno/specwave --demo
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
  a["Run npx @santekno/specwave"] --> b["First run downloads and verifies"]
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
- [Version skew between npm and binary] → Single SemVer for plugin, binary, and package (ARCHITECTURE §14); `scripts/release-version.sh` fails the release if versions differ, and the launcher refuses a `checksums.json` for another version.
- [Node 18 not run locally] → CI runs the launcher suite on Node 18, 20 and 22 on Linux, macOS and Windows; locally it ran on Node 20, 22 and 24. Only APIs available in Node 18.15 are used.
- Mermaid diagrams above were edited by label only and not re-rendered (`@mermaid-js/mermaid-cli` was not run in this session).
