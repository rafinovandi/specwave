//go:build unix

package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func mode(t *testing.T, path string) fs.FileMode {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func TestModesOnCreate(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)

	st, _ := openStore(t, Options{Dir: filepath.Join(t.TempDir(), "a", "store")})
	sess, _ := mustOpenSession(t, st, "s1")
	mustAppend(t, sess, mkEvent(t, idGen(), "s1", 0))
	if err := sess.Flush(); err != nil {
		t.Fatal(err)
	}
	sdir := filepath.Join(st.SessionsDir(), "s1")
	for path, want := range map[string]fs.FileMode{
		st.opts.Dir:                   0o700,
		st.SessionsDir():              0o700,
		sdir:                          0o700,
		filepath.Join(sdir, logName):  0o600,
		filepath.Join(sdir, metaName): 0o600,
		filepath.Dir(st.opts.Dir):     0o700, // parent made by Open
	} {
		if got := mode(t, path); got != want {
			t.Errorf("%s: mode %04o, want %04o", path, got, want)
		}
	}
}

func TestModesSetExactly(t *testing.T) {
	dir := seedLog(t, "s1", nil)
	sdir := filepath.Join(dir, sessionsDir, "s1")
	for _, p := range []string{dir, filepath.Join(dir, sessionsDir), sdir} {
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(sdir, logName), 0o644); err != nil {
		t.Fatal(err)
	}
	st, _ := openStore(t, Options{Dir: dir})
	mustOpenSession(t, st, "s1")
	for _, p := range []string{filepath.Join(dir, sessionsDir), sdir} {
		if got := mode(t, p); got != 0o700 {
			t.Errorf("%s: mode %04o, want 0700", p, got)
		}
	}
	// store.dir existed before Open: it may be a directory the user keeps
	// other things in (or, from a project file, one outside the store's
	// control), so its mode is left alone (stage 5, SEC-05).
	if got := mode(t, dir); got != 0o755 {
		t.Errorf("existing store dir: mode %04o, want 0755 (not tightened)", got)
	}
	if got := mode(t, filepath.Join(sdir, logName)); got != 0o600 {
		t.Errorf("log mode %04o, want 0600", got)
	}
}

func TestUnsafePathsRefused(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	if err := os.WriteFile(outside, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		setup func(t *testing.T, sdir string)
	}{
		{"log is a symlink", func(t *testing.T, sdir string) {
			if err := os.Symlink(outside, filepath.Join(sdir, logName)); err != nil {
				t.Fatal(err)
			}
		}},
		{"log is a hard link", func(t *testing.T, sdir string) {
			if err := os.Link(outside, filepath.Join(sdir, logName)); err != nil {
				t.Skipf("hard link: %v", err)
			}
		}},
		{"log is a directory", func(t *testing.T, sdir string) {
			if err := os.Mkdir(filepath.Join(sdir, logName), 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"log is a FIFO", func(t *testing.T, sdir string) {
			if err := syscall.Mkfifo(filepath.Join(sdir, logName), 0o600); err != nil {
				t.Skipf("mkfifo: %v", err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "store")
			sdir := filepath.Join(dir, sessionsDir, "s1")
			if err := os.MkdirAll(sdir, 0o700); err != nil {
				t.Fatal(err)
			}
			tt.setup(t, sdir)
			st, _ := openStore(t, Options{Dir: dir})
			done := make(chan struct{})
			var sess *Session
			var err error
			go func() {
				sess, _, err = st.OpenSession("s1")
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("OpenSession blocked")
			}
			if !errors.Is(err, ErrUnsafePath) {
				t.Fatalf("err %v, want ErrUnsafePath", err)
			}
			if sess == nil || !sess.Degraded() || !st.Degraded() {
				t.Fatal("want a degraded session")
			}
			if err := sess.Append(mkEvent(t, idGen(), "s1", 0)); !errors.Is(err, ErrDegraded) {
				t.Errorf("Append: %v, want ErrDegraded", err)
			}
			b, _ := os.ReadFile(outside)
			if string(b) != "keep\n" {
				t.Errorf("outside file changed: %q", b)
			}
			if got := mode(t, outside); got != 0o644 {
				t.Errorf("outside file mode changed to %04o", got)
			}
		})
	}
}

func TestUnsafeDirsRefused(t *testing.T) {
	target := t.TempDir()
	t.Run("store dir is a symlink", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "store")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		st, err := Open(Options{Dir: link})
		if !errors.Is(err, ErrUnsafePath) || st == nil || !st.Degraded() {
			t.Fatalf("Open: %v, degraded %v", err, st != nil && st.Degraded())
		}
		sess, _, err := st.OpenSession("s1")
		if err == nil || sess == nil || !sess.Degraded() {
			t.Fatalf("OpenSession on an unusable store: %v", err)
		}
		if err := sess.Append(mkEvent(t, idGen(), "s1", 0)); !errors.Is(err, ErrDegraded) {
			t.Errorf("Append: %v", err)
		}
		if _, err := st.List(); err == nil {
			t.Error("List on an unusable store: want error")
		}
		if _, err := st.Prune(); err == nil {
			t.Error("Prune on an unusable store: want error")
		}
		if _, err := st.ReadAfter("s1", ""); err == nil {
			t.Error("ReadAfter on an unusable store: want error")
		}
		_ = st.Close()
	})
	t.Run("sessions dir is a symlink", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "store")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, sessionsDir)); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(Options{Dir: dir}); !errors.Is(err, ErrUnsafePath) {
			t.Fatalf("Open: %v", err)
		}
	})
	t.Run("session dir is a symlink", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "store")
		if err := os.MkdirAll(filepath.Join(dir, sessionsDir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, sessionsDir, "s1")); err != nil {
			t.Fatal(err)
		}
		st, _ := openStore(t, Options{Dir: dir})
		if _, _, err := st.OpenSession("s1"); !errors.Is(err, ErrUnsafePath) {
			t.Fatalf("OpenSession: %v", err)
		}
		if _, err := st.ReadAfter("s1", ""); !errors.Is(err, ErrUnsafePath) {
			t.Errorf("ReadAfter: %v", err)
		}
		// Prune skips it without following it, whatever its target's age.
		old := time.Now().Add(-60 * 24 * time.Hour)
		_ = os.Chtimes(target, old, old)
		if removed, _ := st.Prune(); len(removed) != 0 {
			t.Errorf("pruned %v", removed)
		}
		entries, _ := os.ReadDir(target)
		if len(entries) != 0 {
			t.Errorf("symlink target written: %v", entries)
		}
	})
	t.Run("meta.json symlink is replaced, not followed", func(t *testing.T) {
		dir := seedLog(t, "s1", nil)
		victim := filepath.Join(target, "victim.json")
		if err := os.WriteFile(victim, []byte("orig"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(victim, filepath.Join(dir, sessionsDir, "s1", metaName)); err != nil {
			t.Fatal(err)
		}
		st, _ := openStore(t, Options{Dir: dir})
		mustOpenSession(t, st, "s1")
		if b, _ := os.ReadFile(victim); string(b) != "orig" {
			t.Errorf("symlink target written: %q", b)
		}
		fi, err := os.Lstat(filepath.Join(dir, sessionsDir, "s1", metaName))
		if err != nil || fi.Mode()&fs.ModeSymlink != 0 || fi.Mode().Perm() != 0o600 {
			t.Errorf("meta.json not a private regular file: %v %v", fi, err)
		}
	})
}

func skipIfRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
}

// TestDegradedReadOnlyDir: the sessions directory is read-only, so a new
// session cannot be created. The append path returns at once and the store
// reports degraded.
func TestDegradedReadOnlyDir(t *testing.T) {
	skipIfRoot(t)
	logs := &syncBuffer{}
	st, _ := openStore(t, Options{Logger: testLogger(logs)})
	if err := os.Chmod(st.SessionsDir(), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(st.SessionsDir(), 0o700) })

	sess, rec, err := st.OpenSession("s1")
	if err == nil || sess == nil {
		t.Fatalf("OpenSession = %v, %v; want a degraded session and an error", sess, err)
	}
	if len(rec.Events) != 0 || !sess.Degraded() || !st.Degraded() {
		t.Fatal("want degraded")
	}
	g := idGen()
	start := time.Now()
	for i := 0; i < 1000; i++ {
		if err := sess.Append(mkEvent(t, g, "s1", i)); !errors.Is(err, ErrDegraded) {
			t.Fatalf("Append: %v, want ErrDegraded", err)
		}
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("1000 degraded appends took %v", d)
	}
	if _, err := sess.ReadAfter(""); !errors.Is(err, ErrDegraded) {
		t.Errorf("ReadAfter: %v", err)
	}
	if err := sess.Close(); err != nil {
		t.Errorf("Close of a degraded session: %v", err)
	}
	if n := strings.Count(logs.String(), "continuing in memory"); n != 1 {
		t.Errorf("degraded warning logged %d times, want once:\n%s", n, logs.String())
	}
}

// TestDegradedReadOnlyLog: an existing log that cannot be opened for
// writing is still replayed, without repair, and appends are dropped.
func TestDegradedReadOnlyLog(t *testing.T) {
	skipIfRoot(t)
	g := idGen()
	e := mkEvent(t, g, "s1", 0)
	line, _ := e.MarshalJSON()
	dir := seedLog(t, "s1", append(append(line, '\n'), []byte(`{"torn`)...))
	logFile := filepath.Join(dir, sessionsDir, "s1", logName)
	if err := os.Chmod(logFile, 0o400); err != nil {
		t.Fatal(err)
	}
	var floored string
	st, _ := openStore(t, Options{Dir: dir, floor: func(id string) error { floored = id; return nil }})
	sess, rec, err := st.OpenSession("s1")
	if err == nil || sess == nil || !sess.Degraded() {
		t.Fatalf("want degraded session with error, got %v", err)
	}
	if len(rec.Events) != 1 || rec.Events[0].ID != e.ID || floored != e.ID {
		t.Errorf("read-only recovery: %+v floored %q", rec, floored)
	}
	if err := sess.Append(mkEvent(t, g, "s1", 1)); !errors.Is(err, ErrDegraded) {
		t.Errorf("Append: %v", err)
	}
	// Read through the store falls back to the file.
	got, err := st.ReadAfter("s1", "")
	if err != nil || len(got) != 1 {
		t.Errorf("ReadAfter: %v, %v", got, err)
	}
}

// TestDegradedWriteFailure: a write that fails on an open log (disk full,
// I/O error) drops the partial line and degrades the session.
func TestDegradedWriteFailure(t *testing.T) {
	calls := 0
	write := func(f *os.File, b []byte) (int, error) {
		calls++
		if calls == 3 {
			n, _ := f.Write(b[:len(b)/2]) // a partial line reaches the file
			return n, syscall.ENOSPC
		}
		return f.Write(b)
	}
	st, _ := openStore(t, Options{writeFile: write})
	sess, _ := mustOpenSession(t, st, "s1")
	g := idGen()
	e0, e1, e2, e3 := mkEvent(t, g, "s1", 0), mkEvent(t, g, "s1", 1), mkEvent(t, g, "s1", 2), mkEvent(t, g, "s1", 3)
	mustAppend(t, sess, e0, e1)
	if err := sess.Append(e2); !errors.Is(err, ErrDegraded) || !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("failed write: %v", err)
	}
	if !sess.Degraded() || !st.Degraded() {
		t.Fatal("want degraded")
	}
	if err := sess.Append(e3); !errors.Is(err, ErrDegraded) {
		t.Errorf("after failure: %v", err)
	}
	if calls != 3 {
		t.Errorf("degraded Append touched the disk: %d writes", calls)
	}
	lines := readLines(t, logPath(st, "s1"))
	if len(lines) != 2 {
		t.Fatalf("log has %d lines, want the 2 complete ones", len(lines))
	}
	got, err := sess.ReadAfter("")
	if err != nil || len(got) != 2 {
		t.Errorf("ReadAfter: %d events, %v", len(got), err)
	}
}

func TestDegradedSyncFailure(t *testing.T) {
	fail := func(*os.File) error { return syscall.EIO }
	st, clk := openStore(t, Options{syncFile: fail})
	sess, _ := mustOpenSession(t, st, "s1")
	g := idGen()
	mustAppend(t, sess, mkEvent(t, g, "s1", 0))
	clk.fireAll()
	deadline := time.Now().Add(5 * time.Second)
	for !sess.Degraded() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !sess.Degraded() {
		t.Fatal("fsync failure must degrade the session")
	}
	if err := sess.Append(mkEvent(t, g, "s1", 1)); !errors.Is(err, ErrDegraded) {
		t.Errorf("Append after fsync failure: %v", err)
	}
	if err := sess.Flush(); !errors.Is(err, ErrDegraded) || !errors.Is(err, syscall.EIO) {
		t.Errorf("Flush of a degraded session: %v, want ErrDegraded wrapping EIO", err)
	}
	if err := sess.Close(); err != nil {
		t.Errorf("Close after an earlier fsync failure: %v, want nil (nothing left to sync)", err)
	}
}

// TestMetaFailureIsNotDegraded: on POSIX an open log stays writable when its
// directory turns read-only; only meta.json updates fail, and those are
// logged, not fatal.
func TestMetaFailureIsNotDegraded(t *testing.T) {
	skipIfRoot(t)
	logs := &syncBuffer{}
	st, _ := openStore(t, Options{Logger: testLogger(logs)})
	sess, _ := mustOpenSession(t, st, "s1")
	sdir := filepath.Join(st.SessionsDir(), "s1")
	if err := os.Chmod(sdir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sdir, 0o700) })
	g := idGen()
	mustAppend(t, sess, mkEvent(t, g, "s1", 0))
	if err := sess.Flush(); err != nil {
		t.Fatal(err)
	}
	mustAppend(t, sess, mkEvent(t, g, "s1", 1))
	if err := sess.Flush(); err != nil {
		t.Fatal(err)
	}
	if sess.Degraded() {
		t.Error("a meta.json failure must not degrade the log")
	}
	if n := strings.Count(logs.String(), "meta.json not updated"); n != 1 {
		t.Errorf("meta warning logged %d times, want once", n)
	}
	if lines := readLines(t, logPath(st, "s1")); len(lines) != 2 {
		t.Errorf("log lines %d, want 2", len(lines))
	}
}
