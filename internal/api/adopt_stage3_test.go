package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/enrich/transcript"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
)

// adoptHook is a UserPromptSubmit or Stop payload of session sid whose
// transcript_path member is the raw JSON value path ("" leaves it out).
func adoptHook(t *testing.T, stop bool, sid, path string) []byte {
	t.Helper()
	m := map[string]json.RawMessage{
		"session_id": json.RawMessage(fmt.Sprintf("%q", sid)),
		"cwd":        json.RawMessage(`"/workspace/project"`),
	}
	if stop {
		m["hook_event_name"] = json.RawMessage(`"Stop"`)
		m["stop_hook_active"] = json.RawMessage(`false`)
	} else {
		m["hook_event_name"] = json.RawMessage(`"UserPromptSubmit"`)
		m["prompt"] = json.RawMessage(`"Show me the model"`)
	}
	if path != "" {
		m["transcript_path"] = json.RawMessage(path)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// jsonString is s as a JSON string literal.
func jsonString(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestAdoptFailOpen_NFR05 is show-agent-models task 7.2, the fail-open
// checks of the moved hook path (NFR-05, FR-52, SEC-04, SEC-05; design D3):
// with the context meter on and no SessionStart, as a server started
// mid-session runs, a UserPromptSubmit or Stop whose transcript_path is
// malformed, hostile, or refused, or that meets a full ingest queue, is
// answered 200 {} at once, and the meter neither reads outside its root nor
// stops working. "Server down" is the forwarder's case, run through the
// built binary in cmd/specwave (TestBinaryAdoptingHooksFailOpen_NFR05).
func TestAdoptFailOpen_NFR05(t *testing.T) {
	t.Run("malformed and hostile transcript paths", testAdoptHostilePaths)
	t.Run("full queue", testAdoptFullQueue)
}

func testAdoptHostilePaths(t *testing.T) {
	cfg := t.TempDir()
	getenv := func(k string) string {
		if k == claudecode.ConfigDirEnv {
			return cfg
		}
		return ""
	}
	root := filepath.Join(cfg, "projects")
	proj := filepath.Join(root, "-workspace-project")
	if err := os.MkdirAll(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	// A transcript outside the root, with a model and a peak no agent may
	// ever report: reading it would be a confinement failure (SEC-05).
	const outsideModel = "claude-outside-root-0"
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	if err := os.WriteFile(outside, []byte(`{"type":"assistant","isSidechain":false,"message":{"id":"msg_outside","model":"`+outsideModel+`",`+
		`"usage":{"input_tokens":777777,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(proj, "link.jsonl")
	symlinked := os.Symlink(outside, link) == nil // not on every Windows account
	dirLike := filepath.Join(proj, "dir.jsonl")
	if err := os.Mkdir(dirLike, 0o700); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(proj, "adopt-good.jsonl")
	copyFixture(t, "main.jsonl", good)

	it := newIngestT(t, func(o *IngestOptions) {
		o.Transcripts = TranscriptFormats(t.TempDir(), getenv)
		o.meter = meterFast
	})

	type tc struct {
		name, raw string // raw: the transcript_path JSON value, or a whole body when body is set
		body      bool
		shapeOK   bool // the adapter keeps the path on the note
		refused   bool // the tailer reports it unavailable, unsafe_path
	}
	cases := []tc{
		{name: "truncated JSON", raw: `{"session_id":"adopt-0","hook_event_name":"Stop","transcript_path":"` + proj, body: true},
		{name: "number", raw: `42`},
		{name: "object", raw: `{"path":` + jsonString(t, good) + `}`},
		{name: "null", raw: `null`},
		{name: "relative", raw: `"projects/x.jsonl"`},
		{name: "not jsonl", raw: jsonString(t, filepath.Join(proj, "x.txt"))},
		{name: "unclean", raw: jsonString(t, proj+"/../-workspace-project/adopt-good.jsonl")},
		{name: "NUL byte", raw: jsonString(t, proj+"/x\x00.jsonl")},
		{name: "control character", raw: jsonString(t, proj+"/x\n.jsonl")},
		{name: "too long", raw: jsonString(t, proj+"/"+strings.Repeat("a", 5000)+".jsonl")},
		{name: "outside the root", raw: jsonString(t, outside), shapeOK: true, refused: true},
		{name: "directory", raw: jsonString(t, dirLike), shapeOK: true, refused: true},
	}
	if symlinked {
		cases = append(cases, tc{name: "symlink to outside", raw: jsonString(t, link), shapeOK: true, refused: true})
	}
	sid := func(i int) string { return fmt.Sprintf("adopt-%d", i) }
	for i, c := range cases {
		body := []byte(c.raw)
		if !c.body {
			body = adoptHook(t, i%2 == 1, sid(i), c.raw)
		}
		start := time.Now()
		assertHookBody(t, it.post("/v1/hooks/claude-code", body, nil), "{}")
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("%s: answered after %s", c.name, d)
		}
		if c.refused {
			// A later note naming a good path does not retry an agent refused
			// for its path (design D3), and still answers {}.
			assertHookBody(t, it.post("/v1/hooks/claude-code", adoptHook(t, i%2 == 0, sid(i), jsonString(t, good)), nil), "{}")
		}
	}
	// The meter still works after all of them: a good session is adopted and
	// metered, with the model of its transcript.
	assertHookBody(t, it.post("/v1/hooks/claude-code", adoptHook(t, false, "adopt-good", jsonString(t, good)), nil), "{}")
	waitUntil(t, "the good session's orchestrator metered", func() bool {
		st, ok := it.in.Pipeline().State(context.Background(), "adopt-good")
		ag, found := st.Agents[event.MainAgentID]
		return ok && found && ag.Model == "claude-opus-4-5-20251101" && ag.PeakContext > 0
	})
	// Every refused path has had its one report before the logs are read.
	waitUntil(t, "every refused path reported", func() bool {
		for i, c := range cases {
			if !c.refused {
				continue
			}
			st, _ := it.in.Pipeline().State(context.Background(), sid(i))
			if _, ok := st.Agents[event.MainAgentID]; !ok {
				return false
			}
		}
		ms, _ := it.in.MeterStats()
		return ms.Tails <= 1
	})
	time.Sleep(50 * time.Millisecond) // ten more polls: a retry would show

	logs := it.logs(t)
	for _, evs := range logs {
		for _, e := range evs {
			if strings.Contains(string(e.Payload), outsideModel) || e.Agent.Model == outsideModel || strings.Contains(string(e.Payload), "777777") {
				t.Errorf("SEC-05: the transcript outside the root was read: %s %s", e.Kind, e.Payload)
			}
		}
	}
	for i, c := range cases {
		if c.body {
			// No session id could be read: the note goes to the placeholder
			// session, and nothing starts the meter there.
			evs := logs[pipeline.UnknownSession]
			if !hasNote(t, evs, claudecode.NoteDecodeError) {
				t.Errorf("%s: no decode_error note in %v", c.name, noteTypes(t, evs))
			}
			if u := usageOf(evs); len(u) != 0 {
				t.Errorf("%s: a malformed body started the meter: %+v", c.name, u)
			}
			continue
		}
		evs := logs[sid(i)]
		var notes []map[string]json.RawMessage
		for _, e := range evs {
			if e.Kind != event.KindNote {
				continue
			}
			var p map[string]json.RawMessage
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				t.Fatal(err)
			}
			if _, rej := p["transcript_rejected"]; rej {
				t.Errorf("%s: the note carries transcript_rejected", c.name)
			}
			notes = append(notes, p)
		}
		if len(notes) == 0 {
			t.Errorf("%s: no note logged", c.name)
			continue
		}
		// The first note is the case's own hook; a refused case's second
		// names the good path.
		if _, has := notes[0]["transcript_path"]; has != c.shapeOK {
			t.Errorf("%s: transcript_path on the %s note %v, want %v (claude-code-adapter spec)", c.name, notes[0]["type"], has, c.shapeOK)
		}
		u := usageOf(evs)
		switch {
		case !c.refused && len(u) != 0:
			t.Errorf("%s: %d usage.tokens for a path the adapter left out, want none", c.name, len(u))
		case c.refused && (len(u) != 1 || !u[0].unavailable || u[0].reason != transcript.ReasonUnsafe || u[0].model != "" || u[0].peak != 0):
			t.Errorf("%s: usage.tokens %+v, want exactly one unavailable %s with no model and no numbers", c.name, u, transcript.ReasonUnsafe)
		}
	}
}

// reading is one logged usage.tokens, as the fail-open checks read it.
type reading struct {
	agent, model, reason string
	unavailable          bool
	peak                 int64
}

// usageOf returns the usage.tokens of evs in log order.
func usageOf(evs []event.Event) []reading {
	var out []reading
	for _, e := range evs {
		if e.Kind != event.KindUsageTokens {
			continue
		}
		var p struct {
			Unavailable bool   `json:"unavailable"`
			Reason      string `json:"reason"`
			Peak        int64  `json:"peak_context_tokens"`
		}
		_ = json.Unmarshal(e.Payload, &p)
		out = append(out, reading{agent: e.Agent.ID, model: e.Agent.Model, reason: p.Reason, unavailable: p.Unavailable, peak: p.Peak})
	}
	return out
}

// loggedHookEvents counts session's logged events that came through
// Pipeline.Submit: every one but the dispatcher's queue_full notes, which go
// straight to the session. When it equals Stats().Accepted, nothing is still
// queued.
func (it *ingestT) loggedHookEvents(t *testing.T, session string) uint64 {
	t.Helper()
	evs, err := it.st.ReadAfter(session, "")
	if err != nil {
		return 0 // the session's log is not open yet
	}
	var n uint64
	for _, e := range evs {
		if e.Kind == event.KindNote {
			var p struct{ Type string }
			if json.Unmarshal(e.Payload, &p) == nil && p.Type == pipeline.NoteQueueFull {
				continue
			}
		}
		n++
	}
	return n
}

func testAdoptFullQueue(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000001"
	home := t.TempDir()
	root := claudecode.TranscriptRoot(home, "")
	// The transcript exists but holds no turn yet: the orchestrator's turn
	// is written once the backlog has drained (below). The tailer's reading
	// goes through Submit like a hook event (ARCHITECTURE §7.3), so a
	// reading emitted while the backlog still fills this one-slot queue is
	// dropped and counted, by design; with the turn already on disk the
	// test raced that drop and failed under CI load.
	transcriptFile := filepath.Join(root, "-workspace-project", session+".jsonl")
	turn, err := os.ReadFile(filepath.Join(transcriptFixtures, "main.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(transcriptFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcriptFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var once sync.Once
	it := newIngestT(t, func(o *IngestOptions) {
		o.Transcripts = TranscriptFormats(home, nil)
		o.meter = meterFast
		o.queueSize, o.sessionQueue = 1, 1
		o.Enrichers = []func(string) pipeline.Enricher{func(string) pipeline.Enricher {
			return pipeline.EnricherFunc(func(e event.Event) []event.Event {
				if e.Kind == event.KindToolPost {
					once.Do(func() { <-release }) // holds the session goroutine
				}
				return []event.Event{e}
			})
		}}
	})
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()

	// The held event, then the orchestrator's prompt and turn-end hooks,
	// whose notes would adopt its tail, until five in a row are dropped.
	assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "post-tool-use-bash-subagent.json"), nil), "{}")
	path := jsonString(t, transcriptFile)
	for i, inARow := 0, 0; inARow < 5; i++ {
		if i == 200 {
			t.Fatal("test setup: the ingest queue never stayed full")
		}
		before := it.in.Pipeline().Stats().Dropped
		start := time.Now()
		assertHookBody(t, it.post("/v1/hooks/claude-code", adoptHook(t, i%2 == 1, session, path), nil), "{}")
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("hook %d answered after %s with the queue full", i, d)
		}
		inARow++
		if it.in.Pipeline().Stats().Dropped == before {
			inARow = 0
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Nothing reached the meter while the session was held.
	if ms, _ := it.in.MeterStats(); ms.Tails != 0 || ms.Emitted != 0 {
		t.Errorf("meter ran while the queue was held: %+v", ms)
	}

	// Released: the queued note adopts the orchestrator's tail, and every
	// accepted event reaches the log (the queue drains).
	close(release)
	released = true
	waitUntil(t, "the queued note adopted the tail and the queue drained", func() bool {
		ms, _ := it.in.MeterStats()
		return ms.Tails == 1 && it.loggedHookEvents(t, session) == it.in.Pipeline().Stats().Accepted
	})
	// A hook sent now is accepted again.
	before := it.in.Pipeline().Stats()
	assertHookBody(t, it.post("/v1/hooks/claude-code", adoptHook(t, true, session, path), nil), "{}")
	if after := it.in.Pipeline().Stats(); after.Accepted != before.Accepted+1 || after.Dropped != before.Dropped {
		t.Errorf("hook after the drain not accepted: before %+v, after %+v", before, after)
	}
	waitUntil(t, "the hook after the drain logged", func() bool {
		return it.loggedHookEvents(t, session) == it.in.Pipeline().Stats().Accepted
	})
	// The orchestrator's turn lands in the adopted transcript.
	if err := os.WriteFile(transcriptFile, turn, 0o600); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the orchestrator metered after the queue drained", func() bool {
		st, ok := it.in.Pipeline().State(context.Background(), session)
		ag, found := st.Agents[event.MainAgentID]
		return ok && found && ag.Model == "claude-opus-4-5-20251101" && ag.PeakContext > 0
	})
	var notes []string
	for _, evs := range it.logs(t) {
		notes = append(notes, noteTypes(t, evs)...)
	}
	found := false
	for _, n := range notes {
		found = found || n == pipeline.NoteQueueFull
	}
	if !found {
		t.Errorf("no %s note in %v", pipeline.NoteQueueFull, notes)
	}
}
