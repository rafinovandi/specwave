package claudecode

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// transcriptsRoot holds one directory of transcript fixtures per Claude Code
// version (testdata/transcripts/README.md).
const transcriptsRoot = "../../../testdata/transcripts/claude-code"

// readLines returns the lines of a fixture file, without newlines.
func readLines(t *testing.T, path string) [][]byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out [][]byte
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		out = append(out, append([]byte(nil), sc.Bytes()...))
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestUsageFromLine(t *testing.T) {
	tests := []struct {
		name string
		line string
		want Usage
		ok   bool
	}{
		{
			name: "assistant record",
			line: `{"type":"assistant","isSidechain":true,"message":{"id":"msg_1","model":"claude-opus-4-5","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":2,"cache_read_input_tokens":3,"cache_creation_input_tokens":5,"output_tokens":7}}}`,
			want: Usage{MessageID: "msg_1", Model: "claude-opus-4-5", Input: 2, CacheRead: 3, CacheCreation: 5, Sidechain: true},
			ok:   true,
		},
		{
			name: "cache counters absent read as zero",
			line: `{"type":"assistant","message":{"id":"m","usage":{"input_tokens":9}}}`,
			want: Usage{MessageID: "m", Input: 9},
			ok:   true,
		},
		{
			name: "control characters and long ids cleaned",
			line: `{"type":"assistant","message":{"id":"a\u0007b","model":"` + strings.Repeat("m", 300) + `","usage":{"input_tokens":1}}}`,
			want: Usage{MessageID: "ab", Model: strings.Repeat("m", 128), Input: 1},
			ok:   true,
		},
		{name: "user record", line: `{"type":"user","message":{"role":"user","usage":{"input_tokens":1}}}`},
		{name: "no usage marker", line: `{"type":"assistant","message":{"id":"m"}}`},
		{name: "usage null", line: `{"type":"assistant","message":{"id":"m","usage":null}}`},
		{name: "message missing", line: `{"type":"assistant","usage":{"input_tokens":1}}`},
		{name: "input missing", line: `{"type":"assistant","message":{"usage":{"cache_read_input_tokens":1}}}`},
		{name: "negative counter", line: `{"type":"assistant","message":{"usage":{"input_tokens":-1}}}`},
		{name: "fractional counter", line: `{"type":"assistant","message":{"usage":{"input_tokens":1.5}}}`},
		{name: "string counter", line: `{"type":"assistant","message":{"usage":{"input_tokens":"1"}}}`},
		{name: "huge counter", line: `{"type":"assistant","message":{"usage":{"input_tokens":1099511627777}}}`},
		{name: "negative cache counter", line: `{"type":"assistant","message":{"usage":{"input_tokens":1,"cache_read_input_tokens":-4}}}`},
		{name: "negative creation counter", line: `{"type":"assistant","message":{"usage":{"input_tokens":1,"cache_creation_input_tokens":-4}}}`},
		{name: "torn line", line: `{"type":"assistant","message":{"id":"m","usage":{"input_tokens":2,`},
		{name: "not an object", line: `["usage"]`},
		{name: "empty", line: ``},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := UsageFromLine([]byte(tt.line))
			if ok != tt.ok || got != tt.want {
				t.Errorf("UsageFromLine = %+v, %v; want %+v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

// TestUsageFromFixtures checks the parser against every recorded record
// layout: each fixture yields exactly the assistant records with usage
// (testdata/transcripts/README.md), including the repeated per-block
// records and the streaming partials, and skips every other line.
func TestUsageFromFixtures(t *testing.T) {
	tests := []struct {
		file      string
		records   int // assistant records parsed, repeats included
		ids       int // distinct message ids among them
		skipped   int // lines that are not usage records (torn line included)
		sidechain int // records with isSidechain
		maxCtx    int64
	}{
		{file: "2.1.332/subagent.jsonl", records: 10, ids: 7, skipped: 9, sidechain: 10, maxCtx: 75289},
		{file: "2.1.332/streaming-partials.jsonl", records: 4, ids: 2, skipped: 2, sidechain: 4, maxCtx: 1704},
		{file: "2.1.332/main.jsonl", records: 5, ids: 4, skipped: 5, sidechain: 1, maxCtx: 152002},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			ids := map[string]bool{}
			var records, skipped, side int
			var maxCtx int64
			for _, line := range readLines(t, filepath.Join(transcriptsRoot, tt.file)) {
				u, ok := UsageFromLine(line)
				if !ok {
					skipped++
					continue
				}
				records++
				ids[u.MessageID] = true
				if u.Sidechain {
					side++
				}
				if u.Model == "" {
					t.Errorf("record %s has no model", u.MessageID)
				}
				maxCtx = max(maxCtx, u.Input+u.CacheRead+u.CacheCreation)
			}
			if records != tt.records || len(ids) != tt.ids || skipped != tt.skipped || side != tt.sidechain || maxCtx != tt.maxCtx {
				t.Errorf("records %d ids %d skipped %d sidechain %d max %d; want %d %d %d %d %d",
					records, len(ids), skipped, side, maxCtx, tt.records, tt.ids, tt.skipped, tt.sidechain, tt.maxCtx)
			}
		})
	}
}

// TestUsageFixturesAnonymised fails when a transcript fixture holds anything
// but the placeholder content (testdata/transcripts/README.md).
func TestUsageFixturesAnonymised(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(transcriptsRoot, "*", "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no transcript fixtures: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"/Users/", "/home/", "C:\\\\"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s contains %q; anonymise it", f, bad)
			}
		}
	}
}

func TestTranscriptRoot(t *testing.T) {
	tests := []struct {
		name, home, config, want string
	}{
		{"default under home", "/home/u", "", filepath.Join("/home/u", ".claude", "projects")},
		{"CLAUDE_CONFIG_DIR wins", "/home/u", "/opt/claude-cfg", filepath.Join("/opt/claude-cfg", "projects")},
		{"CLAUDE_CONFIG_DIR without home", "", "/opt/claude-cfg", filepath.Join("/opt/claude-cfg", "projects")},
		{"relative CLAUDE_CONFIG_DIR ignored", "/home/u", "cfg", filepath.Join("/home/u", ".claude", "projects")},
		{"unclean CLAUDE_CONFIG_DIR ignored", "/home/u", "/opt/../cfg/", filepath.Join("/home/u", ".claude", "projects")},
		{"no home", "", "", ""},
		{"relative home", "relative", "", ""},
	}
	for _, tt := range tests {
		if got := TranscriptRoot(tt.home, tt.config); got != tt.want {
			t.Errorf("%s: TranscriptRoot(%q, %q) = %q, want %q", tt.name, tt.home, tt.config, got, tt.want)
		}
	}
}

func TestUsageVersionOK(t *testing.T) {
	tests := []struct {
		v  string
		ok bool
	}{
		{"2.1.306", false},
		{"2.0.999", false},
		{"1.9.400", false},
		{"2.1.307", true},
		{"2.1.332", true},
		{"3.0.0", true},
		{"", true},
		{"garbage", true},
	}
	for _, tt := range tests {
		if got := UsageVersionOK(tt.v); got != tt.ok {
			t.Errorf("UsageVersionOK(%q) = %v, want %v", tt.v, got, tt.ok)
		}
	}
}

func BenchmarkUsageFromLine(b *testing.B) {
	line := []byte(`{"parentUuid":"x","isSidechain":true,"type":"assistant","message":{"id":"msg_1","model":"claude-opus-4-5","content":[{"type":"text","text":"` + strings.Repeat("redacted ", 2000) + `"}],"usage":{"input_tokens":2,"cache_read_input_tokens":3,"cache_creation_input_tokens":5}}}`)
	b.SetBytes(int64(len(line)))
	for range b.N {
		if _, ok := UsageFromLine(line); !ok {
			b.Fatal("not parsed")
		}
	}
}

// FuzzUsageFromLine: any line is either skipped or yields bounded,
// non-negative counts and cleaned ids; the parser never panics.
func FuzzUsageFromLine(f *testing.F) {
	f.Add([]byte(`{"type":"assistant","message":{"id":"m","model":"x","usage":{"input_tokens":2,"cache_read_input_tokens":3,"cache_creation_input_tokens":5}}}`))
	f.Add([]byte(`{"type":"assistant","message":{"usage":{"input_tokens":1e3}}}`))
	f.Add([]byte(`"usage"`))
	f.Fuzz(func(t *testing.T, line []byte) {
		u, ok := UsageFromLine(line)
		if !ok {
			if u != (Usage{}) {
				t.Fatalf("skipped line returned %+v", u)
			}
			return
		}
		for _, n := range []int64{u.Input, u.CacheRead, u.CacheCreation} {
			if n < 0 || n > maxTokens {
				t.Fatalf("count %d out of range", n)
			}
		}
		if len([]rune(u.MessageID)) > 128 || len([]rune(u.Model)) > 128 {
			t.Fatalf("ids not cut: %q %q", u.MessageID, u.Model)
		}
	})
}
