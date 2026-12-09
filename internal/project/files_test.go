package project

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// fileJSON is a payload with one string member key = v, JSON-encoded so
// any text (quotes, invalid UTF-8 already replaced) round-trips.
func fileJSON(key, v string) string {
	b, err := json.Marshal(map[string]string{key: v})
	if err != nil {
		panic(err)
	}
	return string(b)
}

// TestAgentFiles is state-projection "Files touched per agent"
// (crew-card-liveliness task 3.2, FR-30, ADR-077): tool.post adds payload
// file, else file_hash, cut to MaxIdentText code points, once, while the
// list is below MaxFilesPerAgent; tool.pre and tool.fail add nothing.
func TestAgentFiles(t *testing.T) {
	post := func(n int, payload string) event.Event { return ev(n, event.KindToolPost, "a1", payload) }
	long := strings.Repeat("é", 300)
	tests := []struct {
		name   string
		events []event.Event
		want   []string
	}{
		{
			name: "distinct files in order",
			events: []event.Event{
				post(1, `{"tool":"Edit","call_id":"c1","file":"/r/a.go"}`),
				post(2, `{"tool":"Write","call_id":"c2","file":"/r/b.go"}`),
				post(3, `{"tool":"Edit","call_id":"c3","file":"/r/a.go"}`),
			},
			want: []string{"/r/a.go", "/r/b.go"},
		},
		{
			name: "failed and pending writes add nothing",
			events: []event.Event{
				ev(1, event.KindToolPre, "a1", `{"tool":"Edit","call_id":"c1","file":"/r/c.go"}`),
				ev(2, event.KindToolFail, "a1", `{"tool":"Edit","call_id":"c1","file":"/r/c.go","error":"no"}`),
				ev(3, event.KindToolPre, "a1", `{"tool":"Write","call_id":"c2","file":"/r/d.go"}`),
			},
			want: []string{},
		},
		{
			name:   "capture off: hash only",
			events: []event.Event{post(1, `{"tool":"Edit","call_id":"c1","file_hash":"9f2c00aa","file_len":7}`)},
			want:   []string{"9f2c00aa"},
		},
		{
			name:   "file wins over file_hash",
			events: []event.Event{post(1, `{"file":"/r/a.go","file_hash":"9f2c00aa"}`)},
			want:   []string{"/r/a.go"},
		},
		{
			name: "empty or non-string file falls back to file_hash",
			events: []event.Event{
				post(1, `{"file":"","file_hash":"aa"}`),
				post(2, `{"file":42,"file_hash":"bb"}`),
				post(3, `{"file":null}`),
				post(4, `{"file_hash":["x"]}`),
			},
			want: []string{"aa", "bb"},
		},
		{
			name:   "no file key",
			events: []event.Event{post(1, `{"tool":"Bash","call_id":"c1","output":"ok"}`), post(2, ""), post(3, `[1]`)},
			want:   []string{},
		},
		{
			name: "duplicate key: last wins",
			events: []event.Event{
				post(1, `{"file":"/r/first","file":"/r/last"}`),
			},
			want: []string{"/r/last"},
		},
		{
			name: "256 code point cut merges a shared prefix",
			events: []event.Event{
				post(1, fileJSON("file", long+"a")),
				post(2, fileJSON("file", long+"b")),
			},
			want: []string{strings.Repeat("é", MaxIdentText)},
		},
		{
			name:   "__proto__ and constructor are plain paths",
			events: []event.Event{post(1, `{"file":"__proto__"}`), post(2, `{"file":"constructor"}`), post(3, `{"file":"__proto__"}`)},
			want:   []string{"__proto__", "constructor"},
		},
		{
			name:   "invalid UTF-8 reads as U+FFFD",
			events: []event.Event{post(1, "{\"file\":\"/r/\xff.go\"}")},
			want:   []string{"/r/�.go"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Fold(tt.events)
			a := agentOf(t, s, "a1")
			if !reflect.DeepEqual(a.Files, tt.want) {
				t.Errorf("files = %q, want %q", a.Files, tt.want)
			}
			if !strings.Contains(encode(t, s), `"files":[`) {
				t.Error(`files does not encode as a list`)
			}
		})
	}
}

// TestAgentFilesCap: 70 distinct completed writes keep the first 64, and
// no event fails; a repeat of a kept file and later writes change nothing.
func TestAgentFilesCap(t *testing.T) {
	var events []event.Event
	var want []string
	for i := 0; i < 70; i++ {
		f := fmt.Sprintf("/r/f%02d.go", i)
		events = append(events, ev(i+1, event.KindToolPost, "a1", fileJSON("file", f)))
		if i < MaxFilesPerAgent {
			want = append(want, f)
		}
	}
	events = append(events, ev(100, event.KindToolPost, "a1", fileJSON("file", "/r/f00.go")))
	s := Fold(events)
	a := agentOf(t, s, "a1")
	if len(a.Files) != MaxFilesPerAgent || !reflect.DeepEqual(a.Files, want) {
		t.Errorf("files: %d entries %q, want the first %d", len(a.Files), a.Files, MaxFilesPerAgent)
	}
	if s.Cursor != events[len(events)-1].ID || s.Dropped != (Dropped{}) {
		t.Errorf("cursor %s dropped %+v: an event failed or was counted", s.Cursor, s.Dropped)
	}
}

// TestAgentFilesPerAgent: files belong to the event's agent only, and an
// event the agent cap refused adds nothing anywhere.
func TestAgentFilesPerAgent(t *testing.T) {
	s := fold(
		ev(1, event.KindToolPost, "a1", `{"file":"/r/a.go"}`),
		ev(2, event.KindToolPost, "a2", `{"file":"/r/b.go"}`),
		ev(3, event.KindToolPost, "", `{"file":"/r/c.go"}`),
	)
	if got := agentOf(t, s, "a1").Files; !reflect.DeepEqual(got, []string{"/r/a.go"}) {
		t.Errorf("a1 files %q", got)
	}
	if got := agentOf(t, s, "a2").Files; !reflect.DeepEqual(got, []string{"/r/b.go"}) {
		t.Errorf("a2 files %q", got)
	}
	if got := agentOf(t, fold(ev(1, event.KindSessionStart, "main", "")), "main").Files; got == nil || len(got) != 0 {
		t.Errorf("a new agent's files = %#v, want an empty list", got)
	}
}

// TestAgentFilesClone: a snapshot keeps its files when the original folds on.
func TestAgentFilesClone(t *testing.T) {
	orig := fold(ev(1, event.KindToolPost, "a1", `{"file":"/r/a.go"}`))
	snap := orig.Clone()
	next := Apply(orig, ev(2, event.KindToolPost, "a1", `{"file":"/r/b.go"}`))
	if got := agentOf(t, snap, "a1").Files; !reflect.DeepEqual(got, []string{"/r/a.go"}) {
		t.Errorf("snapshot files %q", got)
	}
	if got := agentOf(t, next, "a1").Files; !reflect.DeepEqual(got, []string{"/r/a.go", "/r/b.go"}) {
		t.Errorf("folded files %q", got)
	}
	// A hand-built agent without a list clones to an empty one.
	hand := New()
	hand.Agents["x"] = &Agent{ID: "x"}
	if c := hand.Clone().Agents["x"].Files; c == nil || len(c) != 0 {
		t.Errorf("clone of a nil list = %#v, want []", c)
	}
}

// TestOlderLogFilesEmpty is the "Older log" scenario (NFR-07): every golden
// log with no file or file_hash payload key folds to empty file lists, and
// every other field equals its expected projection with the files lists
// set aside.
func TestOlderLogFilesEmpty(t *testing.T) {
	checked := 0
	for _, gs := range loadSessions(t) {
		older := true
		for _, e := range gs.events {
			if bytes.Contains(e.Payload, []byte(`"file"`)) || bytes.Contains(e.Payload, []byte(`"file_hash"`)) {
				older = false
				break
			}
		}
		if !older {
			continue
		}
		checked++
		t.Run(gs.name, func(t *testing.T) {
			s := Fold(gs.events)
			for id, a := range s.Agents {
				if a.Files == nil || len(a.Files) != 0 {
					t.Errorf("agent %s files = %#v, want []", id, a.Files)
				}
			}
			path := statePath(gs.name)
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			got := withoutFiles(parse(t, "projection", marshalState(t, s)))
			if !reflect.DeepEqual(got, withoutFiles(parse(t, path, want))) {
				t.Errorf("fold(%s) differs from %s beyond agent files", gs.name, path)
			}
		})
	}
	if checked < 10 {
		t.Errorf("only %d golden logs without file keys; the older-log check needs the existing set", checked)
	}
}

// withoutFiles drops the files member of every agent in a parsed State.
func withoutFiles(v any) any {
	st, ok := v.(map[string]any)
	if !ok {
		return v
	}
	if agents, ok := st["agents"].(map[string]any); ok {
		for _, a := range agents {
			if m, ok := a.(map[string]any); ok {
				delete(m, "files")
			}
		}
	}
	return v
}
