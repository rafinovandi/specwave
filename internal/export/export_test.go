package export

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
)

var update = flag.Bool("update", false, "rewrite testdata/export golden files")

const testTemplate = `<!doctype html><html><head><title>t</title></head><body>` +
	`<script type="application/json" id="specwave-export">` + DataMarker + `</script></body></html>`

var dataRE = regexp.MustCompile(`(?s)<script type="application/json" id="specwave-export">(.*?)</script></body></html>$`)

type exportDoc struct {
	V       int               `json:"v"`
	Content bool              `json:"content"`
	Events  []json.RawMessage `json:"events"`
}

// build runs one export of events and returns the HTML and events.jsonl.
func build(t *testing.T, events []event.Event, content bool) (html, jsonl []byte) {
	t.Helper()
	var h, j bytes.Buffer
	w, err := NewWriter(&h, &j, []byte(testTemplate), Options{IncludeContent: content})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if err := w.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if w.Count() != len(events) || w.Size() != int64(h.Len()) {
		t.Fatalf("Count %d Size %d, want %d and %d", w.Count(), w.Size(), len(events), h.Len())
	}
	return h.Bytes(), j.Bytes()
}

func parseData(t *testing.T, html []byte) exportDoc {
	t.Helper()
	m := dataRE.FindSubmatch(html)
	if m == nil {
		t.Fatalf("no data block in %.300s", html)
	}
	var doc exportDoc
	if err := json.Unmarshal(m[1], &doc); err != nil {
		t.Fatalf("data block is not JSON: %v", err)
	}
	return doc
}

func readLog(t *testing.T, path string) []event.Event {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []event.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 4<<20)
	for sc.Scan() {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		e, err := event.Decode(sc.Bytes())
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

func decodeLines(t *testing.T, jsonl []byte) []event.Event {
	t.Helper()
	var out []event.Event
	for _, line := range bytes.Split(bytes.TrimSuffix(jsonl, []byte("\n")), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		e, err := event.Decode(line)
		if err != nil {
			t.Fatalf("exported line %s: %v", line, err)
		}
		out = append(out, e)
	}
	return out
}

func payloadKeys(t *testing.T, p json.RawMessage) []string {
	t.Helper()
	if len(p) == 0 {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(p, &m); err != nil {
		t.Fatalf("payload %s: %v", p, err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Design risk "new event kind leaks content": every kind has a declared
// allowlist, and no list names a content key, a summary, or a hash or
// length of one.
func TestEveryKindHasAllowlist(t *testing.T) {
	for _, k := range event.Kinds() {
		if _, ok := allow[k]; !ok {
			t.Errorf("kind %s has no export allowlist; declare its metadata fields in sanitize.go", k)
		}
	}
	if len(allow) != len(event.Kinds()) {
		t.Errorf("allowlist has %d kinds, event.Kinds() %d", len(allow), len(event.Kinds()))
	}
	forbidden := map[string]bool{}
	for _, k := range append(event.ContentKeys(), event.DerivedContentKeys()...) {
		forbidden[k] = true
	}
	for kind, list := range allow {
		for key := range list {
			if forbidden[key] || strings.HasSuffix(key, "_hash") || strings.HasSuffix(key, "_len") ||
				strings.HasSuffix(key, "_truncated") || key == "transcript_path" {
				t.Errorf("%s allowlists %q, which is content or derived from it", kind, key)
			}
		}
	}
	for key := range common {
		if forbidden[key] {
			t.Errorf("common allowlists content key %q", key)
		}
	}
}

// session-export › Redacted by default (FR-71): each sample kind keeps only
// its declared metadata, and the redacted and content forms of the sample
// log are reviewed as golden files (task 3.2).
func TestKindsGolden(t *testing.T) {
	events := readLog(t, filepath.Join("..", "..", "testdata", "events", "kinds.jsonl"))
	for _, c := range []struct {
		name    string
		content bool
	}{{"kinds.redacted.events.jsonl", false}, {"kinds.content.events.jsonl", true}} {
		_, jsonl := build(t, events, c.content)
		golden := filepath.Join("..", "..", "testdata", "export", c.name)
		if *update {
			if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(golden, jsonl, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatalf("%v (run with -update)", err)
		}
		got, wantEvents := decodeLines(t, jsonl), decodeLines(t, want)
		if len(got) != len(wantEvents) {
			t.Fatalf("%s: %d events, golden %d", c.name, len(got), len(wantEvents))
		}
		for i := range got {
			g, _ := json.Marshal(got[i])
			w, _ := json.Marshal(wantEvents[i])
			if !jsonEqual(t, g, w) {
				t.Errorf("%s line %d:\n got %s\nwant %s", c.name, i+1, g, w)
			}
		}
	}
	_, jsonl := build(t, events, false)
	for _, e := range decodeLines(t, jsonl) {
		list := allow[e.Kind]
		for _, k := range payloadKeys(t, e.Payload) {
			if _, ok := list[k]; ok {
				continue
			}
			if _, ok := common[k]; ok {
				continue
			}
			if e.Kind == event.KindNote && k == "type" {
				continue
			}
			t.Errorf("%s: redacted payload kept undeclared key %q", e.Kind, k)
		}
		if e.RawRef != "" || len(e.Extra) > 0 {
			t.Errorf("%s: redacted export kept raw_ref %q or extra %v", e.Kind, e.RawRef, e.Extra)
		}
	}
}

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return bytes.Equal(xa, ya)
}

// fake secrets and prompt text, built at run time so no source line holds a
// secret-shaped literal.
func fixtureSecrets() map[string]string {
	return map[string]string{
		"github":   "gh" + "p_" + strings.Repeat("Ab3dE6", 6),
		"aws":      "AK" + "IA" + strings.Repeat("QZ7X", 4),
		"bearer":   strings.Repeat("tok9Bz", 5),
		"password": "Pw-" + strings.Repeat("x7Q", 6),
		"slack":    "xo" + "xb-" + strings.Repeat("1234", 3) + "-" + strings.Repeat("ab12", 6),
	}
}

var fixturePrompts = []string{
	"Refactor the billing module and keep the public API",
	"The migration adds a column to the invoices table",
	"Remember to rotate the staging credentials tomorrow",
	"injected markup </script><script>alert(1)</script>",
}

// secretSession is a session whose content fields hold the fixture secrets
// and prompts. masked says whether they are already masked, as in a log
// written by the pipeline; false is a log written before redaction existed.
func secretSession(masked bool) []event.Event {
	s := fixtureSecrets()
	text := func(i int) string {
		v := fixturePrompts[i%len(fixturePrompts)] + " token " + s["github"] + " key " + s["aws"] +
			" Authorization: Bearer " + s["bearer"] + " DB_PASSWORD=" + s["password"] + " " + s["slack"]
		if masked {
			for _, sec := range s {
				v = strings.ReplaceAll(v, sec, "[redacted]")
			}
		}
		return v
	}
	ts := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)
	var out []event.Event
	add := func(kind event.Kind, agent string, payload map[string]any, extra map[string]json.RawMessage) {
		b, _ := json.Marshal(payload)
		out = append(out, event.Event{
			V: 0, ID: event.NewID(), TS: ts.Add(time.Duration(len(out)) * time.Second), Harness: "claude-code",
			SessionID: "s-secret", ChangeID: "add-auth", Agent: event.Agent{ID: agent, Type: "backend"},
			Kind: kind, Payload: b, RawRef: "hook:PreToolUse#0123456789abcdef", Extra: extra,
		})
	}
	add(event.KindSessionStart, "main", map[string]any{"cwd": "/work/demo", "prompt": text(0), "prompt_hash": "ab", "prompt_len": 10}, nil)
	add(event.KindNote, "main", map[string]any{"type": "user_prompt", "prompt": text(1), "prompt_hash": "cd", "prompt_len": 9}, nil)
	add(event.KindAgentSpawn, "w1", map[string]any{"transcript_path": "/home/u/.claude/t.jsonl"}, nil)
	add(event.KindMsgBrief, "w1", map[string]any{"from": "main", "to": "w1", "text": text(2)}, nil)
	add(event.KindToolPre, "w1", map[string]any{"tool": "Bash", "call_id": "c1", "summary": text(3), "input": map[string]any{"command": text(0)}}, nil)
	add(event.KindToolPost, "w1", map[string]any{"tool": "Bash", "call_id": "c1", "output": text(1), "duration_ms": 12}, nil)
	add(event.KindToolFail, "w1", map[string]any{"tool": "Bash", "call_id": "c2", "error": text(2)}, nil)
	add(event.KindApprovalRequest, "w1", map[string]any{"request_id": "r1", "tool": "Bash", "command": text(3), "summary": text(3)}, nil)
	add(event.KindApprovalDecision, "w1", map[string]any{"request_id": "r1", "outcome": "deny", "by": "user", "message": text(0)}, nil)
	add(event.KindSteerQueued, "w1", map[string]any{"note_id": "n1", "text": text(1)}, nil)
	add(event.KindTaskCreated, "main", map[string]any{"task_id": "7", "subject": text(2), "text": text(3)}, nil)
	add(event.KindMsgReport, "w1", map[string]any{"from": "w1", "to": "main", "text": text(3)}, nil)
	add(event.KindNote, "main", map[string]any{"type": "some_future_type", "detail": text(0)}, nil)
	add(event.Kind("future.kind"), "main", map[string]any{"body": text(1)}, nil)
	add(event.KindUsageTokens, "w1", map[string]any{"peak_context_tokens": 61003, "window": 200000}, map[string]json.RawMessage{"future_field": json.RawMessage(`"` + text(2) + `"`)})
	add(event.KindAgentStop, "w1", map[string]any{"exit": "done", "text": text(0)}, nil)
	add(event.KindSessionEnd, "main", map[string]any{"reason": "exit"}, nil)
	return out
}

// session-export › Default export has no content (FR-71, SEC-06; tasks 3.1,
// 5.2): neither output file holds any fixture secret or prompt text, for a
// masked log and for one written before masking.
func TestDefaultExportHasNoContent(t *testing.T) {
	for _, masked := range []bool{true, false} {
		html, jsonl := build(t, secretSession(masked), false)
		for name, out := range map[string][]byte{"html": html, "events.jsonl": jsonl} {
			for kind, sec := range fixtureSecrets() {
				if bytes.Contains(out, []byte(sec)) {
					t.Errorf("masked=%v %s holds the %s fixture secret", masked, name, kind)
				}
			}
			for _, p := range fixturePrompts {
				for _, frag := range []string{p, strings.Fields(p)[0] + " " + strings.Fields(p)[1]} {
					if bytes.Contains(out, []byte(frag)) {
						t.Errorf("masked=%v %s holds prompt text %q", masked, name, frag)
					}
				}
			}
			for _, leak := range []string{"0123456789abcdef", "future_field", "some_future_type", "/home/u/.claude"} {
				if bytes.Contains(out, []byte(leak)) {
					t.Errorf("masked=%v %s holds %q", masked, name, leak)
				}
			}
		}
		if doc := parseData(t, html); doc.Content || len(doc.Events) != len(secretSession(masked)) {
			t.Errorf("data block content=%v events=%d", doc.Content, len(doc.Events))
		}
	}
}

// session-export › Include content (FR-71, SEC-06; task 3.2): message
// bodies appear, secrets stay masked, even from a log written before
// masking, and the data block says the export includes content.
func TestContentExport(t *testing.T) {
	for _, masked := range []bool{true, false} {
		html, jsonl := build(t, secretSession(masked), true)
		if doc := parseData(t, html); !doc.Content {
			t.Errorf("masked=%v: content flag not set", masked)
		}
		for name, out := range map[string][]byte{"html": html, "events.jsonl": jsonl} {
			for kind, sec := range fixtureSecrets() {
				if bytes.Contains(out, []byte(sec)) {
					t.Errorf("masked=%v %s holds the %s fixture secret unmasked", masked, name, kind)
				}
			}
			if !bytes.Contains(out, []byte(fixturePrompts[2])) {
				t.Errorf("masked=%v %s lacks the message body", masked, name)
			}
		}
		if !bytes.Contains(jsonl, []byte("[redacted]")) {
			t.Errorf("masked=%v: no [redacted] mask in the content export", masked)
		}
	}
}

// session-export › Injected markup (SEC-09) and the inline-escape risk: an
// event cannot end the data block; the text reads back verbatim.
func TestDataBlockEscapes(t *testing.T) {
	html, _ := build(t, secretSession(true), true)
	for _, tag := range []string{"<script", "</script"} {
		if c := bytes.Count(html, []byte(tag)); c != 1 {
			t.Errorf("page has %d %s, want only the data block's", c, tag)
		}
	}
	if strings.ContainsAny(parseRaw(t, html), "<>&") {
		t.Error("data block holds a raw < > or &")
	}
	doc := parseData(t, html)
	var e struct {
		Kind    string `json:"kind"`
		Payload struct {
			Text string `json:"text"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(doc.Events[11], &e); err != nil || e.Kind != "msg.report" {
		t.Fatalf("event 11: %v %s", err, e.Kind)
	}
	if !strings.Contains(e.Payload.Text, "</script><script>alert(1)</script>") {
		t.Errorf("text did not read back verbatim: %q", e.Payload.Text)
	}
}

func parseRaw(t *testing.T, html []byte) string {
	t.Helper()
	m := dataRE.FindSubmatch(html)
	if m == nil {
		t.Fatal("no data block")
	}
	return string(m[1])
}

func TestAppendScriptSafe(t *testing.T) {
	in := []byte("{\"a\":\"<b>&\u2028\u2029é\"}")
	got := string(appendScriptSafe(nil, in))
	want := `{"a":"\u003cb\u003e\u0026\u2028\u2029é"}`
	if got != want {
		t.Errorf("got %s want %s", got, want)
	}
	var v map[string]string
	if err := json.Unmarshal([]byte(got), &v); err != nil || v["a"] != "<b>&\u2028\u2029é" {
		t.Errorf("round trip %q %v", v["a"], err)
	}
}

// Task 3.3: the same input gives the same bytes.
func TestDeterministic(t *testing.T) {
	evs := secretSession(false)
	for _, content := range []bool{false, true} {
		h1, j1 := build(t, evs, content)
		h2, j2 := build(t, evs, content)
		if !bytes.Equal(h1, h2) || !bytes.Equal(j1, j2) {
			t.Errorf("content=%v: two runs differ", content)
		}
	}
}

// The canonical-log contract (ARCHITECTURE §6): exported events are
// re-encoded through Decode and MarshalJSON, never copied raw, and with
// content they fold to the golden projection of every golden session.
func TestGoldenSessionsFoldUnchanged(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "sessions")
	logs, err := filepath.Glob(filepath.Join(dir, "*.events.jsonl"))
	if err != nil || len(logs) < 17 {
		t.Fatalf("golden logs: %v (%d)", err, len(logs))
	}
	withFiles := 0 // sessions whose log folds to an agent with files, counted before any subtest runs
	for _, log := range logs {
		name := strings.TrimSuffix(filepath.Base(log), ".events.jsonl")
		want, err := os.ReadFile(filepath.Join(dir, name+".state.json"))
		if err != nil {
			// The bundled demo's expected state is demo.expected.json.
			if want, err = os.ReadFile(filepath.Join(dir, name+".expected.json")); err != nil {
				continue
			}
		}
		evs := readLog(t, log)
		for _, a := range project.Fold(evs).Agents {
			if len(a.Files) > 0 {
				withFiles++
				break
			}
		}
		t.Run(name, func(t *testing.T) {
			html, jsonl := build(t, evs, true)
			got, _ := json.Marshal(project.Fold(decodeLines(t, jsonl)))
			if !jsonEqual(t, got, want) {
				t.Errorf("content export of %s folds to a different state", name)
			}
			// The data block holds the same events as the file.
			doc := parseData(t, html)
			lines := bytes.Split(bytes.TrimSuffix(jsonl, []byte("\n")), []byte("\n"))
			if len(doc.Events) != len(lines) {
				t.Fatalf("data block %d events, file %d", len(doc.Events), len(lines))
			}
			for i := range lines {
				if !jsonEqual(t, doc.Events[i], lines[i]) {
					t.Fatalf("event %d differs between the data block and the file", i)
				}
			}
			// Redacted: the same agents, statuses, changes, and requests.
			_, rj := build(t, evs, false)
			full, red := project.Fold(evs), project.Fold(decodeLines(t, rj))
			if len(full.Agents) != len(red.Agents) || len(full.Changes) != len(red.Changes) || len(full.Requests) != len(red.Requests) {
				t.Fatalf("redacted fold lost structure: agents %d/%d changes %d/%d requests %d/%d",
					len(red.Agents), len(full.Agents), len(red.Changes), len(full.Changes), len(red.Requests), len(full.Requests))
			}
			for id, a := range full.Agents {
				if r := red.Agents[id]; r == nil || r.Status != a.Status {
					t.Errorf("agent %s status differs after redaction", id)
				}
			}
			for id, c := range full.Changes {
				fs, _ := json.Marshal(c.Stages)
				rs, _ := json.Marshal(red.Changes[id].Stages)
				if !bytes.Equal(fs, rs) {
					t.Errorf("change %s stages differ after redaction", id)
				}
			}
			// crew-card-liveliness (FR-71, crew-canvas "Redacted export"): a
			// redacted export carries no file or file_hash, so no agent of
			// its fold has files and no card can show a files count.
			for id, a := range red.Agents {
				if len(a.Files) != 0 {
					t.Errorf("FR-71: agent %s folds %d files from the redacted export", id, len(a.Files))
				}
			}
		})
	}
	// Not vacuous: files-touched and the demo have agents with files.
	if withFiles < 2 {
		t.Errorf("only %d golden sessions fold to agents with files; want files-touched and demo", withFiles)
	}
}

// A non-canonical line (whitespace, upper-case key, unknown field) comes
// out in canonical form.
func TestCanonicalForm(t *testing.T) {
	raw := `{ "v":0, "ID":"01JDK3W8Q2M7X4T9B6N5R0C100", "ts":"2026-11-28T03:14:15.100Z", "harness":"claude-code",
	  "session_id":"s1", "agent":{"id":"main"}, "kind":"tool.pre", "payload":{ "tool" : "Bash", "summary":"x" }, "zz":1 }`
	e, err := event.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, content := build(t, []event.Event{e}, true)
	want := `{"v":0,"id":"01JDK3W8Q2M7X4T9B6N5R0C100","ts":"2026-11-28T03:14:15.1Z","harness":"claude-code","session_id":"s1","agent":{"id":"main"},"kind":"tool.pre","payload":{"tool":"Bash","summary":"x"},"zz":1}` + "\n"
	if string(content) != want {
		t.Errorf("content:\n got %s\nwant %s", content, want)
	}
	_, red := build(t, []event.Event{e}, false)
	want = `{"v":0,"id":"01JDK3W8Q2M7X4T9B6N5R0C100","ts":"2026-11-28T03:14:15.1Z","harness":"claude-code","session_id":"s1","agent":{"id":"main"},"kind":"tool.pre","payload":{"tool":"Bash"}}` + "\n"
	if string(red) != want {
		t.Errorf("redacted:\n got %s\nwant %s", red, want)
	}
}

func TestMetadataShapes(t *testing.T) {
	for _, c := range []struct {
		kind    event.Kind
		payload string
		want    string
	}{
		{event.KindToolPre, `{"tool":{"nested":"content"},"call_id":"c1"}`, `{"call_id":"c1"}`},
		{event.KindToolPre, `{"tool":null,"call_id":["c1"]}`, ``},
		{event.KindToolPre, `[1,2]`, ``},
		{event.KindToolPre, `"text"`, ``},
		{event.KindToolPre, `{"tool":"A","tool":"B"}`, `{"tool":"B"}`},
		{event.KindAgentStop, `{"workflow_task_ids":["a","b"],"exit":"done"}`, `{"exit":"done","workflow_task_ids":["a","b"]}`},
		{event.KindAgentStop, `{"workflow_task_ids":["a",{"x":1}]}`, ``},
		{event.KindChangeSync, `{"stages":{"apply":"running","specs":{"x":1}},"openspec":{"state":"ok","extra":"drop","version":2}}`,
			`{"openspec":{"state":"ok"},"stages":{"apply":"running"}}`},
		{event.KindChangeSync, `{"stages":[1],"openspec":"ok"}`, ``},
		{event.KindNote, `{"type":"turn_end","text":"bye"}`, `{"type":"turn_end"}`},
		{event.KindNote, `{"type":"other","text":"bye"}`, ``},
		{event.KindNote, `{"type":1}`, ``},
		{event.KindUsageTokens, `{"peak_context_tokens":5,"redacted":2,"redaction_failed":true}`, `{"peak_context_tokens":5,"redacted":2,"redaction_failed":true}`},
		{event.Kind("future.kind"), `{"tool":"x"}`, ``},
		{event.KindToolPre, ``, ``},
	} {
		got := string(metadata(c.kind, json.RawMessage(c.payload)))
		if got != c.want {
			t.Errorf("%s %s: got %s want %s", c.kind, c.payload, got, c.want)
		}
	}
}

func TestTemplateMarker(t *testing.T) {
	for _, tmpl := range []string{"no marker", DataMarker + DataMarker} {
		if _, err := NewWriter(&bytes.Buffer{}, nil, []byte(tmpl), Options{}); !errors.Is(err, ErrTemplate) {
			t.Errorf("%q: err %v, want ErrTemplate", tmpl, err)
		}
	}
	// No events file: only the page is written.
	var h bytes.Buffer
	w, err := NewWriter(&h, nil, []byte(testTemplate), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Add(secretSession(true)[0]); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if doc := parseData(t, h.Bytes()); doc.V != 0 || len(doc.Events) != 1 {
		t.Errorf("doc %+v", doc)
	}
}

type failWriter struct{ after int }

func (f *failWriter) Write(p []byte) (int, error) {
	if f.after <= 0 {
		return 0, errors.New("disk full")
	}
	f.after--
	return len(p), nil
}

func TestWriteErrors(t *testing.T) {
	ev := secretSession(true)[0]
	if _, err := NewWriter(&failWriter{}, nil, []byte(testTemplate), Options{}); err == nil {
		t.Error("NewWriter on a failing writer: no error")
	}
	w, err := NewWriter(&failWriter{after: 2}, nil, []byte(testTemplate), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Add(ev); err == nil {
		t.Error("Add on a failing html writer: no error")
	}
	if err := w.Close(); err == nil {
		t.Error("Close after a failure: no error")
	}
	w, err = NewWriter(&bytes.Buffer{}, &failWriter{}, []byte(testTemplate), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Add(ev); err == nil {
		t.Error("Add on a failing events writer: no error")
	}
	if err := w.Add(ev); err == nil {
		t.Error("Add after a failure: no error")
	}
	bad := ev
	bad.Extra = map[string]json.RawMessage{"x": json.RawMessage(`{`)}
	w, _ = NewWriter(&bytes.Buffer{}, nil, []byte(testTemplate), Options{IncludeContent: true})
	if err := w.Add(bad); err != nil {
		// The masker fails closed on invalid Extra (no Extra kept), so the event still encodes.
		t.Errorf("Add with invalid extra: %v", err)
	}
}
