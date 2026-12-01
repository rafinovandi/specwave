package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/store"
)

var t0 = time.Date(2026, 11, 30, 3, 14, 15, 0, time.UTC)

// ev returns a valid event of kind for session sid and agent.
func ev(sid, agent string, kind event.Kind, payload string) event.Event {
	if payload == "" {
		payload = "{}"
	}
	return event.Event{
		V: event.SchemaVersion, ID: event.NewID(), TS: t0,
		Harness: "claude-code", SessionID: sid,
		Agent: event.Agent{ID: agent}, Kind: kind, Payload: json.RawMessage(payload),
	}
}

func openStore(t *testing.T, dir string) *store.Store {
	t.Helper()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func closeP(t *testing.T, p *Pipeline) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := p.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func logOf(t *testing.T, st *store.Store, sid string) []event.Event {
	t.Helper()
	evs, err := st.ReadAfter(sid, "")
	if err != nil {
		t.Fatalf("ReadAfter %s: %v", sid, err)
	}
	return evs
}

func payloadOf(t *testing.T, e event.Event) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(e.Payload, &m); err != nil {
		t.Fatalf("payload %s: %v", e.Payload, err)
	}
	return m
}

func notesOfType(t *testing.T, evs []event.Event, typ string) []event.Event {
	t.Helper()
	var out []event.Event
	for _, e := range evs {
		if e.Kind == event.KindNote && payloadOf(t, e)["type"] == typ {
			out = append(out, e)
		}
	}
	return out
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// recorder is a Publisher that keeps what it got.
type recorder struct {
	mu   sync.Mutex
	evs  []event.Event
	data [][]byte
}

func (r *recorder) Publish(e event.Event, data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.evs = append(r.evs, e)
	r.data = append(r.data, append([]byte(nil), data...))
}

func (r *recorder) got() []event.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]event.Event(nil), r.evs...)
}

// FR-11 ordering: E1, E2, E3 of one session reach the log, the projection,
// and the publisher in the order they were accepted.
func TestOrderedPerSession(t *testing.T) {
	st := openStore(t, t.TempDir())
	pub := &recorder{}
	p := New(Options{Store: st, Publisher: pub})
	in := []event.Event{
		ev("s1", "main", event.KindSessionStart, `{"cwd":"/p"}`),
		ev("s1", "main", event.KindToolPre, `{"tool":"Bash","call_id":"c1","summary":"ls"}`),
		ev("s1", "main", event.KindToolPost, `{"tool":"Bash","call_id":"c1"}`),
	}
	for _, e := range in {
		if !p.Submit(e) {
			t.Fatal("Submit refused")
		}
	}
	waitUntil(t, "three publishes", func() bool { return len(pub.got()) == 3 })
	s, ok := p.State(context.Background(), "s1")
	if !ok {
		t.Fatal("State: session not live")
	}
	if s.Cursor != in[2].ID {
		t.Errorf("cursor %s, want %s", s.Cursor, in[2].ID)
	}
	closeP(t, p)
	got := logOf(t, st, "s1")
	if len(got) != 3 {
		t.Fatalf("log has %d events, want 3", len(got))
	}
	for i := range in {
		if got[i].ID != in[i].ID || got[i].Kind != in[i].Kind {
			t.Errorf("log[%d] = %s %s, want %s %s", i, got[i].ID, got[i].Kind, in[i].ID, in[i].Kind)
		}
		if pub.got()[i].ID != in[i].ID {
			t.Errorf("publish[%d] = %s, want %s", i, pub.got()[i].ID, in[i].ID)
		}
		line, _ := json.Marshal(got[i])
		if string(line) != string(pub.data[i]) {
			t.Errorf("published bytes differ from the log line:\n%s\n%s", pub.data[i], line)
		}
	}
}

// Cold start: a session whose first event is not session.start is created
// and projected all the same.
func TestColdStartWithoutSessionStart(t *testing.T) {
	p := New(Options{})
	defer closeP(t, p)
	p.Submit(ev("late", "a1", event.KindToolPre, `{"tool":"Read","call_id":"c9"}`))
	var s project.State
	waitUntil(t, "state", func() bool {
		var ok bool
		s, ok = p.State(context.Background(), "late")
		return ok && s.Cursor != ""
	})
	if s.Session.ID != "late" || s.Agents["a1"] == nil || s.Agents["a1"].Status != project.AgentRunning {
		t.Fatalf("state %+v, want session late with agent a1 running", s.Session)
	}
}

// Recovery at start: a new pipeline over the same store folds the log into
// the projection (Warm, or the session's next event) before new events, and
// new ids sort after the logged ones.
func TestRecoveryIntoProjection(t *testing.T) {
	dir := t.TempDir()
	st1, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	p1 := New(Options{Store: st1})
	p1.Submit(ev("s1", "main", event.KindSessionStart, ""))
	p1.Submit(ev("s1", "a1", event.KindAgentSpawn, `{"child_type":"Explore"}`))
	closeP(t, p1)
	if err := st1.Close(); err != nil {
		t.Fatal(err)
	}

	st2 := openStore(t, dir)
	p2 := New(Options{Store: st2})
	defer closeP(t, p2)
	if !p2.Warm("s1") {
		t.Fatal("Warm refused")
	}
	var s project.State
	waitUntil(t, "warmed state", func() bool {
		var ok bool
		s, ok = p2.State(context.Background(), "s1")
		return ok
	})
	if s.Agents["a1"] == nil || s.Session.ID != "s1" {
		t.Fatalf("recovered state lacks a1: %+v", s.Agents)
	}
	logged := logOf(t, st2, "s1")
	e := ev("s1", "a1", event.KindAgentStop, `{"exit":"done"}`)
	p2.Submit(e)
	waitUntil(t, "stop applied", func() bool {
		s, _ = p2.State(context.Background(), "s1")
		return s.Agents["a1"] != nil && s.Agents["a1"].Status == project.AgentDone
	})
	if s.Cursor <= logged[len(logged)-1].ID {
		t.Errorf("cursor %s not after the recovered %s", s.Cursor, logged[len(logged)-1].ID)
	}
	if p2.Warm("bad/id") {
		t.Error("Warm took an invalid id")
	}
}

// Options.Recovered sees the recovered State on reopen, before the event
// that opened the session, and only when something was recovered; a panic
// in it is counted and the session goes on. It is the hook the steering
// queue's restart reconciliation uses (FR-6A undelivered notes expire after
// a restart, FR-69 the SubagentStop block survives it).
func TestRecoveredCallback(t *testing.T) {
	dir := t.TempDir()
	st1, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	type call struct {
		sid    string
		agents int
		cursor string
	}
	calls := make(chan call, 8)
	rec := func(sid string, s project.State) { calls <- call{sid, len(s.Agents), s.Cursor} }
	p1 := New(Options{Store: st1, Recovered: rec})
	p1.Submit(ev("s1", "main", event.KindSessionStart, ""))
	p1.Submit(ev("s1", "a1", event.KindAgentSpawn, ""))
	closeP(t, p1)
	if err := st1.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-calls:
		t.Fatalf("called for a new session: %+v", c)
	default:
	}
	st2 := openStore(t, dir)
	logged := logOf(t, st2, "s1")
	p2 := New(Options{Store: st2, Recovered: func(sid string, s project.State) {
		rec(sid, s)
		panic("boom")
	}})
	defer closeP(t, p2)
	p2.Submit(ev("s1", "a2", event.KindAgentSpawn, ""))
	var c call
	select {
	case c = <-calls:
	case <-time.After(10 * time.Second):
		t.Fatal("Recovered not called on reopen")
	}
	if c.sid != "s1" || c.agents != 2 || c.cursor != logged[len(logged)-1].ID {
		t.Errorf("call = %+v, want s1 with main and a1 at %s", c, logged[len(logged)-1].ID)
	}
	waitUntil(t, "event after the panic", func() bool {
		s, ok := p2.State(context.Background(), "s1")
		return ok && s.Agents["a2"] != nil
	})
	if p2.Stats().Panics != 1 {
		t.Errorf("Panics = %d, want 1", p2.Stats().Panics)
	}
}

// NFR-05: a full queue drops without waiting, counts the drop, and records a
// queue_full note with the counts in the session that lost the events.
func TestQueueFullDropsAndNotes(t *testing.T) {
	st := openStore(t, t.TempDir())
	release := make(chan struct{})
	var once sync.Once
	block := func(string) Enricher {
		return EnricherFunc(func(e event.Event) []event.Event {
			once.Do(func() { <-release })
			return []event.Event{e}
		})
	}
	p := New(Options{Store: st, QueueSize: 1, SessionQueue: 1, NoteInterval: time.Hour, Enrichers: []func(string) Enricher{block}})
	// One event is held by the blocked enricher, one fills the inbox, one
	// blocks the dispatcher, one fills the queue: then Submit must refuse.
	accepted := 0
	start := time.Now()
	for i := 0; i < 20; i++ {
		if p.Submit(ev("s1", "main", event.KindToolPre, fmt.Sprintf(`{"tool":"T%d"}`, i))) {
			accepted++
		}
		time.Sleep(time.Millisecond)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("Submit waited: 20 calls took %s", took)
	}
	stats := p.Stats()
	if stats.Dropped == 0 || stats.Accepted != uint64(accepted) || stats.Dropped+stats.Accepted != 20 {
		t.Fatalf("stats %+v, accepted %d: want drops and a total of 20", stats, accepted)
	}
	close(release)
	closeP(t, p)
	notes := notesOfType(t, logOf(t, st, "s1"), NoteQueueFull)
	if len(notes) != 1 {
		t.Fatalf("got %d queue_full notes, want 1", len(notes))
	}
	pl := payloadOf(t, notes[0])
	if pl["dropped"] != float64(stats.Dropped) || pl["dropped_total"] != float64(stats.Dropped) {
		t.Errorf("note payload %v, want dropped = dropped_total = %d", pl, stats.Dropped)
	}
	if notes[0].Harness != "claude-code" || notes[0].Agent.ID != event.MainAgentID {
		t.Errorf("note envelope %+v", notes[0])
	}
	if err := notes[0].Validate(); err != nil {
		t.Error(err)
	}
}

// The drop note is rate limited: one per session per NoteInterval, carrying
// the count since the previous one.
func TestDropNotesPerInterval(t *testing.T) {
	st := openStore(t, t.TempDir())
	p := New(Options{Store: st, NoteInterval: 20 * time.Millisecond})
	p.countDrop("s1", "claude-code")
	p.countDrop("s1", "claude-code")
	p.countDrop("bad id", "")
	waitUntil(t, "drop note", func() bool {
		s, ok := p.State(context.Background(), "s1")
		return ok && s.Cursor != ""
	})
	p.countDrop("s1", "claude-code")
	closeP(t, p)
	notes := notesOfType(t, logOf(t, st, "s1"), NoteQueueFull)
	if len(notes) != 2 {
		t.Fatalf("got %d notes, want 2", len(notes))
	}
	if d := payloadOf(t, notes[0])["dropped"]; d != float64(2) {
		t.Errorf("first note dropped = %v, want 2", d)
	}
	if d := payloadOf(t, notes[1])["dropped"]; d != float64(1) {
		t.Errorf("second note dropped = %v, want 1", d)
	}
	if n := notesOfType(t, logOf(t, st, UnknownSession), NoteQueueFull); len(n) != 1 || n[0].Harness != NoteHarness {
		t.Errorf("unknown-session drop note: %v", n)
	}
}

// The per-session drop map is bounded; further sessions tally as unknown.
func TestDropKeysBounded(t *testing.T) {
	p := New(Options{NoteInterval: time.Hour})
	defer closeP(t, p)
	for i := 0; i < maxDropKeys+10; i++ {
		p.countDrop(fmt.Sprintf("s%d", i), "claude-code")
	}
	p.dropMu.Lock()
	n, unk := len(p.drops), p.drops[UnknownSession]
	p.dropMu.Unlock()
	if n > maxDropKeys+1 || unk == nil || unk.n != 10 {
		t.Errorf("drop map %d keys, unknown %+v", n, unk)
	}
}

// A panicking enricher is skipped for that event, recorded as a note, and
// later events still go through.
func TestEnricherPanicKeepsPipelineGoing(t *testing.T) {
	st := openStore(t, t.TempDir())
	var n atomic.Int32
	bad := func(string) Enricher {
		return EnricherFunc(func(e event.Event) []event.Event {
			if n.Add(1) == 2 {
				panic("boom: secret content must not be logged")
			}
			return []event.Event{e}
		})
	}
	p := New(Options{Store: st, Enrichers: []func(string) Enricher{bad}})
	for i := 0; i < 3; i++ {
		p.Submit(ev("s1", "main", event.KindToolPre, ""))
	}
	closeP(t, p)
	evs := logOf(t, st, "s1")
	if len(evs) != 4 {
		t.Fatalf("log has %d events, want 3 + 1 note", len(evs))
	}
	notes := notesOfType(t, evs, NotePipelineError)
	if len(notes) != 1 || payloadOf(t, notes[0])["stage"] != "enrich" {
		t.Fatalf("notes %v", notes)
	}
	if strings.Contains(string(notes[0].Payload), "boom") {
		t.Error("the panic value reached the log")
	}
	if p.Stats().Panics != 1 {
		t.Errorf("panics %d, want 1", p.Stats().Panics)
	}
}

// Enrichers may add derived events and drop events; factories that panic
// are skipped.
func TestEnricherDerivesAndDrops(t *testing.T) {
	st := openStore(t, t.TempDir())
	derive := func(sid string) Enricher {
		return EnricherFunc(func(e event.Event) []event.Event {
			if e.Kind == event.KindTaskCreated {
				return nil // dropped
			}
			d := ev(sid, "main", event.KindNote, `{"type":"derived"}`)
			return []event.Event{e, d}
		})
	}
	badFactory := func(string) Enricher { panic("factory") }
	p := New(Options{Store: st, Enrichers: []func(string) Enricher{badFactory, derive}})
	p.Submit(ev("s1", "main", event.KindToolPre, ""))
	p.Submit(ev("s1", "main", event.KindTaskCreated, ""))
	closeP(t, p)
	evs := logOf(t, st, "s1")
	// The factory panic is noted first (stage 5), then the tool event and
	// its derived note; the task event was dropped.
	if len(evs) != 3 || evs[1].Kind != event.KindToolPre || len(notesOfType(t, evs, "derived")) != 1 ||
		len(notesOfType(t, evs, NotePipelineError)) != 1 {
		t.Fatalf("log %v", evs)
	}
}

// The redaction seam runs before append and publish; both see the masked
// event, and failures are counted.
func TestRedactBeforeAppendAndPublish(t *testing.T) {
	st := openStore(t, t.TempDir())
	pub := &recorder{}
	redact := func(e event.Event) (event.Event, bool) {
		s := strings.ReplaceAll(string(e.Payload), "SECRET", "[redacted]")
		e.Payload = json.RawMessage(s)
		return e, strings.Contains(s, "fail")
	}
	p := New(Options{Store: st, Publisher: pub, Redact: redact})
	p.Submit(ev("s1", "main", event.KindToolPre, `{"command":"echo SECRET"}`))
	p.Submit(ev("s1", "main", event.KindToolPre, `{"command":"fail"}`))
	closeP(t, p)
	evs := logOf(t, st, "s1")
	for _, e := range append(evs, pub.got()...) {
		if strings.Contains(string(e.Payload), "SECRET") {
			t.Errorf("unmasked payload reached the log or publisher: %s", e.Payload)
		}
	}
	if got := p.Stats().RedactionFailed; got != 1 {
		t.Errorf("RedactionFailed = %d, want 1", got)
	}
}

// A redactor panic fails closed: content is dropped, the event still logged.
func TestRedactPanicFailsClosed(t *testing.T) {
	st := openStore(t, t.TempDir())
	p := New(Options{Store: st, Redact: func(event.Event) (event.Event, bool) { panic("x") }})
	p.Submit(ev("s1", "main", event.KindToolPre, `{"command":"echo SECRET"}`))
	closeP(t, p)
	evs := logOf(t, st, "s1")
	// The event in its fail-closed form, then the note naming the stage
	// (spec "Internal failure"), ids increasing.
	if len(evs) != 2 || string(evs[0].Payload) != `{"redaction_failed":true}` || evs[1].ID <= evs[0].ID {
		t.Fatalf("log %v", evs)
	}
	if notes := notesOfType(t, evs, NotePipelineError); len(notes) != 1 || payloadOf(t, notes[0])["stage"] != "redact" {
		t.Errorf("notes %v", notes)
	}
	for _, e := range evs {
		if strings.Contains(string(e.Payload), "SECRET") {
			t.Errorf("content survived a redactor panic: %s", e.Payload)
		}
	}
	if s := p.Stats(); s.RedactionFailed != 1 || s.Panics != 1 {
		t.Errorf("stats %+v", s)
	}
}

// Spec "Internal failure" (NFR-05), stage 5: a stage that panics on every
// event records one pipeline_error note per panic naming the stage, keeps
// each event (fail-closed where it applies), never routes the note through
// the failing stage (no recursion, no stack overflow), and keeps ids
// increasing in log order.
func TestStagePanicsOnEveryEvent(t *testing.T) {
	boom := func() { panic("stage failure: secret content must not be logged") }
	tests := []struct {
		stage string
		opts  func(*Options)
		// logged: events and notes reach the log (false for append).
		logged bool
		notes  int
	}{
		{stage: "redact", opts: func(o *Options) {
			o.Redact = func(event.Event) (event.Event, bool) { boom(); return event.Event{}, false }
		}, logged: true, notes: 3},
		{stage: "enrich", opts: func(o *Options) {
			o.Enrichers = []func(string) Enricher{func(string) Enricher {
				return EnricherFunc(func(event.Event) []event.Event { boom(); return nil })
			}}
		}, logged: true, notes: 3},
		{stage: "append", opts: func(o *Options) {
			o.appendFn = func(*store.Session, event.Event) error { boom(); return nil }
		}, logged: false, notes: 3},
		{stage: "project", opts: func(o *Options) {
			o.applyFn = func(project.State, event.Event) project.State { boom(); return project.State{} }
		}, logged: true, notes: 3},
		{stage: "publish", opts: func(o *Options) {
			o.Publisher = PublisherFunc(func(event.Event, []byte) { boom() })
		}, logged: true, notes: 3},
	}
	for _, tt := range tests {
		t.Run(tt.stage, func(t *testing.T) {
			st := openStore(t, t.TempDir())
			pub := &recorder{}
			opts := Options{Store: st, Publisher: pub}
			tt.opts(&opts)
			p := New(opts)
			for i := 0; i < 3; i++ {
				p.Submit(ev("s1", "main", event.KindToolPre, `{"command":"echo SECRET"}`))
			}
			closeP(t, p)
			var evs []event.Event
			if tt.logged {
				evs = logOf(t, st, "s1")
			} else {
				evs = pub.got() // the append stage failed: memory and hub only
				if n := len(logOf(t, st, "s1")); n != 0 {
					t.Errorf("%d events logged through a panicking append", n)
				}
			}
			notes := notesOfType(t, evs, NotePipelineError)
			if len(notes) != tt.notes {
				t.Fatalf("%d pipeline_error notes, want %d (%d events)", len(notes), tt.notes, len(evs))
			}
			for _, n := range notes {
				if payloadOf(t, n)["stage"] != tt.stage {
					t.Errorf("note %s, want stage %s", n.Payload, tt.stage)
				}
				if strings.Contains(string(n.Payload), "secret content") {
					t.Error("the panic value reached a note")
				}
			}
			if tools := len(evs) - len(notes); tt.stage != "enrich" && tools != 3 {
				t.Errorf("%d events kept, want 3", tools)
			}
			for i := 1; i < len(evs); i++ {
				if evs[i].ID <= evs[i-1].ID {
					t.Errorf("ids not increasing at %d", i)
				}
			}
			if s := p.Stats(); s.Panics != 3 {
				t.Errorf("panics %d, want 3", s.Panics)
			}
		})
	}
}

// Two stages that panic on every event: a note skips only its own failing
// stage, so committing it hits the other one. The inNote guard counts that
// panic without making another note; without it the session would keep
// making notes for ever and Close would never finish (stage 5 QA probe
// TestQA5TwoStagesPanicTerminates). Close is bounded by a context, so a
// regression fails this test instead of hanging the suite.
func TestTwoStagesPanicOnEveryEventTerminates(t *testing.T) {
	st := openStore(t, t.TempDir())
	pub := &recorder{}
	p := New(Options{Store: st, Publisher: pub,
		appendFn: func(*store.Session, event.Event) error { panic("append") },
		applyFn:  func(project.State, event.Event) project.State { panic("project") },
	})
	for i := 0; i < 3; i++ {
		p.Submit(ev("s1", "main", event.KindToolPre, ""))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.Close(ctx); err != nil {
		t.Fatalf("Close: %v: a note's commit kept making notes", err)
	}
	notes := notesOfType(t, pub.got(), NotePipelineError)
	if len(notes) != 6 {
		t.Fatalf("%d notes, want 6 (append and project for each of 3 events)", len(notes))
	}
	stages := map[any]int{}
	for _, n := range notes {
		stages[payloadOf(t, n)["stage"]]++
	}
	if stages["append"] != 3 || stages["project"] != 3 {
		t.Errorf("stages %v, want 3 append and 3 project", stages)
	}
	// 6 stage panics on the events, 6 more while the notes were committed
	// (each note meets the other failing stage), counted, not noted.
	if s := p.Stats(); s.Panics != 12 {
		t.Errorf("panics %d, want 12", s.Panics)
	}
}

// Stage 5 re-gate (growth): a projector that panics on every recovered
// event gives one pipeline_error note per open with the count, not one per
// event (QA probe TestQA5RecoveryPanicNotesPerOpen). Before, each open
// appended one note per recovered line, which the next open recovered and
// panicked on again, so the log doubled per open.
func TestRecoveryPanicNotesBoundedPerOpen(t *testing.T) {
	dir := t.TempDir()
	st1 := openStore(t, dir)
	p1 := New(Options{Store: st1})
	for i := 0; i < 5; i++ {
		p1.Submit(ev("s1", "main", event.KindToolPre, ""))
	}
	closeP(t, p1)
	if err := st1.Close(); err != nil {
		t.Fatal(err)
	}
	boom := func(project.State, event.Event) project.State { panic("projector") }
	for open := 1; open <= 3; open++ {
		st := openStore(t, dir)
		p := New(Options{Store: st, applyFn: boom})
		p.Warm("s1")
		waitUntil(t, "s1 live", func() bool { _, ok := p.State(context.Background(), "s1"); return ok })
		closeP(t, p)
		evs := logOf(t, st, "s1")
		if want := 5 + open; len(evs) != want {
			t.Fatalf("after open %d: %d events in the log, want %d (one note per open)", open, len(evs), want)
		}
		last := payloadOf(t, evs[len(evs)-1])
		if last["stage"] != "project" || last["count"] != float64(5+open-1) {
			t.Errorf("open %d note %v, want stage project, count %d", open, last, 5+open-1)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// Several panics of one stage for one event share one note with the count.
func TestStagePanicsShareOneNotePerEvent(t *testing.T) {
	st := openStore(t, t.TempDir())
	split := func(string) Enricher { // one event becomes three
		return EnricherFunc(func(e event.Event) []event.Event {
			return []event.Event{e, ev("s1", "main", event.KindToolPost, ""), ev("s1", "main", event.KindToolPost, "")}
		})
	}
	p := New(Options{Store: st, Enrichers: []func(string) Enricher{split},
		Redact: func(event.Event) (event.Event, bool) { panic("redactor") }})
	p.Submit(ev("s1", "main", event.KindToolPre, ""))
	closeP(t, p)
	notes := notesOfType(t, logOf(t, st, "s1"), NotePipelineError)
	if len(notes) != 1 || payloadOf(t, notes[0])["count"] != float64(3) {
		t.Fatalf("notes %v, want one redact note with count 3", notes)
	}
}

// A panicking enricher factory leaves that enricher out of the session and
// records one pipeline_error note (stage enrich, factory: true) after the
// recovered log, not before it; the session keeps working.
func TestEnricherFactoryPanicNoted(t *testing.T) {
	dir := t.TempDir()
	st1 := openStore(t, dir)
	p1 := New(Options{Store: st1})
	p1.Submit(ev("s1", "main", event.KindSessionStart, ""))
	closeP(t, p1)
	if err := st1.Close(); err != nil {
		t.Fatal(err)
	}
	st := openStore(t, dir)
	good := 0
	p := New(Options{Store: st, Enrichers: []func(string) Enricher{
		func(string) Enricher { panic("factory") },
		func(string) Enricher {
			return EnricherFunc(func(e event.Event) []event.Event { good++; return []event.Event{e} })
		},
	}})
	p.Submit(ev("s1", "main", event.KindToolPre, ""))
	closeP(t, p)
	evs := logOf(t, st, "s1")
	if len(evs) != 3 || evs[0].Kind != event.KindSessionStart || evs[2].Kind != event.KindToolPre {
		t.Fatalf("log %v: want the recovered start, the note, the tool event", evs)
	}
	pl := payloadOf(t, evs[1])
	if pl["type"] != NotePipelineError || pl["stage"] != "enrich" || pl["enricher"] != float64(0) || pl["factory"] != true {
		t.Errorf("note %v", pl)
	}
	if good != 1 {
		t.Errorf("the working enricher ran %d times, want 1", good)
	}
}

// A projector panic while the log is recovered is noted after recovery.
func TestRecoveryProjectorPanicNoted(t *testing.T) {
	dir := t.TempDir()
	st1 := openStore(t, dir)
	p1 := New(Options{Store: st1})
	p1.Submit(ev("s1", "main", event.KindSessionStart, ""))
	closeP(t, p1)
	if err := st1.Close(); err != nil {
		t.Fatal(err)
	}
	st := openStore(t, dir)
	p := New(Options{Store: st, applyFn: func(s project.State, e event.Event) project.State {
		if e.Kind == event.KindSessionStart {
			panic("recovery")
		}
		return project.Apply(s, e)
	}})
	if !p.Warm("s1") {
		t.Fatal("Warm refused")
	}
	waitUntil(t, "s1 live", func() bool { _, ok := p.State(context.Background(), "s1"); return ok })
	closeP(t, p)
	evs := logOf(t, st, "s1")
	if len(evs) != 2 || evs[1].Kind != event.KindNote || payloadOf(t, evs[1])["stage"] != "project" {
		t.Fatalf("log %v", evs)
	}
}

// Events normalized concurrently can arrive out of id order; the log, the
// cursor and the publisher still see increasing ids.
func TestIDsIncreaseInLogOrder(t *testing.T) {
	st := openStore(t, t.TempDir())
	pub := &recorder{}
	p := New(Options{Store: st, Publisher: pub})
	early := ev("s1", "main", event.KindToolPre, `{"request_id":"keep"}`)
	late := ev("s1", "main", event.KindToolPost, "")
	bad := ev("s1", "main", event.KindToolPost, "")
	bad.ID = "not-a-ulid"
	p.Submit(late)
	p.Submit(early) // smaller id, accepted second
	p.Submit(bad)
	closeP(t, p)
	evs := logOf(t, st, "s1")
	if len(evs) != 3 {
		t.Fatalf("log has %d events", len(evs))
	}
	for i := 1; i < len(evs); i++ {
		if evs[i].ID <= evs[i-1].ID {
			t.Errorf("log ids not increasing: %s then %s", evs[i-1].ID, evs[i].ID)
		}
	}
	if evs[1].ID == early.ID || payloadOf(t, evs[1])["request_id"] != "keep" {
		t.Errorf("reordered event: %+v", evs[1])
	}
	if p.Stats().Reassigned != 2 {
		t.Errorf("Reassigned = %d, want 2", p.Stats().Reassigned)
	}
}

// An enricher sees an out-of-order event already under the id it is logged
// with, so a derived event that names its cause by id (the correlator's
// raw_ref "event:<id>") points at a line of the log, and derived ids follow.
func TestEnricherSeesLoggedID(t *testing.T) {
	st := openStore(t, t.TempDir())
	seen := map[string]bool{}
	derive := func(string) Enricher {
		return EnricherFunc(func(e event.Event) []event.Event {
			seen[e.ID] = true
			d := ev("s1", "main", event.KindMsgBrief, "")
			d.RawRef = "event:" + e.ID
			return []event.Event{e, d}
		})
	}
	p := New(Options{Store: st, Enrichers: []func(string) Enricher{derive}})
	early := ev("s1", "main", event.KindToolPre, "")
	late := ev("s1", "main", event.KindToolPost, "")
	p.Submit(late)
	p.Submit(early) // smaller id, accepted second: reassigned before enrich
	closeP(t, p)
	evs := logOf(t, st, "s1")
	if len(evs) != 4 {
		t.Fatalf("log has %d events, want 4", len(evs))
	}
	for i := range evs {
		if i > 0 && evs[i].ID <= evs[i-1].ID {
			t.Errorf("log ids not increasing at %d", i)
		}
		if i%2 == 0 {
			if !seen[evs[i].ID] {
				t.Errorf("event %d logged as %s, which the enricher never saw", i, evs[i].ID)
			}
			if evs[i+1].RawRef != "event:"+evs[i].ID {
				t.Errorf("derived raw_ref %q, want event:%s", evs[i+1].RawRef, evs[i].ID)
			}
		}
	}
	if p.Stats().Reassigned != 1 {
		t.Errorf("Reassigned = %d, want 1", p.Stats().Reassigned)
	}
}

// An enricher sees the id an event keeps in the log, so an id it copies into
// a derived event (the stage detector's trigger_id) stays valid, and ids it
// makes afterwards sort after it.
func TestEnricherSeesFinalID(t *testing.T) {
	st := openStore(t, t.TempDir())
	p := New(Options{Store: st, Enrichers: []func(string) Enricher{func(string) Enricher {
		return EnricherFunc(func(e event.Event) []event.Event {
			d := ev(e.SessionID, "main", event.KindNote, `{"type":"derived","trigger_id":"`+e.ID+`"}`)
			return []event.Event{e, d}
		})
	}}})
	late := ev("s1", "main", event.KindToolPost, "")
	early := ev("s1", "main", event.KindToolPre, "")
	p.Submit(late)
	p.Submit(early) // smaller id, accepted second: it is renumbered
	closeP(t, p)
	evs := logOf(t, st, "s1")
	if len(evs) != 4 {
		t.Fatalf("log has %d events", len(evs))
	}
	for i := 1; i < len(evs); i++ {
		if evs[i].ID <= evs[i-1].ID {
			t.Errorf("log ids not increasing: %s then %s", evs[i-1].ID, evs[i].ID)
		}
	}
	for _, i := range []int{1, 3} {
		if got := payloadOf(t, evs[i])["trigger_id"]; got != evs[i-1].ID {
			t.Errorf("derived event %d names trigger %v, the log holds %s", i, got, evs[i-1].ID)
		}
	}
}

// A publisher panic becomes a note; the event is in the log anyway.
func TestPublisherPanic(t *testing.T) {
	st := openStore(t, t.TempDir())
	p := New(Options{Store: st, Publisher: PublisherFunc(func(e event.Event, _ []byte) {
		if e.Kind != event.KindNote {
			panic("hub")
		}
	})})
	p.Submit(ev("s1", "main", event.KindToolPre, ""))
	closeP(t, p)
	evs := logOf(t, st, "s1")
	if len(evs) != 2 || len(notesOfType(t, evs, NotePipelineError)) != 1 {
		t.Fatalf("log %v", evs)
	}
}

// Degraded store (ARCHITECTURE §15): the session keeps going in memory.
func TestDegradedStoreRunsInMemory(t *testing.T) {
	dir := t.TempDir() + "/file"
	if err := writeFile(dir); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(store.Options{Dir: dir})
	if err == nil || !st.Degraded() {
		t.Fatalf("store over a file: err %v degraded %v", err, st.Degraded())
	}
	pub := &recorder{}
	p := New(Options{Store: st, Publisher: pub})
	p.Submit(ev("s1", "main", event.KindSessionStart, ""))
	waitUntil(t, "publish", func() bool { return len(pub.got()) == 1 })
	if s, ok := p.State(context.Background(), "s1"); !ok || s.Session.ID != "s1" {
		t.Errorf("state %+v", s.Session)
	}
	closeP(t, p)
	if p.Stats().AppendFailed != 1 {
		t.Errorf("stats %+v", p.Stats())
	}
}

// A session id the store refuses (a Windows device name) runs in memory.
func TestRefusedSessionRunsInMemory(t *testing.T) {
	st := openStore(t, t.TempDir())
	pub := &recorder{}
	p := New(Options{Store: st, Publisher: pub})
	p.Submit(ev("CON", "main", event.KindSessionStart, ""))
	waitUntil(t, "publish", func() bool { return len(pub.got()) == 1 })
	closeP(t, p)
}

// MaxSessions: the least recently used session is closed and reopens with
// its state recovered on its next event.
func TestEvictLeastRecentlyUsed(t *testing.T) {
	st := openStore(t, t.TempDir())
	p := New(Options{Store: st, MaxSessions: 2})
	defer closeP(t, p)
	p.Submit(ev("s1", "a1", event.KindAgentSpawn, ""))
	p.Submit(ev("s2", "main", event.KindSessionStart, ""))
	p.Submit(ev("s3", "main", event.KindSessionStart, "")) // evicts s1
	waitUntil(t, "s1 evicted", func() bool {
		_, ok := p.State(context.Background(), "s1")
		_, ok3 := p.State(context.Background(), "s3")
		return !ok && ok3
	})
	p.Submit(ev("s1", "a2", event.KindAgentSpawn, "")) // reopens s1, evicts s2
	var s project.State
	waitUntil(t, "s1 reopened", func() bool {
		var ok bool
		s, ok = p.State(context.Background(), "s1")
		return ok && s.Agents["a2"] != nil
	})
	if s.Agents["a1"] == nil {
		t.Error("reopened s1 lost a1 from its log")
	}
	if got := len(p.Sessions()); got != 2 {
		t.Errorf("%d live sessions, want 2", got)
	}
}

// Stage 5: an evicted session finishes draining and closes its log before
// the next one starts, so session goroutines (and their open logs) never
// exceed MaxSessions, however many session ids arrive; Submit never waits;
// every event still reaches its log.
func TestEvictionBoundsSessions(t *testing.T) {
	const max, ids = 4, 120
	st := openStore(t, t.TempDir())
	slow := func(string) Enricher {
		return EnricherFunc(func(e event.Event) []event.Event {
			time.Sleep(2 * time.Millisecond) // keep a victim draining
			return []event.Event{e}
		})
	}
	p := New(Options{Store: st, MaxSessions: max, Enrichers: []func(string) Enricher{slow}})
	start := time.Now()
	for i := 0; i < ids; i++ {
		sid := fmt.Sprintf("s%03d", i)
		for j := 0; j < 3; j++ {
			if !p.Submit(ev(sid, "main", event.KindToolPre, "")) {
				t.Fatalf("Submit refused %s", sid)
			}
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("Submit waited: %d calls took %s", 3*ids, d)
	}
	closeP(t, p)
	stats := p.Stats()
	if stats.PeakSessions == 0 || stats.PeakSessions > max {
		t.Errorf("peak session goroutines %d, want 1..%d", stats.PeakSessions, max)
	}
	if stats.Appended != 3*ids {
		t.Errorf("appended %d, want %d", stats.Appended, 3*ids)
	}
	if n := len(logOf(t, st, "s000")); n != 3 {
		t.Errorf("s000 has %d events, want 3", n)
	}
}

func TestSubmitAfterCloseAndUnknownState(t *testing.T) {
	p := New(Options{})
	closeP(t, p)
	if p.Submit(ev("s1", "main", event.KindToolPre, "")) {
		t.Error("Submit accepted after Close")
	}
	if p.Warm("s1") {
		t.Error("Warm accepted after Close")
	}
	if _, ok := p.State(context.Background(), "nope"); ok {
		t.Error("State for an unknown session")
	}
	closeP(t, p) // twice is fine
}

func TestCloseHonoursContext(t *testing.T) {
	release := make(chan struct{})
	blocker := func(string) Enricher {
		return EnricherFunc(func(e event.Event) []event.Event { <-release; return []event.Event{e} })
	}
	p := New(Options{Enrichers: []func(string) Enricher{blocker}})
	p.Submit(ev("s1", "main", event.KindToolPre, ""))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := p.Close(ctx); err == nil {
		t.Error("Close returned nil while a session was stuck")
	}
	close(release)
	closeP(t, p)
}

// An event with an invalid session id is routed to UnknownSession.
func TestInvalidSessionRoutedToUnknown(t *testing.T) {
	st := openStore(t, t.TempDir())
	p := New(Options{Store: st})
	e := ev("ok", "main", event.KindNote, `{"type":"x"}`)
	e.SessionID = "../bad"
	p.Submit(e)
	closeP(t, p)
	if n := len(logOf(t, st, UnknownSession)); n != 1 {
		t.Errorf("unknown session has %d events", n)
	}
}

// Race-detector exercise: 20 agents in 4 sessions, submitted concurrently,
// with snapshots taken meanwhile. Every accepted event is in its log once.
func TestConcurrentSubmitAndSnapshot(t *testing.T) {
	st := openStore(t, t.TempDir())
	p := New(Options{Store: st})
	var wg sync.WaitGroup
	var accepted atomic.Int64
	for a := 0; a < 20; a++ {
		wg.Add(1)
		go func(a int) {
			defer wg.Done()
			sid := fmt.Sprintf("s%d", a%4)
			for i := 0; i < 50; i++ {
				if p.Submit(ev(sid, fmt.Sprintf("a%d", a), event.KindToolPre, "")) {
					accepted.Add(1)
				}
				if i%10 == 0 {
					_, _ = p.State(context.Background(), sid)
				}
			}
		}(a)
	}
	wg.Wait()
	closeP(t, p)
	total := 0
	for s := 0; s < 4; s++ {
		evs := logOf(t, st, fmt.Sprintf("s%d", s))
		seen := map[string]bool{}
		for i, e := range evs {
			if seen[e.ID] {
				t.Fatalf("duplicate id %s", e.ID)
			}
			seen[e.ID] = true
			if i > 0 && e.ID <= evs[i-1].ID {
				t.Fatalf("s%d: ids not increasing at %d", s, i)
			}
		}
		total += len(evs)
	}
	if int64(total) != accepted.Load() {
		t.Errorf("logged %d events, accepted %d", total, accepted.Load())
	}
}

func TestNoteIsValid(t *testing.T) {
	for _, tc := range []struct{ sid, harness, wantSID, wantHarness string }{
		{"s1", "claude-code", "s1", "claude-code"},
		{"", "", UnknownSession, NoteHarness},
		{"a/b", "x y", UnknownSession, NoteHarness},
	} {
		n := Note(tc.sid, tc.harness, t0, map[string]any{"type": "t"})
		if err := n.Validate(); err != nil {
			t.Errorf("%+v: %v", tc, err)
		}
		if n.SessionID != tc.wantSID || n.Harness != tc.wantHarness || n.TS != t0 {
			t.Errorf("%+v: got %s %s %s", tc, n.SessionID, n.Harness, n.TS)
		}
	}
	bad := Note("s1", "h", t0, map[string]any{"type": func() {}})
	if string(bad.Payload) != `{"type":"encode_error"}` {
		t.Errorf("unencodable payload: %s", bad.Payload)
	}
}
