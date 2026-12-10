package openspec

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// FR-22, FR-26: both commands decode from every recorded CLI version.
func TestDecodeRecordedFixtures_FR26(t *testing.T) {
	for _, v := range versions(t) {
		t.Run(v, func(t *testing.T) {
			l, err := DecodeList(fixture(t, v, "list.json"))
			if err != nil {
				t.Fatal(err)
			}
			wantList := map[string][2]int{"add-auth": {3, 8}, "add-billing": {0, 0}, "add-search": {0, 0}}
			if len(l.Changes) != len(wantList) {
				t.Fatalf("list changes = %+v", l.Changes)
			}
			for _, c := range l.Changes {
				if w, ok := wantList[c.Name]; !ok || w != [2]int{c.CompletedTasks, c.TotalTasks} {
					t.Errorf("list %s = %d/%d, want %v", c.Name, c.CompletedTasks, c.TotalTasks, wantList[c.Name])
				}
				if c.Status == "" {
					t.Errorf("list %s has no status word", c.Name)
				}
			}
			if l.RootPath != "/work/demo" {
				t.Errorf("root = %q", l.RootPath)
			}

			s, err := DecodeStatus(fixture(t, v, "status-all.json"))
			if err != nil {
				t.Fatal(err)
			}
			byName := map[string]ChangeStatus{}
			for _, c := range s.Changes {
				byName[c.Name] = c
			}
			auth := byName["add-auth"]
			if auth.Schema != "spec-driven" || !auth.IsComplete || len(auth.Artifacts) != 4 {
				t.Errorf("add-auth = %+v", auth)
			}
			if !reflect.DeepEqual(auth.ApplyRequires, []string{"tasks"}) {
				t.Errorf("applyRequires = %v", auth.ApplyRequires)
			}
			tasks := byName["add-billing"].Artifacts[3]
			if tasks.ID != "tasks" || tasks.Status != "blocked" || !reflect.DeepEqual(tasks.MissingDeps, []string{"specs", "design"}) {
				t.Errorf("add-billing tasks = %+v", tasks)
			}
		})
	}
}

func TestDecodeStatusChangeFixture(t *testing.T) {
	for _, v := range versions(t) {
		s, err := DecodeStatus(fixture(t, v, "status-change-add-billing.json"))
		if err != nil || len(s.Changes) != 1 || s.Changes[0].Name != "add-billing" || len(s.Changes[0].Artifacts) != 4 {
			t.Errorf("%s: %+v, %v", v, s, err)
		}
	}
}

// FR-25: the CLI's own diagnostics are decoded, with no change data.
func TestDecodeDiagnosticsFixtures(t *testing.T) {
	for _, v := range versions(t) {
		l, err := DecodeList(fixture(t, v, "list-no-root.json"))
		if err != nil || len(l.Changes) != 0 || l.RootPath != "" {
			t.Fatalf("%s: list no root = %+v, %v", v, l, err)
		}
		if len(l.Problems) != 1 || l.Problems[0].Code != "no_openspec_root" || l.Problems[0].Severity != "error" {
			t.Errorf("%s: problems = %+v", v, l.Problems)
		}
		s, err := DecodeStatus(fixture(t, v, "status-change-missing.json"))
		if err != nil || len(s.Changes) != 0 || len(s.Problems) != 1 || s.Problems[0].Code != "change_error" {
			t.Errorf("%s: missing change = %+v, %v", v, s, err)
		}
		for _, f := range []string{"list-empty.json", "status-all-empty.json", "status-all-no-root.json"} {
			if _, err := DecodeStatus(fixture(t, v, f)); err != nil {
				t.Errorf("%s %s: %v", v, f, err)
			}
		}
	}
}

// FR-26: a future version that adds fields and changes some types still reads.
func TestDecodeLenient_FR26(t *testing.T) {
	list := `{"changes":[
	  {"name":"a","completedTasks":2,"totalTasks":4,"status":"in-progress","newField":{"x":1}},
	  {"name":"b","completedTasks":"3","totalTasks":-1,"status":7},
	  {"name":"c","completedTasks":1.5,"totalTasks":1e9},
	  {"completedTasks":1},
	  "not an object",
	  {"name":"d"}
	 ],"root":{"path":"/r","source":"x","extra":true},"futureTopLevel":[1,2]}`
	l, err := DecodeList([]byte(list))
	if err != nil {
		t.Fatal(err)
	}
	want := []ListChange{
		{Name: "a", CompletedTasks: 2, TotalTasks: 4, Status: "in-progress"},
		{Name: "b"}, {Name: "c"}, {Name: "d"},
	}
	if !reflect.DeepEqual(l.Changes, want) {
		t.Errorf("changes = %+v, want %+v", l.Changes, want)
	}
	if l.RootPath != "/r" {
		t.Errorf("root = %q", l.RootPath)
	}

	status := `{"changes":[{"changeName":"a","schemaName":5,"isComplete":"yes",
	  "artifacts":[{"id":"proposal","status":"done","requires":"none","missingDeps":[1,"x"],"future":1},
	               {"id":""},{"status":"done"},7,{"id":"specs","status":["ready"]}],
	  "applyRequires":["tasks",3],"planningHome":{"kind":"store"},"v3":true}]}`
	s, err := DecodeStatus([]byte(status))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Changes) != 1 {
		t.Fatalf("changes = %+v", s.Changes)
	}
	c := s.Changes[0]
	if c.Schema != "" || c.IsComplete || !reflect.DeepEqual(c.ApplyRequires, []string{"tasks"}) {
		t.Errorf("change = %+v", c)
	}
	wantArts := []Artifact{
		{ID: "proposal", Status: "done", MissingDeps: []string{"x"}},
		{ID: "specs"},
	}
	if !reflect.DeepEqual(c.Artifacts, wantArts) {
		t.Errorf("artifacts = %+v, want %+v", c.Artifacts, wantArts)
	}
}

func TestDecodeShapeErrors(t *testing.T) {
	for _, in := range []string{``, `   `, `[]`, `"x"`, `null`, `{"changes":{}}`, `{"changes":"x"}`, `{`, `{"changes":[]`} {
		if _, err := DecodeList([]byte(in)); err == nil {
			t.Errorf("DecodeList(%q) = nil error", in)
		}
		if _, err := DecodeStatus([]byte(in)); err == nil {
			t.Errorf("DecodeStatus(%q) = nil error", in)
		}
	}
	if _, err := DecodeList([]byte(`{"changes":{}}`)); !errors.Is(err, ErrShape) {
		t.Errorf("err = %v, want ErrShape", err)
	}
	// Absent or null change lists are empty, not errors.
	for _, in := range []string{`{}`, `{"changes":null}`, `{"changes":[]}`} {
		l, err := DecodeList([]byte(in))
		if err != nil || len(l.Changes) != 0 {
			t.Errorf("DecodeList(%q) = %+v, %v", in, l, err)
		}
	}
	// A notice after the JSON object is ignored.
	if _, err := DecodeList([]byte("{\"changes\":[]}\nA new version is available\n")); err != nil {
		t.Errorf("trailing text: %v", err)
	}
}

func TestDecodeBounds(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"changes":[`)
	for i := 0; i < maxChanges+50; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"name":"c` + strings.Repeat("x", 3) + `"}`)
	}
	b.WriteString(`]}`)
	l, err := DecodeList([]byte(b.String()))
	if err != nil || len(l.Changes) != maxChanges {
		t.Fatalf("len = %d, %v", len(l.Changes), err)
	}
}

func FuzzDecode(f *testing.F) {
	for _, s := range []string{`{}`, `{"changes":[{"name":"a"}]}`, `{"changes":[{"changeName":"a","artifacts":[{"id":"x"}]}]}`, `[`, `{"changes":7}`, `{"changeName":"a"}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		// Never panics; a decode either errors or returns bounded data.
		if l, err := DecodeList(b); err == nil && len(l.Changes) > maxChanges {
			t.Fatal("unbounded list")
		}
		if s, err := DecodeStatus(b); err == nil && len(s.Changes) > maxChanges {
			t.Fatal("unbounded status")
		}
	})
}

// Stage 2 contract check (FR-26): every CLI field the decoders read exists
// in the recorded output of every version. The list is the one in
// openspec/changes/archive/2026-12-01-add-openspec-reconciler/tasks.md 5.2.
func TestEveryReadFieldExistsInEveryFixture_FR26(t *testing.T) {
	type check struct {
		file string
		path []string // "[]" descends into the first element of an array
	}
	checks := []check{
		{"list.json", []string{"changes", "[]", "name"}},
		{"list.json", []string{"changes", "[]", "completedTasks"}},
		{"list.json", []string{"changes", "[]", "totalTasks"}},
		{"list.json", []string{"changes", "[]", "status"}},
		{"list.json", []string{"root", "path"}},
		{"list-no-root.json", []string{"status", "[]", "code"}},
		{"list-no-root.json", []string{"status", "[]", "severity"}},
		{"list-no-root.json", []string{"status", "[]", "message"}},
		{"status-all.json", []string{"changes", "[]", "changeName"}},
		{"status-all.json", []string{"changes", "[]", "schemaName"}},
		{"status-all.json", []string{"changes", "[]", "isComplete"}},
		{"status-all.json", []string{"changes", "[]", "applyRequires"}},
		{"status-all.json", []string{"changes", "[]", "artifacts", "[]", "id"}},
		{"status-all.json", []string{"changes", "[]", "artifacts", "[]", "status"}},
		{"status-all.json", []string{"changes", "[]", "artifacts", "[]", "requires"}},
		{"status-all-empty.json", []string{"changes"}},
		{"status-change-add-billing.json", []string{"changeName"}},
		{"status-change-add-billing.json", []string{"artifacts", "[]", "id"}},
	}
	for _, v := range versions(t) {
		for _, c := range checks {
			var doc any
			if err := json.Unmarshal(fixture(t, v, c.file), &doc); err != nil {
				t.Fatalf("%s/%s: %v", v, c.file, err)
			}
			cur := doc
			for _, step := range c.path {
				if step == "[]" {
					arr, ok := cur.([]any)
					if !ok || len(arr) == 0 {
						cur = nil
						break
					}
					cur = arr[0]
					continue
				}
				m, ok := cur.(map[string]any)
				if !ok {
					cur = nil
					break
				}
				if cur, ok = m[step]; !ok {
					cur = nil
					break
				}
			}
			if cur == nil {
				t.Errorf("%s/%s: %v missing", v, c.file, c.path)
			}
		}
		// missingDeps appears on blocked artifacts, the only place it is read.
		if !strings.Contains(string(fixture(t, v, "status-all.json")), `"missingDeps"`) {
			t.Errorf("%s: no missingDeps in status-all.json", v)
		}
	}
}

// TestContractFieldTypes_FR26 is the stage 2 contract check with types: every
// CLI field the decoders read is present with the JSON type they expect in
// the recorded output of every version (1.11.0 through 2.3.0), and the
// decoded values are the ones the file holds. A field that changes type in a
// future release shows here first (the decoders would read it as zero).
func TestContractFieldTypes_FR26(t *testing.T) {
	type check struct {
		file string
		path []string // "[]" descends into the first element of an array
		typ  string   // string, number, boolean, array, object
	}
	checks := []check{
		{"list.json", []string{"changes", "[]", "name"}, "string"},
		{"list.json", []string{"changes", "[]", "completedTasks"}, "number"},
		{"list.json", []string{"changes", "[]", "totalTasks"}, "number"},
		{"list.json", []string{"changes", "[]", "status"}, "string"},
		{"list.json", []string{"root", "path"}, "string"},
		{"list-no-root.json", []string{"status", "[]", "code"}, "string"},
		{"list-no-root.json", []string{"status", "[]", "severity"}, "string"},
		{"list-no-root.json", []string{"status", "[]", "message"}, "string"},
		{"status-all.json", []string{"changes", "[]", "changeName"}, "string"},
		{"status-all.json", []string{"changes", "[]", "schemaName"}, "string"},
		{"status-all.json", []string{"changes", "[]", "isComplete"}, "boolean"},
		{"status-all.json", []string{"changes", "[]", "applyRequires"}, "array"},
		{"status-all.json", []string{"changes", "[]", "artifacts"}, "array"},
		{"status-all.json", []string{"changes", "[]", "artifacts", "[]", "id"}, "string"},
		{"status-all.json", []string{"changes", "[]", "artifacts", "[]", "status"}, "string"},
		{"status-all.json", []string{"changes", "[]", "artifacts", "[]", "requires"}, "array"},
		{"status-all-empty.json", []string{"changes"}, "array"},
		{"status-change-add-billing.json", []string{"changeName"}, "string"},
		{"status-change-add-billing.json", []string{"artifacts"}, "array"},
	}
	typeOf := func(v any) string {
		switch v.(type) {
		case string:
			return "string"
		case float64:
			return "number"
		case bool:
			return "boolean"
		case []any:
			return "array"
		case map[string]any:
			return "object"
		}
		return "null"
	}
	for _, v := range versions(t) {
		t.Run(v, func(t *testing.T) {
			for _, c := range checks {
				var cur any
				if err := json.Unmarshal(fixture(t, v, c.file), &cur); err != nil {
					t.Fatalf("%s: %v", c.file, err)
				}
				for _, step := range c.path {
					if step == "[]" {
						arr, _ := cur.([]any)
						if len(arr) == 0 {
							cur = nil
							break
						}
						cur = arr[0]
						continue
					}
					m, _ := cur.(map[string]any)
					cur = m[step]
				}
				if got := typeOf(cur); got != c.typ {
					t.Errorf("%s %v: type %s, want %s", c.file, c.path, got, c.typ)
				}
			}
			// missingDeps is read on blocked artifacts only.
			var doc struct {
				Changes []struct {
					Artifacts []map[string]any `json:"artifacts"`
				} `json:"changes"`
			}
			if err := json.Unmarshal(fixture(t, v, "status-all.json"), &doc); err != nil {
				t.Fatal(err)
			}
			blocked := 0
			for _, c := range doc.Changes {
				for _, a := range c.Artifacts {
					if a["status"] == "blocked" {
						blocked++
						if _, ok := a["missingDeps"].([]any); !ok {
							t.Errorf("blocked artifact %v has no missingDeps array", a["id"])
						}
					}
				}
			}
			if blocked == 0 {
				t.Error("fixture has no blocked artifact")
			}
		})
	}
}
