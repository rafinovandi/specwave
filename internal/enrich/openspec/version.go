package openspec

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Version is an OpenSpec CLI version number.
type Version struct{ Major, Minor, Patch int }

// String returns "major.minor.patch".
func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// MajorMinor is a version without its patch number: the unit the tested range
// is written in, so a patch release of a tested minor never warns.
type MajorMinor struct{ Major, Minor int }

// String returns "major.minor".
func (m MajorMinor) String() string { return fmt.Sprintf("%d.%d", m.Major, m.Minor) }

// VersionPolicy is the one table that answers which OpenSpec versions
// Specwave supports (FR-26, ADR-082). The poller classifies the CLI version
// from it once per session and `specwave doctor` classifies from the same
// table, so the two can never disagree. The version is metadata for a notice
// only (ADR-047): no band disables a feature or changes how CLI JSON is read.
type VersionPolicy struct {
	// Floor is the oldest supported release: the first with
	// `openspec status --all --json`, which every cycle runs (1.11.0, release
	// notes of 2026-08-26).
	Floor Version
	// TestedThrough is the newest minor Specwave is tested with. Every patch
	// of it is supported; the next minor is "above tested" until this table is
	// bumped together with a recorded fixture set.
	TestedThrough MajorMinor
	// Latest is the newest release the fixtures were recorded from.
	Latest string
	// Recorded lists the versions with a directory under testdata/openspec,
	// oldest first. A test keeps this list and the directories equal.
	Recorded []string
}

// Policy is the OpenSpec version policy. To support a new minor: record its
// fixtures under testdata/openspec/<version>, then edit this table, the
// `openspec.notice.*` strings in web/src/i18n, and the README range together.
var Policy = VersionPolicy{
	Floor:         Version{1, 11, 0},
	TestedThrough: MajorMinor{2, 3},
	Latest:        "2.3.0",
	Recorded:      []string{"1.11.0", "1.17.0", "2.2.0", "2.3.0"},
}

// Range returns the supported range as two major.minor numbers, for example
// "1.11 to 2.3". The notice strings, doctor, and the README write it the
// same way.
func (p VersionPolicy) Range() string {
	return fmt.Sprintf("%d.%d to %s", p.Floor.Major, p.Floor.Minor, p.TestedThrough)
}

// Band is where a CLI version falls in the policy. Its value is the notice
// word the session status carries ("" when supported).
type Band string

// The four bands (the wire words of Notice* are unchanged).
const (
	BandSupported   Band = NoticeNone        // within the range: no notice
	BandBelowFloor  Band = NoticeBelow       // older than the floor
	BandAboveTested Band = NoticeAboveTested // newer than the tested minor
	BandUnreadable  Band = NoticeUnparseable // no version number to read
)

// Notice returns the band's notice word.
func (b Band) Notice() string { return string(b) }

// Notice values for a version outside the supported range, carried in the
// session's OpenSpec status.
const (
	NoticeNone        = ""
	NoticeBelow       = "version_below_supported"
	NoticeAboveTested = "version_above_tested"
	NoticeUnparseable = "version_unknown"
)

// BandOf classifies a version number. Boundaries are on the minor number: a
// patch of the tested minor is supported, the next minor and any later major
// are above tested.
func (p VersionPolicy) BandOf(v Version) Band {
	switch {
	case v.Major < p.Floor.Major || v.Major == p.Floor.Major && v.Minor < p.Floor.Minor:
		return BandBelowFloor
	case v.Major > p.TestedThrough.Major || v.Major == p.TestedThrough.Major && v.Minor > p.TestedThrough.Minor:
		return BandAboveTested
	}
	return BandSupported
}

var versionRE = regexp.MustCompile(`^v?(\d{1,6})\.(\d{1,6})(?:\.(\d{1,6}))?`)

// Classify reads the first line of `openspec --version` output. It returns
// the version number it matched, without a leading "v" (empty when the output
// holds no version), and the band for it under Policy.
func Classify(out string) (version string, band Band) {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0])
	m := versionRE.FindStringSubmatch(line)
	if m == nil {
		return "", BandUnreadable
	}
	// The match only: at most three bounded digit runs, so the stored text is
	// short ASCII whatever else the line holds.
	version = strings.TrimPrefix(m[0], "v")
	v := Version{}
	v.Major, _ = strconv.Atoi(m[1])
	v.Minor, _ = strconv.Atoi(m[2])
	if m[3] != "" {
		v.Patch, _ = strconv.Atoi(m[3])
	}
	return version, Policy.BandOf(v)
}

// ParseVersion is Classify with the band as its notice word: what the poller
// stores in the session status.
func ParseVersion(out string) (version, notice string) {
	v, b := Classify(out)
	return v, b.Notice()
}
