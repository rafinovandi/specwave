# Releasing Specwave

This is the release procedure for Specwave for OpenSpec: one SemVer version for the Claude Code plugin, the binary, and the npm package, built by GoReleaser on a version tag (ARCHITECTURE.md §14, ADR-029, ADR-039; TRD FR-03, NFR-04, NFR-08, NFR-12, §11).

**Approval gate.** Nothing in this document is run without the maintainer's explicit go-ahead for that release: no tag is pushed, no release is created or published, no npm package or Homebrew formula is published. The `release` job also runs in the `release` GitHub environment; configure it under *Settings → Environments → release* with required reviewers, so a second approval is needed before anything is signed or uploaded.

## What a release contains

For each of darwin/arm64, darwin/amd64, linux/amd64, linux/arm64, and windows/amd64:

| Asset | Used by |
|---|---|
| `specwave_<version>_<os>_<arch>` (`.exe` on Windows), the raw binary | the plugin launchers `bin/specwave` and `bin/specwave.ps1` |
| `specwave_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows), with `LICENSE` and `README.md` | `scripts/install.sh`, Homebrew, manual installs |
| `<archive>.sbom.json`, SPDX SBOM by Syft | auditing |

Plus `checksums.txt` (SHA-256 of every file above), `checksums.txt.sigstore.json` (cosign keyless signature bundle issued to `release.yml` for the tag), and a GitHub build provenance attestation for every file in `checksums.txt`.

Release binaries are built with `CGO_ENABLED=0 -trimpath -buildvcs=false -ldflags "-s -w -X main.version=<version>"` and the Go version in `.go-version` (today 1.27.4; `go.mod` keeps its lower minimum, 1.23, which the `go.mod minimum Go` CI job still builds and tests). They carry no commit and no build date, so `specwave version` prints `specwave <version> (commit none, built unknown, go… <os>/<arch>)`; the tag and the attestation identify the commit (ADR-039). Building the same source content with the same version and toolchain gives byte-identical binaries, whatever the commit, the path, or the clock.

## Why the checksums are pinned before the tag

The plugin launchers run a downloaded or cached binary only when its SHA-256 equals the line in `bin/checksums.txt` (ADR-029). Users install the plugin from the repository, so the pins must be in the tree that is tagged. A release cannot write them into its own commit, so the order is **build → pin → tag**, and the tag build must reproduce the pinned binaries.

## Steps

1. **Prepare.** On a branch `release/v<version>`, set `"version"` in `.claude-plugin/plugin.json` (and in `npm/package.json` once `add-npm-launcher` ships it). Update anything else the release needs. Open a pull request.
2. **Build the candidate.** CI's `release snapshot` job builds exactly what the release builds and uploads the `release-candidate` artifact: the raw binaries, the archives, `checksums.txt`, the SBOMs, and `pinned-checksums.txt` (the output of `scripts/pin-checksums.sh` for that `checksums.txt`). Its log says `specwave <version> is not pinned yet`.
3. **Pin.** Download `release-candidate` from that run, and on the same branch replace `bin/checksums.txt`:

   ```bash
   rc=$(mktemp -d)
   gh run download <run-id> --name release-candidate --dir "$rc"
   scripts/pin-checksums.sh "$rc/checksums.txt"   # writes bin/checksums.txt
   scripts/pin-npm-checksums.sh                   # writes npm/checksums.json from bin/checksums.txt
   git diff bin/checksums.txt npm/checksums.json
   ```

   The npm launcher pins the same binaries as the plugin launchers (ADR-046). `make lint` and CI fail when `npm/checksums.json` differs from `bin/checksums.txt`, and the release run requires it to equal the release's `checksums.txt`, so commit both files together.

   Push the commit. Because the pull request now changes the pin lines of `bin/checksums.txt` (a header-only edit does not count), CI rebuilds and **fails unless every pin equals the rebuilt binary** (`release-check: notice: bin/checksums.txt pins all five specwave <version> binaries and they equal this build`). Change nothing else after pinning; any source change needs a new pin.
4. **Check the release gate.** Every P0 requirement is covered by an archived change, the install matrix is green on all six legs, and for a non-prerelease version the demo replay check passes (`scripts/demo-check.sh`, step 6 of `scripts/install-test.sh`, required by `SPECWAVE_REQUIRE_DEMO=1`). Review the checklist below.
5. **Merge** the pull request (merge, squash, or rebase: the binaries depend on content, not on commits). Do not merge anything else before tagging.
6. **Tag, with the user's approval.** Tag the commit that is now `main`:

   ```bash
   git switch main && git pull --ff-only
   git tag -a v<version> -m "specwave <version>"
   git push origin v<version>
   ```

7. **Release run.** `release.yml` then:
   1. checks that the tag, `plugin.json`, and `npm/package.json` carry one version, and names both values when they differ;
   2. runs every CI gate (`ci.yml` as a called workflow) with strict pins and, for a version without a prerelease suffix, the demo check required;
   3. builds the web bundle in a job without release permissions;
   4. in the `release` environment, runs GoReleaser into a **draft** release; a post-build hook fails the run on a binary of 25 MB or more, a cgo build, a VCS stamp, or a SHA-256 that differs from `bin/checksums.txt`;
   5. re-checks every asset against `checksums.txt` and the pins, requires `npm/checksums.json` to equal that `checksums.txt` (`scripts/pin-npm-checksums.sh --check --strict`), verifies the cosign bundle against the workflow identity, attests provenance for every file in `checksums.txt`;
   6. publishes the draft;
   7. only when the repository variable `NPM_PUBLISH` is `true`, and after the reviewers of the `npm` environment approve: the `npm` job re-checks the pins against the published `checksums.txt`, runs `node --test npm/spec/*.test.js`, and runs `npm publish ./npm --provenance --access public` (a prerelease version goes to the `next` tag). Without the variable the job is skipped and nothing reaches npm.

   A failure anywhere leaves at most a draft, which is not public. Delete the draft and the tag only with the user's approval, fix, and start again from step 1 or 3.
8. **After the release.** Users who installed the plugin from `main` between steps 5 and 7 saw the launcher's fail-open line (`cannot download …`) until the release became public; it works from then on. Later commits change the binaries but not the pins: the pins keep describing the released version until the next release, and CI reports that as a warning, not a failure.

To reproduce a candidate locally, use the Go in `.go-version` (for example `GOTOOLCHAIN=go$(cat .go-version)`) and run `make release-snapshot GORELEASER=<goreleaser v2>`; the assets land in `dist/release/assets`, and `scripts/install-test.sh dist/release/assets` runs the install test on this machine. Only CI's candidate is used for pinning.

## Release checklist

- [ ] **R6 naming checkpoint (blocks the first npm publish).** Do not run the first `npm publish` until the maintainer re-confirms the TRD R6 naming decision (TRD header note, RESEARCH.md §8, ADR-015, TRD §13 R6): the package is `@santekno/specwave`, never the unscoped `specwave`; the name constant (`internal/brand.Name`, and the copies `scripts/releasecheck` and the plugin tests check) matches it; the README and the site carry the "Not SpecWeave" notice.
- [ ] The plugin, the binary, and the npm package carry the same SemVer version (`scripts/release-version.sh --tag v<version>` prints it).
- [ ] `npm/checksums.json` pins the same five binaries as `bin/checksums.txt` (`scripts/pin-npm-checksums.sh --check --strict`), and `make release-snapshot npm-dry-run` (or CI's `release snapshot` job) packed the package and ran `npm publish --dry-run`.
- [ ] The `npm install test` CI legs are green on all five platforms (the packed package, run with `npx`, downloads, verifies, caches, runs offline the second time, and refuses a tampered binary).
- [ ] `bin/checksums.txt` pins all five binaries of this version, and the pin pull request's CI was green.
- [ ] Release checksums are signed and an SBOM is attached to the release (TRD §14).
- [ ] The demo session replays on every platform and a clean-machine install meets G1 (TRD §11 release gate).
- [ ] The `release` environment has required reviewers.

## First-release checklist

Deferred to the first release by user decision (2026-11-30). Do these once, before tagging v0.1.0, each with the user's approval.

### 1. Protect the `release` environment

The `release` job of `release.yml` runs in the `release` environment. Without protection rules GitHub creates it on first use with none, so a pushed tag would sign and upload with no second approval.

1. *Settings → Environments → New environment*, name `release`.
2. *Deployment protection rules*: tick **Required reviewers**, add the maintainer (and any second maintainer); tick **Prevent self-review** when there are two.
3. *Deployment branches and tags*: **Selected branches and tags**, add a tag rule `v*`.
4. Check it:

   ```bash
   gh api repos/santekno/specwave/environments/release \
     --jq '{protection: [.protection_rules[].type], policy: .deployment_branch_policy}'
   # expect "required_reviewers" and "branch_policy" in protection, custom_branch_policies: true
   gh api repos/santekno/specwave/environments/release/deployment-branch-policies --jq '.branch_policies[] | {name, type}'
   # expect {"name":"v*","type":"tag"}
   ```

### 1b. Prepare npm publishing (after the R6 naming checkpoint)

Nothing reaches npm until all of this is done, each step with the user's approval, and the first `npm publish` waits for the R6 naming checkpoint below.

1. *Settings → Environments → New environment*, name `npm`, with **Required reviewers** and the tag rule `v*`, as for `release`.
2. Create an npm automation token that can publish `@santekno/specwave` and store it as the secret `NPM_TOKEN` of the `npm` environment (not as a repository secret).
3. Set the repository variable `NPM_PUBLISH` to `true` (*Settings → Secrets and variables → Actions → Variables*). While it is unset, the `npm` job of `release.yml` is skipped.

### 2. Rehearse with a prerelease tag

A version with a prerelease suffix skips only the demo requirement; every other gate, the pin check, signing, SBOMs, and the attestation run as for v0.1.0. Use a branch that is **never merged**, so `main` keeps `0.1.0`:

1. `git switch -c release/v0.1.0-rc.1 origin/main`; set `"version": "0.1.0-rc.1"` in `.claude-plugin/plugin.json`; push the branch and open a draft pull request (CI runs only on branches and pull requests).
2. From that run's `release-candidate` artifact, pin: `scripts/pin-checksums.sh <dir>/checksums.txt`, commit, push; wait for the strict pin check to pass.
3. With the user's approval: `git tag -a v0.1.0-rc.1 -m "specwave 0.1.0-rc.1"` on the branch head, `git push origin v0.1.0-rc.1`; approve the `release` deployment when asked.
4. When the prerelease is published, verify it from a clean directory:

   ```bash
   v=0.1.0-rc.1
   base=https://github.com/santekno/specwave/releases/download/v$v
   for f in checksums.txt checksums.txt.sigstore.json "specwave_${v}_linux_amd64.tar.gz" "specwave_${v}_darwin_arm64"; do curl -fsSLO "$base/$f"; done
   cosign verify-blob --bundle checksums.txt.sigstore.json \
     --certificate-identity "https://github.com/santekno/specwave/.github/workflows/release.yml@refs/tags/v$v" \
     --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt   # "Verified OK"
   shasum -a 256 --ignore-missing -c checksums.txt                                         # every downloaded file OK
   gh attestation verify "specwave_${v}_linux_amd64.tar.gz" --repo santekno/specwave \
     --signer-workflow santekno/specwave/.github/workflows/release.yml --source-ref "refs/tags/v$v"   # exit 0
   gh attestation verify "specwave_${v}_darwin_arm64" --repo santekno/specwave \
     --signer-workflow santekno/specwave/.github/workflows/release.yml --source-ref "refs/tags/v$v"   # exit 0
   ```

   Also run the plugin launcher from a checkout of the rc branch with an empty cache, for example `env -i HOME="$(mktemp -d)" PATH=/usr/bin:/bin sh bin/specwave version`, and expect `specwave 0.1.0-rc.1 (commit none, built unknown, …)`.
5. Record the results in the release notes or the tracking issue. Keep the prerelease, or, with the user's approval, delete it: `gh release delete v0.1.0-rc.1 --cleanup-tag --yes`. Delete the branch.

### 3. Homebrew tap (optional, after v0.1)

Not needed for any release: `.goreleaser.yaml` has no Homebrew block, so no tap token is read and nothing is pushed elsewhere. To add it later:

1. Create the public repository `santekno/homebrew-tap`.
2. Create a fine-grained personal access token with **Contents: read and write** on `santekno/homebrew-tap` only, and store it as the secret `HOMEBREW_TAP_TOKEN` of the `release` environment (not as a repository secret).
3. In a change of its own: add a `homebrew_casks` block for the archives to `.goreleaser.yaml` with `skip_upload: '{{ if index .Env "HOMEBREW_TAP_TOKEN" }}false{{ else }}true{{ end }}'` and `repository.token: '{{ index .Env "HOMEBREW_TAP_TOKEN" }}'`, pass the secret to the GoReleaser step, and solve the ordering: GoReleaser pushes the cask in its publish phase, before `release.yml` has verified and published the draft. `scripts/releasecheck` fails on a Homebrew block whose `skip_upload` does not test `HOMEBREW_TAP_TOKEN`.
4. Verify on macOS: `brew install santekno/tap/specwave && specwave version`.

## Verifying a release (users)

```bash
v=0.1.0
base=https://github.com/santekno/specwave/releases/download/v$v
curl -fsSLO "$base/checksums.txt"
curl -fsSLO "$base/checksums.txt.sigstore.json"
curl -fsSLO "$base/specwave_${v}_linux_amd64.tar.gz"

cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/santekno/specwave/.github/workflows/release.yml@refs/tags/v$v" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt
sha256sum --ignore-missing -c checksums.txt          # macOS: shasum -a 256 --ignore-missing -c checksums.txt
gh attestation verify "specwave_${v}_linux_amd64.tar.gz" --repo santekno/specwave \
  --signer-workflow santekno/specwave/.github/workflows/release.yml --source-ref "refs/tags/v$v"
```

Or let the installer do the checksum check (and the signature check when `cosign` is on `PATH`):

```bash
curl -fsSL https://raw.githubusercontent.com/santekno/specwave/main/scripts/install.sh | sh -s -- --version $v
```

## Tooling and licences

All release tooling runs in CI or on the maintainer's machine; none of it is in the binary.

| Tool | Version | Licence |
|---|---|---|
| GoReleaser | v2.20.3 | MIT |
| cosign | v3.1.6 | Apache-2.0 |
| Syft (Anchore's prebuilt release, downloaded by exact URL and cosign-verified by `scripts/install-syft.sh`; CI only, never shipped) | v1.57.2 | Apache-2.0; its Go dependency tree includes MPL-2.0 and other licences, allowed for CI tools that never ship (user decision 2026-11-30, TRD §14, ADR-021) |
| actionlint (`go run`, not in `go.mod`) | v1.7.12 | MIT |
| Playwright, `@playwright/test` | lockfile | Apache-2.0 |
| axe-core, `@axe-core/playwright` (test-only, ADR-021) | lockfile | MPL-2.0 |
| ShellCheck (runner-provided on `ubuntu-latest`, not downloaded or distributed) | runner image | GPL-3.0, CI-only exception (TRD §14, ADR-040) |
| Actions: `actions/checkout`, `setup-go`, `setup-node`, `upload-artifact`, `download-artifact`, `attest-build-provenance`, `pnpm/action-setup`, `goreleaser/goreleaser-action` | pinned by SHA in the workflows | MIT |
| Action: `sigstore/cosign-installer` | pinned by SHA | Apache-2.0 |

Every action is pinned to a full commit SHA with a version comment, and the Alpine test image by digest; `scripts/releasecheck` fails `make test` otherwise. Dependabot (`.github/dependabot.yml`) proposes updates for GitHub Actions and Go modules weekly.
