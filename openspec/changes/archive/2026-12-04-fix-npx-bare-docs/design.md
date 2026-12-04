# Design

## Context

The npm launcher (`npm/bin/specwave.js`, `npm/lib/launcher.js`, ADR-046) runs the verified binary with `process.argv.slice(2)` and returns its exit code (FR-02). With no arguments it passes none. In `cmd/specwave/main.go`, `run` prints the usage to stderr and returns `exitUsage` (`2`) when `len(args) == 0`; only `serve` starts the server, and an interactive foreground `serve` opens the browser while `open_browser` is `true` (ADR-027, TRD §7.1). The documents were written as if a bare call were `serve`.

## Goals / Non-Goals

**Goals:**
- Every document that names the command for the live dashboard names `npx @santekno/specwave serve`, and says what a bare call does.
- The requirement and a test pin the behaviour the launcher already has: zero arguments pass through unchanged and the exit code comes back.

**Non-Goals:**
- Any change of code behaviour (user decision 2026-12-03).
- A default subcommand in the launcher or in the binary.

## Decisions

- **Change the documents, keep the code (user decision 2026-12-03).** Alternative rejected: make a bare call run `serve`, either in the launcher (a default argument) or in the binary (no-arguments means `serve`). It would break the launcher's rule of passing arguments unchanged (FR-02), make `npx` and an installed `specwave` behave differently, and change a CLI contract the TRD does not list.
- **Spec delta is a MODIFIED requirement, not a new one.** "Pass arguments and exit code through" already covers a bare call by its wording ("all command-line arguments"); the delta adds the text "includes passing none" and the scenario "No arguments" so a test can cite it. The full current requirement text and its scenario are kept.
- **ADR-027 is corrected in place, not superseded.** Its decision (`open_browser` applies only to an interactive foreground `serve`, never to `--detach` or `--quiet`) is unchanged; its example command was wrong. The row gets the corrected command and the dated note "corrected 2026-12-03 (fix-npx-bare-docs): a bare npx call prints usage; the dashboard is `npx @santekno/specwave serve`". No new ADR, because nothing is decided.
- **The test lives in the existing suites.** `npm/spec/launcher.test.js` gets a case with `argv: []` that asserts the spawn received `[]` and the exit code returned; `npm/spec/cli.test.js` gets one through the real entry point with the fake binary, asserting the binary saw no arguments. Plain `node:test`, no new dependency.
- **No new dependency.**

## Flows

### HLD

The parts a bare `npx` call touches; nothing is new, and only the documents that describe it change.

```mermaid
flowchart LR
  user["engineer: npx @santekno/specwave"] --> launcher["npm launcher (npm/): verify SHA-256, exec"]
  launcher --> bin["specwave binary: main run()"]
  bin --> usage["usage on stderr, exit 2"]
  bin -. "with serve" .-> serve["serve: dashboard on 127.0.0.1"]
  docs["README, npm/README, TRD 4.1 and 7.3, CONFIG, ARCHITECTURE 10 and ADR-027: EDITED"] -. "describe" .-> user
  test["npm/spec: zero-argument test, NEW"] -. "asserts" .-> launcher
```

### LLD

No runtime flow changes. The launcher and the binary behave as before; the diagram below shows the existing decision the documents now describe correctly.

```mermaid
flowchart TD
  start["npx @santekno/specwave [args]"] --> v["launcher verifies the pinned SHA-256"]
  v -- "mismatch" --> fail["delete file, exit 1"]
  v -- "match" --> exec["exec binary with args unchanged"]
  exec --> n{"args empty?"}
  n -- "yes" --> usage["print usage to stderr, exit 2"]
  n -- "no" --> cmd{"first argument"}
  cmd -- "serve" --> dash["start or attach, open browser when interactive and open_browser is true"]
  cmd -- "--demo or demo" --> demo["serve the bundled session read-only"]
  cmd -- "other command" --> other["run it"]
  usage --> out["launcher exits with the binary's exit code"]
  dash --> out
  demo --> out
  other --> out
```

### User flow

What an engineer sees before and after the documents are corrected.

```mermaid
flowchart LR
  a["Reads README: wants the dashboard"] --> b["Runs npx @santekno/specwave serve"]
  b --> c["Dashboard opens in the browser"]
  a -. "runs a bare npx call" .-> d["Usage printed, exit 2"]
  d --> e["Docs say: add serve, or --demo"]
  e --> b
```

### System flow

The order of events for a bare call; no new step.

```mermaid
flowchart LR
  s1["node bin/specwave.js, argv.slice(2) = empty"] --> s2["run(): pins, cache, verify"]
  s2 --> s3["spawn binary, no arguments, stdio inherited"]
  s3 --> s4["main.run: len(args) == 0"]
  s4 --> s5["usage on stderr, exit 2"]
  s5 --> s6["process.exit(2)"]
```

### Data stores

The launcher reads two stores and writes the cache on a first run; no store is added or changed, and no `.specwave/` file is touched by a bare call.

```mermaid
flowchart LR
  pins[("npm/checksums.json")] --> launcher["launcher"]
  cache[("cache: specwave/version/specwave")] <--> launcher
  launcher --> bin["binary, no arguments"]
  bin -. "not reached: no server, no events.jsonl, no server.json" .-> run[(".specwave/")]
```

## Risks / Trade-offs

- [A document still carries the old claim] → grep for `npx @santekno/specwave` followed by a comment or "starts" over README, `npm/`, `docs/`, `site/`, `skills/`, `.claude/skills/`, `scripts/`, CLAUDE.md, and the docs-keeper sweep; recorded in tasks.md.
- [Users who ran a bare call before the fix expect a dashboard] → the usage text lists `serve` and `demo`; the documents now say what a bare call does. A friendlier default is a separate change that needs a user decision.
- [Mermaid diagrams not rendered] → rendered with the cached `@mermaid-js/mermaid-cli` (tasks.md 1.3); if the tool is unavailable the task says so.
