package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// Stage 5 (loop round 4) regressions. Every secret is built at run time.

// toolPreCommand runs cmd through Event as a Bash tool.pre (input.command
// and the summary the adapter cuts from it) and fails if secret survives.
func toolPreCommand(t *testing.T, cmd, secret string) {
	t.Helper()
	in, _ := json.Marshal(map[string]string{"command": cmd})
	summary := cmd
	if len(summary) > 200 {
		summary = summary[:200]
	}
	p, _ := json.Marshal(map[string]any{"tool": "Bash", "call_id": "toolu_1", "summary": summary, "input": json.RawMessage(in)})
	out, res := New(Options{}).Event(ev(event.KindToolPre, string(p)))
	enc, _ := json.Marshal(out)
	if res.Failed || strings.Contains(string(enc), secret) {
		t.Errorf("credential stored for %q: %s", cmd, out.Payload)
	}
	again, res2 := New(Options{}).Event(out)
	if res2.Spans != 0 || string(again.Payload) != string(out.Payload) {
		t.Errorf("event not idempotent: %s -> %s", out.Payload, again.Payload)
	}
}

// TestAuthorizationBase64Padding_SEC06 is F13: base64 '=' padding before
// the quote that closes the argument around the header is part of the
// credential, not an auth parameter, wherever the header sits.
func TestAuthorizationBase64Padding_SEC06(t *testing.T) {
	basic := "dXNlcjpwYXNz" + fill(alnum, 12) + "=="
	one := "QWxhZGRpbjpv" + fill(alnum, 14) + "="
	elastic := strings.Repeat("VnVhQ2ZHY0JD", 5) + "=="
	for _, c := range []struct{ in, want, secret string }{
		{`curl -H "Authorization: Basic ` + basic + `" https://example.com/api`, `curl -H "Authorization: Basic [redacted]" https://example.com/api`, basic},
		{`curl -H 'Authorization: Basic ` + basic + `' https://example.com/api`, `curl -H 'Authorization: Basic [redacted]' https://example.com/api`, basic},
		{`curl -H "Authorization: Basic ` + one + `" https://example.com/api`, `curl -H "Authorization: Basic [redacted]" https://example.com/api`, one},
		{`curl -H 'Authorization: Basic ` + one + `' -H 'X: "y"'`, `curl -H 'Authorization: Basic [redacted]' -H 'X: "y"'`, one},
		{`curl https://example.com/api -H "Authorization: Basic ` + basic + `"`, `curl https://example.com/api -H "Authorization: Basic [redacted]"`, basic},
		{`Authorization: Basic ` + basic, `Authorization: Basic [redacted]`, basic},
		{`{"cmd":"curl -H \"Authorization: Basic ` + basic + `\" https://x"}`, `{"cmd":"curl -H \"Authorization: Basic [redacted]\" https://x"}`, basic},
		{`curl -H "Authorization: Token ` + basic + `" https://x`, `curl -H "Authorization: Token [redacted]" https://x`, basic},
		{`curl -H "Authorization: ApiKey ` + elastic + `" https://es:9200/_cat/indices`, `curl -H "Authorization: ApiKey [redacted]" https://es:9200/_cat/indices`, elastic},
		{`curl -H "Authorization: Bearer ` + elastic + `" https://x`, `curl -H "Authorization: Bearer [redacted]" https://x`, elastic},
	} {
		checkMasked(t, c.in, c.want, c.secret)
		toolPreCommand(t, c.in, c.secret)
	}
	// Escaped JSON header object: the whole quoted value masks.
	in := `{\"Authorization\": \"Basic ` + basic + `\"}`
	if out, _ := Text(in); strings.Contains(out, basic) {
		t.Errorf("leak: %q", out)
	}
	// Auth parameters still mask their value and keep the name.
	cred := "Mx" + fill(alnum, 30)
	for _, c := range []struct{ in, want string }{
		{`curl -H 'Authorization: Token token="` + cred + `"' https://x`, `curl -H 'Authorization: Token token="[redacted]"' https://x`},
		{`Authorization: OAuth realm="Photos", oauth_nonce="n1"`, `Authorization: OAuth realm="[redacted]", oauth_nonce="n1"`},
		{`Authorization: Signature keyId="k1",signature="` + cred + `"`, `Authorization: Signature keyId="[redacted]",signature="[redacted]"`},
		// A name that could be base64 masks with its value.
		{`Authorization: Basic dXNlcjpwYXNz="` + cred + `"`, `Authorization: Basic [redacted]"`},
	} {
		checkMasked(t, c.in, c.want, cred)
	}
}

// TestAuthorizationNoSchemeIdempotent_SEC06 is F14: a value with no scheme
// word masked up to a stop is the mask on a second pass.
func TestAuthorizationNoSchemeIdempotent_SEC06(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Authorization:0 0)", "Authorization:[redacted])"},
		{"fetch(url, {headers: {Authorization: 9f8e7d6c5b4a3210 extra}})", "fetch(url, {headers: {Authorization: [redacted]}})"},
		{"call(Authorization: k1 k2, next)", "call(Authorization: [redacted], next)"},
		{"Authorization: 4d3c2b1a 2b3c]x", "Authorization: [redacted]"},
		{"Authorization: abc123 def;", "Authorization: [redacted];"},
	} {
		checkMasked(t, c.in, c.want, "")
	}
	r := New(Options{})
	once, _ := r.Event(ev(event.KindNote, `{"":{"":"Authorization:0 0)"}}`))
	twice, res := r.Event(once)
	if res.Spans != 0 || string(twice.Payload) != string(once.Payload) {
		t.Errorf("event not idempotent: %s -> %s", once.Payload, twice.Payload)
	}
}

// TestValueStopNeedsBoundary_SEC06 is the round 4 stop rule: , ; ) } ] end
// a value only before a blank, a line end, another closer, or a quote, and
// never as its first byte, so punctuation inside a password stays masked.
func TestValueStopNeedsBoundary_SEC06(t *testing.T) {
	for _, c := range []struct{ in, want, secret string }{
		{"password: P@ss;w0rd!9\nnext", "password: [redacted]\nnext", ";w0rd"},
		{"password: ;Rt8vLq2Zx", "password: [redacted]", "Rt8vLq2Zx"},
		{"api_key: a,b)c}d]e\n", "api_key: [redacted]\n", "b)c"},
		{"password: str) -> x", "password: [redacted]) -> x", ""},
		{"x = {token: abc};", "x = {token: [redacted]};", ""},
		{"{token: abc}\n", "{token: [redacted]}\n", ""},
		{`{"note":"password: a,b\n"}`, `{"note":"password: [redacted]\n"}`, "a,b"},
		{`{"note":"password: a, b\n"}`, `{"note":"password: [redacted], b\n"}`, ""},
		{"Authorization: Bearer tok;ab, next", "Authorization: Bearer [redacted], next", "tok;ab"},
	} {
		checkMasked(t, c.in, c.want, c.secret)
	}
}

// FuzzEventIdempotent: masking any payload and Extra value twice gives the
// same event; a payload that fails closed is skipped (its fallback is
// tested elsewhere).
func FuzzEventIdempotent(f *testing.F) {
	for _, s := range []string{`{"":{"":"Authorization:0 0)"}}`, `{"text":"password: a]b ` + pw + `"}`, `{"input":{"command":"curl -H 'Authorization: Basic YWJjZGVm==' x"}}`,
		`{"a":"-U'-U\":00'"}`, `{"t":"A:0:000000:000000000000000000000000000000:0:0"}`, `{"x":"call(Authorization: k1 k2, next)"}`,
		// Loop round 5 F16 (QA's FuzzEventIdempotent find, a bare JSON string payload).
		`"-U://&:@"`,
		// Loop round 6 (QA's any-bytes fuzz find): an Authorization first
		// word that ended at '&', swallowed by a URL span.
		`{"":{"":"Authorization://:&@"}}`} {
		f.Add([]byte(s), []byte(`{"secret":"s3","note":"TOKEN=v"}`))
	}
	r := New(Options{HashKey: testKey})
	f.Fuzz(func(t *testing.T, payload, extra []byte) {
		in := ev(event.KindNote, "")
		in.Payload = payload
		if json.Valid(extra) {
			in.Extra = map[string]json.RawMessage{"future": extra}
		}
		once, res := r.Event(in)
		if res.Failed {
			return
		}
		twice, res2 := r.Event(once)
		if res2.Failed || res2.Spans != 0 || string(twice.Payload) != string(once.Payload) {
			t.Fatalf("not idempotent: %q -> %q -> %q", payload, once.Payload, twice.Payload)
		}
		if len(once.Extra) != len(twice.Extra) {
			t.Fatalf("Extra changed: %v -> %v", once.Extra, twice.Extra)
		}
		for k, v := range once.Extra {
			if string(v) != string(twice.Extra[k]) {
				t.Fatalf("Extra %q changed: %s -> %s", k, v, twice.Extra[k])
			}
		}
	})
}
