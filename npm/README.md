# @santekno/specwave

Launcher for **Specwave for OpenSpec**, a local, real-time dashboard for OpenSpec changes and the sub-agents working on them. This package downloads the `specwave` binary for your platform, checks its SHA-256, and runs it.

> **Not SpecWeave.** This project is unrelated to [SpecWeave](https://spec-weave.com/) (`specweave` on npm). Specwave for OpenSpec is published under the `@santekno` scope, and is independent of OpenSpec and Fission AI.

## Use

```bash
npx @santekno/specwave serve      # live dashboard on 127.0.0.1:4777
npx @santekno/specwave --demo     # replay a bundled session, no agent needed
npx @santekno/specwave version    # specwave 0.1.0 (...)
```

A bare `npx @santekno/specwave` passes no arguments: the binary prints its usage and exits `2`, and the launcher exits with that code. Add `serve` for the dashboard or `--demo` for the demo.

Every argument, the standard streams, signals (`Ctrl-C`) and the exit code go to the binary unchanged. On Windows the console sends `Ctrl-C` to the binary itself, so the launcher forwards nothing there; it waits for the binary to shut down and returns its exit code. A global install (`npm install -g @santekno/specwave`) gives the shorter command `specwave`.

Needs Node 18 or later. The package has no dependencies and no install script: nothing runs when it is installed, and nothing is compiled, ever.

## What it does on a run

1. Maps your OS and CPU to one of `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, `windows/amd64` (Windows on Arm uses the amd64 build). Any other platform prints a message and exits 1.
2. Looks for `specwave` in the cache folder (below), computes its SHA-256 and compares it with the value pinned in this package's `checksums.json`.
3. If there is no cached copy, downloads `specwave_<version>_<os>_<arch>` (`.exe` on Windows) over HTTPS from the GitHub release `https://github.com/santekno/specwave/releases/download/v<version>/`, into a temporary file in the cache folder, checks its SHA-256, and only then renames it into place.
4. Runs the binary.

A binary whose SHA-256 does not match, downloaded or cached, is **deleted and never run**: the launcher prints the expected and the actual checksum and exits 1. The checksums are pinned in the package, not fetched next to the binary, so a compromised download host cannot forge both.

After the first run the binary starts from the cache with no network access. The launcher never checks for updates and sends nothing anywhere; the one request it makes is the download of the release asset.

## Cache

```text
${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/specwave        (specwave.exe on Windows)
```

On Windows `$HOME` is your user profile. The Claude Code plugin launcher uses the same folder, so both share one verified binary per version. The launcher uses the folders only when they are real directories (not links) that belong to you and that nobody else can write.

The binary is stored owner-only (`0700`). A cached copy that another user owns or that group or others can write is **deleted and not run**: the launcher names the path and its mode and exits 1, and the next run downloads a fresh copy. A copy that is looser but not writable by others (the `0755` of an earlier version) is set to `0700` once its checksum matches. On Windows there are no mode bits, and these checks are skipped.

Remove the folder `specwave/<version>` to force a fresh download.

## Proxies, mirrors and manual downloads

- `HTTPS_PROXY` (or `https_proxy`) and `NO_PROXY` are honoured, through an HTTP `CONNECT` tunnel.
- `SPECWAVE_RELEASE_BASE_URL` replaces `https://github.com/santekno/specwave/releases/download` for a mirror. It must be an HTTPS URL, TLS is always verified (use `NODE_EXTRA_CA_CERTS` for a private CA), and the pinned checksums still apply.
- If the download fails, the message names the URL. Download that file by hand, check that its SHA-256 equals the value in the message, and save it as the cache path in the message. Then make it owner-only (`chmod 700 <path>`; not needed on Windows): a copy that group or others can write, as `0664` is under the common `umask 002`, is deleted and not run. The next run uses it.

## Verify a release yourself

The binaries are built from this repository by GitHub Actions. `checksums.txt` of each release is signed with cosign (keyless) and every file in it carries a GitHub build provenance attestation. To check the binary this launcher runs, using the cached file or a manual download:

```bash
v=0.1.0
base=https://github.com/santekno/specwave/releases/download/v$v
curl -fsSLO "$base/checksums.txt"
curl -fsSLO "$base/checksums.txt.sigstore.json"

cosign verify-blob \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/santekno/specwave/.github/workflows/release.yml@refs/tags/v$v" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  checksums.txt

# the pinned value in this package equals the signed one
grep "specwave_${v}_linux_amd64$" checksums.txt
node -p "require('@santekno/specwave/checksums.json').assets['specwave_${v}_linux_amd64']"

gh attestation verify "$HOME/.cache/specwave/$v/specwave" --repo santekno/specwave \
  --signer-workflow santekno/specwave/.github/workflows/release.yml --source-ref "refs/tags/v$v"
```

The package itself is published from the same workflow with npm provenance; `npm audit signatures` checks it.

## More

Documentation, the release procedure and the security policy are in the [repository](https://github.com/santekno/specwave). Licence: MIT.
