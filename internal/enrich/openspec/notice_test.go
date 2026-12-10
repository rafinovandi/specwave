package openspec

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// i18nDir holds the dashboard's message catalogues, one <lang>.json per
// language (FR-82: English and Bahasa Indonesia).
var i18nDir = filepath.Join("..", "..", "..", "web", "src", "i18n")

// rangeJoin is the word each catalogue writes between the two ends of the
// supported range. English writes the range as Policy.Range() does
// ("1.11 to 2.3"), the wording `specwave doctor` prints.
var rangeJoin = map[string]string{"en": "to", "id": "sampai"}

// rangeNoticeKeys are the notices that name the supported range (ADR-082,
// design D4). version_unknown has no version to compare, so it names none.
var rangeNoticeKeys = []string{
	"openspec.notice." + NoticeBelow,
	"openspec.notice." + NoticeAboveTested,
}

// versionNumber matches a version number written in a message.
var versionNumber = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?`)

// rangeNoticeProblems lists what keeps one catalogue's range notices from
// naming the range of p: a language with no range word, a missing key, no
// "<floor> <join> <tested-through>" phrase, or a version number that is not
// one of the table's own (a stale end left behind by a bump).
func rangeNoticeProblems(p VersionPolicy, lang string, msgs map[string]string) []string {
	join, ok := rangeJoin[lang]
	if !ok {
		return []string{fmt.Sprintf("%s.json: no range word for this language; add it to rangeJoin", lang)}
	}
	floor := fmt.Sprintf("%d.%d", p.Floor.Major, p.Floor.Minor)
	top := p.TestedThrough.String()
	phrase := floor + " " + join + " " + top
	allowed := map[string]bool{floor: true, p.Floor.String(): true, top: true, p.Latest: true}
	var out []string
	for _, key := range rangeNoticeKeys {
		s, ok := msgs[key]
		if !ok {
			out = append(out, fmt.Sprintf("%s.json: %s is missing", lang, key))
			continue
		}
		if !strings.Contains(s, phrase) {
			out = append(out, fmt.Sprintf("%s.json: %s does not name the range %q: %q", lang, key, phrase, s))
		}
		for _, n := range versionNumber.FindAllString(s, -1) {
			if !allowed[n] {
				out = append(out, fmt.Sprintf("%s.json: %s names %s, which is not in the range %q", lang, key, n, phrase))
			}
		}
	}
	return out
}

// readCatalogues returns every web/src/i18n/<lang>.json as a flat message
// map keyed by language; English and Bahasa Indonesia must both be there.
func readCatalogues(t *testing.T) map[string]map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(i18nDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	cats := map[string]map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var msgs map[string]string
		if err := json.Unmarshal(b, &msgs); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		cats[strings.TrimSuffix(filepath.Base(f), ".json")] = msgs
	}
	for _, lang := range []string{"en", "id"} {
		if cats[lang] == nil {
			t.Fatalf("%s.json not found in %s (FR-82 ships English and Bahasa Indonesia)", lang, i18nDir)
		}
	}
	return cats
}

// FR-26, FR-82, ADR-082 (design D4): the two range notices of every
// dashboard catalogue name the supported range from Policy and no other
// version number, so bumping the table fails here until the strings follow.
func TestNoticeStringsNameRange(t *testing.T) {
	cats := readCatalogues(t)
	langs := make([]string, 0, len(cats))
	for lang := range cats {
		langs = append(langs, lang)
	}
	sort.Strings(langs)

	t.Run("catalogues", func(t *testing.T) {
		for _, lang := range langs {
			for _, problem := range rangeNoticeProblems(Policy, lang, cats[lang]) {
				t.Error(problem)
			}
		}
		// English writes the range exactly as doctor's Policy.Range().
		if en := fmt.Sprintf("%d.%d %s %s", Policy.Floor.Major, Policy.Floor.Minor, rangeJoin["en"], Policy.TestedThrough); en != Policy.Range() {
			t.Errorf("English range %q differs from Policy.Range() %q", en, Policy.Range())
		}
	})

	// The check can fail: a moved table, a stale number, a missing key, and
	// a language with no range word are each reported.
	t.Run("negative control", func(t *testing.T) {
		nextMinor, nextFloor, nextMajor := Policy, Policy, Policy
		nextMinor.TestedThrough.Minor++
		nextFloor.Floor.Minor++
		nextMajor.TestedThrough = MajorMinor{Policy.TestedThrough.Major + 1, 0}
		for _, moved := range []VersionPolicy{nextMinor, nextFloor, nextMajor} {
			for _, lang := range langs {
				if len(rangeNoticeProblems(moved, lang, cats[lang])) == 0 {
					t.Errorf("%s.json passes under the moved range %s", lang, moved.Range())
				}
			}
		}
		stale := map[string]string{}
		for _, key := range rangeNoticeKeys {
			stale[key] = "OpenSpec {version}. Specwave supports OpenSpec " + Policy.Range() + ", tested with 99.99.0."
		}
		if got := rangeNoticeProblems(Policy, "en", stale); len(got) != len(rangeNoticeKeys) {
			t.Errorf("stale version number: %d problems, want %d: %q", len(got), len(rangeNoticeKeys), got)
		}
		if got := rangeNoticeProblems(Policy, "en", map[string]string{}); len(got) != len(rangeNoticeKeys) {
			t.Errorf("missing keys: %d problems, want %d: %q", len(got), len(rangeNoticeKeys), got)
		}
		if got := rangeNoticeProblems(Policy, "xx", cats["en"]); len(got) != 1 {
			t.Errorf("language with no range word: %q, want one problem", got)
		}
	})
}
