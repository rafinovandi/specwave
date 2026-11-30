package redact

import (
	"math"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Secrets in these tests are built at run time from a prefix and filler, so
// no literal in the source has the shape of a real key (repository secret
// scanners stay quiet) and none of them is a live credential.

// fill returns n bytes from the alphabet, deterministic.
func fill(alphabet string, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteByte(alphabet[(i*7+3)%len(alphabet)])
	}
	return b.String()
}

const (
	alnum    = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	upperNum = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	b64url   = alnum + "-_"
)

// Fake secrets, one per rule.
var (
	anthropicKey = "sk-" + "ant-api03-" + fill(b64url, 93) + "AA"
	openaiKey    = "sk-" + "proj-" + fill(b64url, 48)
	githubToken  = "gh" + "p_" + fill(alnum, 36)
	githubPAT    = "github" + "_pat_" + fill(alnum+"_", 82)
	gitlabToken  = "gl" + "pat-" + fill(b64url, 20)
	awsKeyID     = "AK" + "IA" + fill(upperNum, 16)
	googleKey    = "AI" + "za" + fill(b64url, 35)
	slackToken   = "xo" + "xb-" + fill("0123456789", 12) + "-" + fill(alnum, 24)
	stripeKey    = "sk" + "_live_" + fill(alnum, 24)
	npmToken     = "np" + "m_" + fill(alnum, 36)
	hfToken      = "h" + "f_" + fill(alnum, 34)
	jwt          = "ey" + "JhbGciOiJIUzI1NiJ9." + "ey" + "J" + fill(b64url, 40) + "." + fill(b64url, 43)
	pemBody      = fill(alnum+"+/", 64) + "\n" + fill(alnum+"+/", 64) + "\n"
	privateKey   = "-----" + "BEGIN OPENSSH PRIVATE KEY-----\n" + pemBody + "-----END OPENSSH PRIVATE KEY-----"
	bearerTok    = fill(b64url+".", 40)
	envSecret    = fill(alnum, 40)
	urlPassword  = "p4ss" + fill(alnum, 12)
)

// TestRuleTable has one positive and one negative fixture per rule
// (task 2.1, SEC-06). want is the masked text; a negative wants the input
// unchanged.
func TestRuleTable(t *testing.T) {
	tests := []struct {
		rule string
		in   string
		want string
	}{
		{"anthropic", "export ANTHROPIC=" + anthropicKey + " && run", "export ANTHROPIC=[redacted] && run"},
		{"anthropic", "the sk-ant-docs page", "the sk-ant-docs page"},
		{"openai", "key " + openaiKey + ".", "key [redacted]."},
		{"openai", "risk-" + fill(alnum, 30), "risk-" + fill(alnum, 30)},
		{"openai", "sk-short ok", "sk-short ok"},
		{"github", "gh auth login " + githubToken + "\n", "gh auth login [redacted]\n"},
		{"github", "ghp_tooshort ok", "ghp_tooshort ok"},
		{"github-fine-grained", "T=" + githubPAT + "\n", "T=[redacted]\n"},
		{"github-fine-grained", "github_pat_x ok", "github_pat_x ok"},
		{"gitlab", "glab auth " + gitlabToken, "glab auth [redacted]"},
		{"gitlab", "glpat-abc ok", "glpat-abc ok"},
		{"aws-access-key", "id " + awsKeyID + " ok", "id [redacted] ok"},
		{"aws-access-key", "AKIAshort ok", "AKIAshort ok"},
		{"google-api-key", "?k=" + googleKey, "?k=[redacted]"},
		{"google-api-key", "AIzaShort ok", "AIzaShort ok"},
		{"slack", "post " + slackToken + " now", "post [redacted] now"},
		{"slack", "xoxb-1 ok", "xoxb-1 ok"},
		{"stripe", "(" + stripeKey + ")", "([redacted])"},
		{"stripe", "sk_live_x ok", "sk_live_x ok"},
		{"npm", "//registry/:_x=" + npmToken, "//registry/:_x=[redacted]"},
		{"npm", "npm_config_cache=/tmp", "npm_config_cache=/tmp"},
		{"huggingface", "login " + hfToken, "login [redacted]"},
		{"huggingface", "hf_hub_download", "hf_hub_download"},
		{"jwt", "cookie-less " + jwt + " end", "cookie-less [redacted] end"},
		{"jwt", "eyJhbGci ok", "eyJhbGci ok"},
		{"private-key-block", "before\n" + privateKey + "\nafter", "before\n[redacted]\nafter"},
		{"private-key-block", "-----" + "BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----", "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----"},
		{"bearer-token", "curl -H 'Authorization: Bearer " + bearerTok + "' x", "curl -H 'Authorization: Bearer [redacted]' x"},
		{"bearer-token", "the bearer of news", "the bearer of news"},
		{"url-credentials", "git clone https://bot:" + urlPassword + "@example.com/r.git", "git clone https://[redacted]@example.com/r.git"},
		{"url-credentials", "ssh://git@example.com/r.git and https://example.com:8443/x", "ssh://git@example.com/r.git and https://example.com:8443/x"},
		{"secret-assignment", "OPENAI_ORG=x DB_PASSWORD=" + envSecret + " make", "OPENAI_ORG=x DB_PASSWORD=[redacted] make"},
		{"secret-assignment", "max_tokens=4096 author=ann monkey=1 keys=3", "max_tokens=4096 author=ann monkey=1 keys=3"},
		{"anthropic", "short " + "sk-" + "ant-" + fill(b64url, 12) + " key", "short [redacted] key"}, // only the anthropic row matches: 16 bytes after sk- is below openai's 20
		{"pypi", "twine upload -p " + "pypi-" + "AgEI" + fill(b64url, 60) + " dist", "twine upload -p [redacted] dist"},
		{"pypi", "pip install pypi-AgEIshort ok", "pip install pypi-AgEIshort ok"},
		{"docker-hub", "echo " + "dckr" + "_pat_" + fill(b64url, 27) + " |", "echo [redacted] |"},
		{"docker-hub", "dckr_pat_x ok", "dckr_pat_x ok"},
		{"sendgrid", "key " + "S" + "G." + fill(b64url, 22) + "." + fill(b64url, 43) + " end", "key [redacted] end"},
		{"sendgrid", "SG.short.x ok", "SG.short.x ok"},
		{"digitalocean", "doctl auth init -t " + "dop" + "_v1_" + fill("0123456789abcdef", 64), "doctl auth init -t [redacted]"},
		{"digitalocean", "dop_v1_abc ok", "dop_v1_abc ok"},
		{"shopify", "X-Shopify-Access: " + "shp" + "at_" + fill("0123456789abcdef", 32) + " ok", "X-Shopify-Access: [redacted] ok"},
		{"shopify", "shpat_x ok", "shpat_x ok"},
		{"groq", "GROQ=" + "gs" + "k_" + fill(alnum, 52), "GROQ=[redacted]"},
		{"groq", "gsk_short ok", "gsk_short ok"},
		{"xai", "k " + "xa" + "i-" + fill(alnum, 80) + " ok", "k [redacted] ok"},
		{"xai", "pip install xai-sdk ok", "pip install xai-sdk ok"},
		{"grafana", "t " + "gl" + "sa_" + fill(alnum, 32) + "_" + fill("0123456789abcdef", 8), "t [redacted]"},
		{"grafana", "glsa_x ok", "glsa_x ok"},
		{"vault", "vault login " + "hv" + "s." + fill(alnum, 90), "vault login [redacted]"},
		{"vault", "hvs.x ok", "hvs.x ok"},
		{"databricks", "DATABRICKS=" + "da" + "pi" + fill("0123456789abcdef", 32), "DATABRICKS=[redacted]"},
		{"databricks", "dapixel ok", "dapixel ok"},
		{"slack-webhook", "curl -X POST https://" + "hooks.slack.com/services/T0" + fill(alnum, 8) + "/B0" + fill(alnum, 8) + "/" + fill(alnum, 24) + " -d x", "curl -X POST https://hooks.slack.com/services/[redacted] -d x"},
		{"slack-webhook", "see https://hooks.slack.com/services/ for docs", "see https://hooks.slack.com/services/ for docs"},
		{"telegram-bot-token", "https://api.telegram.org/bot" + "123456789:" + "AA" + fill(b64url, 33) + "/getMe", "https://api.telegram.org/bot[redacted]/getMe"},
		{"telegram-bot-token", "at 10:30:45 and 2026-11-30T10:00:00Z", "at 10:30:45 and 2026-11-30T10:00:00Z"},
		{"name-value-pair", "env:\n- name: DB_PASSWORD\n  value: " + envSecret + "\n- name: LOG\n  value: debug", "env:\n- name: DB_PASSWORD\n  value: [redacted]\n- name: LOG\n  value: debug"},
		{"name-value-pair", "- name: LOG_LEVEL\n  value: debug", "- name: LOG_LEVEL\n  value: debug"},
		{"password-flag", "mysql -u root -p" + envSecret + " app", "mysql -u root -p[redacted] app"},
		{"password-flag", "grep -p pattern -u root file", "grep -p pattern -u root file"},
		{"pgpass-line", "db.internal:5432:app:bot:" + envSecret + "\n", "db.internal:5432:app:bot:[redacted]\n"},
		{"pgpass-line", "at 2026-11-30 10:00:00:123 a:b:c:d:e", "at 2026-11-30 10:00:00:123 a:b:c:d:e"},
	}
	covered := map[string]int{}
	for _, tt := range tests {
		t.Run(tt.rule, func(t *testing.T) {
			got, n := Text(tt.in)
			if got != tt.want {
				t.Errorf("Text(%q)\n got %q\nwant %q", tt.in, got, tt.want)
			}
			if (n > 0) != (tt.in != tt.want) {
				t.Errorf("count %d for %q", n, tt.in)
			}
		})
		if tt.in != tt.want {
			covered[tt.rule] |= 1
		} else {
			covered[tt.rule] |= 2
		}
	}
	for _, name := range Rules() {
		if covered[name] != 3 {
			t.Errorf("rule %q needs a positive and a negative fixture (have %b)", name, covered[name])
		}
	}
}

// TestAssignmentForms covers the shapes of the secret-assignment rule.
func TestAssignmentForms(t *testing.T) {
	v := envSecret
	tests := []struct{ name, in, want string }{
		{"env", "GITHUB_TOKEN=" + v, "GITHUB_TOKEN=[redacted]"},
		{"export quoted", `export API_KEY="` + v + `"`, `export API_KEY="[redacted]"`},
		{"single quoted", "SECRET='" + v + "' cmd", "SECRET='[redacted]' cmd"},
		{"yaml", "password: " + v + "\nuser: ann", "password: [redacted]\nuser: ann"},
		{"json text", `{"client_secret": "` + v + `", "id": 1}`, `{"client_secret": "[redacted]", "id": 1}`},
		{"escaped json", `curl -d "{\"password\":\"` + v + `\"}"`, `curl -d "{\"password\":\"[redacted]\"}"`},
		{"flag equals", "tool --api-key=" + v + " run", "tool --api-key=[redacted] run"},
		{"flag space", "tool --token " + v + " run", "tool --token [redacted] run"},
		{"header", "X-Api-Key: " + v, "X-Api-Key: [redacted]"},
		{"authorization basic", "Authorization: Basic " + v, "Authorization: Basic [redacted]"},
		{"authorization bare", "authorization=" + v, "authorization=[redacted]"},
		{"cookie to end of line", "Cookie: session=" + v + "; theme=dark\nnext", "Cookie: [redacted]\nnext"},
		{"query", "https://h/x?access_token=" + v + "&a=1", "https://h/x?access_token=[redacted]&a=1"},
		{"dotted", "db.password=" + v, "db.password=[redacted]"},
		{"empty value", "TOKEN=\nnext", "TOKEN=\nnext"},
		{"empty quotes", `TOKEN=""`, `TOKEN=""`},
		{"no separator", "the token is fine", "the token is fine"},
		{"flag without value", "--token\n", "--token\n"},
		{"comparison", `if password == "` + v + `"`, `if password == "[redacted]"`},
		{"name too long", strings.Repeat("a", 300) + "_TOKEN=" + v, strings.Repeat("a", 300) + "_TOKEN=" + v},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, _ := Text(tt.in); got != tt.want {
				t.Errorf("Text(%q)\n got %q\nwant %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestCutContent: a token cut by the producer's content cap still masks
// (over-masking is preferred to leaking a prefix).
func TestCutContent(t *testing.T) {
	tests := []struct {
		name, in, want string
		always         bool // also masked in uncut text
	}{
		{"url creds cut before @", "git clone https://bot:" + urlPassword, "git clone https://[redacted]", true},
		{"url creds cut encoded", "u=https%3A%2F%2Fbot%3A" + urlPassword, "u=https%3A%2F%2F[redacted]", true},
		{"url host:port at end stays", "see https://example.com:8443", "see https://example.com:8443", true},
		{"provider at end", "run sk-ant-api0", "run [redacted]", false},
		{"aws at end", "id AKIA12", "id [redacted]", false},
		{"private key no END", "x\n-----" + "BEGIN RSA PRIVATE KEY-----\nMIIEow", "x\n[redacted]", true},
		{"private key END cut", "-----" + "BEGIN EC PRIVATE KEY-----\nAAA\n-----END EC PRIV", "[redacted]", true},
		{"jwt one segment", "t " + "eyJ" + fill(b64url, 12), "t [redacted]", false},
		{"jwt cut after dot", "t " + "eyJ" + fill(b64url, 12) + ".", "t [redacted]", false},
		{"jwt cut in second", "t " + "eyJ" + fill(b64url, 12) + ".eyJ", "t [redacted]", false},
		{"bearer at end", "Bearer abc", "Bearer [redacted]", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, _ := mask(tt.in, true); got != tt.want {
				t.Errorf("mask(%q, cut)\n got %q\nwant %q", tt.in, got, tt.want)
			}
			if got, _ := Text(tt.in); got != tt.in && !tt.always {
				t.Errorf("Text(%q) masked a cut-only shape in uncut text: %q", tt.in, got)
			}
		})
	}
}

// TestNoFalseMatch: ordinary agent text is left alone.
func TestNoFalseMatch(t *testing.T) {
	for _, s := range []string{
		"",
		"ok",
		"go test -race ./internal/redact",
		"01JDQZ8Y7C4XKQ2M5N6P7R8S9T and 00000000-0000-4000-8000-000000000001",
		"3f2a9c1e5b7d4a6f8e0c2b4d6f8a0c2e4b6d8f0a2c4e6b8d0f2a4c6e8b0d2f4a",
		"/workspace/project/.claude/projects/-workspace-project/s.jsonl",
		"tokens used: 1200, keyboard shortcuts, the author wrote",
		"https://example.com/path?q=1#frag",
		"Bearer",
		"-----" + "BEGIN PUBLIC KEY-----\nMIIB\n-----END PUBLIC KEY-----",
	} {
		if got, n := Text(s); got != s || n != 0 {
			t.Errorf("Text(%q) = %q, %d; want unchanged", s, got, n)
		}
	}
}

// TestMaskedCount: the count is the number of merged spans and the output
// never names the rule or the secret's length (task 2.2).
func TestMaskedCount(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want int
	}{
		{"two secrets in one brief", "use " + anthropicKey + " and " + githubToken, 2},
		{"overlapping rules count once", "ANTHROPIC_API_KEY=" + anthropicKey, 1},
		{"authorization and bearer count once", "Authorization: Bearer " + bearerTok, 1},
		{"three", awsKeyID + " " + npmToken + " " + hfToken, 3},
		{"none", "nothing here", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, n := Text(tt.in)
			if n != tt.want {
				t.Errorf("count = %d, want %d (%q)", n, tt.want, got)
			}
			if strings.Count(got, Mask) != tt.want {
				t.Errorf("%q has %d masks, want %d", got, strings.Count(got, Mask), tt.want)
			}
			for _, name := range Rules() {
				if tt.want > 0 && strings.Contains(got, name) && !strings.Contains(tt.in, name) {
					t.Errorf("output names rule %q: %q", name, got)
				}
			}
		})
	}
	// Different secret lengths give the same mask.
	a, _ := Text("k=" + "sk-" + fill(b64url, 20))
	b, _ := Text("k=" + "sk-" + fill(b64url, 200))
	if a != b {
		t.Errorf("mask depends on secret length: %q vs %q", a, b)
	}
}

// hostileShapes are repeated inputs aimed at each rule's worst case; tail
// follows the repetition.
var hostileShapes = []struct{ name, unit, tail string }{
	{"name runs", "token", ""},
	{"provider prefix", "sk-", ""},
	{"provider short", "sk-aaaaaaaaaaaaaaaaaaa ", ""},
	{"aws chain", "AKIA" + "AAAAAAAAAAAAAAAA", ""},
	{"private key BEGIN", "-----" + "BEGIN RSA PRIVATE KEY-----", ""},
	{"private key label", "-----" + "BEGIN " + strings.Repeat("A", 79), ""},
	{"url", "://a:b", ""},
	{"url long userinfo", "://" + strings.Repeat("a", 1000), ""},
	{"url encoded", "%3a%2f%2fa%3ab", ""},
	{"bearer", "bearer ", ""},
	{"bearer short", "bearer aaaaaaa ", ""},
	{"jwt dots", "eyJ.", ""},
	{"jwt underscore then .b", "eyJ_", ".b "},
	{"jwt long first short second", "eyJ" + "aaaaaaaaaa" + "-", ".b "},
	{"jwt dash", "eyJ-", " "},
	{"assignment", "x_token=", ""},
	{"assignment quoted", "x_token=\"", ""},
	{"authorization", "Authorization: Basic ", ""},
	{"cookie", "Cookie: a\n", ""},
	{"escaped json name", `\"api_key\":\"`, ""},
	{"flags in context", "mysql -p -u -b ", ""},
	{"netrc", "machine login password ", ""},
	{"yaml holder", "- name: password\n", ""},
	{"pgpass", "a:1:b:c:", ""},
	{"telegram", "123456789:", ""},
	{"slack webhook", "hooks.slack.com/services/", ""},
	{"percent", "%3D", ""},
	{"zero width", "sk-\u200b", ""},
	// Stage 3 F1: escapes before a word, and strong prefixes inside runs.
	{"escape then weak prefix", `\nsk-`, ""},
	{"unicode escape", `\u000a`, ""},
	{"escape letters", `\n\t\b`, ""},
	{"glued strong prefix", "0ghp_", ""},
	{"glued strong prefix short", "0ghp_aaaaaaaaaaaaaaaaaaa ", ""},
	{"AKIA in a long run", "xAKIA" + strings.Repeat("A", 15) + "x", ""},
	{"AKIA run no tail", "xAKIAx", ""},
	// Stage 5 (loop round 2) S3, F8: a rejected holder or -u value read to
	// the end and again from the next name; F9: one run, many matches.
	{"holder name=", "name=", ""},
	{"holder Name:", "Name:", ""},
	{"holder key=", "key=", ""},
	{"holder header_name=", "header_name=", ""},
	{"flag -u=", "-u=", ""},
	{"flag --user=", "--user=", ""},
	{"holder Key:", "Key:", ""},
	{"holder _KEY=", "_KEY=", ""},
	{"holder _KEY:", "_KEY:", ""},
	{"holder _KEY%3A", "_KEY%3A", ""},
	{"holder then secret Key:secret", "Key:secret", ""},
	{"holder name%3D=", "name%3D=", ""},
	{"holder =name", "=name", ""},
	{"flag }-u", "}-u", ""},
	{"AKIA matches in one run", "AKIA" + strings.Repeat("A", 16) + "x", ""},
	// The new round 2 paths.
	{"csi", "\x1b[1;", ""},
	{"csi then weak prefix", "\x1b[1msk-", ""},
	{"authorization unknown scheme", "Authorization: ApiKey ", ""},
	{"colon value with blanks", "password: a ", ""},
	{"literal url percent", "://a%40b:", ""},
	// Stage 5 loop round 3 (F10, security finding 1): an unquoted colon
	// value read to the next blank and then cut (backslash escapes are
	// literal here, as in escaped JSON shown as text).
	{"colon value escape", `password:\n`, ""},
	{"colon value x escape", `password:x\n`, ""},
	{"escape then colon url", `\npassword://`, ""},
	{"dotted auth colon", `.auth:\n`, ""},
	{"passwd then api_key", `\npasswd:api_key`, ""},
	{"api_key url then curl", `api_key://curl\n`, ""},
	{"url escape flag", `://\n--password`, ""},
	{"url escape bracket auth", `://\n]auth`, ""},
	{"header CRLF escape", `X-Api-Key:abc\r\n`, ""},
	{"colon value tab escape", `db_password:abc\t`, ""},
	{"colon mask escape", `password:[redacted]\n`, ""},
	{"secretKey url backslashes", `secretKey://\\`, ""},
	{"SECRET_KEY url backslashes", `SECRET_KEY://\\`, ""},
	{"SECRET_KEY backslashes url", `SECRET_KEY\\://`, ""},
	{"secretKey url user backslashes", `secretKey://u:\\`, ""},
	// The other round 3 paths.
	{"authorization quoted credential", `Authorization: Bearer "`, ""},
	{"authorization auth parameter", `Authorization: Token token="`, ""},
	{"authorization escaped quote", `Authorization: ApiKey \"`, ""},
	{"curl -u key colon", "-u k: ", ""},
	{"pgpass with mask", "a:1:[redacted]:u:", ""},
	{"escaped csi", `\u001b[1msk-`, ""},
	{"colon value bracket", "password: a]", ""},
	// Stage 5 loop round 4: base64 padding before a quote, a mask before a
	// stop, and closers inside a value.
	{"authorization padding double quote", `Authorization: Basic ab=" `, ""},
	{"authorization padding single quote", `Authorization: Basic ab=' `, ""},
	{"authorization param unclosed", `Authorization: Token token="x`, ""},
	{"authorization mask stop", "Authorization:[redacted]) ", ""},
	{"closer inside value", "password: a;", ""},
	{"closer then blank", "password: a, ", ""},
	// Stage 5 loop round 5 F15: a value read up to a mask and rejected.
	{"comma secret key mask", "),SECRET_KEY=[redacted]", ""},
	{"authorization mask closers", "Authorization:[redacted]),]", ""},
	{"brace authorization mask", "}Authorization:[redacted],", ""},
	{"secret key mask commas", "SECRET_KEY=[redacted],,", ""},
	{"token mask closers", "token=[redacted]),", ""},
	{"mask escape secret key", `[redacted]\nSECRET_KEY=`, ""},
	{"commas secret key mask", ",,SECRET_KEY=[redacted]", ""},
	{"backslashes secret key mask", `\\SECRET_KEY=[redacted]`, ""},
	{"secret key mask escape", `SECRET_KEY=[redacted]\n`, ""},
	{"mask paren escape authorization", `[redacted])\nAuthorization:`, ""},
	{"escape oauth_token mask", `\noauth_token=[redacted]`, ""},
	{"api_key then password colon", "aapi_key:  password: ", ""},
	{"escaped quote token scheme", `\'token: Token "`, ""},
	// The other round 5 paths.
	{"authorization param cut", `Authorization: Token token="x`, ""},
	{"authorization argument quote", `-H "Authorization: ApiKey a=" `, ""},
	{"equals semicolon", "DB_PASSWORD=a;", ""},
	{"url mask", "://a[redacted]:@", ""},
	{"flag u mask", "-u a:[redacted]", ""},
	// Stage 5 loop round 6 F19 (QA round 5 hunts E and G, decoded from
	// r5-hunt-units.txt): BEGIN lines with masks around them, and others.
	{"r5 hunt unit 1", "Aapi_key: ", ""},
	{"r5 hunt unit 2", "[redactedtoken: oauth_token=", ""},
	{"r5 hunt unit 3", "\x09; )oauth_token=", ""},
	{"r5 hunt unit 4", "'api_key: ", ""},
	{"r5 hunt unit 5", "token=),password:'", ""},
	{"r5 hunt unit 6", "\\n\\' token=", ""},
	{"r5 hunt unit 7", ";A", ""},
	{"r5 hunt unit 8", "\\'Qz7password:OAuth ", ""},
	{"r5 hunt unit 9", "[redacted][redactedpassword: \\\"", ""},
	{"r5 hunt unit 10", "password:secret: name: ", ""},
	{"r5 hunt unit 11", ",\x0atoken=", ""},
	{"r5 hunt unit 12", "\"SECRET_KEY=[redacted", ""},
	{"r5 hunt unit 13", "api_key: ),)", ""},
	{"r5 hunt unit 14", "\x09} \x09\x09", ""},
	{"r5 hunt unit 15", "}", ""},
	{"r5 hunt unit 16", "-H-----BEGIN RSA PRIVATE KEY-----[redacted]==", ""},
	{"r5 hunt unit 17", "ApiKey DB_PASSWORD=", ""},
	{"r5 hunt unit 18", "-----BEGIN RSA PRIVATE KEY-----[redacted]\\\\\\n", ""},
	{"r5 hunt unit 19", "-----BEGIN RSA PRIVATE KEY-----\"-----BEGIN RSA PRIVATE KEY-----[redacted]", ""},
	{"r5 hunt unit 20", "-----BEGIN RSA PRIVATE KEY-----,][redacted]", ""},
	{"r5 hunt unit 21", "password: AKIAAAAAAAAAAAAAAAAA[redacted]-----BEGIN RSA PRIVATE KEY-----", ""},
	{"r5 hunt unit 22", "a;b[redacted]-----BEGIN RSA PRIVATE KEY-----sk-", ""},
	{"r5 hunt unit 23", "token=-----BEGIN RSA PRIVATE KEY-----[redacted]", ""},
	{"r5 hunt unit 24", "[redacted]Authorization: -----BEGIN RSA PRIVATE KEY-----", ""},
	{"r5 hunt unit 25", "-----BEGIN RSA PRIVATE KEY-----[redacted]-----BEGIN  ", ""},
	{"r5 hunt unit 26", "\x0a\\\"[redacted]-----BEGIN RSA PRIVATE KEY-----", ""},
	{"r5 hunt unit 27", "[redacted]-----BEGIN RSA PRIVATE KEY-----u:ApiKey ", ""},
	{"r5 hunt unit 28", "=:[redacted]-----BEGIN RSA PRIVATE KEY-----", ""},
	{"r5 hunt unit 29", "-----BEGIN RSA PRIVATE KEY-----SECRET_KEY=sk-[redacted]", ""},
	{"r5 hunt unit 30", " -H \"-----BEGIN RSA PRIVATE KEY-----[redacted]", ""},
	{"r5 hunt unit 31", "[redacted]AKIAAAAAAAAAAAAAAAAA-----BEGIN RSA PRIVATE KEY-----", ""},
	{"r5 hunt unit 32", "[redacted]-----BEGIN RSA PRIVATE KEY-----", ""},
	{"r5 hunt unit 33", "-----BEGIN RSA PRIVATE KEY-----Basic [redacted]x", ""},
	{"r5 hunt unit 34", "token=,[redacted]-----BEGIN RSA PRIVATE KEY-----", ""},
	{"r5 hunt unit 35", "[redacted]-----BEGIN RSA PRIVATE KEY-----", ""},
	{"r5 hunt unit 36", "[redacted]-----BEGIN RSA PRIVATE KEY-----}", ""},
	{"r5 hunt unit 37", "[redacted]-----BEGIN RSA PRIVATE KEY----- -H \"A", ""},
	{"r5 hunt unit 38", "-----BEGIN RSA PRIVATE KEY-----A][redacted]", ""},
	{"r5 hunt unit 39", "SECRET_KEY=-----BEGIN RSA PRIVATE KEY-----[redacted]", ""},
	{"r5 hunt unit 40", "[redacted]-----BEGIN RSA PRIVATE KEY-----;", ""},
	// Security round 5: BEGIN lines with a mask, a body, or a bad END label.
	{"pem begin mask", "-----" + "BEGIN RSA PRIVATE KEY-----" + "[redacted]", ""},
	{"pem begin mask body", "-----" + "BEGIN RSA PRIVATE KEY-----" + "\n[redacted]\nMIIEow", ""},
	{"pem begin mask bad end label", "-----" + "BEGIN RSA PRIVATE KEY-----" + "\n[redacted]\n-----END RSA PRIVATE KEY\n", ""},
	{"pem begin then end", "-----" + "BEGIN RSA PRIVATE KEY-----" + "\nMIIE\n-----END RSA PRIVATE KEY-----", ""},
}

// Linear-time checks compare cost(4n) with cost(n): linear work gives about
// 4, quadratic 16. linearStrict is the bound for local runs without -race;
// linearTolerant applies under -race or on CI (shared runners), where cache
// pressure from other jobs lifts linear shapes to 7-8 even on the minimum of
// many rounds (measured with busy loops on every core and GOMAXPROCS=2) and
// one CI run gave 10.2 (PR #19). Quadratic growth still fails both.
const (
	linearStrict   = 8
	linearTolerant = 12
)

// strictTiming reports whether the linear-time checks use linearStrict and
// the short measurement: only without -race and outside CI, the same rule as
// internal/store and cmd/specwave.
func strictTiming() bool { return !raceEnabled && os.Getenv("CI") == "" }

// linearLimit is the cost(4n)/cost(n) bound for this run.
func linearLimit() float64 {
	if strictTiming() {
		return linearStrict
	}
	return linearTolerant
}

// timed runs f once after a GC, so it does not pay for earlier garbage.
func timed(f func()) time.Duration {
	runtime.GC()
	st := time.Now()
	f()
	return time.Since(st)
}

// linearRatio is cost(large)/cost(small), each the minimum over alternating
// rounds. Noise only adds time, so the minimum removes a scheduler stall
// without hiding superlinear growth: a quadratic large input is slow in
// every round. Alternating keeps a burst of noise from landing on all the
// timings of one side. It measures at least 5 rounds and goes on, while the
// ratio is at or over limit, up to 10 rounds (strict) or 30 (CI, -race).
func linearRatio(small, large func()) float64 {
	limit, maxRounds := linearLimit(), 10
	if !strictTiming() {
		maxRounds = 30
	}
	a, b := time.Duration(math.MaxInt64), time.Duration(math.MaxInt64)
	var r float64
	for i := 0; i < maxRounds; i++ {
		a = min(a, timed(small))
		b = min(b, timed(large))
		if r = float64(b) / float64(max(a, time.Microsecond)); i >= 4 && r < limit {
			break
		}
	}
	return r
}

// TestHostileInputLinear: for every rule's hostile shape, masking 4n bytes
// costs less than 8 times masking n bytes (12 under -race or on CI;
// quadratic would be 16 times). A ratio of minimums, not an absolute bound,
// so it holds under -race, coverage, and a loaded machine (security review
// item 1, QA B).
func TestHostileInputLinear(t *testing.T) {
	const n = 64 << 10
	for _, h := range hostileShapes {
		small := strings.Repeat(h.unit, n/len(h.unit)) + h.tail
		large := strings.Repeat(h.unit, 4*n/len(h.unit)) + h.tail
		r := linearRatio(func() { mask(small, true) }, func() { mask(large, true) })
		if limit := linearLimit(); r >= limit {
			t.Errorf("%s: cost(4n)/cost(n) = %.1f, want < %g (strict=%v)", h.name, r, limit, strictTiming())
		}
	}
}

// hostileEvents are payload shapes aimed at the JSON walker's worst case:
// k repeated members, built by the function.
var hostileEvents = []struct {
	name  string
	build func(k int) string
}{
	{"pairs per object, name after value", func(k int) string {
		var b strings.Builder
		b.WriteString(`{"raw":[`)
		for i := 0; i < k; i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(`{"value":"v","x":{"kty":"a","d":"q"},"name":"password"}`)
		}
		b.WriteString(`],"deep":` + strings.Repeat(`{"value":"v","a":`, maxRetroDepth) + `{"name":"token","value":1}` + strings.Repeat(`,"name":"password"}`, maxRetroDepth) + `}`)
		return b.String()
	}},
	// Stage 3 F2: many deferred members in one object, completed by its
	// last member.
	{"many values before a secret name", func(k int) string {
		return `{"input":{` + strings.Repeat(`"value":"v",`, k) + `"name":"password"}}`
	}},
	{"many number values before a secret name", func(k int) string {
		return `{"input":{` + strings.Repeat(`"value":1,`, k) + `"name":"DB_PASSWORD"}}`
	}},
	{"many JWK d members before kty", func(k int) string {
		return `{"raw":{` + strings.Repeat(`"d":"q",`, k) + `"kty":"RSA"}}`
	}},
	{"many JWK members before kty, nested", func(k int) string {
		return `{"raw":{"keys":[{` + strings.Repeat(`"p":"q","dq":{"a":"b"},`, k) + `"kty":"RSA"}]}}`
	}},
}

// TestHostileEventLinear: the JSON walker, including name/value pairs and
// JWKs whose deciding member comes after the values, stays linear: cost(4n)
// / cost(n) < 8 (12 under -race or on CI; quadratic would be 16), and every
// deferred value masks.
func TestHostileEventLinear(t *testing.T) {
	r := New(Options{})
	for _, h := range hostileEvents {
		t.Run(h.name, func(t *testing.T) {
			small, large := ev(event.KindNote, h.build(1000)), ev(event.KindNote, h.build(4000))
			q := linearRatio(func() { r.Event(small) }, func() { r.Event(large) })
			if limit := linearLimit(); q >= limit {
				t.Errorf("event cost(4n)/cost(n) = %.1f, want < %g (strict=%v)", q, limit, strictTiming())
			}
			out, res := r.Event(large)
			if res.Failed || res.Spans < 4000 || out.Validate() != nil {
				t.Fatalf("failed %v, spans %d, valid %v", res.Failed, res.Spans, out.Validate())
			}
			for _, left := range []string{`"value":"v"`, `"value":1`, `"d":"q"`, `"p":"q"`, `"dq":{`} {
				if strings.Contains(string(out.Payload), left) {
					t.Errorf("deferred member %s not masked", left)
				}
			}
			if again, res2 := r.Event(out); res2.Spans != 0 || string(again.Payload) != string(out.Payload) {
				t.Error("not idempotent")
			}
		})
	}
}

// TestRetroMaskExact: values completed later are masked in place and the
// bytes around them are kept.
func TestRetroMaskExact(t *testing.T) {
	r := New(Options{})
	for _, c := range []struct{ in, want string }{
		{`{"input":{"value":"a","value":2,"value":"","value":null,"value":{"x":1},"name":"password","n":3}}`,
			`{"input":{"value":"[redacted]","value":"[redacted]","value":"","value":null,"value":"[redacted]","name":"password","n":3},"redacted":3}`},
		{`{"raw":{"d":"a", "n":"e" ,"p":"b","kty":"RSA","q":"c"}}`,
			`{"raw":{"d":"[redacted]", "n":"e" ,"p":"[redacted]","kty":"RSA","q":"[redacted]"},"redacted":3}`},
		{`{"raw":{"value":"a","name":"LOG_LEVEL"}}`, `{"raw":{"value":"a","name":"LOG_LEVEL"}}`},
	} {
		out, res := r.Event(ev(event.KindNote, c.in))
		if res.Failed || string(out.Payload) != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.in, out.Payload, c.want)
		}
	}
}
