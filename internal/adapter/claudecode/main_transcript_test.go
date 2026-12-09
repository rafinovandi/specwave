package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestPromptAndStopNotesNameTranscript checks that the notes made for main
// from UserPromptSubmit and Stop carry the orchestrator's checked
// transcript_path, so the context meter can start main's tail without a
// session.start (FR-50, show-agent-models design D3). A path with the wrong
// shape is left out with no transcript_rejected, a sub-agent's payload never
// carries one, and no other note gains the key.
func TestPromptAndStopNotesNameTranscript(t *testing.T) {
	load := func(t *testing.T, name string) map[string]any {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(hooksRoot, "2.1.332", name))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	with := func(name string, set map[string]any) func(t *testing.T) map[string]any {
		return func(t *testing.T) map[string]any {
			m := load(t, name)
			for k, v := range set {
				if v == nil {
					delete(m, k)
				} else {
					m[k] = v
				}
			}
			return m
		}
	}
	tests := []struct {
		name     string
		payload  func(t *testing.T) map[string]any
		noteType string
		want     bool // the payload's transcript_path is carried
	}{
		{"user-prompt-submit fixture", with("user-prompt-submit.json", nil), NoteUserPrompt, true},
		{"task-notification fixture", with("user-prompt-submit-task-notification.json", nil), NoteTaskNotification, true},
		{"workflow task-notification fixture", with("workflow-user-prompt-submit-task-notification.json", nil), NoteTaskNotification, true},
		{"stop fixture", with("stop.json", nil), NoteTurnEnd, true},
		{"stop relative path", with("stop.json", map[string]any{"transcript_path": "projects/x.jsonl"}), NoteTurnEnd, false},
		{"stop .txt path", with("stop.json", map[string]any{"transcript_path": "/tmp/x.txt"}), NoteTurnEnd, false},
		{"stop unclean path", with("stop.json", map[string]any{"transcript_path": "/tmp/a/../x.jsonl"}), NoteTurnEnd, false},
		{"stop double slash", with("stop.json", map[string]any{"transcript_path": "/tmp//x.jsonl"}), NoteTurnEnd, false},
		{"stop non-string path", with("stop.json", map[string]any{"transcript_path": 7}), NoteTurnEnd, false},
		{"stop no path", with("stop.json", map[string]any{"transcript_path": nil}), NoteTurnEnd, false},
		{"prompt relative path", with("user-prompt-submit.json", map[string]any{"transcript_path": "projects/x.jsonl"}), NoteUserPrompt, false},
		{"prompt .txt path", with("user-prompt-submit.json", map[string]any{"transcript_path": "/tmp/x.txt"}), NoteUserPrompt, false},
		{"stop with agent_id", with("stop.json", map[string]any{"agent_id": "a1b2c3", "agent_type": "Explore"}), NoteTurnEnd, false},
		{"prompt with agent_id", with("user-prompt-submit.json", map[string]any{"agent_id": "a1b2c3"}), NoteUserPrompt, false},
		{"notification", with("notification.json", nil), NoteNotification, false},
		{"skill expansion", with("user-prompt-expansion.json", nil), NoteSkill, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := tt.payload(t)
			raw, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			for _, capture := range []bool{true, false} {
				evs := mustNormalize(t, newTest(capture), raw, meta)
				if len(evs) != 1 {
					t.Fatalf("capture %v: %d events, want 1", capture, len(evs))
				}
				p := payloadOf(t, evs[0])
				if p["type"] != tt.noteType {
					t.Fatalf("capture %v: type %v, want %s", capture, p["type"], tt.noteType)
				}
				if _, ok := p["transcript_rejected"]; ok {
					t.Errorf("capture %v: transcript_rejected set on a %s note: %s", capture, tt.noteType, evs[0].Payload)
				}
				got, has := p["transcript_path"]
				if !tt.want {
					if has {
						t.Errorf("capture %v: transcript_path %v carried, want none", capture, got)
					}
					continue
				}
				if !has || got != in["transcript_path"] {
					t.Errorf("capture %v: transcript_path %v, want %v", capture, got, in["transcript_path"])
				}
				if evs[0].Agent.ID != "main" {
					t.Errorf("capture %v: agent %q, want main", capture, evs[0].Agent.ID)
				}
			}
		})
	}
}
