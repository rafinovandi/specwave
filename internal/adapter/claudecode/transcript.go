package claudecode

import (
	"bytes"
	"encoding/json"
	"path/filepath"
)

// The Claude Code transcript format, as far as the context meter reads it
// (add-context-meter, ARCHITECTURE §7.3). Fixtures:
// testdata/transcripts/claude-code/<version>/. The record layout is a
// Claude Code detail, so the parser lives here, behind the adapter boundary;
// internal/api hands it to internal/enrich/transcript as a plain function,
// which keeps internal/enrich free of harness field names and of any import
// of internal/adapter (ARCHITECTURE §4).

// Usage is the token usage of one transcript record of an assistant turn.
// Claude Code writes one record per content block, so one API message (one
// MessageID) may appear on several lines.
type Usage struct {
	MessageID     string // message.id, cleaned (printable, at most 128 characters)
	Model         string // message.model, cleaned
	Input         int64  // usage.input_tokens
	CacheRead     int64  // usage.cache_read_input_tokens (0 when absent)
	CacheCreation int64  // usage.cache_creation_input_tokens (0 when absent)
	Sidechain     bool   // isSidechain: the record belongs to a sub-agent
}

// maxTokens bounds each counter UsageFromLine accepts. No context window is
// anywhere near it, and three of them sum without overflow.
const maxTokens = 1 << 40

// usageMarker is a cheap filter: a line without it cannot carry usage, so
// UsageFromLine skips the JSON decode for user, attachment, and other
// records.
var usageMarker = []byte(`"usage"`)

// transcriptRecord is the part of a transcript line the meter reads. Every
// other field, content included, is skipped by the decoder and never kept.
type transcriptRecord struct {
	Type      string `json:"type"`
	Sidechain bool   `json:"isSidechain"`
	Message   *struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *struct {
			Input         *int64 `json:"input_tokens"`
			CacheRead     *int64 `json:"cache_read_input_tokens"`
			CacheCreation *int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// UsageFromLine reads one transcript line (without its newline). It reports
// false for every line that is not an assistant record with usage: other
// record types, a torn or corrupt line, a usage counter that is missing
// (input_tokens), negative, not an integer, or above 2^40. A false result
// is never an error; the caller skips the line.
//
// Only type, isSidechain, message.id, message.model and the three input
// counters are read. Text, thinking, tool input and tool results are never
// decoded into memory.
func UsageFromLine(line []byte) (Usage, bool) {
	if !bytes.Contains(line, usageMarker) {
		return Usage{}, false
	}
	var r transcriptRecord
	if err := json.Unmarshal(line, &r); err != nil {
		return Usage{}, false
	}
	if r.Type != "assistant" || r.Message == nil || r.Message.Usage == nil {
		return Usage{}, false
	}
	u := r.Message.Usage
	in, ok := tokenCount(u.Input, false)
	if !ok {
		return Usage{}, false
	}
	read, ok := tokenCount(u.CacheRead, true)
	if !ok {
		return Usage{}, false
	}
	create, ok := tokenCount(u.CacheCreation, true)
	if !ok {
		return Usage{}, false
	}
	return Usage{
		MessageID:     short(r.Message.ID),
		Model:         short(r.Message.Model),
		Input:         in,
		CacheRead:     read,
		CacheCreation: create,
		Sidechain:     r.Sidechain,
	}, true
}

// tokenCount validates one counter. A missing counter is 0 when optional.
func tokenCount(p *int64, optional bool) (int64, bool) {
	if p == nil {
		return 0, optional
	}
	if *p < 0 || *p > maxTokens {
		return 0, false
	}
	return *p, true
}

// ConfigDirEnv names the environment variable that moves Claude Code's
// configuration directory (default ~/.claude), transcripts included.
const ConfigDirEnv = "CLAUDE_CONFIG_DIR"

// TranscriptRoot returns the directory every Claude Code transcript lies
// under (RESEARCH §5.3): configDir/projects when configDir (the value of
// ConfigDirEnv) is a clean absolute path, else home/.claude/projects, or
// "" when neither is usable. A relative or unclean configDir is ignored.
// The context meter reads no transcript outside the result; the tailer
// still resolves it with EvalSymlinks and confines every read below it.
func TranscriptRoot(home, configDir string) string {
	if cleanAbs(configDir) {
		return filepath.Join(configDir, "projects")
	}
	if !cleanAbs(home) {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
}

// UsageVersionOK reports whether transcripts written by Claude Code version
// v carry real token usage: false only for a parseable version below
// MinVersion (2.1.307 fixed placeholder usage in sub-agent transcripts,
// TRD §9). An empty or unparseable version is accepted, as FR-14 never
// blocks on an unknown version.
func UsageVersionOK(v string) bool {
	got, ok := parseVersion(v)
	if !ok {
		return true
	}
	min, _ := parseVersion(MinVersion)
	return !less(got, min)
}
