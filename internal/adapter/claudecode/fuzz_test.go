package claudecode

import (
	"bytes"
	"encoding/json"
	"sort"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/event"
)

// FuzzNormalize: for any input, Normalize does not panic, returns no error,
// returns at least one event, and every event passes Validate and encodes.
// With capture off it also checks the no-leak property (checkNoLeak).
// Run: go test ./internal/adapter/claudecode -run '^$' -fuzz=FuzzNormalize -fuzztime=60s
func FuzzNormalize(f *testing.F) {
	for _, fx := range versionFixtures(f) {
		f.Add(fx.data, true, metaFor(fx).HarnessVersion)
	}
	for _, s := range []string{
		``, `{`, `{"hook_event_name":`, `null`, `[]`, `{}`, `"x"`,
		`{"session_id":"s","hook_event_name":"FutureEvent"}`,
		`{"session_id":"s","agent_id":"main","hook_event_name":"PreToolUse"}`,
		`{"session_id":"s","hook_event_name":"PreToolUse","tool_name":"Agent","tool_input":{"prompt":7,"subagent_type":[]}}`,
		`{"session_id":"s","hook_event_name":"PostToolUse","tool_name":"Agent","tool_response":{"agentId":"../x"},"duration_ms":1e999}`,
		`{"session_id":"s","hook_event_name":"UserPromptSubmit","prompt":"<task-notification><result></task-notification>"}`,
		`{"session_id":"s","hook_event_name":"UserPromptSubmit","prompt":"<task-notification><task-id>sk live SECRET/42</task-id><tool-use-id>sk live SECRET/42</tool-use-id><status>sk live SECRET/42</status><result>x </task-notification> y</result></task-notification>"}`,
		`{"session_id":"s","hook_event_name":"Future","password is hunter2":1,"t":"\u00e9\ud83d\ude00\ud800x\"\\\/\b\f\n\r\t"}`,
	} {
		f.Add([]byte(s), false, "2.1.300")
	}
	f.Fuzz(func(t *testing.T, raw []byte, capture bool, version string) {
		a := New(Options{CaptureContent: capture, HashKey: testKey})
		evs, err := a.Normalize(raw, adapter.Meta{Now: time.Unix(1_790_000_000, 123456789), HarnessVersion: version})
		if err != nil {
			t.Fatalf("error: %v", err)
		}
		if len(evs) == 0 {
			t.Fatal("no events")
		}
		for _, e := range evs {
			if err := e.Validate(); err != nil {
				t.Fatalf("invalid event: %v", err)
			}
			b, err := json.Marshal(e)
			if err != nil {
				t.Fatalf("encode: %v", err)
			}
			if _, err := event.Decode(b); err != nil {
				t.Fatalf("decode: %v", err)
			}
		}
		if !capture {
			checkNoLeak(t, raw, adapter.Meta{Now: fixedNow, HarnessVersion: version})
		}
	})
}

// BenchmarkNormalize runs every recorded fixture; ns/op is per payload.
func BenchmarkNormalize(b *testing.B) {
	fs := versionFixtures(b)
	for _, capture := range []bool{true, false} {
		name := "capture_on"
		if !capture {
			name = "capture_off"
		}
		b.Run(name, func(b *testing.B) {
			a := New(Options{CaptureContent: capture, HashKey: testKey})
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				fx := fs[i%len(fs)]
				if _, err := a.Normalize(fx.data, adapter.Meta{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestNormalizeLatency measures the per-payload p99 over every fixture
// (largest is about 4 KB) and holds it to the NFR-01 hook budget. The
// recorded number is the -race-free run; under -race it is several times
// slower and still far inside 20 ms.
func TestNormalizeLatency(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	fs := versionFixtures(t)
	a := New(Options{CaptureContent: true, HashKey: testKey})
	const rounds = 200
	d := make([]time.Duration, 0, rounds*len(fs))
	for r := 0; r < rounds; r++ {
		for _, fx := range fs {
			start := time.Now()
			if _, err := a.Normalize(fx.data, adapter.Meta{}); err != nil {
				t.Fatal(err)
			}
			d = append(d, time.Since(start))
		}
	}
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	p50, p99 := d[len(d)/2], d[len(d)*99/100]
	t.Logf("Normalize over %d payloads: p50 %v, p99 %v, max %v", len(d), p50, p99, d[len(d)-1])
	if p99 > 20*time.Millisecond {
		t.Errorf("p99 %v exceeds the 20 ms NFR-01 budget", p99)
	}
}

// FuzzJSONString: jsonString decodes every valid JSON string literal exactly
// as json.Unmarshal does.
// Run: go test ./internal/adapter/claudecode -run '^$' -fuzz=FuzzJSONString -fuzztime=30s
func FuzzJSONString(f *testing.F) {
	for _, s := range []string{`""`, `"plain"`, `"\u00e9\ud83d\ude00"`, `"\ud800x"`, `"\ud800\u0041"`, `"\udc00"`, `"\"\\\/\b\f\n\r\t"`, "\"\xff\xfe ok\"", `"\u2028<>&"`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, v []byte) {
		var want string
		// splitObject hands over exact literals, no surrounding space.
		if json.Unmarshal(v, &want) != nil || len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' {
			return
		}
		got, ok := jsonString(v)
		if !ok || got != want {
			t.Fatalf("jsonString(%q) = %q, %v; json.Unmarshal gives %q", v, got, ok, want)
		}
	})
}

// FuzzScan: on any valid JSON, splitObject, arrayLen and compact agree with
// encoding/json (map[string]json.RawMessage, []json.RawMessage, json.Compact).
// Run: go test ./internal/adapter/claudecode -run '^$' -fuzz=FuzzScan -fuzztime=30s
func FuzzScan(f *testing.F) {
	for _, fx := range versionFixtures(f) {
		f.Add(fx.data)
	}
	for _, s := range []string{`{}`, `[]`, ` { "a" : [ 1 , {"b":"}\"]"} ] , "a":2 } `, `[1,"x",[],{}, null ,true]`, `{"kéy":"v\\"}`, `"s"`, `12`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, d []byte) {
		if !json.Valid(d) {
			return
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(d, &m) == nil && m != nil {
			got, ok := splitObject(d)
			if !ok || len(got) != len(m) {
				t.Fatalf("splitObject(%s): %v %v, want %d members", d, got, ok, len(m))
			}
			for k, v := range m {
				if string(compact(got[k])) != string(compact(v)) {
					t.Fatalf("splitObject(%s)[%q] = %s, want %s", d, k, got[k], v)
				}
			}
		} else if _, ok := splitObject(d); ok {
			t.Fatalf("splitObject(%s) accepted a non-object", d)
		}
		var a []json.RawMessage
		if json.Unmarshal(d, &a) == nil && a != nil {
			if n, ok := arrayLen(d); !ok || n != len(a) {
				t.Fatalf("arrayLen(%s) = %d %v, want %d", d, n, ok, len(a))
			}
		} else if _, ok := arrayLen(d); ok {
			t.Fatalf("arrayLen(%s) accepted a non-array", d)
		}
		var want bytes.Buffer
		if err := json.Compact(&want, d); err != nil {
			t.Fatal(err)
		}
		if got := compact(d); !bytes.Equal(got, want.Bytes()) {
			t.Fatalf("compact(%q) = %q, json.Compact gives %q", d, got, want.Bytes())
		}
	})
}
