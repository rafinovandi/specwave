package event

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestKindSamplesRoundTrip covers task 2.1: one sample per kind in
// testdata/events/kinds.jsonl decodes, validates, and re-encodes to the same
// JSON, and a second decode equals the first field for field.
func TestKindSamplesRoundTrip(t *testing.T) {
	lines := readSampleLines(t, filepath.Join(eventsDir, "kinds.jsonl"))
	seen := map[Kind]int{}
	prevID := ""
	for _, l := range lines {
		e, err := Decode(l.Data)
		if err != nil {
			t.Fatalf("line %d: decode: %v", l.N, err)
		}
		t.Run(string(e.Kind), func(t *testing.T) {
			seen[e.Kind]++
			if err := e.Validate(); err != nil {
				t.Errorf("line %d: validate: %v", l.N, err)
			}
			if e.ID <= prevID {
				t.Errorf("line %d: id %s does not sort after %s", l.N, e.ID, prevID)
			}
			prevID = e.ID
			if e.Extra != nil {
				t.Errorf("line %d: unexpected Extra %v", l.N, e.Extra)
			}
			got, out := roundTrip(t, e)
			if !sameJSON(t, l.Data, out) {
				t.Errorf("line %d: re-encoded JSON differs\n in: %s\nout: %s", l.N, l.Data, out)
			}
			if !reflect.DeepEqual(got, e) {
				t.Errorf("line %d: second decode differs\n got %+v\nwant %+v", l.N, got, e)
			}
		})
	}
	for _, k := range Kinds() {
		if seen[k] != 1 {
			t.Errorf("kinds.jsonl has %d samples of %q, want 1", seen[k], k)
		}
	}
	if len(lines) != len(Kinds()) {
		t.Errorf("kinds.jsonl has %d lines, want %d (one per kind)", len(lines), len(Kinds()))
	}
}

// TestRoundTripFieldForField is the "Round trip" scenario of the Event
// envelope requirement.
func TestRoundTripFieldForField(t *testing.T) {
	full := sampleEvent()
	minimal := Event{
		ID:        "01JDK3W8Q2M7X4T9B6N5R0C1ZB",
		TS:        time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Harness:   "claude-code",
		SessionID: "s",
		Agent:     Agent{ID: MainAgentID},
		Kind:      KindSessionStart,
	}
	withExtra := sampleEvent()
	withExtra.Extra = map[string]json.RawMessage{"x_future": json.RawMessage(`{"a":[1,2]}`)}
	nullPayload := sampleEvent()
	nullPayload.Payload = json.RawMessage(`null`)
	offset := sampleEvent()
	offset.TS = time.Date(2026, 11, 28, 10, 14, 15, 1, time.FixedZone("", 7*3600))

	tests := []struct {
		name string
		in   Event
	}{
		{"every field set", full},
		{"required fields only", minimal},
		{"unknown top-level field", withExtra},
		{"null payload", nullPayload},
		{"non-UTC timestamp with nanoseconds", offset},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, out := roundTrip(t, tt.in)
			if !got.TS.Equal(tt.in.TS) {
				t.Errorf("ts: got %v, want %v", got.TS, tt.in.TS)
			}
			got.TS, tt.in.TS = time.Time{}, time.Time{}
			if !reflect.DeepEqual(got, tt.in) {
				t.Errorf("round trip differs\nencoded %s\n    got %+v\n   want %+v", out, got, tt.in)
			}
		})
	}
}

func TestMinimalEncodingOmitsOptionalFields(t *testing.T) {
	e := Event{ID: "01JDK3W8Q2M7X4T9B6N5R0C1ZB", Harness: "h", SessionID: "s", Agent: Agent{ID: MainAgentID}, Kind: KindNote}
	out, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{"harness_version", "change_id", "stage", "payload", "raw_ref", "parent_source", "type", "model"} {
		if strings.Contains(string(out), `"`+absent+`"`) {
			t.Errorf("%s present in %s", absent, out)
		}
	}
	for _, present := range []string{`"v":0`, `"id":`, `"ts":`, `"harness":`, `"session_id":`, `"agent":{"id":"main"}`, `"kind":"note"`} {
		if !strings.Contains(string(out), present) {
			t.Errorf("%s missing from %s", present, out)
		}
	}
}

// TestExtraFieldPreserved is the "Event from a newer writer" scenario
// (NFR-07): an unknown top-level field survives decode and re-encode.
func TestExtraFieldPreserved(t *testing.T) {
	in := `{"v":0,"id":"01JDK3W8Q2M7X4T9B6N5R0C1ZA","ts":"2026-11-28T03:14:15.926Z","harness":"claude-code",` +
		`"session_id":"s","agent":{"id":"main"},"kind":"note","x_future":{"deep":[1,"two",{"three":3}]},"z_flag":true,"a_num":1.5e3}`
	e, err := Decode([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Extra) != 3 {
		t.Fatalf("Extra = %v, want 3 keys", e.Extra)
	}
	if !sameJSON(t, e.Extra["x_future"], []byte(`{"deep":[1,"two",{"three":3}]}`)) {
		t.Errorf("x_future = %s", e.Extra["x_future"])
	}
	out, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(t, []byte(in), out) {
		t.Errorf("re-encoded differs\n in: %s\nout: %s", in, out)
	}
	// Extra keys follow the known fields, sorted.
	s := string(out)
	if i, j, k := strings.Index(s, `"a_num"`), strings.Index(s, `"x_future"`), strings.Index(s, `"z_flag"`); !(strings.Index(s, `"kind"`) < i && i < j && j < k) {
		t.Errorf("extra fields not sorted after known ones: %s", s)
	}
}

func TestUnknownKindRoundTrips(t *testing.T) {
	in := `{"v":0,"id":"01JDK3W8Q2M7X4T9B6N5R0C1ZA","ts":"2026-11-28T03:14:15.926Z","harness":"claude-code",` +
		`"session_id":"s","agent":{"id":"main"},"kind":"agent.teleport","payload":{"to":"mars"}}`
	e, err := Decode([]byte(in))
	if err != nil {
		t.Fatalf("decode must accept an unknown kind: %v", err)
	}
	if e.Kind != "agent.teleport" || Known(e.Kind) {
		t.Errorf("kind = %q, Known = %v", e.Kind, Known(e.Kind))
	}
	out, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(t, []byte(in), out) {
		t.Errorf("re-encoded differs\n in: %s\nout: %s", in, out)
	}
}

func TestPayloadKeptRaw(t *testing.T) {
	in := `{"v":0,"id":"01JDK3W8Q2M7X4T9B6N5R0C1ZA","ts":"2026-11-28T03:14:15.926Z","harness":"h","session_id":"s",` +
		`"agent":{"id":"main"},"kind":"tool.post","payload":{"tool":"Bash","x_new":{"n":12345678901234567890}}}`
	e, err := Decode([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"tool":"Bash","x_new":{"n":12345678901234567890}}`; string(e.Payload) != want {
		t.Errorf("payload = %s, want %s", e.Payload, want)
	}
	out, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `12345678901234567890`) {
		t.Errorf("large number lost precision: %s", out)
	}
}

// TestUnsupportedVersion is the "Unsupported major version" scenario.
func TestUnsupportedVersion(t *testing.T) {
	tests := []struct {
		name string
		in   string
		v    int
	}{
		{"v1", `{"v":1,"id":"x","kind":"session.start"}`, 1},
		{"v1 with a reshaped agent", `{"v":1,"agent":"main","ts":12}`, 1},
		{"v2", `{"v":2}`, 2},
		{"negative", `{"v":-1}`, -1},
		{"upper-case key", `{"V":1}`, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := Decode([]byte(tt.in))
			if !errors.Is(err, ErrUnsupportedVersion) {
				t.Fatalf("err = %v, want ErrUnsupportedVersion", err)
			}
			var uv *UnsupportedVersionError
			if !errors.As(err, &uv) || uv.V != tt.v {
				t.Fatalf("err = %#v, want V=%d", err, tt.v)
			}
			if !strings.Contains(err.Error(), "unsupported schema version") {
				t.Errorf("message = %q", err.Error())
			}
			if !reflect.DeepEqual(e, Event{}) {
				t.Errorf("event = %+v, want zero", e)
			}
		})
	}
	// json.Unmarshal surfaces the same error.
	var e Event
	if err := json.Unmarshal([]byte(`{"v":1}`), &e); !errors.Is(err, ErrUnsupportedVersion) {
		t.Errorf("json.Unmarshal err = %v", err)
	}
}

func TestMissingVersionReadsAsV0(t *testing.T) {
	e, err := Decode([]byte(`{"id":"01JDK3W8Q2M7X4T9B6N5R0C1ZA","kind":"note"}`))
	if err != nil {
		t.Fatal(err)
	}
	if e.V != 0 || e.Kind != KindNote {
		t.Errorf("got %+v", e)
	}
}

func TestDecodeErrors(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"not json", `{"v":0,`},
		{"empty", ``},
		{"array", `[1,2]`},
		{"string", `"event"`},
		{"null", `null`},
		{"v is a string", `{"v":"0"}`},
		{"v is fractional", `{"v":0.5}`},
		{"ts is a number", `{"v":0,"ts":12}`},
		{"agent is a string", `{"v":0,"agent":"main"}`},
		{"stage is a list", `{"v":0,"stage":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := Decode([]byte(tt.in))
			if err == nil {
				t.Fatalf("want error, got %+v", e)
			}
			if errors.Is(err, ErrUnsupportedVersion) {
				t.Errorf("err = %v; a malformed v0 event is not an unsupported version", err)
			}
		})
	}
}

func TestKnownFieldsMatchCaseInsensitively(t *testing.T) {
	// encoding/json fills SessionID from "Session_ID"; it must not also be
	// kept in Extra, or the re-encoded event would carry it twice.
	e, err := Decode([]byte(`{"v":0,"Session_ID":"s","KIND":"note"}`))
	if err != nil {
		t.Fatal(err)
	}
	if e.SessionID != "s" || e.Kind != KindNote || e.Extra != nil {
		t.Errorf("got %+v", e)
	}
}

func TestMarshalExtra(t *testing.T) {
	t.Run("known-name keys in Extra are ignored", func(t *testing.T) {
		e := sampleEvent()
		e.Extra = map[string]json.RawMessage{"kind": json.RawMessage(`"bogus"`), "Session_ID": json.RawMessage(`"x"`)}
		out, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "bogus") || strings.Contains(string(out), "Session_ID") {
			t.Errorf("known-name extra leaked: %s", out)
		}
		plain := sampleEvent()
		want, _ := json.Marshal(plain)
		if string(out) != string(want) {
			t.Errorf("got %s, want %s", out, want)
		}
	})
	t.Run("invalid extra JSON is an error", func(t *testing.T) {
		e := sampleEvent()
		e.Extra = map[string]json.RawMessage{"x_bad": json.RawMessage(`{nope`)}
		if _, err := json.Marshal(e); err == nil {
			t.Error("want error")
		}
	})
	t.Run("invalid payload is an error", func(t *testing.T) {
		e := sampleEvent()
		e.Payload = json.RawMessage(`{nope`)
		if _, err := e.MarshalJSON(); err == nil {
			t.Error("want error")
		}
	})
	t.Run("extra key is escaped and value compacted", func(t *testing.T) {
		e := sampleEvent()
		e.Extra = map[string]json.RawMessage{"x\"q": json.RawMessage("{ \"a\" : 1 }")}
		out, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(string(out), `,"x\"q":{"a":1}}`) {
			t.Errorf("got %s", out)
		}
		back, err := Decode(out)
		if err != nil {
			t.Fatal(err)
		}
		if string(back.Extra["x\"q"]) != `{"a":1}` {
			t.Errorf("Extra = %v", back.Extra)
		}
	})
	t.Run("pointer and value encode the same", func(t *testing.T) {
		e := sampleEvent()
		e.Extra = map[string]json.RawMessage{"x_future": json.RawMessage(`1`)}
		a, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(&e)
		if err != nil {
			t.Fatal(err)
		}
		if string(a) != string(b) {
			t.Errorf("value %s != pointer %s", a, b)
		}
	})
}

func TestDecodeDoesNotAliasInput(t *testing.T) {
	in := []byte(`{"v":0,"kind":"note","payload":{"a":1},"x_future":[1]}`)
	e, err := Decode(in)
	if err != nil {
		t.Fatal(err)
	}
	for i := range in {
		in[i] = ' '
	}
	if string(e.Payload) != `{"a":1}` || string(e.Extra["x_future"]) != `[1]` {
		t.Errorf("decoded event aliases the input buffer: payload %s extra %s", e.Payload, e.Extra["x_future"])
	}
}

func TestEventInsideOtherJSON(t *testing.T) {
	// Event works as a nested value, as the SSE and export paths use it.
	type batch struct {
		Events []Event `json:"events"`
	}
	in := batch{Events: []Event{sampleEvent(), sampleEvent()}}
	in.Events[1].Extra = map[string]json.RawMessage{"x_future": json.RawMessage(`"y"`)}
	out, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var got batch
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Errorf("got %+v\nwant %+v", got, in)
	}
}

func TestKinds(t *testing.T) {
	ks := Kinds()
	if len(ks) != 30 {
		t.Errorf("len(Kinds()) = %d, want 30 (ARCHITECTURE §5)", len(ks))
	}
	seen := map[Kind]bool{}
	for _, k := range ks {
		if seen[k] {
			t.Errorf("duplicate kind %q", k)
		}
		seen[k] = true
		if !Known(k) {
			t.Errorf("Known(%q) = false", k)
		}
	}
	for _, k := range []Kind{"", "Note", "agent", "agent.teleport", "session.start "} {
		if Known(k) {
			t.Errorf("Known(%q) = true", k)
		}
	}
	ks[0] = "mutated"
	if Kinds()[0] != KindSessionStart {
		t.Error("Kinds() returns shared storage")
	}
}

func TestEnumLists(t *testing.T) {
	tests := []struct {
		name string
		got  func() []string
		want []string
	}{
		{"parent sources", ParentSources, []string{"explicit", "inferred", "unknown"}},
		{"stage ids", StageIDs, []string{"explore", "propose", "specs", "design", "tasks", "apply", "verify", "archive"}},
		{"stage statuses", StageStatuses, []string{"queued", "running", "done", "blocked", "failed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.got()
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
			got[0] = "mutated"
			if tt.got()[0] != tt.want[0] {
				t.Error("returns shared storage")
			}
		})
	}
}

// TestMainAgentID covers the Orchestrator identity requirement at the schema
// level: the constant is "main" and the samples use it for the main session.
func TestMainAgentID(t *testing.T) {
	if MainAgentID != "main" {
		t.Fatalf("MainAgentID = %q", MainAgentID)
	}
	for _, l := range readSampleLines(t, filepath.Join(eventsDir, "kinds.jsonl")) {
		e, err := Decode(l.Data)
		if err != nil {
			t.Fatal(err)
		}
		if (e.Kind == KindSessionStart || e.Kind == KindSessionEnd) && e.Agent.ID != MainAgentID {
			t.Errorf("line %d: %s agent.id = %q, want %q", l.N, e.Kind, e.Agent.ID, MainAgentID)
		}
	}
}
