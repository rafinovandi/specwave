package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// Entry is one reviewed exception: a module version whose licence files the
// classifier cannot prove clean on its own, with the licence a human read.
type Entry struct {
	Module  string // module path
	Version string // exact version; an upgrade needs a new review
	Expr    string // SPDX expression; every identifier must be Allowed
	Reason  string
	Line    int
}

// Key is the module@version string the entry applies to.
func (e Entry) Key() string { return e.Module + "@" + e.Version }

// ParseAllowlist reads lines of the form
//
//	module@version | SPDX expression | reason
//
// Blank lines and lines starting with '#' are ignored. An entry naming a
// licence outside the policy is an error: the allowlist settles ambiguity,
// it cannot widen the policy.
func ParseAllowlist(r io.Reader) (map[string]Entry, error) {
	out := map[string]Entry{}
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 3 {
			return nil, fmt.Errorf("line %d: want \"module@version | SPDX expression | reason\"", n)
		}
		mv := strings.TrimSpace(parts[0])
		expr := strings.TrimSpace(parts[1])
		reason := strings.TrimSpace(parts[2])
		at := strings.LastIndex(mv, "@")
		if at <= 0 || at == len(mv)-1 || strings.ContainsAny(mv, " \t") {
			return nil, fmt.Errorf("line %d: %q is not module@version", n, mv)
		}
		ok, bad := spdxIDs(expr)
		if len(bad) > 0 {
			return nil, fmt.Errorf("line %d: %s is not an allowed licence (allowed: MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0, ISC)", n, strings.Join(bad, ", "))
		}
		if len(ok) == 0 {
			return nil, fmt.Errorf("line %d: empty SPDX expression", n)
		}
		if reason == "" {
			return nil, fmt.Errorf("line %d: a reason is required", n)
		}
		e := Entry{Module: mv[:at], Version: mv[at+1:], Expr: expr, Reason: reason, Line: n}
		if _, dup := out[e.Key()]; dup {
			return nil, fmt.Errorf("line %d: duplicate entry for %s", n, e.Key())
		}
		out[e.Key()] = e
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
