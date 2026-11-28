package event

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// eventsDir is the repository's testdata/events directory (schema samples).
var eventsDir = filepath.Join("..", "..", "testdata", "events")

// sampleLine is one non-blank line of a JSONL sample file.
type sampleLine struct {
	N    int // 1-based line number
	Data []byte
}

// readSampleLines returns every non-blank line of a JSONL file.
func readSampleLines(t testing.TB, path string) []sampleLine {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	var out []sampleLine
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		out = append(out, sampleLine{N: n, Data: append([]byte(nil), line...)})
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return out
}

// sameJSON reports whether a and b decode to the same JSON value. A
// top-level "ts" string is compared as an instant: Go writes RFC 3339 with
// trailing fractional zeros trimmed ("15.1Z" for "15.100Z"), which is the
// same time in different text.
func sameJSON(t testing.TB, a, b []byte) bool {
	t.Helper()
	var va, vb any
	if err := json.Unmarshal(a, &va); err != nil {
		t.Fatalf("sameJSON: %v: %s", err, a)
	}
	if err := json.Unmarshal(b, &vb); err != nil {
		t.Fatalf("sameJSON: %v: %s", err, b)
	}
	normalizeTS(t, va)
	normalizeTS(t, vb)
	return reflect.DeepEqual(va, vb)
}

func normalizeTS(t testing.TB, v any) {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		return
	}
	s, ok := m["ts"].(string)
	if !ok {
		return
	}
	ts, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatalf("ts %q: %v", s, err)
	}
	m["ts"] = ts.UTC().Format(time.RFC3339Nano)
}

// roundTrip encodes e with json.Marshal and decodes the result with Decode.
func roundTrip(t testing.TB, e Event) (Event, []byte) {
	t.Helper()
	out, err := json.Marshal(e)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got, err := Decode(out)
	if err != nil {
		t.Fatalf("decode %s: %v", out, err)
	}
	return got, out
}

// sampleEvent is a valid event with every field set.
func sampleEvent() Event {
	return Event{
		V:              SchemaVersion,
		ID:             "01JDK3W8Q2M7X4T9B6N5R0C1ZA",
		TS:             time.Date(2026, 11, 28, 3, 14, 15, 926_000_000, time.UTC),
		Harness:        "claude-code",
		HarnessVersion: "2.1.332",
		SessionID:      "b1f0",
		ChangeID:       "add-auth",
		Agent: Agent{
			ID:           "a1cf",
			Type:         "backend-engineer",
			ParentID:     MainAgentID,
			ParentSource: ParentInferred,
			Model:        "claude-sonnet",
		},
		Kind:    KindMsgBrief,
		Stage:   &Stage{ID: StageApply, Status: StatusRunning},
		Payload: json.RawMessage(`{"from":"main","to":"a1cf","text":"go"}`),
		RawRef:  "session.jsonl#L4182",
	}
}
