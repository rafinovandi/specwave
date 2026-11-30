package correlate

import (
	"encoding/json"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// maxText is a text of the adapter's largest captured size (64 KiB encoded).
var maxText = strings.Repeat("x", 64<<10-2)

// lean feeds events to a Correlator without keeping them, so a heap
// measurement sees only what the correlator holds.
type lean struct {
	c   *Correlator
	gen *event.Generator
	now time.Time
}

func newLean() *lean {
	l := &lean{now: t0}
	l.gen = event.NewGenerator(func() time.Time { return l.now }, &counter{})
	l.c = New(Options{NewID: l.gen.New})
	return l
}

func (l *lean) feed(kind event.Kind, agent, typ string, p map[string]any) {
	data, err := json.Marshal(p)
	if err != nil {
		panic(err)
	}
	l.now = l.now.Add(time.Millisecond)
	l.c.Enrich(event.Event{
		ID: l.gen.New(), TS: l.now, Harness: "claude-code", SessionID: "s1",
		Agent: event.Agent{ID: agent, Type: typ}, Kind: kind, Payload: data,
	})
}

// heldBytes sums the text bytes reachable from the correlator's records.
func heldBytes(c *Correlator) int {
	n := 0
	seen := map[*call]bool{}
	addCall := func(cl *call) {
		if cl != nil && !seen[cl] {
			seen[cl] = true
			n += len(cl.brief.text)
		}
	}
	for _, cl := range c.intents {
		addCall(cl)
	}
	for _, e := range c.calls.m {
		addCall(e.v)
	}
	for _, e := range c.agents.m {
		n += len(e.v.stop.text)
		addCall(e.v.call)
	}
	return n
}

func heapInUse() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// NFR-02 (stage 3 finding F1): a finished run keeps no text. Runs with a
// 64 KiB brief and a 64 KiB final message, foreground and background, leave
// nothing charged; the heap held after them is their small link records,
// not the 128 KiB per run the texts would take (39 MB here before the fix).
func TestFinishedRunsHoldNoText_NFR02(t *testing.T) {
	const runs = 300
	before := heapInUse()
	l := newLean()
	for i := 0; i < runs; i++ {
		call, agent := fmt.Sprintf("c%04d", i), fmt.Sprintf("a%04d", i)
		// Runs 31 s apart: no brief is checked as a relay of an earlier
		// report, which keeps the test fast; reports age out of the window.
		l.now = l.now.Add(RelayWindow + time.Second)
		pre := map[string]any{"tool": "Agent", "call_id": call, "child_type": "worker",
			"prompt": maxText, "prompt_hash": fmt.Sprintf("%064x", i), "prompt_len": len(maxText)}
		if i%2 == 1 {
			pre["background"] = true
		}
		l.feed(event.KindToolPre, "main", "", pre)
		l.feed(event.KindAgentSpawn, agent, "worker", map[string]any{})
		l.feed(event.KindAgentStop, agent, "worker", map[string]any{"exit": "done", "text": maxText})
		if i%2 == 0 {
			l.feed(event.KindToolPost, "main", "", map[string]any{"tool": "Agent", "call_id": call,
				"child_id": agent, "status": "completed"})
			continue
		}
		l.feed(event.KindToolPost, "main", "", map[string]any{"tool": "Agent", "call_id": call,
			"child_id": agent, "status": statusAsyncLaunched})
		l.feed(event.KindNote, "main", "", map[string]any{"type": "task_notification", "call_id": call,
			"child_id": agent, "status": "completed", "text": maxText})
	}
	if n := heldBytes(l.c); n != 0 {
		t.Errorf("%d text bytes held after %d finished runs, want 0", n, runs)
	}
	if l.c.texts.used != 0 || l.c.texts.live != 0 {
		t.Errorf("budget charged %d bytes for %d texts, want 0", l.c.texts.used, l.c.texts.live)
	}
	if l.c.agents.len() != runs || len(l.c.intents) != 0 {
		t.Fatalf("%d agents, %d intents", l.c.agents.len(), len(l.c.intents))
	}
	after := heapInUse()
	runtime.KeepAlive(l)
	held := int64(after) - int64(before)
	// Records of 300 runs and the few reports still in the relay window.
	const limit = 8 << 20
	t.Logf("heap held after %d finished runs: %.1f MB (texts alone would be %.1f MB)",
		runs, float64(held)/1e6, float64(runs*2*len(maxText))/1e6)
	if held > limit {
		t.Errorf("heap held %d bytes after %d finished runs, want at most %d", held, runs, limit)
	}
}

// NFR-02: text still waiting for its message (briefs of calls with no
// agent or result yet) is capped by MaxHeldText, whatever the number of
// calls.
func TestWaitingTextBounded_NFR02(t *testing.T) {
	const calls = 400 // 25 MB of briefs, over three times the cap
	before := heapInUse()
	l := newLean()
	for i := 0; i < calls; i++ {
		l.feed(event.KindToolPre, "main", "", map[string]any{"tool": "Agent", "call_id": fmt.Sprintf("c%04d", i),
			"child_type": "worker", "prompt": maxText, "prompt_hash": fmt.Sprintf("%064x", i)})
	}
	if n := heldBytes(l.c); n > MaxHeldText {
		t.Errorf("%d text bytes held, want at most %d", n, MaxHeldText)
	}
	if l.c.texts.used > MaxHeldText {
		t.Errorf("budget used %d, cap %d", l.c.texts.used, MaxHeldText)
	}
	after := heapInUse()
	runtime.KeepAlive(l)
	held := int64(after) - int64(before)
	t.Logf("heap held with %d waiting 64 KiB briefs: %.1f MB", calls, float64(held)/1e6)
	if limit := int64(MaxHeldText + 8<<20); held > limit {
		t.Errorf("heap held %d bytes, want at most %d", held, limit)
	}
}

// Past the budget the oldest waiting text is dropped; its message says so
// with text_truncated and text_len, and newer texts arrive whole.
func TestWaitingTextOldestCut(t *testing.T) {
	r := newRig(t)
	text := func(i int) string { return fmt.Sprintf("%d%s", i, strings.Repeat("b", 999)) }
	r.c.texts.max = 4 * (1000 + heldOverhead)
	for i := 0; i < 6; i++ {
		r.pre("main", fmt.Sprintf("c%d", i), "worker", text(i))
	}
	for i := 0; i < 6; i++ {
		r.spawn(fmt.Sprintf("a%d:worker", i))
	}
	for i, e := range r.all {
		if e.Kind != event.KindMsgBrief {
			continue
		}
		p := payloadOf(t, e)
		n := int(p["call_id"].(string)[1] - '0')
		if n < 2 {
			if p["text"] != nil || p["text_truncated"] != true || p["text_len"] != float64(1000) {
				t.Errorf("event %d: brief %d not cut: %v", i, n, p)
			}
			continue
		}
		if p["text"] != text(n) || p["text_truncated"] != nil {
			t.Errorf("event %d: brief %d cut: %v", i, n, p)
		}
	}
	// A cut keeps the adapter's own length and hash.
	c := content{text: "abc", hash: "h", length: 9, hasLength: true}
	cutText(&c)
	if c != (content{hash: "h", length: 9, hasLength: true, truncated: true}) {
		t.Errorf("cut %+v", c)
	}

	// A stop text pushed out reports as cut.
	r2 := newRig(t)
	r2.c.texts.max = 2 * (1000 + heldOverhead)
	r2.pre("main", "c1", "worker", "go")
	r2.spawn("a1:worker")
	r2.stop("a1:worker", text(1))
	r2.pre("main", "c2", "worker", text(2))
	r2.pre("main", "c3", "worker", text(3))
	out := r2.post("main", "c1", "a1", "completed")
	if p := payloadOf(t, out[1]); out[1].Kind != event.KindMsgReport || p["text"] != nil || p["text_truncated"] != true {
		t.Errorf("report of a cut stop text: %s %v", out[1].Kind, p)
	}
}

// The budget itself: charges, releases, a text over the whole cap, and
// compaction of stale queue entries.
func TestTextBudget(t *testing.T) {
	b := textBudget{max: 3 * (10 + heldOverhead)}
	cs := make([]content, 40)
	for i := range cs {
		cs[i].text = strings.Repeat("t", 10)
		b.hold(&cs[i])
		if i%2 == 0 {
			b.release(&cs[i])
		}
	}
	kept := 0
	for i := range cs {
		if cs[i].text != "" {
			kept++
		}
	}
	if kept != 3 || b.live != 3 || b.used != 3*(10+heldOverhead) {
		t.Errorf("kept %d, live %d, used %d", kept, b.live, b.used)
	}
	if len(b.q) > 2*b.live+16 {
		t.Errorf("queue not compacted: %d entries for %d live", len(b.q), b.live)
	}
	b.hold(&cs[39]) // already charged: no change
	if b.live != 3 {
		t.Errorf("double hold: live %d", b.live)
	}
	big := content{text: strings.Repeat("x", b.max)}
	b.hold(&big)
	if big.text != "" || !big.truncated || big.length != int64(b.max) || b.live != 3 {
		t.Errorf("over-cap text %+v, live %d", big, b.live)
	}
	var empty content
	b.hold(&empty)
	b.release(&empty)
	if b.live != 3 {
		t.Errorf("empty text charged: live %d", b.live)
	}

	// Texts released behind live ones leave stale entries that no
	// eviction pops; compaction keeps the queue O(live).
	b2 := textBudget{max: 4 * (10 + heldOverhead)}
	keep := make([]content, 3)
	for i := range keep {
		keep[i].text = "kept"
		b2.hold(&keep[i])
	}
	for i := 0; i < 200; i++ {
		c := content{text: "short-lived"}
		b2.hold(&c)
		b2.release(&c)
	}
	if b2.live != 3 || len(b2.q) > 2*b2.live+16 {
		t.Errorf("live %d, queue %d entries", b2.live, len(b2.q))
	}
	for i := range keep {
		if keep[i].text != "kept" {
			t.Errorf("live text %d dropped", i)
		}
	}
}

// Briefs of intents nothing can reach any more are dropped: an expired or
// pushed-out call with no call id, and an intent replaced by a repeated
// call id. An expired call with an id keeps its brief for its result.
func TestUnreachableBriefsDropped(t *testing.T) {
	r := newRig(t)
	r.feed(event.KindToolPre, "main", map[string]any{"tool": "Agent", "child_type": "t", "prompt": "no id"})
	r.pre("main", "dup", "t", "replaced")
	r.pre("main", "dup", "t", "replacement")
	r.pre("main", "kept", "t", "has an id")
	if got := heldBytes(r.c); got != len("no id")+len("replacement")+len("has an id") {
		t.Errorf("held %d bytes before expiry", got)
	}
	if r.c.texts.live != 3 {
		t.Errorf("%d texts charged, want 3", r.c.texts.live)
	}
	r.at(IntentTTL + time.Second)
	r.spawn("x1:other")
	if got, want := heldBytes(r.c), len("replacement")+len("has an id"); got != want || r.c.texts.live != 2 {
		t.Errorf("after expiry held %d bytes in %d texts, want %d in 2", got, r.c.texts.live, want)
	}
	out := r.post("main", "kept", "k1", "completed")
	if p := payloadOf(t, out[1]); out[1].Kind != event.KindMsgReport || p["call_id"] != "kept" {
		t.Errorf("result of an expired call: %s %v", out[1].Kind, p)
	}

	// MaxIntents pushes out an id-less call: its brief goes too.
	r2 := newRig(t)
	for i := 0; i <= MaxIntents; i++ {
		r2.feed(event.KindToolPre, "main", map[string]any{"tool": "Agent", "child_type": "t", "prompt": "p"})
	}
	if r2.c.texts.live != MaxIntents || heldBytes(r2.c) != MaxIntents {
		t.Errorf("over the intent cap: %d texts charged, %d bytes held", r2.c.texts.live, heldBytes(r2.c))
	}
}

// FR-31: a call that has already reported never goes back among the
// pending intents, so a later agent cannot take it (or its brief) by type
// order. Here r1's run ends, r1 is resumed by call c-b, and c-b's result
// relinks r1 to c-b.
func TestReportedCallNotRepended(t *testing.T) {
	r := newRig(t)
	r.pre("main", "c-a", "reviewer", "first")
	r.spawn("r1:reviewer")
	r.stop("r1:reviewer", "ok")
	r.post("main", "c-a", "r1", "completed")
	r.pre("main", "c-b", "reviewer", "continue")
	r.spawn("r1:reviewer") // resume, not paired: no call id on the start
	r.stop("r1:reviewer", "ok again")
	r.post("main", "c-b", "r1", "completed")
	if len(r.c.intents) != 0 {
		t.Fatalf("reported call back among the intents: %d", len(r.c.intents))
	}
	r.pre("main", "c-c", "reviewer", "new")
	out := r.spawn("r2:reviewer")
	if m := msgOf(t, out[1]); m.CallID != "c-c" || m.Text != "new" {
		t.Errorf("new agent briefed %+v, want call c-c", m)
	}
	var got []msg
	for _, m := range r.messages() {
		if m.To == "main" {
			got = append(got, m)
		}
	}
	want := []msg{
		{Kind: "msg.report", From: "r1", To: "main", Text: "ok", CallID: "c-a"},
		{Kind: "msg.report", From: "r1", To: "main", Text: "ok again", CallID: "c-b"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reports\n got %+v\nwant %+v", got, want)
	}
}
