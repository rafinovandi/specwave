package event

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// knownFields are the JSON names of Event's own fields.
var knownFields = [...]string{
	"v", "id", "ts", "harness", "harness_version", "session_id",
	"change_id", "agent", "kind", "stage", "payload", "raw_ref",
}

// isKnownField reports whether key names an Event field. encoding/json
// matches names case-insensitively, with Unicode simple folding (so the
// Kelvin sign matches "k"); strings.EqualFold folds the same way.
func isKnownField(key string) bool {
	switch key { // fast path: the names this package writes
	case "v", "id", "ts", "harness", "harness_version", "session_id",
		"change_id", "agent", "kind", "stage", "payload", "raw_ref":
		return true
	}
	for _, f := range knownFields {
		if strings.EqualFold(key, f) {
			return true
		}
	}
	return false
}

var errNullEvent = errors.New("event: decode: null is not an event")

// Decode reads one event from a single JSON object, typically one line of
// events.jsonl. It never rejects an unknown kind and keeps unknown top-level
// fields in Extra. An event whose v is not SchemaVersion yields an
// *UnsupportedVersionError (matching ErrUnsupportedVersion) and a zero Event,
// even when the rest of it has a shape this version cannot read, provided the
// line is valid JSON; a corrupt line is a decode error whatever its v. A
// missing v reads as 0. Decode does not call Validate.
//
// Field names match case-insensitively, as in encoding/json: a member such
// as "Kind" fills Kind, and when a line has both "kind" and "Kind" the last
// one wins. Replay keeps that behaviour; Validate rejects case variants in
// Extra on the producer side.
//
// Decode reads the whole of data. Callers reading a log must cap the line
// length before calling it (the store scanner allows the 1 MiB hook body
// limit plus a margin, SEC-04).
func Decode(data []byte) (Event, error) {
	if isNull(data) {
		return Event{}, errNullEvent
	}
	var e Event
	if err := e.UnmarshalJSON(data); err != nil {
		return Event{}, err
	}
	return e, nil
}

// UnmarshalJSON implements json.Unmarshaler with the rules of Decode. As
// encoding/json expects, a JSON null leaves e unchanged.
func (e *Event) UnmarshalJSON(data []byte) error {
	if isNull(data) {
		return nil
	}
	var w wire
	if err := json.Unmarshal(data, &w); err != nil {
		// A newer major version may reshape known fields; report the
		// version rather than the type error it causes.
		if v, ok := versionOf(data); ok && v != SchemaVersion && json.Valid(data) {
			return &UnsupportedVersionError{V: v}
		}
		return fmt.Errorf("event: decode: %w", err)
	}
	if w.V != SchemaVersion {
		return &UnsupportedVersionError{V: w.V}
	}
	// Hold raw values in the form MarshalJSON writes, so decode, encode,
	// decode is field-for-field stable whatever the writer's whitespace.
	var err error
	if w.Payload, err = canonical(w.Payload, false); err != nil {
		return fmt.Errorf("event: decode payload: %w", err)
	}
	// data is a valid JSON object now; collect the members Event lacks.
	w.Extra = nil
	ok := eachMember(data, func(key string, raw []byte) {
		if err != nil || isKnownField(key) {
			return
		}
		if w.Extra == nil {
			w.Extra = make(map[string]json.RawMessage)
		}
		w.Extra[key], err = canonical(raw, true)
	})
	if err != nil {
		return fmt.Errorf("event: decode: %w", err)
	}
	if !ok {
		return errors.New("event: decode: not a JSON object")
	}
	*e = Event(w)
	return nil
}

// canonical returns valid JSON raw in the form json.Marshal emits for a
// json.RawMessage: compacted, with <, >, &, U+2028 and U+2029 inside strings
// escaped. raw must be valid JSON: canonical's fast check assumes it, so
// callers holding unchecked bytes run json.Valid first. Already-canonical
// input is returned as is, or copied when copyRaw is set (raw aliases the
// caller's buffer). The error is json.Compact's, for invalid input.
func canonical(raw []byte, copyRaw bool) (json.RawMessage, error) {
	if len(raw) == 0 {
		return raw, nil
	}
	if isCanonical(raw) {
		if copyRaw {
			return append(json.RawMessage(nil), raw...), nil
		}
		return raw, nil
	}
	var compact, out bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return nil, err
	}
	json.HTMLEscape(&out, compact.Bytes())
	return out.Bytes(), nil
}

// isCanonical reports whether valid JSON b has no whitespace outside strings
// and no byte json.Marshal would escape inside them.
func isCanonical(b []byte) bool {
	in := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if in {
			switch c {
			case '\\':
				i++
			case '"':
				in = false
			case '<', '>', '&':
				return false
			case 0xE2: // U+2028 and U+2029 are E2 80 A8 and E2 80 A9
				if i+2 < len(b) && b[i+1] == 0x80 && (b[i+2] == 0xA8 || b[i+2] == 0xA9) {
					return false
				}
			}
			continue
		}
		switch c {
		case '"':
			in = true
		case ' ', '\t', '\n', '\r':
			return false
		}
	}
	return true
}

// versionOf returns the top-level v of a JSON object, if it is an integer.
func versionOf(data []byte) (int, bool) {
	v, found := 0, false
	eachMember(data, func(key string, raw []byte) {
		if strings.EqualFold(key, "v") {
			found = json.Unmarshal(raw, &v) == nil
		}
	})
	return v, found
}

func isNull(data []byte) bool {
	return bytes.Equal(bytes.TrimSpace(data), []byte("null"))
}

// eachMember calls fn for every top-level member of the JSON object in data,
// in order, with the decoded key and the raw value bytes (aliasing data). It
// is a structural walk, not a validator: it expects data that encoding/json
// has already accepted, and reports false if data is not an object it can
// walk.
func eachMember(data []byte, fn func(key string, raw []byte)) bool {
	i := skipSpace(data, 0)
	if i >= len(data) || data[i] != '{' {
		return false
	}
	i = skipSpace(data, i+1)
	if i < len(data) && data[i] == '}' {
		return true
	}
	for i < len(data) {
		if data[i] != '"' {
			return false
		}
		end := endString(data, i)
		if end < 0 {
			return false
		}
		key, ok := decodeKey(data[i:end])
		if !ok {
			return false
		}
		i = skipSpace(data, end)
		if i >= len(data) || data[i] != ':' {
			return false
		}
		start := skipSpace(data, i+1)
		end = endValue(data, start)
		if end < 0 {
			return false
		}
		fn(key, data[start:end])
		i = skipSpace(data, end)
		if i >= len(data) {
			return false
		}
		switch data[i] {
		case ',':
			i = skipSpace(data, i+1)
		case '}':
			return true
		default:
			return false
		}
	}
	return false
}

// decodeKey turns a quoted JSON string into its value. The fast path takes
// the bytes as they are only when they hold no escapes and are valid UTF-8;
// otherwise encoding/json decodes the key, replacing invalid UTF-8 with
// U+FFFD exactly as it does for the values it decodes.
func decodeKey(quoted []byte) (string, bool) {
	inner := quoted[1 : len(quoted)-1]
	if bytes.IndexByte(inner, '\\') < 0 && utf8.Valid(inner) {
		return string(inner), true
	}
	var s string
	if err := json.Unmarshal(quoted, &s); err != nil {
		return "", false
	}
	return s, true
}

func skipSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

// endString returns the index just past the string that opens at b[i], or -1.
func endString(b []byte, i int) int {
	for i++; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return -1
}

// endValue returns the index just past the value that starts at b[i], or -1.
func endValue(b []byte, i int) int {
	if i >= len(b) {
		return -1
	}
	switch b[i] {
	case '"':
		return endString(b, i)
	case '{', '[':
		depth := 0
		for i < len(b) {
			switch b[i] {
			case '"':
				if i = endString(b, i); i < 0 {
					return -1
				}
				continue
			case '{', '[':
				depth++
			case '}', ']':
				if depth--; depth == 0 {
					return i + 1
				}
			}
			i++
		}
		return -1
	default: // number, true, false, null
		start := i
		for i < len(b) && isScalarByte(b[i]) {
			i++
		}
		if i == start {
			return -1
		}
		return i
	}
}

// isScalarByte reports whether c can appear in a JSON number or in true,
// false, or null.
func isScalarByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c == '-' || c == '+' || c == '.' || c == 'E'
}
