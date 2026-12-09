package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// fileToolHook is the recorded 2.1.332 Bash PostToolUse fixture turned into
// a file-writing tool call: hook event, tool name, and tool input replaced.
// The Edit and Write input shapes are the hooks reference's (RESEARCH §5.1,
// checked 2026-12-10).
func fileToolHook(t *testing.T, hookEvent, tool string, input map[string]any) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(fixture(t, "post-tool-use-bash-subagent.json"), &m); err != nil {
		t.Fatal(err)
	}
	m["hook_event_name"], m["tool_name"], m["tool_input"] = hookEvent, tool, input
	if hookEvent == "PreToolUse" {
		delete(m, "tool_response")
		delete(m, "duration_ms")
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Spec claude-code-adapter "Hook response unchanged": a Write or Edit hook
// gets 200 and {} like any other tool hook, never updatedInput, continue, or
// a permission decision; the logged tool event carries the neutral file key
// (with capture off only file_hash and file_len).
func TestHookFileToolResponseUnchanged(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000001"
	hooks := []struct {
		hook, tool string
		input      map[string]any
		kind       event.Kind
		file       string
	}{
		{"PreToolUse", "Write", map[string]any{"file_path": "/workspace/project/notes.md", "content": "x"}, event.KindToolPre, "/workspace/project/notes.md"},
		{"PostToolUse", "Write", map[string]any{"file_path": "/workspace/project/notes.md", "content": "x"}, event.KindToolPost, "/workspace/project/notes.md"},
		{"PreToolUse", "Edit", map[string]any{"file_path": "/workspace/project/main.go", "old_string": "a", "new_string": "b"}, event.KindToolPre, "/workspace/project/main.go"},
		{"PostToolUse", "Edit", map[string]any{"file_path": "/workspace/project/main.go", "old_string": "a", "new_string": "b"}, event.KindToolPost, "/workspace/project/main.go"},
	}
	for _, capture := range []bool{true, false} {
		name := "capture_on"
		if !capture {
			name = "capture_off"
		}
		t.Run(name, func(t *testing.T) {
			it := newIngestT(t, func(o *IngestOptions) { o.Config.Store.CaptureContent = capture })
			for _, h := range hooks {
				rec := it.post("/v1/hooks/claude-code", fileToolHook(t, h.hook, h.tool, h.input), nil)
				assertHookBody(t, rec, "{}")
				for _, bad := range []string{"permissionDecision", "decision", "hookSpecificOutput", "additionalContext"} {
					if strings.Contains(rec.Body.String(), bad) {
						t.Errorf("%s %s: body %q contains %s", h.hook, h.tool, rec.Body.String(), bad)
					}
				}
			}
			var tools []event.Event
			for _, e := range it.logs(t)[session] {
				if strings.HasPrefix(string(e.Kind), "tool.") {
					tools = append(tools, e)
				}
			}
			if len(tools) != len(hooks) {
				t.Fatalf("logged %d tool events, want %d", len(tools), len(hooks))
			}
			for i, e := range tools {
				var p map[string]any
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					t.Fatal(err)
				}
				if e.Kind != hooks[i].kind {
					t.Errorf("event %d kind %s, want %s", i, e.Kind, hooks[i].kind)
				}
				if capture {
					if p["file"] != hooks[i].file {
						t.Errorf("event %d file = %v, want %q", i, p["file"], hooks[i].file)
					}
					continue
				}
				if _, ok := p["file"]; ok {
					t.Errorf("event %d: file kept with capture off: %v", i, p)
				}
				if h, _ := p["file_hash"].(string); h == "" || p["file_len"] != float64(len(hooks[i].file)) {
					t.Errorf("event %d: file_hash/file_len = %v/%v", i, p["file_hash"], p["file_len"])
				}
			}
		})
	}
}
