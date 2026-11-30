package stage

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// Stage 3 (QA) additions for add-stage-detection. Each test names the
// requirement and the delta-spec scenario it checks.

// TestPostAfterPreDoesNotReenter: FR-21, spec "Archive command" and design
// "Enter is emitted on tool.pre; the post emits it only when the pre was
// missed". With parallel sub-agents another signal for the same change can
// arrive between a Bash call's pre and its post; the post must not record
// the call's stage a second time.
func TestPostAfterPreDoesNotReenter(t *testing.T) {
	d := newTestDetector(t)
	exit := sig{event.KindStageExit, "archive", "done", "add-auth", SourceBash, "openspec archive"}
	steps := []struct {
		name string
		in   event.Event
		want []sig
	}{
		{"validate pre", bashPre("c1", "openspec validate add-auth"), []sig{enterBash("verify", "add-auth", "openspec validate")}},
		{"apply skill meanwhile", skillNote("openspec-apply-change", "add-auth"), []sig{enterSkill("apply", "add-auth", "openspec-apply-change")}},
		{"validate post", bashPost("c1", "openspec validate add-auth"), []sig{}},
		{"archive pre", bashPre("c2", "openspec archive add-auth"), []sig{enterBash("archive", "add-auth", "openspec archive")}},
		{"verify skill meanwhile", skillNote("openspec-verify-change", "add-auth"), []sig{enterSkill("verify", "add-auth", "openspec-verify-change")}},
		{"archive post", bashPost("c2", "openspec archive add-auth"), []sig{exit}},
	}
	for _, s := range steps {
		if got := sigs(t, d.Observe(s.in)); !reflect.DeepEqual(got, s.want) {
			t.Errorf("%s: got %+v, want %+v", s.name, got, s.want)
		}
	}
}

// TestSkillMarkdownNeverRead: ADR-009, spec "No OpenSpec markdown read",
// scenario "Skill directory with SKILL.md". The scenario as written runs on
// a real tree; then the non-test sources of this package are parsed and may
// use only the file-system calls discovery needs (os.ReadDir,
// os.UserHomeDir), so no import alias or other API (fs.ReadFile, os.DirFS,
// bufio, io, syscall, os/exec) can read a skill file.
func TestSkillMarkdownNeverRead(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".agents", "skills")
	for _, name := range []string{"openspec-propose", "openspec-team-propose"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		// A body that names another skill: reading it could only mislead.
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: openspec-apply-change\n---\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var listed []string
	d := New(Options{Home: home, ReadDir: func(dir string) ([]fs.DirEntry, error) {
		listed = append(listed, dir)
		return osReadDir(dir)
	}})
	d.Observe(ev(event.KindSessionStart, map[string]any{"source": "startup"})) // no cwd: home roots only
	d.Wait()
	if want := []string{root, filepath.Join(home, ".claude", "skills")}; !reflect.DeepEqual(listed, want) {
		t.Errorf("directories listed %v, want only the skill roots %v", listed, want)
	}
	for name, change := range map[string]string{"openspec-propose": "add-auth", "openspec-team-propose": "add-team"} {
		if got := sigs(t, d.Observe(skillNote(name, change))); !reflect.DeepEqual(got, []sig{enterSkill("propose", change, name)}) {
			t.Errorf("%s: got %+v, want propose from the directory name", name, got)
		}
	}

	// Allowed selectors per import path; nil allows every selector of a
	// package that does no file I/O. An import or selector outside this
	// list fails: widen it only after checking it cannot read a file.
	allowed := map[string]map[string]bool{
		"encoding/json": nil, "path": nil, "regexp": nil, "sort": nil, "strings": nil,
		"sync": nil, "sync/atomic": nil, "github.com/santekno/specwave/internal/event": nil,
		"os":            {"ReadDir": true, "UserHomeDir": true},
		"io/fs":         {"DirEntry": true, "FileMode": true, "ModeDir": true, "ModeSymlink": true},
		"path/filepath": {"Join": true, "IsAbs": true, "Clean": true, "VolumeName": true, "Rel": true, "Dir": true, "Separator": true},
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		pkgs := map[string]string{} // name in this file -> import path
		for _, imp := range af.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if _, ok := allowed[p]; !ok {
				t.Errorf("%s imports %q: stage detection may list directories only (ADR-009)", f, p)
				continue
			}
			name := path.Base(p)
			if imp.Name != nil {
				name = imp.Name.Name
			}
			if name == "_" || name == "." {
				t.Errorf("%s imports %q as %s: the guard cannot see its calls", f, p, name)
				continue
			}
			pkgs[name] = p
		}
		ast.Inspect(af, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Obj != nil { // id.Obj is set for a local name, nil for a package
				return true
			}
			if p, ok := pkgs[id.Name]; ok {
				if allow := allowed[p]; allow != nil && !allow[sel.Sel.Name] {
					t.Errorf("%s: %s.%s is not an allowed call: discovery reads directory names only (ADR-009)", fset.Position(sel.Pos()), id.Name, sel.Sel.Name)
				}
			}
			return true
		})
	}
	if checked == 0 {
		t.Fatal("no source file checked")
	}
}
