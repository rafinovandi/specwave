package project

import "encoding/json"

// payload is an event payload read as a JSON object. Lookups use the exact
// key (no case folding, unlike decoding into a struct), the same as property
// access in JavaScript; with duplicate keys the last one wins, as in
// JSON.parse.
type payload map[string]json.RawMessage

// readPayload returns the payload's members. A missing payload, invalid JSON,
// or a JSON value that is not an object reads as an empty payload.
func readPayload(raw json.RawMessage) payload {
	if len(raw) == 0 {
		return nil
	}
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil
	}
	return p
}

// str returns the member key when it is a JSON string, and "" otherwise
// (absent, null, number, object, …).
func (p payload) str(key string) string {
	raw, ok := p[key]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

// maxCount is the largest count read from a payload: 2^53 - 1, the largest
// integer a JavaScript number holds exactly, so the TypeScript reducer
// reads the same values (Number.isSafeInteger).
const maxCount = 1<<53 - 1

// count returns the member key when it is a JSON number holding a whole
// value from 1 to maxCount (1, 1.0 and 1e0 alike), and 0 otherwise
// (absent, not a number, zero, negative, fractional, or too large).
func (p payload) count(key string) int {
	raw, ok := p[key]
	if !ok || len(raw) == 0 || (raw[0] != '-' && (raw[0] < '0' || raw[0] > '9')) {
		return 0
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil {
		return 0
	}
	if f < 1 || f > maxCount || f != float64(int64(f)) {
		return 0
	}
	return int(f)
}

// flag reports whether the member key is the JSON literal true.
func (p payload) flag(key string) bool { return string(p[key]) == "true" }

// ident returns str(key) cut to MaxIdentText code points.
func (p payload) ident(key string) string { return limit(p.str(key), MaxIdentText) }

// text returns str(key) cut to MaxMessageText code points.
func (p payload) text(key string) string { return limit(p.str(key), MaxMessageText) }

// limit is truncate without the flag.
func limit(s string, n int) string {
	out, _ := truncate(s, n)
	return out
}

// truncate cuts s to at most limit Unicode code points and reports whether it
// cut anything. Counting code points (not bytes, not UTF-16 units) keeps a
// surrogate pair whole and gives the TypeScript port a rule it can match
// with Array.from(s).
//
// A cut result is a copy, never a substring: a substring would share the
// backing array and keep the whole input (up to the 1 MiB hook limit) alive
// for as long as the projected field lives.
func truncate(s string, limit int) (string, bool) {
	if len(s) <= limit { // fewer bytes than the limit: fewer code points too
		return s, false
	}
	n := 0
	for i := range s {
		if n == limit {
			return string([]byte(s[:i])), true
		}
		n++
	}
	return s, false
}
