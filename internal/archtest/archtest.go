// Package archtest enforces the repository's dependency rule (ARCHITECTURE §4)
// and harness field isolation (TRD §9) as ordinary Go tests, so CI needs no
// extra lint tool.
//
// Rules (test imports count too):
//
//   - Only internal/api (the composition root) and internal/adapter itself may
//     import internal/adapter/... .
//   - The packages in EventOnly may import, from this module, only
//     internal/event and their own subtree.
//   - No non-test Go file outside internal/adapter/ names a Claude Code hook
//     field (ClaudeCodeFields) in a string literal (fields.go).
package archtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Package is the subset of `go list -json` output the rule needs.
type Package struct {
	ImportPath   string
	Imports      []string
	TestImports  []string
	XTestImports []string
}

// Violation is one forbidden import edge.
type Violation struct {
	Importer string
	Imported string
}

func (v Violation) String() string {
	return v.Importer + " imports " + v.Imported
}

// AdapterViolations returns every import of module/internal/adapter/... from
// a package other than module/internal/api or the adapter tree itself, sorted.
func AdapterViolations(module string, pkgs []Package) []Violation {
	adapter := module + "/internal/adapter"
	api := module + "/internal/api"
	var out []Violation
	seen := map[Violation]bool{}
	for _, p := range pkgs {
		importer := strings.TrimSuffix(p.ImportPath, "_test")
		if importer == api || within(importer, adapter) || !within(importer, module) {
			continue
		}
		for _, list := range [][]string{p.Imports, p.TestImports, p.XTestImports} {
			for _, imp := range list {
				v := Violation{Importer: p.ImportPath, Imported: imp}
				if within(imp, adapter) && !seen[v] {
					seen[v] = true
					out = append(out, v)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// EventOnly lists the module-relative package trees that may import, from
// this module, only internal/event (ARCHITECTURE §4: enrich, project and
// store depend on event only; redact too, from add-secret-redaction, so
// it stays harness-agnostic; and the SSE hub, which fans out events and
// knows nothing else, from add-state-stream-api; and the approval broker,
// which renders nothing itself and so needs no adapter, from
// add-approval-broker). Each entry covers its subtree, so "internal/enrich"
// covers internal/enrich/... .
var EventOnly = []string{"internal/store", "internal/project", "internal/enrich", "internal/redact", "internal/hub", "internal/approval"}

// EventOnlyViolations returns every import, by a package in one of the
// module-relative trees roots, of a module package other than
// module/internal/event or a package in the importer's own tree, sorted.
// Standard library and third-party imports are not this rule's concern.
func EventOnlyViolations(module string, pkgs []Package, roots []string) []Violation {
	ev := module + "/internal/event"
	var out []Violation
	seen := map[Violation]bool{}
	for _, p := range pkgs {
		importer := strings.TrimSuffix(p.ImportPath, "_test")
		tree := ""
		for _, r := range roots {
			if within(importer, module+"/"+r) {
				tree = module + "/" + r
				break
			}
		}
		if tree == "" {
			continue
		}
		for _, list := range [][]string{p.Imports, p.TestImports, p.XTestImports} {
			for _, imp := range list {
				if !within(imp, module) || imp == ev || within(imp, tree) {
					continue
				}
				v := Violation{Importer: p.ImportPath, Imported: imp}
				if !seen[v] {
					seen[v] = true
					out = append(out, v)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// within reports whether path is root or below it.
func within(path, root string) bool {
	return path == root || strings.HasPrefix(path, root+"/")
}

// ModuleRoot returns the module path and directory of the main module that
// contains dir, using the go command.
func ModuleRoot(goTool, dir string) (module, root string, err error) {
	cmd := exec.Command(goTool, "list", "-m", "-json")
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("go list -m: %w: %s", err, stderr.String())
	}
	var m struct {
		Path  string
		GoMod string
	}
	if err := json.Unmarshal(out, &m); err != nil {
		return "", "", fmt.Errorf("decode go list -m: %w", err)
	}
	if m.Path == "" || m.GoMod == "" {
		return "", "", errors.New("go list -m: no main module")
	}
	return m.Path, filepath.Dir(m.GoMod), nil
}

// LoadPackages runs `go list -deps -json ./...` in root and decodes the stream.
func LoadPackages(goTool, root string) ([]Package, error) {
	cmd := exec.Command(goTool, "list", "-deps", "-json", "./...")
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list -deps: %w: %s", err, stderr.String())
	}
	return DecodePackages(bytes.NewReader(out))
}

// DecodePackages decodes a concatenated stream of `go list -json` objects.
func DecodePackages(r io.Reader) ([]Package, error) {
	dec := json.NewDecoder(r)
	var pkgs []Package
	for {
		var p Package
		err := dec.Decode(&p)
		if errors.Is(err, io.EOF) {
			return pkgs, nil
		}
		if err != nil {
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		pkgs = append(pkgs, p)
	}
}
