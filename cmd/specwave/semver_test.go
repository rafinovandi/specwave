package main

import (
	"strings"
	"testing"
)

// TestParseSemver covers what parses as SemVer 2.0.0 and what does not
// (replace-older-server, task 2.1, design D1).
func TestParseSemver(t *testing.T) {
	good := []string{
		"0.1.0", "0.2.0", "v0.2.0", "1.2.3", "10.20.30", "0.2.0-rc.1", "1.0.0-alpha",
		"1.0.0-alpha.1", "1.0.0-0.3.7", "1.0.0-x.7.z.92", "1.0.0-x-y-z.--", "0.2.0+abc",
		"1.0.0-alpha+001", "1.0.0+20130313144700", "1.0.0-beta+exp.sha.5114f85", "0.0.0-itest",
		"18446744073709551615.0.0",
	}
	for _, s := range good {
		if _, ok := parseSemver(s); !ok {
			t.Errorf("parseSemver(%q) did not parse", s)
		}
	}
	bad := []string{
		"dev", "", "latest", "1.2", "1.2.3.4", "01.2.3", "1.02.3", "1.2.03", "v", "vv1.2.3",
		"1.2.3-", "1.2.3+", "1.2.3-01", "1.2.3-a..b", "1.2.3+a..b", "1.2.3-a_b", "1.2.3 ",
		" 1.2.3", "1.2.-3", "-1.2.3", "1.2.3-é", "18446744073709551616.0.0", "V1.2.3",
		"1.2.3\n", "1.2.3-rc.1\x1b[0m", strings.Repeat("1", maxVersionLen) + ".0.0",
	}
	for _, s := range bad {
		if v, ok := parseSemver(s); ok {
			t.Errorf("parseSemver(%q) = %+v, want no parse", s, v)
		}
	}
}

// TestSemverCompare checks SemVer 2.0.0 precedence, including the order
// example of the specification (section 11) and the cases task 2.1 names.
func TestSemverCompare(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.2.0", -1},
		{"0.2.0", "0.1.0", 1},
		{"0.2.0-rc.1", "0.2.0", -1},
		{"0.2.0-rc.2", "0.2.0-rc.10", -1},
		{"v0.2.0", "0.2.0+abc", 0},
		{"0.2.0+a", "0.2.0+b", 0},
		{"1.0.0", "2.0.0", -1},
		{"2.0.0", "2.1.0", -1},
		{"2.1.0", "2.1.1", -1},
		{"0.9.9", "0.10.0", -1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-alpha.beta", "1.0.0-beta", -1},
		{"1.0.0-beta", "1.0.0-beta.2", -1},
		{"1.0.0-beta.2", "1.0.0-beta.11", -1},
		{"1.0.0-beta.11", "1.0.0-rc.1", -1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0-rc.1", "1.0.0-rc.1", 0},
		{"1.0.0-1", "1.0.0-a", -1},
		{"1.0.0-a", "1.0.0-1", 1},
		{"1.0.0-B", "1.0.0-a", -1}, // ASCII order
		{"0.0.0-itest", "0.2.0", -1},
	}
	for _, tt := range tests {
		a, okA := parseSemver(tt.a)
		b, okB := parseSemver(tt.b)
		if !okA || !okB {
			t.Fatalf("parse %q %v, %q %v", tt.a, okA, tt.b, okB)
		}
		if got := a.compare(b); got != tt.want {
			t.Errorf("compare(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
		if got := b.compare(a); got != -tt.want {
			t.Errorf("compare(%q, %q) = %d, want %d", tt.b, tt.a, got, -tt.want)
		}
	}
}

// TestOlderVersion is the serve, status, and doctor decision: strictly
// older and both parse (design D1, D7).
func TestOlderVersion(t *testing.T) {
	tests := []struct {
		running, own string
		want         bool
	}{
		{"0.1.0", "0.2.0", true},
		{"0.2.0-rc.1", "0.2.0", true},
		{"v0.1.0", "0.2.0+build", true},
		{"0.2.0", "0.2.0", false},
		{"0.2.0", "v0.2.0+other", false},
		{"0.2.0", "0.1.0", false},
		{"0.2.0", "0.2.0-rc.1", false},
		{"dev", "0.2.0", false},
		{"", "0.2.0", false},
		{"latest", "0.2.0", false},
		{"0.1.0", "dev", false},
		{"0.1.0", "", false},
		{"dev", "dev", false},
		// A git describe version (make build, review round 1, F1) is a
		// local build: never older, never the reason to replace.
		{"v0.2.0-1-g8a7bed4", "0.2.0", false},
		{"0.2.0", "v0.2.0-1-g8a7bed4", false},
		{"v0.2.0-1-g8a7bed4-dirty", "0.2.0", false},
		{"0.2.0", "v0.2.0-1-g8a7bed4-dirty", false},
		{"v0.2.0-dirty", "0.2.0", false},
		{"0.2.0", "v0.2.0-dirty", false},
		{"v0.2.0-rc.1-3-gabc1234", "0.2.0", false},
		{"0.2.0", "v0.2.0-rc.1-3-gabc1234", false},
		{"0.1.0", "v0.2.0-1-g8a7bed4", false},
		{"v0.1.0-4-gdeadbee", "0.2.0", false},
		// A dirty tree at an exact prerelease tag (review round 2, F2).
		{"v0.3.0-rc.1-dirty", "0.3.0", false},
		{"0.2.0", "v0.3.0-rc.1-dirty", false},
		{"0.3.0-rc.2", "v0.3.0-rc.1-dirty", false},
		{"v0.3.0-rc.1-dirty", "0.3.0-rc.2", false},
		// Prereleases that only look alike still compare.
		{"0.2.0-rc.1", "0.2.0-rc.2", true},
		{"0.2.0-beta-2-gamma", "0.2.0", true},
		{"0.2.0-1-g", "0.2.0", true},
		{"0.2.0-x-gabcd", "0.2.0", true},
		{"0.2.0-dirtyish", "0.2.0", true},
	}
	for _, tt := range tests {
		if got := olderVersion(tt.running, tt.own); got != tt.want {
			t.Errorf("olderVersion(%q, %q) = %v, want %v", tt.running, tt.own, got, tt.want)
		}
	}
}

// TestLocalBuild covers the git describe forms (review round 1, F1).
func TestLocalBuild(t *testing.T) {
	tests := []struct {
		v    string
		want bool
	}{
		{"v0.2.0-1-g8a7bed4", true},
		{"0.2.0-12-g8a7bed4", true},
		{"v0.2.0-1-g8a7bed4-dirty", true},
		{"v0.2.0-dirty", true},
		{"v0.2.0-rc.1-3-gabc1234", true},
		{"v0.2.0-rc.1-3-gabc1234-dirty", true},
		{"v0.2.0-rc.1.dirty", true},
		// git describe at an exact prerelease tag with a dirty tree
		// (review round 2, F2): the last identifier is "1-dirty".
		{"v0.2.0-rc.1-dirty", true},
		{"v0.3.0-beta.2-dirty", true},
		{"0.2.0-x-dirty", true},
		{"0.2.0", false},
		{"0.2.0+1.g8a7bed4", false},
		{"0.2.0-rc.1", false},
		{"0.2.0-1-g", false},
		{"0.2.0-1-gabc", false},
		{"0.2.0-1-gABCD", false},
		{"0.2.0-x-gabcd", false},
		{"0.2.0-beta-2-gamma", false},
		{"0.2.0-dirtyish", false},
		{"0.2.0--gabcd", false},
	}
	for _, tt := range tests {
		v, ok := parseSemver(tt.v)
		if !ok {
			t.Fatalf("parseSemver(%q) did not parse", tt.v)
		}
		if got := localBuild(v); got != tt.want {
			t.Errorf("localBuild(%q) = %v, want %v", tt.v, got, tt.want)
		}
	}
}

// TestDisplayVersion (review round 1): only a plain version is printed.
func TestDisplayVersion(t *testing.T) {
	tests := []struct{ in, want string }{
		{"0.2.0", "0.2.0"},
		{"v0.2.0-1-g8a7bed4-dirty", "v0.2.0-1-g8a7bed4-dirty"},
		{"0.2.0+build.5", "0.2.0+build.5"},
		{"dev", "dev"},
		{"", "unknown"},
		{"0.2.0\x1b[31m", "unknown"},
		{"0.2.0\n", "unknown"},
		{"0.2.0 ", "unknown"},
		{"0.2.0-é", "unknown"},
		{strings.Repeat("1", maxVersionLen+1), "unknown"},
	}
	for _, tt := range tests {
		if got := displayVersion(tt.in); got != tt.want {
			t.Errorf("displayVersion(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
