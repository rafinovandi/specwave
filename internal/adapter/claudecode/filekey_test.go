package claudecode

import (
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// fileToolBody is the recorded 2.1.332 Bash PostToolUse fixture with the
// hook event, tool name, and tool input replaced. The Edit, Write, and
// NotebookEdit input shapes come from the hooks reference and the Agent SDK
// tool input types (RESEARCH §5.1, checked 2026-12-10); no 2.1.332 fixture
// records these tools.
func fileToolBody(t *testing.T, hookEvent, tool string, input map[string]any) []byte {
	t.Helper()
	kv := map[string]any{"hook_event_name": hookEvent, "tool_name": tool, "tool_input": input}
	switch hookEvent {
	case "PreToolUse":
		kv["tool_response"] = nil
		kv["duration_ms"] = nil
	case "PostToolUseFailure":
		kv["tool_response"] = nil
		kv["error"] = "File has not been read yet. Read it first before writing to it."
		kv["is_interrupt"] = false
	}
	return withFields(t, readFixture(t, "post-tool-use-bash-subagent.json"), kv)
}

// Spec claude-code-adapter "File target of file-writing tool calls":
// Edit names its file; Notebook edit; and Write on tool.fail.
func TestFileKeyOnWrites(t *testing.T) {
	tests := []struct {
		name, hook, tool string
		input            map[string]any
		kind             event.Kind
		want             string
	}{
		{"edit post", "PostToolUse", "Edit",
			map[string]any{"file_path": "/r/src/app.ts", "old_string": "a", "new_string": "b", "replace_all": false},
			event.KindToolPost, "/r/src/app.ts"},
		{"notebook pre", "PreToolUse", "NotebookEdit",
			map[string]any{"notebook_path": "/r/nb.ipynb", "cell_id": "c1", "new_source": "print(1)", "edit_mode": "replace"},
			event.KindToolPre, "/r/nb.ipynb"},
		{"write fail", "PostToolUseFailure", "Write",
			map[string]any{"file_path": "/r/out.txt", "content": "hello"},
			event.KindToolFail, "/r/out.txt"},
		{"multiedit post", "PostToolUse", "MultiEdit",
			map[string]any{"file_path": "/r/m.go", "edits": []any{map[string]any{"old_string": "a", "new_string": "b"}}},
			event.KindToolPost, "/r/m.go"},
		{"write pre", "PreToolUse", "Write",
			map[string]any{"file_path": "/r/new.md", "content": "x"},
			event.KindToolPre, "/r/new.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			evs := mustNormalize(t, newTest(true), fileToolBody(t, tt.hook, tt.tool, tt.input), meta)
			if len(evs) != 1 || evs[0].Kind != tt.kind {
				t.Fatalf("events = %v", evs)
			}
			p := payloadOf(t, evs[0])
			if p["file"] != tt.want {
				t.Errorf("file = %v, want %q (payload %v)", p["file"], tt.want, p)
			}
			for _, k := range []string{"file_hash", "file_len", "file_truncated"} {
				if _, ok := p[k]; ok {
					t.Errorf("capture on: %s present: %v", k, p)
				}
			}
			if p["tool"] != tt.tool {
				t.Errorf("tool = %v", p["tool"])
			}
		})
	}
}

// Spec: Capture off. file becomes file_hash and file_len, and the path
// appears nowhere in the encoded event.
func TestFileKeyCaptureOff(t *testing.T) {
	const path = "/r/secret-dir/report-draft.txt"
	for _, hook := range []string{"PreToolUse", "PostToolUse", "PostToolUseFailure"} {
		t.Run(hook, func(t *testing.T) {
			raw := fileToolBody(t, hook, "Write", map[string]any{"file_path": path, "content": "body text"})
			evs := mustNormalize(t, newTest(false), raw, meta)
			p := payloadOf(t, evs[0])
			if _, ok := p["file"]; ok {
				t.Errorf("file present with capture off: %v", p)
			}
			if p["file_hash"] != testMAC(path) || p["file_len"] != float64(len(path)) {
				t.Errorf("file_hash/file_len = %v/%v, want %s/%d", p["file_hash"], p["file_len"], testMAC(path), len(path))
			}
			if out := encode(t, evs); strings.Contains(out, "secret-dir") || strings.Contains(out, "report-draft") {
				t.Errorf("path leaked with capture off:\n%s", out)
			}
			checkNoLeak(t, raw, meta)
		})
	}
	// No hash key: only the length, never a plain digest.
	a := New(Options{CaptureContent: false})
	p := payloadOf(t, mustNormalize(t, a, fileToolBody(t, "PostToolUse", "Edit", map[string]any{"file_path": path}), meta)[0])
	if _, ok := p["file_hash"]; ok || p["file_len"] != float64(len(path)) {
		t.Errorf("no key: payload %v", p)
	}
}

// Spec: Other tools carry no file key; a file tool whose input names no
// path, or a path that is not a string, carries none either.
func TestNoFileKeyOnOtherTools(t *testing.T) {
	tests := []struct {
		name, tool string
		input      map[string]any
	}{
		{"read", "Read", map[string]any{"file_path": "/r/src/app.ts"}},
		{"bash", "Bash", map[string]any{"command": "touch /r/x", "description": "touch"}},
		{"agent", "Agent", map[string]any{"description": "d", "prompt": "p", "subagent_type": "qa", "file_path": "/r/y"}},
		{"edit without path", "Edit", map[string]any{"old_string": "a", "new_string": "b"}},
		{"edit empty path", "Edit", map[string]any{"file_path": ""}},
		{"write non-string path", "Write", map[string]any{"file_path": 7, "content": "x"}},
		{"notebook file_path only", "NotebookEdit", map[string]any{"file_path": "/r/nb.ipynb", "new_source": "x"}},
		{"lower-case tool", "edit", map[string]any{"file_path": "/r/a"}},
	}
	for _, tt := range tests {
		for _, capture := range []bool{true, false} {
			for _, hook := range []string{"PreToolUse", "PostToolUse", "PostToolUseFailure"} {
				evs := mustNormalize(t, newTest(capture), fileToolBody(t, hook, tt.tool, tt.input), meta)
				for _, e := range evs {
					p := payloadOf(t, e)
					for _, k := range []string{"file", "file_hash", "file_len", "file_truncated"} {
						if _, ok := p[k]; ok {
							t.Errorf("%s %s capture=%v: %s present on %s: %v", tt.name, hook, capture, k, e.Kind, p)
						}
					}
				}
			}
		}
	}
	// A non-object tool_input is ignored, not an error.
	raw := withFields(t, readFixture(t, "post-tool-use-bash-subagent.json"), map[string]any{"tool_name": "Edit", "tool_input": "x"})
	if p := payloadOf(t, mustNormalize(t, newTest(true), raw, meta)[0]); p["file"] != nil {
		t.Errorf("file from a string tool_input: %v", p)
	}
}

// A path over the 64 KiB content cap is cut, with file_truncated, file_hash
// and file_len over the whole value, like any other content key.
func TestFileKeyCapped(t *testing.T) {
	long := "/" + strings.Repeat("a", MaxContent+10)
	p := payloadOf(t, mustNormalize(t, newTest(true), fileToolBody(t, "PostToolUse", "Write", map[string]any{"file_path": long}), meta)[0])
	got, _ := p["file"].(string)
	if len(got) == 0 || len(got) > MaxContent || p["file_truncated"] != true || p["file_hash"] != testMAC(long) || p["file_len"] != float64(len(long)) {
		t.Errorf("len(file) = %d, truncated %v, len %v", len(got), p["file_truncated"], p["file_len"])
	}
}
