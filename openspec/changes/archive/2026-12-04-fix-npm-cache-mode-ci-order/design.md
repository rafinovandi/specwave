# Design

## Context

Three programs share one cached binary, `${XDG_CACHE_HOME:-$HOME/.cache}/specwave/<version>/specwave` (`.exe` on Windows): the npm launcher (`npm/lib/launcher.js`, ADR-046), the POSIX plugin launcher (`bin/specwave`) and the PowerShell plugin launcher (`bin/specwave.ps1`, which also runs on Linux and macOS under `pwsh`; ADR-029). Today:

- All three create the folders `0700` and refuse an existing `specwave/` or `<version>/` folder that is a link, belongs to someone else, or is writable by group or others (`checkPrivateDir`, `private_dir`, `Test-PrivateDir`).
- All three `chmod` the verified download `0755` before the rename (`npm/lib/launcher.js` around line 246, `bin/specwave` line 284, `bin/specwave.ps1` line 340). The npm launcher also `chmod`s a cached file `0755` when it has no execute bit (line 195).
- None looks at the mode or the owner of a cached file. The checks on a cache hit are "regular file, not a link" and the SHA-256. The download temp file is `0600` from npm `download.js` and `mktemp` (Corrected 2026-12-04, archive docs sweep: the `FileMode.CreateNew` temp file of `bin/specwave.ps1` under `pwsh` off Windows is .NET's default `0666` masked by the umask, `0644` under umask `022`, inside the version folder already checked to be this user's `0700` folder).
- ARCHITECTURE §10 step 4 says "Then `chmod 0755`", and the §11 threat row says "The cache directory is `0700`, the binary `0755`". ADR-029 and ADR-046 do not state the file mode.

A folder with mode `0755` that the user owns still blocks other users from writing new names, but it does not stop them from writing into an existing file whose own mode allows it. Verifying a hash and then executing is a time-of-check to time-of-use pair; a file that others can write widens that window to anyone with an open handle.

CI: `ci.yml` job `lint and test` runs `make lint test WEB_CHECKS=0` and `go test -count=1 ./...` before `make build`. `internal/web/export_test.go` `TestExportTemplate` branches on `built` from `web.ExportTemplate()`: placeholder gives a light check and a `t.Log`, a built page gets the hash check. The Makefile's `all` target is `lint test build`. The Go minimum-version job builds nothing from the web on purpose.

## Goals / Non-Goals

**Goals:**
- One mode for the cached binary, `0700`, written by every launcher and checked by every launcher, so a binary cached by one is accepted by the others.
- A cached binary that someone else can modify is never executed.
- No existing cache is bricked: a `0755` binary from an earlier launcher keeps working and is tightened.
- `TestExportTemplate` checks the built page in CI, and cannot silently go back to the placeholder.

**Non-Goals:**
- Hard-link count, file ACLs, extended attributes, or the quarantine flag of a cached file.
- Windows mode bits (none exist) or Windows ACL inspection.
- Changing the order or content of the pinned-checksum checks, the download, or the `PATH` rule.
- Making every Go test strict about the built bundle; only the export template test gains a strict mode.

## Decisions

- **The cached binary is `0700`.** Owner read, write, execute matches the `0700` folder it lives in and SEC-05's rule for runtime files, and nothing in the product needs another user to run the user's cached binary. Alternatives rejected: keep `0755` and add only the writable check (the readable and executable bits for everyone are not needed, and "one mode" is simpler to state, test and document); `0500` (no gain against others, and the owner can `chmod` it anyway; it breaks the `cp` that `npm/README.md` tells a user to do when a download failed by hand).
- **A cached binary that another user owns, or that group or others can write, is deleted and not run; it is not repaired.** The check runs before the hash. A writer who held a handle while the file was writable can write after a repair and after the hash, so its content is untrusted whatever its hash was a moment ago; deleting gives the next download a fresh inode. This is the rule already used for a hash mismatch and a non-regular file. The npm launcher exits 1 (ADR-046: it does not fail open) with the path and the mode; the plugin launchers delete and go on to the download step, and for `hook` (never downloads) fail open silently. Alternative rejected: `chmod go-w` and continue (the handle problem above).
- **A cached binary that nobody else can write but whose mode is not `0700` is tightened to `0700` after its hash matches.** This is the `0755` every earlier launcher wrote, so refusing it would turn every existing cache into a re-download (and break the offline second run for current users). Nobody else can have written such a file, so verifying first and then `chmod` is safe. If the `chmod` fails (file owned by another user is already refused above, so this is rare: read-only filesystem), npm exits 1 and the plugin launchers fail open; neither runs it. Alternative rejected: leave `0755` in place (the launchers would then write one mode and accept two, which is what the brief asked to settle).
- **The owner check is part of the file check.** The folder check already requires the user to own the folder; a file owned by someone else inside it (left from an earlier looser folder mode) could be written by that user. Same rule as the folder: not this user's, not used. npm uses `lstat` uid against `process.getuid()`; the shell launchers read the owner from `ls -ldn`, as `private_dir` does.
- **Detection in the shell launchers reuses the `ls -ldn` parse of `private_dir`.** A new `private_file` helper accepts only a type `-` entry, owned by `id -u`, with no write bit in the group or other triplet; a second match on the first ten characters (`-rwx------`, any suffix) decides whether to `chmod 700`. Alternatives rejected: `stat` (GNU and BSD flags differ), `find -perm` (portable, but a second parse style next to the one already tested, with the same one fork). PowerShell does the same through `ls -ldn` off Windows (`Test-PrivateFile`), as `Test-PrivateDir` does; `Test-Runnable`, which also vets `PATH` candidates, is left alone because a `PATH` binary is trusted by its version string (ADR-029).
- **Windows is unchanged in effect.** There are no mode bits; `fs.chmodSync`, `chmod` and the new checks are skipped there (`WINDOWS` in npm, `$onWindows` in PowerShell), and the folder's inherited ACLs apply, the stance ARCHITECTURE §9 takes for the store.
- **New ADR-069, no new risk.** The rule (file mode, delete-not-repair, tighten-looser) is a security decision about the shared cache that two launchers must keep in step; ARCHITECTURE §16 records it, with ADR-029 and ADR-046 pointing to it. ADR-067 and ADR-068 are other changes' reserved numbers; the gap is intentional.
- **CI: build first, then test, and a strict flag.** `make build` and `make smoke` move before `make lint test WEB_CHECKS=0` in `lint and test`, so every Go test in that job embeds the built dashboard and export page (the bundle the release ships). `lint`'s `go vet` and licence check do not depend on the order. Build failures now surface before test failures, which costs nothing because both gate the job. Moving the step alone can silently regress, so `TestExportTemplate` also gets a test-binary flag, `-require-built-export` (declared with the standard `flag` package in `internal/web/export_test.go`): when set and the template is the placeholder, the test fails with "run pnpm --dir web build". The Makefile target `test-built` runs `go test -count=1 -run '^TestExportTemplate$' ./internal/web/ -args -require-built-export`; `all` becomes `lint build test test-built`, and CI runs `make test-built` right after the build step. Alternatives rejected: an environment variable like `SPECWAVE_REQUIRE_DEMO` (`internal/config` warns about unknown `SPECWAVE_*` variables, and the reserved list is a user-visible contract, CONFIG.md); grepping the verbose log for "export bundle not built" (couples CI to a log sentence); a post-build run only (leaves the race and non-race runs half-checked and the order trap in place); a build tag (needs a second compile of the package for no gain).
- **The `go.mod minimum Go` job stays on the placeholder.** It has no Node and its job is the old-compiler check; the test passes there without the flag.
- **No new dependency.**

## Flows

### HLD

The parts the change touches: the three launchers that share one cache, the cache folder, the release host, and the CI path that builds the web bundle and tests the export page. New or edited parts are marked.

```mermaid
flowchart LR
  user["engineer: npx @santekno/specwave, or the plugin hook or skill"]
  npm["npm launcher, npm/lib/launcher.js: EDITED"]
  sh["plugin launcher bin/specwave: EDITED"]
  ps["plugin launcher bin/specwave.ps1: EDITED"]
  cache[("cache: specwave/version/specwave, mode 0700")]
  host["GitHub release host, HTTPS only"]
  bin["specwave binary"]
  user --> npm
  user --> sh
  sh -. "Git Bash hand-over" .-> ps
  npm <--> cache
  sh <--> cache
  ps <--> cache
  npm -. "first run" .-> host
  sh -. "first run, never for hook" .-> host
  cache --> bin
  ci["ci.yml lint and test: EDITED, build before tests"]
  make["Makefile test-built: NEW"]
  webbuild["pnpm web build: export page staged in internal/web/bundle/export/dist"]
  tmpl["internal/web TestExportTemplate with -require-built-export: EDITED"]
  ci --> webbuild
  ci --> make
  make --> tmpl
  webbuild --> tmpl
```

### LLD

Three flows change. First, what the npm launcher does with a cached file; the diagram after it shows the plugin launchers, which make the same decisions but end in exit 0.

```mermaid
flowchart TD
  s["run(): folders checked private"] --> l["lstat the cached file"]
  l -- "missing" --> dl["download to a 0600 temp file"]
  l -- "link or not a regular file" --> d1["delete, exit 1, run again to fetch"]
  l -- "regular file" --> o{"owned by this user, and no group or other write bit?"}
  o -- "no" --> d2["delete, exit 1: path and mode named, not run"]
  o -- "yes" --> h{"SHA-256 equals the pin?"}
  h -- "no" --> d3["delete, exit 1: expected and actual"]
  h -- "yes" --> m{"mode is exactly 0700?"}
  m -- "yes" --> run["run it"]
  m -- "no, for example 0755" --> c{"chmod 0700 works?"}
  c -- "yes" --> run
  c -- "no" --> d4["exit 1, not run"]
  dl --> v{"download SHA-256 equals the pin?"}
  v -- "no" --> d5["delete temp, exit 1"]
  v -- "yes" --> cm["chmod 0700, rename into place"]
  cm --> run
```

The plugin launchers on a cache hit, where every failure ends in exit 0 and `hook` never downloads.

```mermaid
flowchart TD
  a["cache file exists"] --> r{"regular file, not a link, owned by this user, no group or other write bit?"}
  r -- "no" --> rm["rm -f the copy"]
  r -- "yes" --> hs{"SHA-256 equals the pin?"}
  hs -- "no" --> rm
  hs -- "yes" --> md{"mode is -rwx------?"}
  md -- "yes" --> go["exec, or run as a child for hook"]
  md -- "no" --> ch{"chmod 700 works?"}
  ch -- "yes" --> go
  ch -- "no" --> fo["one stderr line, exit 0, silent for hook"]
  rm --> hk{"hook?"}
  hk -- "yes" --> fo
  hk -- "no" --> dl["download, verify, chmod 700, version check, rename"]
  dl --> go
```

The `lint and test` job after the change, in order; the strict test is the new step.

```mermaid
sequenceDiagram
  participant CI as ci.yml lint and test
  participant Web as pnpm web
  participant Mk as make
  participant Go as go test
  CI->>Web: install, lint, test
  CI->>Mk: make build
  Mk->>Web: pnpm --dir web build (dist, export page staged)
  Mk->>Go: go build dist/specwave
  CI->>Mk: make smoke
  CI->>Mk: make test-built
  Mk->>Go: TestExportTemplate -args -require-built-export
  Go-->>Mk: pass only if the built page has one script and a matching CSP hash
  CI->>Mk: make lint test WEB_CHECKS=0
  Mk->>Go: go test -race ./... against the built bundle
  CI->>Go: go test -count=1 ./...
```

### User flow

An engineer runs the launcher, and a maintainer pushes a change; the new outcomes are the refusal of a writable cached binary and the failing CI run when only the placeholder was tested.

```mermaid
flowchart LR
  e1["engineer runs npx @santekno/specwave serve"] --> e2{"cached binary there?"}
  e2 -- "no" --> e3["download, verify, cache as 0700"]
  e2 -- "yes, 0755 from an older version" --> e4["verified, tightened to 0700, runs offline"]
  e2 -- "yes, writable by others" --> e5["error names the file and mode, file deleted, exit 1"]
  e5 --> e6["engineer runs the command again: fresh 0700 copy"]
  e3 --> e7["dashboard on 127.0.0.1"]
  e4 --> e7
  e6 --> e7
  m1["maintainer pushes a pull request"] --> m2["CI builds the web bundle first"]
  m2 --> m3{"export page built and its CSP hash matches?"}
  m3 -- "yes" --> m4["green"]
  m3 -- "no, or only the placeholder" --> m5["red: run pnpm --dir web build, fix the hash"]
```

### System flow

One `npx` run on a cache hit, in order, and the CI job around the test; no hook route, SSE stream or `.specwave/` file takes part.

```mermaid
flowchart LR
  n1["bin/specwave.js"] --> n2["cacheRoot: absolute XDG_CACHE_HOME or HOME/.cache"]
  n2 --> n3["checkPrivateDir name and version folders"]
  n3 --> n4["lstat file: type, owner, mode"]
  n4 --> n5["SHA-256 of the file"]
  n5 --> n6["chmod 0700 when the mode differs"]
  n6 --> n7["spawn binary, stdio inherited, exit code returned"]
  c1["ci.yml: install web deps"] --> c2["lint web, test web"]
  c2 --> c3["make build, make smoke"]
  c3 --> c4["make test-built"]
  c4 --> c5["make lint test, go test without race"]
```

### Data stores

What each part reads or writes. No `events.jsonl`, `meta.json`, `server.json`, `config.yaml`, transcript, projection or browser store is involved.

```mermaid
flowchart LR
  pins[("npm/checksums.json and bin/checksums.txt")] --> launchers["npm and plugin launchers"]
  launchers <--> bin[("cache file, mode 0700, in a 0700 folder")]
  launchers -. "temp .specwave.download.*, mode 0600 (pwsh off Windows: umask), removed on every path" .-> tmp[("cache folder")]
  webdist[("web/dist-export and internal/web/bundle/export/dist/export.html: git-ignored build output")] --> test["TestExportTemplate"]
  placeholder[("internal/web/bundle/export/placeholder/export.html: committed")] -. "only without a build, and then not in strict mode" .-> test
```

Diagram check: each block above was rendered with the cached `@mermaid-js/mermaid-cli` (`mmdc`) before the artifact was finished (tasks.md 1.3).

## Risks / Trade-offs

- [A user's `chmod` or `umask` setup makes the file mode differ, so the launcher chmods on every run] → the check costs one `lstat` (npm) or one `ls` (shell); after the first tighten the mode is `0700` and no `chmod` runs.
- [`ls -ldn` output differs across systems (extended attribute marks `@` or `+`, SELinux dot)] → the shell tests match a prefix of the first ten characters and ignore the suffix; the plugin launcher suite already parses the same field for directories on macOS and Linux CI.
- [The plugin launchers delete a writable file and download on the next non-`hook` run, so an offline user loses the cache] → the file was not trustworthy; the message names the reason, and the next online run restores it. `hook` stays silent and fail-open.
- [A stricter Go test run (built bundle everywhere in `lint and test`) exposes a test that assumed the placeholder] → the apply run executes `go test -race ./...` after `make build` locally and in CI; any such test is made independent of the bundle, not skipped.
- [The new flag is forgotten when someone adds a second CI path] → the Makefile target is the one place that passes it, and `release-artifacts` carries the requirement.
- [A `0700` file blocks another user who shares a cache on purpose] → the folder rule already forbids a shared cache (owner only, no group or other write); no supported setup shares it.
- [Mermaid diagrams not rendered] → rendered with the cached `@mermaid-js/mermaid-cli` (tasks.md 1.3); if the tool is unavailable the task says so.

## Migration Plan

No data migration. A cache written by an earlier launcher (`0755`) is accepted after its checksum matches and is set to `0700` on its first use. Nothing is published by this change; the first release ships with the rule from the start. Rollback: revert the commit; `0700` binaries stay valid for the old launchers (an owner-only executable still runs for its owner).
