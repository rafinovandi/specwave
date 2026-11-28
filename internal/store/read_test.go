package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

func TestReadAfter(t *testing.T) {
	st, _ := openStore(t, Options{})
	sess, _ := mustOpenSession(t, st, "s1")
	g := idGen()
	a, b, c := mkEvent(t, g, "s1", 0), mkEvent(t, g, "s1", 1), mkEvent(t, g, "s1", 2)
	mustAppend(t, sess, a, b, c)
	all := []string{a.ID, b.ID, c.ID}

	tests := []struct {
		name, after string
		want        []string
	}{
		{"empty id", "", all},
		{"after first", a.ID, []string{b.ID, c.ID}},
		{"after B", b.ID, []string{c.ID}},
		{"after last", c.ID, nil},
		{"unknown id", "01JDK3W8Q2M7X4T9B6N5R0ZZZZ", all},
		{"garbage id", "nope", all},
	}
	readers := map[string]func(string) ([]event.Event, error){
		"open session": sess.ReadAfter,
		"via store":    func(id string) ([]event.Event, error) { return st.ReadAfter("s1", id) },
	}
	check := func(t *testing.T, read func(string) ([]event.Event, error)) {
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				got, err := read(tt.after)
				if err != nil {
					t.Fatal(err)
				}
				if g := ids(got); !reflect.DeepEqual(g, tt.want) && !(len(g) == 0 && len(tt.want) == 0) {
					t.Errorf("ReadAfter(%q) = %v, want %v", tt.after, g, tt.want)
				}
			})
		}
	}
	for name, read := range readers {
		t.Run(name, func(t *testing.T) { check(t, read) })
	}

	// Closed session: read from disk; reopened: index rebuilt in recovery.
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	t.Run("closed session", func(t *testing.T) {
		check(t, func(id string) ([]event.Event, error) { return st.ReadAfter("s1", id) })
	})
	re, rec := mustOpenSession(t, st, "s1")
	if len(rec.Events) != 3 {
		t.Fatalf("recovered %d", len(rec.Events))
	}
	t.Run("reopened session", func(t *testing.T) { check(t, re.ReadAfter) })
}

// TestReadAfterUnsortedIndex covers a log whose ids are not increasing (not
// written by Append, but readable): lookup falls back to a linear scan and
// the first occurrence wins.
func TestReadAfterUnsortedIndex(t *testing.T) {
	g := idGen()
	a, b, c := mkEvent(t, g, "s1", 0), mkEvent(t, g, "s1", 1), mkEvent(t, g, "s1", 2)
	var data []byte
	for _, e := range []event.Event{c, a, b, a} {
		line, _ := json.Marshal(e)
		data = append(append(data, line...), '\n')
	}
	st, _ := openStore(t, Options{Dir: seedLog(t, "s1", data)})
	sess, _ := mustOpenSession(t, st, "s1")
	if sess.index.sorted {
		t.Fatal("index should be marked unsorted")
	}
	got, err := sess.ReadAfter(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{b.ID, a.ID}; !reflect.DeepEqual(ids(got), want) {
		t.Errorf("got %v, want %v", ids(got), want)
	}
	got, _ = sess.ReadAfter("01JDK3W8Q2M7X4T9B6N5R0ZZZZ")
	if len(got) != 4 {
		t.Errorf("unknown id: %d events, want 4", len(got))
	}
	got, _ = st.ReadAfter("s1", c.ID) // open session through the store
	if want := []string{a.ID, b.ID, a.ID}; !reflect.DeepEqual(ids(got), want) {
		t.Errorf("store read: %v, want %v", ids(got), want)
	}
}

func TestStoreReadAfterErrors(t *testing.T) {
	st, _ := openStore(t, Options{})
	if _, err := st.ReadAfter("../x", ""); !errors.Is(err, ErrInvalidSessionID) {
		t.Errorf("invalid id: %v", err)
	}
	if _, err := st.ReadAfter("missing", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing session: %v", err)
	}
	if err := os.Mkdir(filepath.Join(st.SessionsDir(), "nolog"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := st.ReadAfter("nolog", ""); err != nil || len(got) != 0 {
		t.Errorf("session without a log: %v, %v", got, err)
	}
	if err := os.Mkdir(filepath.Join(st.SessionsDir(), "Upper"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ReadAfter("upper", ""); !errors.Is(err, ErrCaseConflict) {
		t.Errorf("case variant: %v, want ErrCaseConflict", err)
	}
}

func TestMetaAndList(t *testing.T) {
	st, _ := openStore(t, Options{})
	g := idGen()
	s1, _ := mustOpenSession(t, st, "s1")
	e1a, e1b := mkEvent(t, g, "s1", 0), mkEvent(t, g, "s1", 5)
	e1b.HarnessVersion = "2.1.333"
	mustAppend(t, s1, e1a, e1b)
	if err := s1.Close(); err != nil {
		t.Fatal(err)
	}
	s2, _ := mustOpenSession(t, st, "s2")
	e2 := mkEvent(t, g, "s2", 10)
	mustAppend(t, s2, e2)
	if err := s2.Flush(); err != nil {
		t.Fatal(err)
	}

	m1 := st.mustMeta(t, "s1")
	want1 := Meta{V: MetaVersion, SessionID: "s1", Harness: "claude-code", HarnessVersion: "2.1.333",
		SchemaVersion: event.SchemaVersion, FirstTS: e1a.TS, LastTS: e1b.TS, Events: 2, LastID: e1b.ID}
	if !reflect.DeepEqual(m1, want1) {
		t.Errorf("meta.json s1:\n got %+v\nwant %+v", m1, want1)
	}

	// A session with a broken meta.json and a non-session entry.
	if err := os.MkdirAll(filepath.Join(st.SessionsDir(), "s3"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.SessionsDir(), "s3", metaName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(st.SessionsDir(), ".hidden"), 0o700); err != nil {
		t.Fatal(err)
	}

	list, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range list {
		got = append(got, m.SessionID)
	}
	// Newest first; s3 has no start time and sorts last.
	if want := []string{"s2", "s1", "s3"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("List order %v, want %v", got, want)
	}
	if list[0].Events != 1 || !list[0].FirstTS.Equal(e2.TS) {
		t.Errorf("open session s2 listed as %+v", list[0])
	}
	if list[1].Events != 2 || !list[1].FirstTS.Equal(e1a.TS) {
		t.Errorf("s1 listed as %+v", list[1])
	}
	if list[2].Events != 0 {
		t.Errorf("s3 listed as %+v", list[2])
	}
	if s2.Meta().Events != 1 {
		t.Errorf("Session.Meta %+v", s2.Meta())
	}
}

func TestPrune(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	type sess struct {
		id      string
		lastTS  time.Time // zero: no meta.json last_ts
		mtime   time.Time
		noMeta  bool
		corrupt bool
	}
	setup := []sess{
		{id: "old", lastTS: now.Add(-31 * day), mtime: now},
		{id: "recent", lastTS: now.Add(-29 * day), mtime: now.Add(-90 * day)},
		{id: "future", lastTS: now.Add(day), mtime: now.Add(-90 * day)},
		{id: "old-mtime", noMeta: true, mtime: now.Add(-31 * day)},
		{id: "new-mtime", noMeta: true, mtime: now.Add(-day)},
		{id: "corrupt-old", corrupt: true, mtime: now.Add(-40 * day)},
		{id: "zero-ts-old", mtime: now.Add(-40 * day)},
	}
	build := func(t *testing.T) string {
		dir := filepath.Join(t.TempDir(), "store")
		for _, s := range setup {
			sdir := filepath.Join(dir, sessionsDir, s.id)
			if err := os.MkdirAll(sdir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(sdir, logName), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			switch {
			case s.corrupt:
				if err := os.WriteFile(filepath.Join(sdir, metaName), []byte("nope"), 0o600); err != nil {
					t.Fatal(err)
				}
			case !s.noMeta:
				m := newMeta(s.id)
				m.LastTS = s.lastTS
				if err := writeMeta(sdir, m); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chtimes(sdir, s.mtime, s.mtime); err != nil {
				t.Fatal(err)
			}
		}
		// Entries that are not sessions are never touched.
		if err := os.WriteFile(filepath.Join(dir, sessionsDir, "stray-file"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		old := now.Add(-90 * day)
		_ = os.Chtimes(filepath.Join(dir, sessionsDir, "stray-file"), old, old)
		if err := os.Mkdir(filepath.Join(dir, sessionsDir, "..bad"), 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(filepath.Join(dir, sessionsDir, "..bad"), old, old)
		return dir
	}
	remaining := func(t *testing.T, dir string) []string {
		got, err := filepathGlob(filepath.Join(dir, sessionsDir))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	t.Run("prune at open", func(t *testing.T) {
		dir := build(t)
		openStore(t, Options{Dir: dir, Now: func() time.Time { return now }})
		want := []string{"..bad", "future", "new-mtime", "recent", "stray-file"}
		if got := remaining(t, dir); !reflect.DeepEqual(got, want) {
			t.Errorf("remaining %v, want %v", got, want)
		}
		if _, err := os.Stat(filepath.Join(dir, sessionsDir, "..bad")); err != nil {
			t.Errorf("invalid-name entry removed: %v", err)
		}
	})
	t.Run("keep set", func(t *testing.T) {
		dir := build(t)
		openStore(t, Options{Dir: dir, Keep: true, Now: func() time.Time { return now }})
		if got := remaining(t, dir); len(got) != len(setup)+2 {
			t.Errorf("store.keep: remaining %v, want all %d", got, len(setup)+2)
		}
	})
	t.Run("open session is not pruned", func(t *testing.T) {
		dir := build(t)
		st, _ := openStore(t, Options{Dir: dir, Keep: true, Now: func() time.Time { return now }})
		if _, _, err := st.OpenSession("old"); err != nil {
			t.Fatal(err)
		}
		removed, err := st.Prune()
		if err != nil {
			t.Fatal(err)
		}
		// "old" is open; its meta was rewritten from an empty log anyway.
		want := []string{"corrupt-old", "old-mtime", "zero-ts-old"}
		if !reflect.DeepEqual(removed, want) {
			t.Errorf("removed %v, want %v", removed, want)
		}
	})
}
