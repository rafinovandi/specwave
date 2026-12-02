package project

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// update rewrites the expected projections: go test ./internal/project -update
var update = flag.Bool("update", false, "rewrite testdata/sessions/*.state.json and *.expected.json from the current projector")

// sessionsDir is the shared golden set (testdata/sessions/README.md).
var sessionsDir = filepath.Join("..", "..", "testdata", "sessions")

const (
	eventsSuffix = ".events.jsonl"
	stateSuffix  = ".state.json"
	// expectedSuffix stands in for stateSuffix when the expected projection
	// is also compared byte for byte: the bundled demo session, whose
	// demo.expected.json the install matrix compares with what the release
	// binary serves on every platform (FR-73, TRD §11, add-demo-session).
	expectedSuffix = ".expected.json"
	// maxLine caps one log line, as the store does: the 1 MiB hook body
	// limit (SEC-04) plus a margin.
	maxLine = 1<<20 + 64<<10
)

type goldenSession struct {
	name   string
	events []event.Event
}

// statePath is the expected projection of the golden session name:
// <name>.expected.json when that file exists, else <name>.state.json.
func statePath(name string) string {
	p := filepath.Join(sessionsDir, name+expectedSuffix)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return filepath.Join(sessionsDir, name+stateSuffix)
}

// byteExact reports whether the expected projection at path is compared
// byte for byte as well as parsed.
func byteExact(path string) bool { return strings.HasSuffix(path, expectedSuffix) }

// loadSessions reads every <name>.events.jsonl in testdata/sessions, sorted by
// name, and checks that each has one expected projection (<name>.state.json
// or <name>.expected.json, not both) and the reverse.
func loadSessions(t *testing.T) []goldenSession {
	t.Helper()
	evFiles, err := filepath.Glob(filepath.Join(sessionsDir, "*"+eventsSuffix))
	if err != nil {
		t.Fatal(err)
	}
	var expected []string
	for _, suffix := range []string{stateSuffix, expectedSuffix} {
		m, err := filepath.Glob(filepath.Join(sessionsDir, "*"+suffix))
		if err != nil {
			t.Fatal(err)
		}
		expected = append(expected, m...)
	}
	if len(evFiles) < 2 {
		t.Fatalf("found %d golden sessions in %s, want at least 2", len(evFiles), sessionsDir)
	}
	sort.Strings(evFiles)
	names := map[string]bool{}
	var out []goldenSession
	for _, f := range evFiles {
		name := strings.TrimSuffix(filepath.Base(f), eventsSuffix)
		names[name] = true
		out = append(out, goldenSession{name: name, events: readEvents(t, f)})
	}
	if !*update {
		seen := map[string]string{}
		for _, f := range expected {
			base := filepath.Base(f)
			name := strings.TrimSuffix(strings.TrimSuffix(base, stateSuffix), expectedSuffix)
			if !names[name] {
				t.Errorf("%s has no matching %s%s", base, name, eventsSuffix)
			}
			if other, dup := seen[name]; dup {
				t.Errorf("%s and %s both hold the expected state of %s; keep one", other, base, name)
			}
			seen[name] = base
		}
	}
	return out
}

// readEvents decodes one JSONL log, failing on any line Decode rejects.
func readEvents(t *testing.T, path string) []event.Event {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []event.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		e, err := event.Decode(line)
		if err != nil {
			t.Fatalf("%s:%d: %v", filepath.Base(path), n, err)
		}
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return out
}

// marshalState is the golden file form: indented JSON with a final newline.
func marshalState(t *testing.T, s State) []byte {
	t.Helper()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// parse decodes JSON into generic values. Golden files are compared parsed,
// never as bytes: encoding/json escapes <, > and & in strings, and a writer
// in another language (the TypeScript reducer) may space or escape
// differently.
func parse(t *testing.T, what string, b []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return v
}

func TestGoldenSessions(t *testing.T) {
	for _, gs := range loadSessions(t) {
		t.Run(gs.name, func(t *testing.T) {
			got := marshalState(t, Fold(gs.events))
			path := statePath(gs.name)
			if *update {
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run go test ./internal/project -update to create it)", err)
			}
			if !reflect.DeepEqual(parse(t, "projection", got), parse(t, path, want)) {
				t.Errorf("fold(%s%s) differs from %s\ngot:\n%s", gs.name, eventsSuffix, filepath.Base(path), got)
			}
			// A byte-exact golden (the demo, TRD §11 release gate) must also
			// be the projector's own encoding, byte for byte, on every OS:
			// encoding/json is deterministic, so a difference here is a
			// platform difference or a hand edit.
			if byteExact(path) && !bytes.Equal(got, want) {
				t.Errorf("FR-73: fold(%s%s) is not byte-identical to %s (same values, other bytes: "+
					"line endings or formatting); rewrite it with -update", gs.name, eventsSuffix, filepath.Base(path))
			}
		})
	}
}

// TestGoldenEventsAreWellFormed keeps the golden logs realistic: every
// event of a v0 kind passes Validate, ids increase strictly (ingest order),
// and ts never goes backwards. Events of other kinds are there on purpose
// (NFR-07) and only need to decode.
func TestGoldenEventsAreWellFormed(t *testing.T) {
	for _, gs := range loadSessions(t) {
		t.Run(gs.name, func(t *testing.T) {
			unknown := 0
			for i, e := range gs.events {
				if !event.Known(e.Kind) {
					unknown++
				} else if err := e.Validate(); err != nil {
					t.Errorf("event %d (%s): %v", i+1, e.ID, err)
				}
				if i > 0 {
					prev := gs.events[i-1]
					if e.ID <= prev.ID {
						t.Errorf("event %d: id %s does not sort after %s", i+1, e.ID, prev.ID)
					}
					if e.TS.Before(prev.TS) {
						t.Errorf("event %d: ts %v before %v", i+1, e.TS, prev.TS)
					}
				}
			}
			t.Logf("%d events, %d of unknown kind", len(gs.events), unknown)
		})
	}
}

// keysInt returns the keys of m in increasing order.
func keysInt(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

// allPrefixes is the session length up to which TestGoldenDeterminism folds
// every prefix from scratch.
const allPrefixes = 256

// prefixChecked reports whether TestGoldenDeterminism folds prefix i (events
// 0..i) from scratch: always in a session of at most allPrefixes events;
// otherwise the first allPrefixes, every 32nd, the last 8, and every prefix
// within 2 events of a ring event (see ringEdges).
func prefixChecked(i, n int, edges map[int]bool) bool {
	if n <= allPrefixes || i < allPrefixes || i%32 == 0 || i >= n-8 {
		return true
	}
	for j := i - 2; j <= i+2; j++ {
		if edges[j] {
			return true
		}
	}
	return false
}

// ringEdge reports whether applying event i changed the live message ring in
// a way worth a from-scratch check: the first message dropped, or the
// backing array replaced (pushMessage moving its window).
func ringEdge(before, after []Message, dropped bool) bool {
	backingEnd := func(m []Message) *Message {
		if cap(m) == 0 {
			return nil
		}
		return &m[:cap(m)][cap(m)-1]
	}
	firstDrop := !dropped && len(before) == MessageCapacity && len(after) == MessageCapacity && before[0].ID != after[0].ID
	return firstDrop || (len(before) > 0 && backingEnd(before) != backingEnd(after))
}

// TestGoldenDeterminism folds each session five times and requires identical
// bytes (FR-72). Live folding, one Apply at a time with a snapshot taken
// after every event, must give the same bytes as Fold (replay).
func TestGoldenDeterminism(t *testing.T) {
	for _, gs := range loadSessions(t) {
		t.Run(gs.name, func(t *testing.T) {
			first := marshalState(t, Fold(gs.events))
			for i := 1; i < 5; i++ {
				if again := marshalState(t, Fold(gs.events)); !bytes.Equal(again, first) {
					t.Fatalf("fold %d differs from fold 1", i+1)
				}
			}
			live := New()
			var snaps []State
			edges := map[int]bool{}
			dropped := false
			for i, e := range gs.events {
				before := live.Messages
				live = Apply(live, e)
				if ringEdge(before, live.Messages, dropped) {
					edges[i] = true
				}
				dropped = dropped || (len(before) == MessageCapacity && before[0].ID != live.Messages[0].ID)
				snaps = append(snaps, live.Clone())
			}
			if got := marshalState(t, live); !bytes.Equal(got, first) {
				t.Errorf("incremental Apply differs from Fold")
			}
			if got := marshalState(t, snaps[len(snaps)-1]); !bytes.Equal(got, first) {
				t.Errorf("last snapshot differs from Fold")
			}
			// Each prefix folded from scratch equals the snapshot taken at
			// that point: no state leaks between events. The check is
			// quadratic, so a long (generated) session checks the prefixes
			// prefixChecked picks instead of all of them.
			checked := 0
			for i := range gs.events {
				if !prefixChecked(i, len(gs.events), edges) {
					continue
				}
				checked++
				if !bytes.Equal(marshalState(t, Fold(gs.events[:i+1])), marshalState(t, snaps[i])) {
					t.Fatalf("prefix %d: Fold differs from the live snapshot", i+1)
				}
			}
			t.Logf("%d of %d prefixes folded from scratch; ring edges at %v", checked, len(gs.events), keysInt(edges))
		})
	}
}
