package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// Stage 5 (loop round 3) regressions. Every secret is built at run time.

// TestAuthorizationQuotedCredential_SEC06 is security finding 2: after a
// scheme word a quoted credential masks, and so does the quoted value of a
// first auth parameter (the parameter name stays); OAuth 1.0 masks its
// first parameter's value, not its name.
func TestAuthorizationQuotedCredential_SEC06(t *testing.T) {
	cred := "Mx" + fill(alnum, 30)
	for _, c := range []struct{ in, want string }{
		{`Authorization: Token token="` + cred + `"`, `Authorization: Token token="[redacted]"`},
		{`Authorization: Token token="` + cred + `", email="a@b.c"`, `Authorization: Token token="[redacted]", email="a@b.c"`},
		{`Authorization: Token token=` + cred, `Authorization: Token [redacted]`},
		{`Authorization: Bearer "` + cred + `"`, `Authorization: Bearer "[redacted]"`},
		{`Authorization: Bearer '` + cred + `'`, `Authorization: Bearer '[redacted]'`},
		{`Authorization: Basic "` + cred + `"`, `Authorization: Basic "[redacted]"`},
		{`{"h":"Authorization: ApiKey \"` + cred + `\""}`, `{"h":"Authorization: ApiKey \"[redacted]\""}`},
		{`Authorization: Custom key="` + cred + `"`, `Authorization: Custom key="[redacted]"`},
		{`Authorization: ApiKey key="` + cred + `"`, `Authorization: ApiKey key="[redacted]"`},
		{`Authorization: Signature keyId="k1",signature="` + cred + `"`, `Authorization: Signature keyId="[redacted]",signature="[redacted]"`},
		{`Authorization: OAuth realm="Photos", oauth_consumer_key="dpf43f3p2l4k3l03", oauth_signature="` + cred + `", oauth_token="` + cred + `"`,
			`Authorization: OAuth realm="[redacted]", oauth_consumer_key="[redacted]", oauth_signature="[redacted]", oauth_token="[redacted]"`}, // consumer_key, signature and token mask by their own names
	} {
		checkMasked(t, c.in, c.want, cred)
	}
	// The Rails form inside a single-quoted curl header, through Event:
	// neither input.command nor summary keeps the credential.
	cmd := `curl -H 'Authorization: Token token="` + cred + `"' https://api.example.com/v1/me`
	in, _ := json.Marshal(map[string]string{"command": cmd})
	p, _ := json.Marshal(map[string]any{"tool": "Bash", "call_id": "toolu_1", "summary": cmd, "input": json.RawMessage(in)})
	out, res := New(Options{}).Event(ev(event.KindToolPre, string(p)))
	enc, _ := json.Marshal(out)
	if strings.Contains(string(enc), cred) || res.Spans != 2 {
		t.Errorf("credential stored (%d spans): %s", res.Spans, out.Payload)
	}
}

// TestCurlUserAPIKey_SEC06 is security finding 3: curl -u <key>:X (or
// <key>:) passes an API key as the user part; it masks whole.
func TestCurlUserAPIKey_SEC06(t *testing.T) {
	key := "sk" + fill(alnum, 30)
	for _, c := range []struct{ in, want string }{
		{"curl -u " + key + ":X https://api.example.com", "curl -u [redacted] https://api.example.com"},
		{"curl -u " + key + ": https://api.example.com", "curl -u [redacted] https://api.example.com"},
		{"curl --user=" + key + ":x https://h", "curl --user=[redacted] https://h"},
		{"curl -u bot:" + key + " https://h", "curl -u bot:[redacted] https://h"},
		{"curl -u bot: https://h", "curl -u [redacted] https://h"},
		// Fuzz find: a flag inside the user part; the second pass resumes
		// past the masked value as the first one did.
		{`-U'-U":00'`, `-U'-U":[redacted]'`},
	} {
		checkMasked(t, c.in, c.want, key)
	}
}

// TestTelegramPgpassIdempotent_SEC06 is F12: a telegram token joins two
// colon fields into one mask; the second pass must not read the result as
// a .pgpass line.
func TestTelegramPgpassIdempotent_SEC06(t *testing.T) {
	in := "A:0:000000:000000000000000000000000000000:0:0"
	checkMasked(t, in, "A:0:[redacted]:0:0", "")
	// A real .pgpass line still masks, and only once.
	checkMasked(t, "db.internal:5432:app:bot:"+pw+"\n", "db.internal:5432:app:bot:[redacted]\n", pw)
}

// TestEscapedCSI_SEC06 is F11: a weak-prefix key after the escaped form of
// a colour code (\u001b[…m in JSON shown as text) masks too.
func TestEscapedCSI_SEC06(t *testing.T) {
	for _, code := range []string{`\u001b[1m`, `\u001B[0;31m`, `\u001b[m`} {
		checkMasked(t, `{"log":"`+code+openaiKey+`\u001b[0m"}`, `{"log":"`+code+Mask+`\u001b[0m"}`, openaiKey)
	}
	// Not an escape: "u001b" as a word keeps the word-start rule.
	checkMasked(t, "xu001b[1msk-"+fill(alnum, 30), "xu001b[1msk-"+fill(alnum, 30), "")
}

// TestValueStopsInCode_SEC06 is the round 3 narrowing (orchestrator
// decision): a value after NAME: or an Authorization scheme also ends at
// , ; ) } ], so code is masked one value at a time, and a value with
// blanks still masks whole.
func TestValueStopsInCode_SEC06(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"srv := api.New(api.Options{Token: token, Logger: logger, Port: port})", "srv := api.New(api.Options{Token: [redacted], Logger: logger, Port: port})"},
		{"def login(username: str, password: str, retries: int = 3) -> Session:", "def login(username: str, password: [redacted], retries: int = 3) -> Session:"},
		{"interface Session { token: string; expiresAt: number }", "interface Session { token: [redacted]; expiresAt: number }"},
		{"cfg = {secret: abc}", "cfg = {secret: [redacted]}"},
		{"vals[password: abc] x", "vals[password: [redacted]] x"},
		{"password: correct horse battery staple\nuser: ann", "password: [redacted]\nuser: ann"},
		{"Authorization: Bearer tok one, next", "Authorization: Bearer [redacted], next"},
		{"password: a] b", "password: [redacted]] b"},
		{"password: a]b", "password: [redacted]"}, // round 4: a closer before a letter is part of the value
	} {
		checkMasked(t, c.in, c.want, "horse")
	}
}
