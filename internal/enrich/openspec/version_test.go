package openspec

import (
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
		{"2.3.0", "2.3.0", NoticeAboveTested},
		{"3.0.0", "3.0.0", NoticeAboveTested},
		{"3.0.0-beta.1 extra words", "3.0.0", NoticeAboveTested},
		{"1.10.9", "1.10.9", NoticeBelow},
		{"0.23.0", "0.23.0", NoticeBelow},
		{"2.2", "2.2", NoticeNone},
		{"", "", NoticeUnparseable},
		{"openspec version unknown", "", NoticeUnparseable},
		{"\x1b[31merror\x1b[0m", "", NoticeUnparseable},
		{"2.2.0\nUpdate available: 2.3.0", "2.2.0", NoticeNone},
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

// Every recorded version reads without a notice except versions outside the
// tested range, and the recorded files agree with the directory name.
func TestRecordedVersionNotice(t *testing.T) {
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
