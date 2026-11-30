package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/enrich/transcript"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/forward"
	"github.com/santekno/specwave/internal/pipeline"
)

// fixtureRoot is the transcript root the recorded hook fixtures name.
const fixtureRoot = "/workspace/.claude/projects"

// hookUnder returns the recorded hook fixture name with its transcript
// paths moved from fixtureRoot to root, and, when agent is not empty, its
// agent_id and agent transcript file renamed to agent.
func hookUnder(t *testing.T, name, root, agent string) []byte {
	t.Helper()
	b := fixture(t, name)
	q, err := json.Marshal(root)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.ReplaceAll(b, []byte(fixtureRoot), q[1:len(q)-1])
	if agent != "" {
		b = bytes.ReplaceAll(b, []byte("a66ac15846127ede3"), []byte(agent))
	}
	return b
}

// meterFast makes the tailer poll, emit, and linger in milliseconds.
func meterFast(o *transcript.Options) {
	o.Poll = 5 * time.Millisecond
	o.MinInterval = 5 * time.Millisecond
	o.Linger = 20 * time.Millisecond
}

// TestIngestRunsContextMeter is the add-hook-ingest wiring of the context
// meter (design.md "Wiring"): hooks posted to the real handler start the
// tailer through the pipeline, its usage.tokens events go back through the
// pipeline into the log and the projection, every hook still answers {}
// (FR-52: no error reaches a hook response), and a sub-agent whose
// transcript never appears ends hidden (0 and 0) with one unavailable event
// and no zero reading.
func TestIngestRunsContextMeter(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000001"
	const sub, missing = "a66ac15846127ede3", "a1111111111111111"
	home := t.TempDir()
	root := claudecode.TranscriptRoot(home, "")
	proj := filepath.Join(root, "-workspace-project")
	copyFixture(t, "main.jsonl", filepath.Join(proj, session+".jsonl"))
	copyFixture(t, "subagent.jsonl", filepath.Join(proj, session, "subagents", "agent-"+sub+".jsonl"))

	it := newIngestT(t, func(o *IngestOptions) {
		o.Transcripts = TranscriptFormats(home, nil)
		o.meter = meterFast
	})
	for _, h := range [][]byte{
		hookUnder(t, "session-start.json", root, ""),
		hookUnder(t, "subagent-start.json", root, ""),
		hookUnder(t, "subagent-start.json", root, missing),
		hookUnder(t, "subagent-stop.json", root, ""),
		hookUnder(t, "subagent-stop.json", root, missing),
	} {
		assertHookBody(t, it.post("/v1/hooks/claude-code", h, nil), "{}")
	}

	want := map[string][2]int{
		event.MainAgentID: {63000, 200_000},
		sub:               {75289, 200_000},
		missing:           {0, 0},
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		st, ok := it.in.Pipeline().State(context.Background(), session)
		done := ok
		for id, w := range want {
			ag := st.Agents[id]
			if ag == nil || ag.PeakContext != w[0] || ag.ContextWindow != w[1] {
				done = false
			}
		}
		if ms, _ := it.in.MeterStats(); done && ms.Tails == 1 {
			break // only the orchestrator still tailed: both sub-agents released
		}
		if time.Now().After(deadline) {
			ms, _ := it.in.MeterStats()
			for id, ag := range st.Agents {
				t.Logf("%s: %+v", id, *ag)
			}
			t.Fatalf("projection never reached the meter readings; meter %+v", ms)
		}
		time.Sleep(10 * time.Millisecond)
	}

	evs := it.logs(t)[session]
	unavailable := 0
	peaks := map[string]int64{}
	for _, e := range evs {
		if e.Kind != event.KindUsageTokens {
			continue
		}
		if err := e.Validate(); err != nil {
			t.Errorf("logged usage.tokens invalid: %v", err)
		}
		var p struct {
			Peak        *int64 `json:"peak_context_tokens"`
			Unavailable bool   `json:"unavailable"`
			Reason      string `json:"reason"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatal(err)
		}
		switch {
		case p.Unavailable:
			unavailable++
			if e.Agent.ID != missing || p.Reason != transcript.ReasonMissing || p.Peak != nil {
				t.Errorf("unexpected unavailable event: agent %s %s", e.Agent.ID, e.Payload)
			}
		case p.Peak == nil || *p.Peak == 0:
			t.Errorf("usage.tokens without a peak: %s (FR-52)", e.Payload)
		default:
			peaks[e.Agent.ID] = *p.Peak
		}
	}
	if unavailable != 1 {
		t.Errorf("%d unavailable events for %s, want 1", unavailable, missing)
	}
	if peaks[event.MainAgentID] != 63000 || peaks[sub] != 75289 {
		t.Errorf("logged peaks %v", peaks)
	}
}

// TestIngestMeterVersionGuard: the harness version the forwarder sends
// reaches the tailer through the pipeline, so a session on a Claude Code
// release that writes placeholder usage (below claudecode.MinVersion, TRD
// §9) gets the orchestrator's meter hidden with reason "version".
func TestIngestMeterVersionGuard(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000001"
	home := t.TempDir()
	root := claudecode.TranscriptRoot(home, "")
	copyFixture(t, "main.jsonl", filepath.Join(root, "-workspace-project", session+".jsonl"))
	it := newIngestT(t, func(o *IngestOptions) {
		o.Transcripts = TranscriptFormats(home, nil)
		o.meter = meterFast
	})
	assertHookBody(t, it.post("/v1/hooks/claude-code", hookUnder(t, "session-start.json", root, ""),
		map[string]string{forward.HarnessVersionHeader: "2.1.300"}), "{}")
	deadline := time.Now().Add(20 * time.Second)
	for {
		if ms, _ := it.in.MeterStats(); ms.Emitted > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no meter event")
		}
		time.Sleep(10 * time.Millisecond)
	}
	var got []map[string]any
	for _, e := range it.logs(t)[session] {
		if e.Kind == event.KindUsageTokens {
			var p map[string]any
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				t.Fatal(err)
			}
			got = append(got, p)
		}
	}
	want := map[string]any{"unavailable": true, "reason": transcript.ReasonVersion}
	if len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("usage.tokens payloads %v, want one %v", got, want)
	}
}

// TestIngestWithoutMeter: no transcript formats, no tailer.
func TestIngestWithoutMeter(t *testing.T) {
	it := newIngestT(t, nil)
	if _, ok := it.in.MeterStats(); ok {
		t.Error("a meter runs without transcript formats")
	}
	assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "session-start.json"), nil), "{}")
	for _, e := range it.logs(t)["00000000-0000-4000-8000-000000000001"] {
		if e.Kind == event.KindUsageTokens {
			t.Errorf("usage.tokens without a meter: %s", e.Payload)
		}
	}
}

// waitUntil polls cond every 10 ms until it holds or 20 s pass.
func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestIngestMeterKeepsPublisher checks the publish step the meter wraps
// (design.md "Wiring"; FR-50, NFR-05): with the meter on, the configured
// Publisher still receives every logged event, the tailer's usage.tokens
// included, in log order; and a panic inside the meter's Observe is
// contained and logged, so the next publisher still gets the event.
func TestIngestMeterKeepsPublisher(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000001"
	home := t.TempDir()
	root := claudecode.TranscriptRoot(home, "")
	copyFixture(t, "main.jsonl", filepath.Join(root, "-workspace-project", session+".jsonl"))
	var mu sync.Mutex
	var published []event.Event
	it := newIngestT(t, func(o *IngestOptions) {
		o.Transcripts = TranscriptFormats(home, nil)
		o.meter = meterFast
		o.Publisher = pipeline.PublisherFunc(func(e event.Event, _ []byte) {
			mu.Lock()
			defer mu.Unlock()
			published = append(published, e)
		})
	})
	assertHookBody(t, it.post("/v1/hooks/claude-code", hookUnder(t, "session-start.json", root, ""), nil), "{}")
	waitUntil(t, "the meter's reading at the publisher", func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, e := range published {
			if e.Kind == event.KindUsageTokens {
				return true
			}
		}
		return false
	})
	logged := it.logs(t)[session] // closes the ingest: nothing is published after this
	mu.Lock()
	defer mu.Unlock()
	var got, want []string
	for _, e := range published {
		got = append(got, string(e.Kind)+" "+e.ID)
	}
	for _, e := range logged {
		want = append(want, string(e.Kind)+" "+e.ID)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("published %v\nlogged    %v", got, want)
	}

	t.Run("panic in Observe", func(t *testing.T) {
		var logBuf bytes.Buffer
		var ids []string
		in := &Ingest{log: slog.New(slog.NewTextHandler(&logBuf, nil))} // no tailer: Observe panics
		pub := in.observer(pipeline.PublisherFunc(func(e event.Event, _ []byte) { ids = append(ids, e.ID) }))
		e := event.Event{ID: event.NewID(), Harness: claudecode.Harness, SessionID: session,
			Agent: event.Agent{ID: event.MainAgentID}, Kind: event.KindSessionStart}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("the Observe panic reached the pipeline: %v", r)
				}
			}()
			pub.Publish(e, nil)
		}()
		if len(ids) != 1 || ids[0] != e.ID {
			t.Errorf("next publisher got %v, want the event %s", ids, e.ID)
		}
		if !strings.Contains(logBuf.String(), "observe panicked") {
			t.Errorf("panic not logged: %q", logBuf.String())
		}
	})
}

// TestIngestMeterFailOpen runs the hook fail-open checks with the context
// meter on, as serve runs it (NFR-05; FR-52: no meter failure reaches a
// hook response). Malformed input still gets {} and its note; with the
// ingest queue full every hook still answers {} within 500 ms, and the
// tailer's own reading is dropped and counted without stalling the tailer.
func TestIngestMeterFailOpen(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000001"
	home := t.TempDir()
	root := claudecode.TranscriptRoot(home, "")
	mainPath := filepath.Join(root, "-workspace-project", session+".jsonl")
	copyFixture(t, "main.jsonl", mainPath)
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
	// stats reads the meter's counters, failing when they cannot be read:
	// a poll stuck in Emit holds the lock Stats needs.
	stats := func() transcript.Stats {
		t.Helper()
		ch := make(chan transcript.Stats, 1)
		go func() { ms, _ := it.in.MeterStats(); ch <- ms }()
		select {
		case ms := <-ch:
			return ms
		case <-time.After(10 * time.Second):
			t.Fatal("the meter is stuck: its Emit blocked on the full queue")
			return transcript.Stats{}
		}
	}

	// One at a time while the queue holds one event: each is logged before
	// the next is sent.
	appended := func() uint64 { return it.in.Pipeline().Stats().Appended }
	for _, body := range [][]byte{[]byte(`{"session_id":`), []byte(`[1,2]`), nil, hookUnder(t, "session-start.json", root, "")} {
		n := appended()
		assertHookBody(t, it.post("/v1/hooks/claude-code", body, nil), "{}")
		waitUntil(t, "the hook's event in the log", func() bool { return appended() > n })
	}
	waitUntil(t, "the orchestrator's first reading", func() bool { return stats().Emitted >= 1 })
	if d := it.in.Pipeline().Stats().Dropped; d != 0 {
		t.Fatalf("test setup: %d events dropped before the queue was held", d)
	}

	// Hold the session goroutine, then post hooks until five in a row, 20 ms
	// apart, are dropped: the session queue is full, the dispatcher waits
	// on it, and the ingest queue stays full.
	body := fixture(t, "post-tool-use-bash-subagent.json")
	for i, inARow := 0, 0; inARow < 5; i++ {
		if i == 200 {
			t.Fatal("test setup: the ingest queue never stayed full")
		}
		before := it.in.Pipeline().Stats().Dropped
		start := time.Now()
		assertHookBody(t, it.post("/v1/hooks/claude-code", body, nil), "{}")
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("hook %d answered after %s", i, d)
		}
		inARow++
		if it.in.Pipeline().Stats().Dropped == before {
			inARow = 0
		}
		time.Sleep(20 * time.Millisecond)
	}
	dropped := it.in.Pipeline().Stats().Dropped
	emitted := stats().Emitted

	// A larger turn: the tailer's new reading meets the full queue.
	f, err := os.OpenFile(mainPath, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"assistant","isSidechain":false,"message":{"id":"msg_qa_full_queue","model":"claude-opus-4-5-20251101",` +
		`"usage":{"input_tokens":2,"cache_read_input_tokens":70000,"cache_creation_input_tokens":0}}}` + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the tailer's reading on the full queue", func() bool { return stats().Emitted > emitted })
	if got := it.in.Pipeline().Stats().Dropped; got <= dropped {
		t.Errorf("dropped %d after the tailer's reading, want more than %d", got, dropped)
	}
	assertHookBody(t, it.post("/v1/hooks/claude-code", body, nil), "{}")

	close(release)
	released = true
	var notes []string
	for _, evs := range it.logs(t) {
		notes = append(notes, noteTypes(t, evs)...)
	}
	for _, want := range []string{claudecode.NoteDecodeError, pipeline.NoteQueueFull} {
		found := false
		for _, n := range notes {
			found = found || n == want
		}
		if !found {
			t.Errorf("no %s note in %v", want, notes)
		}
	}
}
