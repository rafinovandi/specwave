# Contributing to Specwave for OpenSpec

Thank you for helping. Specwave is built in the open with [OpenSpec](https://github.com/Fission-AI/OpenSpec) itself: every change, including documentation, starts as an OpenSpec change. This guide explains that workflow and the rules every change must keep.

By taking part you agree to the [Code of Conduct](CODE_OF_CONDUCT.md). To report a vulnerability, do not open an issue; follow [SECURITY.md](SECURITY.md).

## Before you start

Read these, in this order:

1. [CLAUDE.md](CLAUDE.md): the current state of the repository and the settled design constraints.
2. [docs/TRD.md](docs/TRD.md): requirements (`FR-…`, `NFR-…`, `SEC-…`), scope, milestones, and risks.
3. [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md): system design, the `CrewEvent` schema, the HTTP API, the security model, and the decision log.
4. [openspec/ROADMAP.md](openspec/ROADMAP.md): the planned v0.1 changes in wave order.

## The change workflow

Each piece of work is one OpenSpec change under `openspec/changes/<name>/`, on a branch named `change/<name>`.

1. **Pick or propose a change.** Most v0.1 work is already planned as a row in [openspec/ROADMAP.md](openspec/ROADMAP.md). Apply changes in wave order; inside a wave, a change can start once everything in its "Depends on" column is archived. Work that is not on the roadmap adds its row (wave, capability, covers, owner, depends on) as part of its proposal.
2. **Write the artifacts.** `proposal.md` (why, what changes, impact), `design.md` (decisions with the rejected alternative, and a `## Flows` section with Mermaid diagrams), `specs/` deltas (skipped only for documentation and spike changes, which set `skip_specs`), and `tasks.md`. The per-artifact rules are in [openspec/config.yaml](openspec/config.yaml) under `rules`.
3. **Validate.** `openspec validate <name> --strict` must pass before implementation starts and again before archive.
4. **Apply.** Work through `tasks.md`. Tick a task only after its stated verification passes.
5. **Review and merge.** Open a pull request from `change/<name>` to `main`.
6. **Archive.** After merge, `openspec archive <name>` merges the delta specs into `openspec/specs/`, and the change's ROADMAP row is marked archived with the date.

### The apply pipeline

The binding apply and archive procedure is in [openspec/config.yaml](openspec/config.yaml) under `operations`. In short:

- **Risk level**, set at preflight: *low* for docs, config, scaffolding, UI copy or styling; *moderate* for an ordinary behaviour change in one package or view; *high* for anything marked **SEC** in the roadmap, any hook response, the approval broker, steering or pause, redaction or export, the token or `Host`/`Origin` guard, the projector or event schema, pipeline concurrency, and launchers or release signing.
- **Stages:** 1 implementation by the owning role; 2 contract check against recorded harness and OpenSpec fixtures; 3 tests (golden sessions, reducer parity, load test, approval suite); 4 browser and seam check with Playwright and axe; then the documentation sweep; then 5, the final gate. The risk level decides which stages run, and every skipped stage is recorded in `tasks.md` with its reason.
- **Test scope** follows the risk level. Low and moderate changes run the affected packages and test files; high changes run the full suite.
- **Loop:** a gate finding goes back to the owning role, and only the checks the fix invalidates run again.

### Who owns what

Each change has one owner role, defined in `.claude/agents/`. A role edits only its own files.

| Role | Owns |
|---|---|
| `specwave-go-backend` | `cmd/`, `internal/{event,store,project,hub,api,approval,steer,redact,export,config}`, `internal/enrich/{correlate,transcript}` |
| `specwave-harness-adapter` | `internal/adapter/`, `internal/forward/`, `cmd/specwave/hook.go`, `testdata/hooks/`, `hooks/`, `.claude-plugin/`, `bin/`, `skills/specwave/`, the hook-response contract |
| `specwave-openspec-integration` | `internal/enrich/{stage,openspec}`, `testdata/openspec/`, the OpenSpec CLI contract |
| `specwave-frontend` | `web/`, `internal/web/`, design tokens, i18n, accessibility |
| `specwave-qa-engineer` | Golden sessions, reducer parity, load test, Playwright and axe, demo session fixtures |
| `specwave-release-engineer` | `Makefile`, `.github/`, `.goreleaser.yaml`, `npm/`, repository hygiene files |
| `specwave-security-reviewer` | Read-only review against SEC-01 to SEC-12 and the hook-response rules |
| `specwave-docs-keeper` | The documentation sweep: TRD, ARCHITECTURE, RESEARCH, README, CLAUDE.md, ROADMAP, project skills |

Human contributors are welcome in any area. The table tells you whose conventions a file follows and who reviews it.

## Settled constraints

These decisions are settled ([CLAUDE.md](CLAUDE.md), [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) §1 and §16). A change that needs to break one says so in its proposal and waits for an explicit decision from the maintainer. Do not work around one quietly.

- **Fail open.** No Specwave failure may block or alter an agent session. The hook endpoint always returns 2xx with an empty body or a JSON object. The `specwave hook` forwarder always exits 0 and prints only an empty body or one JSON object that is a contract response for the event.
- **The event log is the truth.** State is a pure fold over an append-only JSONL log. The TypeScript reducer mirrors the Go projector, checked by the golden files in `testdata/sessions`.
- **Never decide for the user.** The approval broker never emits `allow` or `deny` by itself.
- **Attach, never own.** No PTY, no launching the agent. The only channels back to an agent are `additionalContext`, `decision: "block"` on `SubagentStop` at most once per agent, and `permissionDecision: "deny"`. Never `updatedInput`, never `allow` from the steering path, never `continue: false`.
- **OpenSpec through its CLI only.** Read state from `openspec … --json`. No markdown parsing.
- **Harness isolation.** Harness-specific field names live only in `internal/adapter/`.
- **One static binary.** Pure Go, standard library `net/http`, `CGO_ENABLED=0`, no native dependencies. JSONL, not SQLite. SSE, not WebSocket.
- **Local and private.** Loopback bind only, a per-start token, `Host`/`Origin` validation, strict CSP, agent text rendered as text, no telemetry, exports redacted by default.

## Dependencies and licences

Specwave is [MIT licensed](LICENSE). Every dependency, direct or transitive, Go or npm, must be under **MIT, BSD, Apache-2.0, or ISC**.

- No GPL or AGPL code, in any form. Do not copy code from GPL or AGPL projects; this rules out `spec-workflow-mcp`.
- **One exception (user decision, 28 Nov 2026; [ADR-021](docs/ARCHITECTURE.md#16-decision-log)):** MPL-2.0 is allowed for test-only tools that are never distributed. Today that is `axe-core` and `@axe-core/playwright`, dev dependencies used by the browser checks in `web/e2e`. It does not cover runtime or build-time dependencies, or anything that reaches `web/dist` or the binary; for example, Vite 8 stays out because it needs `lightningcss` (MPL-2.0) to build.
- **CI-only GPL tools (user decision, 30 Nov 2026; [ADR-040](docs/ARCHITECTURE.md#16-decision-log)):** a GPL-licensed tool may run in CI only when it is preinstalled on the GitHub-hosted runner image, today ShellCheck (GPL-3.0) on `ubuntu-latest`. Never vendor it, download it into the repository or from a workflow, link or import it, or distribute it. AGPL is not covered. The release tooling licences are listed in [docs/RELEASING.md](docs/RELEASING.md#tooling-and-licences).
- Check the npm tree with `pnpm --dir web licenses list` before adding a package; transitive licences count.
- A new Go module or npm package needs a stated reason in `design.md` why the standard library or existing code cannot cover it, with its licence.
- `make lint` enforces this for Go modules (`scripts/licensecheck`). A module whose licence files the check cannot classify needs a reviewed line in `scripts/licensecheck/allowlist.txt`, pinned to `module@version`; an entry can never waive a licence outside the list above.
- The interface fonts, Inter and JetBrains Mono, are under the SIL Open Font License 1.1. They are assets, not code dependencies; they are self-hosted under `web/public/fonts` with their licence texts.

## Keeping documents in step

The three design documents cross-reference each other by section and id. When a requirement, endpoint, config key, or event kind changes, update every document that mentions it **in the same pull request**:

- The README feature list mirrors [docs/TRD.md §3.1](docs/TRD.md#31-in-scope-for-v01): one bullet per row. Change both together.
- TRD §7 summarises the API that ARCHITECTURE §8 specifies in full.
- Keep the claim tags in [docs/RESEARCH.md](docs/RESEARCH.md): **[verified]**, **[reported]**, **[inference]**.

## Name and logo

- The full name is **Specwave for OpenSpec** on first mention. Specwave is independent of OpenSpec and Fission AI: never combine the Specwave and OpenSpec logos or imply that Specwave is an official OpenSpec product.
- Use the files in `assets/logo/` as they are. Do not redraw, retype, or recolour them. See [docs/LOGO.md](docs/LOGO.md).
- The binary and package name come from a single constant, so a rename stays cheap (TRD R6).

## Pull requests

- One OpenSpec change per pull request, from `change/<name>` to `main`.
- Commit title `type(scope): message`, imperative, at most 72 characters. `type` is one of `feat`, `fix`, `refactor`, `test`, `docs`, `build`, `ci`, `chore`; `scope` is the package or area (`api`, `adapter`, `store`, `project`, `web`, `plugin`, `release`, `docs`).
- The pull request body has five sections: Summary, Changes, Verification (one line per check actually run, with its result), Operational Impact, Risk and Rollback.

## Release checklist

The release procedure, its full checklist, and the user-side verification commands are in [docs/RELEASING.md](docs/RELEASING.md). These items gate every release:

- [ ] **R6 naming checkpoint (blocks the first npm publish).** Do not run the first `npm publish` until the maintainer re-confirms the TRD R6 naming decision. The decision is recorded, dated 28 Nov 2026, in the naming note at the top of [docs/TRD.md](docs/TRD.md), in [docs/RESEARCH.md §8](docs/RESEARCH.md#8-naming-check), and as ADR-015 in [docs/ARCHITECTURE.md §16](docs/ARCHITECTURE.md#16-decision-log); the mitigations are in [docs/TRD.md §13](docs/TRD.md#13-risks-and-open-questions) R6. Before publishing, confirm that the package name is `@santekno/specwave`, never the unscoped `specwave`; that the single name constant matches it; and that the README and site carry the "Not SpecWeave" notice. If the name changes, change the constant and every document before publishing.
- [ ] The plugin, the binary, and the npm package carry the same SemVer version.
- [ ] Release checksums are signed and an SBOM is attached to the release (TRD §14).
