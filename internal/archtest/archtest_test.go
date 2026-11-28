package archtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

const mod = "example.com/m"

func TestAdapterViolations(t *testing.T) {
	tests := []struct {
		name string
		pkgs []Package
		want []Violation
	}{
		{
			name: "clean tree",
			pkgs: []Package{
				{ImportPath: mod + "/internal/api", Imports: []string{mod + "/internal/adapter/claudecode", "net/http"}},
				{ImportPath: mod + "/internal/adapter/claudecode", Imports: []string{mod + "/internal/adapter", mod + "/internal/event"}},
				{ImportPath: mod + "/internal/adapter", Imports: []string{mod + "/internal/event"}},
				{ImportPath: mod + "/internal/project", Imports: []string{mod + "/internal/event"}},
				{ImportPath: mod + "/cmd/x", Imports: []string{mod + "/internal/api"}},
			},
		},
		{
			name: "projector imports the adapter",
			pkgs: []Package{{ImportPath: mod + "/internal/project", Imports: []string{mod + "/internal/adapter"}}},
			want: []Violation{{mod + "/internal/project", mod + "/internal/adapter"}},
		},
		{
			name: "cmd imports an adapter subpackage",
			pkgs: []Package{{ImportPath: mod + "/cmd/x", Imports: []string{mod + "/internal/adapter/claudecode"}}},
			want: []Violation{{mod + "/cmd/x", mod + "/internal/adapter/claudecode"}},
		},
		{
			name: "test-only import counts",
			pkgs: []Package{{ImportPath: mod + "/internal/store", TestImports: []string{mod + "/internal/adapter/claudecode"}}},
			want: []Violation{{mod + "/internal/store", mod + "/internal/adapter/claudecode"}},
		},
		{
			name: "external test package counts",
			pkgs: []Package{{ImportPath: mod + "/internal/hub", XTestImports: []string{mod + "/internal/adapter"}}},
			want: []Violation{{mod + "/internal/hub", mod + "/internal/adapter"}},
		},
		{
			name: "subpackage of api is not the composition root",
			pkgs: []Package{{ImportPath: mod + "/internal/api/sub", Imports: []string{mod + "/internal/adapter"}}},
			want: []Violation{{mod + "/internal/api/sub", mod + "/internal/adapter"}},
		},
		{
			name: "look-alike path is not the adapter",
			pkgs: []Package{{ImportPath: mod + "/internal/project", Imports: []string{mod + "/internal/adapterx"}}},
		},
		{
			name: "packages outside the module are ignored",
			pkgs: []Package{{ImportPath: "other.org/y", Imports: []string{mod + "/internal/adapter"}}},
		},
		{
			name: "duplicates reported once, sorted",
			pkgs: []Package{
				{ImportPath: mod + "/internal/store", Imports: []string{mod + "/internal/adapter"}, TestImports: []string{mod + "/internal/adapter"}},
				{ImportPath: mod + "/internal/enrich/stage", Imports: []string{mod + "/internal/adapter"}},
			},
			want: []Violation{
				{mod + "/internal/enrich/stage", mod + "/internal/adapter"},
				{mod + "/internal/store", mod + "/internal/adapter"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := AdapterViolations(mod, tt.pkgs)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEventOnlyViolations(t *testing.T) {
	roots := []string{"internal/project", "internal/enrich"}
	tests := []struct {
		name string
		pkgs []Package
		want []Violation
	}{
		{
			name: "event, stdlib and third-party imports are allowed",
			pkgs: []Package{
				{ImportPath: mod + "/internal/project", Imports: []string{mod + "/internal/event", "encoding/json", "example.org/lib"}},
				{ImportPath: mod + "/internal/project_test", XTestImports: []string{mod + "/internal/project", mod + "/internal/event"}},
			},
		},
		{
			name: "own subtree is allowed",
			pkgs: []Package{{ImportPath: mod + "/internal/enrich/stage", Imports: []string{mod + "/internal/enrich/openspec", mod + "/internal/enrich"}}},
		},
		{
			name: "projector importing the store",
			pkgs: []Package{{ImportPath: mod + "/internal/project", Imports: []string{mod + "/internal/store", mod + "/internal/event"}}},
			want: []Violation{{mod + "/internal/project", mod + "/internal/store"}},
		},
		{
			name: "event subpackage is not event",
			pkgs: []Package{{ImportPath: mod + "/internal/project", Imports: []string{mod + "/internal/event/sub"}}},
			want: []Violation{{mod + "/internal/project", mod + "/internal/event/sub"}},
		},
		{
			name: "test imports count",
			pkgs: []Package{{ImportPath: mod + "/internal/project", TestImports: []string{mod + "/internal/brand"}}},
			want: []Violation{{mod + "/internal/project", mod + "/internal/brand"}},
		},
		{
			name: "enrich subpackage importing another tree",
			pkgs: []Package{{ImportPath: mod + "/internal/enrich/stage", Imports: []string{mod + "/internal/project"}}},
			want: []Violation{{mod + "/internal/enrich/stage", mod + "/internal/project"}},
		},
		{
			name: "packages outside the roots are not checked",
			pkgs: []Package{
				{ImportPath: mod + "/internal/api", Imports: []string{mod + "/internal/project", mod + "/internal/store"}},
				{ImportPath: mod + "/internal/projectx", Imports: []string{mod + "/internal/store"}},
			},
		},
		{
			name: "duplicates reported once, sorted",
			pkgs: []Package{
				{ImportPath: mod + "/internal/project", Imports: []string{mod + "/internal/store"}, TestImports: []string{mod + "/internal/store", mod + "/internal/api"}},
			},
			want: []Violation{
				{mod + "/internal/project", mod + "/internal/api"},
				{mod + "/internal/project", mod + "/internal/store"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := EventOnlyViolations(mod, tt.pkgs, roots)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDecodePackages(t *testing.T) {
	in := `{"ImportPath":"a","Imports":["b"]}
{"ImportPath":"b","TestImports":["c"],"XTestImports":["d"]}`
	got, err := DecodePackages(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []Package{{ImportPath: "a", Imports: []string{"b"}}, {ImportPath: "b", TestImports: []string{"c"}, XTestImports: []string{"d"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if _, err := DecodePackages(strings.NewReader(`{"ImportPath":`)); err == nil {
		t.Error("truncated input: want error")
	}
}

// TestRepositoryDependencyRule checks the real module.
func TestRepositoryDependencyRule(t *testing.T) {
	goTool := findGo(t)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	module, root, err := ModuleRoot(goTool, wd)
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := LoadPackages(goTool, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) == 0 {
		t.Fatal("go list returned no packages")
	}
	for _, v := range AdapterViolations(module, pkgs) {
		t.Errorf("dependency rule (ARCHITECTURE §4): %s; only internal/api may import internal/adapter/...", v)
	}
	for _, v := range EventOnlyViolations(module, pkgs, EventOnly) {
		t.Errorf("dependency rule (ARCHITECTURE §4): %s; %v may import only internal/event from this module", v, EventOnly)
	}
}

func TestModuleRootErrors(t *testing.T) {
	if _, _, err := ModuleRoot(filepath.Join(t.TempDir(), "no-such-go"), t.TempDir()); err == nil {
		t.Error("missing go tool: want error")
	}
	if _, err := LoadPackages(filepath.Join(t.TempDir(), "no-such-go"), t.TempDir()); err == nil {
		t.Error("missing go tool: want error")
	}
}

func findGo(t *testing.T) string {
	t.Helper()
	exe := "go"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if p := filepath.Join(runtime.GOROOT(), "bin", exe); fileExists(p) {
		return p
	}
	p, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go command not available")
	}
	return p
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
