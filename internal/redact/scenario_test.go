package redact

// Delta-spec scenario checks added in stage 3 (add-secret-redaction task
// 5.2) where an existing test left a THEN clause unasserted.

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// TestPatternEngineErrorInvalidPayload_NFR05_SEC06 is the scenario
// "Pattern engine error" for its second WHEN, a payload or Extra value that
// is not valid JSON, with every THEN clause asserted: redaction_failed:
// true, content keys reduced to K_hash (with a hash key) and K_len, no
// unknown top-level fields, and the event passes validation (NFR-05 fail
// closed; SEC-06 no content survives). TestFallback covers the panic WHEN;
// TestFallbackInvalidPayload checks only the failure flag and the payload.
func TestPatternEngineErrorInvalidPayload_NFR05_SEC06(t *testing.T) {
	r := New(Options{HashKey: testKey})
	for _, raw := range []string{`{"a":`, `not json`, `{"a":1} {}`, `[1,`, `{"a\x":1}`, `{"a":"\ud800\uZZZZ"}`} {
		in := ev(event.KindNote, "")
		in.Payload = json.RawMessage(raw)
		in.Extra = map[string]json.RawMessage{"future": json.RawMessage(`"x"`)}
		out, res := r.Event(in)
		if !res.Failed || res.Spans != 0 {
			t.Errorf("%q: result %+v, want Failed", raw, res)
		}
		if out.Extra != nil {
			t.Errorf("%q: unknown top-level fields kept: %v", raw, out.Extra)
		}
		if err := out.Validate(); err != nil {
			t.Errorf("%q: Validate: %v", raw, err)
		}
		if string(out.Payload) != `{"`+event.PayloadRedactionFailed+`":true}` {
			t.Errorf("%q: payload %s", raw, out.Payload)
		}
	}

	// A valid payload with an Extra value that is not valid JSON: the
	// content keys of the payload are reduced as well, and summary (derived
	// content) is dropped even when it is identifier-shaped.
	prompt := "use TOKEN=abc"
	in := ev(event.KindToolPre, `{"tool":"Bash","call_id":"toolu_1","prompt":`+jsonString(prompt)+
		`,"summary":"deploy","input":{"command":"x"},"input_hash":"aa","input_len":15}`)
	in.Extra = map[string]json.RawMessage{"future": json.RawMessage(`{bad`)}
	out, res := r.Event(in)
	if !res.Failed {
		t.Fatalf("result %+v, want Failed", res)
	}
	if out.Extra != nil {
		t.Errorf("unknown top-level fields kept: %v", out.Extra)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
	want := map[string]any{
		"tool": "Bash", "call_id": "toolu_1",
		"prompt_len": float64(len(prompt)), "prompt_hash": r.mac([]byte(prompt)),
		"input_hash": "aa", "input_len": 15.0,
		event.PayloadRedactionFailed: true,
	}
	if got := payloadOf(t, out); !reflect.DeepEqual(got, want) {
		t.Errorf("payload\n got %v\nwant %v", got, want)
	}
}
