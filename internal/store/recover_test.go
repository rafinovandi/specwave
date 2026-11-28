package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

const tornFixture = "testdata/torn.events.jsonl"

// seedLog writes data as sessions/<id>/events.jsonl under a new store dir
// and returns that dir.
func seedLog(t *testing.T, id string, data []byte) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "store")
	sdir := filepath.Join(dir, sessionsDir, id)
	if err := os.MkdirAll(sdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdir, logName), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRecoverTornFixture(t *testing.T) {
	data, err := os.ReadFile(tornFixture)
	if err != nil {
		t.Fatal(err)
	}
	last := bytes.LastIndexByte(data, '\n')
	if last < 0 || last == len(data)-1 {
		t.Fatal("fixture must end with a partial line")
	}
	dir := seedLog(t, "torn", data)

	var floored []string
	st, _ := openStore(t, Options{Dir: dir, floor: func(id string) error {
		floored = append(floored, id)
		return nil
	}})
	sess, rec := mustOpenSession(t, st, "torn")

	wantIDs := []string{"01JDK3W8Q2M7X4T9B6N5R0T100", "01JDK3W8Q2M7X4T9B6N5R0T101", "01JDK3W8Q2M7X4T9B6N5R0T102"}
	if got := ids(rec.Events); !reflect.DeepEqual(got, wantIDs) {
		t.Fatalf("recovered %v, want %v", got, wantIDs)
	}
	if rec.TornBytes != int64(len(data)-last-1) {
		t.Errorf("TornBytes %d, want %d", rec.TornBytes, len(data)-last-1)
	}
	if rec.Skipped.Total() != 0 {
		t.Errorf("skipped %+v, want none", rec.Skipped)
	}
	if rec.LastID != wantIDs[2] || !reflect.DeepEqual(floored, []string{wantIDs[2]}) {
		t.Errorf("LastID %q, floored %v; want the last id once", rec.LastID, floored)
	}
	got, err := os.ReadFile(logPath(st, "torn"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data[:last+1]) {
		t.Fatalf("file not truncated to the last complete line:\n%s", got)
	}

	// Appends continue after the repaired tail, on a line of their own.
	g := idGen()
	if err := g.Floor(rec.LastID); err != nil {
		t.Fatal(err)
	}
	next := mkEvent(t, g, "torn", 9)
	mustAppend(t, sess, next)
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	_, rec2 := mustOpenSession(t, st, "torn")
	if want := append(append([]string(nil), wantIDs...), next.ID); !reflect.DeepEqual(ids(rec2.Events), want) {
		t.Fatalf("after reopen %v, want %v", ids(rec2.Events), want)
	}
	if rec2.TornBytes != 0 {
		t.Errorf("second recovery TornBytes %d", rec2.TornBytes)
	}
	m := st.mustMeta(t, "torn")
	if m.Events != 4 || m.LastID != next.ID || !m.FirstTS.Equal(rec.Events[0].TS) {
		t.Errorf("meta after recovery %+v", m)
	}
}

func (s *Store) mustMeta(t *testing.T, id string) Meta {
	t.Helper()
	m, err := readMeta(filepath.Join(s.SessionsDir(), id))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestRecoverSkipsBadLines(t *testing.T) {
	g := idGen()
	line := func(e event.Event) string {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	e0, e1, e2 := mkEvent(t, g, "s1", 0), mkEvent(t, g, "s1", 1), mkEvent(t, g, "s1", 2)
	foreign := mkEvent(t, g, "s2", 3)
	badID := mkEvent(t, g, "s1", 4)
	badID.ID = "not-a-ulid"
	long := mkEvent(t, g, "s1", 5)
	long.Payload = json.RawMessage(`"` + strings.Repeat("y", MaxLineBytes) + `"`)
	v1 := strings.Replace(line(mkEvent(t, g, "s1", 6)), `"v":0`, `"v":1`, 1)

	lines := []string{
		line(e0),
		"",                     // blank
		"{not json",            // corrupt
		line(foreign),          // another session
		line(badID),            // invalid id
		line(long),             // over MaxLineBytes
		v1,                     // unsupported version
		"null",                 // corrupt
		line(e1) + "\r",        // CRLF still decodes
		`{"v":0,"kind":"note"`, // corrupt (unterminated) but newline-ended
		line(e2),
	}
	data := strings.Join(lines, "\n") + "\n" + strings.Repeat("z", 3*readBufSize) // torn, longer than one buffer
	dir := seedLog(t, "s1", []byte(data))
	logs := &syncBuffer{}
	st, _ := openStore(t, Options{Dir: dir, Logger: testLogger(logs)})
	_, rec := mustOpenSession(t, st, "s1")

	if got, want := ids(rec.Events), []string{e0.ID, e1.ID, e2.ID}; !reflect.DeepEqual(got, want) {
		t.Fatalf("recovered %v, want %v", got, want)
	}
	want := Skipped{TooLong: 1, Corrupt: 4, Unsupported: 1, Foreign: 2}
	if rec.Skipped != want {
		t.Errorf("skipped %+v, want %+v", rec.Skipped, want)
	}
	if rec.TornBytes != int64(3*readBufSize) {
		t.Errorf("TornBytes %d", rec.TornBytes)
	}
	fi, err := os.Stat(logPath(st, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() != int64(len(data)-3*readBufSize) {
		t.Errorf("size %d after repair, want %d: skipped complete lines must stay", fi.Size(), len(data)-3*readBufSize)
	}
	if out := logs.String(); !strings.Contains(out, "discarded lines") || strings.Contains(out, "yyyy") {
		t.Errorf("recovery log line missing or leaks content: %s", out)
	}
}

func TestRecoverFloorAhead(t *testing.T) {
	g := idGen()
	e := mkEvent(t, g, "s1", 0)
	b, _ := json.Marshal(e)
	dir := seedLog(t, "s1", append(b, '\n'))
	logs := &syncBuffer{}
	floorErr := fmt.Errorf("%w: test", event.ErrFloorAhead)
	st, _ := openStore(t, Options{Dir: dir, Logger: testLogger(logs), floor: func(string) error { return floorErr }})
	sess, rec, err := st.OpenSession("s1")
	if err != nil {
		t.Fatalf("ErrFloorAhead must not fail the open: %v", err)
	}
	if !errors.Is(rec.FloorErr, event.ErrFloorAhead) || len(rec.Events) != 1 {
		t.Errorf("rec %+v", rec)
	}
	if sess.Degraded() {
		t.Error("ErrFloorAhead must not degrade the session")
	}
	if !strings.Contains(logs.String(), "id floor refused") {
		t.Errorf("floor refusal not logged: %s", logs.String())
	}
}

// TestRecoverRealFloor checks the default floor is event.FloorID: an id
// minted after recovery sorts after the recovered log.
func TestRecoverRealFloor(t *testing.T) {
	future := time.Now().Add(time.Hour)
	g := event.NewGenerator(func() time.Time { return future }, nil)
	e := mkEvent(t, g, "s1", 0)
	b, _ := json.Marshal(e)
	dir := seedLog(t, "s1", append(b, '\n'))
	st, err := Open(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, _, err := st.OpenSession("s1"); err != nil {
		t.Fatal(err)
	}
	if next := event.NewID(); next <= e.ID {
		t.Errorf("NewID %s does not sort after the recovered %s", next, e.ID)
	}
}

func TestRecoverEmptyAndMissing(t *testing.T) {
	dir := seedLog(t, "s1", nil)
	st, _ := openStore(t, Options{Dir: dir})
	_, rec := mustOpenSession(t, st, "s1")
	if len(rec.Events) != 0 || rec.LastID != "" || rec.TornBytes != 0 {
		t.Errorf("empty log: %+v", rec)
	}
	_, rec = mustOpenSession(t, st, "fresh")
	if len(rec.Events) != 0 {
		t.Errorf("new session: %+v", rec)
	}
	if _, err := os.Stat(logPath(st, "fresh")); err != nil {
		t.Errorf("new session log not created: %v", err)
	}
}

func TestScanLines(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		max      int
		lines    []string
		complete int64
		tooLong  int
	}{
		{"empty", "", 10, nil, 0, 0},
		{"one line", "abc\n", 10, []string{"abc"}, 4, 0},
		{"torn only", "abc", 10, nil, 0, 0},
		{"torn tail", "a\nbc", 10, []string{"a"}, 2, 0},
		{"blank lines", "\n\n", 10, []string{"", ""}, 2, 0},
		{"exactly max", "abcd\n", 4, []string{"abcd"}, 5, 0},
		{"over max", "abcde\nf\n", 4, []string{"f"}, 8, 1},
		{"over max torn", "a\nbcdefgh", 4, []string{"a"}, 2, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			var ends []int64
			res, err := scanLines(strings.NewReader(tt.in), 0, tt.max, func(line []byte, end int64) error {
				got = append(got, string(line))
				ends = append(ends, end)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.lines) || res.complete != tt.complete || res.tooLong != tt.tooLong {
				t.Errorf("lines %q complete %d tooLong %d; want %q %d %d", got, res.complete, res.tooLong, tt.lines, tt.complete, tt.tooLong)
			}
			if len(ends) > 0 && ends[len(ends)-1] != tt.complete {
				t.Errorf("last end %d, want %d", ends[len(ends)-1], tt.complete)
			}
		})
	}
}

// TestScanLinesAcrossBuffers covers lines that span several bufio fills,
// below and above the cap.
func TestScanLinesAcrossBuffers(t *testing.T) {
	big := strings.Repeat("a", 3*readBufSize+7)
	huge := strings.Repeat("b", 5*readBufSize)
	in := big + "\n" + huge + "\nshort\n" + huge // last one torn
	var got []int
	res, err := scanLines(strings.NewReader(in), 100, 4*readBufSize, func(line []byte, end int64) error {
		got = append(got, len(line))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []int{len(big), len("short")}) {
		t.Errorf("line lengths %v", got)
	}
	if res.tooLong != 1 {
		t.Errorf("tooLong %d, want 1", res.tooLong)
	}
	if want := int64(100 + len(in) - len(huge)); res.complete != want {
		t.Errorf("complete %d, want %d", res.complete, want)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestScanLinesReadError(t *testing.T) {
	if _, err := scanLines(errReader{}, 0, 10, func([]byte, int64) error { return nil }); err == nil {
		t.Fatal("want read error")
	}
}
