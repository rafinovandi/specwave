package openspec

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// FR-26: any version is accepted; only the notice differs.
func TestParseVersion_FR26(t *testing.T) {
	tests := []struct {
		in, version, notice string
	}{
		{"2.2.0\n", "2.2.0", NoticeNone},
		{"1.17.0", "1.17.0", NoticeNone},
		{"1.11.0", "1.11.0", NoticeNone},
		{"v2.0.1", "2.0.1", NoticeNone},
		{"2.2.9", "2.2.9", NoticeNone},
		{"2.3.0", "2.3.0", NoticeNone},
		{"2.3.9", "2.3.9", NoticeNone},
		{"2.3", "2.3", NoticeNone},
		{"2.4.0", "2.4.0", NoticeAboveTested},
		{"2.10.0", "2.10.0", NoticeAboveTested},
		{"3.0.0", "3.0.0", NoticeAboveTested},
		{"3.0.0-beta.1 extra words", "3.0.0", NoticeAboveTested},
		{"1.10.9", "1.10.9", NoticeBelow},
		{"0.23.0", "0.23.0", NoticeBelow},
		{"2.2", "2.2", NoticeNone},
		{"", "", NoticeUnparseable},
		{"openspec version unknown", "", NoticeUnparseable},
		{"\x1b[31merror\x1b[0m", "", NoticeUnparseable},
		{"2.2.0\nUpdate available: 2.4.0", "2.2.0", NoticeNone},
		{"2.3.0\nUpdate available: 2.4.0", "2.3.0", NoticeNone},
	}
	for _, tt := range tests {
		v, n := ParseVersion(tt.in)
		if v != tt.version || n != tt.notice {
			t.Errorf("ParseVersion(%q) = %q, %q; want %q, %q", tt.in, v, n, tt.version, tt.notice)
		}
	}
}

// The stored version is the matched number only: nothing after it, however
// long or whatever bytes it holds, and never a cut multi-byte character.
func TestParseVersionKeepsMatchOnly(t *testing.T) {
	for _, in := range []string{
		"2.2.0-" + strings.Repeat("x", 500),
		"2.2.0" + strings.Repeat("é", 100),
		"2.2.0é",
		"v2.2.0\x00\xff\xfe",
		"2.2.0" + strings.Repeat("\u4e16", 40),
	} {
		v, n := ParseVersion(in)
		if v != "2.2.0" || n != NoticeNone {
			t.Errorf("ParseVersion(%.20q) = %q, %q; want 2.2.0", in, v, n)
		}
		if !utf8.ValidString(v) {
			t.Errorf("version %q is not valid UTF-8", v)
		}
	}
}

// Every recorded version reads without a notice, and the recorded files
// agree with the directory name.
func TestRecordedVersionNotice_FR26(t *testing.T) {
	for _, v := range versions(t) {
		got, notice := ParseVersion(string(fixture(t, v, "version.txt")))
		if got != v || notice != NoticeNone {
			t.Errorf("%s: version.txt parses to %q, %q", v, got, notice)
		}
	}
}

// ADR-009: no OpenSpec markdown is read. The package opens no files at all
// outside tests (it lists directory names only), and names no markdown file.
func TestNoMarkdownReads_ADR009(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	forbidden := []string{"os.ReadFile", "os.Open(", "os.OpenFile", "ioutil", `.md"`, "bufio.NewScanner"}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range forbidden {
			for i, line := range strings.Split(string(b), "\n") {
				trim := strings.TrimSpace(line)
				if strings.HasPrefix(trim, "//") {
					continue
				}
				if strings.Contains(line, bad) {
					t.Errorf("%s:%d uses %q", f, i+1, bad)
				}
			}
		}
	}
}

// ADR-082: Classify returns the band whose word is the notice, and the four
// bands are the four notice words.
func TestClassify_FR26(t *testing.T) {
	tests := []struct {
		in      string
		version string
		band    Band
	}{
		{"1.11.0", "1.11.0", BandSupported},
		{"1.17.0", "1.17.0", BandSupported},
		{"2.2.0", "2.2.0", BandSupported},
		{"2.3.0", "2.3.0", BandSupported},
		{"2.3.7", "2.3.7", BandSupported},
		{"2.4.0", "2.4.0", BandAboveTested},
		{"3.0.0", "3.0.0", BandAboveTested},
		{"1.10.9", "1.10.9", BandBelowFloor},
		{"0.9.0", "0.9.0", BandBelowFloor},
		{"what", "", BandUnreadable},
	}
	for _, tt := range tests {
		v, b := Classify(tt.in)
		if v != tt.version || b != tt.band {
			t.Errorf("Classify(%q) = %q, %q; want %q, %q", tt.in, v, b, tt.version, tt.band)
		}
		if v2, n := ParseVersion(tt.in); v2 != v || n != b.Notice() {
			t.Errorf("ParseVersion(%q) = %q, %q; want the band's notice %q", tt.in, v2, n, b.Notice())
		}
	}
	for band, want := range map[Band]string{
		BandSupported: "", BandBelowFloor: "version_below_supported",
		BandAboveTested: "version_above_tested", BandUnreadable: "version_unknown",
	} {
		if band.Notice() != want {
			t.Errorf("band %q notice = %q, want %q", band, band.Notice(), want)
		}
	}
}

// BandOf puts the boundaries on the minor number.
func TestBandOfBoundaries_FR26(t *testing.T) {
	p := VersionPolicy{Floor: Version{1, 11, 0}, TestedThrough: MajorMinor{2, 3}}
	for _, tt := range []struct {
		v    Version
		want Band
	}{
		{Version{1, 10, 99}, BandBelowFloor},
		{Version{1, 11, 0}, BandSupported},
		{Version{1, 99, 0}, BandSupported},
		{Version{2, 0, 0}, BandSupported},
		{Version{2, 3, 99}, BandSupported},
		{Version{2, 4, 0}, BandAboveTested},
		{Version{3, 0, 0}, BandAboveTested},
		{Version{0, 99, 0}, BandBelowFloor},
	} {
		if got := p.BandOf(tt.v); got != tt.want {
			t.Errorf("BandOf(%v) = %q, want %q", tt.v, got, tt.want)
		}
	}
}

func TestPolicyStrings_FR26(t *testing.T) {
	if got := Policy.Range(); got != "1.11 to 2.3" {
		t.Errorf("Range() = %q", got)
	}
	if got := Policy.Floor.String(); got != "1.11.0" {
		t.Errorf("Floor = %q", got)
	}
	if got := Policy.TestedThrough.String(); got != "2.3" {
		t.Errorf("TestedThrough = %q", got)
	}
}

// ADR-082: the table's Recorded list and the fixture directories are the
// same set; the floor and the tested-through minor each have a recorded
// fixture; every recorded version.txt classifies supported and names its own
// directory; Latest is recorded and inside the tested minor.
func TestRecordedFixturesInRange_FR26(t *testing.T) {
	dirs := versions(t)
	have := map[string]bool{}
	for _, d := range dirs {
		have[d] = true
	}
	want := map[string]bool{}
	for _, r := range Policy.Recorded {
		want[r] = true
		if !have[r] {
			t.Errorf("Policy.Recorded names %s but testdata/openspec/%s/cli does not exist", r, r)
		}
	}
	for _, d := range dirs {
		if !want[d] {
			t.Errorf("testdata/openspec/%s is not in Policy.Recorded", d)
		}
	}
	if !want[Policy.Floor.String()] {
		t.Errorf("the floor %s has no recorded fixture", Policy.Floor)
	}
	var atTop bool
	for _, d := range dirs {
		if v, band := Classify(string(fixture(t, d, "version.txt"))); band != BandSupported || v != d {
			t.Errorf("%s/version.txt classifies %q, %q; want %s supported", d, v, band, d)
		}
		if strings.HasPrefix(d, Policy.TestedThrough.String()+".") {
			atTop = true
		}
	}
	if !atTop {
		t.Errorf("no recorded fixture in the tested-through minor %s", Policy.TestedThrough)
	}
	if !want[Policy.Latest] {
		t.Errorf("Policy.Latest %s is not recorded", Policy.Latest)
	}
	if _, band := Classify(Policy.Latest); band != BandSupported {
		t.Errorf("Policy.Latest %s classifies %q", Policy.Latest, band)
	}
	// Oldest first.
	var prev Version
	for _, r := range Policy.Recorded {
		var v Version
		if _, err := fmt.Sscanf(r, "%d.%d.%d", &v.Major, &v.Minor, &v.Patch); err != nil {
			t.Fatalf("Policy.Recorded %q: %v", r, err)
		}
		if v.Major < prev.Major || v.Major == prev.Major && (v.Minor < prev.Minor || v.Minor == prev.Minor && v.Patch <= prev.Patch) {
			t.Errorf("Policy.Recorded is not oldest first: %v", Policy.Recorded)
		}
		prev = v
	}
}
