# Proposal

## Why

Specwave's differentiator is real-time interaction with the crew (TRD §1.2, G7). A person should be able to send a short note to one running sub-agent and see it delivered, without touching the terminal and without Specwave owning the terminal (ADR-011, ADR-012).

## What Changes

- Add a per-agent note queue on the server, gated by `interaction.steer` (default `false`).
- Add token-gated `POST /v1/agents/{id}/notes` and `DELETE /v1/agents/{id}/notes/{note_id}`.
- Deliver the oldest queued note in the response to that agent's next `PreToolUse` or `PostToolUse` hook as `hookSpecificOutput.additionalContext`, inside a fixed envelope.
- At `SubagentStop` with notes still queued, answer `decision: "block"` with the note as `reason`, at most once per agent.
- When an agent ends, mark its undelivered notes `steer.expired`.
- Emit `steer.queued`, `steer.delivered`, `steer.expired`, `steer.withdrawn` events.
- Delivery target follows the `spike-hook-response-scope` outcome: direct to the sub-agent if the spike confirms `additionalContext` reaches it, otherwise relayed through the orchestrator with the target agent named.

## Capabilities

### New Capabilities
- `agent-steering`: queuing user-typed notes for one agent and delivering them through documented hook responses only.

### Modified Capabilities
- None.

## Impact

- **Owner:** `specwave-go-backend`; hook response rendering with `specwave-harness-adapter`; load test and fake-harness suite with `specwave-qa-engineer`.
- **Depends on:** `spike-hook-response-scope` (archived 2026-11-28; its recorded outcome sets the delivery mode), `add-hook-ingest` (archived 2026-12-01), `add-api-auth-guard` (archived 2026-11-28).
- **Covers:** FR-67, FR-68, FR-69, FR-6A (server side), FR-6B, FR-6D, SEC-11, NFR-01; ARCHITECTURE §7.5, §8 Steering, ADR-012; TRD R7.
- **Paths:** `internal/steer/`, `internal/api/` (notes routes, hook handler lookup), `internal/adapter/adapter.go` (`Adapter.Note`, the harness-neutral rendering seam), `internal/adapter/claudecode/` (response rendering), `internal/pipeline/` (`Options.Recovered`, the restart reconciliation of loop round 1), `internal/project/` (agent notes), `testdata/hooks/claude-code/`, `testdata/sessions/`. No `internal/config/` key (see the decision below).
- **SEC:** yes — steering and hook responses. Stage 5 gate by `specwave-qa-engineer` and `specwave-security-reviewer`.
- **Docs:** TRD §5.8 (verify), §13 R7 (resolution); TRD §7.3 is unchanged (no new key); ARCHITECTURE §7.5 (delivery mode, open point resolved), §8 Steering (verify), §16 ADR-012 status and a new ADR row; RESEARCH.md §5.8, §9 (read the spike outcome; keep tags); CLAUDE.md steering line; `.claude/skills/specwave-hook-contract` (open points), `.claude/skills/specwave-invariants` (steering gated line).
- **Spike outcome (read 2026-11-30):** TRD R7 is resolved on Claude Code 2.1.332 (`spike-hook-response-scope`, 28 Nov 2026; RESEARCH.md §5.8): `additionalContext` returned for a sub-agent's `PreToolUse`/`PostToolUse` reaches that sub-agent only. ARCHITECTURE §7.5 and ADR-016 (accepted 2026-11-28) deliver each note directly to its target agent.
- **User decision 2026-12-01: no `steer.delivery` config key.** Direct delivery is hard-wired per ADR-016; the proposed key `steer.delivery: direct | relay` is dropped, so TRD §7.3 gains nothing. `internal/steer` keeps a `Relay` mode reachable only from tests, so the spec's relay scenario stays covered; enabling relay later would need a new user decision. ADR-016 (accepted) already records the delivery mode; the Documentation group (task 8.3) checks whether the planned delivery-mode row is still needed or only cites ADR-016.
- **User decision 2026-12-01: the TypeScript reducer half of task 5.1 moves to `add-ui-live-state`.** This change ships the Go projector rules, the goldens, and the `testdata/sessions/README.md` rule table; `add-ui-live-state` implements the `steer.*` rules in `web/src/state/store.ts` and runs the TS parity test on `steering-notes` and `cap-notes`.
- **User decisions 2026-12-01 (stage 1 rerun after the rebase onto `origin/main` 93c10ee):**
  1. Session selector: `POST /v1/agents/{id}/notes` takes an optional `?session=<session_id>`, so `main` notes no longer get `409 agent_ambiguous` merely because another never-ended session is recorded; ambiguity applies only when no session is selected and more than one may hold the id. The delta spec's request text, ARCHITECTURE §7.5, §8, §11, §15, ADR-050, and TRD §7.2 follow it.
  2. The delta spec's status lists name what ARCHITECTURE §8 documents: 409 for an unknown agent, 409 `queue_full`, 409 `agent_ambiguous`, 503 `busy` (and 503 `busy` on withdrawal).
  3. Test harness: `ingestT.closed atomic.Bool` from main is adopted (no package-level closed set); the steering tests close through it.
  4. An FR-69 mutation unit test for `endedInLog` in `Push`/`Spawn` (`TestLiveAgainClearsEndedInLog_FR69`), which fails when either clearing is removed.
- **Numbering:** this change's ADR is ADR-050 (was ADR-046 on the earlier base; ADR-046…049 are now the npm launcher, OpenSpec version, live stream, and approval broker rows on main). It adds no TRD risk.
- **Out of scope:** soft pause (`add-soft-pause`); composer UI (`add-steer-composer-ui`); hard stop with `continue: false` (ADR-013, v0.2); secret masking of note text (`add-secret-redaction`).
