package correlate

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// FR-31, R2: a spawn call is a pending intent until a sub-agent matches it;
// after 60 s it is dropped with a note.
func TestIntentExpiry(t *testing.T) {
	r := newRig(t)
	if out := r.pre("main", "c1", "backend", "do it"); len(out) != 1 {
		t.Fatalf("tool.pre derived %v, want nothing", kinds(out))
	}
	if n := len(r.c.intents); n != 1 {
		t.Fatalf("%d pending intents, want 1", n)
	}
	r.at(IntentTTL)
	if out := r.feed(event.KindToolPre, "main", map[string]any{"tool": "Bash", "call_id": "b1"}); len(out) != 1 {
		t.Fatalf("at exactly 60 s derived %v, want nothing", kinds(out))
	}
	r.at(IntentTTL + time.Millisecond)
	out := r.feed(event.KindToolPost, "main", map[string]any{"tool": "Bash", "call_id": "b1"})
	if got := kinds(out); !reflect.DeepEqual(got, []string{"tool.post", "note"}) {
		t.Fatalf("after 60 s got %v, want tool.post then note", got)
	}
	n := out[1]
	p := payloadOf(t, n)
	if p["type"] != NoteSpawnUnmatched || p["call_id"] != "c1" || p["child_type"] != "backend" {
		t.Errorf("note payload %v", p)
	}
	if n.Agent.ID != "main" || n.RawRef != DerivedRefPrefix+out[0].ID || !n.TS.Equal(out[0].TS) {
		t.Errorf("note envelope agent %q raw_ref %q ts %v", n.Agent.ID, n.RawRef, n.TS)
	}
	if len(r.c.intents) != 0 {
		t.Errorf("expired intent still pending")
	}
	// A sub-agent of that type starting later is unmatched.
	r.spawn("a1:backend")
	wantParent(t, r.all, "a1", "main", event.ParentUnknown)
	if m := r.messages(); len(m) != 0 {
		t.Errorf("messages %v, want none", m)
	}
}

// FR-31: non-spawn tools and tool events with no agent record nothing.
func TestOnlySpawnCallsAreIntents(t *testing.T) {
	r := newRig(t)
	r.feed(event.KindToolPre, "main", map[string]any{"tool": "Bash", "call_id": "b1", "summary": "ls"})
	r.feed(event.KindToolPre, "main", map[string]any{"tool": "Agent"})
	r.feed(event.KindToolPre, "main", map[string]any{"tool": "Mystery", "child_type": "x"})
	r.feed(event.KindToolPre, "main", map[string]any{"tool": "Task", "call_id": "t1"})
	if n := len(r.c.intents); n != 3 {
		t.Errorf("%d intents, want 3 (Agent, child_type, Task)", n)
	}
	c := New(Options{SpawnTools: []string{"Spawn"}})
	e := event.Event{ID: event.NewID(), TS: t0, Harness: "h", SessionID: "s", Agent: event.Agent{ID: "main"},
		Kind: event.KindToolPre, Payload: json.RawMessage(`{"tool":"Agent"}`)}
	c.Enrich(e)
	e.Payload = json.RawMessage(`{"tool":"Spawn"}`)
	c.Enrich(e)
	e.Payload = json.RawMessage(`not json`)
	c.Enrich(e)
	if len(c.intents) != 1 {
		t.Errorf("custom spawn tools: %d intents, want 1", len(c.intents))
	}
}

// FR-31 match preference: call id, then prompt hash, then oldest of the
// type, then oldest untyped, else main/unknown.
func TestMatchRules(t *testing.T) {
	type step func(r *rig)
	cases := []struct {
		name   string
		steps  []step
		spawn  string         // agent id:type
		extra  map[string]any // spawn payload
		parent string
		source string
		brief  string // brief text, "" for no brief
	}{
		{
			name:   "single spawn",
			steps:  []step{func(r *rig) { r.pre("main", "c1", "backend", "build it") }},
			spawn:  "a1:backend",
			parent: "main", source: event.ParentInferred, brief: "build it",
		},
		{
			name: "call id wins over age and type",
			steps: []step{
				func(r *rig) { r.pre("main", "c1", "backend", "first") },
				func(r *rig) { r.pre("x1", "c2", "other", "second") },
			},
			spawn: "a1:backend", extra: map[string]any{"call_id": "c2"},
			parent: "x1", source: event.ParentExplicit, brief: "second",
		},
		{
			name: "prompt hash wins over age",
			steps: []step{
				func(r *rig) { r.pre("main", "c1", "backend", "alpha task") },
				func(r *rig) { r.pre("x1", "c2", "backend", "beta task!") },
			},
			spawn: "a1:backend", extra: map[string]any{"prompt_hash": hashOf("beta task!")},
			parent: "x1", source: event.ParentInferred, brief: "beta task!",
		},
		{
			name: "prompt hash of another type falls back to type order",
			steps: []step{
				func(r *rig) { r.pre("main", "c1", "backend", "alpha task") },
				func(r *rig) { r.pre("x1", "c2", "other", "beta task!") },
			},
			spawn: "a1:backend", extra: map[string]any{"prompt_hash": hashOf("beta task!")},
			parent: "main", source: event.ParentInferred, brief: "alpha task",
		},
		{
			name: "oldest of the type",
			steps: []step{
				func(r *rig) { r.pre("main", "c1", "frontend", "f") },
				func(r *rig) { r.pre("x1", "c2", "backend", "b1") },
				func(r *rig) { r.pre("main", "c3", "backend", "b2") },
			},
			spawn:  "a1:backend",
			parent: "x1", source: event.ParentInferred, brief: "b1",
		},
		{
			name: "typed intent before untyped",
			steps: []step{
				func(r *rig) { r.pre("x1", "c1", "", "untyped") },
				func(r *rig) { r.pre("main", "c2", "backend", "typed") },
			},
			spawn:  "a1:backend",
			parent: "main", source: event.ParentInferred, brief: "typed",
		},
		{
			name:   "untyped intent as last resort",
			steps:  []step{func(r *rig) { r.pre("x1", "c1", "", "untyped") }},
			spawn:  "a1:general-purpose",
			parent: "x1", source: event.ParentInferred, brief: "untyped",
		},
		{
			name:   "no pending call of its type",
			steps:  []step{func(r *rig) { r.pre("main", "c1", "frontend", "f") }},
			spawn:  "a1:backend",
			parent: "main", source: event.ParentUnknown,
		},
		{
			name:   "no pending call at all",
			spawn:  "a1:backend",
			parent: "main", source: event.ParentUnknown,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			for i, s := range tc.steps {
				r.at(time.Duration(i) * time.Second)
				s(r)
			}
			p := map[string]any{}
			for k, v := range tc.extra {
				p[k] = v
			}
			out := r.feed(event.KindAgentSpawn, tc.spawn, p)
			id, _, _ := strings.Cut(tc.spawn, ":")
			if got := out[0].Agent; got.ParentID != tc.parent || got.ParentSource != tc.source {
				t.Errorf("agent.spawn parent %q (%s), want %q (%s)", got.ParentID, got.ParentSource, tc.parent, tc.source)
			}
			d := derived(out)
			if tc.brief == "" {
				if len(d) != 0 {
					t.Fatalf("derived %v, want nothing", kinds(d))
				}
				return
			}
			if len(d) != 1 {
				t.Fatalf("derived %v, want one brief", kinds(d))
			}
			m := msgOf(t, d[0])
			if m.Kind != "msg.brief" || m.From != tc.parent || m.To != id || m.Text != tc.brief {
				t.Errorf("brief %+v", m)
			}
			if a := d[0].Agent; a.ID != id || a.ParentID != tc.parent || a.ParentSource != tc.source {
				t.Errorf("brief envelope agent %+v", a)
			}
		})
	}
}

// FR-31: an agent.spawn that already names its parent (explicit from the
// adapter) is not inferred; only that parent's call is paired for the brief.
func TestAdapterParentIsKept(t *testing.T) {
	r := newRig(t)
	r.pre("main", "c1", "backend", "for main")
	r.pre("x1", "c2", "backend", "for x1")
	e := event.Event{ID: r.gen.New(), TS: t0, Harness: "claude-code", SessionID: "s1",
		Agent: event.Agent{ID: "a1", Type: "backend", ParentID: "x1"}, Kind: event.KindAgentSpawn}
	out := r.c.Enrich(e)
	if a := out[0].Agent; a.ParentID != "x1" || a.ParentSource != event.ParentExplicit {
		t.Errorf("parent %+v", a)
	}
	if m := msgOf(t, out[1]); m.From != "x1" || m.Text != "for x1" {
		t.Errorf("brief %+v", m)
	}
	if len(r.c.intents) != 1 || r.c.intents[0].parent != "main" {
		t.Errorf("main's intent should stay pending")
	}
}

// FR-31 scenario "Six-way parallel fan-out": every sub-agent is attached to
// main and each spawn call is matched exactly once, with interleaved starts.
func TestSixWayFanOutInterleaved(t *testing.T) {
	r := newRig(t)
	types := []string{"backend", "frontend", "backend", "qa", "frontend", "backend"}
	for i, typ := range types {
		r.at(time.Duration(i) * 10 * time.Millisecond)
		r.pre("main", callID(i), typ, "brief "+callID(i))
	}
	starts := []int{3, 1, 0, 5, 4, 2} // interleaved, not call order
	for j, i := range starts {
		r.at(time.Second + time.Duration(j)*7*time.Millisecond)
		r.spawn(agentID(i) + ":" + types[i])
	}
	if len(r.c.intents) != 0 {
		t.Fatalf("%d intents left, want every call matched", len(r.c.intents))
	}
	seen := map[string]int{}
	for _, m := range r.messages() {
		if m.Kind != "msg.brief" || m.From != "main" {
			t.Errorf("message %+v", m)
		}
		seen[m.CallID]++
	}
	for i := range types {
		wantParent(t, r.all, agentID(i), "main", event.ParentInferred)
		if seen[callID(i)] != 1 {
			t.Errorf("call %s matched %d times", callID(i), seen[callID(i)])
		}
	}
	// The results link each agent explicitly.
	for j, i := range starts {
		r.at(5*time.Second + time.Duration(j)*time.Millisecond)
		r.stop(agentID(i)+":"+types[i], "report "+agentID(i))
	}
	for i := range types {
		r.post("main", callID(i), agentID(i), "completed")
		wantParent(t, r.all, agentID(i), "main", event.ParentExplicit)
	}
}

func callID(i int) string  { return "toolu_" + string(rune('a'+i)) }
func agentID(i int) string { return "a00" + string(rune('a'+i)) }

// FR-31 scenario "Nested spawn": B's parent is A.
func TestNestedSpawn(t *testing.T) {
	r := newRig(t)
	r.pre("main", "c1", "lead", "lead the work")
	r.spawn("A:lead")
	r.at(time.Second)
	r.pre("A:lead", "c2", "worker", "do a part")
	r.spawn("B:worker")
	wantParent(t, r.all, "A", "main", event.ParentInferred)
	wantParent(t, r.all, "B", "A", event.ParentInferred)
	m := r.messages()
	if len(m) != 2 || m[1].From != "A" || m[1].To != "B" || m[1].Text != "do a part" {
		t.Errorf("messages %+v", m)
	}
}

// FR-31, R2: a same-type intent from another parent can win by age; the
// spawn call's result corrects the parent explicitly.
func TestExplicitCorrection(t *testing.T) {
	r := newRig(t)
	r.bgPre("main", "c1", "lead", "lead")
	r.spawn("A:lead")
	r.post("main", "c1", "A", "async_launched")
	r.at(time.Second)
	r.pre("main", "c2", "worker", "main's worker")
	r.pre("A:lead", "c3", "worker", "A's worker")
	r.spawn("B:worker") // really A's (c3), but c2 is older
	wantParent(t, r.all, "B", "main", event.ParentInferred)
	r.spawn("E:worker")
	wantParent(t, r.all, "E", "A", event.ParentInferred)
	r.stop("B:worker", "B done")
	out := r.post("A:lead", "c3", "B", "completed")
	wantParent(t, r.all, "B", "A", event.ParentExplicit)
	m := msgOf(t, out[1])
	if m.Kind != "msg.report" || m.From != "B" || m.To != "A" || m.Text != "B done" || m.CallID != "c3" {
		t.Errorf("report %+v", m)
	}
	r.stop("E:worker", "E done")
	r.post("main", "c2", "E", "completed")
	wantParent(t, r.all, "E", "main", event.ParentExplicit)
}

// FR-40 scenario "Brief then report", and "Spawn failure".
func TestBriefReportError(t *testing.T) {
	r := newRig(t)
	r.pre("main", "c1", "backend", "build")
	r.spawn("a1:backend")
	r.stop("a1:backend", "built")
	out := r.post("main", "c1", "a1", "completed")
	if got := kinds(out); !reflect.DeepEqual(got, []string{"tool.post", "msg.report"}) {
		t.Fatalf("got %v", got)
	}
	want := []msg{
		{Kind: "msg.brief", From: "main", To: "a1", Text: "build", CallID: "c1"},
		{Kind: "msg.report", From: "a1", To: "main", Text: "built", CallID: "c1"},
	}
	if got := r.messages(); !reflect.DeepEqual(got, want) {
		t.Errorf("messages\n got %+v\nwant %+v", got, want)
	}
	if _, ok := r.c.calls.get("c1"); ok {
		t.Errorf("finished foreground call still remembered")
	}

	// Failure after the child started: msg.error from the child.
	r.pre("main", "c2", "backend", "again")
	r.spawn("a2:backend")
	out = r.feed(event.KindToolFail, "main", map[string]any{"tool": "Agent", "call_id": "c2", "error": "boom"})
	if m := msgOf(t, out[1]); m.Kind != "msg.error" || m.From != "a2" || m.To != "main" || m.Text != "boom" {
		t.Errorf("error %+v", m)
	}
	if out[1].Agent.ID != "a2" {
		t.Errorf("error envelope agent %q, want the child", out[1].Agent.ID)
	}

	// Failure before any child started: no from, the caller's envelope.
	r.pre("main", "c3", "backend", "never")
	out = r.feed(event.KindToolFail, "main", map[string]any{"tool": "Agent", "call_id": "c3", "error": "denied"})
	if m := msgOf(t, out[1]); m.Kind != "msg.error" || m.From != "" || m.To != "main" {
		t.Errorf("error %+v", m)
	}
	if out[1].Agent.ID != "main" || len(r.c.intents) != 0 {
		t.Errorf("envelope %q, %d intents", out[1].Agent.ID, len(r.c.intents))
	}

	// A failed status on the result is an error too.
	r.pre("main", "c4", "backend", "x")
	r.spawn("a4:backend")
	out = r.post("main", "c4", "a4", "failed")
	if out[1].Kind != event.KindMsgError {
		t.Errorf("failed status gave %s", out[1].Kind)
	}
}

// FR-40, FR-31: background agents: async_launched links but does not report; the
// task_notification note is the report, and a later one (after a resume)
// reports again. A failed notification is a msg.error.
func TestBackgroundReport(t *testing.T) {
	r := newRig(t)
	r.bgPre("main", "c1", "spike-a", "echo twice")
	r.spawn("a1:spike-a")
	out := r.post("main", "c1", "a1", "async_launched")
	if len(out) != 1 {
		t.Fatalf("async_launched derived %v", kinds(out))
	}
	r.stop("a1:spike-a", "stop text")
	out = r.notify("c1", "a1", "completed", "the result")
	if m := msgOf(t, out[1]); m.Kind != "msg.report" || m.From != "a1" || m.To != "main" || m.Text != "the result" {
		t.Errorf("report %+v", m)
	}
	wantParent(t, r.all, "a1", "main", event.ParentExplicit)
	out = r.notify("c1", "a1", "killed", "")
	if out[1].Kind != event.KindMsgError {
		t.Errorf("killed notification gave %s", out[1].Kind)
	}
	// A notification for a call never seen still reports, to the note's agent.
	out = r.notify("c9", "z9", "completed", "orphan")
	if m := msgOf(t, out[1]); m.From != "z9" || m.To != "main" || out[1].Agent.ID != "main" {
		t.Errorf("orphan report %+v agent %q", m, out[1].Agent.ID)
	}
	// Other notes are ignored.
	if out := r.feed(event.KindNote, "main", map[string]any{"type": "user_prompt"}); len(out) != 1 {
		t.Errorf("user_prompt note derived %v", kinds(out))
	}
	// A notification found through the child when call_id is missing.
	out = r.notify("", "a1", "completed", "again")
	if m := msgOf(t, out[1]); m.From != "a1" || m.To != "main" || m.CallID != "c1" {
		t.Errorf("report via child %+v", m)
	}
}

// FR-31: a background call's result can arrive before SubagentStart: the
// link is explicit and the later start takes no other intent.
func TestLinkBeforeStart(t *testing.T) {
	r := newRig(t)
	r.bgPre("main", "c1", "spike-a", "one")
	r.bgPre("main", "c2", "spike-a", "two")
	r.post("main", "c2", "a2", "async_launched")
	out := r.spawn("a2:spike-a")
	if a := out[0].Agent; a.ParentID != "main" || a.ParentSource != event.ParentExplicit {
		t.Errorf("parent %+v", a)
	}
	if m := msgOf(t, out[1]); m.Text != "two" || m.CallID != "c2" {
		t.Errorf("brief %+v", m)
	}
	if len(r.c.intents) != 1 || r.c.intents[0].id != "c1" {
		t.Errorf("c1 should still be pending")
	}
	// A child linked after it started with no brief gets one then.
	r.pre("main", "c3", "other", "three")
	r.spawn("a3:mismatched")
	out = r.post("main", "c3", "a3", "async_launched")
	if got := kinds(out); !reflect.DeepEqual(got, []string{"tool.post", "msg.brief"}) {
		t.Fatalf("late link got %v", got)
	}
	wantParent(t, r.all, "a3", "main", event.ParentExplicit)
}

// FR-31 scenario "Harness id from the spawn result", background branch: the
// task notification names the agent its call started, so it alone links that
// agent explicitly to the caller when the call's async_launched result was
// not seen (a full queue dropped it, or the correlator was reopened empty):
// it corrects a type-order guess, briefs the agent with its own call's
// prompt, gives the call the agent had taken back to the pending intents,
// and reports to the real caller (FR-40).
func TestNotificationLinksExplicitly(t *testing.T) {
	r := newRig(t)
	r.bgPre("main", "c0", "lead", "lead the change")
	r.spawn("A:lead")
	r.post("main", "c0", "A", "async_launched")
	r.at(time.Second)
	r.bgPre("A:lead", "c1", "worker", "A's worker")
	r.bgPre("main", "c2", "worker", "main's worker")
	r.spawn("B:worker") // really main's c2, but A's c1 is older
	wantParent(t, r.all, "B", "A", event.ParentInferred)
	r.stop("B:worker", "B done")
	out := r.notify("c2", "B", "completed", "B done") // c2's async_launched result never arrived
	wantParent(t, r.all, "B", "main", event.ParentExplicit)
	if got := kinds(out); !reflect.DeepEqual(got, []string{"note", "msg.brief", "msg.report"}) {
		t.Fatalf("notification derived %v, want the late brief, then the report", got)
	}
	if m := msgOf(t, out[1]); m.From != "main" || m.To != "B" || m.CallID != "c2" || m.Text != "main's worker" {
		t.Errorf("late brief %+v", m)
	}
	if m := msgOf(t, out[2]); m.From != "B" || m.To != "main" || m.CallID != "c2" || m.Text != "B done" {
		t.Errorf("report %+v", m)
	}
	if a := out[2].Agent; a.ID != "B" || a.ParentID != "main" || a.ParentSource != event.ParentExplicit {
		t.Errorf("report envelope agent %+v, want B linked explicitly to main", a)
	}
	// A's own call is pending again and briefs A's real worker.
	if len(r.c.intents) != 1 || r.c.intents[0].id != "c1" {
		t.Fatalf("c1 not pending again")
	}
	out = r.spawn("E:worker")
	wantParent(t, r.all, "E", "A", event.ParentInferred)
	if m := msgOf(t, out[1]); m.From != "A" || m.To != "E" || m.CallID != "c1" || m.Text != "A's worker" {
		t.Errorf("E brief %+v", m)
	}
}

// FR-41 relay: a brief from main within 30 s of a report from A, sharing
// ≥ 80 code points with it, is msg.relay via A.
func TestRelay(t *testing.T) {
	report := strings.Repeat("The schema has three tables and one index. ", 4) // 172 chars
	quote := report[10:110]                                                    // 100 chars
	cases := []struct {
		name    string
		delay   time.Duration
		prompt  string
		from    string // who sends the brief
		reuse   bool   // brief goes to the reporter itself
		want    event.Kind
		wantVia string
	}{
		{"relayed report", 10 * time.Second, "Use this: " + quote, "main", false, event.KindMsgRelay, "A"},
		{"exactly 80", 5 * time.Second, "x" + report[20:100] + "y", "main", false, event.KindMsgRelay, "A"},
		{"79 code points", 5 * time.Second, "x" + report[20:99] + "y", "main", false, event.KindMsgBrief, ""},
		{"unrelated brief", 5 * time.Second, strings.Repeat("Something else entirely. ", 5), "main", false, event.KindMsgBrief, ""},
		{"after 30 s", 31 * time.Second, "Use this: " + quote, "main", false, event.KindMsgBrief, ""},
		{"at 30 s", 30 * time.Second, "Use this: " + quote, "main", false, event.KindMsgRelay, "A"},
		{"not from main", 5 * time.Second, "Use this: " + quote, "X", false, event.KindMsgBrief, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			r.pre("main", "c1", "analyst", "analyse")
			r.spawn("A:analyst")
			r.stop("A:analyst", report)
			r.post("main", "c1", "A", "completed")
			r.at(tc.delay)
			r.pre(tc.from, "c2", "writer", tc.prompt)
			out := r.spawn("B:writer")
			m := msgOf(t, out[1])
			if out[1].Kind != tc.want || m.Via != tc.wantVia {
				t.Errorf("got %s via %q, want %s via %q", out[1].Kind, m.Via, tc.want, tc.wantVia)
			}
		})
	}
	t.Run("own report", func(t *testing.T) {
		r := newRig(t)
		r.pre("main", "c1", "analyst", "analyse")
		r.spawn("A:analyst")
		r.stop("A:analyst", report)
		r.post("main", "c1", "A", "completed")
		r.pre("main", "c2", "analyst", "Continue: "+quote)
		r.feed(event.KindAgentSpawn, "A:analyst", map[string]any{"prompt_hash": hashOf("Continue: " + quote)})
		if k := r.all[len(r.all)-1].Kind; k != event.KindMsgResume {
			t.Errorf("brief quoting the agent's own report gave %s, want msg.resume", k)
		}
	})
}

// FR-41 follow-up, resume, and FR-32 run grouping key.
func TestFollowupAndResume(t *testing.T) {
	r := newRig(t)
	for i, id := range []string{"r1", "r2", "r3"} {
		r.at(time.Duration(i) * time.Minute)
		r.pre("main", "c-"+id, "reviewer", "review round")
		r.spawn(id + ":reviewer")
		r.stop(id+":reviewer", "ok")
		r.post("main", "c-"+id, id, "completed")
	}
	var got []string
	for _, m := range r.messages() {
		if m.From == "main" {
			got = append(got, m.Kind)
		}
	}
	if want := []string{"msg.brief", "msg.followup", "msg.followup"}; !reflect.DeepEqual(got, want) {
		t.Errorf("briefs %v, want %v", got, want)
	}
	// Another parent's run of the same type is its own group.
	r.at(10 * time.Minute)
	r.pre("X", "c-x", "reviewer", "review")
	out := r.spawn("x1:reviewer")
	if out[1].Kind != event.KindMsgBrief {
		t.Errorf("other group got %s", out[1].Kind)
	}

	// Resume: same id after a stop, parent kept, no intent taken.
	r.pre("main", "c-new", "reviewer", "new reviewer")
	out = r.spawn("r1:reviewer")
	if got := kinds(out); !reflect.DeepEqual(got, []string{"agent.spawn", "msg.resume"}) {
		t.Fatalf("resume got %v", got)
	}
	if m := msgOf(t, out[1]); m.From != "main" || m.To != "r1" || m.Text != "" {
		t.Errorf("resume %+v", m)
	}
	if a := out[0].Agent; a.ParentID != "main" || a.ParentSource != event.ParentExplicit {
		t.Errorf("resumed parent %+v", a)
	}
	if len(r.c.intents) != 1 {
		t.Errorf("resume took a type-order intent")
	}
	// A repeated start without a stop changes nothing.
	out = r.spawn("r1:reviewer")
	if len(out) != 1 || out[0].Agent.ParentID != "main" {
		t.Errorf("repeated start got %v %+v", kinds(out), out[0].Agent)
	}
	// Resume paired by call id carries the brief text.
	r.stop("r1:reviewer", "done again")
	r.pre("main", "c-res", "reviewer", "please continue")
	out = r.feed(event.KindAgentSpawn, "r1:reviewer", map[string]any{"call_id": "c-res"})
	if m := msgOf(t, out[1]); m.Kind != "msg.resume" || m.Text != "please continue" {
		t.Errorf("paired resume %+v", m)
	}
}

// FR-31, FR-41 (store.capture_content false, TRD §7.3): only hashes and
// lengths travel; correlation by type still works and no brief is a relay.
func TestCaptureOff(t *testing.T) {
	r := newRig(t)
	r.feed(event.KindToolPre, "main", map[string]any{"tool": "Agent", "call_id": "c1", "child_type": "b",
		"prompt_hash": "ab12", "prompt_len": 42, "input_hash": "x", "input_len": 3})
	out := r.spawn("a1:b")
	p := payloadOf(t, out[1])
	if _, ok := p["text"]; ok || p["text_hash"] != "ab12" || p["text_len"] != float64(42) {
		t.Errorf("brief payload %v", p)
	}
	r.feed(event.KindAgentStop, "a1:b", map[string]any{"exit": "done", "text_hash": "cd34", "text_len": 7, "text_truncated": true})
	out = r.post("main", "c1", "a1", "completed")
	p = payloadOf(t, out[1])
	if p["text_hash"] != "cd34" || p["text_len"] != float64(7) || p["text_truncated"] != true {
		t.Errorf("report payload %v", p)
	}
	// Spec "Content not captured": right after a report, a brief is never a
	// relay, since neither text is stored.
	r.feed(event.KindToolPre, "main", map[string]any{"tool": "Agent", "call_id": "c2", "child_type": "w",
		"prompt_hash": "cd34", "prompt_len": 7})
	out = r.spawn("a2:w")
	if out[1].Kind != event.KindMsgBrief {
		t.Errorf("capture off brief gave %s, want msg.brief", out[1].Kind)
	}
}

// FR-72: replay safety: the same input gives the same output, ids included.
func TestDeterministic(t *testing.T) {
	run := func() []event.Event {
		r := newRig(t)
		r.pre("main", "c1", "a", strings.Repeat("p", 100))
		r.pre("main", "c2", "b", "q")
		r.spawn("x:a")
		r.stop("x:a", strings.Repeat("p", 100))
		r.post("main", "c1", "x", "completed")
		r.at(2 * time.Minute)
		r.spawn("y:b")
		return r.all
	}
	a, b := run(), run()
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Errorf("two runs differ")
	}
}

// FR-31, NFR-05: main and agent-less events are never linked; payloads that
// are not objects read as empty.
func TestIgnoredEvents(t *testing.T) {
	r := newRig(t)
	if out := r.spawn("main"); len(out) != 1 || out[0].Agent.ParentID != "" {
		t.Errorf("main spawn: %v %+v", kinds(out), out[0].Agent)
	}
	r.stop("main", "x")
	e := event.Event{ID: r.gen.New(), TS: t0, Harness: "h", SessionID: "s", Kind: event.KindAgentSpawn}
	if out := r.c.Enrich(e); len(out) != 1 || out[0].Agent.ParentID != "" {
		t.Errorf("agent-less spawn changed")
	}
	e.Kind = event.KindToolPost
	e.Payload = json.RawMessage(`[1]`)
	if out := r.c.Enrich(e); len(out) != 1 {
		t.Errorf("array payload derived events")
	}
	// A tool.post for a call never seen still reports, with no brief.
	r.stop("q:x", "")
	out := r.post("main", "unseen", "q", "completed")
	if m := msgOf(t, out[1]); m.Kind != "msg.report" || m.From != "q" || m.Text != "" {
		t.Errorf("report %+v", m)
	}
	// Change ids follow the child.
	r.pre("main", "c5", "w", "x")
	r.spawn("k:w")
	ch := event.Event{ID: r.gen.New(), TS: t0, Harness: "h", SessionID: "s1", ChangeID: "add-x",
		Agent: event.Agent{ID: "k"}, Kind: event.KindToolPre, Payload: json.RawMessage(`{"tool":"Bash"}`)}
	r.c.Enrich(ch)
	r.stop("k:w", "fine")
	out = r.post("main", "c5", "k", "completed")
	if out[1].ChangeID != "add-x" {
		t.Errorf("report change %q, want the child's add-x", out[1].ChangeID)
	}
}

// FR-31: memory stays bounded: intents beyond MaxIntents are dropped with a
// note.
func TestIntentCap(t *testing.T) {
	r := newRig(t)
	for i := 0; i < MaxIntents; i++ {
		r.feed(event.KindToolPre, "main", map[string]any{"tool": "Agent", "child_type": "t"})
	}
	out := r.feed(event.KindToolPre, "main", map[string]any{"tool": "Agent", "call_id": "last", "child_type": "t"})
	if got := kinds(out); !reflect.DeepEqual(got, []string{"tool.pre", "note"}) {
		t.Fatalf("over cap got %v", got)
	}
	if len(r.c.intents) != MaxIntents || r.c.intents[len(r.c.intents)-1].id != "last" {
		t.Errorf("%d intents", len(r.c.intents))
	}
	// A repeated call id replaces its pending intent.
	r2 := newRig(t)
	r2.pre("main", "dup", "t", "one")
	r2.pre("main", "dup", "t", "two")
	if len(r2.c.intents) != 1 || r2.c.intents[0].brief.text != "two" {
		t.Errorf("repeated call id: %d intents", len(r2.c.intents))
	}
}

// FR-41: the recent reports kept for relay detection are bounded by
// MaxReports, oldest first.
func TestReportsBounded(t *testing.T) {
	c := New(Options{})
	for i := 0; i < MaxReports+10; i++ {
		c.addReport(report{from: "a", text: "t", ts: t0.Add(time.Duration(i) * time.Millisecond)})
	}
	if len(c.reports) != MaxReports {
		t.Errorf("%d reports, want %d", len(c.reports), MaxReports)
	}
	c.addReport(report{from: "b", text: "t", ts: t0.Add(time.Hour)})
	if len(c.reports) != 1 {
		t.Errorf("old reports kept: %d", len(c.reports))
	}
}

// FR-31: the bounded FIFO behind intents, calls, agents and groups keeps
// insertion order on update and evicts the oldest at its cap.
func TestFIFO(t *testing.T) {
	f := newFIFO[string, int](2)
	f.put("a", 1)
	f.put("b", 2)
	f.put("a", 10) // update keeps place
	f.put("c", 3)  // evicts a
	if _, ok := f.get("a"); ok || f.len() != 2 {
		t.Errorf("a not evicted, len %d", f.len())
	}
	f.del("b")
	f.put("b", 4) // re-insert is newest
	f.put("d", 5) // evicts c, not the new b
	if v, ok := f.get("b"); !ok || v != 4 {
		t.Errorf("b = %v %v", v, ok)
	}
	if _, ok := f.get("c"); ok {
		t.Errorf("c not evicted")
	}
	for i := 0; i < 100; i++ {
		f.put("x", i)
		f.del("x")
	}
	if len(f.order) > 2*f.max+16 {
		t.Errorf("order not compacted: %d", len(f.order))
	}
}

// FR-41: the relay overlap check finds a common run of at least n code
// points, and not one of n-1.
func TestSharesRun(t *testing.T) {
	long := strings.Repeat("abcdefghij", 10)
	cases := []struct {
		a, b string
		n    int
		want bool
	}{
		{long, "zz" + long[5:85] + "zz", 80, true},
		{long, "zz" + long[5:84] + "zz", 80, false},
		{"short", "short", 80, false},
		{"", "", 0, true},
		{strings.Repeat("é", 80), "x" + strings.Repeat("é", 80), 80, true},
		{strings.Repeat("é", 79) + "e", strings.Repeat("é", 80), 80, false},
		{"ab" + strings.Repeat("🙂", 80), strings.Repeat("🙂", 80) + "cd", 80, true},
		{"xyz" + long, long, 80, true}, // shorter text indexed either way
	}
	for i, tc := range cases {
		if got := sharesRun(tc.a, tc.b, tc.n); got != tc.want {
			t.Errorf("case %d: got %v, want %v", i, got, tc.want)
		}
	}
	if !equalRunes([]rune("ab"), []rune("ab")) || equalRunes([]rune("ab"), []rune("a")) {
		t.Errorf("equalRunes")
	}
}

// FR-31, NFR-07: payload members are read by exact key, last duplicate
// winning, wrong types as absent, and identifiers only when valid.
func TestPayloadReading(t *testing.T) {
	p := readPayload(json.RawMessage(`{"s":"x","s":"y","n":3,"b":true,"f":"no","o":{},"bad":"a/b","c_len":"x"}`))
	if p.str("s") != "y" || p.str("n") != "" || p.str("missing") != "" {
		t.Errorf("str")
	}
	if !p.boolean("b") || p.boolean("f") {
		t.Errorf("boolean")
	}
	if n, ok := p.number("n"); !ok || n != 3 {
		t.Errorf("number")
	}
	if _, ok := p.number("s"); ok {
		t.Errorf("number of string")
	}
	if p.ident("bad") != "" || p.ident("s") != "y" {
		t.Errorf("ident")
	}
	if c := p.content("c"); !c.empty() {
		t.Errorf("content %+v", c)
	}
	if readPayload(nil) != nil || readPayload(json.RawMessage(`"x"`)) != nil {
		t.Errorf("non-object payload")
	}
	var bad payload = map[string]json.RawMessage{"s": json.RawMessage(`"\x"`)}
	if bad.str("s") != "" {
		t.Errorf("invalid string")
	}
}

// FR-31, FR-40, R2: when a background result shows a started agent came
// from a call still pending, that call's brief is sent, and the call the
// agent took by type order goes back to the pending intents for its own
// agent.
func TestWrongPairRepended(t *testing.T) {
	r := newRig(t)
	r.bgPre("main", "c1", "w", "first prompt")
	r.at(time.Millisecond)
	r.bgPre("main", "c2", "w", "second prompt")
	r.spawn("a2:w") // really c2, takes c1 by type order
	out := r.post("main", "c2", "a2", "async_launched")
	if m := msgOf(t, out[1]); m.Kind != "msg.brief" || m.To != "a2" || m.CallID != "c2" || m.Text != "second prompt" {
		t.Errorf("late brief %+v", m)
	}
	if len(r.c.intents) != 1 || r.c.intents[0].id != "c1" {
		t.Fatalf("c1 not pending again")
	}
	out = r.spawn("a1:w")
	if m := msgOf(t, out[1]); m.To != "a1" || m.CallID != "c1" || m.Text != "first prompt" {
		t.Errorf("a1 brief %+v", m)
	}
	// Re-pending keeps ts order among the pending intents.
	c := New(Options{})
	c.intents = []*call{{id: "x", ts: t0, pending: true}, {id: "z", ts: t0.Add(2 * time.Second), pending: true}}
	c.repend(&call{id: "y", ts: t0.Add(time.Second)})
	if got := []string{c.intents[0].id, c.intents[1].id, c.intents[2].id}; !reflect.DeepEqual(got, []string{"x", "y", "z"}) {
		t.Errorf("order %v", got)
	}
}
