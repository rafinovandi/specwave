// Package store keeps the event log, Specwave's system of record
// (ARCHITECTURE §1 principle 2, §9; ADR-003). Live state, replay, and export
// all fold what it returns.
//
// # On-disk layout
//
//	<store.dir>/                  0700 (set exactly, whether created or existing)
//	└── sessions/                 0700
//	    └── <session_id>/         0700
//	        ├── events.jsonl      0600  append-only, one CrewEvent per line
//	        └── meta.json         0600  harness, versions, first/last ts, count
//
// Options.Dir is store.dir resolved against the project directory (default
// ./.specwave, TRD §7.3). Session logs follow store.dir. The runtime files
// (run/server.json, run/token, run/server.log) are not the store's: they
// stay where cmd/specwave puts them, under the project's ./.specwave/run/,
// whatever store.dir says, because the hook forwarder finds the server from
// the working directory alone.
//
// A session id must pass event.ValidIdent and must not be a name Windows
// aliases to another path (a trailing "." or " ", or a device name such as
// CON, NUL, COM1 or LPT1 in any case and with any extension); the rule
// applies on every OS (ErrInvalidSessionID). Directory names are compared
// case-insensitively: a session whose id differs from an open or existing
// one only in letter case is refused (ErrCaseConflict), so the two never
// share or clobber one directory on a case-insensitive file system (the
// macOS and Windows defaults).
//
// # Guarantees
//
//   - Append-only. OpenSession opens events.jsonl with O_APPEND; Append
//     writes each event as one canonical JSON line (event.Event.MarshalJSON)
//     with a single write call, in call order. Existing lines are never
//     rewritten or reordered. The only change to existing bytes is removing
//     a torn final line on recovery.
//   - Bounded durability (NFR-06). Each line reaches the OS at Append, so a
//     process crash loses nothing that Append accepted. Each line is durable
//     (fsync finished) within FlushInterval (100 ms) of its Append, or as
//     soon as FlushEvents (256) are pending, on a per-session flusher
//     goroutine; Append never waits for it. The batch timer fires early
//     enough for the fsync to finish inside the interval: it subtracts a
//     running estimate of the flush overhead (timer lateness plus fsync)
//     and a jitter margin. A new log and its directory are fsynced at open,
//     so the file itself survives a crash. fsync and the meta.json write
//     are serialised per session; Flush returns only once every event
//     appended before it is durable (including a batch the flusher had
//     already taken) and reports a write or fsync failure as ErrDegraded.
//     Power loss can lose up to one window.
//   - Crash recovery. OpenSession replays complete lines in order. Bytes
//     after the last newline are a torn line: they are discarded and the
//     file is truncated to the last complete line. A line longer than
//     MaxLineBytes (the 1 MiB hook body limit plus a 1 MiB margin) is
//     skipped before event.Decode sees it; a line that does not decode, has
//     a schema version other than 0, or is not a canonical-id event of this
//     session is skipped too. Skipped lines are counted (Recovery.Skipped),
//     stay in the file, and are never fatal. The process-wide id generator
//     is then floored with the last recovered id (event.FloorID), so new
//     ids sort after the log; a floor refused with event.ErrFloorAhead is
//     logged and recovery continues without it. OpenSessionFunc streams the
//     recovered events to a callback while reading, so the projector folds
//     the log without it ever being held in memory: recovery keeps only the
//     id index (40 bytes per event) and a bounded set of read and decode
//     buffers (NFR-02). OpenSession collects them into a slice instead.
//   - Reading. Logs are read sequentially through a pooled 1 MiB buffer;
//     lines are decoded on up to 8 goroutines (GOMAXPROCS) and handed to
//     the caller in log order. Batches in flight are capped at 16 MiB (raw
//     lines counted twice for their decoded copies) and cleared before
//     reuse, so a log of 2 MiB lines replays in bounded memory.
//   - Ordered reads. ReadAfterFunc streams the events after a given id in
//     log order, or all events when the id is empty or not in the log
//     (FR-83); ReadAfter collects them. An open session is read from the id
//     → offset index built during recovery and append, through positioned
//     reads on its own descriptor; a closed one in two passes (find the id,
//     then stream after it), so nothing before the cut is held.
//   - Metadata. meta.json is rewritten atomically (temporary file and
//     rename) after each fsync batch and at recovery. It is a cache of the
//     log: List reads it; OpenSession rebuilds it.
//   - Retention (TRD §8). Open removes session directories whose last event
//     (meta.json last_ts, or the directory's modification time) is older
//     than 30 days, unless store.keep is true (Options.Keep). Each entry is
//     judged and removed under the store lock that opening and closing a
//     session take, so a session is never removed under its writer.
//   - Permissions (SEC-05). Directories and files are set to exactly 0700
//     and 0600 on POSIX, through the open descriptor, whether the store
//     created them or found them with another mode. Nothing
//     under store.dir is trusted: symlinks, entries owned by another user,
//     non-regular files, and files with more than one hard link are refused
//     (ErrUnsafePath); files are opened with O_NOFOLLOW and checked again on
//     the descriptor. On Windows the modes are not applied and the store
//     relies on the user profile's ACLs.
//   - Degraded mode (NFR-05, ARCHITECTURE §15). When the log cannot be
//     written, the session (and the store) report Degraded and Append
//     returns ErrDegraded at once without blocking; the caller keeps going
//     in memory, shows the banner, and disables export.
//
// One pipeline goroutine per session is the only writer (ARCHITECTURE §6).
// The store does not touch event content: store.capture_content is applied
// by the adapters before events reach it.
//
// Dependency rule (ARCHITECTURE §4): this package imports only
// internal/event from this module. Its no-follow file helpers repeat those of
// cmd/specwave for that reason.
package store
