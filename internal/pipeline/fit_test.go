package pipeline

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/store"
)

func writeFile(path string) error { return os.WriteFile(path, []byte("x"), 0o600) }

func big(n int, c string) string { return strings.Repeat(c, n) }

// Fit keeps events within the store's line cap, so Append never refuses one
// with ErrEventTooLarge (JSON escaping can grow a value up to six times).
func TestFit(t *testing.T) {
	const max = 64 << 10
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	cases := []struct {
		name        string
		payload     string
		extra       map[string]json.RawMessage
		wantChanged bool
		wantKeys    []string // present after Fit
		wantGone    []string // absent after Fit
	}{
		{name: "small", payload: `{"tool":"Bash"}`, wantKeys: []string{"tool"}},
		{
			name:        "one big value",
			payload:     `{"tool":"Bash","input":` + q(big(max, "a")) + `}`,
			wantChanged: true, wantKeys: []string{"tool", "input_truncated"}, wantGone: []string{"input"},
		},
		{
			name:        "escaping grows past the cap",
			payload:     `{"text":` + q(big(max/6+100, "<")) + `,"type":"user_prompt"}`,
			wantChanged: true, wantKeys: []string{"type", "text_truncated"}, wantGone: []string{"text"},
		},
		{
			name:        "largest removed first",
			payload:     `{"a":` + q(big(max/2, "a")) + `,"b":` + q(big(max/3, "b")) + `,"c":` + q(big(max/3, "c")) + `}`,
			wantChanged: true, wantKeys: []string{"a_truncated", "b"}, wantGone: []string{"a"},
		},
		{
			name:        "extra dropped",
			payload:     `{"tool":"x"}`,
			extra:       map[string]json.RawMessage{"x_big": json.RawMessage(q(big(max, "x")))},
			wantChanged: true, wantKeys: []string{"tool"},
		},
		{
			name:        "many small values",
			payload:     manySmall(max),
			wantChanged: true, wantKeys: []string{"truncated", "type"},
		},
		{
			name:        "not an object",
			payload:     q(big(max, "z")),
			wantChanged: true, wantKeys: []string{"truncated"},
		},
		{
			name:        "invalid payload",
			payload:     `{"broken"`,
			wantChanged: true, wantKeys: []string{"encode_failed"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := ev("s1", "main", event.KindNote, "")
			e.Payload = json.RawMessage(tc.payload)
			e.Extra = tc.extra
			out, data, changed := Fit(e, max)
			if changed != tc.wantChanged {
				t.Errorf("changed = %v, want %v", changed, tc.wantChanged)
			}
			if len(data) > max {
				t.Errorf("line %d bytes > %d", len(data), max)
			}
			want, _ := json.Marshal(out)
			if string(want) != string(data) {
				t.Error("data is not the canonical line of the returned event")
			}
			var m map[string]json.RawMessage
			if err := json.Unmarshal(out.Payload, &m); err != nil {
				t.Fatalf("payload %s: %v", out.Payload, err)
			}
			for _, k := range tc.wantKeys {
				if _, ok := m[k]; !ok {
					t.Errorf("key %q missing from %.200s", k, out.Payload)
				}
			}
			for _, k := range tc.wantGone {
				if _, ok := m[k]; ok {
					t.Errorf("key %q still present", k)
				}
			}
			if tc.extra != nil && out.Extra != nil {
				t.Error("Extra kept")
			}
			if err := out.Validate(); err != nil {
				t.Error(err)
			}
		})
	}
}

func manySmall(max int) string {
	var b strings.Builder
	b.WriteString(`{"type":"note_type"`)
	for i := 0; b.Len() < max+1000; i++ {
		b.WriteString(`,"k`)
		b.WriteString(strings.Repeat("0", 6-len(itoa(i))) + itoa(i))
		b.WriteString(`":"0123456789012345678901234567890123456789"`)
	}
	b.WriteString("}")
	return b.String()
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

// The production limit is the store's.
func TestMaxLineIsStoreLimit(t *testing.T) {
	if MaxLine != store.MaxLineBytes {
		t.Fatalf("MaxLine %d != store.MaxLineBytes %d", MaxLine, store.MaxLineBytes)
	}
}

// A secret-bearing event far over the store cap is appended (shrunk), not
// refused.
func TestOversizedEventIsAppended(t *testing.T) {
	st := openStore(t, t.TempDir())
	p := New(Options{Store: st})
	e := ev("s1", "main", event.KindToolPre, "")
	text, _ := json.Marshal(big(MaxLine/2, "<")) // 1 MiB of "<", 6 MiB once escaped (\u003c)
	e.Payload = json.RawMessage(`{"tool":"Bash","input":` + string(text) + `}`)
	p.Submit(e)
	closeP(t, p)
	evs := logOf(t, st, "s1")
	if len(evs) != 1 || !strings.Contains(string(evs[0].Payload), `"input_truncated":true`) {
		t.Fatalf("log has %d events", len(evs))
	}
	if p.Stats().Truncated != 1 {
		t.Errorf("Truncated = %d", p.Stats().Truncated)
	}
}
