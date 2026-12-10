package transcript

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// TestTailerLifecycle covers task 3.1 and the spec scenario "Agent stops"
// (FR-50, FR-52): tailing starts on agent.spawn, follows appends to the
// file, and after agent.stop reads the rest, emits a final peak, and
// releases the tail.
func TestTailerLifecycle(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	r.poll(0)
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("file not written yet: want no events, got %s", describe(evs))
	}
	if st := r.tl.Stats(); st.Tails != 1 {
		t.Fatalf("tails %d, want 1", st.Tails)
	}

	appendFile(t, path, lineOf(testLine{ID: "m1", Model: "claude-opus-4-5", In: 2, Read: 100, Create: 900}))
	r.poll(DefaultPoll)
	evs := r.take()
	if len(evs) != 1 {
		t.Fatalf("want 1 event, got %s", describe(evs))
	}
	u := decodeUsage(t, evs[0])
	if *u.Peak != 1002 || *u.Context != 1002 || u.Window == nil || *u.Window != 200_000 {
		t.Fatalf("payload %s; want peak 1002, window 200000", evs[0].Payload)
	}
	if e := evs[0]; e.SessionID != testSession || e.Agent.ID != "a1" || e.Harness != testHarness || !e.TS.Equal(r.now) {
		t.Fatalf("envelope %+v", e)
	}

	// No growth: stat only, nothing emitted.
	r.poll(2 * time.Second)
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("no growth: got %s", describe(evs))
	}

	// A smaller turn changes nothing: the peak did not change.
	appendFile(t, path, lineOf(testLine{ID: "m2", In: 500}))
	r.poll(2 * time.Second)
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("peak unchanged: got %s", describe(evs))
	}

	// Stop, then the harness writes the last turn (no newline yet). The
	// tail lingers, reads it, emits the final peak, and is released.
	r.observe(event.KindAgentStop, "a1", map[string]any{"transcript_path": path})
	r.poll(10 * time.Millisecond)
	appendFile(t, path, strings.TrimSuffix(lineOf(testLine{ID: "m3", In: 5000}), "\n"))
	r.poll(DefaultLinger)
	evs = r.take()
	if len(evs) != 1 || peakOf(t, evs[0]) != 5000 {
		t.Fatalf("final peak: got %s", describe(evs))
	}
	if u := decodeUsage(t, evs[0]); *u.Context != 5000 {
		t.Fatalf("context %d, want 5000", *u.Context)
	}
	if st := r.tl.Stats(); st.Tails != 0 || st.Emitted != 2 {
		t.Fatalf("stats %+v; want released, 2 emitted", st)
	}
}

// TestTailerBurst is task 3.2 and the spec scenario "Burst of turns"
// (FR-50, G3): ten turns raising the peak within one second give at most
// one usage.tokens for that second, and the next one carries the latest
// peak.
func TestTailerBurst(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	appendFile(t, path, lineOf(testLine{ID: "warm", In: 10}))
	r.poll(0)
	first := r.take()
	if len(first) != 1 || peakOf(t, first[0]) != 10 {
		t.Fatalf("first reading: %s", describe(first))
	}
	start := r.now
	for i := 1; i <= 10; i++ {
		appendFile(t, path, lineOf(testLine{ID: "t" + string(rune('0'+i)), In: int64(100 * i)}))
		r.poll(90 * time.Millisecond)
	}
	if r.now.Sub(start) >= time.Second {
		t.Fatalf("test setup: burst took %v", r.now.Sub(start))
	}
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("burst inside the second after an emit: want none, got %s", describe(evs))
	}
	r.poll(start.Add(DefaultMinInterval).Sub(r.now))
	evs := r.take()
	if len(evs) != 1 || peakOf(t, evs[0]) != 1000 {
		t.Fatalf("after the interval: want one event with peak 1000, got %s", describe(evs))
	}

	// Ten turns raising the peak, all inside one second and polled each
	// time: at most one event in that second.
	window := r.now
	for i := 1; i <= 10; i++ {
		appendFile(t, path, lineOf(testLine{ID: "u" + string(rune('0'+i)), In: int64(1000 + 100*i)}))
		r.poll(95 * time.Millisecond)
	}
	var inSecond int
	all := r.take()
	for _, e := range all {
		if e.TS.Before(window.Add(time.Second)) {
			inSecond++
		}
	}
	if inSecond > 1 {
		t.Fatalf("%d events within one second: %s", inSecond, describe(all))
	}
	r.poll(time.Second)
	all = append(all, r.take()...)
	if len(all) == 0 || peakOf(t, all[len(all)-1]) != 2000 {
		t.Fatalf("latest peak not emitted: %s", describe(all))
	}
}

// TestTailerFinalPeakWaitsForInterval checks that a stop right after an
// emission still respects one event per second: the final peak waits
// (FR-50, spec scenarios "Burst of turns" and "Agent stops").
func TestTailerFinalPeakWaitsForInterval(t *testing.T) {
	r := newRig(t, func(f *Format) {})
	r.tl.opts.Linger = 10 * time.Millisecond
	path := r.agentPath("a1")
	r.spawn("a1", path)
	appendFile(t, path, lineOf(testLine{ID: "a", In: 10}))
	r.poll(0)
	r.take()
	appendFile(t, path, lineOf(testLine{ID: "b", In: 20}))
	r.observe(event.KindAgentStop, "a1", nil)
	r.poll(50 * time.Millisecond)
	r.poll(50 * time.Millisecond)
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("final peak inside the interval: %s", describe(evs))
	}
	if r.tl.Stats().Tails != 1 {
		t.Fatal("tail released before its final peak was emitted")
	}
	r.poll(time.Second)
	evs := r.take()
	if len(evs) != 1 || peakOf(t, evs[0]) != 20 || r.tl.Stats().Tails != 0 {
		t.Fatalf("want final peak 20 and release, got %s (tails %d)", describe(evs), r.tl.Stats().Tails)
	}
}

// TestTailerCorruptLine is the spec scenario "Corrupt line" (FR-52): the
// line is skipped and metering continues.
func TestTailerCorruptLine(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	appendFile(t, path, lineOf(testLine{ID: "a", In: 10})+`{"id":"torn","in":`+"\n"+"not json\n\n"+lineOf(testLine{ID: "b", In: 30}))
	r.poll(0)
	evs := r.take()
	checkNoZero(t, evs)
	if len(evs) != 1 || peakOf(t, evs[0]) != 30 {
		t.Fatalf("want peak 30 after the corrupt lines, got %s", describe(evs))
	}
	if st := r.tl.Stats(); st.SkippedLines != 2 || st.Tails != 1 {
		t.Fatalf("stats %+v; want 2 skipped, still tailing", st)
	}
}

// TestTailerOrchestrator: the orchestrator's meter starts on session.start
// and skips sidechain records (FR-50); an unknown model gives no window
// field (spec scenario "Unknown model", FR-51); session.end stops every
// tail of the session.
func TestTailerOrchestrator(t *testing.T) {
	r := newRig(t)
	path := r.mainPath()
	r.observe(event.KindSessionStart, event.MainAgentID, map[string]any{"transcript_path": path})
	appendFile(t, path, lineOf(testLine{ID: "a", In: 100})+
		lineOf(testLine{ID: "side", In: 99_999, Side: true})+ // a sub-agent's record in the main file
		lineOf(testLine{ID: "b", Model: "unknown-model", In: 300}))
	r.poll(0)
	evs := r.take()
	if len(evs) != 1 || evs[0].Agent.ID != event.MainAgentID || peakOf(t, evs[0]) != 300 {
		t.Fatalf("main: want peak 300 (sidechain ignored), got %s", describe(evs))
	}
	if u := decodeUsage(t, evs[0]); u.Window != nil {
		t.Fatalf("spec scenario Unknown model: want no window, got %s", evs[0].Payload)
	}
	// session.end stops every tail of the session.
	sub := r.agentPath("a2")
	r.spawn("a2", sub)
	appendFile(t, sub, lineOf(testLine{ID: "s", In: 7, Side: true}))
	r.poll(time.Second)
	r.take()
	r.observe(event.KindSessionEnd, event.MainAgentID, nil)
	r.poll(10 * time.Millisecond)
	r.poll(DefaultLinger)
	if st := r.tl.Stats(); st.Tails != 0 {
		t.Fatalf("session.end left %d tails", st.Tails)
	}
}

func TestTailerRespawnKeepsState(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	appendFile(t, path, lineOf(testLine{ID: "a", In: 50}))
	r.poll(0)
	r.take()
	r.observe(event.KindAgentStop, "a1", nil)
	r.poll(10 * time.Millisecond)
	r.spawn("a1", path) // resumed before the linger ended
	r.poll(2 * DefaultLinger)
	if st := r.tl.Stats(); st.Tails != 1 {
		t.Fatalf("respawned agent released: %+v", st)
	}
	appendFile(t, path, lineOf(testLine{ID: "a", In: 40})+lineOf(testLine{ID: "b", In: 45}))
	r.poll(time.Second)
	evs := r.take()
	if len(evs) != 1 || peakOf(t, evs[0]) != 45 {
		t.Fatalf("want peak 45 (a replaced by its latest record), got %s", describe(evs))
	}
}

func TestTailerTruncatedFile(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	appendFile(t, path, lineOf(testLine{ID: "a", In: 50})+lineOf(testLine{ID: "b", In: 60}))
	r.poll(0)
	r.take()
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	appendFile(t, path, lineOf(testLine{ID: "a", In: 50}))
	r.poll(time.Second)
	if evs := r.take(); len(evs) != 0 {
		t.Fatalf("re-read after truncation must not change the peak: %s", describe(evs))
	}
	appendFile(t, path, lineOf(testLine{ID: "c", In: 70}))
	r.poll(time.Second)
	if evs := r.take(); len(evs) != 1 || peakOf(t, evs[0]) != 70 {
		t.Fatalf("after truncation: %s", describe(evs))
	}
}

// TestTailerLongLines checks the line bounds: a line split across reads is
// joined, a line longer than MaxLine is skipped without being held, and
// one poll reads at most MaxReadPerPoll bytes.
func TestTailerLongLines(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	half := lineOf(testLine{ID: "split", In: 11})
	appendFile(t, path, half[:7])
	r.poll(0)
	appendFile(t, path, half[7:])
	r.poll(time.Second)
	if evs := r.take(); len(evs) != 1 || peakOf(t, evs[0]) != 11 {
		t.Fatalf("split line: %s", describe(evs))
	}

	big := `{"id":"big","in":999999,"pad":"` + strings.Repeat("x", MaxLine) + `"}` + "\n"
	appendFile(t, path, big+lineOf(testLine{ID: "after", In: 22}))
	for range 5 {
		r.poll(time.Second)
	}
	evs := r.take()
	if len(evs) != 1 || peakOf(t, evs[0]) != 22 {
		t.Fatalf("over-long line must be skipped: %s", describe(evs))
	}
	tl := r.tl.tails[key{testSession, "a1"}]
	if tl == nil || len(tl.partial) != 0 || cap(tl.partial) > readChunk {
		t.Fatalf("partial buffer kept after the long line")
	}

	// A long line that is still being written, then ended.
	appendFile(t, path, `{"id":"growing","pad":"`+strings.Repeat("y", MaxLine+10))
	r.poll(time.Second)
	r.poll(time.Second)
	appendFile(t, path, `"}`+"\n"+lineOf(testLine{ID: "end", In: 33}))
	r.poll(time.Second)
	if evs := r.take(); len(evs) != 1 || peakOf(t, evs[0]) != 33 {
		t.Fatalf("after a growing over-long line: %s", describe(evs))
	}
	if st := r.tl.Stats(); st.SkippedLines != 2 {
		t.Fatalf("skipped %d, want 2", st.SkippedLines)
	}
}

func TestTailerReadBudget(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	var sb strings.Builder
	for sb.Len() < 3*MaxReadPerPoll {
		sb.WriteString(lineOf(testLine{ID: "pad", In: 1, Model: strings.Repeat("m", 200)}))
	}
	appendFile(t, path, sb.String()+lineOf(testLine{ID: "last", In: 77}))
	r.poll(0)
	tl := r.tl.tails[key{testSession, "a1"}]
	if tl.offset != MaxReadPerPoll {
		t.Fatalf("one poll read %d bytes, want %d", tl.offset, MaxReadPerPoll)
	}
	for range 4 {
		r.poll(time.Second)
	}
	evs := r.take()
	if len(evs) == 0 || peakOf(t, evs[len(evs)-1]) != 77 {
		t.Fatalf("backlog not read: %s", describe(evs))
	}
}

func TestObserveFilters(t *testing.T) {
	r := newRig(t)
	// The tailer's own output never starts a tail, even naming a path; other
	// events start one only when they name a path (TestAdoptTail).
	r.observe(event.KindUsageTokens, "a1", map[string]any{"transcript_path": r.agentPath("a1")})
	for _, k := range []event.Kind{event.KindToolPre, event.KindNote, "future.kind"} {
		r.observe(k, "a1", map[string]any{"transcript_rejected": true})
		r.observe(k, "a1", map[string]any{"transcript_path": ""})
		r.observe(k, "a1", nil)
	}
	r.tl.Observe(event.Event{Harness: "other", SessionID: testSession, Agent: event.Agent{ID: "a1"}, Kind: event.KindAgentSpawn})
	r.tl.Observe(event.Event{Harness: testHarness, SessionID: testSession, Kind: event.KindAgentSpawn})
	r.tl.Observe(event.Event{Harness: testHarness, Agent: event.Agent{ID: "a1"}, Kind: event.KindAgentSpawn})
	r.poll(0)
	if st := r.tl.Stats(); st.Tails != 0 || len(r.take()) != 0 {
		t.Fatalf("ignored events started a tail: %+v", st)
	}

	for range maxPendingOps + 3 {
		r.observe(event.KindAgentStop, "a1", nil)
	}
	if st := r.tl.Stats(); st.DroppedOps != 3 {
		t.Fatalf("dropped %d, want 3", st.DroppedOps)
	}
	r.poll(0)
}

func TestTranscriptOf(t *testing.T) {
	tests := []struct {
		raw      string
		path     string
		rejected bool
	}{
		{`{"transcript_path":"/a/b.jsonl"}`, "/a/b.jsonl", false},
		{`{"transcript_rejected":true}`, "", true},
		{`{"transcript_rejected":"true"}`, "", false},
		{`{"Transcript_Path":"/a/b.jsonl"}`, "", false}, // exact key
		{`{"transcript_path":7}`, "", false},
		{`[]`, "", false},
		{``, "", false},
	}
	for _, tt := range tests {
		p, rej := transcriptOf([]byte(tt.raw))
		if p != tt.path || rej != tt.rejected {
			t.Errorf("transcriptOf(%s) = %q, %v; want %q, %v", tt.raw, p, rej, tt.path, tt.rejected)
		}
	}
}

// TestRunClosesFiles drives the real ticker: Run polls, emits, and closes
// every file when its context ends.
func TestRunClosesFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "projects")
	path := filepath.Join(root, "p", "s1.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	appendFile(t, path, lineOf(testLine{ID: "a", In: 12}))
	got := make(chan event.Event, 4)
	tl := New(Options{
		Formats: map[string]Format{testHarness: {Root: root, Parse: parseTest}},
		Emit:    func(e event.Event) { got <- e },
		Poll:    5 * time.Millisecond,
	})
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); tl.Run(ctx) }()
	tl.Observe(event.Event{Harness: testHarness, SessionID: "s1", Agent: event.Agent{ID: event.MainAgentID},
		Kind: event.KindSessionStart, Payload: []byte(`{"transcript_path":"` + path + `"}`)})
	select {
	case e := <-got:
		if peakOf(t, e) != 12 {
			t.Fatalf("payload %s", e.Payload)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no usage.tokens from Run")
	}
	cancel()
	wg.Wait()
	if st := tl.Stats(); st.Tails != 0 {
		t.Fatalf("Run left %d tails open", st.Tails)
	}
}

// TestPollRecoversPanic: a parser that panics costs one poll, never the
// pipeline (fail open).
func TestPollRecoversPanic(t *testing.T) {
	r := newRig(t, func(f *Format) {
		f.Parse = func(b []byte) (Record, bool) {
			if strings.Contains(string(b), "boom") {
				panic("parser bug")
			}
			return parseTest(b)
		}
	})
	path := r.agentPath("a1")
	r.spawn("a1", path)
	appendFile(t, path, `{"id":"boom"}`+"\n")
	r.tl.safePoll()
	appendFile(t, path, lineOf(testLine{ID: "ok", In: 9}))
	r.now = r.now.Add(time.Second)
	r.tl.safePoll()
	if evs := r.take(); len(evs) != 1 || peakOf(t, evs[0]) != 9 {
		t.Fatalf("after a recovered panic: %s", describe(evs))
	}
}

// BenchmarkPollIdle50 measures one poll over 50 tailed agents whose files
// did not grow (NFR-02: stat only).
func BenchmarkPollIdle50(b *testing.B) {
	root := filepath.Join(b.TempDir(), "projects")
	dir := filepath.Join(root, "p", "s1", "subagents")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		b.Fatal(err)
	}
	tl := New(Options{Formats: map[string]Format{testHarness: {Root: root, Parse: parseTest}}})
	defer tl.closeAll()
	for i := range 50 {
		id := fmt.Sprintf("a%03d", i)
		path := filepath.Join(dir, "agent-"+id+".jsonl")
		if err := os.WriteFile(path, []byte(lineOf(testLine{ID: "m", In: 5})), 0o600); err != nil {
			b.Fatal(err)
		}
		tl.Observe(event.Event{Harness: testHarness, SessionID: "s1", Agent: event.Agent{ID: id},
			Kind: event.KindAgentSpawn, Payload: []byte(`{"transcript_path":"` + path + `"}`)})
	}
	tl.poll()
	if tl.Stats().Tails != 50 {
		b.Fatalf("tails %d", tl.Stats().Tails)
	}
	b.ResetTimer()
	for range b.N {
		tl.poll()
	}
}

// TestTailerStopWithoutSpawn is the accepted limitation "server started
// mid-session" (ARCHITECTURE §7.3, design.md): an agent.stop for an agent
// whose agent.spawn was never seen still reads its transcript to the end,
// emits the final peak with its window, and releases the tail (FR-50).
func TestTailerStopWithoutSpawn(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	appendFile(t, path, lineOf(testLine{ID: "a", Model: "claude-opus-4-5", In: 10})+lineOf(testLine{ID: "b", In: 70}))
	r.observe(event.KindAgentStop, "a1", map[string]any{"transcript_path": path})
	r.poll(0)
	if st := r.tl.Stats(); st.Tails != 1 {
		t.Fatalf("agent.stop with a path started no tail: %+v", st)
	}
	r.poll(DefaultLinger)
	evs := r.take()
	checkNoZero(t, evs)
	if len(evs) != 1 || peakOf(t, evs[0]) != 70 {
		t.Fatalf("want one final peak 70, got %s", describe(evs))
	}
	if u := decodeUsage(t, evs[0]); u.Window == nil || *u.Window != 200_000 {
		t.Fatalf("payload %s; want window 200000", evs[0].Payload)
	}
	if st := r.tl.Stats(); st.Tails != 0 {
		t.Fatalf("not released after the final peak: %+v", st)
	}
}

// TestTailerOverLongLineNotHeld pins the memory bound of the package doc
// (NFR-02, "lines longer than MaxLine are skipped"): while a line longer
// than MaxLine is still being written, none of it is held, and once it ends
// the next line is counted.
func TestTailerOverLongLineNotHeld(t *testing.T) {
	r := newRig(t)
	path := r.agentPath("a1")
	r.spawn("a1", path)
	head := `{"id":"huge","in":999999,"pad":"` + strings.Repeat("x", MaxLine+MaxReadPerPoll)
	appendFile(t, path, head)
	for range 4 { // MaxReadPerPoll bytes per poll: the line so far is read
		r.poll(time.Second)
	}
	tl := r.tl.tails[key{testSession, "a1"}]
	if tl == nil || tl.offset != int64(len(head)) {
		t.Fatalf("tail not caught up with the unfinished line: %+v", tl)
	}
	if !tl.skipping || len(tl.partial) != 0 || cap(tl.partial) > readChunk {
		t.Fatalf("unfinished over-long line held: skipping %v, partial len %d cap %d", tl.skipping, len(tl.partial), cap(tl.partial))
	}
	appendFile(t, path, `"}`+"\n"+lineOf(testLine{ID: "next", In: 44}))
	r.poll(time.Second)
	evs := r.take()
	if len(evs) != 1 || peakOf(t, evs[0]) != 44 {
		t.Fatalf("after the over-long line: %s", describe(evs))
	}
	if st := r.tl.Stats(); st.SkippedLines != 1 {
		t.Fatalf("skipped %d lines, want 1", st.SkippedLines)
	}
}

// TestStopTakesPathAgain (ARCHITECTURE §7.3, QA stage 5 F2): an agent
// refused at spawn only because the spawn named no path or MaxTails tails
// were open is read from the path its agent.stop names. Its unavailable
// event is not repeated; the final reading follows it. A path refused as
// unsafe is not tried again (loop round 1, D1).
func TestStopTakesPathAgain(t *testing.T) {
	stopWith := func(r *rig, path string) []event.Event {
		appendFile(t, path, lineOf(testLine{ID: "a", In: 10})+lineOf(testLine{ID: "b", In: 70}))
		r.observe(event.KindAgentStop, "a1", map[string]any{"transcript_path": path})
		r.poll(DefaultPoll)
		r.poll(DefaultLinger)
		var out []event.Event
		for _, e := range r.take() {
			if e.SessionID == testSession && e.Agent.ID == "a1" {
				out = append(out, e)
			}
		}
		return out
	}
	wantReadAfter := func(t *testing.T, evs []event.Event, reason string) {
		t.Helper()
		checkNoZero(t, evs)
		if len(evs) != 2 || !decodeUsage(t, evs[0]).Unavailable || *decodeUsage(t, evs[0]).Reason != reason ||
			decodeUsage(t, evs[1]).Unavailable || peakOf(t, evs[1]) != 70 {
			t.Fatalf("want %s then the final peak 70:%s", reason, describe(evs))
		}
	}
	t.Run("no path at spawn", func(t *testing.T) {
		r := newRig(t)
		r.spawn("a1", "")
		r.poll(0)
		wantReadAfter(t, stopWith(r, r.agentPath("a1")), ReasonNoPath)
		if st := r.tl.Stats(); st.Tails != 0 {
			t.Fatalf("not released: %+v", st)
		}
	})
	t.Run("tail limit at spawn", func(t *testing.T) {
		r := newRig(t)
		for i := range MaxTails {
			id := agentID(i)
			r.tl.Observe(event.Event{Harness: testHarness, SessionID: "s2", Agent: event.Agent{ID: id},
				Kind: event.KindAgentSpawn, Payload: []byte(`{"transcript_path":"` + r.agentPath(id) + `"}`)})
		}
		r.spawn("a1", r.agentPath("a1"))
		r.poll(0)
		r.tl.Observe(event.Event{Harness: testHarness, SessionID: "s2", Agent: event.Agent{ID: event.MainAgentID},
			Kind: event.KindSessionEnd})
		r.poll(DefaultPoll)
		r.poll(DefaultLinger) // the s2 tails are released (missing), freeing room
		if st := r.tl.Stats(); st.Tails != 0 {
			t.Fatalf("setup: %+v", st)
		}
		wantReadAfter(t, stopWith(r, r.agentPath("a1")), ReasonLimit)
	})
	t.Run("unsafe path at spawn", func(t *testing.T) {
		r := newRig(t)
		outside := filepath.Join(t.TempDir(), "x.jsonl")
		r.spawn("a1", outside)
		r.poll(0)
		evs := stopWith(r, r.agentPath("a1"))
		if len(evs) != 1 || *decodeUsage(t, evs[0]).Reason != ReasonUnsafe {
			t.Fatalf("want one unsafe_path event:%s", describe(evs))
		}
		if st := r.tl.Stats(); st.Tails != 0 {
			t.Fatalf("a tail was started for an agent refused as unsafe: %+v", st)
		}
	})
}

// TestStopPathReplacesSpawnPath (QA stage 5 F3): when agent.stop names a
// transcript other than the one being read, and that path passes
// confinement, the tail reads it from its start; the peak carries over. A
// path agent.stop names that confinement refuses is ignored and the current
// file is kept.
func TestStopPathReplacesSpawnPath(t *testing.T) {
	t.Run("different path under the root", func(t *testing.T) {
		r := newRig(t)
		p1 := r.agentPath("a1")
		p2 := filepath.Join(r.root, "proj", testSession, "subagents", "agent-a1-final.jsonl")
		appendFile(t, p1, lineOf(testLine{ID: "a", In: 10}))
		r.spawn("a1", p1)
		r.poll(0)
		if evs := r.take(); len(evs) != 1 || peakOf(t, evs[0]) != 10 {
			t.Fatalf("first reading:%s", describe(evs))
		}
		appendFile(t, p2, lineOf(testLine{ID: "a", In: 10})+lineOf(testLine{ID: "b", In: 70}))
		r.observe(event.KindAgentStop, "a1", map[string]any{"transcript_path": p2})
		r.poll(DefaultPoll)
		r.poll(DefaultLinger)
		evs := r.take()
		checkNoZero(t, evs)
		if len(evs) != 1 || peakOf(t, evs[0]) != 70 {
			t.Fatalf("want the final peak 70 from the path agent.stop names:%s", describe(evs))
		}
		if st := r.tl.Stats(); st.Tails != 0 {
			t.Fatalf("not released: %+v", st)
		}
	})
	t.Run("spawn path missing, stop path present", func(t *testing.T) {
		r := newRig(t)
		r.spawn("a1", r.agentPath("a1"))
		r.poll(0)
		p2 := filepath.Join(r.root, "proj", testSession, "subagents", "agent-a1-final.jsonl")
		appendFile(t, p2, lineOf(testLine{ID: "b", In: 70}))
		r.observe(event.KindAgentStop, "a1", map[string]any{"transcript_path": p2})
		r.poll(DefaultPoll)
		r.poll(DefaultLinger)
		if evs := r.take(); len(evs) != 1 || decodeUsage(t, evs[0]).Unavailable || peakOf(t, evs[0]) != 70 {
			t.Fatalf("want the peak 70, not missing:%s", describe(evs))
		}
	})
	t.Run("stop path outside the root is ignored", func(t *testing.T) {
		r := newRig(t)
		p1 := r.agentPath("a1")
		outside := filepath.Join(t.TempDir(), "x.jsonl")
		appendFile(t, outside, lineOf(testLine{ID: "x", In: 999}))
		appendFile(t, p1, lineOf(testLine{ID: "a", In: 10}))
		r.spawn("a1", p1)
		r.poll(0)
		appendFile(t, p1, lineOf(testLine{ID: "b", In: 70}))
		r.observe(event.KindAgentStop, "a1", map[string]any{"transcript_path": outside})
		r.poll(DefaultLinger)
		evs := r.take()
		checkNoZero(t, evs)
		if len(evs) != 2 || peakOf(t, evs[1]) != 70 {
			t.Fatalf("want 10 then 70 from the spawn path:%s", describe(evs))
		}
	})
}
