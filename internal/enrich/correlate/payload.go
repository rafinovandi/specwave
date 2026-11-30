package correlate

import (
	"encoding/json"

	"github.com/santekno/specwave/internal/event"
)

// payload is an event payload read by exact key; with duplicate keys the
// last wins (as encoding/json and JSON.parse do). A payload that is missing
// or not a JSON object reads as empty.
type payload map[string]json.RawMessage

func readPayload(raw json.RawMessage) payload {
	var p payload
	if len(raw) == 0 || json.Unmarshal(raw, &p) != nil {
		return nil
	}
	return p
}

// str returns the string member k, or "" when it is absent or not a string.
func (p payload) str(k string) string {
	v, ok := p[k]
	if !ok || len(v) == 0 || v[0] != '"' {
		return ""
	}
	var s string
	if json.Unmarshal(v, &s) != nil {
		return ""
	}
	return s
}

// ident returns the string member k when it is a valid identifier
// (event.ValidIdent), else "". Agent ids read from a payload name agents, so
// they must pass the rule the envelope's agent.id passes.
func (p payload) ident(k string) string {
	if s := p.str(k); event.ValidIdent(s) {
		return s
	}
	return ""
}

func (p payload) boolean(k string) bool {
	v, ok := p[k]
	return ok && string(v) == "true"
}

// number returns the integer member k.
func (p payload) number(k string) (int64, bool) {
	v, ok := p[k]
	if !ok {
		return 0, false
	}
	var n int64
	if json.Unmarshal(v, &n) != nil {
		return 0, false
	}
	return n, true
}

// content is one content value as the adapter writes it (ARCHITECTURE §5):
// the text when capture is on, and its keyed hash, length and truncation
// flag. With capture off only the hash and length are present.
type content struct {
	text      string
	hash      string
	length    int64
	hasLength bool
	truncated bool
	held      uint64 // textBudget entry while the text is charged, else 0
}

// content reads the content key k with its k_hash, k_len and k_truncated.
func (p payload) content(k string) content {
	c := content{text: p.str(k), hash: p.str(k + "_hash"), truncated: p.boolean(k + "_truncated")}
	c.length, c.hasLength = p.number(k + "_len")
	return c
}

func (c content) empty() bool { return c.text == "" && c.hash == "" && !c.hasLength }

// put writes c under the message key text: text, text_hash, text_len,
// text_truncated, each only when known.
func (c content) put(m map[string]any) {
	if c.text != "" {
		m["text"] = c.text
	}
	if c.hash != "" {
		m["text_hash"] = c.hash
	}
	if c.hasLength {
		m["text_len"] = c.length
	}
	if c.truncated {
		m["text_truncated"] = true
	}
}

// putStr sets m[k] = v unless v is empty: absent keys are omitted, never
// empty (ARCHITECTURE §5).
func putStr(m map[string]any, k, v string) {
	if v != "" {
		m[k] = v
	}
}
