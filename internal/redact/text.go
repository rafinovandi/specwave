package redact

import (
	"slices"
	"strings"
)

// Mask is the fixed text that replaces every secret. It carries no hint of
// the secret's length or kind (design.md: "[redacted:aws]" was rejected).
const Mask = "[redacted]"

type span struct{ start, end int }

// failpoint, when set by a test, runs at the start of every Event call so
// a test can inject a panic into masking (task 3.2).
var failpoint func()

// Text returns s with every secret replaced by Mask, and the number of
// masked spans. Overlapping or touching matches count as one span. Text
// does no allocation when s holds no trigger. Text treats s as complete;
// the JSON walker masks values the producer cut (K_truncated, summary)
// with the cut rules too, so a token cut at the end still masks.
func Text(s string) (string, int) { return mask(s, false) }

func mask(s string, cut bool) (string, int) {
	spans := find(s, cut)
	if len(spans) == 0 {
		return s, 0
	}
	n := len(s)
	for _, sp := range spans {
		n += len(Mask) - (sp.end - sp.start)
	}
	var b strings.Builder
	b.Grow(n)
	prev := 0
	for _, sp := range spans {
		b.WriteString(s[prev:sp.start])
		b.WriteString(Mask)
		prev = sp.end
	}
	b.WriteString(s[prev:])
	return b.String(), len(spans)
}

// find returns the merged spans to mask, sorted. It reads s once for the
// anchored rules, resuming right after each match, and once more for names
// (assignments). cut enables the cut rules: a provider token, JWT or bearer
// credential running to the end of s masks whatever length it has.
func find[T text](s T, cut bool) []span {
	if len(s) < 3 {
		return nil
	}
	var spans []span
	jwtDead := 0 // no JWT starts before this offset
	var pem pemMemo
	runEnd := 0 // the end of the alphanumeric run i is in, when i < runEnd
	for i := 0; i < len(s); {
		c := s[i]
		if !findStart[c] {
			// Blanks and punctuation start no rule: skip them in one loop.
			for i++; i < len(s) && !findStart[s[i]]; i++ {
			}
			continue
		}
		st, en, ok := 0, 0, false
		next := i + 1
		switch {
		case setAlnum[c]:
			// i is a word start: the first byte of an alphanumeric run, the
			// end of a match, or the byte after a %XX escape. Every rule
			// may start here; inside the run only a strong provider prefix
			// may ("risk-" never starts "sk-", "0ghp_…" does start
			// "ghp_"), so the run is read once and then skipped.
			// A resume point inside a run (after a match) keeps the run's
			// end, so a run is read once however many matches it holds
			// ("AKIA"+16×"A"+"x" repeated).
			if i >= runEnd {
				runEnd = run(s, i+1, setAlnum)
			}
			end := runEnd
			next = end
			if i+1 < len(s) && wordSecond[c].has(s[i+1]) {
				st, en, ok = matchWord(s, i, cut, &jwtDead)
			}
			if !ok && i > 0 && (s[i-1] == '\\' || s[i-1] == '[' || s[i-1] == ';') {
				// Escaped JSON shown as text ("…\nsk-…") or a terminal
				// colour code ("\x1b[1msk-…"): the escape letters are not
				// part of the word after them.
				b := i
				if s[i-1] == '\\' {
					b = escapeEnd(s, i)
				} else {
					b = csiEnd(s, i, end)
				}
				if b > i && b+1 < len(s) && b < end && wordSecond[s[b]].has(s[b+1]) {
					st, en, ok = matchWord(s, b, cut, &jwtDead)
				}
			}
			if !ok && (end-i >= minInWord || (end < len(s) && sepStrong[s[end]]) || (cut && end == len(s))) {
				st, en, ok = matchInWord(s, i, end, cut)
			}
		case c == ':':
			if hasPrefix(s, i, "://") {
				st, en, ok = matchURLCredentials(s, i+3, false)
			} else if i > 0 && isDigit(s[i-1]) {
				st, en, ok = matchTelegram(s, i)
			}
		case c == '-':
			if foldEq(s, i, pemBegin) {
				st, en, ok = matchPrivateKey(s, i, &pem)
			}
		case c == '%':
			if i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
				if foldEq(s, i, "%3a%2f%2f") {
					st, en, ok = matchURLCredentials(s, i+9, true)
				}
				next = i + 3 // an escape ends a word: %3Dsk-… starts a token
			}
		}
		if ok && en > st {
			spans = append(spans, span{st, en})
			// Resume right at the end of the match, even inside an
			// alphanumeric run: AKIA<16> followed by a glued ghp_… must
			// mask both in one pass (idempotence).
			if en > i {
				next = en
			}
		}
		i = next
	}
	anchored := len(spans)
	sortSpans(spans)
	return trimMasks(s, merge(assignments(s, spans[:anchored:anchored], spans)))
}

// trimMasks cuts each of the merged, sorted spans to its parts outside the
// masks already in s. A mask is final: a span that reads through one (a key
// block with a [redacted] line, "password: [redacted] hunter2") masks only
// the text around it, so a second pass, which sees only masks there, finds
// nothing new (idempotence).
func trimMasks[T text](s T, spans []span) []span {
	m := indexMask(s, 0)
	if m < 0 || len(spans) == 0 {
		return spans
	}
	var masks []span
	for ; m >= 0; m = indexMask(s, m+len(Mask)) {
		masks = append(masks, span{m, m + len(Mask)})
	}
	out := make([]span, 0, len(spans)+len(masks))
	k := 0
	for _, sp := range spans {
		for k < len(masks) && masks[k].end <= sp.start {
			k++
		}
		for j := k; j < len(masks) && masks[j].start < sp.end; j++ {
			if masks[j].start > sp.start {
				out = append(out, span{sp.start, masks[j].start})
			}
			sp.start = max(sp.start, masks[j].end)
		}
		if sp.end > sp.start {
			out = append(out, sp)
		}
	}
	return out
}

// findStart marks the bytes where find may start a rule: alphanumerics,
// ':' (URL credentials, telegram), '-' (private key blocks), and '%' (an
// escape, URL-encoded credentials).
var findStart = newSet(func(c byte) bool { return isAlnum(c) || c == ':' || c == '-' || c == '%' })

// matchWord tries every word-start rule at s[at:]: provider prefixes, strong
// and weak, a JWT, a bearer credential, and a Slack webhook path.
func matchWord[T text](s T, at int, cut bool, jwtDead *int) (st, en int, ok bool) {
	c := s[at]
	if at+1 < len(s) && second[c].has(s[at+1]) {
		for _, r := range byFirst[c] {
			if len(r.pre) <= len(s)-at && s[at+1] == r.pre[1] {
				if st, en, ok = matchOne(&providers[r.p], r.pre, s, at, cut); ok {
					return st, en, ok
				}
			}
		}
	}
	if c == 'e' && at >= *jwtDead && hasPrefix(s, at, "eyJ") {
		var dead int
		st, en, ok, dead = matchJWT(s, at, cut)
		if dead > *jwtDead {
			*jwtDead = dead
		}
		if ok {
			return st, en, ok
		}
	}
	if c == 'b' || c == 'B' {
		if st, en, ok = matchBearer(s, at, cut); ok {
			return st, en, ok
		}
	}
	if c == 'h' {
		return matchSlackWebhook(s, at, cut)
	}
	return 0, 0, false
}

// escapeEnd returns the end of the JSON escape whose backslash is s[i-1]
// (\n, \r, \t, \b, \f, \uXXXX), or i when s[i:] does not continue one.
func escapeEnd[T text](s T, i int) int {
	switch s[i] {
	case 'n', 'r', 't', 'b', 'f':
		return i + 1
	case 'u':
		if i+4 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) && isHex(s[i+3]) && isHex(s[i+4]) {
			return i + 5
		}
	}
	return i
}

// csiEnd returns the end of the ANSI CSI sequence (ESC or \u001b, then '[', parameter bytes
// 0x30-0x3F, final byte 0x40-0x7E) whose parameters or final byte start the
// alphanumeric run s[i:end], or i when there is none. The look back is
// bounded, so the cost per run is constant.
func csiEnd[T text](s T, i, end int) int {
	j := i
	for j > 0 && i-j < 32 && s[j-1] >= 0x30 && s[j-1] <= 0x3F {
		j--
	}
	if j < 2 || s[j-1] != '[' {
		return i
	}
	// ESC itself, or its escaped form \u001b in JSON shown as text.
	if s[j-2] != 0x1b && !(j >= 7 && s[j-7] == '\\' && foldEq(s, j-6, "u001b")) {
		return i
	}
	k := i
	for k < end && k-i < 32 && isDigit(s[k]) {
		k++
	}
	if k < end && s[k] >= 0x40 && s[k] <= 0x7E {
		return k + 1
	}
	return i
}

// matchInWord finds the first strong provider token that starts inside the
// alphanumeric run s[i:end], after its first byte. A strong prefix with a
// separator ("ghp_", "sk-ant-") can only start at the end of the run, just
// before the separator, so it costs a few comparisons per run; an
// all-alphanumeric one (AKIA) is searched for only in a run long enough to
// hold the token (or one reaching the end of a cut value).
func matchInWord[T text](s T, i, end int, cut bool) (st, en int, ok bool) {
	st = len(s)
	for _, w := range strongPlain {
		p := &providers[w.p]
		if end-i-1 < len(w.pre)+p.min && !(cut && end == len(s)) {
			continue
		}
		for at := index(s, i+1, end, w.pre); at >= 0 && at < st; at = index(s, at+1, end, w.pre) {
			if a, b, hit := matchOne(p, w.pre, s, at, cut); hit {
				st, en, ok = a, b, true
				break
			}
		}
	}
	if end < len(s) {
		for _, w := range strongBySep[s[end]] {
			at := end - w.head
			if at <= i || at >= st || !hasPrefix(s, at, w.pre) {
				continue
			}
			if a, b, hit := matchOne(&providers[w.p], w.pre, s, at, cut); hit {
				st, en, ok = a, b, true
			}
		}
	}
	if !ok {
		return 0, 0, false
	}
	return st, en, true
}

// sortSpans sorts spans by start.
func sortSpans(spans []span) {
	slices.SortFunc(spans, func(a, b span) int { return a.start - b.start })
}

// merge sorts spans and joins those that overlap or touch.
func merge(spans []span) []span {
	if len(spans) < 2 {
		return spans
	}
	sortSpans(spans)
	out := spans[:1]
	for _, sp := range spans[1:] {
		last := &out[len(out)-1]
		if sp.start <= last.end {
			if sp.end > last.end {
				last.end = sp.end
			}
			continue
		}
		out = append(out, sp)
	}
	return out
}
