package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// Stage 5 (loop round 5) regressions. Every secret is built at run time.

// TestMasksAreOpaque_SEC06 is the round 5 mechanism: a mask already in the
// text is opaque and a hard boundary, so a second pass never extends,
// joins, or re-reads one (F16, F17, and the classes of F12, F14, F15).
func TestMasksAreOpaque_SEC06(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		// F16: the URL span and the -u password span met at a mask.
		{"curl -U://&:@ x", "curl -U:[redacted]@ x"},
		// F17: the 1 KiB userinfo bound hid the '@' from the first pass.
		{"://sk-" + strings.Repeat("t", 2247) + ":@", "://[redacted]:@"},
		// A bounded -u read reaches a mask: the user part ends there.
		{"-u " + strings.Repeat("a", 240) + githubToken + ":pw end", "-u " + strings.Repeat("a", 240) + "[redacted]:pw end"},
		// A private key with no END line runs through a mask already there
		// to the end of the text; only the parts outside the mask mask.
		{"-----" + "BEGIN RSA PRIVATE KEY-----\nMIIE" + fill(alnum, 40) + "\n[redacted] tail", "[redacted][redacted][redacted]"}, // round 6: read through the mask to the end
		// A provider key glued to a mask in the input is still masked.
		{"[redacted]" + githubToken + " x", "[redacted][redacted] x"},
		// Values that start at a mask are handled.
		{"TOKEN=[redacted]),", "TOKEN=[redacted]),"},
		{"Authorization: Bearer [redacted]) next", "Authorization: Bearer [redacted]) next"},
		{"curl -u bot:[redacted]x -u q:" + pw, "curl -u bot:[redacted]x -u q:[redacted]"},
	} {
		checkMasked(t, c.in, c.want, "")
	}
	// A name/value holder: the first pass reads the whole name and masks
	// the value; the second reads the name only up to the mask, and the
	// value is already masked.
	in := "- name: /prod/" + githubToken + "/password\n  value: v1"
	checkMasked(t, in, "- name: /prod/[redacted]/password\n  value: [redacted]", githubToken)
}

// TestAuthorizationParamUnterminated_SEC06 is security blocking item 1: an
// auth parameter whose quoted value does not close on its line within
// 1 KiB (cut, unterminated, long, or closed on a later line) masks from
// the parameter to the end of the line.
func TestAuthorizationParamUnterminated_SEC06(t *testing.T) {
	cred := "Mx" + strings.Repeat("9kQ2", 10)
	for _, c := range []struct{ in, want string }{
		{`Authorization: Token token="` + cred, `Authorization: Token [redacted]`},
		{`curl -H 'Authorization: Token token="` + cred, `curl -H 'Authorization: Token [redacted]`},
		{`Authorization: Token token="` + cred + "\nnext line", "Authorization: Token [redacted]\nnext line"},
		{`Authorization: Token token="` + cred[:20] + "\n" + cred[20:] + `"`, "Authorization: Token [redacted]\n" + cred[20:] + `"`},
		{`Authorization: Token token="` + strings.Repeat(cred, 30) + `"`, `Authorization: Token [redacted]`},
		// Escaped JSON: the value closes at the JSON string's quote.
		{`{"s":"Authorization: Token token=\"` + cred + `\n"}`, `{"s":"Authorization: Token token=\"[redacted]"}`},
	} {
		checkMasked(t, c.in, c.want, cred[:20])
	}
}

// TestAuthorizationArgumentQuote_SEC06 is security item 5: when the quote
// after a scheme is the one that opened the argument around the header,
// the credential ends there, whatever its shape.
func TestAuthorizationArgumentQuote_SEC06(t *testing.T) {
	key := "abcDEF_ghiJKL-mnoPQR="
	for _, c := range []struct{ in, want string }{
		{`curl -H "Authorization: ApiKey ` + key + `" -H "Accept: application/json"`, `curl -H "Authorization: ApiKey [redacted]" -H "Accept: application/json"`},
		{`curl -H 'Authorization: ApiKey ` + key + `' -H 'Accept: a'`, `curl -H 'Authorization: ApiKey [redacted]' -H 'Accept: a'`},
		{`{"cmd":"curl -H \"Authorization: ApiKey ` + key + `\" -H \"Accept: a\""}`, `{"cmd":"curl -H \"Authorization: ApiKey [redacted]\" -H \"Accept: a\""}`},
		// A parameter in the other quote character is still a parameter.
		{`curl -H 'Authorization: Token token="` + pw + `"' -H 'Accept: a'`, `curl -H 'Authorization: Token token="[redacted]"' -H 'Accept: a'`},
	} {
		checkMasked(t, c.in, c.want, "mnoPQR")
		toolPreCommand(t, c.in, "ghiJKL-mnoPQR")
	}
}

// TestEqualsFormSemicolon_SEC06 is security item 6: under a secret-like
// name a ';' in a NAME=value ends the value only as a shell separator.
func TestEqualsFormSemicolon_SEC06(t *testing.T) {
	for _, c := range []struct{ in, want, secret string }{
		{"DB_PASSWORD=P@ss;w0rd!9", "DB_PASSWORD=[redacted]", ";w0rd"},
		{"DB_PASSWORD=P@ss;w0rd!9\nLOG_LEVEL=debug\n", "DB_PASSWORD=[redacted]\nLOG_LEVEL=debug\n", ";w0rd"},
		{"DB_PASSWORD=;Rt8vLq2Zx", "DB_PASSWORD=[redacted]", "Rt8vLq2Zx"},
		{"API_TOKEN=a;b;c d", "API_TOKEN=[redacted] d", "a;b"},
		{"export DB_PASSWORD=" + pw + "; make deploy", "export DB_PASSWORD=[redacted]; make deploy", pw},
		{"DB_PASSWORD=" + pw + " && make", "DB_PASSWORD=[redacted] && make", pw},
		{"DB_PASSWORD=" + pw + ";", "DB_PASSWORD=[redacted];", pw},
		{"LOG_LEVEL=a;b", "LOG_LEVEL=a;b", ""},
	} {
		checkMasked(t, c.in, c.want, c.secret)
	}
}

// TestMaskBoundaryReaders_SEC06 checks each layer of the masks-are-opaque
// rule on its own (round 6 form): value readers read through a mask and
// find trims spans to the parts outside masks; the readers with a byte
// bound (valueToMask, nextLines, the URL userinfo scan) stop at one; a
// value is handled only when it is a mask followed by a value stop.
func TestMaskBoundaryReaders_SEC06(t *testing.T) {
	m := Mask
	if _, e, _ := value("ab"+m+"cd", 0, false); e != 4+len(m) {
		t.Errorf("value stopped at a mask: end %d", e)
	}
	if _, e, _ := valueToMask("ab"+m+"cd", 0, false); e != 2 {
		t.Errorf("valueToMask read past a mask: end %d", e)
	}
	if st, e, q := value(`"ab`+m+`cd"`, 0, false); !q || st != 1 || e != 5+len(m) {
		t.Errorf("quoted value stopped at a mask: %d..%d", st, e)
	}
	if st, e, q := valueToMask(`"ab`+m+`cd"`, 0, false); !q || st != 1 || e != 3 {
		t.Errorf("quoted valueToMask read past a mask: %d..%d", st, e)
	}
	if e := restOfValue("a b"+m+" c", 0); e != 5+len(m) {
		t.Errorf("restOfValue stopped at a mask: end %d", e)
	}
	if e := lineEnd("ab"+m+"cd", 0); e != 4+len(m) {
		t.Errorf("lineEnd stopped at a mask: end %d", e)
	}
	if e := nextLines("a\n"+m+"\nb\n", 0); e != 2 {
		t.Errorf("nextLines read past a mask: end %d", e)
	}
	for _, s := range []string{"a" + m + ":@h", m + ":@h", "u:" + m, "Cookie:" + m} {
		if _, _, ok := matchURLCredentials(s, 0, false); ok {
			t.Errorf("URL credentials read across a mask in %q", s)
		}
	}
	got := trimMasks("xx"+m+"yy", []span{{0, 14}})
	if len(got) != 2 || got[0] != (span{0, 2}) || got[1] != (span{12, 14}) {
		t.Errorf("trimMasks = %v, want the parts outside the mask", got)
	}
	if got := trimMasks("xx"+m+"yy", []span{{2, 12}}); len(got) != 0 {
		t.Errorf("trimMasks kept a span that is only a mask: %v", got)
	}
	if got := trimMasks("no mask here", []span{{0, 2}}); len(got) != 1 {
		t.Errorf("trimMasks without a mask: %v", got)
	}
	for _, c := range []struct {
		in         string
		blankStops bool
		want       bool
	}{
		{m, false, true}, {m + "\n", false, true}, {m + "), x", false, true}, {m + `"`, false, true},
		{m + " x", true, true}, {m + " x", false, false}, {m + ";x", true, false}, {m + "x", false, false}, {"x" + m, false, false},
	} {
		if got := handledMask(c.in, 0, c.blankStops); got != c.want {
			t.Errorf("handledMask(%q, %v) = %v, want %v", c.in, c.blankStops, got, c.want)
		}
	}
}

// TestPEMInnerMask_SEC06 is F18 (loop round 6): a key block with a
// [redacted] line inside, with or without its END line, masks everything
// outside that line, in Text and through Event, and stays idempotent.
func TestPEMInnerMask_SEC06(t *testing.T) {
	body1, body2 := fill(alnum+"+/", 64), fill(alnum+"+/", 60)
	begin := "-----" + "BEGIN OPENSSH PRIVATE KEY-----"
	for _, c := range []struct{ in, want string }{
		{begin + "\n" + body1 + "\n[redacted]\n" + body2 + "\n-----END OPENSSH PRIVATE KEY-----\nafter", "[redacted][redacted][redacted]\nafter"},
		{"x " + begin + "\n" + body1 + "\n[redacted]\n" + body2, "x [redacted][redacted][redacted]"},
		{begin + "\n[redacted]\n" + body2 + "\n-----END OPENSSH PRIVATE KEY-----", "[redacted][redacted][redacted]"},
	} {
		checkMasked(t, c.in, c.want, body2[:20])
		if strings.Contains(c.in, body1) {
			if out, _ := Text(c.in); strings.Contains(out, body1[:20]) {
				t.Errorf("key body left: %q", out)
			}
		}
	}
	// Through Event, as the stdout of a Bash tool.post.
	in := begin + "\n" + body1 + "\n[redacted]\n" + body2 + "\n-----END OPENSSH PRIVATE KEY-----\n"
	stdout, _ := json.Marshal(map[string]any{"stdout": in, "stderr": "", "interrupted": false})
	out, res := New(Options{}).Event(ev(event.KindToolPost, `{"tool":"Bash","call_id":"toolu_1","output":`+string(stdout)+`}`))
	enc := string(out.Payload)
	if res.Failed || strings.Contains(enc, body1[:20]) || strings.Contains(enc, body2[:20]) || strings.Contains(enc, "PRIVATE KEY") {
		t.Errorf("key stored: %s", enc)
	}
	again, res2 := New(Options{}).Event(out)
	if res2.Spans != 0 || string(again.Payload) != enc {
		t.Errorf("not idempotent: %s -> %s", enc, again.Payload)
	}
}

// TestPlantedMaskShield_SEC06 is security follow-up 2 (loop round 6): a
// value that starts with a literal [redacted] counts as handled only when
// the mask is the whole value (followed by a value stop); a secret after
// it masks again. The cases that stay shielded are pinned too: they are
// the readers with a byte bound, kept for idempotence (design.md "Masks
// are opaque").
func TestPlantedMaskShield_SEC06(t *testing.T) {
	sec := "Zq7Lp2Vx9Rt4" + fill(alnum, 8)
	for _, c := range []struct{ in, want string }{
		{"password: [redacted] " + sec, "password: [redacted][redacted]"},
		{"password: [redacted]" + sec, "password: [redacted][redacted]"},
		{"Authorization: Bearer [redacted] " + sec, "Authorization: Bearer [redacted][redacted]"},
		{"Authorization: Bearer [redacted]" + sec, "Authorization: Bearer [redacted][redacted]"},
		{"DB_PASSWORD=[redacted];" + sec, "DB_PASSWORD=[redacted][redacted]"},
		{"DB_PASSWORD=[redacted]" + sec, "DB_PASSWORD=[redacted][redacted]"},
		{"Cookie: [redacted]; sid=" + sec, "Cookie: [redacted][redacted]"},
		// Handled: the mask is the whole value.
		{"password: [redacted]\nuser: ann", "password: [redacted]\nuser: ann"},
		{"DB_PASSWORD=[redacted] make", "DB_PASSWORD=[redacted] make"},
		{"Authorization: Bearer [redacted], next", "Authorization: Bearer [redacted], next"},
		// Fuzz finds: a value that ended at '&', swallowed by a URL span.
		{"curl -B://&:@", "curl -B[redacted]@"},
		{"X_TOKEN=a://&:@", "X_TOKEN=[redacted]@"},
		{"Authorization://:&@", "Authorization:[redacted]@"},
	} {
		checkMasked(t, c.in, c.want, sec)
	}
	// Still shielded (bounded readers; see design.md).
	for _, in := range []string{
		"https://user:[redacted]" + sec + "@db.example.com/app",
		"https://[redacted]:" + sec + "@db.example.com/app",
		"curl -u user:[redacted]" + sec + " https://h",
		"db.example.com:5432:app:[redacted]:" + sec,
		"curl -b [redacted]" + sec + " https://h",
		"DB_PASSWORD=[redacted]-" + sec,
		"Authorization: [redacted] " + sec,
	} {
		if out, _ := Text(in); out != in {
			t.Errorf("shield case changed (update design.md): %q -> %q", in, out)
		}
	}
}

// TestPEMMemo_SEC06 is F19 (loop round 6): the END search is shared by
// every BEGIN at or before the END it found, or after a search that found
// none.
func TestPEMMemo_SEC06(t *testing.T) {
	var m pemMemo
	calls := 0
	search := func(at int) func(int) int {
		return func(int) int { calls++; return at }
	}
	if m.next(10, search(500)) != 500 || m.next(40, search(-7)) != 500 || m.next(500, search(-7)) != 500 || calls != 1 {
		t.Errorf("memo not reused: %d searches", calls)
	}
	if m.next(501, search(-1)) != -1 || m.next(900, search(-7)) != -1 || calls != 2 {
		t.Errorf("a search past the END must run again, and none found is reused: %d searches", calls)
	}
	// Many BEGIN lines and no END: masked once, in linear time.
	in := strings.Repeat("-----"+"BEGIN RSA PRIVATE KEY-----[redacted]", 2000)
	if out, n := Text(in); n == 0 || strings.Contains(out, "PRIVATE KEY") {
		t.Errorf("BEGIN lines left: %d spans", n)
	}
}
