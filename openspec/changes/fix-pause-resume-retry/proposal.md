# Proposal

## Why

When a session is reopened from its log after a server restart, an agent the log shows paused gets one `agent.resume` (reason `expired`), submitted from the session's recovery. That submit is best effort: if the ingest queue is full at that moment the event is dropped and never retried, so the projection, the dashboard, and every later replay and export keep showing an agent paused whose tool calls in fact run (fail open), until its `agent.stop` or `session.end`, or a new pause followed by a resume. `docs/ARCHITECTURE.md` §15 (row "Server restarts while an agent is paused") records this as an open follow-up from the `add-soft-pause` review: retry it from the expiry sweep, as an owed resume already is.

## What Changes

- The restart resume that cannot be submitted at reopen becomes an owed resume held in the pause table, the same entry an expired pause whose `agent.resume` could not be submitted already leaves behind (`steer.Pauses`, ARCHITECTURE §7.5). The pause expiry sweep (once a second) retries it until it is submitted, then forgets it. The agent's tool calls are never denied by it: an owed resume is lifted from the start.
- Exactly one `agent.resume` (`expired`) per pause the reopened log shows: an owed resume is retried only while held, it is removed in the same locked step that submits it, and a session reopened again while it is held submits nothing new (the table already holds that agent). Once recorded, the reopened projection shows the agent not paused, so no later reopen submits another.
- Cancellation, reusing the rules the owed expiry resume already follows: the agent's `agent.stop` or its session's `session.end` drops the owed resume without an event (the projection lifts the pause there), and an end the hook path queued before the reopen ran keeps the reopen from submitting or holding one (design decision 6, stage 5 round 1); a new pause from the token holder replaces it (the log then shows the new `agent.pause`); a resume request from the token holder answers `204` and records nothing, and the owed `expired` resume stays the one recorded.
- The owed resume counts against the 4,096 pause entries (`steer.MaxPaused`); at that cap it is not held and the restart resume stays best effort, as today.
- No new event kind, endpoint, config key, CLI command, hook response, or dependency. Fail open unchanged: the hook path gains only an O(1) in-memory record of each `agent.stop` and `session.end` it submits (no I/O, no lock held across the submit, no change to any answer), recovery still never blocks, and a full queue still drops and counts.
- Tests: a reopen with the queue full when the restart resume is submitted, then the sweep records exactly one `agent.resume` (`expired`); stop, session end, and a new pause cancel or replace it; a second reopen while it is held submits nothing; `-race` clean.
- Docs: ARCHITECTURE §7.5 ("Restart clears every pause" bullet), §15 (the row is no longer an open follow-up), §16 ADR-053 (dated amendment note), and the event-model skill's pause bullet.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `agent-pause`: the requirement "Pause expires automatically" gains the restart resume: exactly one `agent.resume` (`expired`) for a pause the reopened log shows, retried by the expiry check when it could not be recorded at reopen, and cancelled by the agent's stop or session end or replaced by a new pause.

## Impact

- **Roadmap:** not a v0.1 row. Adds row 44 at the end of the "Post-v0.1 fixes" table of `openspec/ROADMAP.md`; no other row is touched.
- **Owner:** `specwave-go-backend` (owns `internal/steer` and `internal/api`). Helpers: `specwave-qa-engineer` (stage 3 and the stage 5 gate), `specwave-docs-keeper` (Documentation group), `specwave-security-reviewer` (stage 5 gate and archive).
- **Depends on:** `add-soft-pause` (row 26, archived 2026-12-03, capability `agent-pause`: `steer.Pauses`, the owed resume, the sweep, the restart resume); `add-steering-queue` (row 25, archived 2026-12-03: `steering.recovered`, the pipeline `Recovered` hook); `add-hook-ingest` (row 10, archived 2026-12-01: the bounded queue and `Submit`).
- **Covers:** FR-6C (pause expiry and the resume the log shows), NFR-05 (fail open: retrying never denies, never blocks the hook path or recovery), NFR-01 (only an O(1) in-memory record added on the hook path), NFR-07 indirectly (no schema or projection change; replays of old logs are unchanged).
- **SEC:** yes. Touches pause (`internal/steer`, the steering glue in `internal/api`). `specwave-security-reviewer` gates stage 5 and archive.
- **Affected paths (ARCHITECTURE §4):** `internal/steer/pause.go`, `internal/steer/pause_test.go`, `internal/steer/doc.go` (comment), `internal/api/steering.go`, `internal/api/hook.go` and `internal/api/ingest.go` (the end record before the submit, stage 5 round 1), `internal/api/pause_test.go` or a new `internal/api/pause_restart_test.go`.
- **No change** to the projector (`internal/project`), the TypeScript reducer, `testdata/sessions` goldens, the event schema, the adapter, the hook route, the plugin files, or the launchers. No golden or parity regeneration.
- **Docs:**
  - `docs/ARCHITECTURE.md` §7.5 ("Restart clears every pause" bullet: retried by the sweep when it cannot be submitted, cancelled by stop, session end, or a new pause), §15 (row "Server restarts while an agent is paused": no longer best effort or an open follow-up; the remaining cap case), §16 ADR-053 (a dated note naming this change; the decision itself is unchanged). §5 (`agent.resume` `expired` wording) stays true; the sweep verifies.
  - `.claude/skills/specwave-event-model/SKILL.md` pause bullet ("a restart logs `agent.resume` `expired` …": add "retried by the expiry sweep when the queue is full"). `.claude/skills/specwave-invariants/SKILL.md` does not mention it; the sweep verifies.
  - `docs/TRD.md` (FR-6C does not describe the restart path; no TRD risk added), `docs/RESEARCH.md`, `docs/LOGO.md`, `README.md`, `CLAUDE.md`, `docs/CONFIG.md`, `testdata/sessions/README.md` (no projection change): no change expected; the docs-keeper sweep verifies.
- **ADR:** none. The fix applies ADR-053 (a restart clears every pause, fail open; the reopened log gets `agent.resume` `expired`) and closes the follow-up ARCHITECTURE §15 already names; ADR-067 stays unused.
- **Contradictions:** none with an accepted ADR or settled constraint. The cancellation rules are the ones the owed expiry resume already follows; deciding them for the restart resume is inside the brief (no endpoint, config key, event kind, or CLI command).

## Out of scope

- The `steer.delivered` event dropped on a full queue after a note was delivered (ARCHITECTURE §15 row "Ingest queue full at the moment a note is delivered", accepted for v0.1 under ADR-050): it is not retried by this change.
- The `steer.expired` events submitted when a reopened session's queued notes are expired (`add-steering-queue`): they stay best effort.
- A pause that survives a restart (rejected in ADR-053).
- A duplicate `agent.resume` (`expired`) that can be recorded when a session is evicted and reopened between the submit of its restart resume and its append (design Risks); the projector treats it as a no-op and this change does not add bookkeeping for it.
