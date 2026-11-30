package correlate

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// The fan-out logs in testdata/sessions are made from recorded Claude Code
// 2.1.332 payloads by internal/api's TestCorrelationFanOut (the only package
// that may import the adapter). Here each log is turned back into the
// adapter's output, by removing what the correlator added (derived events,
// the parent fields of agent.spawn), and replayed: the correlator must give
// the log back exactly, and the tree in testdata/correlate/<name>.tree.json.

var correlateDir = filepath.Join("..", "..", "..", "testdata", "correlate")
var sessionsDir = filepath.Join("..", "..", "..", "testdata", "sessions")

type treeFile struct {
	Agents             map[string]treeLink `json:"agents"`
	SpawnLinksCorrect  int                 `json:"spawn_links_correct"`
	SpawnLinks         int                 `json:"spawn_links"`
	SpawnBriefsCorrect int                 `json:"spawn_briefs_correct"`
}

type treeLink struct {
	Parent string `json:"parent"`
	Source string `json:"source"`
}

func readLog(t testing.TB, path string) []event.Event {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []event.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 2<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		e, err := event.Decode(line)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestFanOutReplay covers FR-31 (2-, 6-, 20-agent fan-outs, nested,
// interleaved), FR-40 and FR-41 on the adapter's real output shapes.
func TestFanOutReplay(t *testing.T) {
	trees, err := filepath.Glob(filepath.Join(correlateDir, "*.tree.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(trees) < 7 {
		t.Fatalf("found %d trees in %s, want 7", len(trees), correlateDir)
	}
	for _, tp := range trees {
		name := strings.TrimSuffix(filepath.Base(tp), ".tree.json")
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(tp)
			if err != nil {
				t.Fatal(err)
			}
			var want treeFile
			if err := json.Unmarshal(raw, &want); err != nil {
				t.Fatal(err)
			}
			log := readLog(t, filepath.Join(sessionsDir, name+".events.jsonl"))

			var input []event.Event
			var ids []string
			for _, e := range log {
				if strings.HasPrefix(e.RawRef, DerivedRefPrefix) {
					ids = append(ids, e.ID)
					continue
				}
				if e.Kind == event.KindAgentSpawn {
					e.Agent.ParentID, e.Agent.ParentSource = "", ""
				}
				input = append(input, e)
			}
			c := New(Options{NewID: func() string {
				if len(ids) == 0 {
					t.Fatal("correlator derived more events than the log holds")
				}
				id := ids[0]
				ids = ids[1:]
				return id
			}})
			var got []event.Event
			for _, e := range input {
				got = append(got, c.Enrich(e)...)
			}
			if len(got) != len(log) {
				t.Fatalf("replay gave %d events, log has %d", len(got), len(log))
			}
			for i := range log {
				g, _ := json.Marshal(got[i])
				w, _ := json.Marshal(log[i])
				if !sameJSON(g, w) {
					t.Fatalf("event %d differs\n got %s\nwant %s", i, g, w)
				}
			}
			links := tree(got)
			for id, l := range want.Agents {
				if g := links[id]; g != [2]string{l.Parent, l.Source} {
					t.Errorf("FR-31: %s parent %q (%s), want %q (%s)", id, g[0], g[1], l.Parent, l.Source)
				}
			}
			// Every brief-class message is about its recipient and names a
			// sender.
			for _, e := range got {
				if !isBriefKind(e.Kind) {
					continue
				}
				m := msgOf(t, e)
				if m.To != e.Agent.ID || m.From == "" {
					t.Errorf("brief %+v on agent %s", m, e.Agent.ID)
				}
			}
		})
	}
}

func isBriefKind(k event.Kind) bool {
	switch k {
	case event.KindMsgBrief, event.KindMsgRelay, event.KindMsgFollowup, event.KindMsgResume:
		return true
	}
	return false
}

func sameJSON(a, b []byte) bool {
	var va, vb any
	if json.Unmarshal(a, &va) != nil || json.Unmarshal(b, &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

// BenchmarkEnrichFanOut20 replays the 20-agent fan-out log through a fresh
// correlator per iteration.
func BenchmarkEnrichFanOut20(b *testing.B) {
	log := readLog(b, filepath.Join(sessionsDir, "fanout-20.events.jsonl"))
	var input []event.Event
	for _, e := range log {
		if strings.HasPrefix(e.RawRef, DerivedRefPrefix) {
			continue
		}
		e.Agent.ParentID, e.Agent.ParentSource = "", ""
		input = append(input, e)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := New(Options{NewID: func() string { return "01M8NTXE0G0000000000000000" }})
		for _, e := range input {
			c.Enrich(e)
		}
	}
	b.ReportMetric(float64(len(input)), "events/op")
}
