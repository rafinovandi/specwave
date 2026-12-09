package project

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

// Files-touched golden (crew-card-liveliness task 4.2; FR-30, ADR-077,
// NFR-07): the Agent.files rule of testdata/sessions/README.md, for the Go
// projector and the TypeScript reducer alike (web/src/state/parity.test.ts
// folds the same log whole, event by event, from mid-way snapshots, and
// through hydrate).
func init() {
	generated[filesSession] = filesTouchedEvents
}

const filesSession = "files-touched"

// fileWrite is a tool payload as the claudecode adapter writes it for a
// file-writing tool with capture on: the target path as file, and the path
// as the summary (file_path and notebook_path are summary keys).
func fileWrite(tool, call, path string) obj {
	return obj{"tool": tool, "call_id": call, "summary": path, "file": path}
}

// fileWriteOff is the same call with capture off: the keyed hash and the
// byte length of the path instead of file, and the tool name as the summary.
func fileWriteOff(tool, call, hash string, n int) obj {
	return obj{"tool": tool, "call_id": call, "summary": tool, "file_hash": hash, "file_len": n}
}

// Capture-off hashes of the files-touched log: 64 hex digits, the shape of
// the adapter's HMAC-SHA-256, built at run time.
var (
	filesHashA    = strings.Repeat("9f2c", 16)
	filesHashB    = strings.Repeat("4b7e", 16)
	filesHashFail = strings.Repeat("0d1e", 16)
	filesHashBoth = strings.Repeat("aa", 32)
	filesHashE    = strings.Repeat("bb", 32)
	filesHashN    = strings.Repeat("cc", 32)
)

// filesLong is 299 code points of astral characters (two UTF-16 units each)
// after "/r/": with one more character it is a 300-code-point path, which
// the 256-code-point cut merges with any other sharing its first 256.
var filesLong = "/r/" + strings.Repeat("\U0001F642", 296)

// filesTouchedEvents is the files-touched log, one agent per group of rules
// (state-projection "Files touched per agent"):
//
//   - main writes a planning file (the orchestrator has files too).
//   - w1: distinct files in order of first write with a repeat; a write
//     that fails and one still pending at the end add nothing; a tool with
//     no file; NotebookEdit and MultiEdit writes (the projector reads the
//     neutral key, never a tool name); the list kept and grown across a
//     stop and a resume under the same id.
//   - w2: capture off, file_hash only: the same file twice is one entry
//     (same keyed hash), a failed write adds nothing.
//   - w3: payload reading: file wins over file_hash; an empty, non-string
//     or null file falls back to file_hash; a non-string file_hash adds
//     nothing; exact keys (File, FILE); duplicate keys (last wins); payloads
//     that are not objects; a __proto__ payload key not read through.
//   - w4: TypeScript parity hazards: Object.prototype names as paths; two
//     paths of lone surrogates that read as the same U+FFFD pair (one
//     entry); composed and decomposed é (two entries: no normalization);
//     two 300-code-point astral paths merged by the 256-code-point cut; a
//     cut that ends on a U+FFFD read from a lone surrogate.
//   - w5: first seen by tool.post, no type; 70 distinct writes keep the
//     first 64, then a repeat; no event fails and nothing is counted.
func filesTouchedEvents() []event.Event {
	b := newLog('N', 21, "9a5e2c71-4f3d-4c8b-8e1a-d50000000f01")
	const change = "add-auth"
	b.add(event.KindSessionStart, mainAgent, "", startCwd)
	b.add(event.KindToolPre, mainAgent, change, fileWrite("Write", "m1", "/work/demo/openspec/changes/add-auth/proposal.md"))
	b.add(event.KindToolPost, mainAgent, change, fileWrite("Write", "m1", "/work/demo/openspec/changes/add-auth/proposal.md"))

	// w1: distinct files in order, a repeat.
	w1 := sub("w1", "backend-engineer")
	b.add(event.KindAgentSpawn, w1, change, nil)
	b.add(event.KindToolPre, w1, change, fileWrite("Edit", "c1", "/r/a.go"))
	b.add(event.KindToolPost, w1, change, fileWrite("Edit", "c1", "/r/a.go"))
	b.add(event.KindToolPre, w1, change, fileWrite("Write", "c2", "/r/b.go"))
	b.add(event.KindToolPost, w1, change, fileWrite("Write", "c2", "/r/b.go"))
	b.add(event.KindToolPre, w1, change, fileWrite("Edit", "c3", "/r/a.go"))
	b.add(event.KindToolPost, w1, change, fileWrite("Edit", "c3", "/r/a.go"))
	// A failed write touched no file.
	b.add(event.KindToolPre, w1, change, fileWrite("Edit", "c4", "/r/c.go"))
	failed := fileWrite("Edit", "c4", "/r/c.go")
	failed["error"] = "old_string not found in /r/c.go"
	b.add(event.KindToolFail, w1, change, failed)
	// A tool that names no file.
	b.add(event.KindToolPre, w1, change, obj{"tool": "Bash", "call_id": "c5", "summary": "go test ./..."})
	b.add(event.KindToolPost, w1, change, obj{"tool": "Bash", "call_id": "c5", "summary": "go test ./..."})
	// The projector reads file, never the tool name.
	b.add(event.KindToolPost, w1, change, fileWrite("NotebookEdit", "c6", "/r/nb.ipynb"))
	b.add(event.KindToolPost, w1, change, fileWrite("MultiEdit", "c7", "/r/m.go"))
	// A stop and a resume under the same id keep the list.
	b.add(event.KindAgentStop, w1, change, obj{"exit": "done"})
	b.add(event.KindAgentSpawn, w1, change, nil)
	b.add(event.KindToolPost, w1, change, fileWrite("Edit", "c8", "/r/e.go"))
	b.add(event.KindToolPost, w1, change, fileWrite("Edit", "c9", "/r/b.go"))

	// w2: capture off.
	w2 := sub("w2", "frontend-engineer")
	b.add(event.KindAgentSpawn, w2, "", nil)
	b.add(event.KindToolPre, w2, "", fileWriteOff("Edit", "d1", filesHashA, 18))
	b.add(event.KindToolPost, w2, "", fileWriteOff("Edit", "d1", filesHashA, 18))
	b.add(event.KindToolPost, w2, "", fileWriteOff("Write", "d2", filesHashB, 25))
	b.add(event.KindToolPost, w2, "", fileWriteOff("Edit", "d3", filesHashA, 18))
	b.add(event.KindToolPre, w2, "", fileWriteOff("Write", "d4", filesHashFail, 9))
	b.add(event.KindToolFail, w2, "", fileWriteOff("Write", "d4", filesHashFail, 9))

	// w3: payload reading.
	w3 := sub("w3", "qa-engineer")
	b.add(event.KindAgentSpawn, w3, change, nil)
	b.add(event.KindToolPost, w3, change, obj{"tool": "Edit", "call_id": "e1", "file": "/r/both.go", "file_hash": filesHashBoth, "file_len": 10})
	b.add(event.KindToolPost, w3, change, `{"tool":"Edit","call_id":"e2","file":"","file_hash":"`+filesHashE+`"}`)
	b.add(event.KindToolPost, w3, change, `{"tool":"Edit","call_id":"e3","file":42,"file_hash":"`+filesHashN+`"}`)
	b.add(event.KindToolPost, w3, change, `{"tool":"Edit","call_id":"e4","file":null}`)
	b.add(event.KindToolPost, w3, change, `{"tool":"Edit","call_id":"e5","file_hash":["x"],"file":{"path":"/r/object.go"}}`)
	b.add(event.KindToolPost, w3, change, `{"tool":"Edit","call_id":"e6","File":"/r/title-case.go","FILE":"/r/upper-case.go"}`)
	b.add(event.KindToolPost, w3, change, `{"tool":"Edit","call_id":"e7","file":"/r/first.go","file":"/r/last.go"}`)
	b.add(event.KindToolPost, w3, change, `["/r/array.go"]`)
	b.add(event.KindToolPost, w3, change, `"/r/string.go"`)
	b.add(event.KindToolPost, w3, change, `{"__proto__":{"file":"/r/polluted.go"},"tool":"Edit","call_id":"e8"}`)

	// w4: parity hazards.
	w4 := sub("w4", "docs-writer")
	b.add(event.KindAgentSpawn, w4, "", nil)
	for i, p := range []string{"__proto__", "constructor", "hasOwnProperty", "toString", "__proto__"} {
		b.add(event.KindToolPost, w4, "", fileWrite("Write", fmt.Sprintf("f%d", i+1), p))
	}
	b.add(event.KindToolPost, w4, "", `{"tool":"Write","call_id":"f6","summary":"Write","file":"\ud800\ud800"}`)
	b.add(event.KindToolPost, w4, "", `{"tool":"Write","call_id":"f7","summary":"Write","file":"\udc00\udc00"}`)
	b.add(event.KindToolPost, w4, "", fileWrite("Write", "f8", "/r/café.md"))
	b.add(event.KindToolPost, w4, "", fileWrite("Write", "f9", "/r/café.md"))
	b.add(event.KindToolPost, w4, "", fileWrite("Write", "f10", filesLong+"a"))
	b.add(event.KindToolPost, w4, "", fileWrite("Write", "f11", filesLong+"b"))
	b.add(event.KindToolPost, w4, "", `{"tool":"Write","call_id":"f12","summary":"Write","file":"/r/`+strings.Repeat("x", 252)+`\ud800tail"}`)

	// w5: the cap, an agent first seen by tool.post.
	w5 := event.Agent{ID: "w5"}
	for i := 0; i < 70; i++ {
		b.add(event.KindToolPost, w5, "", fileWrite("Write", fmt.Sprintf("g%02d", i), fmt.Sprintf("/r/gen/f%02d.go", i)))
	}
	b.add(event.KindToolPost, w5, "", fileWrite("Edit", "g70", "/r/gen/f00.go"))

	// A write still pending when the log ends adds nothing.
	b.add(event.KindToolPre, w1, change, fileWrite("Edit", "c10", "/r/pending.go"))
	return b.out
}

// filesTouchedWant is every agent's files in the files-touched state, spelt
// out from the rules rather than computed by the projector.
func filesTouchedWant() map[string][]string {
	gen := make([]string, 0, MaxFilesPerAgent)
	for i := 0; i < MaxFilesPerAgent; i++ {
		gen = append(gen, fmt.Sprintf("/r/gen/f%02d.go", i))
	}
	return map[string][]string{
		event.MainAgentID: {"/work/demo/openspec/changes/add-auth/proposal.md"},
		"w1":              {"/r/a.go", "/r/b.go", "/r/nb.ipynb", "/r/m.go", "/r/e.go"},
		"w2":              {filesHashA, filesHashB},
		"w3":              {"/r/both.go", filesHashE, filesHashN, "/r/last.go"},
		"w4": {
			"__proto__", "constructor", "hasOwnProperty", "toString",
			"��",
			"/r/café.md", "/r/café.md",
			"/r/" + strings.Repeat("\U0001F642", MaxIdentText-3),
			"/r/" + strings.Repeat("x", 252) + "�",
		},
		"w5": gen,
	}
}

// TestFilesTouchedGolden_FR30 pins the committed files-touched state to the
// state-projection scenarios of "Files touched per agent" (FR-30, ADR-077):
// distinct files in order, failed and pending writes add nothing, capture
// off (file_hash), the 64-entry bound with no event failing, and the
// parity hazards above. It reads the committed file, not Fold, so a golden
// rewritten with -update by a wrong projector cannot pass review, and the
// TypeScript reducer, which parity.test.ts compares with the same file, is
// held to these values too ("Golden parity").
func TestFilesTouchedGolden_FR30(t *testing.T) {
	s := readGoldenState(t, filesSession)
	want := filesTouchedWant()
	if len(s.Agents) != len(want) {
		t.Errorf("%d agents, want %d (%v)", len(s.Agents), len(want), keys(s.Agents))
	}
	for id, files := range want {
		a := s.Agents[id]
		if a == nil {
			t.Errorf("agent %s missing", id)
			continue
		}
		if !reflect.DeepEqual(a.Files, files) {
			t.Errorf("FR-30: agent %s files = %q, want %q", id, a.Files, files)
		}
	}
	// "List is bounded": the first 64 of 70, and no event failed or was
	// counted as dropped.
	if n := len(s.Agents["w5"].Files); n != MaxFilesPerAgent {
		t.Errorf("FR-30: w5 holds %d files, want %d", n, MaxFilesPerAgent)
	}
	if s.Dropped != (Dropped{}) {
		t.Errorf("dropped %+v: a file beyond the cap is not counted", s.Dropped)
	}
	// The pending write is the activity, and nothing else of w1 moved: it
	// is live again after the resume, with two runs.
	if a := s.Agents["w1"]; a.Activity != "/r/pending.go" || a.Runs != 2 || a.Status != AgentRunning {
		t.Errorf("w1: activity %q runs %d status %s, want the pending write, 2 runs, running", a.Activity, a.Runs, a.Status)
	}
	// The cut is in code points: 256 of them, astral characters included
	// (509 UTF-16 units for the emoji path, not 256).
	for _, f := range s.Agents["w4"].Files {
		if n := utf8.RuneCountInString(f); n > MaxIdentText {
			t.Errorf("FR-30: file of %d code points, want at most %d", n, MaxIdentText)
		}
	}
}
