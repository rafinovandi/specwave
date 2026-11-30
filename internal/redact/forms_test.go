package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// pw is a generic secret value with no provider shape.
var pw = "Hn" + fill(alnum, 18)

// TestClassify covers secret-like names: camelCase and digit splits,
// qualifiers after the secret word, words that need a second word, and
// plurals (JSON only).
func TestClassify(t *testing.T) {
	secretNames := []string{
		"SecretAccessKey", "secretAccessKey", "AccountKey", "SharedAccessKey", "accessKey", "masterKey",
		"clientSecret", "authToken", "SECRET_KEY_BASE", "API_TOKEN_V2", "DB_PASSWORD_PROD", "PASSWORD1",
		"DB_PASS", "SMTP_PASS", "RABBITMQ_DEFAULT_PASS", "MYSQL_PWD", "ANTHROPIC_API_KEY", "GITHUB_TOKEN",
		"client_secret", "x-api-key", "apikey", "dbpassword", "accesstoken", "token", "secret", "password",
		"passwd", "passphrase", "credentials", "auth", "_auth", "sig", "signature", "SecretString",
		"--api-key", "X-Auth-Token", "csrf_token", "private_key", "privateKey",
	}
	for _, n := range secretNames {
		if classify(n, false) == notSecret {
			t.Errorf("classify(%q) = notSecret, want secret-like", n)
		}
	}
	plain := []string{
		"max_tokens", "token_count", "keyboard", "monkey", "author", "authority", "keys", "key", "Key",
		"pass", "PWD", "secret_name", "password_policy", "auth_url", "oauth", "auth_mode", "token_type",
		"public_key", "publicKey", "ssh_public_key", "client_id", "cwd", "prompt_hash", "input_len",
		"transcript_path", "call_id", "summary", "tokens", "secrets", "input_tokens", "totalTokens",
		strings.Repeat("a", 300) + "_TOKEN",
	}
	for _, n := range plain {
		if c := classify(n, false); c != notSecret {
			t.Errorf("classify(%q) = %d, want notSecret", n, c)
		}
	}
	for _, n := range []string{"secrets", "tokens", "api_keys", "cookies", "passwords", "max_tokens"} {
		if classify(n, true) != plural {
			t.Errorf("classify(%q, json) = %d, want plural", n, classify(n, true))
		}
	}
	if classify("keys", true) != notSecret {
		t.Error(`"keys" (the capture-off key list) must stay plain`)
	}
	for n, want := range map[string]nameClass{"Authorization": authorization, "proxy_authorization": authorization, "Cookie": cookie, "Set-Cookie": cookie} {
		if c := classify(n, false); c != want {
			t.Errorf("classify(%q) = %d, want %d", n, c, want)
		}
	}
}

// TestCamelAndQualifierForms: the names above, as assignments.
func TestCamelAndQualifierForms(t *testing.T) {
	for _, in := range []string{
		"new S3({ accessKeyId: 'AKIDEXAMPLE', secretAccessKey: '" + pw + "' })",
		"DefaultEndpointsProtocol=https;AccountName=acct;AccountKey=" + pw + ";EndpointSuffix=core",
		"Endpoint=sb://ns.servicebus.windows.net/;SharedAccessKeyName=Root;SharedAccessKey=" + pw,
		`config.accessKey = "` + pw + `"`, "masterKey: " + pw, "SECRET_KEY_BASE=" + pw, "API_TOKEN_V2=" + pw,
		"DB_PASSWORD_PROD=" + pw, "PASSWORD1=" + pw, "DB_PASS=" + pw, "SMTP_PASS=" + pw,
		"RABBITMQ_DEFAULT_PASS=" + pw, "MYSQL_PWD=" + pw,
	} {
		if out, _ := Text(in); strings.Contains(out, pw) {
			t.Errorf("leak: %q", strings.ReplaceAll(out, pw, "<V>"))
		}
	}
}

// TestURLEncodedForms: %XX escapes end a word and act as separators.
func TestURLEncodedForms(t *testing.T) {
	for _, in := range []string{
		"curl -d api_key%3D" + openaiKey,
		"GET /cb?next=%2Fapi%3Ftoken%3D" + pw + " 200",
		"Authorization=Bearer%20" + jwt,
		"auth=Bearer%20" + pw,
		"u=https%3A%2F%2Fbot%3A" + pw + "%40example.com",
		"https://acct.blob.core.windows.net/c/b?sv=2022-11-02&sp=r&sig=" + pw + "%3D",
		"k%3D" + anthropicKey,
		"Bearer+" + pw,
		"Bearer" + jwt,
	} {
		if out, _ := Text(in); strings.Contains(out, pw) || strings.Contains(out, openaiKey[8:]) || strings.Contains(out, jwt[20:]) || strings.Contains(out, anthropicKey[10:]) {
			t.Errorf("leak: %q", out)
		}
	}
}

// TestFlagAndFileForms: =>, .netrc, .pgpass, curl -u/--user/-b, -p only in
// context.
func TestFlagAndFileForms(t *testing.T) {
	leaks := []string{
		"'password' => '" + pw + "'",
		":password => \"" + pw + "\"",
		"machine api.example.com login bot password " + pw,
		"db.internal:5432:app:bot:" + pw,
		"*:*:*:bot:" + pw,
		"curl -u bot:" + pw + " https://api.example.com",
		"curl --user bot:" + pw + " https://api.example.com",
		"curl --user=bot:" + pw + " x",
		"curl -b 'sid=" + pw + "' https://x",
		"mysql -u root -p" + pw + " db",
		"mysql -u root -p'" + pw + "' db",
		"sshpass -p '" + pw + "' ssh host",
		"docker login -u bot -p " + pw + " registry",
		"connect(password=\"" + pw + "\")",
		"Password: \"" + pw + "\",",
		"password = \"" + pw + "\"",
		"Cookie: sid=" + pw + "; theme=dark",
		"< Set-Cookie: sid=" + pw + "; Path=/",
		"X-Auth-Token: " + pw,
	}
	for _, in := range leaks {
		if out, _ := Text(in); strings.Contains(out, pw) {
			t.Errorf("leak: %q", strings.ReplaceAll(out, pw, "<V>"))
		}
	}
	stays := []string{
		"tar -p -u root file", "mysql -p", "go test -p 4 ./...", "ls -u bob",
		"the password is wrong", "password reset link", "a:b:c", "10:30:45:123:x y",
	}
	for _, in := range stays {
		if out, n := Text(in); n != 0 {
			t.Errorf("over-mask: %q -> %q", in, out)
		}
	}
}

// TestNameValuePairs: a name/value pair whose name names a secret masks
// the value, in either order, in JSON and YAML (Kubernetes env, SSM,
// HAR headers and cookies, CloudFormation).
func TestNameValuePairs(t *testing.T) {
	r := New(Options{})
	for _, payload := range []string{
		`{"output":{"env":[{"name":"DB_PASSWORD","value":` + jsonString(pw) + `}]}}`,
		`{"output":{"env":[{"value":` + jsonString(pw) + `,"name":"DB_PASSWORD"}]}}`,
		`{"output":{"Parameter":{"Name":"/prod/db/password","Type":"SecureString","Value":` + jsonString(pw) + `}}}`,
		`{"output":{"headers":[{"name":"Cookie","value":` + jsonString("sid="+pw) + `}]}}`,
		`{"output":{"cookies":[{"name":"sid","value":` + jsonString(pw) + `}]}}`,
		`{"output":{"Parameters":[{"ParameterKey":"DBPassword","ParameterValue":` + jsonString(pw) + `}]}}`,
		`{"output":{"kty":"RSA","n":"x","d":` + jsonString(pw) + `}}`,
		`{"output":{"d":` + jsonString(pw) + `,"kty":"EC"}}`,
		`{"output":{"SecretString":` + jsonString(pw) + `}}`,
		`{"output":{"secrets":{"db":` + jsonString(pw) + `}}}`,
		`{"input":{"api":{"key":` + jsonString(pw) + `}}}`,
		`{"input":{"tokens":[[["a",` + jsonString(pw) + `]]]}}`,
	} {
		out, res := r.Event(ev(event.KindToolPost, payload))
		if res.Failed || strings.Contains(string(out.Payload), pw) {
			t.Errorf("leak or fail (%v): %s", res.Failed, strings.ReplaceAll(string(out.Payload), pw, "<V>"))
		}
		if err := out.Validate(); err != nil {
			t.Error(err)
		}
	}
	// Plain pairs stay.
	plain := `{"output":{"env":[{"name":"LOG_LEVEL","value":"debug"}],"kid":"k1","n":"x"}}`
	if out, res := r.Event(ev(event.KindToolPost, plain)); res.Spans != 0 || string(out.Payload) != plain {
		t.Errorf("plain pair changed: %s", out.Payload)
	}
	// Value before name, deeper than maxRetroDepth: not completed (bounded
	// cost), documented.
	deep := strings.Repeat(`{"a":`, maxRetroDepth+2) + `{"value":"v","name":"password"}` + strings.Repeat(`}`, maxRetroDepth+2)
	if _, res := r.Event(ev(event.KindNote, `{"raw":`+deep+`}`)); res.Failed {
		t.Error("deep pair failed")
	}
}

// TestGluedTokens is QA A: a token glued after a match that ends inside an
// alphanumeric run masks in one pass, and so does a name glued after one.
func TestGluedTokens(t *testing.T) {
	for _, glued := range []string{anthropicKey, githubToken, stripeKey, "auth=" + pw, "cookie=" + pw, "credentials=" + pw, "passphrase=" + pw, "privatekey=" + pw} {
		in := "x " + awsKeyID + glued + " y"
		once, _ := Text(in)
		twice, n := Text(once)
		if n != 0 || twice != once {
			t.Errorf("not one-pass for %q…: %q then %q", glued[:6], once, twice)
		}
		if strings.Contains(once, pw) || strings.Contains(once, glued[6:]) {
			t.Errorf("leak after AWS id: %q", once)
		}
	}
	in := ev(event.KindToolPre, `{"input":{"command":`+jsonString(awsKeyID+"Bearer "+bearerTok)+`}}`)
	r := New(Options{})
	once, _ := r.Event(in)
	twice, res := r.Event(once)
	if res.Spans != 0 || string(once.Payload) != string(twice.Payload) {
		t.Errorf("event not idempotent: %s / %s", once.Payload, twice.Payload)
	}
}

// TestZeroWidthInToken: a format character inside key material does not
// split it.
func TestZeroWidthInToken(t *testing.T) {
	for _, zw := range []string{"\u200b", "\u200d", "\u2060", "\ufeff", "\u00ad"} {
		in := "use " + anthropicKey[:20] + zw + anthropicKey[20:] + " now"
		if out, _ := Text(in); strings.Contains(out, anthropicKey[20:40]) {
			t.Errorf("leak with %U: %q", []rune(zw)[0], out)
		}
	}
}

// TestPEMVariants: lower case and a short dash run still mask.
func TestPEMVariants(t *testing.T) {
	body := fill(alnum, 64)
	for _, in := range []string{
		"-----" + "BEGIN RSA PRIVATE KEY----\n" + body + "\n-----END RSA PRIVATE KEY-----",
		"-----" + "begin rsa private key-----\n" + body,
	} {
		if out, _ := Text(in); strings.Contains(out, body) {
			t.Errorf("leak: %q", out)
		}
	}
}

// TestExtraFields is security item 4: Extra values are classified by their
// field name, a field name holding a secret drops the field, and the
// payload count includes Extra.
func TestExtraFields(t *testing.T) {
	in := ev(event.KindNote, `{"type":"x"}`)
	in.Extra = map[string]json.RawMessage{
		"api_key":   json.RawMessage(jsonString(pw)),
		"password":  json.RawMessage(`{"v":` + jsonString(pw) + `}`),
		githubToken: json.RawMessage(`1`),
		"note":      json.RawMessage(jsonString("GITHUB_TOKEN=" + pw)),
		"plain":     json.RawMessage(`2`),
	}
	out, res := New(Options{}).Event(in)
	data, _ := json.Marshal(out)
	if strings.Contains(string(data), pw) || strings.Contains(string(data), githubToken) {
		t.Fatalf("leak: %s", data)
	}
	if res.Spans != 4 || payloadOf(t, out)[event.PayloadRedacted] != 4.0 {
		t.Errorf("spans %d, payload %s", res.Spans, out.Payload)
	}
	if _, ok := out.Extra[githubToken]; ok || len(out.Extra) != 4 {
		t.Errorf("extra %v", out.Extra)
	}
	if err := out.Validate(); err != nil {
		t.Error(err)
	}
	again, res2 := New(Options{}).Event(out)
	if res2.Spans != 0 || string(again.Payload) != string(out.Payload) {
		t.Errorf("not idempotent: %s", again.Payload)
	}
	// Extra masked with no payload at all.
	bare := ev(event.KindNote, "")
	bare.Payload = nil
	bare.Extra = map[string]json.RawMessage{"token": json.RawMessage(jsonString(pw))}
	if out, _ := New(Options{}).Event(bare); string(out.Payload) != `{"redacted":1}` {
		t.Errorf("payload %s", out.Payload)
	}
}

// TestMaskedLength is security item 5: K_len next to masked content is the
// masked length, so it cannot give away the secret's length; a truncated
// value keeps the whole original's length.
func TestMaskedLength(t *testing.T) {
	r := New(Options{})
	for _, n := range []int{20, 40, 93} {
		sec := "Ab" + fill(alnum, n-2)
		cmd := "export DB_PASSWORD=" + sec + " && make"
		input, _ := json.Marshal(map[string]string{"command": cmd})
		payload := `{"input":` + string(input) + `,"input_hash":"aa","input_len":` + itoa(len(input)) +
			`,"prompt":` + jsonString("use "+cmd) + `,"prompt_hash":"bb","prompt_len":` + itoa(len("use "+cmd)) +
			`,"output":{"stdout":"ok"},"output_len":15}`
		out, _ := r.Event(ev(event.KindToolPre, payload))
		p := payloadOf(t, out)
		maskedInput, _ := json.Marshal(p["input"])
		if p["input_len"] != float64(len(maskedInput)) {
			t.Errorf("n=%d: input_len %v, masked input %d", n, p["input_len"], len(maskedInput))
		}
		if p["prompt_len"] != float64(len(p["prompt"].(string))) {
			t.Errorf("n=%d: prompt_len %v, masked prompt %d", n, p["prompt_len"], len(p["prompt"].(string)))
		}
		if p["output_len"] != 15.0 {
			t.Errorf("unmasked output_len changed: %v", p["output_len"])
		}
	}
	trunc := `{"text":` + jsonString("x TOKEN="+pw) + `,"text_truncated":true,"text_len":70000}`
	if p := payloadOf(t, mustEvent(t, r, trunc)); p["text_len"] != 70000.0 {
		t.Errorf("truncated K_len changed: %v", p["text_len"])
	}
}

func mustEvent(t *testing.T, r *Redactor, payload string) event.Event {
	t.Helper()
	out, res := r.Event(ev(event.KindNote, payload))
	if res.Failed {
		t.Fatal("failed")
	}
	return out
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// TestCutOnlyWhereCut: the end-of-value leniency applies to a summary and
// to K_truncated values only, and the harness-generated path and id keys
// (cwd, transcript_path, child_id) are not masked.
func TestCutOnlyWhereCut(t *testing.T) {
	r := New(Options{})
	p := payloadOf(t, mustEvent(t, r, `{"summary":"run sk-ant-api0","text":"run sk-ant-api0","prompt":"id AKIA12","prompt_truncated":true}`))
	if p["summary"] != "run "+Mask || p["text"] != "run sk-ant-api0" || p["prompt"] != "id "+Mask {
		t.Errorf("payload %v", p)
	}
	path := "/Users/me/code/sk-learn-experiments-for-thesis"
	p = payloadOf(t, mustEvent(t, r, `{"cwd":`+jsonString(path)+`,"child_id":"sk-learn-experiments-for-thesis","transcript_path":`+jsonString(path+"/s.jsonl")+`}`))
	if p["cwd"] != path || p["child_id"] != "sk-learn-experiments-for-thesis" || p["transcript_path"] != path+"/s.jsonl" || p[event.PayloadRedacted] != nil {
		t.Errorf("exempt key masked: %v", p)
	}
}

// TestChildTypeMasked is F4 (stage 3): child_type carries the subagent_type
// the model writes into an Agent call, so it is masked like any payload
// string, whatever the capture setting (the adapter keeps it with capture
// off); an ordinary sub-agent type is left alone.
func TestChildTypeMasked(t *testing.T) {
	r := New(Options{HashKey: testKey})
	for _, capture := range []string{
		`"prompt":"brief","input":{"subagent":"x"}`,                          // capture on
		`"prompt_hash":"ab","prompt_len":5,"input_hash":"cd","input_len":18`, // capture off
	} {
		p := payloadOf(t, mustEvent(t, r, `{"tool":"Agent","call_id":"toolu_1","child_type":`+jsonString(githubToken)+`,`+capture+`}`))
		if p["child_type"] != Mask || p[event.PayloadRedacted] != 1.0 {
			t.Errorf("child_type not masked: %v", p)
		}
		p = payloadOf(t, mustEvent(t, r, `{"tool":"Agent","call_id":"toolu_1","child_type":"specwave-go-backend",`+capture+`}`))
		if p["child_type"] != "specwave-go-backend" || p[event.PayloadRedacted] != nil {
			t.Errorf("ordinary child_type changed: %v", p)
		}
	}
}

// TestRawKeyIdempotent is F5 (stage 3): an invalid UTF-8 byte in a
// top-level key is kept as written, so a second pass changes nothing; a
// key that masks is re-encoded once and then stays.
func TestRawKeyIdempotent(t *testing.T) {
	r := New(Options{})
	for _, payload := range []string{
		"{\"k\xff\":1,\"text\":" + jsonString("TOKEN="+pw) + "}",
		"{\"k\xff\":" + jsonString("TOKEN="+pw) + "}",
		"{" + jsonString(githubToken+"\xff") + ":1}",
		"{\"k\\ufffd\":1,\"a\xfe\":" + jsonString(githubToken) + "}",
	} {
		in := ev(event.KindNote, "")
		in.Payload = json.RawMessage(payload)
		once, res := r.Event(in)
		if res.Failed {
			t.Fatalf("failed on %q", payload)
		}
		twice, res2 := r.Event(once)
		if res2.Spans != 0 || string(twice.Payload) != string(once.Payload) {
			t.Errorf("not idempotent: %q -> %q -> %q", payload, once.Payload, twice.Payload)
		}
		if strings.Contains(string(once.Payload), pw) || strings.Contains(string(once.Payload), githubToken) {
			t.Errorf("leak: %q", once.Payload)
		}
	}
}

// TestFallbackNeutral is QA E and the security nit: in the fallback, kept
// values and key names that look like secrets are dropped.
func TestFallbackNeutral(t *testing.T) {
	failpoint = func() { panic("injected") }
	defer func() { failpoint = nil }()
	payload := `{"type":"user_prompt","tool":` + jsonString(githubToken) + `,"source":"ghp_x","skill":` + jsonString(awsKeyID) +
		`,"status":"ok",` + jsonString(githubToken) + `:1,"n":2,"weird_hash":"0123abcd"}`
	out, res := New(Options{}).Event(ev(event.KindNote, payload))
	if !res.Failed {
		t.Fatal("not failed")
	}
	got := string(out.Payload)
	for _, s := range []string{githubToken, awsKeyID, "ghp_x"} {
		if strings.Contains(got, s) {
			t.Errorf("fallback kept %q: %s", s, got)
		}
	}
	p := payloadOf(t, out)
	if p["type"] != "user_prompt" || p["status"] != "ok" || p["n"] != 2.0 || p["weird_hash"] != "0123abcd" {
		t.Errorf("neutral values lost: %s", got)
	}
}
