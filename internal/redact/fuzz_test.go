package redact

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

// FuzzText: Text never panics, its count matches the masks it wrote, and
// masking is idempotent. The oracle is the design's boundary rule: a token
// with a strong prefix (githubToken, "ghp_") never survives, whatever is
// glued before or after it; one with a weak prefix (openaiKey, "sk-")
// never survives after a backslash escape (escaped JSON shown as text).
func FuzzText(f *testing.F) {
	for _, s := range []string{"", "TOKEN=x", "Bearer ", "://a:b@", "-----" + "BEGIN RSA PRIVATE KEY-----", "eyJ.eyJ.", "sk-ant-", "Cookie: a=b",
		// QA round 1: a token or a name glued after an AWS key id (one pass).
		awsKeyID + anthropicKey, awsKeyID + "Bearer " + bearerTok, awsKeyID + githubToken, awsKeyID + stripeKey, awsKeyID + "auth=v1", awsKeyID + "cookie=v1",
		"eyJ_eyJ_eyJ_.b ", "https%3A%2F%2Fu%3Ap", "- name: DB_PASSWORD\n  value: v", "mysql -pS3cret",
		// Stage 3 F1: a token glued after a digit, and after escapes.
		"0" + githubToken, "x" + awsKeyID, `{"a":"b\n` + openaiKey + `"}`, `\u000a` + slackToken, `\` + `t`,
		// Loop round 1 fuzz find: a cookie value masked inside a URL authority
		// cut at the end must not mask again in a second pass.
		"://Cookie:0", "://Cookie::#", "://Cookie:0[redacted]", "://0:0" + strings.Repeat(":", 1100) + "0",
		// Stage 5 loop round 3 F12: a telegram token turns six colon fields
		// into a .pgpass shape for the second pass.
		"A:0:000000:000000000000000000000000000000:0:0",
		// Loop round 3 fuzz find: a flag inside the user part of -u.
		"-U'-U\":00'",
		// Loop round 4 F14: a value with no scheme word masked up to a stop.
		"Authorization:0 0)", "fetch(url, {headers: {Authorization: 9f8e7d6c5b4a3210 extra}})", "call(Authorization: k1 k2, next)",
		// Loop round 5 F16, F17: spans meeting at a mask; a bound that the
		// shorter masked text no longer reaches.
		"curl -U://&:@ x", "://sk-" + strings.Repeat("t", 2247) + ":@",
		// Loop round 6 fuzz find: a flag value ended at '&', and the URL span
		// that began there swallowed it.
		"curl -B://&:@", "X_TOKEN=a://&:@"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out, n := Text(s)
		if n == 0 && out != s {
			t.Fatalf("changed without a count: %q", s)
		}
		if strings.Count(out, Mask) < n {
			t.Fatalf("count %d > masks in %q", n, out)
		}
		again, m := Text(out)
		if again != out || m != 0 {
			t.Fatalf("not idempotent: %q -> %q -> %q", s, out, again)
		}
		for _, in := range []string{s + " " + githubToken + " " + s, s + githubToken + s} {
			if withKey, _ := Text(in); strings.Contains(withKey, githubToken) {
				t.Fatalf("strong-prefix secret survived in %q", withKey)
			}
		}
		if !strings.Contains(s, "sk-") {
			for _, esc := range []string{`\n`, `\t`, `\u000a`} {
				if withKey, _ := Text(s + esc + openaiKey + " " + s); strings.Contains(withKey, openaiKey) {
					t.Fatalf("secret after %s survived in %q", esc, withKey)
				}
			}
		}
	})
}

// FuzzEvent: Event never panics, keeps the event valid, and always returns
// a payload that is valid JSON.
func FuzzEvent(f *testing.F) {
	for _, s := range []string{`{}`, `{"text":"TOKEN=abc"}`, `{"input":{"api_key":["a",{"b":"c"}]}}`, `[1,"x"]`, `{"redacted":3}`, `{"a":`, `"s"`} {
		f.Add([]byte(s))
	}
	r := New(Options{HashKey: testKey})
	f.Fuzz(func(t *testing.T, payload []byte) {
		in := ev(event.KindNote, "")
		in.Payload = payload
		valid := in.Validate() == nil
		out, _ := r.Event(in)
		if len(out.Payload) > 0 && !json.Valid(out.Payload) {
			t.Fatalf("invalid payload %q from %q", out.Payload, payload)
		}
		if valid {
			if err := out.Validate(); err != nil {
				t.Fatalf("valid event became invalid: %v (%q -> %q)", err, payload, out.Payload)
			}
		}
		if bytes.Contains(payload, []byte(githubToken)) && bytes.Contains(out.Payload, []byte(githubToken)) {
			t.Fatalf("secret survived")
		}
	})
}

// FuzzPrefilters: the cheap filters in front of classify and holderClass
// never change their answer (stage 3 F3 speed-up).
func FuzzPrefilters(f *testing.F) {
	for _, s := range []string{"", "token", "DB_PASSWORD", "x-api-key", "SecretString", "PASSWORD1", "status", "ke", "name_", "ParameterValue", "KEY", "api_keys", "-p", "Authorization:"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		for _, json := range []bool{false, true} {
			if got, want := classify(name, json), classifyWords(name, json); got != want {
				t.Fatalf("classify(%q, %v) = %v, full %v", name, json, got, want)
			}
		}
		h, v := holderClass(name)
		wh, wv := holderWords(name)
		if h != wh || v != wv {
			t.Fatalf("holderClass(%q) = %v %v, full %v %v", name, h, v, wh, wv)
		}
	})
}

// FuzzContentLen: the one-pass length of a masked content value equals
// the length of the bytes its hash covers (stage 3 F3 speed-up).
func FuzzContentLen(f *testing.F) {
	for _, s := range []string{`"a"`, `"a\nb"`, `"\ud800"`, "\"\xff\"", `{"a": [1, "b c"]}`, ` [ ] `, `1`, `null`, `"\u00e9"`, `{"x":"\"}"}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, v []byte) {
		v = bytes.TrimSpace(v)
		if !json.Valid(v) {
			return
		}
		if got, want := contentLen(v), len(contentBytes(v)); got != want {
			t.Fatalf("contentLen(%q) = %d, want %d", v, got, want)
		}
	})
}

// FuzzQuote: the in-package JSON string encoder writes the event log's
// canonical form (ARCHITECTURE §5 "Canonical raw form": <, >, &, U+2028,
// U+2029 and control bytes escaped), the same whatever the Go version.
// For valid UTF-8 that is exactly what json.Marshal writes. An invalid
// byte is written as \ufffd: json.Marshal wrote that up to Go 1.24 and
// writes a raw U+FFFD from Go 1.27, so for such input only the decoded
// value is compared (CI follow-up, PR #18).
func FuzzQuote(f *testing.F) {
	for _, s := range []string{"", "a\"b\\c", "<>&", "\u2028\u2029", "\x00\x1f\b\f\n\r\t", "\xff\xfe", "é漢🙂", "a\xc3(\xed\xa0\x80z"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := quote(s)
		want, _ := json.Marshal(s)
		if utf8.ValidString(s) {
			if !bytes.Equal(got, want) {
				t.Fatalf("quote(%q) = %s, want %s", s, got, want)
			}
			return
		}
		var g, w string
		if err := json.Unmarshal(got, &g); err != nil {
			t.Fatalf("quote(%q) = %s is not JSON: %v", s, got, err)
		}
		if err := json.Unmarshal(want, &w); err != nil || g != w {
			t.Fatalf("quote(%q) = %s decodes to %q, json.Marshal's %s to %q", s, got, g, want, w)
		}
		// The canonical form, independent of the toolchain: each invalid
		// byte is \ufffd, every other byte as for valid UTF-8.
		var canon []byte
		canon = append(canon, '"')
		for i := 0; i < len(s); {
			r, n := utf8.DecodeRuneInString(s[i:])
			if r == utf8.RuneError && n == 1 {
				canon = append(canon, `\ufffd`...)
			} else {
				q, _ := json.Marshal(s[i : i+n])
				canon = append(canon, q[1:len(q)-1]...)
			}
			i += n
		}
		canon = append(canon, '"')
		if !bytes.Equal(got, canon) {
			t.Fatalf("quote(%q) = %s, want the canonical %s", s, got, canon)
		}
	})
}

// FuzzUnquote: the in-package string decoder agrees with encoding/json on
// every valid literal (encoding/json also turns each invalid UTF-8 byte
// into U+FFFD, which the walker does only when it re-encodes).
func FuzzUnquote(f *testing.F) {
	for _, s := range []string{``, `a\"b`, `\u00e9\ud83d\ude42`, `\ud800`, `\ud800\u0041`, `\udc00\ud800`, `\/\b\f\n\r\t`, "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, body string) {
		lit := []byte(`"` + body + `"`)
		if !json.Valid(lit) {
			return
		}
		var want string
		if err := json.Unmarshal(lit, &want); err != nil {
			t.Fatal(err)
		}
		got, ok := appendUnquoted(nil, []byte(body))
		if !ok {
			t.Fatalf("rejected valid %q", body)
		}
		var fixed []byte
		for i := 0; i < len(got); {
			r, n := utf8.DecodeRune(got[i:])
			fixed = utf8.AppendRune(fixed, r)
			i += n
		}
		if string(fixed) != want {
			t.Fatalf("%q: got %q want %q", body, fixed, want)
		}
	})
}
