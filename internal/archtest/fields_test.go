package archtest

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func plant(t *testing.T, root, rel, src string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Task 4.1: the guard fails on a planted reference and ignores what it must.
func TestFieldViolationsPlanted(t *testing.T) {
	root := t.TempDir()
	plant(t, root, "internal/project/project.go", "package project\n\n"+
		"// tool_use_id in a comment is fine.\n"+
		"var k = \"tool_use_id\"\n"+
		"type T struct {\n\tE string `json:\"hook_event_name\"`\n}\n"+
		"var ok = []string{\"my_tool_use_identity\", \"session_id\", \"cwd\", \"transcript_path\", \"call_id\"}\n"+
		"var raw = `{\"agent_type\":\"a1\",\"tool_name\":\"Bash\",\"agent_id\":\"neutral\"}`\n")
	plant(t, root, "internal/adapter/claudecode/x.go", "package claudecode\nvar k = \"tool_use_id\"\n")
	plant(t, root, "internal/archtest/x.go", "package archtest\nvar k = \"tool_use_id\"\n")
	plant(t, root, "internal/store/store_test.go", "package store\nvar k = \"tool_use_id\"\n")
	plant(t, root, "internal/store/testdata/x.go", "package x\nvar k = \"tool_use_id\"\n")
	plant(t, root, ".claude/worktrees/w/internal/x.go", "package x\nvar k = \"tool_use_id\"\n")
	plant(t, root, "web/node_modules/x/x.go", "package x\nvar k = \"tool_use_id\"\n")
	plant(t, root, "internal/adapterx/x.go", "package adapterx\nvar k = 'x'\nvar j = \"tool_response\"\n")

	got, err := FieldViolations(root, ClaudeCodeFields)
	if err != nil {
		t.Fatal(err)
	}
	want := []FieldViolation{
		{"internal/adapterx/x.go", 3, "tool_response"},
		{"internal/project/project.go", 4, "tool_use_id"},
		{"internal/project/project.go", 6, "hook_event_name"},
		{"internal/project/project.go", 9, "agent_type"},
		{"internal/project/project.go", 9, "tool_name"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if s := want[1].String(); s != `internal/project/project.go:4 names harness field "tool_use_id"` {
		t.Errorf("String = %s", s)
	}
	if v, err := FieldViolations(root, nil); err != nil || v != nil {
		t.Errorf("no names: %v %v", v, err)
	}
	if _, err := FieldViolations(filepath.Join(root, "missing"), ClaudeCodeFields); err == nil {
		t.Error("missing root: want error")
	}
}

// TestRepositoryHarnessFieldIsolation is the spec scenario "Isolation check"
// on the real module: no Claude Code payload field name outside
// internal/adapter/.
func TestRepositoryHarnessFieldIsolation(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	_, root, err := ModuleRoot(findGo(t), wd)
	if err != nil {
		t.Fatal(err)
	}
	got, err := FieldViolations(root, ClaudeCodeFields)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range got {
		t.Errorf("harness isolation (TRD §9): %s; only internal/adapter/ may name it", v)
	}
}
