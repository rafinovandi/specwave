package api

import (
	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/enrich/transcript"
)

// TranscriptFormats returns the context meter's transcript formats
// (add-context-meter, ARCHITECTURE §7.3), keyed by Event.Harness, for a
// user whose home directory is home. getenv reads the server's environment
// (os.Getenv; nil reads nothing): a harness may move its transcripts with a
// variable of its own, such as Claude Code's CLAUDE_CONFIG_DIR, and only the
// adapter knows its name. internal/api is where the harness
// parser and the harness-neutral tailer meet: internal/enrich/transcript
// may not import internal/adapter (ARCHITECTURE §4), so the Claude Code
// record parser is handed over here as a plain function.
//
// serve passes the result as IngestOptions.Transcripts; NewIngest then runs
// one tailer beside the session goroutines, observes every live event after
// it is appended, and submits the tailer's usage.tokens events to the
// pipeline like hook events (dropped and counted when the queue is full).
//
// With no usable directory (no clean absolute home or configuration
// directory) there is no format, and every meter stays hidden (FR-52).
func TranscriptFormats(home string, getenv func(string) string) map[string]transcript.Format {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	root := claudecode.TranscriptRoot(home, getenv(claudecode.ConfigDirEnv))
	if root == "" {
		return nil
	}
	return map[string]transcript.Format{
		claudecode.Harness: {
			Root:      root,
			Parse:     claudeCodeUsage,
			VersionOK: claudecode.UsageVersionOK,
		},
	}
}

// claudeCodeUsage converts the Claude Code parser's result to the tailer's
// neutral Record.
func claudeCodeUsage(line []byte) (transcript.Record, bool) {
	u, ok := claudecode.UsageFromLine(line)
	if !ok {
		return transcript.Record{}, false
	}
	return transcript.Record{
		MessageID:     u.MessageID,
		Model:         u.Model,
		InputTokens:   u.Input,
		CacheRead:     u.CacheRead,
		CacheCreation: u.CacheCreation,
		Sidechain:     u.Sidechain,
	}, true
}
