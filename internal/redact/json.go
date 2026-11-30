package redact

import (
	"encoding/json"
	"errors"
)

var errInvalid = errors.New("redact: invalid JSON")

// JSON returns the JSON value src with every string masked by Text, object
// keys included, and the number of masked spans. A value under a
// secret-like key (api_key, password, Authorization, SecretAccessKey, …),
// and every string or number inside an object or array under one, is
// replaced by Mask as a whole; under a plural key (secrets, tokens,
// api_keys) only strings are. Within one object, a name/value pair whose
// name names a secret ({"name":"DB_PASSWORD","value":v}, SSM, HAR) masks
// the value, and a JWK (an object with "kty") masks its private members.
// A string that changes is re-encoded the way json.Marshal writes it; all
// other bytes are copied, so key order and duplicate keys are kept. When
// nothing is masked src itself is returned. src must be valid JSON; JSON
// reports errInvalid otherwise.
func JSON(src []byte) ([]byte, int, error) {
	if !json.Valid(src) {
		return nil, 0, errInvalid
	}
	return walk(src, walkOpts{})
}

// walkOpts describe the value being walked.
type walkOpts struct {
	class nameClass // the class of the key the value sits under
	cut   bool      // the producer may have cut the value (K_truncated, summary)
}

// maxRetroDepth bounds the object depth at which a name/value pair or a
// JWK can be completed after its value was written (value before name):
// fixing such a value moves the rest of its object, so the bound keeps the
// cost linear. Pairs in the usual order (name first) work at any depth.
const maxRetroDepth = 32

// Member kinds for the name/value and JWK rules.
const (
	memberPlain uint8 = iota
	memberHolder
	memberValue
	memberJWKPrivate
)

type retro struct {
	kind       uint8
	start, end int // in dst
}

type frame struct {
	obj     bool      // object, else array
	wantKey bool      // the next string in this object is a key
	class   nameClass // inherited from the key above: strings (and for strong classes numbers) inside are secrets
	parent  []byte    // the key this container sits under, for {"api":{"key":v}}
	depth   int
	holder  bool // a name/key member names a secret
	jwk     bool // a "kty" member was seen
	retro   []retro

	// The member being read.
	pending  nameClass
	kind     uint8
	vStart   int // dst offset of the value being recorded, or -1
	lastKey  []byte
	keyIsJWK bool
}

func strong(c nameClass) bool { return c == secret || c == authorization || c == cookie }

// combine is the class for a value under key class k in a container of
// class c: the stronger one.
func combine(k, c nameClass) nameClass {
	if strong(k) {
		return k
	}
	if strong(c) {
		return c
	}
	if k == plural || c == plural {
		return plural
	}
	return notSecret
}

var jwkPrivate = map[string]bool{"d": true, "p": true, "q": true, "dp": true, "dq": true, "qi": true, "k": true}

// walk masks the valid JSON value src.
func walk(src []byte, opts walkOpts) ([]byte, int, error) {
	var (
		dst     []byte // nil until the first change
		total   int
		stack   []frame
		top     = func() *frame { return &stack[len(stack)-1] }
		copied  = 0    // src[:copied] is already in dst
		scratch []byte // decoded text of the current escaped literal
		rootCls = opts.class
	)
	emit := func(from, to int, repl []byte) {
		if dst == nil {
			// Room for masks longer than what they replace ("abc" under a
			// secret name becomes "[redacted]"), so dst rarely regrows.
			dst = make([]byte, 0, len(src)+len(src)/16+64)
		}
		dst = append(dst, src[copied:from]...)
		dst = append(dst, repl...)
		copied = to
	}
	// valueClass is the class of the value starting now, and the member
	// kind of its key.
	valueClass := func() (nameClass, *frame) {
		if len(stack) == 0 {
			return rootCls, nil
		}
		f := top()
		if !f.obj {
			return f.class, f
		}
		return combine(f.pending, f.class), f
	}
	// startValue records where a value starts when its pair may be
	// completed later.
	startValue := func(f *frame, at int) {
		if f == nil || !f.obj || f.depth > maxRetroDepth {
			return
		}
		if (f.kind == memberValue && !f.holder) || (f.kind == memberJWKPrivate && !f.jwk) {
			emit(at, at, nil)
			f.vStart = len(dst)
		}
	}
	endMember := func(f *frame, at int) {
		if f.vStart >= 0 {
			emit(at, at, nil)
			f.retro = append(f.retro, retro{f.kind, f.vStart, len(dst)})
			f.vStart = -1
		}
		f.pending, f.kind, f.wantKey = notSecret, memberPlain, true
	}
	closeObject := func(f *frame, at int) {
		if f.vStart >= 0 {
			endMember(f, at)
		}
		if len(f.retro) == 0 || (!f.holder && !f.jwk) {
			return
		}
		emit(at, at, nil)
		// Rebuild the object's bytes from its first recorded value on, in
		// one forward pass over a copy, so many deferred members cost one
		// copy of the object rather than one per member (linear time).
		var tail []byte
		base, from := 0, 0 // tail[k] is dst[base+k]; tail[:from] is written
		for _, r := range f.retro {
			if !(r.kind == memberValue && f.holder || r.kind == memberJWKPrivate && f.jwk) {
				continue
			}
			v := trimJSONSpace(dst[r.start:r.end])
			if tail != nil {
				v = trimJSONSpace(tail[r.start-base : r.end-base])
			}
			switch string(v) {
			case `""`, "null", "true", "false", `"` + Mask + `"`:
				continue
			}
			if tail == nil {
				base = r.start
				tail = append([]byte(nil), dst[base:]...)
				dst = dst[:base]
			}
			dst = append(dst, tail[from:r.start-base]...)
			dst = append(dst, maskedString...)
			from = r.end - base
			total++
		}
		if tail != nil {
			dst = append(dst, tail[from:]...)
		}
	}
	for i := 0; i < len(src); {
		c := src[i]
		switch c {
		case ' ', '\t', '\r', '\n':
			i++
		case '{', '[':
			cls, f := valueClass()
			startValue(f, i)
			var parent []byte
			depth := 0
			if f != nil {
				depth = f.depth + 1
				if f.obj {
					parent = f.lastKey
				}
			}
			stack = append(stack, frame{obj: c == '{', wantKey: c == '{', class: cls, parent: parent, depth: depth, vStart: -1})
			i++
		case '}', ']':
			if len(stack) == 0 {
				return nil, 0, errInvalid
			}
			if f := top(); f.obj {
				closeObject(f, i)
			}
			stack = stack[:len(stack)-1]
			i++
			if len(stack) > 0 && top().obj {
				top().pending = notSecret
			}
		case ',':
			if len(stack) > 0 {
				if f := top(); f.obj {
					endMember(f, i)
				}
			}
			i++
		case ':':
			if len(stack) > 0 {
				top().wantKey = false
			}
			i++
		case '"':
			j, esc := endString(src, i)
			if j < 0 {
				return nil, 0, errInvalid
			}
			isKey := len(stack) > 0 && top().obj && top().wantKey
			var lit []byte
			if esc {
				var ok bool
				scratch, ok = appendUnquoted(scratch[:0], src[i+1:j-1])
				if !ok {
					return nil, 0, errInvalid
				}
				lit = scratch
			} else {
				lit = src[i+1 : j-1]
			}
			if isKey {
				f := top()
				f.lastKey = lit
				if esc {
					f.lastKey = append([]byte(nil), lit...)
				}
				f.pending, f.kind = keyClass(f, lit)
				if spans := find(lit, false); len(spans) > 0 {
					emit(i, i, nil)
					dst = appendMasked(dst, lit, spans)
					copied = j
					total += len(spans)
				}
				i = j
				continue
			}
			cls, f := valueClass()
			startValue(f, i)
			if f != nil && f.obj && f.kind == memberHolder && secretValueName(lit) {
				f.holder = true
			}
			if cls != notSecret {
				if len(lit) > 0 && !isMask(lit, 0, len(lit)) {
					emit(i, j, maskedString)
					total++
				}
			} else if spans := find(lit, opts.cut); len(spans) > 0 {
				emit(i, i, nil)
				dst = appendMasked(dst, lit, spans)
				copied = j
				total += len(spans)
			}
			i = j
		default:
			// A number, true, false or null.
			j := i
			for j < len(src) && !isDelim(src[j]) {
				j++
			}
			cls, f := valueClass()
			startValue(f, i)
			if strong(cls) && (c == '-' || isDigit(c)) {
				emit(i, j, maskedString)
				total++
			}
			i = j
		}
	}
	if total == 0 {
		return src, 0, nil
	}
	dst = append(dst, src[copied:]...)
	return dst, total, nil
}

// keyClass classifies an object key in frame f: its own class, a class
// from the parent key for a bare key/secret/token ({"api":{"key":v}}), and
// its role in a name/value pair or a JWK.
func keyClass(f *frame, key []byte) (nameClass, uint8) {
	cls := classify(key, true)
	if cls == notSecret && len(f.parent) > 0 && len(f.parent)+1+len(key) <= maxName {
		switch string(key) {
		case "key", "Key", "secret", "Secret", "token", "Token":
			var buf [maxName]byte
			n := copy(buf[:], f.parent)
			buf[n] = '_'
			n++
			n += copy(buf[n:], key)
			cls = classify(buf[:n], true)
		}
	}
	kind := memberPlain
	if h, v := holderClass(key); h {
		kind = memberHolder
	} else if v {
		kind = memberValue
		if f.holder {
			cls = secret
		}
	}
	if string(key) == "kty" {
		f.jwk = true
	} else if jwkPrivate[string(key)] {
		kind = memberJWKPrivate
		if f.jwk {
			cls = secret
		}
	}
	return cls, kind
}

func isDelim(c byte) bool {
	switch c {
	case ',', '}', ']', ' ', '\t', '\r', '\n':
		return true
	}
	return false
}

func trimJSONSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\t' || b[0] == '\r' || b[0] == '\n') {
		b = b[1:]
	}
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\t' || b[len(b)-1] == '\r' || b[len(b)-1] == '\n') {
		b = b[:len(b)-1]
	}
	return b
}
