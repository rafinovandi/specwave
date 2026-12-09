package export

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// TestRedactedExportDropsFile is crew-card-liveliness task 3.3 (FR-71,
// SEC-06): the file a file-writing tool call names is content. A redacted
// export keeps no file, file_hash, or file_len on any tool event; a content
// export keeps file with a secret inside it masked.
func TestRedactedExportDropsFile(t *testing.T) {
	secret := fixtureSecrets()["github"]
	path := "/work/app/config-" + secret + ".env"
	ts := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	mk := func(kind event.Kind, payload map[string]any) event.Event {
		ts = ts.Add(time.Second)
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return event.Event{V: event.SchemaVersion, ID: event.NewID(), TS: ts, Harness: "claude-code",
			SessionID: "s-files", Agent: event.Agent{ID: "w1", Type: "backend"}, Kind: kind, Payload: b}
	}
	events := []event.Event{
		mk(event.KindToolPre, map[string]any{"tool": "Write", "call_id": "c1", "file": path}),
		mk(event.KindToolPost, map[string]any{"tool": "Write", "call_id": "c1", "file": path, "duration_ms": 4}),
		mk(event.KindToolPost, map[string]any{"tool": "Edit", "call_id": "c2", "file_hash": "9f2c00aa", "file_len": 31}),
		mk(event.KindToolFail, map[string]any{"tool": "Edit", "call_id": "c3", "file": path, "error": "denied"}),
	}
	for _, e := range events {
		if err := e.Validate(); err != nil {
			t.Fatalf("test event invalid: %v", err)
		}
	}

	t.Run("redacted", func(t *testing.T) {
		for _, e := range events {
			got := Event(e, false)
			for _, k := range payloadKeys(t, got.Payload) {
				if strings.HasPrefix(k, "file") {
					t.Errorf("%s: redacted payload %s keeps %s", e.Kind, got.Payload, k)
				}
			}
			if !bytes.Contains(got.Payload, []byte(`"call_id"`)) {
				t.Errorf("%s: redacted payload %s lost its metadata", e.Kind, got.Payload)
			}
		}
		html, jsonl := build(t, events, false)
		for name, out := range map[string][]byte{"html": html, "events.jsonl": jsonl} {
			for _, leak := range []string{"/work/app", secret, "9f2c00aa", `"file`} {
				if bytes.Contains(out, []byte(leak)) {
					t.Errorf("%s holds %q", name, leak)
				}
			}
		}
	})

	t.Run("include content", func(t *testing.T) {
		masked := "/work/app/config-[redacted].env"
		_, jsonl := build(t, events, true)
		if bytes.Contains(jsonl, []byte(secret)) {
			t.Fatal("content export holds the secret inside file")
		}
		files := 0
		for _, e := range decodeLines(t, jsonl) {
			var p map[string]any
			if len(e.Payload) == 0 || json.Unmarshal(e.Payload, &p) != nil {
				continue
			}
			if f, ok := p["file"]; ok {
				files++
				if f != masked {
					t.Errorf("%s: file = %v, want %q", e.Kind, f, masked)
				}
			}
		}
		if files != 3 {
			t.Errorf("content export kept file on %d events, want 3", files)
		}
	})
}
