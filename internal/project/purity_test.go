package project

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// allowedImports are the only packages the projector's non-test files may
// import: Apply must stay pure (no clock, no I/O, no randomness), and the
// dependency rule allows internal/event only (ARCHITECTURE §4).
var allowedImports = map[string]bool{
	"encoding/json": true,
	"time":          true, // for the time.Time type only; see forbiddenRefs
	"github.com/santekno/specwave/internal/event": true,
}

// forbiddenRefs are package-level names of allowed packages that read the
// clock, the local time zone, or the id generator's state.
var forbiddenRefs = map[string]bool{
	"time.Now": true, "time.Since": true, "time.Until": true, "time.Sleep": true,
	"time.After": true, "time.Tick": true, "time.NewTimer": true, "time.NewTicker": true, "time.AfterFunc": true,
	"time.LoadLocation": true, "time.LoadLocationFromTZData": true, "time.Local": true,
	"github.com/santekno/specwave/internal/event.NewID":        true,
	"github.com/santekno/specwave/internal/event.FloorID":      true,
	"github.com/santekno/specwave/internal/event.NewGenerator": true,
}

// forbiddenMethods are method names that depend on the local time zone,
// whatever their receiver.
var forbiddenMethods = map[string]bool{"Local": true}

// impurities returns every purity finding in one parsed file.
func impurities(fset *token.FileSet, name string, f *ast.File) []string {
	var out []string
	add := func(n ast.Node, format string, args ...any) {
		out = append(out, fset.Position(n.Pos()).String()+": "+fmt.Sprintf(format, args...))
	}
	aliases := map[string]string{}
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if !allowedImports[path] {
			add(imp, "%s imports %q; the projector may import only %v", name, path, sortedKeys(allowedImports))
		}
		local := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			switch imp.Name.Name {
			case ".":
				add(imp, "dot import of %q hides which names it uses", path)
			case "_":
				add(imp, "blank import of %q runs its init for side effects", path)
			}
			local = imp.Name.Name
		}
		aliases[local] = path
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			// Any .Local: a call, a method value (t.Local), or a method
			// expression (time.Time.Local).
			if forbiddenMethods[n.Sel.Name] {
				add(n, "uses .%s, which depends on the local time zone", n.Sel.Name)
			}
			if id, ok := n.X.(*ast.Ident); ok {
				if path, ok := aliases[id.Name]; ok && forbiddenRefs[path+"."+n.Sel.Name] {
					add(n, "uses %s.%s; take time from event.ts, never the clock or a generator", id.Name, n.Sel.Name)
				}
			}
		case *ast.GoStmt:
			add(n, "starts a goroutine; Apply runs synchronously")
		case *ast.SelectStmt:
			add(n, "uses select; Apply does no channel work")
		case *ast.ChanType:
			add(n, "uses a channel type; Apply does no channel work")
		}
		return true
	})
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := keys(m)
	sort.Strings(out)
	return out
}

func TestProjectorIsPure(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, finding := range impurities(fset, name, f) {
			t.Error(finding)
		}
	}
	if checked == 0 {
		t.Fatal("no source files checked")
	}
}

// TestPurityCheckerFindsViolations proves each rule fires, so a weakened
// checker cannot pass silently.
func TestPurityCheckerFindsViolations(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"foreign import", `import "os"; var _ = os.Getpid`, `imports "os"`},
		{"dot import", `import . "time"; var _ = UTC`, "dot import"},
		{"blank import", `import _ "time"`, "blank import"},
		{"time.Now", `import "time"; var _ = time.Now`, "uses time.Now"},
		{"aliased clock", `import clock "time"; var _ = clock.Since`, "uses clock.Since"},
		{"LoadLocation", `import "time"; var _, _ = time.LoadLocation("UTC")`, "uses time.LoadLocation"},
		{"time.Local", `import "time"; var _ = time.Local`, "uses time.Local"},
		{".Local()", `import "time"; func f(t time.Time) time.Time { return t.Local() }`, "uses .Local"},
		{"method value t.Local", `import "time"; func f(t time.Time) func() time.Time { return t.Local }`, "uses .Local"},
		{"method expression time.Time.Local", `import "time"; var _ = time.Time.Local`, "uses .Local"},
		{"event.NewID", `import "github.com/santekno/specwave/internal/event"; var _ = event.NewID`, "uses event.NewID"},
		{"event.FloorID", `import ev "github.com/santekno/specwave/internal/event"; var _ = ev.FloorID`, "uses ev.FloorID"},
		{"event.NewGenerator", `import "github.com/santekno/specwave/internal/event"; var _ = event.NewGenerator`, "uses event.NewGenerator"},
		{"go statement", `func f() { go f() }`, "starts a goroutine"},
		{"select", `func f() { select {} }`, "uses select"},
		{"channel type", `var _ chan int`, "channel type"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "x.go", "package project\n"+tt.src+"\n", parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Join(impurities(fset, "x.go", f), "\n")
			if !strings.Contains(got, tt.want) {
				t.Errorf("findings %q, want one containing %q", got, tt.want)
			}
		})
	}
	t.Run("clean file", func(t *testing.T) {
		fset := token.NewFileSet()
		src := "package project\nimport \"time\"\nfunc f(t time.Time) time.Time { return t.UTC() }\n"
		f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		if got := impurities(fset, "x.go", f); len(got) != 0 {
			t.Errorf("findings on a clean file: %v", got)
		}
	})
}
