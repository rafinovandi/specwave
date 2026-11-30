package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// prefixToken is a fake token for one prefix of p: the prefix and a few
// more than p.min bytes from the alphanumeric part of p.set, built at run
// time.
func prefixToken(p *provider, pre string) string {
	var alphabet []byte
	for c := 0; c < 256; c++ {
		if p.set[c] && isAlnum(byte(c)) {
			alphabet = append(alphabet, byte(c))
		}
	}
	return pre + fill(string(alphabet), p.min+4)
}

type prefixCase struct {
	rule, pre, tok string
	strong         bool
}

func prefixCases() []prefixCase {
	var out []prefixCase
	for k := range providers {
		p := &providers[k]
		for _, pre := range p.strong {
			out = append(out, prefixCase{p.name, pre, prefixToken(p, pre), true})
		}
		for _, pre := range p.weak {
			out = append(out, prefixCase{p.name, pre, prefixToken(p, pre), false})
		}
	}
	return out
}

// TestTokenAfterEscape is F1 (stage 3, SEC-06): in escaped JSON shown as
// text (the stdout of `cat deploy.json`), a key right after a backslash
// escape masks for every provider prefix, strong or weak, in Text and in
// a tool.post event.
func TestTokenAfterEscape(t *testing.T) {
	r := New(Options{})
	for _, c := range prefixCases() {
		for _, esc := range []string{`\n`, `\t`, `\r`, `\b`, `\f`, `\u000a`, `\u00e9`, `\"`, `\\`} {
			file := `{"note":"first line` + esc + c.tok + `"}`
			if out, n := Text(file); strings.Contains(out, c.tok) || n != 1 {
				t.Errorf("%s %q after %s: %q (%d spans)", c.rule, c.pre, esc, out, n)
			}
			stdout, _ := json.Marshal(map[string]any{"stdout": file + "\n", "stderr": "", "interrupted": false})
			out, res := r.Event(ev(event.KindToolPost, `{"tool":"Bash","call_id":"toolu_1","output":`+string(stdout)+`}`))
			if strings.Contains(string(out.Payload), c.tok) || res.Spans != 1 {
				t.Errorf("%s %q after %s in tool.post: %d spans", c.rule, c.pre, esc, res.Spans)
			}
		}
	}
}

// TestStrongPrefixInWord is F1: a strong prefix masks glued to a letter or
// digit before it, and the glue stays; a weak one does not (design.md
// Decisions: weak prefixes need a word start).
func TestStrongPrefixInWord(t *testing.T) {
	for _, c := range prefixCases() {
		for _, glue := range []string{"0", "x", "Z", "x9"} {
			in := "id " + glue + c.tok + " end"
			got, _ := Text(in)
			want := in
			if c.strong {
				want = "id " + glue + Mask + " end"
			}
			if got != want {
				t.Errorf("%s %q (strong %v) glued after %q:\n got %q\nwant %q", c.rule, c.pre, c.strong, glue, got, want)
			}
			if c.strong {
				if again, n := Text(got); again != got || n != 0 {
					t.Errorf("%s: not idempotent: %q", c.rule, again)
				}
			}
		}
	}
	// Two strong tokens glued, and one glued after an AWS id, in one pass.
	in := "x" + githubToken + "_" + awsKeyID + "y" + gitlabToken
	once, n := Text(in)
	if strings.Contains(once, githubToken) || strings.Contains(once, awsKeyID) || strings.Contains(once, gitlabToken) || n < 2 {
		t.Errorf("glued chain: %q (%d)", once, n)
	}
	if twice, m := Text(once); twice != once || m != 0 {
		t.Errorf("glued chain not idempotent: %q -> %q", once, twice)
	}
}

// TestWeakPrefixInWordStays: the words that make a prefix weak are left
// alone, and so is a strong-looking prefix too short to be a token.
func TestWeakPrefixInWordStays(t *testing.T) {
	for _, s := range []string{
		"git checkout task-proj-migration-to-the-new-api-v2",       // sk- (openai)
		"see task-ant-colony-simulation-results-2026",              // sk-ant- (anthropic, weak form)
		"def disk_test_RunsWithoutErrorsOnLinux(self):",            // sk_test_ (stripe)
		"pnpm_storeDirectoryOverrideFromCI1234 is set",             // npm_ (npm)
		"EURASIANPLATEBOUNDARYZONE2026 survey",                     // ASIA (aws, weak form)
		"MSG.handler.on.connection.close.retry.with.backoff.v2 ok", // SG. (sendgrid)
		"rapidapi0123456789abcdef0123456789abcdef host",            // dapi (databricks)
		"taxai-" + fill(alnum, 60),                                 // xai- (xai)
		"bugsk_" + fill(alnum, 50),                                 // gsk_ (groq)
		"laughs_" + fill(alnum, 10) + " and highs_ok",              // ghs_ too short
		"0eyJ" + fill(b64url, 12) + "." + fill(b64url, 12),         // JWT glued after a digit
		`C:\new\folder and \tab`,                                   // escapes with no token
	} {
		if got, n := Text(s); got != s || n != 0 {
			t.Errorf("Text(%q) = %q, %d; want unchanged", s, got, n)
		}
	}
}

// TestEnvelopeUnchanged is the scenario "Envelope unchanged": only the
// payload and Extra change; every envelope field, including an agent type
// or model that happens to look like a key, is left as it was.
func TestEnvelopeUnchanged(t *testing.T) {
	in := ev(event.KindToolPre, `{"tool":"Bash","input":{"command":`+jsonString("export GITHUB_TOKEN="+githubToken)+`}}`)
	in.HarnessVersion, in.ChangeID, in.RawRef = "2.1.332", "add-secret-redaction", "hook:PreToolUse#0123456789abcdef"
	in.Agent = event.Agent{ID: "a1", Type: githubToken, ParentID: "main", ParentSource: "inferred", Model: "claude-haiku"}
	in.Stage = &event.Stage{ID: "apply", Status: "running"}
	in.Extra = map[string]json.RawMessage{"note": json.RawMessage(jsonString("TOKEN=" + pw))}
	out, res := New(Options{}).Event(in)
	if res.Spans != 2 || strings.Contains(string(out.Payload), githubToken) || strings.Contains(string(out.Extra["note"]), pw) {
		t.Fatalf("payload or Extra not masked: %s %s", out.Payload, out.Extra["note"])
	}
	a, b := in, out
	a.Payload, a.Extra, b.Payload, b.Extra = nil, nil, nil, nil
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Errorf("envelope changed:\n in %s\nout %s", ja, jb)
	}
}
