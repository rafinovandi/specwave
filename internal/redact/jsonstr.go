package redact

// JSON string literal helpers: scanning, decoding as encoding/json does,
// and encoding as json.Marshal does (fuzzed against encoding/json).

import (
	"bytes"
	"unicode/utf16"
	"unicode/utf8"
)

// maskedString is Mask as a JSON string.
var maskedString = []byte(`"` + Mask + `"`)

// endString returns the index just past the string literal starting at
// src[i] == '"', or -1, and whether the literal holds an escape.
func endString(src []byte, i int) (int, bool) {
	esc := false
	for j := i + 1; j < len(src); j++ {
		switch src[j] {
		case '\\':
			esc = true
			j++
		case '"':
			return j + 1, esc
		}
	}
	return -1, esc
}

// unquote decodes a JSON string literal.
func unquote(lit []byte) (string, error) {
	b, ok := appendUnquoted(nil, lit[1:len(lit)-1])
	if !ok {
		return "", errInvalid
	}
	return string(b), nil
}

// appendUnquoted appends the text of the JSON string body (the literal
// without its quotes) to dst, as encoding/json decodes it: a lone or
// misordered surrogate becomes U+FFFD. It reports false for a bad escape.
func appendUnquoted(dst, body []byte) ([]byte, bool) {
	for i := 0; i < len(body); {
		c := body[i]
		if c != '\\' {
			k := bytes.IndexByte(body[i:], '\\')
			if k < 0 {
				return append(dst, body[i:]...), true
			}
			dst = append(dst, body[i:i+k]...)
			i += k
			continue
		}
		if i+1 >= len(body) {
			return dst, false
		}
		switch e := body[i+1]; e {
		case '"', '\\', '/':
			dst = append(dst, e)
		case 'b':
			dst = append(dst, '\b')
		case 'f':
			dst = append(dst, '\f')
		case 'n':
			dst = append(dst, '\n')
		case 'r':
			dst = append(dst, '\r')
		case 't':
			dst = append(dst, '\t')
		case 'u':
			r, ok := hex4(body, i+2)
			if !ok {
				return dst, false
			}
			i += 6
			if utf16.IsSurrogate(r) {
				if r2, ok := hex4(body, i+2); ok && i+1 < len(body) && body[i] == '\\' && body[i+1] == 'u' {
					if d := utf16.DecodeRune(r, r2); d != utf8.RuneError {
						dst = utf8.AppendRune(dst, d)
						i += 6
						continue
					}
				}
				r = utf8.RuneError
			}
			dst = utf8.AppendRune(dst, r)
			continue
		default:
			return dst, false
		}
		i += 2
	}
	return dst, true
}

// hex4 reads four hex digits at body[i:].
func hex4(body []byte, i int) (rune, bool) {
	if i+4 > len(body) {
		return 0, false
	}
	var r rune
	for _, c := range body[i : i+4] {
		switch {
		case c >= '0' && c <= '9':
			c -= '0'
		case c >= 'a' && c <= 'f':
			c = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			c = c - 'A' + 10
		default:
			return 0, false
		}
		r = r<<4 | rune(c)
	}
	return r, true
}

// quote encodes s as a JSON string in the event log's canonical form: as
// json.Marshal writes valid UTF-8 (<, >, &, U+2028, U+2029 and control bytes
// escaped), and each invalid byte as \ufffd whatever the Go version (Go 1.27's
// json.Marshal writes a raw U+FFFD there instead). FuzzQuote checks both.
func quote(s string) []byte { return appendMasked(nil, s, nil) }

// appendMasked appends s as a JSON string literal with each span replaced
// by Mask, escaped as json.Marshal escapes (HTML-safe: <, >, & as \u003c,
// \u003e, \u0026; U+2028 and U+2029 escaped; invalid UTF-8 as \ufffd).
func appendMasked[T text](dst []byte, s T, spans []span) []byte {
	dst = append(dst, '"')
	prev := 0
	for _, sp := range spans {
		dst = appendEscaped(dst, s[prev:sp.start])
		dst = append(dst, Mask...)
		prev = sp.end
	}
	dst = appendEscaped(dst, s[prev:])
	return append(dst, '"')
}

const hexDigits = "0123456789abcdef"

func appendEscaped[T text](dst []byte, s T) []byte {
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' && c != '<' && c != '>' && c != '&' {
				i++
				continue
			}
			dst = append(dst, s[start:i]...)
			switch c {
			case '"', '\\':
				dst = append(dst, '\\', c)
			case '\n':
				dst = append(dst, '\\', 'n')
			case '\r':
				dst = append(dst, '\\', 'r')
			case '\t':
				dst = append(dst, '\\', 't')
			case '\b':
				dst = append(dst, '\\', 'b')
			case '\f':
				dst = append(dst, '\\', 'f')
			default:
				dst = append(dst, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
			}
			i++
			start = i
			continue
		}
		r, size := decodeRune(s, i)
		if r == utf8.RuneError && size == 1 {
			dst = append(dst, s[start:i]...)
			dst = append(dst, `\ufffd`...)
			i += size
			start = i
			continue
		}
		if r == '\u2028' || r == '\u2029' {
			dst = append(dst, s[start:i]...)
			dst = append(dst, '\\', 'u', '2', '0', '2', hexDigits[r&0xf])
			i += size
			start = i
			continue
		}
		i += size
	}
	return append(dst, s[start:]...)
}

// decodeRune decodes the UTF-8 rune at s[i:].
func decodeRune[T text](s T, i int) (rune, int) {
	var b [utf8.UTFMax]byte
	n := copy(b[:], s[i:min(len(s), i+utf8.UTFMax)])
	return utf8.DecodeRune(b[:n])
}
