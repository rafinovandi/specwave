package stage

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// layout is testdata/openspec/<version>/skills/layout.json, captured from
// the real OpenSpec CLI (names only).
type layout struct {
	Version  string              `json:"openspec_version"`
	Roots    map[string][]string `json:"roots"`
	Commands map[string][]string `json:"commands"`
}

func loadLayout(t *testing.T, version string) layout {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "openspec", version, "skills", "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	var l layout
	if err := json.Unmarshal(data, &l); err != nil {
		t.Fatal(err)
	}
	if l.Version != version {
		t.Fatalf("layout says version %q, directory %q", l.Version, version)
	}
	return l
}

// wantStage is the stage each captured skill name must give (FR-20). A name
// missing here fails the fixture tests, so a new upstream skill is noticed.
var wantStage = map[string]entry{
	"openspec":                     {mapped: true},
	"openspec-explore":             {stage: "explore", mapped: true},
	"openspec-propose":             {stage: "propose", mapped: true},
	"openspec-new-change":          {stage: "propose", mapped: true},
	"openspec-ff-change":           {stage: "propose", mapped: true},
	"openspec-continue-change":     {mapped: true},
	"openspec-apply-change":        {stage: "apply", mapped: true},
	"openspec-verify-change":       {stage: "verify", mapped: true},
	"openspec-archive-change":      {stage: "archive", mapped: true},
	"openspec-bulk-archive-change": {stage: "archive", mapped: true},
	"openspec-sync-specs":          {mapped: true},
	"openspec-update-change":       {mapped: true},
	"openspec-onboard":             {mapped: true},
}

var wantOpsx = map[string]string{
	"explore": "explore", "propose": "propose", "new": "propose", "ff": "propose",
	"continue": "", "apply": "apply", "verify": "verify", "archive": "archive",
	"bulk-archive": "archive", "sync": "", "update": "", "onboard": "",
}

// TestFixtureSkillNames checks the built-in table and the suffix rules
// against every name captured from OpenSpec 1.17.0, 2.2.0 and 2.3.0 (FR-20,
// FR-26, R3). Every captured name must map, so none gives an unmapped_skill
// note.
func TestFixtureSkillNames(t *testing.T) {
	for _, version := range []string{"1.17.0", "2.2.0", "2.3.0"} {
		t.Run(version, func(t *testing.T) {
			l := loadLayout(t, version)
			total := 0
			for root, names := range l.Roots {
				for _, n := range names {
					if !strings.HasPrefix(n, "openspec") {
						continue // e.g. the .openspec-target marker
					}
					total++
					want, ok := wantStage[n]
					if !ok {
						t.Errorf("%s/%s: captured skill has no expected stage; map it in skills.go and wantStage", root, n)
						continue
					}
					if got := fallbackTable[n]; got != want {
						t.Errorf("fallback %s = %+v, want %+v", n, got, want)
					}
					if got := mapName(n); got != want {
						t.Errorf("suffix rules %s = %+v, want %+v", n, got, want)
					}
					if !mapName(n).mapped {
						t.Errorf("%s would give an unmapped_skill note", n)
					}
				}
			}
			if total == 0 {
				t.Fatal("fixture lists no OpenSpec skills")
			}
			for _, verb := range l.Commands[".claude/commands/opsx"] {
				want, ok := wantOpsx[verb]
				if !ok {
					t.Errorf("opsx command %q has no expected stage", verb)
					continue
				}
				if got := fallbackTable["opsx:"+verb]; got.stage != want || !got.mapped {
					t.Errorf("opsx:%s = %+v, want stage %q", verb, got, want)
				}
			}
		})
	}
}

func TestFixtureExpectedCounts(t *testing.T) {
	v17, v22 := loadLayout(t, "1.17.0"), loadLayout(t, "2.2.0")
	if n := len(v17.Roots[".claude/skills"]); n != 12 {
		t.Errorf("1.17.0 skills = %d, want 12", n)
	}
	if n := len(v17.Commands[".claude/commands/opsx"]); n != 12 {
		t.Errorf("1.17.0 opsx commands = %d, want 12", n)
	}
	has := func(names []string, want string) bool {
		for _, n := range names {
			if n == want {
				return true
			}
		}
		return false
	}
	if !has(v22.Roots[".agents/skills"], "openspec") || has(v17.Roots[".claude/skills"], "openspec") {
		t.Error("the openspec router skill exists in 2.2.0 only")
	}
	if len(v22.Commands) != 0 {
		t.Error("2.2.0 installs no /opsx commands")
	}
	v23 := loadLayout(t, "2.3.0")
	if !has(v23.Roots[".agents/skills"], "openspec") || !has(v23.Roots[".claude/skills"], "openspec") {
		t.Error("2.3.0 installs the openspec router skill in both roots")
	}
	if len(v23.Commands) != 0 {
		t.Error("2.3.0 installs no /opsx commands")
	}
}

type fakeEntry struct {
	name string
	mode fs.FileMode
}

func (e fakeEntry) Name() string               { return e.name }
func (e fakeEntry) IsDir() bool                { return e.mode.IsDir() }
func (e fakeEntry) Type() fs.FileMode          { return e.mode.Type() }
func (e fakeEntry) Info() (fs.FileInfo, error) { panic("discovery must not stat entries") }

func entries(mode fs.FileMode, names ...string) []fs.DirEntry {
	var out []fs.DirEntry
	for _, n := range names {
		out = append(out, fakeEntry{n, mode})
	}
	return out
}

// TestDiscoverNames covers found, missing, duplicated, symlinked, and
// foreign skills (spec "Skill names discovered at session start").
func TestDiscoverNames(t *testing.T) {
	for _, version := range []string{"2.2.0", "2.3.0"} {
		t.Run(version, func(t *testing.T) { discoverNamesFor(t, version) })
	}
}

func discoverNamesFor(t *testing.T, version string) {
	t.Helper()
	v22 := loadLayout(t, version)
	fake := map[string][]fs.DirEntry{
		"/p/.agents/skills": entries(fs.ModeDir, v22.Roots[".agents/skills"]...),
		"/p/.claude/skills": entries(fs.ModeSymlink, v22.Roots[".claude/skills"]...), // links to .agents
		"/h/.claude/skills": append(entries(fs.ModeDir, "openspec-custom-explore", "golang-patterns", "openspecial"),
			append(entries(0, "openspec-file-not-dir"), entries(fs.ModeDir, "openspec-bad name")...)...),
	}
	var read []string
	got := discoverNames(func(dir string) ([]fs.DirEntry, error) {
		read = append(read, dir)
		if e, ok := fake[dir]; ok {
			return e, nil
		}
		return nil, fs.ErrNotExist // /h/.agents/skills is missing
	}, skillRoots("/p", "/h", "/p"))

	want := []string{}
	for _, n := range v22.Roots[".agents/skills"] {
		if strings.HasPrefix(n, "openspec") {
			want = append(want, n)
		}
	}
	want = append(want, "openspec-custom-explore")
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("names\n got  %v\n want %v", got, want)
	}
	if wantRead := []string{"/p/.agents/skills", "/p/.claude/skills", "/h/.agents/skills", "/h/.claude/skills"}; !reflect.DeepEqual(read, wantRead) {
		t.Errorf("roots read %v, want %v", read, wantRead)
	}
}

func TestSkillRoots(t *testing.T) {
	tests := []struct {
		cwd, home string
		project   []string
		want      []string
	}{
		{"/p", "/h", []string{"/p"}, []string{"/p/.agents/skills", "/p/.claude/skills", "/h/.agents/skills", "/h/.claude/skills"}},
		{"/p/sub/dir", "/h", []string{"/p"}, []string{"/p/sub/dir/.agents/skills", "/p/sub/dir/.claude/skills", "/h/.agents/skills", "/h/.claude/skills"}},
		{"/h/work/x", "/h", []string{"/p"}, []string{"/h/work/x/.agents/skills", "/h/work/x/.claude/skills", "/h/.agents/skills", "/h/.claude/skills"}},
		{"", "/h", []string{"/p"}, []string{"/h/.agents/skills", "/h/.claude/skills"}},
		{"rel/dir", "/h", []string{"/p"}, []string{"/h/.agents/skills", "/h/.claude/skills"}},
		{"/p/../q", "", []string{"/p"}, nil},
		{"/p", "", []string{"/p"}, []string{"/p/.agents/skills", "/p/.claude/skills"}},
		{"/p", "", nil, nil},
		{"", "", nil, nil},
		// A cwd outside the project and home directories is never searched.
		{"/net/attacker.example", "/h", []string{"/p"}, []string{"/h/.agents/skills", "/h/.claude/skills"}},
		{"/pq", "/h", []string{"/p"}, []string{"/h/.agents/skills", "/h/.claude/skills"}},
		{"/", "/h", []string{"/p"}, []string{"/h/.agents/skills", "/h/.claude/skills"}},
		// A file system root as the home or project directory trusts nothing
		// (serve started in /, or HOME=/): the payload cwd would choose any
		// directory to list.
		{"/Volumes/net/x", "/Users/u", []string{"/"}, []string{"/Users/u/.agents/skills", "/Users/u/.claude/skills"}},
		{"/Volumes/net/x", "/", []string{"/p"}, []string{"/.agents/skills", "/.claude/skills"}},
		{"/etc", "/", nil, []string{"/.agents/skills", "/.claude/skills"}},
		{`\\host\share\p`, "/h", []string{"/p"}, []string{"/h/.agents/skills", "/h/.claude/skills"}},
		{"//host/share", "/h", []string{"/p"}, []string{"/h/.agents/skills", "/h/.claude/skills"}},
	}
	for _, tt := range tests {
		if got := skillRoots(tt.cwd, tt.home, tt.project...); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("skillRoots(%q,%q,%q) = %v, want %v", tt.cwd, tt.home, tt.project, got, tt.want)
		}
	}
}

// TestDiscoverRealDirectories uses a real tree with the symlink layout
// OpenSpec 2.x writes (~/.claude/skills links to ~/.agents/skills).
func TestDiscoverRealDirectories(t *testing.T) {
	home := t.TempDir()
	agents := filepath.Join(home, ".agents", "skills")
	claude := filepath.Join(home, ".claude", "skills")
	for _, d := range []string{filepath.Join(agents, "openspec-propose"), filepath.Join(agents, "other"), claude} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(agents, "openspec-propose"), filepath.Join(claude, "openspec-propose")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(filepath.Join(agents, "other"), filepath.Join(claude, "openspec-linked-explore")); err != nil {
		t.Fatal(err)
	}
	got := discoverNames(osReadDir, skillRoots("", home))
	if want := []string{"openspec-linked-explore", "openspec-propose"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestNormalizeSkill(t *testing.T) {
	tests := map[string]string{
		"openspec-apply-change":        "openspec-apply-change",
		"  OpenSpec-Apply-Change ":     "openspec-apply-change",
		"/openspec-apply-change":       "openspec-apply-change",
		"my-plugin:openspec-explore":   "openspec-explore",
		"opsx:apply":                   "opsx:apply",
		"plugin:opsx:apply":            "opsx:apply",
		"rec:probe":                    "probe",
		"":                             "",
		"openspec-apply-change:":       "",
		"someone:openspec-ff-change":   "openspec-ff-change",
		"a:b:c:openspec-verify-change": "openspec-verify-change",
	}
	for in, want := range tests {
		if got := normalizeSkill(in); got != want {
			t.Errorf("normalizeSkill(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLookup(t *testing.T) {
	tab := buildTable([]string{"openspec-custom-explore", "openspec-mystery"})
	tests := []struct {
		name  string
		want  entry
		ours  bool
		table table
	}{
		{"openspec-apply-change", entry{stage: "apply", mapped: true}, true, fallbackTable},
		{"openspec-custom-explore", entry{stage: "explore", mapped: true}, true, tab},
		{"openspec-custom-explore", entry{}, true, fallbackTable}, // not discovered: unmapped, never guessed
		{"openspec-mystery", entry{}, true, tab},
		{"opsx:verify", entry{stage: "verify", mapped: true}, true, fallbackTable},
		{"opsx:nonsense", entry{}, true, fallbackTable},
		{"golang-patterns", entry{}, false, tab},
		{"rec:probe", entry{}, false, tab},
	}
	for _, tt := range tests {
		got, ours := tt.table.lookup(tt.name)
		if got != tt.want || ours != tt.ours {
			t.Errorf("lookup(%q) = %+v,%v want %+v,%v", tt.name, got, ours, tt.want, tt.ours)
		}
	}
}

// TestNoSkillFileIsOpened is the no-markdown guard (ADR-009): the
// discovery code lists directories and nothing else. It checks the
// non-test sources for any call that opens or reads a file.
func TestNoSkillFileIsOpened(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	banned := []string{"os.Open", "os.ReadFile", "ioutil.", "os.Stat", "os.Lstat", "bufio.", "filepath.Walk", "fs.WalkDir", "os.OpenFile", ".Info()"}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			for _, b := range banned {
				if strings.Contains(line, b) {
					t.Errorf("%s:%d uses %q: stage detection must read directory names only", f, i+1, b)
				}
			}
		}
	}
}
