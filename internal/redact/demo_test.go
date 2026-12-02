package redact

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The bundled demo session (FR-73, add-demo-session task 2.2) is synthetic
// and shown in public, so none of its files holds anything the masking rules
// match (SEC-06), read as plain text and, line by line, as the JSON the
// pipeline masks, and none holds the home directory of the machine that
// generated it. The generator (internal/api TestDemoSession) already checks
// every event it writes; this covers the committed bytes, the raw hook
// payloads, and the expected projection too.
func TestDemoSessionHoldsNoSecret(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "sessions")
	home, _ := os.UserHomeDir()
	for _, name := range []string{"demo.events.jsonl", "demo.expected.json", filepath.Join("raw", "demo.hooks.jsonl")} {
		t.Run(filepath.ToSlash(name), func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if _, n := Text(string(b)); n != 0 {
				t.Errorf("masking the file as text changes %d span(s)", n)
			}
			if strings.HasSuffix(name, ".jsonl") {
				for i, line := range bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n")) {
					if _, n, err := JSON(line); err != nil || n != 0 {
						t.Errorf("line %d: masking it as JSON changes %d span(s) (%v)", i+1, n, err)
					}
				}
			}
			if home != "" && len(home) > 1 && bytes.Contains(b, []byte(home)) {
				t.Errorf("holds this machine's home directory %q", home)
			}
		})
	}
}
