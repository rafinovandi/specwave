package redact

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

var testKey = bytes.Repeat([]byte{7}, 32)

func ev(kind event.Kind, payload string) event.Event {
	return event.Event{
		V:         event.SchemaVersion,
		ID:        "01JDQZ8Y7C4XKQ2M5N6P7R8S9T",
		TS:        time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC),
		Harness:   "claude-code",
		SessionID: "s1",
		Agent:     event.Agent{ID: "main"},
		Kind:      kind,
		Payload:   json.RawMessage(payload),
	}
}

func payloadOf(t *testing.T, e event.Event) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(e.Payload, &m); err != nil {
		t.Fatalf("payload %s: %v", e.Payload, err)
	}
	return m
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// TestEventToolPre is the spec scenario "API key in a tool command": the
// command and the summary show [redacted], the count is recorded, and the
// key is gone from the whole event (SEC-06).
func TestEventToolPre(t *testing.T) {
	cmd := "curl -H 'x-api-key: " + anthropicKey + "' https://api.example.com"
	in := ev(event.KindToolPre, `{"tool":"Bash","call_id":"toolu_1","summary":`+jsonString(cmd)+
		`,"input":{"command":`+jsonString(cmd)+`,"description":"call"},"input_hash":"ab12","input_len":120}`)
	out, res := New(Options{}).Event(in)
	if res.Failed || res.Spans != 2 {
		t.Fatalf("result %+v, want 2 spans", res)
	}
	data, _ := json.Marshal(out)
	if bytes.Contains(data, []byte(anthropicKey)) || bytes.Contains(data, []byte(anthropicKey[:20])) {
		t.Fatalf("key survived: %s", data)
	}
	p := payloadOf(t, out)
	want := "curl -H 'x-api-key: [redacted]' https://api.example.com"
	if p["summary"] != want || p["input"].(map[string]any)["command"] != want {
		t.Errorf("payload %s", out.Payload)
	}
	if p[event.PayloadRedacted] != 2.0 {
		t.Errorf("redacted = %v, want 2", p[event.PayloadRedacted])
	}
	// input_len is the masked input's length, never the original's (which
	// would give away the key's length); the hash is the adapter's.
	maskedInput, _ := json.Marshal(p["input"])
	if p["input_hash"] != "ab12" || p["input_len"] != float64(len(maskedInput)) || p["call_id"] != "toolu_1" {
		t.Errorf("metadata: %s (masked input %d bytes)", out.Payload, len(maskedInput))
	}
	if err := out.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
	// Key order is kept and the count comes last.
	if !strings.HasPrefix(string(out.Payload), `{"tool":"Bash","call_id":"toolu_1","summary":`) ||
		!strings.HasSuffix(string(out.Payload), `,"redacted":2}`) {
		t.Errorf("order: %s", out.Payload)
	}
}

// TestEventPrivateKeyOutput is the spec scenario "Private key in tool
// output": the whole block is replaced by one mask.
func TestEventPrivateKeyOutput(t *testing.T) {
	out := "$ cat id\n" + privateKey + "\n"
	in := ev(event.KindToolPost, `{"tool":"Bash","output":{"stdout":`+jsonString(out)+`,"stderr":"","interrupted":false}}`)
	got, res := New(Options{}).Event(in)
	if res.Spans != 1 {
		t.Fatalf("spans %d", res.Spans)
	}
	p := payloadOf(t, got)
	if s := p["output"].(map[string]any)["stdout"]; s != "$ cat id\n[redacted]\n" {
		t.Errorf("stdout = %q", s)
	}
	if bytes.Contains(got.Payload, []byte("PRIVATE KEY")) || bytes.Contains(got.Payload, []byte(pemBody[:30])) {
		t.Errorf("key material left: %s", got.Payload)
	}
}

// TestEventTwoSecretsInBrief is the spec scenario "Count shown".
func TestEventTwoSecretsInBrief(t *testing.T) {
	brief := "Deploy with " + githubToken + " and AWS id " + awsKeyID + "."
	in := ev(event.KindToolPre, `{"tool":"Agent","prompt":`+jsonString(brief)+`,"prompt_hash":"ff","prompt_len":70}`)
	got, res := New(Options{}).Event(in)
	p := payloadOf(t, got)
	if res.Spans != 2 || p[event.PayloadRedacted] != 2.0 {
		t.Errorf("spans %d, payload %s", res.Spans, got.Payload)
	}
	if p["prompt"] != "Deploy with [redacted] and AWS id [redacted]." {
		t.Errorf("prompt %q", p["prompt"])
	}
}

func TestEventJSONWalk(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		want  string
		spans int
	}{
		{"no secret is byte-identical", `{"tool":"Read","input":{"file_path":"/w/a.go"}}`, `{"tool":"Read","input":{"file_path":"/w/a.go"}}`, 0},
		{"secret-like key masks the value", `{"input":{"api_key":"abc","n":1}}`, `{"input":{"api_key":"[redacted]","n":1},"redacted":1}`, 1},
		{"secret-like key over a container", `{"raw":{"credentials":{"user":"u","pass":["p1","p2"]},"ok":"x"}}`, `{"raw":{"credentials":{"user":"[redacted]","pass":["[redacted]","[redacted]"]},"ok":"x"},"redacted":3}`, 3},
		{"number under a secret-like key is masked", `{"input":{"password":1234}}`, `{"input":{"password":"[redacted]"},"redacted":1}`, 1},
		{"number under a plural key stays", `{"usage":{"input_tokens":2,"max_tokens":4096}}`, `{"usage":{"input_tokens":2,"max_tokens":4096}}`, 0},
		{"token as a top-level key", `{` + jsonString(githubToken) + `:1}`, `{"[redacted]":1,"redacted":1}`, 1},
		{"empty secret value", `{"input":{"token":""}}`, `{"input":{"token":""}}`, 0},
		{"secret in an object key", `{"raw":{` + jsonString(githubToken) + `:1}}`, `{"raw":{"[redacted]":1},"redacted":1}`, 1},
		{"escaped string", `{"text":"line\nexport GITHUB_TOKEN=abc&<b"}`, `{"text":"line\nexport GITHUB_TOKEN=[redacted]\u0026\u003cb","redacted":1}`, 1},
		{"array payload", `[` + jsonString(githubToken) + `]`, `["[redacted]"]`, 1},
		{"string payload", jsonString(awsKeyID), `"[redacted]"`, 1},
		{"prior count is carried over", `{"text":` + jsonString(awsKeyID) + `,"redacted":2}`, `{"text":"[redacted]","redacted":3}`, 1},
		{"bad prior count dropped", `{"redacted":"x"}`, `{}`, 0},
		{"whitespace kept", `{ "a" : [ 1 , "b" ] }`, `{"a":[ 1 , "b" ]}`, 0},
		{"empty payload", ``, ``, 0},
		{"escaped top-level key kept as written", `{"api\u005fkey":"v","n":[1,{"t\u006fken":"w"}]}`, `{"api\u005fkey":"[redacted]","n":[1,{"t\u006fken":"[redacted]"}],"redacted":2}`, 2},
		{"escaped secret value kept as mask", `{"x":{"password":"[redacted]"}}`, `{"x":{"password":"[redacted]"}}`, 0},
		{"empty object", ` { } `, `{}`, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, res := New(Options{}).Event(ev(event.KindNote, tt.in))
			if res.Failed {
				t.Fatalf("failed")
			}
			if string(got.Payload) != tt.want || res.Spans != tt.spans {
				t.Errorf("payload %s spans %d\nwant    %s spans %d", got.Payload, res.Spans, tt.want, tt.spans)
			}
		})
	}
}

func TestEventExtra(t *testing.T) {
	in := ev(event.KindNote, `{"type":"x"}`)
	in.Extra = map[string]json.RawMessage{"future": json.RawMessage(`{"secret":"s3","n":` + jsonString(npmToken) + `}`), "plain": json.RawMessage(`1`)}
	got, res := New(Options{}).Event(in)
	if res.Spans != 2 {
		t.Fatalf("spans %d", res.Spans)
	}
	if string(got.Extra["future"]) != `{"secret":"[redacted]","n":"[redacted]"}` || string(got.Extra["plain"]) != `1` {
		t.Errorf("extra %s %s", got.Extra["future"], got.Extra["plain"])
	}
	if string(in.Extra["future"]) == string(got.Extra["future"]) {
		t.Error("input Extra modified or not masked")
	}
	if err := got.Validate(); err != nil {
		t.Error(err)
	}
}

// TestEventDoesNotModifyInput: the caller's event and its slices stay as
// they were.
func TestEventDoesNotModifyInput(t *testing.T) {
	raw := `{"text":` + jsonString(githubToken) + `}`
	in := ev(event.KindNote, raw)
	keep := append([]byte(nil), in.Payload...)
	out, _ := New(Options{}).Event(in)
	if !bytes.Equal(in.Payload, keep) {
		t.Error("input payload modified")
	}
	out.Payload[0] = 'X'
	if !bytes.Equal(in.Payload, keep) {
		t.Error("output shares the input's memory")
	}
}

// TestEventIdempotent: masking a masked event changes nothing.
func TestEventIdempotent(t *testing.T) {
	r := New(Options{})
	for _, cmd := range []string{"x " + jwt, awsKeyID + anthropicKey, awsKeyID + "Bearer " + bearerTok, awsKeyID + githubToken, awsKeyID + "auth=" + envSecret} {
		in := ev(event.KindToolPre, `{"summary":`+jsonString("TOKEN="+envSecret)+`,"input":{"command":`+jsonString(cmd)+`}}`)
		once, _ := r.Event(in)
		twice, res := r.Event(once)
		if !bytes.Equal(once.Payload, twice.Payload) || res.Spans != 0 {
			t.Errorf("once %s\ntwice %s (%d)", once.Payload, twice.Payload, res.Spans)
		}
	}
}

// TestFallback is the spec scenario "Pattern engine error": a panic in
// masking or an unreadable payload never reaches the caller; content keys
// leave as hash and length only (NFR-05, task 3.2).
func TestFallback(t *testing.T) {
	payload := `{"type":"user_prompt","tool":"Bash","call_id":"toolu_1","status":"two words","cwd":"/w",` +
		`"prompt":` + jsonString("hello "+anthropicKey) + `,"prompt_hash":"aa11","prompt_len":5,` +
		`"command":"rm -rf x","summary":"rm -rf x","input":{"command":"rm"},"input_hash":"bb22","input_len":16,` +
		`"input_truncated":true,"duration_ms":12,"keys":["a"],"redacted":1}`
	for _, tt := range []struct {
		name string
		key  []byte
	}{{"with key", testKey}, {"without key", nil}, {"short key", testKey[:31]}} {
		t.Run(tt.name, func(t *testing.T) {
			failpoint = func() { panic("injected") }
			defer func() { failpoint = nil }()
			in := ev(event.KindNote, payload)
			in.Extra = map[string]json.RawMessage{"future": json.RawMessage(`"x"`)}
			out, res := New(Options{HashKey: tt.key}).Event(in)
			if !res.Failed {
				t.Fatal("not failed")
			}
			if out.Extra != nil {
				t.Error("Extra kept")
			}
			if err := out.Validate(); err != nil {
				t.Errorf("Validate: %v", err)
			}
			p := payloadOf(t, out)
			want := map[string]any{
				"type": "user_prompt", "tool": "Bash", "call_id": "toolu_1",
				"prompt_hash": "aa11", "prompt_len": 5.0,
				"command_len": 8.0,
				"input_hash":  "bb22", "input_len": 16.0, "input_truncated": true,
				"duration_ms": 12.0, "redacted": 1.0, event.PayloadRedactionFailed: true,
			}
			if len(tt.key) >= MinHashKey {
				want["command_hash"] = New(Options{HashKey: tt.key}).mac([]byte("rm -rf x"))
			}
			if !reflect.DeepEqual(p, want) {
				t.Errorf("payload\n got %v\nwant %v", p, want)
			}
		})
	}
}

func TestFallbackInvalidPayload(t *testing.T) {
	for _, raw := range []string{`{"a":`, `not json`, `{"a":1} {}`, `[1,`, `{"a\x":1}`, `{"a":"\ud800\uZZZZ"}`} {
		in := ev(event.KindNote, "")
		in.Payload = json.RawMessage(raw)
		out, res := New(Options{}).Event(in)
		if !res.Failed || string(out.Payload) != `{"redaction_failed":true}` {
			t.Errorf("%q: %+v %s", raw, res, out.Payload)
		}
	}
	in := ev(event.KindNote, `{"a":1}`)
	in.Extra = map[string]json.RawMessage{"x": json.RawMessage(`{bad`)}
	if _, res := New(Options{}).Event(in); !res.Failed {
		t.Error("invalid Extra did not fail closed")
	}
}

// TestFallbackPanics: even a panic inside the fallback yields a valid
// event.
func TestFallbackPanics(t *testing.T) {
	failpoint = func() { panic("injected") }
	defer func() { failpoint = nil }()
	r := New(Options{})
	out := r.fallback(ev(event.KindNote, `{"a":1}`)) // fallback calls no Text; force the path through a nil map write
	if out.Validate() != nil {
		t.Fatal("invalid")
	}
	// Force the recover branch: a payload whose members cannot be built.
	bad := ev(event.KindNote, `{"a":1}`)
	bad.Payload = nil
	out = r.fallback(bad)
	if string(out.Payload) != `{"redaction_failed":true}` {
		t.Errorf("payload %s", out.Payload)
	}
}

func TestJSONInvalid(t *testing.T) {
	if _, _, err := JSON([]byte(`{"a"`)); err == nil {
		t.Error("no error")
	}
	if _, _, err := walk([]byte(`]`), walkOpts{}); err == nil {
		t.Error("walk accepted a stray bracket")
	}
	if _, _, err := walk([]byte(`"abc`), walkOpts{}); err == nil {
		t.Error("walk accepted an open string")
	}
}

func TestNewCopiesKey(t *testing.T) {
	k := append([]byte(nil), testKey...)
	r := New(Options{HashKey: k})
	k[0] = 0
	if r.key[0] != 7 {
		t.Error("key not copied")
	}
	if New(Options{HashKey: testKey[:8]}).mac([]byte("x")) != "" {
		t.Error("short key used")
	}
}

// TestConcurrent runs Event from many goroutines (-race).
func TestConcurrent(t *testing.T) {
	r := New(Options{HashKey: testKey})
	in := ev(event.KindToolPre, `{"input":{"command":`+jsonString("TOKEN="+envSecret)+`}}`)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if out, res := r.Event(in); res.Spans != 1 || bytes.Contains(out.Payload, []byte(envSecret)) {
					t.Error("bad result")
					return
				}
			}
		}()
	}
	wg.Wait()
}
