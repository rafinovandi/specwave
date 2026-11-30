package openspec

import (
	"regexp"
	"strconv"
	"strings"
)

// The OpenSpec versions Specwave is tested against (FR-26): the first release
// with `status --all --json` through the 2.2 line. A version outside the
// range is never refused; it only gets a notice, and every field the CLI
// does print is still used.
const (
	MinSupportedMajor, MinSupportedMinor = 1, 11
	TestedMaxMajor, TestedMaxMinor       = 2, 2
)

// Notice values for a version outside the tested range, carried in the
// session's OpenSpec status.
const (
	NoticeNone        = ""
	NoticeBelow       = "version_below_supported"
	NoticeAboveTested = "version_above_tested"
	NoticeUnparseable = "version_unknown"
)

var versionRE = regexp.MustCompile(`^v?(\d{1,6})\.(\d{1,6})(?:\.(\d{1,6}))?`)

// ParseVersion reads the first line of `openspec --version` output. It
// returns the version number it matched, without a leading "v" (empty when the
// output holds no version), and the notice for it.
func ParseVersion(out string) (version, notice string) {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0])
	m := versionRE.FindStringSubmatch(line)
	if m == nil {
		return "", NoticeUnparseable
	}
	// The match only: at most three bounded digit runs, so the stored text is
	// short ASCII whatever else the line holds.
	version = strings.TrimPrefix(m[0], "v")
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	switch {
	case major < MinSupportedMajor || major == MinSupportedMajor && minor < MinSupportedMinor:
		return version, NoticeBelow
	case major > TestedMaxMajor || major == TestedMaxMajor && minor > TestedMaxMinor:
		return version, NoticeAboveTested
	}
	return version, NoticeNone
}
