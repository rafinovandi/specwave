package main

import (
	"embed"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Allowed is the licence policy (CLAUDE.md, TRD §10): SPDX identifiers a
// dependency may be distributed under. Anything else fails the check.
var Allowed = map[string]bool{
	"MIT":          true,
	"BSD-2-Clause": true,
	"BSD-3-Clause": true,
	"Apache-2.0":   true,
	"ISC":          true,
}

//go:embed templates/*.txt
var templateFS embed.FS

// templateFiles maps each embedded template to the SPDX id a full match
// proves. An empty id marks boilerplate that is accepted as covered text but
// grants nothing on its own (the Apache "END OF TERMS AND CONDITIONS" line,
// which some copies omit, and the "how to apply" appendix).
//
// Order matters: longer texts are matched first so that, for example, the
// BSD-3-Clause text is not partly consumed as BSD-2-Clause.
var templateFiles = []struct {
	file string
	spdx string
}{
	{"apache-2.0.txt", "Apache-2.0"},
	{"apache-2.0-end.txt", ""},
	{"apache-2.0-appendix.txt", ""},
	{"apache-2.0-header.txt", "Apache-2.0"},
	{"bsd-3-clause.txt", "BSD-3-Clause"},
	{"bsd-2-clause.txt", "BSD-2-Clause"},
	{"mit.txt", "MIT"},
	{"isc.txt", "ISC"},
}

// tplToken is one template element: a literal word, or a gap of up to wild
// arbitrary words (written {W:n} in the template files) for names that vary
// between projects, such as the copyright holder.
type tplToken struct {
	word string
	wild int
}

type template struct {
	name   string
	spdx   string
	tokens []tplToken
}

var templates = mustLoadTemplates()

var wildRE = regexp.MustCompile(`\{W:(\d+)\}`)

func mustLoadTemplates() []template {
	out := make([]template, 0, len(templateFiles))
	for _, tf := range templateFiles {
		raw, err := templateFS.ReadFile("templates/" + tf.file)
		if err != nil {
			panic(err)
		}
		t, err := parseTemplate(tf.file, tf.spdx, string(raw))
		if err != nil {
			panic(err)
		}
		out = append(out, t)
	}
	return out
}

func parseTemplate(name, spdx, raw string) (template, error) {
	t := template{name: name, spdx: spdx}
	rest := raw
	for {
		loc := wildRE.FindStringSubmatchIndex(rest)
		if loc == nil {
			break
		}
		for _, w := range words(rest[:loc[0]]) {
			t.tokens = append(t.tokens, tplToken{word: w})
		}
		n, err := strconv.Atoi(rest[loc[2]:loc[3]])
		if err != nil || n <= 0 {
			return t, fmt.Errorf("template %s: bad wildcard %q", name, rest[loc[0]:loc[1]])
		}
		t.tokens = append(t.tokens, tplToken{wild: n})
		rest = rest[loc[1]:]
	}
	for _, w := range words(rest) {
		t.tokens = append(t.tokens, tplToken{word: w})
	}
	if len(t.tokens) == 0 || t.tokens[0].wild > 0 || t.tokens[len(t.tokens)-1].wild > 0 {
		return t, fmt.Errorf("template %s: must start and end with a literal word", name)
	}
	return t, nil
}

var wordRE = regexp.MustCompile(`[a-z0-9]+(?:\.[0-9]+)*`)

// words normalises licence text to a word sequence: lower case, punctuation
// and layout dropped, "©" read as "copyright", and list markers dropped so
// "1.", "(2)", "(a)", and "(iii)" do not matter (some copies omit them).
// That means bare one- or two-digit numbers, single letters, and the roman
// numerals ii to iv. Version numbers such as "2.0" and years survive.
func words(s string) []string {
	s = strings.ToLower(strings.ReplaceAll(s, "©", " copyright "))
	all := wordRE.FindAllString(s, -1)
	out := all[:0]
	for _, w := range all {
		if len(w) == 1 || (len(w) == 2 && isDigits(w)) || w == "ii" || w == "iii" || w == "iv" {
			continue
		}
		out = append(out, w)
	}
	return out
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

type textWord struct {
	w    string
	line int
}

// forbiddenMarkers are phrases that name a licence outside the policy. Any
// one of them anywhere in a licence or notice file fails the module, even when
// it is allowlisted: dual-licensed code with a copyleft option needs an
// explicit decision, not an allowlist line.
var forbiddenMarkers = []string{
	"general public license", "general public licence",
	"gnu", "gpl", "lgpl", "agpl",
	"mozilla public license", "eclipse public license",
	"common development and distribution license",
	"server side public license", "business source license",
	"commons clause", "elastic license", "creative commons",
	"european union public licence", "open software license",
	"artistic license", "sleepycat",
}

// titleLines are headings accepted as leftover text in a licence file.
var titleLines = func() map[string]bool {
	raw := []string{
		"license", "licence", "copyright", "copyright notice",
		"mit", "mit license", "the mit license", "the mit license (mit)", "mit license (mit)", "license (mit)",
		"mit license (expat)", "expat license",
		"isc", "isc license", "the isc license", "isc license (isc)",
		"apache license", "the apache license", "apache license 2.0", "apache license, version 2.0",
		"apache 2.0", "apache-2.0", "apache license version 2.0",
		"bsd license", "bsd 2-clause license", "bsd 3-clause license",
		"the bsd 2-clause license", "the bsd 3-clause license",
		"2-clause bsd license", "3-clause bsd license",
		"the 2-clause bsd license", "the 3-clause bsd license",
		"bsd-2-clause", "bsd-3-clause",
		"all rights reserved",
	}
	m := map[string]bool{}
	for _, r := range raw {
		m[strings.Join(words(r), " ")] = true
	}
	return m
}()

// FileKind says how strictly a file is judged.
type FileKind int

const (
	// KindLicence files (LICENSE, COPYING, ...) must consist only of
	// allowed licence texts, copyright lines, and headings.
	KindLicence FileKind = iota
	// KindNotice files (NOTICE) carry free-form attribution; they are only
	// scanned for forbidden licence names.
	KindNotice
)

// FileResult is the verdict for one file.
type FileResult struct {
	Path         string
	Kind         FileKind
	Licences     []string // allowed SPDX ids proven by full-text matches
	Forbidden    []string // forbidden markers or SPDX ids found
	Unrecognised []string // leftover lines, "line N: text"
}

// Clean reports whether the file needs no human review.
func (r FileResult) Clean() bool {
	if len(r.Forbidden) > 0 {
		return false
	}
	if r.Kind == KindNotice {
		return true
	}
	return len(r.Licences) > 0 && len(r.Unrecognised) == 0
}

var (
	spdxRE      = regexp.MustCompile(`(?i)SPDX-License-Identifier:\s*(.+)$`)
	copyrightRE = regexp.MustCompile(`(?i)^\W*(copyright|\(c\)|©)`)
	spdxIDRE    = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9.+-]*`)
)

// Classify judges the text of one file.
func Classify(path string, kind FileKind, text string) FileResult {
	res := FileResult{Path: path, Kind: kind}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")

	var tw []textWord
	for i, l := range lines {
		for _, w := range words(l) {
			tw = append(tw, textWord{w: w, line: i})
		}
	}

	licences := map[string]bool{}
	forbidden := map[string]bool{}

	joined := " " + joinWords(tw) + " "
	for _, m := range forbiddenMarkers {
		if strings.Contains(joined, " "+m+" ") {
			forbidden[m] = true
		}
	}

	covered := make([]bool, len(tw))
	for _, t := range templates {
		for i := 0; i < len(tw); i++ {
			if covered[i] || tw[i].w != t.tokens[0].word {
				continue
			}
			end, ok := matchAt(tw, covered, i, t.tokens)
			if !ok {
				continue
			}
			for j := i; j < end; j++ {
				covered[j] = true
			}
			if t.spdx != "" {
				licences[t.spdx] = true
			}
			i = end - 1
		}
	}

	// Leftover words, grouped by line.
	left := map[int][]string{}
	for i, w := range tw {
		if !covered[i] {
			left[w.line] = append(left[w.line], w.w)
		}
	}

	continuation := 0 // lines still accepted as part of a copyright statement
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			continuation = 0
			continue
		}
		lw := left[i]
		if len(lw) == 0 {
			continuation = 0
			continue
		}
		if m := spdxRE.FindStringSubmatch(l); m != nil {
			ids, bad := spdxIDs(m[1])
			for _, id := range ids {
				licences[id] = true
			}
			for _, b := range bad {
				forbidden["SPDX "+b] = true
			}
			continue
		}
		s := strings.Join(lw, " ")
		switch {
		case lw[0] == "copyright", copyrightRE.MatchString(l):
			continuation = 2
		case strings.HasPrefix(s, "all rights reserved"), titleLines[s]:
			// heading or rights line
		case continuation > 0 && len(lw) <= 8:
			continuation--
		default:
			res.Unrecognised = append(res.Unrecognised,
				fmt.Sprintf("line %d: %s", i+1, strings.TrimSpace(l)))
			continuation = 0
		}
	}

	res.Licences = sortedKeys(licences)
	res.Forbidden = sortedKeys(forbidden)
	return res
}

// matchAt matches template tokens against text starting at i, using only
// words not yet covered by an earlier match. It returns the end index.
func matchAt(text []textWord, covered []bool, i int, tpl []tplToken) (int, bool) {
	for k, t := range tpl {
		if t.wild > 0 {
			for n := 0; n <= t.wild && i+n <= len(text); n++ {
				if n > 0 && covered[i+n-1] {
					break
				}
				if end, ok := matchAt(text, covered, i+n, tpl[k+1:]); ok {
					return end, true
				}
			}
			return 0, false
		}
		if i >= len(text) || covered[i] || text[i].w != t.word {
			return 0, false
		}
		i++
	}
	return i, true
}

// spdxIDs splits an SPDX expression into allowed and other identifiers.
// Every identifier must be allowed; "MIT OR GPL-2.0" is not accepted.
func spdxIDs(expr string) (ok, bad []string) {
	expr = strings.NewReplacer("(", " ", ")", " ").Replace(expr)
	for _, f := range strings.Fields(expr) {
		switch strings.ToUpper(f) {
		case "AND", "OR", "WITH":
			continue
		}
		f = spdxIDRE.FindString(f) // drop comment and markup noise: "-->", "*/", "`"
		if f == "" {
			continue
		}
		if Allowed[f] {
			ok = append(ok, f)
		} else {
			bad = append(bad, f)
		}
	}
	return ok, bad
}

func joinWords(tw []textWord) string {
	var b strings.Builder
	for i, w := range tw {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(w.w)
	}
	return b.String()
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
