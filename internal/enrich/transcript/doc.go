// Package transcript meters how much context window each agent uses, read
// from the harness's own transcript files (ARCHITECTURE §7.3, FR-50, FR-52).
//
// # Metering
//
// The context size of one assistant turn is
//
//	input_tokens + cache_read_input_tokens + cache_creation_input_tokens
//
// (Record.Context). A harness writes one record per content block, so the
// records of one turn share a message id; they count once, with the latest
// record for that id. An agent's peak context is the largest turn seen. A
// turn of size 0 (a placeholder or synthetic record) is no measurement and
// is ignored, so a peak is never 0. Record parsing is not done here: the
// record layout belongs to the harness, so each Format brings a Parse
// function from internal/adapter, injected by internal/api. This package
// sees only Records and never a harness field name (ARCHITECTURE §4).
//
// # Events
//
// The Tailer emits usage.tokens for an agent when its peak or its latest
// model id changes, at most once per MinInterval (1 s) per agent:
// context_tokens (the latest turn), peak_context_tokens, and window, the
// model's context window from a table shipped in the binary (Window),
// omitted for a model not in the table and when the peak exceeds the
// table's value (a larger window, such as a 1M beta, under the same model
// id). Every such reading also sets the envelope agent.model to the model
// id of the agent's latest counted turn, as the harness wrote it (cut to
// event.MaxIdentLen code points), and omits it when no counted turn named a
// model; a turn of size 0 never sets it, and the orchestrator's model comes
// only from its own records. The projection keeps the latest non-empty
// agent.model, so a switch (such as /model) shows on the next reading, even
// when the new model's turns stay below the peak. When the meter cannot
// work for an agent it emits usage.tokens with unavailable: true and a
// reason (Reason… constants) instead of any number, with no agent.model,
// and stops tailing that agent; the projector then hides the meter rather
// than showing zero (FR-52). Errors never leave the package: no hook
// response or agent sees them.
//
// # Lifecycle
//
// The pipeline hands every event to Observe, which only queues it, so the
// pipeline never waits on this package. Run polls every Poll interval
// (250 ms): it starts tailing on session.start (the orchestrator's
// transcript_path) and agent.spawn (the sub-agent's), stats each open file,
// and reads only when it grew. agent.stop takes a path again: it starts a
// tail for an agent that has none (its spawn was not seen, named no path,
// or found MaxTails tails open; never one refused for its path or
// version), and switches an open tail to a different path it names when
// that path passes confinement (read from its start, peak kept). Any other
// event whose payload names a transcript_path (the Claude Code adapter puts
// the orchestrator's on its prompt and turn-end notes) adopts it the same
// way: it starts a tail for an agent that has none, open or parked, under
// the same confinement, never for an agent refused for its path or
// version, and never switches an open tail; otherwise it only counts as
// activity. After agent.stop (or session.end) it keeps
// reading for Linger, reads the file to its end, emits a final peak if it
// changed, and releases the file and the agent's de-duplication state.
//
// A tail with no new bytes and no event for its agent for Idle (10 min) is
// parked: its file and line buffer are freed, its offset, peak and
// de-duplication are kept, and nothing is emitted (the peak shown is still
// true). The agent's next event of any kind re-arms it where it stopped.
// The tailer learns a transcript path from session.start, agent.spawn,
// agent.stop, and any other event that names one, so a server started in
// the middle of a session meters the orchestrator from its next prompt or
// turn end, reading its transcript from the start. A sub-agent whose spawn
// was missed is still metered only from its agent.stop (an accepted
// limitation: its other events name no transcript).
//
// # Confinement and limits
//
// Transcript paths come from hook payloads, so none is trusted. A path is
// read only when it is absolute, clean, ends in .jsonl, and lies at most
// maxDepth components below its Format's Root (resolved once with
// EvalSymlinks; the Claude Code adapter gives $CLAUDE_CONFIG_DIR/projects
// when that is a clean absolute path, else ~/.claude/projects). No
// component below the root may be a symbolic link, and each must be a
// directory owned by this user. The file is opened read-only, without
// following a final symlink and without blocking (a FIFO cannot stall the
// tailer), and the open descriptor must be a regular file owned by this
// user with one hard link, the same file the path names. Anything else
// makes the meter unavailable for that agent. Each poll reads at most
// MaxReadPerPoll bytes per file; a line longer than MaxLine is skipped, as
// are lines the parser rejects (a torn or corrupt line). At most MaxTails
// agents are tailed at once. Nothing from a transcript is kept but the
// message ids of the last dedupeWindow turns, the latest model id, and the
// numbers above.
package transcript
