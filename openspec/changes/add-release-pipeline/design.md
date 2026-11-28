# Design

## Context

The skeleton change adds `go.mod`, `cmd/specwave`, and a Makefile. The UI is built by `pnpm --dir web build` and embedded via `go:embed` (ARCHITECTURE §14), so the release must build web assets first and pin the pnpm lockfile for reproducibility.

## Goals / Non-Goals

**Goals:**
- One tag produces everything every channel needs.
- Nothing publishes unless the demo replays on every OS.

**Non-Goals:**
- Auto-update, nightly channels, or package managers beyond npm and Homebrew.
- Code signing / notarisation of macOS binaries in v0.1 (cosign + checksums cover integrity).

## Decisions

- **GoReleaser** for archives, checksums, SBOM (Syft), and cosign keyless signing via GitHub OIDC. Alternative: hand-written release scripts; rejected (more surface, less reproducible).
- **Keyless cosign over a long-lived key.** No secret to leak; identity is the release workflow. Provenance via `actions/attest-build-provenance`.
- **Reproducibility:** `-trimpath`, `-buildvcs=false`, `mod_timestamp` from the commit, `SOURCE_DATE_EPOCH`, pinned Go and pnpm versions, frozen lockfile.
- **Two workflows.** `ci.yml` runs on every PR (lint, tests, golden, parity, Playwright + axe, size check, install matrix against a snapshot build). `release.yml` runs on tags, re-runs the gates, then publishes. Publishing is the last step, so a gate failure leaves no partial release.
- **Name constant.** The binary and project name come from one Makefile/GoReleaser variable sourced from the Go constant, so R6 renames are a one-line change.
- **Plugin checksums pinned at release.** The release job writes the five SHA-256 values into the plugin launcher's pinned table and the npm `checksums.json`.

## Flows

### HLD

What a release touches; the CI and release workflows, GoReleaser config, installer and formula are new (decision: GoReleaser with keyless cosign).

```mermaid
flowchart LR
  dev(["Maintainer, with user approval"]) --> tag["git tag vX.Y.Z"]
  pr["pull request"] --> ci["ci.yml NEW"]
  tag --> rel["release.yml NEW"]
  rel --> gr["GoReleaser .goreleaser.yaml NEW"]
  gr --> arc[("5 archives")]
  gr --> sums[("checksums.txt")]
  gr --> sig[("cosign signature")]
  gr --> sbom[("SBOM")]
  rel --> att[("provenance attestation")]
  arc --> ghr["GitHub Release"]
  ghr --> plug["plugin launcher"]
  ghr --> npm["npm launcher"]
  ghr --> brew["Homebrew tap NEW"]
  ghr --> sh["scripts/install.sh NEW"]
```

### LLD

The tag-to-publish sequence; publishing is the last step (decision: two workflows).

```mermaid
sequenceDiagram
  participant M as Maintainer
  participant R as release.yml
  participant G as GoReleaser
  participant S as Sigstore
  participant H as GitHub Release
  M->>R: push tag, only with user approval
  R->>R: re-run gates and version check
  R->>G: build web then five CGO_ENABLED=0 binaries
  G->>G: archives, checksums.txt, SBOM
  G->>S: keyless sign checksums.txt
  R->>R: write pinned checksums for plugin and npm
  R->>H: publish artifacts and attestation
```

The PR gates in `ci.yml`; any failure stops the merge.

```mermaid
flowchart LR
  pr["pull request"] --> lint["lint and adapter import rule"]
  lint --> tests["unit, golden, reducer parity"]
  tests --> size["binary under 25 MB"]
  size --> e2e["Playwright and axe on specwave demo"]
  e2e --> matrix["install matrix: macOS, Ubuntu, Alpine, Windows"]
  matrix --> ok["green"]
```

### User flow

A user verifying what they installed (NFR-12).

```mermaid
flowchart LR
  a["Download archive and checksums.txt"] --> b["cosign verify-blob checksums.txt"]
  b --> c["sha256 of the archive matches"]
  c --> d["gh attestation verify"]
  d --> e["Install and run specwave version"]
```

### System flow

Build order inside one release run (decision: reproducibility settings).

```mermaid
flowchart LR
  co["checkout tag"] --> pin["pinned Go and pnpm, frozen lockfile"]
  pin --> web["pnpm --dir web build"]
  web --> go["go build -trimpath, SOURCE_DATE_EPOCH"]
  go --> pkg["archives and checksums"]
  pkg --> sign["cosign and attestation"]
  sign --> pub["publish"]
```

### Data stores

The artifacts a release produces and which channel reads each.

```mermaid
flowchart LR
  arc[("archives")] --> ghr[("GitHub Release")]
  sums[("checksums.txt")] --> ghr
  sig[("checksums.txt.sig and cert")] --> ghr
  sbom[("SBOM")] --> ghr
  sums --> plugpin[("pinned table in bin/specwave")]
  sums --> npmpin[("npm/checksums.json")]
  sums --> formula[("Homebrew formula sha256")]
  ghr --> installer["scripts/install.sh verifies against checksums.txt"]
```

## Risks / Trade-offs

- [Windows and musl runners are slow or flaky] → Install-test uses the snapshot artifact and a 10 minute budget; Alpine runs in a container on Linux runners.
- [Embedded UI breaks reproducibility] → Build web assets in a pinned container and verify the rebuild checksum in CI.
- [Keyless signing depends on Sigstore availability] → Release job retries; checksums still publish only if signing succeeds.
