package project

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// TestGoldenLogsAreCanonical: every golden log line already is the form the
// server sends (event.Decode then MarshalJSON), compared as parsed JSON. So
// the TypeScript reducer, which only ever reads server-encoded events (SSE,
// /v1/state, and exports, which inline re-encoded events), never needs
// encoding/json's case-insensitive envelope keys, and the parity test can
// read these files with JSON.parse as they are (testdata/sessions/README.md).
func TestGoldenLogsAreCanonical(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(sessionsDir, "*"+eventsSuffix))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 0, 64<<10), maxLine)
			for n := 1; sc.Scan(); n++ {
				line := bytes.TrimSpace(sc.Bytes())
				if len(line) == 0 {
					continue
				}
				e, err := event.Decode(line)
				if err != nil {
					t.Fatalf("line %d: %v", n, err)
				}
				out, err := json.Marshal(e)
				if err != nil {
					t.Fatalf("line %d: %v", n, err)
				}
				if !reflect.DeepEqual(sameTS(t, parse(t, "line", line)), sameTS(t, parse(t, "re-encoded", out))) {
					t.Errorf("line %d is not canonical: re-encoding changes it\nfile: %s\nsent: %s", n, line, out)
				}
			}
			if err := sc.Err(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// sameTS replaces a parsed event's ts string with its instant, since RFC 3339
// spells one instant in more than one way (".100Z", ".1Z").
func sameTS(t *testing.T, v any) any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	if s, ok := m["ts"].(string); ok {
		ts, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t.Fatalf("ts %q: %v", s, err)
		}
		m["ts"] = ts.UTC().UnixNano()
	}
	return m
}
