package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// Stage 5 (SEC-05): store.dir may name a directory that holds other things,
// so retention removes only directories that are recognisably this store's
// sessions: a regular, owned, single-link events.jsonl, or a meta.json whose
// session_id is the directory name. Anything else, however old, stays.
func TestPruneOnlySessionDirs(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	old := now.Add(-90 * 24 * time.Hour)
	dir := filepath.Join(t.TempDir(), "store")
	sessions := filepath.Join(dir, sessionsDir)
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	if err := os.WriteFile(outside, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	mk := func(name string, fill func(sdir string)) {
		sdir := filepath.Join(sessions, name)
		if err := os.MkdirAll(sdir, 0o700); err != nil {
			t.Fatal(err)
		}
		fill(sdir)
		if err := os.Chtimes(sdir, old, old); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p string) {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mk("with-log", func(s string) { write(filepath.Join(s, logName)) })
	mk("meta-only", func(s string) {
		m := newMeta("meta-only")
		m.LastTS = old
		if err := writeMeta(s, m); err != nil {
			t.Fatal(err)
		}
	})
	mk("empty", func(string) {})
	mk("user-files", func(s string) { write(filepath.Join(s, "notes.txt")) })
	mk("meta-other-id", func(s string) {
		m := newMeta("someone-else")
		m.LastTS = old
		if err := writeMeta(s, m); err != nil {
			t.Fatal(err)
		}
	})
	mk("log-is-dir", func(s string) {
		if err := os.Mkdir(filepath.Join(s, logName), 0o700); err != nil {
			t.Fatal(err)
		}
	})
	if runtime.GOOS != "windows" {
		mk("log-symlink", func(s string) {
			if err := os.Symlink(outside, filepath.Join(s, logName)); err != nil {
				t.Fatal(err)
			}
		})
		mk("log-hardlink", func(s string) {
			if err := os.Link(outside, filepath.Join(s, logName)); err != nil {
				t.Fatal(err)
			}
		})
	}

	openStore(t, Options{Dir: dir, Now: func() time.Time { return now }})
	got, err := filepathGlob(sessions)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"empty", "log-is-dir", "meta-other-id", "user-files"}
	if runtime.GOOS != "windows" {
		want = []string{"empty", "log-hardlink", "log-is-dir", "log-symlink", "meta-other-id", "user-files"}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("remaining %v, want %v (with-log and meta-only pruned, nothing else)", got, want)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("file outside the store touched: %v", err)
	}
}

// Stage 5 (SEC-05): Open creates a missing store.dir 0700 but leaves an
// existing one's mode alone; sessions/ is always the store's own and is
// tightened.
func TestOpenLeavesExistingStoreDirMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	existing := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	openStore(t, Options{Dir: existing})
	if got := mode(t, existing); got != 0o755 {
		t.Errorf("existing store.dir mode %04o, want 0755", got)
	}
	if got := mode(t, filepath.Join(existing, sessionsDir)); got != 0o700 {
		t.Errorf("sessions/ mode %04o, want 0700", got)
	}
	created := filepath.Join(t.TempDir(), "a", "b")
	openStore(t, Options{Dir: created})
	if got := mode(t, created); got != 0o700 {
		t.Errorf("created store.dir mode %04o, want 0700", got)
	}
}

// Stage 5 re-gate (data loss): a validly named directory under sessions/
// that is not empty and holds neither events.jsonl nor meta.json (a foreign
// sessions/2025/ with a rollout.jsonl) is never adopted: opening it fails
// with ErrNotSessionDir without degrading the store, nothing is written or
// chmodded there, List skips it, and retention keeps it however old.
func TestForeignSessionDirNotAdopted(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	old := now.Add(-400 * 24 * time.Hour)
	dir := filepath.Join(t.TempDir(), "store")
	foreign := filepath.Join(dir, sessionsDir, "2025")
	if err := os.MkdirAll(foreign, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreign, "rollout.jsonl"), []byte("theirs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(foreign, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(foreign, old, old); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, sessionsDir, "empty")
	if err := os.MkdirAll(empty, 0o700); err != nil {
		t.Fatal(err)
	}

	st, _ := openStore(t, Options{Dir: dir, Now: func() time.Time { return now }})
	if _, err := os.Stat(foreign); err != nil {
		t.Fatalf("retention removed the foreign directory: %v", err)
	}
	metas, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range metas {
		if m.SessionID == "2025" || m.SessionID == "empty" {
			t.Errorf("List includes %s", m.SessionID)
		}
	}
	sess, _, err := st.OpenSessionFunc("2025", nil)
	if !errors.Is(err, ErrNotSessionDir) || sess != nil {
		t.Fatalf("OpenSessionFunc(2025) = %v, %v; want nil, ErrNotSessionDir", sess, err)
	}
	if st.Degraded() {
		t.Error("a foreign directory degraded the whole store")
	}
	entries, _ := os.ReadDir(foreign)
	if len(entries) != 1 || entries[0].Name() != "rollout.jsonl" {
		t.Errorf("foreign directory now holds %v", entries)
	}
	if b, _ := os.ReadFile(filepath.Join(foreign, "rollout.jsonl")); string(b) != "theirs\n" {
		t.Error("foreign file changed")
	}
	if runtime.GOOS != "windows" {
		if got := mode(t, foreign); got != 0o755 {
			t.Errorf("foreign directory mode %04o, want 0755", got)
		}
	}
	// An empty directory is adopted (a session that crashed before its
	// first line).
	s2, _, err := st.OpenSessionFunc("empty", nil)
	if err != nil {
		t.Fatalf("empty directory: %v", err)
	}
	_ = s2.Close()
}
