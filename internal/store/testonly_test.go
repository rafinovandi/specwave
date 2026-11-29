package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// collectingCalls returns the positions in src where OpenSession (the
// collecting recovery that keeps the whole log in Recovery.Events) is
// referenced, as a call or a method value.
func collectingCalls(fset *token.FileSet, name string, src []byte) ([]string, error) {
	f, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "OpenSession" {
			out = append(out, fset.Position(sel.Pos()).String())
		}
		return true
	})
	return out, nil
}

// moduleRoot walks up from the package directory to the directory holding
// go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

// TestCollectingOpenSessionTestOnly_NFR02: the server start path recovers a
// session with OpenSessionFunc, streaming into the projector, so a
// 100k-event log is never held in memory (NFR-02 RSS < 150 MB). The
// collecting OpenSession is for tests only: no non-test Go file in the
// module may reference it.
func TestCollectingOpenSessionTestOnly_NFR02(t *testing.T) {
	fset := token.NewFileSet()

	// The detector must see both forms, or the scan below proves nothing.
	probe := []byte("package p\nfunc f(s S) { s.OpenSession(\"x\"); g := s.OpenSession; _ = g; s.OpenSessionFunc(\"x\", nil) }\n")
	if got, err := collectingCalls(fset, "probe.go", probe); err != nil || len(got) != 2 {
		t.Fatalf("detector self-check: %v, %v; want 2 references", got, err)
	}

	root := moduleRoot(t)
	var bad []string
	files := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "node_modules" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files++
		refs, err := collectingCalls(fset, path, src)
		if err != nil {
			return err
		}
		bad = append(bad, refs...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("scanned no Go files")
	}
	for _, b := range bad {
		t.Errorf("NFR-02: non-test code uses the collecting OpenSession at %s; the start path must use OpenSessionFunc", b)
	}
}
