package redact

import (
	"bytes"
	"strings"
)

// The pattern table (ARCHITECTURE §11, ADR-038). Every rule is a literal
// anchor plus a small hand-written reader, so one pass over the text finds
// every match in linear time (design.md: Go regexp needs one NFA pass per
// pattern, which cost more than the 5 ms budget on 1 MiB). Each rule has a
// positive and a negative fixture in rules_test.go (TestRuleTable), and
// each hostile repeated shape is checked for linear cost
// (TestHostileInputLinear).

// charset is a byte class for token runs.
type charset *[256]bool

func newSet(pred func(c byte) bool) charset {
	var t [256]bool
	for i := range t {
		t[i] = pred(byte(i))
	}
	return &t
}

// Character sets for token runs.
var (
	setAlnum    = newSet(isAlnum)                                                                         // A-Z a-z 0-9
	setToken    = newSet(func(c byte) bool { return isAlnum(c) || c == '_' || c == '-' })                 // alnum _ -
	setTokenDot = newSet(func(c byte) bool { return isAlnum(c) || c == '_' || c == '-' || c == '.' })     // alnum _ - .
	setUpperNum = newSet(func(c byte) bool { return c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' })       // A-Z 0-9
	setHex      = newSet(isHex)                                                                           // 0-9 a-f A-F
	setSlack    = newSet(func(c byte) bool { return isAlnum(c) || c == '-' })                             // alnum -
	setPath     = newSet(func(c byte) bool { return isAlnum(c) || c == '/' || c == '_' || c == '-' })     // URL path
	setBearer   = newSet(func(c byte) bool { return isAlnum(c) || strings.IndexByte("-._~+/=", c) >= 0 }) // RFC 6750 b64token
	setName     = newSet(func(c byte) bool { return isAlnum(c) || c == '_' || c == '-' || c == '.' })     // variable, header, flag names
)

func isAlnum(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func hexVal(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

// text is what the matchers read: a Go string (Text) or the bytes of a
// JSON string literal (the JSON walker, without a copy).
type text interface{ ~string | ~[]byte }

// hasPrefix reports whether s[at:] starts with pre.
func hasPrefix[T text](s T, at int, pre string) bool {
	if at < 0 || len(s)-at < len(pre) {
		return false
	}
	for i := 0; i < len(pre); i++ {
		if s[at+i] != pre[i] {
			return false
		}
	}
	return true
}

// foldEq reports whether s[at:at+len(word)] equals the lower-case ASCII
// word, ignoring case.
func foldEq[T text](s T, at int, word string) bool {
	if at < 0 || len(s)-at < len(word) {
		return false
	}
	for i := 0; i < len(word); i++ {
		c := s[at+i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != word[i] {
			return false
		}
	}
	return true
}

// index returns the first index of pat in s[from:to], or -1.
func index[T text](s T, from, to int, pat string) int {
	for i := from; i+len(pat) <= to; i++ {
		if s[i] == pat[0] && hasPrefix(s, i, pat) {
			return i
		}
	}
	return -1
}

// foldIndex is index ignoring ASCII case; pat is lower case.
func foldIndex[T text](s T, from, to int, pat string) int {
	for i := from; i+len(pat) <= to; i++ {
		if foldEq(s, i, pat) {
			return i
		}
	}
	return -1
}

// isMask reports whether s[start:end] is Mask.
func isMask[T text](s T, start, end int) bool {
	return end-start == len(Mask) && hasPrefix(s, start, Mask)
}

// zeroWidth returns the byte length of a format character (U+00AD, U+200B
// to U+200F, U+2060 to U+2064, U+FEFF) at s[i:], or 0. Token runs step over
// them, so a zero-width space pasted into a key does not split it.
func zeroWidth[T text](s T, i int) int {
	if i >= len(s) {
		return 0
	}
	switch s[i] {
	case 0xC2:
		if i+1 < len(s) && s[i+1] == 0xAD {
			return 2
		}
	case 0xE2:
		if i+2 < len(s) {
			if s[i+1] == 0x80 && s[i+2] >= 0x8B && s[i+2] <= 0x8F {
				return 3
			}
			if s[i+1] == 0x81 && s[i+2] >= 0xA0 && s[i+2] <= 0xA4 {
				return 3
			}
		}
	case 0xEF:
		if i+2 < len(s) && s[i+1] == 0xBB && s[i+2] == 0xBF {
			return 3
		}
	}
	return 0
}

// run returns the end of the run of set bytes starting at i.
func run[T text](s T, i int, set charset) int {
	for i < len(s) && set[s[i]] {
		i++
	}
	return i
}

// tokRun is run for key material: it also steps over zero-width format
// characters. It returns the end and the number of set bytes.
func tokRun[T text](s T, i int, set charset) (end, n int) {
	for i < len(s) {
		if set[s[i]] {
			i++
			n++
			continue
		}
		if w := zeroWidth(s, i); w > 0 && i+w < len(s) && set[s[i+w]] {
			i += w
			continue
		}
		break
	}
	return i, n
}

// provider is a token with a fixed prefix: prefix, then at least min bytes
// of set. In a cut value (cut is set) a run that reaches the end of the text
// masks with any length, because the producer may have cut it there.
//
// A strong prefix is distinctive enough to match anywhere, even glued to a
// letter or digit before it ("0ghp_…", "xAKIA…"). A weak prefix ("sk-",
// "npm_", "SG.") also ends ordinary words ("risk-", "pnpm_", "MSG."), so it
// matches only at a word start: the first byte of the text or of an
// alphanumeric run, the end of an earlier match, after a %XX escape, or
// right after a backslash escape (\n, \t, \r, \b, \f, \uXXXX) in
// escaped JSON shown as text.
type provider struct {
	name   string
	strong []string // match anywhere
	weak   []string // match at a word start only
	set    charset
	min    int
}

// providers is the provider-key table. Order matters only for speed.
var providers = []provider{
	{"anthropic", []string{"sk-ant-api", "sk-ant-admin", "sk-ant-oat"}, []string{"sk-ant-"}, setToken, 10},
	{"openai", nil, []string{"sk-"}, setToken, 20}, // "task-proj-…" is a branch name
	{"github", []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_"}, nil, setAlnum, 20},
	{"github-fine-grained", []string{"github_pat_"}, nil, setToken, 20},
	{"gitlab", []string{"glpat-"}, nil, setToken, 20},
	{"aws-access-key", []string{"AKIA"}, []string{"ASIA"}, setUpperNum, 16},
	{"google-api-key", nil, []string{"AIza"}, setToken, 30},
	{"slack", []string{"xoxb-", "xoxp-", "xoxa-", "xoxr-", "xoxs-", "xoxe-"}, nil, setSlack, 10},
	{"stripe", nil, []string{"sk_live_", "sk_test_", "rk_live_", "rk_test_"}, setAlnum, 16},
	{"npm", nil, []string{"npm_"}, setAlnum, 30},
	{"huggingface", nil, []string{"hf_"}, setAlnum, 30},
	{"pypi", []string{"pypi-AgEI"}, nil, setToken, 40},
	{"docker-hub", []string{"dckr_pat_"}, nil, setToken, 20},
	{"sendgrid", nil, []string{"SG."}, setTokenDot, 50},
	{"digitalocean", []string{"dop_v1_", "doo_v1_", "dor_v1_"}, nil, setAlnum, 40},
	{"shopify", []string{"shpat_", "shpss_", "shpca_", "shppa_"}, nil, setAlnum, 32},
	{"groq", nil, []string{"gsk_"}, setAlnum, 40},
	{"xai", nil, []string{"xai-"}, setAlnum, 50},
	{"grafana", []string{"glsa_"}, []string{"glc_"}, setToken, 32},
	{"vault", nil, []string{"hvs.", "hvb.", "hvr."}, setToken, 20},
	{"databricks", nil, []string{"dapi"}, setHex, 32},
}

// The other rules, by name.
const (
	ruleSlackWebhook = "slack-webhook"
	ruleTelegram     = "telegram-bot-token"
	ruleJWT          = "jwt"
	rulePrivateKey   = "private-key-block"
	ruleBearer       = "bearer-token"
	ruleURL          = "url-credentials"
	ruleAssignment   = "secret-assignment"
	ruleNameValue    = "name-value-pair"
	ruleFlag         = "password-flag"
	rulePgpass       = "pgpass-line"
)

// Rules returns the rule names in table order, for documentation and
// tests. A name is never written to an event.
func Rules() []string {
	out := make([]string, 0, len(providers)+10)
	for _, p := range providers {
		out = append(out, p.name)
	}
	return append(out, ruleSlackWebhook, ruleTelegram, ruleJWT, rulePrivateKey, ruleBearer, ruleURL,
		ruleAssignment, ruleNameValue, ruleFlag, rulePgpass)
}

// prefixRef is one provider prefix.
type prefixRef struct {
	pre string
	p   int // index in providers
}

// byFirst maps a byte to the prefixes, strong and weak, that start with it,
// in table order (each provider's strong prefixes before its weak ones), so
// the first match is the one the table order gives.
var byFirst = func() (t [256][]prefixRef) {
	for i, p := range providers {
		for _, pre := range append(append([]string(nil), p.strong...), p.weak...) {
			t[pre[0]] = append(t[pre[0]], prefixRef{pre, i})
		}
	}
	return t
}()

// inWord is a strong prefix as found inside an alphanumeric run: head is
// its alphanumeric part before the first other byte (sep), so the prefix is
// found from the end of the run ("0ghp" then '_'). A strong prefix with no
// such byte (AKIA) has sep 0 and is searched for in long runs.
type inWord struct {
	pre  string
	head int
	p    int // index in providers
}

// strongBySep maps the byte that ends an alphanumeric run to the strong
// prefixes whose head ends there; strongPlain holds the all-alphanumeric
// strong prefixes.
var strongBySep, strongPlain = func() (t [256][]inWord, plain []inWord) {
	for i, p := range providers {
		for _, pre := range p.strong {
			h := 0
			for h < len(pre) && isAlnum(pre[h]) {
				h++
			}
			if h == len(pre) {
				plain = append(plain, inWord{pre, h, i})
				continue
			}
			t[pre[h]] = append(t[pre[h]], inWord{pre, h, i})
		}
	}
	return t, plain
}()

// bitset256 is a set of bytes.
type bitset256 [4]uint64

func (b *bitset256) has(c byte) bool { return b[c>>6]&(1<<(c&63)) != 0 }

// second maps the first byte of a provider prefix to the set of bytes that
// can follow it, so a word such as "status" skips the provider rows for 's'
// after one lookup.
var second = func() (t [256]bitset256) {
	for _, p := range providers {
		for _, pre := range append(append([]string(nil), p.strong...), p.weak...) {
			t[pre[0]][pre[1]>>6] |= 1 << (pre[1] & 63)
		}
	}
	return t
}()

// minInWord is the shortest alphanumeric run that can hold a strong
// all-alphanumeric prefix token after its first byte (AKIA and 16 more).
var minInWord = func() int {
	m := maxName
	for _, w := range strongPlain {
		m = min(m, len(w.pre)+providers[w.p].min+1)
	}
	return m
}()

// wordSecond is second plus the second bytes of the other word-start rules
// ("eyJ", "bearer", "hooks."), so find calls matchWord only where some rule
// can start.
var wordSecond = func() (t [256]bitset256) {
	t = second
	for _, pre := range []string{"ey", "be", "bE", "Be", "BE", "ho"} {
		t[pre[0]][pre[1]>>6] |= 1 << (pre[1] & 63)
	}
	return t
}()

// sepStrong marks the bytes in strongBySep.
var sepStrong = func() (t [256]bool) {
	for c := range strongBySep {
		t[c] = len(strongBySep[c]) > 0
	}
	return t
}()

// matchOne matches the prefix pre of p at s[at:].
func matchOne[T text](p *provider, pre string, s T, at int, cut bool) (int, int, bool) {
	if !hasPrefix(s, at, pre) {
		return 0, 0, false
	}
	end, n := tokRun(s, at+len(pre), p.set)
	if n >= p.min || (cut && n > 0 && end == len(s)) {
		return at, end, true
	}
	return 0, 0, false
}

const slackHooks = "hooks.slack.com/services/"

// matchSlackWebhook masks the path of a Slack incoming-webhook URL.
func matchSlackWebhook[T text](s T, at int, cut bool) (int, int, bool) {
	if !hasPrefix(s, at, slackHooks) {
		return 0, 0, false
	}
	start := at + len(slackHooks)
	end := run(s, start, setPath)
	if end-start >= 20 || (cut && end > start && end == len(s)) {
		return start, end, true
	}
	return 0, 0, false
}

// matchTelegram masks <bot id>:<secret> (6 to 12 digits, ':', at least 30
// token bytes), at = the index of ':'. The digits are read backwards at
// most 12 bytes, so the cost per ':' is bounded.
func matchTelegram[T text](s T, at int) (int, int, bool) {
	j := at
	for j > 0 && isDigit(s[j-1]) && at-j < 12 {
		j--
	}
	if d := at - j; d < 6 || (j > 0 && (isDigit(s[j-1]) || (isAlnum(s[j-1]) && !foldEq(s, j-3, "bot")))) {
		return 0, 0, false
	}
	end, n := tokRun(s, at+1, setToken)
	if n < 30 {
		return 0, 0, false
	}
	return j, end, true
}

// matchJWT masks header.payload.signature where the header starts "eyJ"
// (base64url of `{"`). Each of the first two segments needs 10 bytes; in a
// cut value a token cut at the end still masks. dead is the end of the
// first segment's run whenever no JWT can start inside it (the run is not
// followed by '.', or the second segment is too short), so the caller skips
// JWT checks up to there, which keeps "eyJ-eyJ-…" and "eyJ_…eyJ_.b" linear.
func matchJWT[T text](s T, at int, cut bool) (start, end int, ok bool, dead int) {
	i, n := tokRun(s, at, setToken)
	if n < 10 {
		return 0, 0, false, 0
	}
	if cut && (i == len(s) || (s[i] == '.' && i+1 == len(s))) {
		return at, len(s), true, 0
	}
	if i == len(s) || s[i] != '.' {
		return 0, 0, false, i
	}
	j, m := tokRun(s, i+1, setToken)
	if m < 10 {
		if cut && j == len(s) && m > 0 {
			return at, j, true, 0
		}
		return 0, 0, false, i
	}
	if j < len(s) && s[j] == '.' {
		j, _ = tokRun(s, j+1, setToken)
	}
	return at, j, true, 0
}

const (
	pemBegin = "-----begin " // matched ignoring case
	pemEnd   = "-----end "
	// maxArmor bounds the label of a "-----BEGIN <label>-----" line.
	maxArmor = 80
)

// matchPrivateKey masks a PEM, OpenSSH or PGP private key block from its
// BEGIN line through its END line, or to the end of the text when the END
// line is missing (cut content). Case and a short dash run are tolerated;
// certificates and public keys stay.
// pemMemo remembers the last search for an END line: no "-----END " lies in
// s[from:end], and end is the next one (-1: none to the end of the text).
// A BEGIN at or before end reuses the answer, so many BEGIN lines before
// one END (or none) cost one search, not one each (linear time).
type pemMemo struct {
	from, end int
	ok        bool
}

// next returns the index of the first "-----END " at or after c.
func (m *pemMemo) next(c int, search func(int) int) int {
	if m.ok && m.from <= c && (m.end < 0 || m.end >= c) {
		return m.end
	}
	m.from, m.end, m.ok = c, search(c), true
	return m.end
}

func matchPrivateKey[T text](s T, at int, memo *pemMemo) (int, int, bool) {
	from := at + len(pemBegin)
	to := min(len(s), from+maxArmor)
	c := from
	for c < to && s[c] != '-' && s[c] != '\n' && s[c] != '\r' {
		c++
	}
	if c == to || s[c] != '-' || foldIndex(s, from, c, "private key") < 0 {
		return 0, 0, false
	}
	// The block runs through any mask already in it (a [redacted] line
	// inside a key): find keeps the parts outside existing masks.
	e := memo.next(c, func(c int) int { return foldIndex(s, c, len(s), pemEnd) })
	if e < 0 {
		return at, len(s), true
	}
	k := e + len(pemEnd)
	lim := min(len(s), k+maxArmor)
	for k < lim && s[k] != '-' && s[k] != '\n' {
		k++
	}
	if k == lim || s[k] != '-' {
		return at, len(s), true
	}
	for k < len(s) && s[k] == '-' {
		k++
	}
	return at, k, true
}

// indexMask returns the index of the first mask at or after i, or -1.
func indexMask[T text](s T, i int) int {
	var k int
	switch v := any(s).(type) {
	case string:
		k = strings.Index(v[i:], Mask)
	case []byte:
		k = bytes.Index(v[i:], []byte(Mask))
	default:
		return index(s, i, len(s), Mask)
	}
	if k < 0 {
		return -1
	}
	return i + k
}

// blankAt returns the byte length of a separator between an auth scheme
// and its credential at s[i:]: a space or tab, '+', or "%20"; else 0.
func blankAt[T text](s T, i int) int {
	if i >= len(s) {
		return 0
	}
	switch s[i] {
	case ' ', '\t', '+':
		return 1
	case '%':
		if hasPrefix(s, i, "%20") {
			return 3
		}
	}
	return 0
}

// matchBearer masks the credential after "Bearer" (any case) and spaces,
// tabs, '+' or "%20" (RFC 6750; URL-encoded forms). The scheme word stays
// visible. "Bearer" glued to a JWT ("BearereyJ…") masks the JWT.
func matchBearer[T text](s T, at int, cut bool) (int, int, bool) {
	const word = "bearer"
	if !foldEq(s, at, word) {
		return 0, 0, false
	}
	i := at + len(word)
	for w := blankAt(s, i); w > 0; w = blankAt(s, i) {
		i += w
	}
	if i == at+len(word) && !hasPrefix(s, i, "eyJ") {
		return 0, 0, false
	}
	end, n := tokRun(s, i, setBearer)
	if n >= 8 || (cut && n > 0 && end == len(s)) {
		return i, end, true
	}
	return 0, 0, false
}

// maxUserinfo bounds the userinfo read after "://".
const maxUserinfo = 1024

// matchURLCredentials masks user:password in scheme://user:password@host,
// start = the first byte after "://" (or its URL-encoded form). In a
// URL-encoded URL (encoded, the "%3a%2f%2f" trigger) %XX escapes are
// decoded while reading ("%3A" is ':', "%40" is '@', "%2F" ends the
// authority); in a literal URL they are userinfo bytes, so
// "postgresql://admin%40pgserver:<pw>@host" masks from the user to the
// literal '@'. The last '@' before the end of the authority wins, as URL
// parsers do. A userinfo without ':' (ssh://git@host) stays. When the text
// ends inside the authority with "user:x" and no '@' (a value cut by the
// adapter), everything from the user on is masked unless x is a port. The
// scan stops at '/', so the scans of successive "://" never overlap.
func matchURLCredentials[T text](s T, start int, encoded bool) (int, int, bool) {
	last, colon, userEnd := -1, -1, 0
	i := start
	ended := false
	for i < len(s) && i-start <= maxUserinfo {
		if atMask(s, i) {
			// A mask ends the authority: it was masked by an earlier pass,
			// and a scan that crossed it would see further once the text
			// got shorter (idempotence).
			ended = true
			break
		}
		c, w := s[i], 1
		if encoded && c == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			c, w = hexVal(s[i+1])<<4|hexVal(s[i+2]), 3
		}
		if c == '/' || c == '?' || c == '#' || c <= ' ' || strings.IndexByte("\"'<>`\\", c) >= 0 {
			ended = true
			break
		}
		switch c {
		case '@':
			last = i
		case ':':
			if last < 0 && colon < 0 {
				colon, userEnd = i+w, i
			}
		}
		i += w
	}
	if last > start && colon >= 0 && colon <= last {
		if last == colon && userEnd == start { // just ":"
			return 0, 0, false
		}
		return start, last, true
	}
	// The text itself must end here: a scan stopped by maxUserinfo is no cut
	// value, and masking its first 1 KiB would leave a shorter tail that a
	// second pass masks again.
	if last < 0 && colon >= 0 && userEnd > start && !ended && i == len(s) && colon < i {
		// A remainder that already holds a mask was handled by another
		// rule ("://Cookie:0" masks the cookie value first; the mask may
		// have replaced the '#' that ended the authority), so a second pass
		// must not mask again.
		keep := index(s, colon, i, Mask) >= 0
		if !keep {
			keep = true // host:port
			for k := colon; k < i; k++ {
				if !isDigit(s[k]) {
					keep = false
					break
				}
			}
		}
		if !keep {
			return start, i, true
		}
	}
	return 0, 0, false
}
