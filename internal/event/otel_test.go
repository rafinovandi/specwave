package event

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestOTelAttribute(t *testing.T) {
	tests := []struct {
		field string
		want  string
		ok    bool
	}{
		{"agent.id", "gen_ai.agent.id", true},
		{"agent.type", "gen_ai.agent.name", true}, // "Mapping lookup" scenario
		{"agent.model", "", false},
		{"session_id", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			got, ok := OTelAttribute(tt.field)
			if got != tt.want || ok != tt.ok {
				t.Errorf("OTelAttribute(%q) = %q, %v; want %q, %v", tt.field, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestOTelAttributes(t *testing.T) {
	want := map[string]string{"agent.id": "gen_ai.agent.id", "agent.type": "gen_ai.agent.name"}
	got := OTelAttributes()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	got["agent.id"] = "mutated"
	if a, _ := OTelAttribute("agent.id"); a != "gen_ai.agent.id" {
		t.Error("OTelAttributes returns shared storage")
	}
}

func TestOTelSpanFor(t *testing.T) {
	want := OTelSpan{Name: "invoke_agent", Start: KindAgentSpawn, End: KindAgentStop}
	for _, k := range Kinds() {
		got, ok := OTelSpanFor(k)
		mapped := k == KindAgentSpawn || k == KindAgentStop
		if ok != mapped {
			t.Errorf("OTelSpanFor(%q) ok = %v, want %v", k, ok, mapped)
		}
		if mapped && got != want {
			t.Errorf("OTelSpanFor(%q) = %+v, want %+v", k, got, want)
		}
		if !mapped && got != (OTelSpan{}) {
			t.Errorf("OTelSpanFor(%q) = %+v, want zero", k, got)
		}
	}
}

// TestPackageImports checks that internal/event imports only the standard
// library (nothing from this repository, no third-party module) and no
// networking package, so it can make no network call (NFR-10). Test files
// are included. It parses the sources, so it needs no go command.
func TestPackageImports(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no Go files found")
	}
	fset := token.NewFileSet()
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			first, _, _ := strings.Cut(path, "/")
			if strings.Contains(first, ".") {
				t.Errorf("%s imports %q: internal/event may import only the standard library", name, path)
			}
			if path == "net" || strings.HasPrefix(path, "net/") || path == "os/exec" || path == "syscall" {
				t.Errorf("%s imports %q: internal/event makes no network or process calls", name, path)
			}
		}
	}
}
