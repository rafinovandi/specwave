package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
)

// listTree returns every path under root (relative), sorted, with its mode,
// so a test can show nothing was created, removed, or chmodded there.
func listTree(t *testing.T, root string) map[string]os.FileMode {
	t.Helper()
	out := map[string]os.FileMode{}
	err := filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out[rel] = fi.Mode()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func keys(m map[string]os.FileMode) []string {
	var k []string
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}

// Stage 5 security finding (SEC-05): a store.dir from the project file, as a
// cloned repository can carry it, must not make serve (started by the
// plugin's SessionStart hook with no user action) chmod, prune, or write a
// directory outside the project. Such a value is replaced by ./.specwave
// with one warning; a value inside the project is still honoured.
func TestBinaryProjectStoreDirConfined(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes and symlinks")
	}
	tests := []struct {
		name     string
		storeDir string
		setup    func(t *testing.T, base, project string) (victim string)
		inside   string // non-empty: the value is honoured, logs go here (relative to project)
	}{
		{
			name:     "parent directory",
			storeDir: "../victim",
			setup: func(t *testing.T, base, _ string) string {
				v := filepath.Join(base, "victim")
				old := filepath.Join(v, "sessions", "old-session")
				must(t, os.MkdirAll(old, 0o755))
				must(t, os.WriteFile(filepath.Join(old, "events.jsonl"), []byte("{}\n"), 0o600))
				must(t, os.WriteFile(filepath.Join(v, "keep.txt"), []byte("mine"), 0o644))
				for _, d := range []string{v, filepath.Join(v, "sessions"), old} {
					must(t, os.Chmod(d, 0o755))
				}
				ancient := time.Now().Add(-400 * 24 * time.Hour)
				must(t, os.Chtimes(old, ancient, ancient))
				return v
			},
		},
		{
			name:     "intermediate symlink",
			storeDir: "link/sub",
			setup: func(t *testing.T, base, project string) string {
				v := filepath.Join(base, "victim2")
				must(t, os.MkdirAll(v, 0o755))
				must(t, os.Chmod(v, 0o755))
				must(t, os.Symlink(v, filepath.Join(project, "link")))
				return v
			},
		},
		{
			name:     "dangling intermediate symlink",
			storeDir: "dangling/sub",
			setup: func(t *testing.T, base, project string) string {
				v := filepath.Join(base, "victim3")
				must(t, os.Symlink(v, filepath.Join(project, "dangling")))
				must(t, os.MkdirAll(filepath.Join(base, "victim3-parent-marker"), 0o755))
				return filepath.Join(base, "victim3-parent-marker")
			},
		},
		{
			name:     "inside the project",
			storeDir: "logs/inside",
			setup: func(t *testing.T, base, _ string) string {
				v := filepath.Join(base, "untouched")
				must(t, os.MkdirAll(v, 0o755))
				return v
			},
			inside: "logs/inside",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := t.TempDir()
			project := filepath.Join(base, "project")
			must(t, os.MkdirAll(filepath.Join(project, brand.DirName), 0o700))
			victim := tt.setup(t, base, project)
			must(t, os.WriteFile(filepath.Join(project, brand.DirName, "config.yaml"),
				[]byte("store:\n  dir: "+tt.storeDir+"\n"), 0o600))
			before := listTree(t, victim)
			cleanupRecorded(t, project)
			port := freePort(t)
			if r := runBin(t, project, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port)); r.code != 0 {
				t.Fatalf("serve: exit %d stderr %q", r.code, r.stderr)
			}
			if code, body := postHook(t, port, loadHookFixtures(t)["subagent-start.json"]); code != 200 || body != "{}" {
				t.Fatalf("post: %d %q", code, body)
			}
			logs := filepath.Join(project, brand.DirName)
			if tt.inside != "" {
				logs = filepath.Join(project, tt.inside)
			}
			waitFor(t, 5*time.Second, "event in the confined log", func() bool { return len(readLog(t, logs, fixtureSession)) == 1 })
			if r := runBin(t, project, "stop"); r.code != 0 {
				t.Fatalf("stop: %d %q", r.code, r.stderr)
			}

			after := listTree(t, victim)
			if !reflect.DeepEqual(keys(before), keys(after)) {
				t.Errorf("outside the project: entries %v became %v", keys(before), keys(after))
			}
			for p, m := range before {
				if after[p] != m {
					t.Errorf("outside the project: %s mode %v became %v", p, m, after[p])
				}
			}
			if strings.HasPrefix(tt.storeDir, "link/") {
				if _, err := os.Lstat(filepath.Join(victim, "sub")); err == nil {
					t.Error("store directory created through the symlink")
				}
			}
			logText, _ := os.ReadFile(pathsFor(project).serverLog)
			warned := bytes.Contains(logText, []byte("outside the project"))
			if warned != (tt.inside == "") {
				t.Errorf("warning logged = %v, want %v:\n%s", warned, tt.inside == "", logText)
			}
		})
	}
}

func TestWithinDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	base := t.TempDir()
	root := filepath.Join(base, "root")
	must(t, os.MkdirAll(filepath.Join(root, "real"), 0o700))
	must(t, os.Symlink(base, filepath.Join(root, "up")))
	must(t, os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "in")))
	must(t, os.Symlink(filepath.Join(base, "missing"), filepath.Join(root, "dangling")))
	for _, tc := range []struct {
		path string
		want bool
	}{
		{root, false},
		{filepath.Join(root, ".specwave"), true},
		{filepath.Join(root, "a", "b", "c"), true},
		{filepath.Join(root, "real", "x"), true},
		{filepath.Join(root, "in", "x"), true}, // symlink that stays inside
		{filepath.Join(root, "..", "x"), false},
		{filepath.Join(base, "rootx"), false}, // shares a prefix, not inside
		{filepath.Join(root, "up", "x"), false},
		{filepath.Join(root, "dangling", "x"), false},
		{"/", false},
	} {
		if got, _ := withinDir(root, tc.path); got != tc.want {
			t.Errorf("withinDir(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

// Stage 5 re-gate (data loss), end to end: a foreign sessions/2025/ in the
// store (a rollout.jsonl, aged 400 days) is not warmed at start, a hook
// whose session_id names it is answered as usual but its session runs in
// memory, and nothing in the directory is written, chmodded, or pruned,
// across a restart.
func TestBinaryForeignSessionDirUntouched(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	project := t.TempDir()
	foreign := filepath.Join(project, brand.DirName, "sessions", "2025")
	must(t, os.MkdirAll(foreign, 0o755))
	must(t, os.Chmod(filepath.Join(project, brand.DirName), 0o700))
	must(t, os.WriteFile(filepath.Join(foreign, "rollout.jsonl"), []byte("theirs\n"), 0o644))
	must(t, os.Chmod(foreign, 0o755))
	ancient := time.Now().Add(-400 * 24 * time.Hour)
	must(t, os.Chtimes(foreign, ancient, ancient))
	before := listTree(t, foreign)

	var m map[string]any
	if err := json.Unmarshal(loadHookFixtures(t)["subagent-start.json"], &m); err != nil {
		t.Fatal(err)
	}
	m["session_id"] = "2025"
	body, _ := json.Marshal(m)

	cleanupRecorded(t, project)
	port := freePort(t)
	for round := 0; round < 2; round++ { // the second start runs retention again
		if r := runBin(t, project, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port)); r.code != 0 {
			t.Fatalf("serve: exit %d stderr %q", r.code, r.stderr)
		}
		if code, got := postHook(t, port, body); code != 200 || got != "{}" {
			t.Fatalf("post: %d %q", code, got)
		}
		if r := runBin(t, project, "stop"); r.code != 0 {
			t.Fatalf("stop: %d %q", r.code, r.stderr)
		}
	}
	after := listTree(t, foreign)
	if !reflect.DeepEqual(keys(before), keys(after)) {
		t.Errorf("foreign directory: entries %v became %v", keys(before), keys(after))
	}
	for p, md := range before {
		if after[p] != md {
			t.Errorf("foreign directory: %s mode %v became %v", p, md, after[p])
		}
	}
	if b, _ := os.ReadFile(filepath.Join(foreign, "rollout.jsonl")); string(b) != "theirs\n" {
		t.Error("foreign file changed")
	}
	logText, _ := os.ReadFile(pathsFor(project).serverLog)
	if !bytes.Contains(logText, []byte("not a session of this store")) {
		t.Errorf("no warning for the foreign directory:\n%s", logText)
	}
}
