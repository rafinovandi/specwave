package event

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"unicode/utf8"
)

func TestEachMember(t *testing.T) {
	type kv struct{ K, V string }
	tests := []struct {
		name string
		in   string
		want []kv
		ok   bool
	}{
		{"empty object", `{}`, nil, true},
		{"empty object with space", " { \n} ", nil, true},
		{"scalars", `{"a":1,"b":-2.5e3,"c":true,"d":null,"e":"s"}`,
			[]kv{{"a", "1"}, {"b", "-2.5e3"}, {"c", "true"}, {"d", "null"}, {"e", `"s"`}}, true},
		{"nested values with tricky strings", `{"a":{"b":[1,{"c":"}]\"{"}]},"d":["]","\\"]}`,
			[]kv{{"a", `{"b":[1,{"c":"}]\"{"}]}`}, {"d", `["]","\\"]`}}, true},
		{"whitespace everywhere", "{ \"a\" :\t[ 1 , 2 ] ,\r\n\"b\" : \"x\" }",
			[]kv{{"a", "[ 1 , 2 ]"}, {"b", `"x"`}}, true},
		{"escaped key", `{"xA":1,"q\"k":2}`, []kv{{"xA", "1"}, {`q"k`, "2"}}, true},
		{"not an object", `[1]`, nil, false},
		{"empty input", ``, nil, false},
		{"key not a string", `{a:1}`, nil, false},
		{"unterminated key", `{"a`, nil, false},
		{"bad escape in key", `{"\x":1}`, nil, false},
		{"missing colon", `{"a" 1}`, nil, false},
		{"missing value", `{"a":}`, nil, false},
		{"value at end of input", `{"a":`, nil, false},
		{"unterminated string value", `{"a":"x`, nil, false},
		{"unterminated nested string", `{"a":["x`, nil, false},
		{"unterminated object value", `{"a":{"b":1`, nil, false},
		{"bad separator", `{"a":1;"b":2}`, []kv{{"a", "1"}}, false},
		{"no closing brace", `{"a":1`, []kv{{"a", "1"}}, false},
		{"trailing comma at end", `{"a":1,`, []kv{{"a", "1"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []kv
			ok := eachMember([]byte(tt.in), func(k string, raw []byte) { got = append(got, kv{k, string(raw)}) })
			if ok != tt.ok || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("eachMember(%q) = %v, %v; want %v, %v", tt.in, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestEscapedVersionKey(t *testing.T) {
	// "v" is "v"; encoding/json and the version check agree on it.
	if _, err := Decode([]byte(`{"v":1}`)); !errors.Is(err, ErrUnsupportedVersion) {
		t.Errorf("err = %v, want ErrUnsupportedVersion", err)
	}
	e, err := Decode([]byte(`{"v":0,"xA":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(e.Extra["xA"]) != "1" || len(e.Extra) != 1 {
		t.Errorf("Extra = %v", e.Extra)
	}
}

func TestNullFollowsEncodingJSONConvention(t *testing.T) {
	if _, err := Decode([]byte(" null ")); !errors.Is(err, errNullEvent) {
		t.Errorf("Decode(null) err = %v", err)
	}
	e := sampleEvent()
	if err := json.Unmarshal([]byte(`null`), &e); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(e, sampleEvent()) {
		t.Error("json.Unmarshal(null) changed the event")
	}
	var list []Event
	if err := json.Unmarshal([]byte(`[null]`), &list); err != nil || len(list) != 1 || !reflect.DeepEqual(list[0], Event{}) {
		t.Errorf("[null] = %+v, %v", list, err)
	}
}

func TestTrailingDataRejected(t *testing.T) {
	if _, err := Decode([]byte(`{"v":0} {"v":0}`)); err == nil {
		t.Error("two objects on one line: want error")
	}
}

// TestRawValuesHeldCanonical: Payload and Extra hold the bytes json.Marshal
// would write, so decode, encode, decode is field-for-field equal for any
// writer's whitespace and for characters the encoder escapes.
func TestRawValuesHeldCanonical(t *testing.T) {
	// u returns the six-character JSON escape for a code point, built at run
	// time so the expectations below read as escapes, not as the characters.
	u := func(hex string) string { return `\` + "u" + hex }
	lt, gt, amp := u("003c"), u("003e"), u("0026")
	ls, ps := string(rune(0x2028)), string(rune(0x2029))
	tests := []struct {
		name        string
		payload     string
		extra       string
		wantPayload string
		wantExtra   string
	}{
		{"already canonical", `{"a":[1,2],"s":"x y"}`, `{"a":1}`, `{"a":[1,2],"s":"x y"}`, `{"a":1}`},
		{"whitespace between tokens", "{ \"text\" : \"a b\",\n\t\"n\" : [ 1 , 2 ] }", `{"a": [1, 2]}`, `{"text":"a b","n":[1,2]}`, `{"a":[1,2]}`},
		{"html characters in strings", `{"cmd":"a && b <c>"}`, `"<&>"`,
			`{"cmd":"a ` + amp + amp + ` b ` + lt + `c` + gt + `"}`, `"` + lt + amp + gt + `"`},
		{"line and paragraph separators", `{"s":"a` + ls + `b` + ps + `c"}`, `"` + ls + `"`,
			`{"s":"a` + u("2028") + `b` + u("2029") + `c"}`, `"` + u("2028") + `"`},
		{"other three-byte runes untouched", `{"s":"€ — ✓"}`, `"€"`, `{"s":"€ — ✓"}`, `"€"`},
		{"escaped quote before markup", `{"s":"\"<"}`, `"\\"`, `{"s":"\"` + lt + `"}`, `"\\"`},
		{"scalar values", `  12 `, `true`, `12`, `true`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := `{"v":0,"kind":"note","payload":` + tt.payload + `,"x_future":` + tt.extra + `}`
			first, err := Decode([]byte(in))
			if err != nil {
				t.Fatal(err)
			}
			if string(first.Payload) != tt.wantPayload {
				t.Errorf("payload = %s, want %s", first.Payload, tt.wantPayload)
			}
			if got := string(first.Extra["x_future"]); got != tt.wantExtra {
				t.Errorf("x_future = %s, want %s", got, tt.wantExtra)
			}
			second, out := roundTrip(t, first)
			if !reflect.DeepEqual(second, first) {
				t.Errorf("second decode differs\nencoded %s\n    got %+v\n   want %+v", out, second, first)
			}
			var a, b any
			if err := json.Unmarshal([]byte(tt.payload), &a); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(first.Payload, &b); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(a, b) {
				t.Errorf("payload value changed: %v -> %v", a, b)
			}
		})
	}
}

func TestCanonical(t *testing.T) {
	if got, err := canonical(nil, true); got != nil || err != nil {
		t.Errorf("canonical(nil) = %q, %v", got, err)
	}
	raw := []byte(`{"a":1}`)
	if got, _ := canonical(raw, false); &got[0] != &raw[0] {
		t.Error("canonical input without copyRaw should be returned as is")
	}
	if got, _ := canonical(raw, true); &got[0] == &raw[0] || string(got) != `{"a":1}` {
		t.Errorf("canonical input with copyRaw should be a copy, got %s", got)
	}
	if got, err := canonical([]byte(`{ "a" `), false); err == nil {
		t.Errorf("canonical(invalid) = %q, want error", got)
	}
}

// TestCorruptLineIsNotUnsupported (loop round 2, item 2): only a valid JSON
// line can be reported as an unsupported version.
func TestCorruptLineIsNotUnsupported(t *testing.T) {
	for _, in := range []string{
		`{"v":1,`,
		`{"v":1,"agent":"main"`,
		`{"v":2,"id":"x"} trailing`,
		`{"v":1,"id":}`,
	} {
		t.Run(in, func(t *testing.T) {
			_, err := Decode([]byte(in))
			if err == nil || errors.Is(err, ErrUnsupportedVersion) {
				t.Errorf("Decode(%q) err = %v, want a decode error", in, err)
			}
		})
	}
	if _, err := Decode([]byte(`{"v":1,"agent":"main"}`)); !errors.Is(err, ErrUnsupportedVersion) {
		t.Errorf("valid reshaped v1: err = %v, want ErrUnsupportedVersion", err)
	}
}

// TestMarshalNeverEmitsRawMarkup (loop round 2, item 3): Payload, Extra and
// string fields are HTML-escaped by MarshalJSON itself, so neither a direct
// call nor an encoder with SetEscapeHTML(false) writes "</script>".
func TestMarshalNeverEmitsRawMarkup(t *testing.T) {
	e := sampleEvent()
	e.RawRef = "</script>"
	e.Payload = json.RawMessage(`{"text":"</script><b>&"}`)
	e.Extra = map[string]json.RawMessage{
		"x_html":   json.RawMessage(`"</script>"`),
		"x_nested": json.RawMessage(`{ "a" : ["</script>", "&"] }`),
		"x</key>":  json.RawMessage(`1`),
	}
	direct, err := e.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(e); err != nil {
		t.Fatal(err)
	}
	viaMarshal, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string][]byte{"direct": direct, "SetEscapeHTML(false)": buf.Bytes(), "json.Marshal": viaMarshal} {
		if bytes.ContainsAny(out, "<>&") {
			t.Errorf("%s output has raw markup: %s", name, out)
		}
	}
	if !bytes.Equal(direct, viaMarshal) || !bytes.Equal(append(direct, '\n'), buf.Bytes()) {
		t.Errorf("outputs differ:\n direct %s\nmarshal %s\nencoder %s", direct, viaMarshal, buf.Bytes())
	}
	back, err := Decode(direct)
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(t, back.Extra["x_nested"], []byte(`{"a":["</script>","&"]}`)) || back.RawRef != "</script>" {
		t.Errorf("values changed: %+v", back)
	}
}

// TestInvalidUTF8KeyRoundTripsStably (loop round 2, item 5).
func TestInvalidUTF8KeyRoundTripsStably(t *testing.T) {
	in := append(append([]byte(`{"v":0,"x_`), 0xe1), []byte(`":1}`)...)
	first, err := Decode(in)
	if err != nil {
		t.Fatal(err)
	}
	want := "x_" + string(utf8.RuneError)
	if len(first.Extra) != 1 || string(first.Extra[want]) != "1" {
		t.Fatalf("Extra = %q, want key %q", first.Extra, want)
	}
	out1, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Decode(out1)
	if err != nil {
		t.Fatal(err)
	}
	out2, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) || !bytes.Equal(out1, out2) {
		t.Errorf("not stable:\n%q\n%q", out1, out2)
	}
	if !utf8.Valid(out1) {
		t.Errorf("output is not valid UTF-8: %q", out1)
	}
}

// TestCaseVariantDuplicateFollowsEncodingJSON documents replay behaviour
// (loop round 2, item 4): a case variant of a known field, including one
// spelled with the Kelvin sign, fills that field, last one wins, and is not
// kept in Extra.
func TestCaseVariantDuplicateFollowsEncodingJSON(t *testing.T) {
	kelvin := string(rune(0x212A)) // folds to "k"
	tests := []struct {
		name string
		in   string
		kind Kind
	}{
		{"upper case after lower", `{"v":0,"kind":"note","KIND":"tool.pre"}`, KindToolPre},
		{"lower case after upper", `{"v":0,"Kind":"tool.pre","kind":"note"}`, KindNote},
		{"kelvin sign", `{"v":0,"kind":"note","` + kelvin + `ind":"tool.pre"}`, KindToolPre},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := Decode([]byte(tt.in))
			if err != nil {
				t.Fatal(err)
			}
			if e.Kind != tt.kind || e.Extra != nil {
				t.Errorf("Kind = %q, Extra = %v; want %q, nil", e.Kind, e.Extra, tt.kind)
			}
		})
	}
}
