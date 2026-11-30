package redact

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

// MinHashKey is the shortest HashKey used, in bytes, matching the adapter's
// rule: a shorter key counts as no key and no hash is written.
const MinHashKey = 32

// Options configures a Redactor.
type Options struct {
	// HashKey is the per-store HMAC-SHA-256 content-hash key (ARCHITECTURE
	// §9), the same key the adapter gets. It is used only when masking
	// fails and a content value must be reduced to K_hash and K_len. With
	// no key (or one shorter than MinHashKey) only K_len is written.
	HashKey []byte
}

// Redactor masks events. It is safe for concurrent use.
type Redactor struct {
	key []byte
}

// New returns a Redactor. It copies opts.HashKey.
func New(opts Options) *Redactor {
	var key []byte
	if len(opts.HashKey) >= MinHashKey {
		key = append([]byte(nil), opts.HashKey...)
	}
	return &Redactor{key: key}
}

// Result reports what Event did.
type Result struct {
	// Spans is the number of masked spans (also written to the payload as
	// event.PayloadRedacted when at least 1).
	Spans int
	// Failed is true when masking failed and the fallback ran.
	Failed bool
}

// Event returns e with secrets masked in its payload and Extra values. It
// never panics: on any failure it returns the fallback event (content
// keys reduced to hash and length, redaction_failed: true, no Extra). The
// payload of the result is a new slice; e is not modified.
//
// A payload that is a JSON object gets "redacted": n when n ≥ 1 spans were
// masked in the payload or in Extra. A "redacted" count already in the
// payload (an earlier pass) is added to n and written once, so Event is
// idempotent; Result.Spans counts only this pass. An Extra field whose name
// holds a secret has no safe form and is dropped (counted). When a content
// key K masked, its K_len is replaced by the masked length, so the stored
// length never gives away the secret's length (K_len of a K_truncated value
// still covers the whole original, which the stored text does not show).
func (r *Redactor) Event(e event.Event) (out event.Event, res Result) {
	defer func() {
		if p := recover(); p != nil {
			out, res = r.fallback(e), Result{Failed: true}
		}
	}()
	if failpoint != nil {
		failpoint()
	}
	out = e
	xn := 0
	if len(e.Extra) > 0 {
		out.Extra = make(map[string]json.RawMessage, len(e.Extra))
		for k, v := range e.Extra {
			if !json.Valid(v) {
				return r.fallback(e), Result{Failed: true}
			}
			m, c, err := walk(v, walkOpts{class: classify(k, true)})
			if err != nil {
				return r.fallback(e), Result{Failed: true}
			}
			if _, kn := Text(k); kn > 0 {
				xn += kn
				continue
			}
			out.Extra[k] = append(json.RawMessage(nil), m...)
			xn += c
		}
		if len(out.Extra) == 0 {
			out.Extra = nil
		}
	}
	payload, n, err := maskPayload(e.Payload, xn)
	if err != nil {
		return r.fallback(e), Result{Failed: true}
	}
	out.Payload = payload
	return out, Result{Spans: n + xn}
}

// member is one top-level payload member.
type member struct {
	key string          // decoded
	raw []byte          // the key's JSON literal, quotes included, as written
	val json.RawMessage // the value, as written
}

// members splits a JSON object into its members in order, without copying
// the values, or reports false for anything that is not one valid JSON
// object.
func members(p []byte) ([]member, bool) {
	if !json.Valid(p) {
		return nil, false
	}
	i := skipWS(p, 0)
	if i >= len(p) || p[i] != '{' {
		return nil, false
	}
	var out []member
	i = skipWS(p, i+1)
	if p[i] == '}' {
		return out, true
	}
	for {
		j, esc := endString(p, i)
		if p[i] != '"' || j < 0 {
			return nil, false
		}
		var key string
		if esc {
			k, err := unquote(p[i:j])
			if err != nil {
				return nil, false
			}
			key = k
		} else {
			key = string(p[i+1 : j-1])
		}
		raw := p[i:j]
		i = skipWS(p, j)
		if p[i] != ':' {
			return nil, false
		}
		i = skipWS(p, i+1)
		e := endValue(p, i)
		out = append(out, member{key, raw, p[i:e]})
		i = skipWS(p, e)
		switch p[i] {
		case ',':
			i = skipWS(p, i+1)
		case '}':
			return out, true
		default:
			return nil, false
		}
	}
}

func skipWS(p []byte, i int) int {
	for i < len(p) && (p[i] == ' ' || p[i] == '\t' || p[i] == '\r' || p[i] == '\n') {
		i++
	}
	return i
}

// endValue returns the end of the valid JSON value starting at p[i].
func endValue(p []byte, i int) int {
	switch p[i] {
	case '"':
		j, _ := endString(p, i)
		return j
	case '{', '[':
		depth := 0
		for j := i; j < len(p); j++ {
			switch p[j] {
			case '"':
				k, _ := endString(p, j)
				j = k - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return j + 1
				}
			}
		}
		return len(p)
	}
	j := i
	for j < len(p) && bytes.IndexByte([]byte(",}] \t\r\n"), p[j]) < 0 {
		j++
	}
	return j
}

// exempt are top-level payload keys whose values the harness generates and
// the adapter has already validated as clean absolute paths or identifiers
// (ARCHITECTURE §5, §11): the working directory, a transcript path, and the
// sub-agent id an Agent call returns. Correlation and the transcript tailer
// need them verbatim, and a project path such as
// /work/sk-learn-experiments-for-thesis is not a key. child_type is not
// exempt: it is the subagent_type the model writes into the Agent call.
var exempt = map[string]bool{"cwd": true, "transcript_path": true, "child_id": true}

// isContent and isDerived report the event package's content keys.
var (
	isContent = keySet(event.ContentKeys())
	isDerived = keySet(event.DerivedContentKeys())
)

func keySet(keys []string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}

// maskPayload masks a payload; extra is the count of spans masked in
// Extra. An object is rebuilt member by member so the count can be written
// and K_len fixed; any other valid JSON value is masked as is.
func maskPayload(p json.RawMessage, extra int) (json.RawMessage, int, error) {
	if len(p) == 0 {
		if extra > 0 {
			return json.RawMessage(`{"` + event.PayloadRedacted + `":` + strconv.Itoa(extra) + `}`), 0, nil
		}
		return nil, 0, nil
	}
	trimmed := bytes.TrimLeft(p, " \t\r\n")
	if len(trimmed) == 0 || trimmed[0] != '{' {
		m, n, err := JSON(p)
		if err != nil {
			return nil, 0, err
		}
		return append(json.RawMessage(nil), m...), n, nil
	}
	ms, ok := members(p)
	if !ok {
		return nil, 0, errInvalid
	}
	truncated := map[string]bool{}
	for _, m := range ms {
		if len(m.key) > len("_truncated") && m.key[len(m.key)-len("_truncated"):] == "_truncated" && string(m.val) == "true" {
			truncated[m.key[:len(m.key)-len("_truncated")]] = true
		}
	}
	type out struct {
		name  string
		key   []byte
		val   []byte
		spans int
	}
	res := make([]out, 0, len(ms))
	maskedLen := map[string]int{}
	total, prior := 0, 0
	for _, m := range ms {
		if m.key == event.PayloadRedacted {
			// An earlier pass's count is carried over, so masking twice
			// gives the same event; a value that is not a small
			// non-negative integer is dropped.
			if n, err := strconv.Atoi(string(m.val)); err == nil && n >= 0 && n <= 1<<30 {
				prior += n
			}
			continue
		}
		if exempt[m.key] {
			res = append(res, out{m.key, m.raw, m.val, 0})
			continue
		}
		key, kn := Text(m.key)
		rawKey := m.raw // an unchanged key keeps its bytes, so a second pass writes the same ones
		if kn > 0 {
			rawKey = quote(key)
		}
		val, vn, err := walk(m.val, walkOpts{class: classify(m.key, true), cut: truncated[m.key] || isDerived[m.key]})
		if err != nil {
			return nil, 0, err
		}
		total += kn + vn
		if vn > 0 && isContent[m.key] && !truncated[m.key] {
			maskedLen[m.key+"_len"] = contentLen(val)
		}
		res = append(res, out{m.key, rawKey, val, vn})
	}
	size := len(`{,"":}`) + len(event.PayloadRedacted) + 20
	for _, o := range res {
		size += len(o.key) + len(o.val) + 2
	}
	var buf bytes.Buffer
	buf.Grow(size)
	buf.WriteByte('{')
	for k, o := range res {
		if k > 0 {
			buf.WriteByte(',')
		}
		buf.Write(o.key)
		buf.WriteByte(':')
		if n, ok := maskedLen[o.name]; ok {
			buf.WriteString(strconv.Itoa(n))
			continue
		}
		buf.Write(o.val)
	}
	if count := prior + total + extra; count > 0 {
		if len(res) > 0 {
			buf.WriteByte(',')
		}
		buf.Write(quote(event.PayloadRedacted))
		buf.WriteByte(':')
		buf.WriteString(strconv.Itoa(count))
	}
	buf.WriteByte('}')
	return buf.Bytes(), total, nil
}

// keptOnFailure are the payload keys whose string value survives the
// fallback when it is identifier-shaped and no rule matches it: ids and
// values from fixed sets.
var keptOnFailure = map[string]bool{
	"type": true, "tool": true, "call_id": true, "request_id": true, "task_id": true,
	"child_id": true, "child_type": true, "status": true, "exit": true, "outcome": true,
	"field": true, "event": true, "category": true, "skill": true, "source": true,
}

// failedPayload is the payload when even the fallback cannot read it.
var failedPayload = json.RawMessage(`{"` + event.PayloadRedactionFailed + `":true}`)

// fallback reduces e to what is safe without masking (fail closed): each
// content key K becomes K_len and, with a key, K_hash (an existing K_hash
// or K_len from the producer is kept instead); every other string member
// is dropped unless its key is in keptOnFailure and the value is
// identifier-shaped, starts with no provider prefix, and no rule matches
// it (checked under its own recover; a panic drops it); numbers, booleans,
// null, and *_hash (hex), *_len and *_truncated members are kept only under
// a neutral key name (identifier-shaped, no rule match), and never under a
// secret-like one (password, api_key); Extra is dropped;
// redaction_failed: true is added.
func (r *Redactor) fallback(e event.Event) (out event.Event) {
	out = e
	out.Extra = nil
	defer func() {
		if p := recover(); p != nil {
			out.Payload = append(json.RawMessage(nil), failedPayload...)
		}
	}()
	ms, ok := members(e.Payload)
	if !ok {
		out.Payload = append(json.RawMessage(nil), failedPayload...)
		return out
	}
	have := map[string]bool{}
	for _, m := range ms {
		have[m.key] = true
	}
	p := map[string]any{event.PayloadRedactionFailed: true}
	for _, m := range ms {
		k := m.key
		switch {
		case k == event.PayloadRedactionFailed:
		case isContent[k]:
			data := contentBytes(m.val)
			if !have[k+"_len"] {
				p[k+"_len"] = len(data)
			}
			if h := r.mac(data); h != "" && !have[k+"_hash"] {
				p[k+"_hash"] = h
			}
		case !neutral(k):
		case hasSuffix(k, "_hash", "_len", "_truncated"):
			var s string
			if json.Unmarshal(m.val, &s) == nil {
				if hasSuffix(k, "_hash") && isHashHex(s) {
					p[k] = s
				}
			} else if isScalar(m.val) {
				p[k] = m.val
			}
		case classify(k, true) != notSecret:
			// {"password":12345678}: a number under a secret-like name is
			// the secret itself, and so is any other value.
		default:
			var s string
			if err := json.Unmarshal(m.val, &s); err == nil {
				if keptOnFailure[k] && event.ValidIdent(s) && neutral(s) {
					p[k] = s
				}
				continue
			}
			if isScalar(m.val) {
				p[k] = m.val
			}
		}
	}
	data, err := json.Marshal(p)
	if err != nil {
		data = failedPayload
	}
	out.Payload = append(json.RawMessage(nil), data...)
	return out
}

// neutral reports whether s is safe to keep without masking: identifier-
// shaped, with no provider prefix, and no rule matching it. A panic in the
// rules counts as not neutral.
func neutral(s string) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	if !event.ValidIdent(s) {
		return false
	}
	for _, p := range providers {
		for _, pres := range [][]string{p.strong, p.weak} {
			for _, pre := range pres {
				if len(s) >= len(pre) && s[:len(pre)] == pre {
					return false
				}
			}
		}
	}
	return len(find(s, true)) == 0
}

// contentBytes is what a content hash covers (ARCHITECTURE §5): the UTF-8
// bytes of a string, else the compact JSON form.
func contentBytes(v json.RawMessage) []byte {
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return []byte(s)
	}
	var b bytes.Buffer
	if err := json.Compact(&b, v); err != nil {
		return v
	}
	return b.Bytes()
}

// contentLen is len(contentBytes(v)) for a valid JSON value, in one pass
// and without building the bytes for the usual shapes: a string whose
// decoded form is valid UTF-8, and an object or array (its compact length).
// Other values take contentBytes.
func contentLen(v json.RawMessage) int {
	if len(v) == 0 {
		return len(contentBytes(v))
	}
	switch v[0] {
	case '"':
		if bytes.IndexByte(v, '\\') < 0 && utf8.Valid(v) {
			return len(v) - 2
		}
		if b, ok := appendUnquoted(nil, v[1:len(v)-1]); ok && utf8.Valid(b) {
			return len(b)
		}
	case '{', '[':
		n := 0
		for i := 0; i < len(v); {
			switch v[i] {
			case '"':
				j, _ := endString(v, i)
				if j < 0 {
					return len(contentBytes(v))
				}
				n += j - i
				i = j
			case ' ', '\t', '\r', '\n':
				i++
			default:
				n++
				i++
			}
		}
		return n
	}
	return len(contentBytes(v))
}

// isScalar reports whether v is a JSON number, boolean or null.
func isScalar(v json.RawMessage) bool {
	v = bytes.TrimSpace(v)
	if len(v) == 0 {
		return false
	}
	switch v[0] {
	case 't', 'f', 'n', '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return true
	}
	return false
}

// isHashHex reports whether s is 1 to 128 lower-case hex digits, the
// shape of a content hash.
func isHashHex(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func hasSuffix(s string, sufs ...string) bool {
	for _, suf := range sufs {
		if len(s) > len(suf) && s[len(s)-len(suf):] == suf {
			return true
		}
	}
	return false
}

// mac is the lower-case hex HMAC-SHA-256 of data, or "" without a key.
func (r *Redactor) mac(data []byte) string {
	if len(r.key) == 0 {
		return ""
	}
	m := hmac.New(sha256.New, r.key)
	m.Write(data)
	return hex.EncodeToString(m.Sum(nil))
}
