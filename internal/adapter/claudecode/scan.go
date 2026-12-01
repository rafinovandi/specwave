package claudecode

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// The helpers in this file walk JSON that json.Valid has already accepted
// (the whole hook body is validated once in decodeObject; every value they
// see is a sub-slice of it). They never decode a value they do not need,
// so a 1 MiB body costs one validation pass plus memchr-speed scans
// instead of a full encoding/json decode per nested object and string.
// Each still bounds-checks and reports failure rather than panicking if
// handed anything else.

func isWS(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func skipWS(d []byte, i int) int {
	for i < len(d) && isWS(d[i]) {
		i++
	}
	return i
}

// stringEnd returns the index just past the string starting at d[i] ('"'),
// or -1.
func stringEnd(d []byte, i int) int {
	j := i + 1
	for j <= len(d) {
		k := bytes.IndexByte(d[j:], '"')
		if k < 0 {
			return -1
		}
		q := j + k
		n := 0
		for p := q - 1; p > i && d[p] == '\\'; p-- {
			n++
		}
		if n%2 == 0 {
			return q + 1
		}
		j = q + 1
	}
	return -1
}

// valueEnd returns the index just past the value starting at d[i], or -1.
func valueEnd(d []byte, i int) int {
	if i >= len(d) {
		return -1
	}
	switch d[i] {
	case '"':
		return stringEnd(d, i)
	case '{', '[':
		depth := 0
		for j := i; j < len(d); j++ {
			switch d[j] {
			case '"':
				e := stringEnd(d, j)
				if e < 0 {
					return -1
				}
				j = e - 1
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return j + 1
				}
			}
		}
		return -1
	}
	j := i
	for j < len(d) && !isWS(d[j]) && d[j] != ',' && d[j] != '}' && d[j] != ']' {
		j++
	}
	if j == i {
		return -1
	}
	return j
}

// splitObject returns the members of the JSON object in d (already valid).
// A duplicate key's last value wins, as in JavaScript's JSON.parse.
func splitObject(d []byte) (fields, bool) {
	i := skipWS(d, 0)
	if i >= len(d) || d[i] != '{' {
		return nil, false
	}
	f := fields{}
	i = skipWS(d, i+1)
	if i < len(d) && d[i] == '}' {
		return f, true
	}
	for i < len(d) {
		if d[i] != '"' {
			return nil, false
		}
		ke := stringEnd(d, i)
		if ke < 0 {
			return nil, false
		}
		key, ok := jsonString(d[i:ke])
		if !ok {
			return nil, false
		}
		i = skipWS(d, ke)
		if i >= len(d) || d[i] != ':' {
			return nil, false
		}
		i = skipWS(d, i+1)
		ve := valueEnd(d, i)
		if ve < 0 {
			return nil, false
		}
		f[key] = d[i:ve]
		i = skipWS(d, ve)
		if i < len(d) && d[i] == ',' {
			i = skipWS(d, i+1)
			continue
		}
		if i < len(d) && d[i] == '}' {
			return f, true
		}
		return nil, false
	}
	return nil, false
}

// arrayLen returns the number of elements of the JSON array in d (already
// valid).
func arrayLen(d []byte) (int, bool) {
	i := skipWS(d, 0)
	if i >= len(d) || d[i] != '[' {
		return 0, false
	}
	i = skipWS(d, i+1)
	if i < len(d) && d[i] == ']' {
		return 0, true
	}
	n := 0
	for i < len(d) {
		ve := valueEnd(d, i)
		if ve < 0 {
			return 0, false
		}
		n++
		i = skipWS(d, ve)
		if i < len(d) && d[i] == ',' {
			i = skipWS(d, i+1)
			continue
		}
		if i < len(d) && d[i] == ']' {
			return n, true
		}
		return 0, false
	}
	return 0, false
}

// arrayElems calls fn with each element of the JSON array in d (already
// valid), in order, until fn returns false. It reports whether d is an
// array.
func arrayElems(d []byte, fn func(elem []byte) bool) bool {
	i := skipWS(d, 0)
	if i >= len(d) || d[i] != '[' {
		return false
	}
	i = skipWS(d, i+1)
	if i < len(d) && d[i] == ']' {
		return true
	}
	for i < len(d) {
		ve := valueEnd(d, i)
		if ve < 0 {
			return false
		}
		if !fn(d[i:ve]) {
			return true
		}
		i = skipWS(d, ve)
		if i < len(d) && d[i] == ',' {
			i = skipWS(d, i+1)
			continue
		}
		return i < len(d) && d[i] == ']'
	}
	return false
}

// jsonString decodes the JSON string literal v (with quotes) exactly as
// encoding/json does: escapes resolved, a surrogate pair combined, a lone
// surrogate and each invalid UTF-8 byte replaced by U+FFFD
// (FuzzJSONString checks it against json.Unmarshal). Without an escape and
// with valid UTF-8 the content is copied as is.
func jsonString(v []byte) (string, bool) {
	if len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' {
		return "", false
	}
	inner := v[1 : len(v)-1]
	if bytes.IndexByte(inner, '\\') < 0 && utf8.Valid(inner) {
		return string(inner), true
	}
	var b strings.Builder
	b.Grow(len(inner))
	for i := 0; i < len(inner); {
		c := inner[i]
		switch {
		case c == '\\':
			if i+1 >= len(inner) {
				return "", false
			}
			switch e := inner[i+1]; e {
			case '"', '\\', '/':
				b.WriteByte(e)
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'u':
				r := hex4(inner[i:])
				if r < 0 {
					return "", false
				}
				i += 6
				if utf16.IsSurrogate(r) {
					if d := utf16.DecodeRune(r, hex4(inner[i:])); d != unicode.ReplacementChar {
						b.WriteRune(d)
						i += 6
						continue
					}
					r = unicode.ReplacementChar
				}
				b.WriteRune(r)
				continue
			default:
				return "", false
			}
			i += 2
		case c < utf8.RuneSelf:
			if c < 0x20 {
				return "", false // not valid inside a JSON string
			}
			b.WriteByte(c)
			i++
		default:
			r, size := utf8.DecodeRune(inner[i:])
			if r == utf8.RuneError && size == 1 {
				b.WriteRune(utf8.RuneError)
			} else {
				b.Write(inner[i : i+size])
			}
			i += size
		}
	}
	return b.String(), true
}

// hex4 reads a \uXXXX escape at the start of s, or returns -1.
func hex4(s []byte) rune {
	if len(s) < 6 || s[0] != '\\' || s[1] != 'u' {
		return -1
	}
	var r rune
	for _, c := range s[2:6] {
		switch {
		case c >= '0' && c <= '9':
			c -= '0'
		case c >= 'a' && c <= 'f':
			c = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			c = c - 'A' + 10
		default:
			return -1
		}
		r = r*16 + rune(c)
	}
	return r
}

// compact returns the valid JSON raw without insignificant whitespace, string
// escapes as the harness wrote them (the json.Compact form): the bytes a
// JSON content hash and length cover, so they do not depend on the
// harness's spacing. Already-compact input is returned without a copy.
func compact(raw []byte) []byte {
	ws := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '"' {
			e := stringEnd(raw, i)
			if e < 0 {
				return raw
			}
			i = e - 1
		} else if isWS(c) {
			ws = true
			break
		}
	}
	if !ws {
		return raw
	}
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '"':
			e := stringEnd(raw, i)
			if e < 0 {
				return raw
			}
			out = append(out, raw[i:e]...)
			i = e - 1
		case isWS(c):
		default:
			out = append(out, c)
		}
	}
	return out
}
