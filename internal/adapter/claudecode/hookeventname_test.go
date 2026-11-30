package claudecode

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
)

// hookEventNameTokens is HookEventName as it was before add-hook-ingest
// loop round 2: a json.Decoder token walk over every top-level value. It is
// kept here as the oracle the scanner must match byte for byte of output
// (TestHookEventNameMatchesOracle, FuzzHookEventName). It costs about one
// token per JSON value, so a 1 MiB body of small values took about 100 ms.
func hookEventNameTokens(payload []byte) string {
	dec := json.NewDecoder(bytes.NewReader(payload))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return ""
	}
	name := ""
	for moreMembers(dec, payload) {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		key, ok := tok.(string)
		if !ok {
			return ""
		}
		if key != "hook_event_name" {
			if err := skipTokens(dec); err != nil {
				return ""
			}
			continue
		}
		var s string
		if err := dec.Decode(&s); err != nil {
			return ""
		}
		name = s
	}
	return name
}

// moreMembers is dec.More() with the end-of-input result pinned to what Go
// 1.23 and 1.24 returned (false), the behaviour the oracle was recorded
// with and HookEventName keeps: input that ends where a member could start
// gives the name found so far. From Go 1.25 More() reports true at the end
// of input and the next Token fails, which would make the oracle, not the
// scanner, depend on the toolchain (.go-version is 1.27.4).
func moreMembers(dec *json.Decoder, payload []byte) bool {
	off := dec.InputOffset()
	if off < 0 || off > int64(len(payload)) {
		return dec.More()
	}
	if len(bytes.TrimLeft(payload[off:], " \t\r\n")) == 0 {
		return false
	}
	return dec.More()
}

// skipTokens consumes one JSON value token by token (the old skipValue).
func skipTokens(dec *json.Decoder) error {
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		switch tok {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}

// bs is one backslash, for escapes in the cases below.
const bs = `\`

// oracleCases are malformed and edge-case bodies on which the scanner must
// give exactly what the token walk gave, quirks included.
var oracleCases = []string{
	``, ` `, `{`, `}`, `[]`, `[`, `"x"`, `7`, `null`, "\xef\xbb\xbf{}", "\v{}",
	`{}`, ` {} `, `{]`, `{}trailing`, `{"hook_event_name":"Stop"}garbage`, `{"hook_event_name":"Stop"}{`,
	`{"hook_event_name":"Stop"`, `{"hook_event_name":"Stop"]`, `{"hook_event_name":"Stop",`, `{"hook_event_name":"Stop",}`,
	`{"hook_event_name":"Stop" "x":1}`, `{"hook_event_name":"Stop",,}`, `{,"hook_event_name":"Stop"}`,
	`{"hook_event_name"}`, `{"hook_event_name"`, `{"hook_event_name":}`, `{"hook_event_name" "Stop"}`,
	`{"hook_event_name":null}`, `{"hook_event_name":"Stop","hook_event_name":null}`, `{"hook_event_name":nul}`,
	`{"hook_event_name":nullx}`, `{"hook_event_name":null`, `{"hook_event_name":"Stop","hook_event_name":7}`,
	`{"hook_event_name":true}`, `{"hook_event_name":{}}`, `{"hook_event_name":["Stop"]}`,
	`{"hook_event_name":"Sto` + bs + `u0070"}`, `{"hook` + bs + `u005fevent_name":"Stop"}`, `{"hook_event_name":"\ud800"}`,
	`{"hook_event_name":"a\qb"}`, `{"hook_event_name":"a` + "\x01" + `b"}`, `{"hook_event_name":"a\u12"}`,
	"{\"hook_event_name\":\"\xff\xfe\"}", "{\"hook_event_name\xff\":\"Stop\"}", `{"hook_event_name":"Stop`,
	`{"a":1,"hook_event_name":"Stop"}`, `{"a":-0.5e+3,"hook_event_name":"Stop"}`, `{"a":01,"hook_event_name":"Stop"}`,
	`{"a":1.,"hook_event_name":"Stop"}`, `{"a":.5,"hook_event_name":"Stop"}`, `{"a":-,"hook_event_name":"Stop"}`,
	`{"a":1e,"hook_event_name":"Stop"}`, `{"a":1e+,"hook_event_name":"Stop"}`, `{"a":+1,"hook_event_name":"Stop"}`,
	`{"a":1e400,"hook_event_name":"Stop"}`, `{"a":-1e400,"hook_event_name":"Stop"}`, `{"a":1e-400,"hook_event_name":"Stop"}`,
	`{"a":[1e308,1.7976931348623157e308,1.7976931348623159e308],"hook_event_name":"Stop"}`,
	`{"a":0.000001e310,"hook_event_name":"Stop"}`, `{"a":` + strings.Repeat("9", 309) + `,"hook_event_name":"Stop"}`,
	`{"a":` + strings.Repeat("9", 308) + `,"hook_event_name":"Stop"}`, `{"a":1e99999999999999999999,"hook_event_name":"Stop"}`,
	`{"hook_event_name":"Stop","a":1`, `{"hook_event_name":"Stop","a":tru`, `{"hook_event_name":"Stop","a":true`,
	`{"hook_event_name":"Stop","a":truex}`, `{"hook_event_name":"Stop","a":[true1]}`, `{"hook_event_name":"Stop","a":[1`,
	`{"hook_event_name":"Stop","a":[1,]}`, `{"hook_event_name":"Stop","a":[,1]}`, `{"hook_event_name":"Stop","a":[1 2]}`,
	`{"hook_event_name":"Stop","a":{"b":1,}}`, `{"hook_event_name":"Stop","a":{"b"}}`, `{"hook_event_name":"Stop","a":{1:2}}`,
	`{"hook_event_name":"Stop","a":{"b":1]}`, `{"hook_event_name":"Stop","a":[1}`, `{"hook_event_name":"Stop","a":[[[]]]}`,
	`{"hook_event_name":"Stop","a":[[[]]}`, `{"hook_event_name":"Stop","a":{"b":{"c":{}}}}`, `{"hook_event_name":"Stop","a":"x\/\b\f\n\r\t\"\\"}`,
	`{"hook_event_name":"Stop","a":"\x"}`, `{"hook_event_name":"Stop","a":"` + "\t" + `"}`, `{"hook_event_name":"Stop","a":"` + bs + `u00e9` + bs + `uD83D` + bs + `uDE00"}`,
	`{"hook_event_name":"Stop","a":"\uZZZZ"}`, `{"hook_event_name":"Stop","a":` + strings.Repeat("[", 20000) + strings.Repeat("]", 20000) + `}`,
	`{"hook_event_name":"Stop","a":` + strings.Repeat("[", 20000) + `}`, "{\r\n\t\"hook_event_name\" :\t\"Stop\" \n}",
	`{"hook_event_name":"Stop","a":false,"b":null,"c":[true,false,null]}`, `{"hook_event_name":"Stop","a":fals}`,
	`{"hook_event_name":"Stop","a":nulll}`, `{"a":"hook_event_name","hook_event_name":"Stop"}`,
	// A null name followed by a valid one: null resets the name, it does not
	// end the scan (a scanner returning "" at null passed every case above).
	`{"hook_event_name":null,"hook_event_name":"Stop"}`,
	`{"hook_event_name":"Stop","hook_event_name":null,"hook_event_name":"PreToolUse"}`,
}

// TestHookEventNameMatchesOracle: the scanner gives what the old token walk
// gave on every recorded fixture and every malformed or edge case.
func TestHookEventNameMatchesOracle(t *testing.T) {
	inputs := map[string][]byte{}
	for _, f := range loadFixtures(t) {
		inputs[f.name] = f.data
		// Truncated at every 97th byte, and with a trailing comma.
		for n := 0; n < len(f.data); n += 97 {
			inputs[f.name+"/cut"+strconv.Itoa(n)] = f.data[:n]
		}
		if i := bytes.LastIndexByte(f.data, '}'); i > 0 {
			inputs[f.name+"/trailing-comma"] = append(append(append([]byte{}, f.data[:i]...), ','), f.data[i:]...)
		}
	}
	for i, c := range oracleCases {
		inputs["case"+strconv.Itoa(i)] = []byte(c)
	}
	for name, shape := range largeShapes() {
		inputs[name] = shape
	}
	// 24 from the M0 spike and add-claude-code-adapter, 10 workflow-*.json
	// from spike-workflow-hooks.
	if n := len(loadFixtures(t)); n != 34 {
		t.Errorf("%d fixtures, want the 34 recorded on 2.1.332", n)
	}
	for name, in := range inputs {
		if nestedDeeperThan(in, oracleMaxDepth) {
			continue // the oracle is toolchain-dependent here; see deepCases
		}
		if got, want := HookEventName(in), hookEventNameTokens(in); got != want {
			t.Errorf("%s: HookEventName = %q, token walk = %q (input %.80q)", name, got, want, in)
		}
	}
	// Bodies nested deeper than the decoder's limit: the results the token
	// walk gave on Go 1.24 (no depth limit in Decoder.Token), which the
	// scanner keeps on every toolchain.
	for _, c := range deepCases {
		if got := HookEventName([]byte(c.in)); got != c.want {
			t.Errorf("deep case (%d bytes): HookEventName = %q, want %q", len(c.in), got, c.want)
		}
	}
}

// oracleMaxDepth is encoding/json's nesting limit. From Go 1.25
// json.Decoder.Token enforces it ("exceeded max depth"); Go 1.24's Token did
// not, and the oracle was recorded there. The scanner has no depth limit
// (it keeps a counter, not a stack), so deeper bodies are checked against
// deepCases instead of the oracle.
const oracleMaxDepth = 10000

// deepCases are the oracle results recorded on Go 1.24 for bodies nested
// deeper than oracleMaxDepth.
var deepCases = []struct{ in, want string }{
	{`{"hook_event_name":"Stop","a":` + strings.Repeat("[", 20000) + strings.Repeat("]", 20000) + `}`, "Stop"},
	{`{"hook_event_name":"Stop","a":` + strings.Repeat("[", 20000) + `}`, ""},
}

// nestedDeeperThan reports whether in nests arrays and objects deeper than
// max, outside strings.
func nestedDeeperThan(in []byte, max int) bool {
	depth, inStr, esc := 0, false, false
	for _, c := range in {
		switch {
		case inStr && esc:
			esc = false
		case inStr && c == '\\':
			esc = true
		case inStr && c == '"':
			inStr = false
		case inStr:
		case c == '"':
			inStr = true
		case c == '[' || c == '{':
			if depth++; depth > max {
				return true
			}
		case c == ']' || c == '}':
			depth--
		}
	}
	return false
}

// FuzzHookEventName compares the scanner with the token walk on any input.
// Run: go test ./internal/adapter/claudecode -run '^$' -fuzz=FuzzHookEventName -fuzztime=60s
func FuzzHookEventName(f *testing.F) {
	for _, fx := range versionFixtures(f) {
		f.Add(fx.data)
	}
	for _, c := range oracleCases {
		if len(c) < 4096 {
			f.Add([]byte(c))
		}
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		if nestedDeeperThan(in, oracleMaxDepth) {
			t.Skip("oracle is toolchain-dependent beyond the decoder's depth limit")
		}
		if got, want := HookEventName(in), hookEventNameTokens(in); got != want {
			t.Errorf("HookEventName = %q, token walk = %q (input %q)", got, want, in)
		}
	})
}

// largeShapes are 1 MiB bodies of the shapes that made the token walk slow,
// each with hook_event_name as the last key.
func largeShapes() map[string][]byte {
	const size = 1 << 20
	tail := `,"hook_event_name":"PostToolUse"}`
	fill := func(head string, unit string, sep string, end string) []byte {
		var b bytes.Buffer
		b.WriteString(head)
		for i := 0; b.Len()+len(unit)+len(sep)+len(end)+len(tail) < size; i++ {
			if i > 0 {
				b.WriteString(sep)
			}
			b.WriteString(unit)
		}
		b.WriteString(end)
		b.WriteString(tail)
		return b.Bytes()
	}
	var keys bytes.Buffer
	keys.WriteString(`{`)
	for i := 0; keys.Len() < size-len(tail)-16; i++ {
		if i > 0 {
			keys.WriteByte(',')
		}
		keys.WriteString(`"k` + strconv.Itoa(i) + `":1`)
	}
	keys.WriteString(tail)
	long := `{"tool_response":{"stdout":"` + strings.Repeat("abcdefgh", (size-64)/8) + `"}` + tail
	return map[string][]byte{
		"1MiB array of numbers": fill(`{"tool_input":[`, "1", ",", "]"),
		"1MiB short-key object": keys.Bytes(),
		"1MiB long string":      []byte(long),
	}
}

func BenchmarkHookEventName(b *testing.B) {
	shapes := largeShapes()
	for _, name := range []string{"1MiB array of numbers", "1MiB short-key object", "1MiB long string"} {
		in := shapes[name]
		for _, impl := range []struct {
			name string
			fn   func([]byte) string
		}{{"scan", HookEventName}, {"tokens", hookEventNameTokens}} {
			b.Run(name+"/"+impl.name, func(b *testing.B) {
				b.SetBytes(int64(len(in)))
				for i := 0; i < b.N; i++ {
					if impl.fn(in) != "PostToolUse" {
						b.Fatal("wrong name")
					}
				}
			})
		}
	}
}
