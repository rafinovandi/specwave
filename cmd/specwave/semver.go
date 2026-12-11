package main

import (
	"strconv"
	"strings"
)

// semVersion is a parsed SemVer 2.0.0 version (replace-older-server, design
// D1). Build metadata is dropped: it never affects precedence.
type semVersion struct {
	major, minor, patch uint64
	pre                 []string // dot-separated prerelease identifiers; nil for a release
}

// maxVersionLen bounds what parseSemver looks at; a real version is a few
// bytes, and /healthz answers with at most 4 KiB anyway.
const maxVersionLen = 128

// parseSemver parses MAJOR.MINOR.PATCH[-prerelease][+build] with one
// optional leading "v". Anything else does not parse: "dev" (a plain go
// build), the empty string, "latest", "1.2", "1.2.3.4", a leading zero in a
// numeric part ("01.2.3"), or an empty identifier. Only ASCII letters,
// digits, '-', '.', and '+' can appear in a version that parses, so a parsed
// version is safe to print.
func parseSemver(s string) (semVersion, bool) {
	var v semVersion
	if len(s) > maxVersionLen {
		return v, false
	}
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		build := s[i+1:]
		s = s[:i]
		if !validIdents(build, false) {
			return v, false
		}
	}
	core, pre, hasPre := strings.Cut(s, "-")
	if hasPre {
		if !validIdents(pre, true) {
			return v, false
		}
		v.pre = strings.Split(pre, ".")
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return semVersion{}, false
	}
	nums := [3]*uint64{&v.major, &v.minor, &v.patch}
	for i, p := range parts {
		if !numericIdent(p) {
			return semVersion{}, false
		}
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return semVersion{}, false
		}
		*nums[i] = n
	}
	return v, true
}

// validIdents reports whether s is a non-empty dot-separated list of
// non-empty identifiers of [0-9A-Za-z-]. For a prerelease, numeric
// identifiers must not have a leading zero.
func validIdents(s string, prerelease bool) bool {
	if s == "" {
		return false
	}
	for _, id := range strings.Split(s, ".") {
		if id == "" {
			return false
		}
		for i := 0; i < len(id); i++ {
			c := id[i]
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-') {
				return false
			}
		}
		if prerelease && allDigits(id) && len(id) > 1 && id[0] == '0' {
			return false
		}
	}
	return true
}

// numericIdent is a version core number: digits only, no leading zero.
func numericIdent(s string) bool {
	return s != "" && allDigits(s) && (len(s) == 1 || s[0] != '0')
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

// compare returns -1, 0, or +1 as v is lower than, equal to, or higher than
// w by SemVer 2.0.0 precedence: the numeric core first, then a prerelease
// below its release, then the prerelease identifiers left to right
// (numeric ones numerically and below alphanumeric ones, the others in
// ASCII order, a shorter list below a longer one it prefixes).
func (v semVersion) compare(w semVersion) int {
	for _, d := range [3][2]uint64{{v.major, w.major}, {v.minor, w.minor}, {v.patch, w.patch}} {
		if d[0] != d[1] {
			if d[0] < d[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(v.pre) == 0 && len(w.pre) == 0:
		return 0
	case len(v.pre) == 0:
		return 1
	case len(w.pre) == 0:
		return -1
	}
	for i := 0; i < len(v.pre) && i < len(w.pre); i++ {
		if c := compareIdent(v.pre[i], w.pre[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(v.pre) < len(w.pre):
		return -1
	case len(v.pre) > len(w.pre):
		return 1
	}
	return 0
}

func compareIdent(a, b string) int {
	an, bn := allDigits(a), allDigits(b)
	switch {
	case an && bn:
		// No leading zeros: a longer number is larger.
		if len(a) != len(b) {
			if len(a) < len(b) {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	case an:
		return -1
	case bn:
		return 1
	}
	return strings.Compare(a, b)
}

// olderVersion reports whether running is strictly older than own. Both
// must parse (parseSemver) and neither may be a local build (localBuild);
// "dev", the empty string, a git describe version, or any other version
// that does not parse on either side gives false, so serve attaches and
// status and doctor say nothing (design D1, D7).
func olderVersion(running, own string) bool {
	r, ok := parseSemver(running)
	if !ok || localBuild(r) {
		return false
	}
	o, ok := parseSemver(own)
	if !ok || localBuild(o) {
		return false
	}
	return r.compare(o) < 0
}

// localBuild reports whether v is a version that "git describe --tags
// --always --dirty" stamps (make build, Makefile VERSION): its last
// prerelease identifier ends in "<n>-g<hex>" or "-dirty", or is "dirty"
// (v0.2.0-1-g8a7bed4, v0.2.0-1-g8a7bed4-dirty, v0.2.0-dirty,
// v0.2.0-rc.1-3-gabc1234, and v0.3.0-rc.1-dirty, a dirty tree at an exact
// prerelease tag). Such a build is often newer than the tag it names but
// sorts below it as a SemVer prerelease, so it is treated like "dev":
// never replaced, never the reason to replace (replace-older-server,
// design D1, review rounds 1 and 2).
func localBuild(v semVersion) bool {
	if len(v.pre) == 0 {
		return false
	}
	last := v.pre[len(v.pre)-1]
	if last == "dirty" || strings.HasSuffix(last, "-dirty") {
		return true
	}
	// <n>-g<hex> at the end, after the start or a '-'.
	i := strings.LastIndex(last, "-g")
	if i <= 0 {
		return false
	}
	hex, rest := last[i+2:], last[:i]
	if len(hex) < 4 || strings.Trim(hex, "0123456789abcdef") != "" {
		return false
	}
	if j := strings.LastIndexByte(rest, '-'); j >= 0 {
		rest = rest[j+1:]
	}
	return allDigits(rest)
}

// displayVersion is a version as a CLI may print it: a non-empty string of
// at most maxVersionLen ASCII letters, digits, '.', '+', and '-' (every
// version that parses, and "dev"), else "unknown". A /healthz answer comes
// from whatever holds the port, so its version could carry terminal
// control characters (replace-older-server, review round 1).
func displayVersion(s string) string {
	if s == "" || len(s) > maxVersionLen {
		return "unknown"
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '.' || c == '+' || c == '-') {
			return "unknown"
		}
	}
	return s
}
