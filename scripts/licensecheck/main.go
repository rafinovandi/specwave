// Command licensecheck fails when a Go module compiled into the binary or its
// tests is not licensed MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0, or ISC
// (the dependency policy in CLAUDE.md and TRD §10). `make lint` runs it.
//
// It needs no tool beyond the go command and works offline once modules are
// in the module cache:
//
//  1. `go list -deps -test -json ./...` names every module that provides a
//     package to the build or the tests (modules that only appear in the
//     requirement graph ship no code and are not checked).
//  2. Every LICENSE/LICENCE/COPYING/UNLICENSE file in the module directory
//     (skipping testdata and nested modules) must consist only of known
//     licence texts, copyright lines, and headings. NOTICE files are only
//     scanned for forbidden licence names.
//  3. A module whose files cannot be proven clean fails unless allowlist.txt
//     has a reviewed entry for that exact module@version. Forbidden licence
//     names (GPL, LGPL, AGPL, MPL, ...) fail even with an entry.
//
// Usage:
//
//	go run ./scripts/licensecheck [-C dir] [-allowlist file] [-v]
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("licensecheck", flag.ContinueOnError)
	fl.SetOutput(stderr)
	dir := fl.String("C", ".", "module root to check")
	allowPath := fl.String("allowlist", "", "allowlist file (default <dir>/scripts/licensecheck/allowlist.txt)")
	verbose := fl.Bool("v", false, "print every module, not only problems")
	if err := fl.Parse(args); err != nil {
		return 2
	}
	if *allowPath == "" {
		*allowPath = filepath.Join(*dir, "scripts", "licensecheck", "allowlist.txt")
	}

	allow, err := loadAllowlist(*allowPath)
	if err != nil {
		fmt.Fprintf(stderr, "licensecheck: %s: %v\n", *allowPath, err)
		return 1
	}
	mods, err := listModules("go", *dir)
	if err != nil {
		fmt.Fprintf(stderr, "licensecheck: %v\n", err)
		return 1
	}
	return report(mods, allow, stdout, stderr, *verbose)
}

func loadAllowlist(path string) (map[string]Entry, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseAllowlist(f)
}

// Module is a dependency module and where its files are.
type Module struct {
	Path    string
	Version string
	Dir     string
}

// Key is module@version, the allowlist key.
func (m Module) Key() string { return m.Path + "@" + m.Version }

type listedPackage struct {
	ImportPath string
	Module     *struct {
		Path    string
		Version string
		Dir     string
		Main    bool
		Replace *struct {
			Path    string
			Version string
			Dir     string
		}
	}
}

// listModules returns the non-main modules providing packages to ./... and
// its tests, sorted by path.
func listModules(goTool, dir string) ([]Module, error) {
	cmd := exec.Command(goTool, "list", "-deps", "-test", "-json=ImportPath,Module", "./...")
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return parseModules(bytes.NewReader(out))
}

func parseModules(r io.Reader) ([]Module, error) {
	seen := map[string]Module{}
	dec := json.NewDecoder(r)
	for {
		var p listedPackage
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		m := p.Module
		if m == nil || m.Main {
			continue // standard library or this module
		}
		mod := Module{Path: m.Path, Version: m.Version, Dir: m.Dir}
		if m.Replace != nil && m.Replace.Dir != "" {
			mod.Dir = m.Replace.Dir
		}
		seen[mod.Key()] = mod
	}
	out := make([]Module, 0, len(seen))
	for _, m := range seen {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key() < out[j].Key() })
	return out, nil
}

var (
	licenceName = regexp.MustCompile(`(?i)^(licen[cs]e|copying|unlicen[cs]e)([._-].*)?$`)
	noticeName  = regexp.MustCompile(`(?i)^notice([._-].*)?$`)
	// codeExt marks source and data files that merely have "license" in
	// their name (license.go, license_agpl.go in cobra's generator).
	codeExt = map[string]bool{
		".go": true, ".s": true, ".c": true, ".h": true, ".cc": true, ".cpp": true,
		".js": true, ".mjs": true, ".ts": true, ".tsx": true, ".py": true, ".rb": true,
		".java": true, ".rs": true, ".sh": true, ".json": true, ".yaml": true, ".yml": true,
		".toml": true, ".html": true, ".htm": true, ".css": true, ".tmpl": true, ".tpl": true,
		".proto": true, ".mod": true, ".sum": true, ".png": true, ".jpg": true, ".jpeg": true,
		".gif": true, ".svg": true, ".ico": true, ".pdf": true,
	}
)

// Verdict is the result for one module.
type Verdict struct {
	Module   Module
	Files    []FileResult
	Problems []string // reasons the files are not provably clean
	Fatal    []string // forbidden licences; never waived by the allowlist
	Entry    *Entry
}

// Licences is the union of SPDX ids found in the module's files.
func (v Verdict) Licences() []string {
	m := map[string]bool{}
	for _, f := range v.Files {
		for _, l := range f.Licences {
			m[l] = true
		}
	}
	return sortedKeys(m)
}

// OK reports whether the module passes.
func (v Verdict) OK() bool {
	return len(v.Fatal) == 0 && (len(v.Problems) == 0 || v.Entry != nil)
}

// CheckModule classifies every licence and notice file of m.
func CheckModule(m Module, allow map[string]Entry) Verdict {
	v := Verdict{Module: m}
	if e, ok := allow[m.Key()]; ok {
		v.Entry = &e
	}
	if m.Dir == "" {
		v.Problems = append(v.Problems, "module source not in the module cache (run `go mod download`)")
		return v
	}
	rootLicence := false
	err := filepath.WalkDir(m.Dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == m.Dir {
				return nil
			}
			name := d.Name()
			if name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return fs.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return fs.SkipDir // a nested module is not part of this one
			}
			return nil
		}
		if codeExt[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil
		}
		var kind FileKind
		switch {
		case licenceName.MatchString(d.Name()):
			kind = KindLicence
		case noticeName.MatchString(d.Name()):
			kind = KindNotice
		default:
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(m.Dir, path)
		rel = filepath.ToSlash(rel)
		if kind == KindLicence && !strings.Contains(rel, "/") {
			rootLicence = true
		}
		v.Files = append(v.Files, Classify(rel, kind, string(data)))
		return nil
	})
	if err != nil {
		v.Problems = append(v.Problems, "reading module files: "+err.Error())
	}
	if !rootLicence {
		v.Problems = append(v.Problems, "no LICENSE, LICENCE, or COPYING file at the module root")
	}
	for _, f := range v.Files {
		for _, b := range f.Forbidden {
			v.Fatal = append(v.Fatal, fmt.Sprintf("%s: names a licence outside the policy (%q)", f.Path, b))
		}
		if f.Kind != KindLicence {
			continue
		}
		if len(f.Licences) == 0 {
			v.Problems = append(v.Problems, f.Path+": no MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0, or ISC text recognised")
		}
		for i, u := range f.Unrecognised {
			if i == 3 {
				v.Problems = append(v.Problems, fmt.Sprintf("%s: ... %d more unrecognised lines", f.Path, len(f.Unrecognised)-3))
				break
			}
			v.Problems = append(v.Problems, f.Path+": unrecognised text at "+u)
		}
	}
	return v
}

func report(mods []Module, allow map[string]Entry, stdout, stderr io.Writer, verbose bool) int {
	failed := 0
	used := map[string]bool{}
	for _, m := range mods {
		v := CheckModule(m, allow)
		if v.Entry != nil {
			used[v.Entry.Key()] = true
		}
		lic := strings.Join(v.Licences(), ", ")
		if lic == "" {
			lic = "none recognised"
		}
		switch {
		case !v.OK():
			failed++
			fmt.Fprintf(stderr, "FAIL %s (%s)\n", m.Key(), lic)
			for _, p := range v.Fatal {
				fmt.Fprintf(stderr, "     %s\n", p)
			}
			if v.Entry == nil {
				for _, p := range v.Problems {
					fmt.Fprintf(stderr, "     %s\n", p)
				}
				if len(v.Fatal) == 0 {
					fmt.Fprintf(stderr, "     review the licence; if it is allowed, add \"%s | <SPDX> | <reason>\" to the allowlist\n", m.Key())
				}
			} else {
				fmt.Fprintf(stderr, "     the allowlist entry (line %d) does not waive a forbidden licence\n", v.Entry.Line)
			}
		case v.Entry != nil && len(v.Problems) == 0:
			fmt.Fprintf(stderr, "warning: allowlist entry %s (line %d) is not needed; the files are recognised as %s\n", m.Key(), v.Entry.Line, lic)
			if verbose {
				fmt.Fprintf(stdout, "ok   %s (%s)\n", m.Key(), lic)
			}
		case v.Entry != nil:
			if verbose {
				fmt.Fprintf(stdout, "ok   %s (%s, allowlisted: %s)\n", m.Key(), lic, v.Entry.Expr)
			}
		default:
			if verbose {
				fmt.Fprintf(stdout, "ok   %s (%s)\n", m.Key(), lic)
			}
		}
	}
	keys := make([]string, 0, len(allow))
	for k := range allow {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !used[k] {
			fmt.Fprintf(stderr, "warning: allowlist entry %s (line %d) matches no module in the build\n", k, allow[k].Line)
		}
	}
	if failed > 0 {
		fmt.Fprintf(stderr, "licensecheck: %d of %d modules failed the licence policy (MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0, ISC)\n", failed, len(mods))
		return 1
	}
	noun := "modules pass"
	if len(mods) == 1 {
		noun = "module passes"
	}
	fmt.Fprintf(stdout, "licensecheck: %d %s the licence policy\n", len(mods), noun)
	return 0
}
