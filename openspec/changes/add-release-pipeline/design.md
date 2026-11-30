# Design

## Context

The skeleton change added `go.mod`, `cmd/specwave`, the Makefile and a one-job CI. The UI is built by `pnpm --dir web build` and embedded via `go:embed` (ARCHITECTURE §14), so the release must build web assets first with the frozen pnpm lockfile.

`add-claude-code-plugin` (PR #12) ships the plugin launchers `bin/specwave` and `bin/specwave.ps1`. They download the **raw** release binary `specwave_<version>_<os>_<arch>` (`.exe` on Windows) from `https://github.com/santekno/specwave/releases/download/v<version>/` and run it only when its SHA-256 equals the line for that asset in `bin/checksums.txt`; the version comes from `.claude-plugin/plugin.json` (ADR-029). `scripts/pin-checksums.sh SOURCE [OUTPUT]` writes `bin/checksums.txt` from a GoReleaser `checksums.txt` or a directory of the raw binaries, for all five targets, in GoReleaser's `<hex>  <asset>` line format.

That creates a bootstrap problem: the checksums must be committed into the plugin, but the release that produces the binaries is built from that commit. A binary that embeds its commit hash or build time would change when the pin commit is added.

## Goals / Non-Goals

**Goals:**
- One tag produces everything every channel needs, with asset names the launchers already expect.
- The pinned checksums are known and committed before the tag, and the tag build proves it reproduces them.
- Nothing publishes unless the gates pass; the demo replay gates the first non-prerelease tag.
- Every third-party action and tool is pinned and licence-checked.

**Non-Goals:**
- Auto-update, nightly channels, or package managers beyond npm and Homebrew.
- Code signing / notarisation of macOS binaries in v0.1 (cosign + checksums cover integrity).
- The npm package and its checksum table (`add-npm-launcher`), the demo session (`add-demo-session`).

## Decisions

- **GoReleaser v2** (MIT) for builds, raw binaries, archives, checksums, SBOM (Syft, Apache-2.0) and cosign signing. Alternative: hand-written release scripts; rejected (more surface, less reproducible). Pinned to v2.20.3 in the workflows; `goreleaser check` runs in CI.
- **Raw binary plus archive per platform** (user decision 2026-11-28, ADR-029). Two `archives` entries over the same build: `formats: [binary]` named `specwave_<version>_<os>_<arch>` (GoReleaser appends `.exe` on Windows), and `tar.gz`/`zip` with `LICENSE` and `README.md`. One `checksums.txt` covers both. Alternative: archives only; rejected, the launchers would need `tar`/`unzip` to re-verify a cached copy.
- **Content-reproducible binaries (ADR-039).** `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false`, `-ldflags "-s -w -X main.version=<version>"` and nothing else; Go pinned exactly in `.go-version` (1.27.4), Node in `.node-version`, pnpm by `packageManager`, `--frozen-lockfile`. A binary then depends only on source content, version and toolchain, not on which commit, merge strategy or clock built it. Archive and file mtimes use `{{ .CommitTimestamp }}` (`SOURCE_DATE_EPOCH` semantics) so archives are stable too, although only raw binaries are pinned. Rejected: `-X main.commit`/`main.date` in release builds; the pin commit would change them. A release build therefore prints `commit none, built unknown`; the tag and the provenance attestation name the commit. `make build` keeps commit and date for local builds.
- **Build → pin → tag.** (1) A pull request sets the version in `.claude-plugin/plugin.json` (and `npm/package.json` once it exists). (2) Its CI `snapshot` job builds exactly what the release builds and uploads a `release-candidate` artifact containing `checksums.txt`, the raw binaries, and `pinned-checksums.txt` (the output of `scripts/pin-checksums.sh`). (3) A commit on the same PR replaces `bin/checksums.txt` with that file; CI rebuilds and, because the PR touches `bin/checksums.txt`, fails unless every pin matches. (4) After merge, with the user's approval, the merge commit is tagged `v<version>`. (5) `release.yml` rebuilds; a GoReleaser post-build hook fails the run if any raw binary differs from `bin/checksums.txt`. Alternative: point the marketplace at a later commit than the tag (suggested in the plugin design); rejected, the plugin and the tag would describe different trees. Alternative: let the release job commit the pins; rejected, it needs write access to `main` from a tag job and the tagged tree would not pin itself.
- **Two workflows, tag-only release.** `ci.yml` runs on pull requests and branch pushes (not tags) and as `workflow_call`. `release.yml` runs only on `v*.*.*` tags: version check → CI gates (called, `require-demo` for non-prerelease tags) → GoReleaser into a **draft** release → verify (`checksums.txt`, pins, cosign bundle, binary version) → `actions/attest-build-provenance` over `checksums.txt` → publish the draft. The job uses the `release` environment so the user can require a reviewer. A gate failure leaves at most a draft, which is not public.
- **Keyless cosign over a long-lived key.** No secret to leak; the identity is `https://github.com/santekno/specwave/.github/workflows/release.yml@refs/tags/v<version>`, issuer `https://token.actions.githubusercontent.com`. cosign v3 bundle format: `checksums.txt.sigstore.json`.
- **Least privilege.** Workflows default to `permissions: {}`/`contents: read`; only the release job gets `contents: write`, `id-token: write`, `attestations: write`. `persist-credentials: false` on every checkout.
- **Pinned actions, Dependabot.** Every `uses:` is a 40-hex SHA with a `# vX.Y.Z` comment; the Alpine container is pinned by digest. `.github/dependabot.yml` updates `github-actions` and `gomod` weekly. A Go test (`scripts/releasecheck`) fails on any unpinned `uses:` or undigested image, so `make test` enforces it.
- **Name constant.** `.goreleaser.yaml` has `project_name: specwave` and the shell scripts `name=specwave`; GoReleaser cannot read a Go constant, so `scripts/releasecheck` tests every copy against `internal/brand.Name` (R6), the same approach PR #12 takes for the plugin copies.
- **CI gaps closed here.** A non-race `go test -count=1 ./...` (wall-clock and scale bounds such as the store's 100k-event recovery and NFR-02 RSS are only meaningful without `-race`), `go test -count=1 -v -run TestBinaryColdStartToHealthz ./cmd/specwave` so NFR-03 samples appear in the log, `shellcheck` over `bin/specwave` (when present) and `scripts/*.sh`, actionlint, every `web/e2e/playwright.*.config.ts` against the built binary, a minimum-Go job on the `go.mod` version.
- **Install matrix.** `scripts/install-test.sh` on macOS arm64 (`macos-latest`) and amd64 (`macos-15-intel`), Linux amd64 (`ubuntu-latest`), Linux arm64 (`ubuntu-24.04-arm`), Alpine musl (container on Linux amd64), Windows (`windows-latest`, Git Bash): checksums, archive equals raw binary, `scripts/install.sh` from a `file://` release (Unix), `specwave version`, `serve --port 0 --detach`, `GET /healthz`, `stop`, then the demo check. The headless `specwave demo` replay and its comparison with `testdata/sessions/demo.expected.json` belong to `add-demo-session` (user decision 2026-11-30). Until `specwave demo` and that file exist, the step prints `demo replay skipped: add-demo-session not merged` on pull requests and fails under `SPECWAVE_REQUIRE_DEMO=1` (non-prerelease tags); once both exist the script fails until that change wires the comparison, so the gate cannot silently pass.
- **Homebrew is optional, post-v0.1 (user decision 2026-11-30).** `.goreleaser.yaml` has no `brews` or `homebrew_casks` block, so a release never needs a tap token and never pushes to another repository; `scripts/releasecheck` fails if one is added without a guard on `HOMEBREW_TAP_TOKEN`. Rejected for now: a cask block with `skip_upload` unless the token is set, because GoReleaser pushes the cask in its publish phase, before `release.yml` has verified and published the draft, so the tap would point at a draft. `docs/RELEASING.md` holds the steps and the ordering caveat for whoever adds it.
- **Licences.** Every new tool and action is MIT or Apache-2.0 (Proposal Impact). ShellCheck (GPL-3.0) runs only as the copy preinstalled on `ubuntu-latest`, under the CI-only exception (user decision 2026-11-30, ADR-040, TRD §14).
- **First-release items deferred (user decision 2026-11-30).** Required reviewers on the `release` environment and a prerelease test tag that proves signing and attestation end to end are steps in the `docs/RELEASING.md` first-release checklist, not part of this change's verification.

## Flows

Rendering check: `npx -y @mermaid-js/mermaid-cli` over this file, 2026-11-30: `OK add-release-pipeline (6 diagrams)`.

### HLD

What a release touches; the workflows, GoReleaser config, release scripts and installer are new, the launchers and pin script come from `add-claude-code-plugin` (decision: build → pin → tag).

```mermaid
flowchart LR
  pr["pull request"] --> ci["ci.yml (extended)"]
  ci --> cand[("release-candidate artifact NEW")]
  cand --> pin["scripts/pin-checksums.sh (PR #12)"]
  pin --> sums[("bin/checksums.txt (PR #12)")]
  dev(["Maintainer, with user approval"]) --> tag["git tag vX.Y.Z"]
  tag --> rel["release.yml NEW"]
  rel --> gr["GoReleaser .goreleaser.yaml NEW"]
  gr --> raw[("5 raw binaries")]
  gr --> arc[("5 archives")]
  gr --> cs[("checksums.txt")]
  gr --> sig[("checksums.txt.sigstore.json")]
  gr --> sbom[("SBOMs")]
  rel --> att[("provenance attestation")]
  raw --> ghr["GitHub Release"]
  arc --> ghr
  ghr --> plug["bin/specwave launchers"]
  sums --> plug
  ghr --> sh["scripts/install.sh NEW"]
  ghr --> npm["npm launcher (add-npm-launcher)"]
  ghr -.-> brew["Homebrew tap (optional, post-v0.1)"]
```

### LLD

The tag-to-publish sequence; publishing is the last step and the pin check runs inside the build (decisions: tag-only release, content-reproducible binaries).

```mermaid
sequenceDiagram
  participant M as Maintainer
  participant R as release.yml
  participant C as ci.yml (called)
  participant G as GoReleaser
  participant S as Sigstore
  participant H as GitHub Release
  M->>R: push tag vX.Y.Z, only with user approval
  R->>R: scripts/release-version.sh --tag vX.Y.Z
  R->>C: lint, tests, e2e, snapshot, install matrix (require-demo)
  C-->>R: all green
  R->>G: release --clean (make web, then 5 builds)
  G->>G: post hook per binary: size, CGO_ENABLED=0, sha256 equals bin/checksums.txt
  G->>G: raw binaries, archives, checksums.txt, SBOMs
  G->>S: cosign sign-blob checksums.txt (keyless OIDC)
  G->>H: upload to draft release
  R->>R: scripts/release-check.sh dist --pinned, cosign verify-blob
  R->>H: attest-build-provenance over checksums.txt
  R->>H: gh release edit --draft=false (publish)
```

How CI decides whether the pins are enforced (decision: build → pin → tag).

```mermaid
flowchart TD
  b["snapshot build of plugin.json version"] --> f{"bin/checksums.txt present?"}
  f -- no --> n1["notice: launcher pins not in tree yet"]
  f -- yes --> p{"lines for this version?"}
  p -- no --> n2["notice: not pinned; upload pinned-checksums.txt"]
  p -- yes --> e{"equal to the build?"}
  e -- yes --> ok["pins match"]
  e -- no --> s{"PR changes a pin line of bin/checksums.txt, or release?"}
  s -- yes --> fail["fail, name asset, built and pinned sha"]
  s -- no --> w["warning: pins describe the released build"]
```

### User flow

A user verifying what they installed (NFR-12).

```mermaid
flowchart LR
  a["Download archive, checksums.txt, checksums.txt.sigstore.json"] --> b["cosign verify-blob with release.yml identity"]
  b --> c["sha256 of the archive matches checksums.txt"]
  c --> d["gh attestation verify --repo santekno/specwave"]
  d --> e["Install and run specwave version"]
```

### System flow

Build order inside one release run, and the order of the bootstrap across PR, merge and tag (decisions: reproducibility, build → pin → tag).

```mermaid
flowchart LR
  v["PR: version in plugin.json"] --> cs["CI snapshot: pinned Go, frozen lockfile, make web, go build -trimpath -buildvcs=false"]
  cs --> art["release-candidate artifact"]
  art --> pc["PR commit: bin/checksums.txt from pinned-checksums.txt"]
  pc --> strict["CI rebuild, strict pin check"]
  strict --> merge["merge"]
  merge --> tag["tag, user approval"]
  tag --> rb["release rebuild, post hook pin check"]
  rb --> sign["cosign, attestation"]
  sign --> pub["publish draft"]
```

### Data stores

The files a release reads and writes and which channel reads each. No runtime store (`events.jsonl`, `meta.json`, `server.json`, `config.yaml`, transcripts, projection, browser store) is read or written; the install test's `serve` uses a scratch project directory.

```mermaid
flowchart LR
  pj[("plugin.json version")] --> gr["GoReleaser"]
  gr --> raw[("raw binaries")]
  gr --> arc[("archives")]
  gr --> sums[("checksums.txt")]
  sums --> sig[("checksums.txt.sigstore.json")]
  gr --> sbom[("SBOMs")]
  raw --> ghr[("GitHub Release")]
  arc --> ghr
  sums --> ghr
  sig --> ghr
  sbom --> ghr
  sums -- "pin-checksums.sh, before the tag" --> pins[("bin/checksums.txt")]
  pins --> launch["bin/specwave, bin/specwave.ps1"]
  ghr --> launch
  ghr --> installer["scripts/install.sh checks checksums.txt"]
  sums -. "add-npm-launcher" .-> npmpin[("npm checksums")]
```

## Risks / Trade-offs

- [Reproducibility breaks across runs: toolchain drift, a non-deterministic web build] → Go pinned in `.go-version`, Node in `.node-version`, pnpm by `packageManager`, frozen lockfile; the strict pin check on the pin PR detects drift before any tag, and the release hook detects it again.
- [Main moves between the pin PR and the tag] → Tag the pin PR's merge commit; a tag on any tree whose binaries differ fails in the post hook and publishes nothing.
- [Window between merging the pins and publishing] → A user installing the plugin from `main` in that window gets the launchers' fail-open "cannot download" line until the release is public; documented in `docs/RELEASING.md`.
- [Windows, macOS Intel and musl runners are slow or retired] → 15 minute budget per leg; runner labels are one line each to change.
- [Keyless signing depends on Sigstore availability] → The release fails before publish; rerun the job. Nothing publishes unsigned.
- [ShellCheck is GPL-3.0] → Runner-provided copy only, CI-only exception (ADR-040).
