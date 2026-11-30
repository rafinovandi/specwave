package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// Stage 5 (loop round 2) regressions. Every secret is built at run time.

// checkMasked fails unless Text(in) == want, the secret is gone, and a
// second pass changes nothing.
func checkMasked(t *testing.T, in, want, secret string) {
	t.Helper()
	got, n := Text(in)
	if got != want {
		t.Errorf("Text(%q)\n got %q\nwant %q", in, got, want)
	}
	if secret != "" && strings.Contains(got, secret) {
		t.Errorf("secret left in %q", got)
	}
	if want != in && n == 0 {
		t.Errorf("no count for %q", in)
	}
	if again, m := Text(got); again != got || m != 0 {
		t.Errorf("not idempotent: %q -> %q", got, again)
	}
}

// TestAuthorizationSchemes_SEC06 is S1: an Authorization value whose first
// word is a scheme not in authSchemes masks the credential after it, not
// the scheme word; a value with no scheme word masks whole.
func TestAuthorizationSchemes_SEC06(t *testing.T) {
	for _, scheme := range []string{"ApiKey", "SSWS", "Splunk", "OAuth", "GenieKey", "Api-Key", "Bearer", "Basic", "token"} {
		for _, form := range []struct{ in, want string }{
			{"Authorization: " + scheme + " " + pw, "Authorization: " + scheme + " [redacted]"},
			{"curl -H 'Authorization: " + scheme + " " + pw + "' https://x", "curl -H 'Authorization: " + scheme + " [redacted]' https://x"},
			{`{"cmd":"curl -H \"Authorization: ` + scheme + ` ` + pw + `\""}`, `{"cmd":"curl -H \"Authorization: ` + scheme + ` [redacted]\""}`},
			{"authorization: " + scheme + "  " + pw + " " + pw + "\nnext", "authorization: " + scheme + "  [redacted]\nnext"},
		} {
			checkMasked(t, form.in, form.want, pw)
		}
	}
	// No scheme word: the credential (and the rest of the value) masks.
	checkMasked(t, "Authorization: "+pw+" extra\nok", "Authorization: [redacted]\nok", pw)
	checkMasked(t, "Authorization: "+pw, "Authorization: [redacted]", pw)
	// OAuth 1.0 parameters are all credential.
	// OAuth 1.0: the first parameter's value masks, not its name (round 3);
	// the signature masks by its own name.
	checkMasked(t, `Authorization: OAuth oauth_consumer_key="ck", oauth_signature="`+pw+`"`+"\n", `Authorization: OAuth oauth_consumer_key="[redacted]", oauth_signature="[redacted]"`+"\n", pw)
	// The same through an event.
	out, _ := New(Options{}).Event(ev(event.KindToolPre, `{"input":{"command":`+jsonString("curl -H 'Authorization: SSWS "+pw+"' https://okta")+`}}`))
	if strings.Contains(string(out.Payload), pw) {
		t.Errorf("SSWS credential stored: %s", out.Payload)
	}
}

// TestURLPercentInLiteral_SEC06 is S2: in a literal scheme:// URL, %40 and
// %3A are userinfo bytes, so the first ':' before the last literal '@'
// splits user and password; only a URL-encoded URL decodes them.
func TestURLPercentInLiteral_SEC06(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"psql postgresql://admin%40pgserver:" + pw + "@pgserver.postgres.database.azure.com/app",
			"psql postgresql://[redacted]@pgserver.postgres.database.azure.com/app"},
		{"smtp://user%40domain.com:" + pw + "@smtp.example.com:587", "smtp://[redacted]@smtp.example.com:587"},
		{"x https://u:" + pw + "%40x@host/p", "x https://[redacted]@host/p"},
		{"x https://u%3Aa:" + pw + "@host/p", "x https://[redacted]@host/p"},
		// Cut at the end of the value (no '@' yet).
		{"psql postgresql://admin%40pgserver:" + pw, "psql postgresql://[redacted]"},
		// URL-encoded URLs still decode.
		{"u=https%3A%2F%2Fbot%3A" + pw + "%40example.com%2Fr", "u=https%3A%2F%2F[redacted]%40example.com%2Fr"},
		// No password: stays.
		{"see https://user%40corp@example.com/x", "see https://user%40corp@example.com/x"},
	} {
		checkMasked(t, c.in, c.want, pw)
	}
}

// TestSecretLikeHolderNames_SEC06 is F7: a name that ends in a holder word
// (key, name) but is itself secret-like is an assignment, in every form;
// a bare holder stays a holder.
func TestSecretLikeHolderNames_SEC06(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"SECRET_KEY=" + pw, "SECRET_KEY=[redacted]"},
		{"export SECRET_KEY=\"" + pw + "\" && run", "export SECRET_KEY=\"[redacted]\" && run"},
		{"SECRET_KEY: " + pw, "SECRET_KEY: [redacted]"},
		{"secret_key=" + pw, "secret_key=[redacted]"},
		{"secretKey: '" + pw + "'", "secretKey: '[redacted]'"},
		{"module.exports = { secretKey: '" + pw + "' }", "module.exports = { secretKey: '[redacted]' }"},
		{`"secretKey": "` + pw + `"`, `"secretKey": "[redacted]"`},
		{"DJANGO_SECRET_KEY=" + pw, "DJANGO_SECRET_KEY=[redacted]"},
		{"ENV_KEY=" + pw, "ENV_KEY=[redacted]"},
		{"HEADER_KEY=" + pw, "HEADER_KEY=[redacted]"},
		{"--secret-key=" + pw, "--secret-key=[redacted]"},
		{"run --secret-key " + pw + " now", "run --secret-key [redacted] now"},
		{`{\"secret_key\":\"` + pw + `\"}`, `{\"secret_key\":\"[redacted]\"}`},
		// Bare holders: their value is a name, not a secret.
		{"KEY=LOG_LEVEL", "KEY=LOG_LEVEL"},
		{"name: DB_HOST", "name: DB_HOST"},
		{"header_name=X-Trace", "header_name=X-Trace"},
	} {
		checkMasked(t, c.in, c.want, pw)
	}
	// The JSON walker agrees.
	out, _ := New(Options{}).Event(ev(event.KindNote, `{"input":{"secret_key":`+jsonString(pw)+`,"SecretKey":`+jsonString(pw)+`}}`))
	if strings.Contains(string(out.Payload), pw) {
		t.Errorf("walker kept the value: %s", out.Payload)
	}
}

// TestColonValueWithBlanks_SEC06 is S5: NAME: value under a secret-like
// name masks the value to the end of the line or the closing quote; the
// same form under any other name is untouched, and NAME=value still stops
// at the first blank.
func TestColonValueWithBlanks_SEC06(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"password: correct horse battery staple\nuser: ann", "password: [redacted]\nuser: ann"},
		{"db:\n  password: correct horse battery staple  \n", "db:\n  password: [redacted]  \n"},
		{`msg="api_key: two words" next`, `msg="api_key: [redacted]" next`},
		{`{"note":"token: a b c\nnext: 1"}`, `{"note":"token: [redacted]\nnext: 1"}`},
		{"PASSWORD=one two", "PASSWORD=[redacted] two"},
		// Negative: a non-secret name keeps all its words.
		{"name: a b c\ndescription: x y z", "name: a b c\ndescription: x y z"},
	} {
		checkMasked(t, c.in, c.want, "horse")
	}
}

// TestCSIWordStart_SEC06 is S4: a weak-prefix key right after an ANSI
// colour code (ESC '[' … final byte) masks; the code stays.
func TestCSIWordStart_SEC06(t *testing.T) {
	for _, code := range []string{"\x1b[1m", "\x1b[0m", "\x1b[1;31m", "\x1b[38;5;208m", "\x1b[m", "\x1b[2K"} {
		for _, tok := range []string{openaiKey, hfToken, npmToken, stripeKey} {
			checkMasked(t, "key: "+code+tok+"\x1b[0m done", "key: "+code+Mask+"\x1b[0m done", tok)
		}
	}
	// Not a CSI: a letter run after '[' keeps the word-start rule.
	checkMasked(t, "[xsk-"+fill(alnum, 30)+"]", "[xsk-"+fill(alnum, 30)+"]", "")
}

// TestFallbackSecretScalar_NFR05_SEC06 is S6: in the fail-closed fallback,
// a number or boolean under a secret-like top-level name is dropped, and
// one under a neutral name is kept.
func TestFallbackSecretScalar_NFR05_SEC06(t *testing.T) {
	failpoint = func() { panic("injected") }
	defer func() { failpoint = nil }()
	out, res := New(Options{}).Event(ev(event.KindNote, `{"type":"x","password":12345678,"api_key":true,"DB_PASSWORD":-1,"n":2,"ok":false}`))
	if !res.Failed {
		t.Fatal("not failed")
	}
	p := payloadOf(t, out)
	for _, k := range []string{"password", "api_key", "DB_PASSWORD"} {
		if _, ok := p[k]; ok {
			t.Errorf("fallback kept %s: %s", k, out.Payload)
		}
	}
	if p["n"] != 2.0 || p["ok"] != false || p["type"] != "x" {
		t.Errorf("neutral scalars lost: %s", out.Payload)
	}
	if err := out.Validate(); err != nil {
		t.Error(err)
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(out.Payload, &m) != nil || string(m[event.PayloadRedactionFailed]) != "true" {
		t.Errorf("payload %s", out.Payload)
	}
}
