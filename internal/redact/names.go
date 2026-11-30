package redact

// Secret-like names and the assignment forms that use them.

import (
	"bytes"
	"slices"
	"strings"
)

// maxName bounds a name; a longer run of name bytes is not a name.
const maxName = 256

// nameClass is what a name means for masking.
type nameClass int

const (
	notSecret     nameClass = iota
	secret                  // its value is a secret
	authorization           // its value may start with a scheme word
	cookie                  // its value runs to the end of the line
	plural                  // JSON only: secrets, tokens, api_keys: strings under it are secrets, numbers are not
)

// strongWords name a secret as the last word of a name, alone or not.
var strongWords = map[string]bool{
	"token": true, "secret": true, "password": true, "passwd": true, "passphrase": true,
	"credential": true, "credentials": true, "auth": true, "cookie": true, "sig": true,
	"signature": true, "apikey": true, "authorization": true,
}

// pairWords name a secret only after another word (DB_PASS, MYSQL_PWD,
// api_key): alone they are too common (key, pass, PWD the working directory).
var pairWords = map[string]bool{"key": true, "pass": true, "pwd": true}

// pluralWords are plurals that make a JSON key secret-like for strings.
var pluralWords = map[string]bool{
	"tokens": true, "secrets": true, "passwords": true, "apikeys": true, "cookies": true,
	"signatures": true, "keys": true,
}

// compoundEnds end all-lower-case concatenations (dbpassword, accesstoken,
// clientsecret, accountkey).
var compoundEnds = []string{
	"apikey", "accesskey", "secretkey", "privatekey", "masterkey", "accountkey", "signingkey",
	"password", "passwd", "passphrase", "secret", "token",
}

// qualifiers may follow the secret word without changing what it is:
// SECRET_KEY_BASE, API_TOKEN_V2, DB_PASSWORD_PROD, PASSWORD1, SecretString.
var qualifiers = map[string]bool{
	"base": true, "prod": true, "production": true, "dev": true, "development": true,
	"test": true, "testing": true, "staging": true, "stage": true, "old": true, "new": true,
	"live": true, "local": true, "current": true, "previous": true, "primary": true,
	"secondary": true, "value": true, "string": true, "data": true, "raw": true, "plain": true,
	"plaintext": true, "enc": true, "encrypted": true,
}

// segments splits name into lower-case words at '_', '-', '.', at
// lower→Upper and Upper→Upper+lower case changes (accessKey, APIKey) and
// at letter→digit changes (PASSWORD1), into buf. It returns the words as
// index pairs into buf.
func segments[T text](name T, buf *[maxName]byte, words *[64][2]uint16) int {
	n, w := 0, 0
	start := 0
	isUpper := func(c byte) bool { return c >= 'A' && c <= 'Z' }
	isLower := func(c byte) bool { return c >= 'a' && c <= 'z' }
	flush := func() {
		if n > start && w < len(words) {
			words[w] = [2]uint16{uint16(start), uint16(n)}
			w++
		}
		start = n
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !isAlnum(c) {
			flush()
			continue
		}
		if i > 0 && n > start {
			p := name[i-1]
			switch {
			case isLower(p) && isUpper(c),
				isUpper(p) && isUpper(c) && i+1 < len(name) && isLower(name[i+1]),
				!isDigit(p) && isAlnum(p) && isDigit(c):
				flush()
			}
		}
		if isUpper(c) {
			c += 'a' - 'A'
		}
		buf[n] = c
		n++
	}
	flush()
	return w
}

// secretTrigrams holds, for every secret word (strongWords, pairWords,
// pluralWords, compoundEnds), one run of three letters in it, reusing one
// a shorter word already gave ("accesskey" reuses "key"). A secret word is
// a run of letters in the name, so a name with none of these runs, any
// case, cannot be secret-like: classify then returns at once ("status",
// "path", "model"), which keeps prose and logs cheap.
var secretTrigrams = func() (t [(26*26*26 + 63) / 64]uint64) {
	var words []string
	for _, m := range []map[string]bool{strongWords, pairWords, pluralWords} {
		for w := range m {
			words = append(words, w)
		}
	}
	words = append(words, compoundEnds...)
	slices.SortFunc(words, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	has := func(k int) bool { return t[k>>6]&(1<<(k&63)) != 0 }
	for _, w := range words {
		pick := trigram(w[0], w[1], w[2])
		for i := 0; i+3 <= len(w); i++ {
			if k := trigram(w[i], w[i+1], w[i+2]); has(k) {
				pick = k
				break
			}
		}
		t[pick>>6] |= 1 << (pick & 63)
	}
	return t
}()

// trigram is the index of three lower-case letters.
func trigram(a, b, c byte) int { return (int(a-'a')*26+int(b-'a'))*26 + int(c-'a') }

func hasSecretTrigram[T text](name T) bool {
	for i := 0; i+2 < len(name); i++ {
		a, b, c := name[i]|0x20, name[i+1]|0x20, name[i+2]|0x20 // ASCII lower case for letters
		if a < 'a' || a > 'z' || b < 'a' || b > 'z' || c < 'a' || c > 'z' {
			continue
		}
		if k := trigram(a, b, c); secretTrigrams[k>>6]&(1<<(k&63)) != 0 {
			return true
		}
	}
	return false
}

// classify reports whether name is secret-like. json allows plurals
// (secrets, tokens), which in text are too common (max_tokens: 4096). A
// name over maxName bytes is not secret-like. classify does not allocate.
func classify[T text](name T, json bool) nameClass {
	if len(name) > maxName || !hasSecretTrigram(name) {
		return notSecret
	}
	return classifyWords(name, json)
}

// classifyWords is classify without the letter-run filter (FuzzPrefilters
// checks that the filter never changes the answer).
func classifyWords[T text](name T, json bool) nameClass {
	if len(name) == 0 || len(name) > maxName {
		return notSecret
	}
	var buf [maxName]byte
	var words [64][2]uint16 // offsets into buf, at most maxName
	w := segments(name, &buf, &words)
	word := func(k int) string { return string(buf[words[k][0]:words[k][1]]) }
	// Drop trailing qualifiers: digits, v<digits>, and qualifier words.
	for w > 0 {
		last := buf[words[w-1][0]:words[w-1][1]]
		if allDigits(last) {
			w--
			if w > 0 && word(w-1) == "v" {
				w--
			}
			continue
		}
		if w > 1 && qualifiers[string(last)] {
			w--
			continue
		}
		break
	}
	if w == 0 {
		return notSecret
	}
	last := word(w - 1)
	switch {
	case last == "authorization":
		return authorization
	case last == "cookie":
		return cookie
	case strongWords[last]:
		return secret
	case pairWords[last] && w >= 2:
		if last == "key" && (word(w-2) == "public" || word(w-2) == "pub") {
			return notSecret
		}
		return secret
	case json && pluralWords[last] && (last != "keys" || w >= 2):
		return plural
	}
	for _, end := range compoundEnds {
		if len(last) >= len(end) && last[len(last)-len(end):] == end {
			return secret
		}
	}
	return notSecret
}

func allDigits(b []byte) bool {
	for _, c := range b {
		if !isDigit(c) {
			return false
		}
	}
	return len(b) > 0
}

// holderClass reports whether name holds the name of another member
// (name/value pairs: Kubernetes env, AWS SSM, HAR headers and cookies,
// CloudFormation parameters), or is the value of such a pair.
func holderClass[T text](name T) (holder, value bool) {
	// The last word is "name", "key" or "value", so the name ends with one
	// of them (before any trailing separator).
	e := len(name)
	for e > 0 && !isAlnum(name[e-1]) {
		e--
	}
	if !foldEq(name, e-4, "name") && !foldEq(name, e-3, "key") && !foldEq(name, e-5, "value") {
		return false, false
	}
	return holderWords(name)
}

// holderWords is holderClass without the suffix filter.
func holderWords[T text](name T) (holder, value bool) {
	if len(name) > maxName {
		return false, false
	}
	var buf [maxName]byte
	var words [64][2]uint16 // offsets into buf, at most maxName
	w := segments(name, &buf, &words)
	if w == 0 || w > 2 {
		return false, false
	}
	last := string(buf[words[w-1][0]:words[w-1][1]])
	first := string(buf[words[0][0]:words[0][1]])
	if w == 2 && !(first == "key" || first == "parameter" || first == "header" || first == "variable" || first == "env" || first == "secret") {
		return false, false
	}
	switch last {
	case "name", "key":
		return true, false
	case "value":
		return false, true
	}
	return false, false
}

// secretValueName reports whether a holder's value names a secret: its
// last path segment ("/prod/db/password", "DB_PASSWORD", "Cookie") is
// secret-like.
func secretValueName[T text](v T) bool {
	i := len(v)
	for i > 0 && v[i-1] != '/' && v[i-1] != ':' {
		i--
	}
	return classify(v[i:], false) != notSecret
}

var authSchemes = []string{"bearer", "basic", "token", "digest", "negotiate", "bot"}

// isScheme reports whether s[start:end] is one of authSchemes, any case.
func isScheme[T text](s T, start, end int) bool {
	for _, w := range authSchemes {
		if end-start == len(w) && foldEq(s, start, w) {
			return true
		}
	}
	return false
}

func skipBlank[T text](s T, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// value returns the span of the value starting at i. A value in quotes
// (after any backslashes, for JSON inside a string) runs to the matching
// quote or the end of the line, without trailing backslashes. An unquoted
// value runs to white space or one of "'`;&|<>, or with toEOL to the end
// of the line.
func value[T text](s T, i int, toEOL bool) (start, end int, quoted bool) {
	return readValue(s, i, toEOL, false)
}

// valueToMask is value that stops at a mask already in the text. The
// readers with a byte bound use it (a name/value holder's 512 bytes, the
// user part of -u): once an earlier pass made the text shorter, a bounded
// read that crossed a mask would see further than the first pass did.
func valueToMask[T text](s T, i int, toEOL bool) (start, end int, quoted bool) {
	return readValue(s, i, toEOL, true)
}

func readValue[T text](s T, i int, toEOL, maskStop bool) (start, end int, quoted bool) {
	k := i
	for k < len(s) && s[k] == '\\' {
		k++
	}
	if k < len(s) && (s[k] == '"' || s[k] == '\'') {
		q := s[k]
		start = k + 1
		end = start
		for end < len(s) && s[end] != q && s[end] != '\n' && s[end] != '\r' && !(maskStop && atMask(s, end)) {
			end++
		}
		for end > start && s[end-1] == '\\' {
			end--
		}
		return start, end, true
	}
	end = i
	for end < len(s) {
		c := s[end]
		if c == '\n' || c == '\r' || (maskStop && c == '[' && atMask(s, end)) {
			break
		}
		if !toEOL && (c == ' ' || c == '\t' || c == '"' || c == '\'' || c == '`' || c == ';' || c == '&' || c == '|' || c == '<' || c == '>') {
			break
		}
		end++
	}
	return i, end, false
}

// sepStart marks the bytes that can follow a name in an assignment.
var sepStart = newSet(func(c byte) bool {
	switch c {
	case '=', ':', '\\', '"', '\'', ' ', '\t', '%':
		return true
	}
	return false
})

// lineCtx remembers which command words appear on the current line before
// the scan position, so the flag rules (-p, -u, -b) need context without
// scanning back each time. Each byte of a line is searched at most once.
type lineCtx struct {
	start, scanned int
	words          uint8
}

const (
	ctxMySQL uint8 = 1 << iota
	ctxSSHPass
	ctxLogin // docker login, podman login, helm registry login
	ctxCurl
	ctxNetrc // "machine " or "login " earlier on the line
)

var ctxWords = []struct {
	word string
	bit  uint8
}{
	{"mysql", ctxMySQL}, {"mariadb", ctxMySQL}, {"sshpass", ctxSSHPass},
	{"docker login", ctxLogin}, {"podman login", ctxLogin}, {"registry login", ctxLogin},
	{"curl", ctxCurl}, {"machine ", ctxNetrc}, {"login ", ctxNetrc},
}

// ctxAt returns the context words seen on the line of position at, before
// at.
func ctxAt[T text](s T, c *lineCtx, lineStart, at int) uint8 {
	if c.start != lineStart {
		*c = lineCtx{start: lineStart, scanned: lineStart}
	}
	from := max(c.scanned-16, lineStart)
	for _, w := range ctxWords {
		if c.words&w.bit == 0 && index(s, from, at, w.word) >= 0 {
			c.words |= w.bit
		}
	}
	if at > c.scanned {
		c.scanned = at
	}
	return c.words
}

// assignments returns the value spans of secret-like names (rule
// secret-assignment) in the forms NAME=value, NAME: value, NAME => value,
// "NAME": "value", export NAME="value", --name=value, --name value,
// NAME%3Dvalue (URL-encoded), and \"name\":\"value\" (JSON inside a
// string); an Authorization value keeps its scheme word, a Cookie value is
// masked to the end of the line. It also applies the password-flag rule
// (curl -u/--user u:<v>, curl -b/--cookie <v>, .netrc "password <v>", and
// -p only after mysql or mariadb (-p<v>), sshpass, or docker/podman login)
// and the YAML half of name-value-pair (`- name: DB_PASSWORD` then
// `value: v` within the next line). It reads each maximal run of name bytes
// once; after a match it resumes past the value, so it is linear.
//
// anchored holds the spans of the anchored rules, sorted by start: a name
// run that a match ends inside starts at the end of that match
// (AKIA<16>auth=v reads the name "auth").
func assignments[T text](s T, anchored, spans []span) []span {
	var ctx lineCtx
	lineStart := 0
	holderUntil := -1
	k := 0
	for i := 0; i < len(s); {
		c := s[i]
		if !setName[c] {
			if c == '\n' {
				lineStart = i + 1
			}
			i++
			continue
		}
		l := i
		r := run(s, i, setName)
		i = r
		for k < len(anchored) && anchored[k].end <= l {
			k++
		}
		for q := k; q < len(anchored) && anchored[q].start < r; q++ {
			if e := anchored[q].end; e > l && e < r {
				l = e
			}
		}
		for l < r && !setName[s[l]] {
			l++
		}
		if l >= r {
			continue
		}
		if l > 0 && s[l-1] == '%' && r-l >= 2 && isHex(s[l]) && isHex(s[l+1]) {
			l += 2 // %3Dtoken: the escape is not part of the name
			if l == r {
				continue
			}
		}
		if r == len(s) {
			break
		}
		flag := s[l] == '-'
		if !flag {
			// Fast path for prose: a word followed by anything but a
			// separator, or by blanks and then not '=', ':' or "%3",
			// is no assignment, except "password" (.netrc).
			c := s[r]
			if !sepStart[c] {
				continue
			}
			if c == ' ' || c == '\t' {
				k := skipBlank(s, r)
				if k == len(s) || (s[k] != '=' && s[k] != ':' && !(r-l == 8 && foldEq(s, l, "password")) && !(r-l == 6 && foldEq(s, l, "passwd"))) {
					continue
				}
			}
		}
		st, en, ok, holder := assignment(s, l, r, flag, &ctx, lineStart, holderUntil)
		if holder > 0 {
			holderUntil = holder
		}
		if ok {
			spans = append(spans, span{st, en})
			if en > i {
				i = en
			}
		} else if st == skipValue && en > i {
			// The value was masked by an earlier pass: resume past it,
			// as the first pass did after masking it (idempotence).
			i = en
		}
	}
	return pgpass(s, spans)
}

// assignment checks the name s[l:r] and returns the span of its value.
// holder > 0 marks a name/value holder whose value names a secret: a
// "value" name before that offset is a secret.
func assignment[T text](s T, l, r int, flag bool, ctx *lineCtx, lineStart, holderUntil int) (st, en int, ok bool, holder int) {
	if flag {
		if st, en, ok, done := flagValue(s, l, r, ctx, lineStart); done {
			return st, en, ok, 0
		}
	}
	i := r
	for i < len(s) && s[i] == '\\' {
		i++
	}
	if i < len(s) && (s[i] == '"' || s[i] == '\'') {
		i++
	}
	j := skipBlank(s, i)
	colonForm := false // NAME: value, where a value may hold blanks
	switch {
	case j < len(s) && (s[j] == '=' || s[j] == ':'):
		colonForm = s[j] == ':'
		j++
		for j < len(s) && (s[j] == '=' || s[j] == ':' || s[j] == '>') {
			colonForm = colonForm && s[j] != '='
			j++
		}
		j = skipBlank(s, j)
	case foldEq(s, j, "%3d") || foldEq(s, j, "%3a"):
		j += 3
	case flag && i == r && j > r && j < len(s):
		// --name value
	case i == r && j > r && j < len(s) && (foldEq(s, l, "password") && r-l == 8 || foldEq(s, l, "passwd") && r-l == 6) &&
		ctxAt(s, ctx, lineStart, l)&ctxNetrc != 0:
		// .netrc: machine h login u password v
	default:
		return 0, 0, false, 0
	}
	class := classify(s[l:r], false)
	h, v := holderClass(s[l:r])
	switch {
	case h && class == notSecret:
		// A name/value holder (name, key, header_name): its value names
		// the secret, it is not one. A name is short, so the read is
		// bounded and a long value is no name (linear time on repeats
		// such as "name=name=…"). A holder name that is itself secret-like
		// (SECRET_KEY, secretKey, ENV_KEY) is an assignment, below, as in
		// the JSON walker.
		lim := min(len(s), j+maxHolderValue)
		if vs, ve, _ := valueToMask(s[:lim], j, false); ve > vs && ve < lim && secretValueName(s[vs:ve]) {
			return 0, 0, false, nextLines(s, ve)
		}
		return 0, 0, false, 0
	case v && l < holderUntil:
		class = secret
	}
	if class == notSecret {
		return 0, 0, false, 0
	}
	if valueHandled(s, j, class, colonForm) {
		// The value is a mask an earlier pass wrote: resume past it.
		return skipValue, j + len(Mask), false, 0
	}
	var start, end int
	var quoted bool
	if colonForm && class == secret && !quoteAt(s, j) {
		// password: correct horse battery staple. The value is read once,
		// here: reading it first to the next blank and then cutting it
		// would leave the rest to be read again from every later name.
		start, end = j, restOfValue(s, j)
	} else {
		start, end, quoted = value(s, j, class == cookie)
	}
	if !quoted && !colonForm && class == secret {
		// DB_PASSWORD=P@ss;w0rd!9: under a secret-like name a ';' ends the
		// value only as a separator (before a blank, a line end, a closer,
		// or a quote: "export X=v; next"), as in the colon form.
		for end < len(s) && s[end] == ';' && !valueStop(s, start, end) {
			_, end, _ = value(s, end+1, false)
		}
	}
	if end <= start || isMask(s, start, end) {
		// An empty value, or one an earlier pass masked: a value read stops
		// at a mask (atMask), so "[redacted])" reads as empty here.
		return 0, 0, false, 0
	}
	if class == authorization && !quoted {
		if st, en, ok, done := authCredential(s, l, start, end); done {
			return st, en, ok, 0
		}
	}
	return start, end, true, 0
}

// quoteAt reports whether s[i:], after any backslashes, starts with a quote.
func quoteAt[T text](s T, i int) bool {
	for i < len(s) && s[i] == '\\' {
		i++
	}
	return i < len(s) && (s[i] == '"' || s[i] == '\'')
}

// quotedSpan masks the quoted string at s[i:] (after any backslashes), or
// reports false when it is empty or already the mask.
func quotedSpan[T text](s T, i int) (int, int, bool) {
	cs, ce, _ := value(s, i, false)
	if ce <= cs || isMask(s, cs, ce) {
		return 0, 0, false
	}
	return cs, ce, true
}

// authCredential handles an Authorization value whose first word is
// s[start:end] and is followed by a blank: done reports that it decided.
// A scheme-shaped first word (Bearer, Basic, Token, ApiKey, SSWS, Splunk,
// OAuth, …) stays and what follows is the credential: a quoted string
// ("Bearer \"…\""), the quoted value of a first auth parameter
// ("Token token=\"…\"", "OAuth realm=\"…\""), or the rest of the value. Any
// other first word is the credential, and the whole value masks.
func authCredential[T text](s T, l, start, end int) (st, en int, ok, done bool) {
	k := skipBlank(s, end)
	if k == end || k >= len(s) {
		return 0, 0, false, false
	}
	if handledMask(s, k, false) {
		// "Bearer [redacted]": masked by an earlier pass; resume past it.
		// "Bearer [redacted] <token>" is not handled: the rest masks.
		return skipValue, k + len(Mask), false, true
	}
	if quoteAt(s, k) {
		if !schemeShaped(s, start, end) {
			return 0, 0, false, false
		}
		st, en, ok = quotedSpan(s, k)
		return st, en, ok, true
	}
	if !credentialStart(s[k]) {
		return 0, 0, false, false
	}
	if !schemeShaped(s, start, end) {
		return start, max(end, restOfValue(s, start)), true, true
	}
	ce := restOfValue(s, k)
	if ce > k && s[ce-1] == '=' && quoteAt(s, ce) && !closesArgument(s, l, ce) && paramName(s, k, ce-1) {
		if !closedQuote(s, ce) {
			// An auth parameter whose value does not close on its line
			// within 1 KiB: cut (the adapter's 200-character summary),
			// unterminated, or very long. Mask from the parameter to the
			// end of the line, so no part of the value stays.
			return k, lineEnd(s, k), true, true
		}
		// An auth parameter (token="…", realm="…", keyId="…"): the name
		// stays and its quoted value masks. A name that could also be
		// base64 (mixed case, 8 bytes or more) masks with its value.
		st, en, ok = quotedSpan(s, ce)
		if ok && base64Like(s, k, ce-1) {
			st = k
		}
		return st, en, ok, true
	}
	// Otherwise a '=' before the quote is base64 padding ("Basic
	// dXNlcjpwYXNzd29yZA==") and the quote closes the argument around the
	// header: the credential is s[k:ce], padding included.
	if ce <= k || isMask(s, k, ce) {
		return 0, 0, false, true
	}
	return k, ce, true, true
}

// paramName reports whether s[a:b] is shaped like an auth parameter name:
// 1 to 32 letters, '_' or '-', starting with a lower-case letter (token,
// realm, keyId, oauth_consumer_key, username). Base64 credentials hold
// digits or start in upper case almost always, so their padding is not
// taken for a parameter.
func paramName[T text](s T, a, b int) bool {
	if b-a < 1 || b-a > 32 || s[a] < 'a' || s[a] > 'z' {
		return false
	}
	for k := a; k < b; k++ {
		c := s[k] | 0x20
		if !(c >= 'a' && c <= 'z') && s[k] != '_' && s[k] != '-' {
			return false
		}
	}
	return true
}

// base64Like reports whether the parameter-shaped name s[a:b] could also be
// a base64 credential: 8 bytes or more, both cases, no '_' or '-'.
func base64Like[T text](s T, a, b int) bool {
	if b-a < 8 {
		return false
	}
	upper, lower := false, false
	for k := a; k < b; k++ {
		switch c := s[k]; {
		case c >= 'A' && c <= 'Z':
			upper = true
		case c >= 'a' && c <= 'z':
			lower = true
		default:
			return false
		}
	}
	return upper && lower
}

// closesArgument reports whether the quote at s[ce:] (after any
// backslashes) closes the argument around the header: the same quote, with
// the same backslashes, directly precedes the header name at s[l]
// (-H "Authorization: ApiKey abc=" -H …). The credential then ends there,
// whatever its shape.
func closesArgument[T text](s T, l, ce int) bool {
	q, nb := ce, 0
	for q < len(s) && s[q] == '\\' {
		q++
		nb++
	}
	if q >= len(s) || l-1-nb < 0 || s[l-1] != s[q] {
		return false
	}
	for k := 0; k < nb; k++ {
		if s[l-2-k] != '\\' {
			return false
		}
	}
	return l-2-nb < 0 || s[l-2-nb] != '\\'
}

// lineEnd returns the end of the line at s[i:]: a line break, an escaped
// one in JSON shown as text, or the end of the text.
func lineEnd[T text](s T, i int) int {
	for ; i < len(s); i++ {
		switch s[i] {
		case '\n', '\r':
			return i
		case '\\':
			if i+1 < len(s) && (s[i+1] == 'n' || s[i+1] == 'r') {
				return i
			}
		}
	}
	return i
}

// maxParamValue bounds the search for an auth parameter's closing quote.
const maxParamValue = 1024

// closedQuote reports whether the quote at s[i:] (after any backslashes)
// opens a string that closes on the same line within maxParamValue bytes,
// so it is not the quote that closes the argument around the header.
func closedQuote[T text](s T, i int) bool {
	for i < len(s) && s[i] == '\\' {
		i++
	}
	if i >= len(s) {
		return false
	}
	q := s[i]
	for k := i + 1; k < len(s) && k-i <= maxParamValue; k++ {
		switch s[k] {
		case q:
			return true
		case '\n', '\r':
			return false
		}
	}
	return false
}

// skipValue, as the start of a rejected span, tells assignments to resume
// at the span's end.
const skipValue = -1

// isCloser reports the bytes that can end a value in code.
func isCloser(c byte) bool {
	return c == ',' || c == ';' || c == ')' || c == '}' || c == ']'
}

// valueStop reports whether a value that started at s[i] ends at s[e]: at
// the end of the line, a quote that closes the text around it, a backslash
// escape (escaped JSON shown as text), or one of , ; ) } ] that ends a value
// in code ("Options{Token: token, Logger: …}", "login(…, password: str)").
// A closer counts only when a blank, the end of the line or text, another
// closer, or a quote follows it, and never as the value's first byte, so a
// password such as "P@ss;w0rd!9" or ";Rt8vLq2Zx" stays one value.
func valueStop[T text](s T, i, e int) bool {
	switch c := s[e]; c {
	case '\n', '\r', '"', '\'', '`':
		return true
	case '\\':
		return e+1 < len(s) && strings.IndexByte(`nrt"'\/`, s[e+1]) >= 0
	case ',', ';', ')', '}', ']':
		if e == i {
			return false
		}
		if e+1 == len(s) {
			return true
		}
		switch n := s[e+1]; {
		case n == ' ' || n == '\t' || n == '\n' || n == '\r' || n == '"' || n == '\'' || n == '`' || isCloser(n):
			return true
		case n == '\\':
			return e+2 < len(s) && strings.IndexByte(`nrt"'\/`, s[e+2]) >= 0
		}
	}
	return false
}

// atMask reports whether a mask already in the text starts at s[i:]
// (ARCHITECTURE §11, design.md "Masks are opaque").
func atMask[T text](s T, i int) bool {
	return i < len(s) && s[i] == '[' && hasPrefix(s, i, Mask)
}

// valueHandled reports whether a value at s[j] under a name of class cls
// starts with a mask that an earlier pass wrote, so it is handled:
//   - Cookie (the value runs to the end of the line): the mask is the rest of
//     the line;
//   - NAME: value under a secret-like name, read by restOfValue: the mask
//     is followed by a value stop (handledMask), so "password: [redacted]
//     hunter2" masks again;
//   - NAME=value, and an Authorization value's first word, read by value():
//     unless an alphanumeric byte or a ';' that is no separator follows the
//     mask ("DB_PASSWORD=[redacted]hunter2", "…=[redacted];hunter2" mask
//     again). Other bytes there ("@", "/", "&") may be where an earlier
//     pass's merged span ended after it swallowed the byte that ended the
//     value, so reading on would not be idempotent. (After a scheme word,
//     authCredential applies handledMask: "Bearer [redacted] <token>".)
func valueHandled[T text](s T, j int, cls nameClass, colonForm bool) bool {
	if !atMask(s, j) {
		return false
	}
	switch {
	case cls == cookie:
		return maskEndsLine(s, j)
	case colonForm && cls == secret:
		return handledMask(s, j, false)
	}
	p := j + len(Mask)
	return p == len(s) || !(isAlnum(s[p]) || (s[p] == ';' && !valueStop(s, j, p)))
}

// maskEndsLine reports whether the mask at s[i] is followed only by blanks
// up to the end of the line or text.
func maskEndsLine[T text](s T, i int) bool {
	q := skipBlank(s, i+len(Mask))
	return q == len(s) || s[q] == '\n' || s[q] == '\r'
}

// handledMask reports whether a value starting at s[i] is a mask an earlier
// pass wrote: a mask followed by the end of the text or a value stop
// (valueStop, after any blanks), or, when blankStops (NAME=value, where a
// blank ends a value), by a blank. A mask followed by more value bytes
// ("password: [redacted] hunter2", "DB_PASSWORD=[redacted];hunter2") is
// not handled: the value is read through the mask and the parts outside it
// mask (trimMasks), so a planted mask does not shield what follows it.
func handledMask[T text](s T, i int, blankStops bool) bool {
	if !atMask(s, i) {
		return false
	}
	p := i + len(Mask)
	if p == len(s) || (blankStops && (s[p] == ' ' || s[p] == '\t')) {
		return true
	}
	q := skipBlank(s, p)
	return q == len(s) || valueStop(s, i, q)
}

// maxHolderValue bounds the read of a name/value holder's value.
const maxHolderValue = 2 * maxName

// credentialStart reports whether c can start a credential after an auth
// scheme word.
func credentialStart(c byte) bool {
	return c != '\n' && c != '\r' && c != '"' && c != '\'' && c != '`' && c != '\\'
}

// schemeShaped reports whether s[start:end] looks like an auth scheme word:
// a known scheme, or 1 to 24 letters, '-' or '_' starting with a letter
// (ApiKey, SSWS, Splunk, OAuth, GenieKey, Api-Key). Credentials almost
// always hold a digit, so a short credential is not taken for a scheme.
func schemeShaped[T text](s T, start, end int) bool {
	if isScheme(s, start, end) {
		return true
	}
	if end-start > 24 || !(s[start]|0x20 >= 'a' && s[start]|0x20 <= 'z') {
		return false
	}
	for k := start; k < end; k++ {
		c := s[k] | 0x20
		if !(c >= 'a' && c <= 'z') && s[k] != '-' && s[k] != '_' {
			return false
		}
	}
	return true
}

// restOfValue returns the end of an unquoted value that may hold blanks,
// starting at i: see valueStop. Trailing blanks are not part of it. It
// reads through a mask already in the text as one piece; find keeps only
// the parts of a span outside existing masks (trimMasks).
func restOfValue[T text](s T, i int) int {
	e := i
	for e < len(s) {
		if atMask(s, e) {
			e += len(Mask) // one piece: its ']' does not end the value
			continue
		}
		if valueStop(s, i, e) {
			break
		}
		e++
	}
	for e > i && (s[e-1] == ' ' || s[e-1] == '\t') {
		e--
	}
	return e
}

// nextLines returns the end of the line after the one ending at or after
// i, at most 512 bytes on: where a YAML "value:" of a name/value pair can
// be.
func nextLines[T text](s T, i int) int {
	lim := min(len(s), i+512)
	nl := 0
	for k := i; k < lim; k++ {
		if atMask(s, k) {
			return k
		}
		if s[k] == '\n' {
			nl++
			if nl == 2 {
				return k
			}
		}
	}
	return lim
}

// flagValue handles the flags whose value is a secret only in context:
// -u/--user u:<v> and -b/--cookie <v> after curl, -p after mysql/mariadb
// (-p<v> or -p'<v>'), sshpass, or docker/podman login. done reports that
// the flag was one of them.
func flagValue[T text](s T, l, r int, ctx *lineCtx, lineStart int) (st, en int, ok, done bool) {
	n := r - l
	switch {
	case n == 2 && foldEq(s, l, "-u"), n == 6 && foldEq(s, l, "--user"):
		j := r
		if j < len(s) && s[j] == '=' {
			j++
		} else {
			j = skipBlank(s, j)
		}
		// The user part is short: look for its ':' in a bounded read, so a
		// rejected value is never read twice in full ("-u=-u=…", "}-u}-u…").
		vs, ve, _ := valueToMask(s[:min(len(s), j+maxName)], j, false)
		for k := vs; k < ve; k++ {
			if s[k] == ':' {
				_, ve, _ = valueToMask(s, j, false)
				if atMask(s, ve) {
					// -u user:[redacted]: masked by an earlier pass. Resume
					// past the mask, as the first pass resumed past its span.
					return skipValue, ve + len(Mask), false, true
				}
				if ve-(k+1) <= 1 && k > vs && !isMask(s, vs, k) {
					// curl -u <api key>:X or <api key>: — the key is the
					// user part, the password is a placeholder.
					return vs, ve, true, true
				}
				if k+1 < ve {
					return k + 1, ve, true, true
				}
				break
			}
		}
		return 0, 0, false, true
	case (n == 2 && foldEq(s, l, "-b") || n == 8 && foldEq(s, l, "--cookie")) && ctxAt(s, ctx, lineStart, l)&ctxCurl != 0:
		j := skipBlank(s, r)
		if j < len(s) && s[j] == '=' {
			j++
		}
		if atMask(s, j) {
			// A flag value that starts with a mask was masked by an earlier
			// pass (a flag's value may end where another rule's span began).
			return skipValue, j + len(Mask), false, true
		}
		vs, ve, _ := value(s, j, false)
		if ve > vs && !isMask(s, vs, ve) {
			return vs, ve, true, true
		}
		return 0, 0, false, true
	case n >= 2 && s[l+1] == 'p' && s[l] == '-' && (n == 2 || s[l+2] != '-'):
		c := ctxAt(s, ctx, lineStart, l)
		if n > 2 && c&ctxMySQL != 0 { // -p<v>
			if atMask(s, l+2) {
				return skipValue, l + 2 + len(Mask), false, true
			}
			vs, ve, _ := value(s, l+2, false)
			if ve > vs && !isMask(s, vs, ve) {
				return vs, ve, true, true
			}
			return 0, 0, false, true
		}
		if n == 2 && c&(ctxMySQL|ctxSSHPass|ctxLogin) != 0 {
			j := r
			if c&ctxMySQL != 0 && (j >= len(s) || (s[j] != '\'' && s[j] != '"')) {
				return 0, 0, false, true // mysql -p alone prompts
			}
			j = skipBlank(s, j)
			if atMask(s, j) {
				return skipValue, j + len(Mask), false, true
			}
			vs, ve, _ := value(s, j, false)
			if ve > vs && !isMask(s, vs, ve) {
				return vs, ve, true, true
			}
			return 0, 0, false, true
		}
	}
	return 0, 0, false, false
}

// pgpass masks the password field of .pgpass lines
// (host:port:database:user:password: port digits or '*', a host with a
// letter, '.' or '*', no white space), rule pgpass-line. Each line is read
// once.
func pgpass[T text](s T, spans []span) []span {
	// Only a line with a ':' can be one: jump from colon to colon and read
	// each such line once (done is the end of the last line read).
	done := 0
	for c := indexByte(s, 0, ':'); c < len(s); c = indexByte(s, done, ':') {
		ls := lastIndexByte(s, done, c, '\n') + 1
		le := indexByte(s, c, '\n')
		if st, ok := pgpassLine(s, ls, le); ok {
			spans = append(spans, span{st, le})
		}
		if le == len(s) {
			break
		}
		done = le + 1
	}
	return spans
}

// lastIndexByte returns the index of the last c in s[from:to], or from-1.
func lastIndexByte[T text](s T, from, to int, c byte) int {
	for k := to - 1; k >= from; k-- {
		if s[k] == c {
			return k
		}
	}
	return from - 1
}

// indexByte returns the index of the first c in s[from:], or len(s).
func indexByte[T text](s T, from int, c byte) int {
	var k int
	switch v := any(s).(type) {
	case string:
		k = strings.IndexByte(v[from:], c)
	case []byte:
		k = bytes.IndexByte(v[from:], c)
	default:
		for k = from; k < len(s) && s[k] != c; k++ {
		}
		return k
	}
	if k < 0 {
		return len(s)
	}
	return from + k
}

func pgpassLine[T text](s T, ls, le int) (int, bool) {
	for le > ls && s[le-1] == '\r' {
		le--
	}
	field, fs := 0, ls
	hostOK := false
	for k := ls; k < le; k++ {
		c := s[k]
		if c == ' ' || c == '\t' {
			return 0, false
		}
		if field == 0 && (c == '.' || c == '*' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			hostOK = true
		}
		if c != ':' {
			continue
		}
		if k == fs || field == 4 {
			return 0, false
		}
		if field == 1 && !(k-fs == 1 && s[fs] == '*') {
			for q := fs; q < k; q++ {
				if !isDigit(s[q]) {
					return 0, false
				}
			}
		}
		field++
		fs = k + 1
	}
	if field != 4 || !hostOK || fs >= le || index(s, ls, le, Mask) >= 0 {
		// A mask already in the line means another rule masked part of it
		// (a telegram token can join two fields), so its fields are not the
		// ones the first pass saw: masking again would not be idempotent.
		return 0, false
	}
	return fs, true
}
