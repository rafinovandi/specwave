// Package steer queues the notes a token holder types for one agent and
// hands them to the hook path for delivery, and holds the agents the token
// holder paused (ARCHITECTURE §7.5, TRD §5.8).
//
// A note is created only by the token-gated notes API (SEC-11): no hook
// payload, agent output, tool result, or file can enqueue, compose, or
// rewrite one. The queue holds the note's text verbatim; delivery wraps it in
// the fixed Envelope and nothing else (FR-6B).
//
// # Queue
//
// Queue keeps one FIFO per agent, keyed by session id and agent id, behind
// one mutex. Every operation is O(1) in the number of agents except Take in
// Relay mode (O(agents of the session)) and the occasional eviction of an
// idle entry when Push or Recover finds MaxTrackedAgents reached (a stop
// hook never evicts, and a live agent whose stop block is used is never
// evicted, FR-69), so the hook path never waits on I/O (NFR-01, FR-68).
// Bounds: at most MaxQueuedPerAgent queued notes per agent and
// MaxTrackedAgents agents tracked across all sessions.
//
//   - Push queues a note (FR-67) and runs a commit callback under the lock,
//     so the steer.queued event is submitted before any hook can take the
//     note; a refused commit undoes the push (SEC-11: no unlogged note).
//   - Withdraw removes a queued note the same way (FR-6A).
//   - Take pops the oldest note for a tool hook (FR-68).
//   - Stop answers an agent's stop: the oldest note once per agent, with the
//     agent's stopBlocked flag set under the lock, so concurrent stop hooks
//     block at most once (FR-69); otherwise the agent ends and its queued
//     notes expire (FR-6A).
//   - EndSession expires every note of a session; StartSession and Spawn
//     reopen a session or an agent.
//   - Return puts a delivery back at the head when its response was not sent
//     (the hook handler's output guard refused it).
//   - EndSession records a session it did not hold as ended with no agent,
//     and at the session bound the oldest such entry makes room, so session
//     ends with made-up ids never fill the queue for good.
//   - Recover reconciles the queue with a session reopened from its log (a
//     server restart): it restores the once-only stop block (evictable like
//     an ended agent's when the log shows the agent ended) and returns the
//     notes the log shows queued that this queue never issued, for the
//     caller to expire. It never queues a note: the queue is rebuilt only
//     from live API calls.
//
// # Delivery mode
//
// Direct is the mode in use. The M0 spike (spike-hook-response-scope, Claude
// Code 2.1.332, 28 Nov 2026; TRD R7, RESEARCH.md §5.8) confirmed that
// additionalContext returned to a sub-agent's PreToolUse or PostToolUse
// lands in that sub-agent's conversation only, so each note is delivered at
// its target agent's own next hook, matched by agent id (ARCHITECTURE §7.5,
// ADR-016). There is no configuration key for the mode: the user decided on
// 2026-12-01 against the steer.delivery key proposed by add-steering-queue,
// so the server hard-wires Direct, the spike-derived default (tasks.md 2.3,
// "otherwise" branch).
//
// Relay is the fallback the spike would have chosen had it failed: every
// note of a session is delivered at the orchestrator's next tool hook,
// naming the target agent (RelayText), so the orchestrator passes it on.
// It is implemented and tested so the spec's relay scenario stays covered,
// but nothing in the server selects it; turning it on would need a new user
// decision.
//
// # Holders
//
// Holders records every session seen that has not ended and the agent ids
// that may be live in it (at most MaxHolderAgents per session, else every
// id; at most MaxOpenSessions sessions, else it overflows for good). The
// notes route counts a session the pipeline no longer holds in memory
// through it, so a note for an id that may be live in two sessions is
// refused even when made-up sessions pushed the real one out of memory
// (SEC-11, ARCHITECTURE §7.5, §11). Every error is on the side of more
// holders.
//
// # Pauses
//
// Pauses holds the soft-pause flags (FR-6C, add-soft-pause): one per paused
// agent, keyed by session id and agent id, with the time it lifts by itself
// (interaction.pause_max_seconds). The hook path asks Check, O(1); a pause
// past its expiry lifts there or in the periodic Expire sweep. A pause only
// ever makes the server refuse the agent's tool calls with a fixed reason
// rendered by the harness adapter (adapter.PauseReason): nothing here can
// grant a permission, change tool input, or stop an agent (FR-6D, SEC-12,
// ADR-013). Flags live in memory only, so a restart lifts every pause (fail
// open).
//
// A pause whose agent.resume (expired) could not be submitted (a full
// ingest queue) stops denying at once and stays in the table as an owed
// resume, which every Expire retries until it is submitted, then forgets.
// The pause a reopened session's log shows but the table does not hold (a
// restart cleared it) gets the same treatment through ResumeUnheld
// (fix-pause-resume-retry): one agent.resume (expired), owed and retried
// when the queue refuses it. An owed resume is committed at most once; the
// agent's stop (Drop) or its session's end (DropSession) cancels it, a new
// Pause replaces it, and a user Resume leaves it to Expire. It takes one of
// the MaxPaused slots; at the cap it is not held and stays best effort.
// The hook path records each agent.stop and session.end it submits as an
// end in flight (BeginEnd, before the submit; EndFolded or CancelEnd
// remove it): while one is recorded, ResumeUnheld neither commits nor holds
// a resume for that agent and Expire commits none, so no agent.resume
// follows an end in the log, even when the end is the hook that reopens the
// session (at most MaxEnding records; past that, best effort). An end the
// queue then refuses (CancelEnd) leaves nothing owed: when the reopen ran
// while it was recorded, the restart resume is lost and the projection keeps
// the agent paused (best effort, as before; nothing is denied).
//
// # Events
//
// Recorder builds the steer.queued, steer.delivered, steer.expired, and
// steer.withdrawn events, and agent.pause and agent.resume with their reason
// (ReasonUser, ReasonExpired) (ARCHITECTURE §5). steer.queued carries the
// note text; with store.capture_content off it carries only text_hash and
// text_len, like every other content key. The pause events carry no content.
package steer
