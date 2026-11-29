package project

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

func reqEv(n int, agent, id, command string) event.Event {
	p, _ := json.Marshal(map[string]string{"request_id": id, "tool": "Bash", "command": command})
	return ev(n, event.KindApprovalRequest, agent, string(p))
}

func decEv(n int, id, outcome string) event.Event {
	p, _ := json.Marshal(map[string]string{"request_id": id, "outcome": outcome, "by": "user"})
	return ev(n, event.KindApprovalDecision, "main", string(p))
}

func TestRequestIDReuse(t *testing.T) {
	spawnA, spawnB := ev(1, event.KindAgentSpawn, "a1", ""), ev(2, event.KindAgentSpawn, "b1", "")
	tests := []struct {
		name            string
		events          []event.Event
		wantAgent       string
		wantCommand     string
		wantStatus      string
		wantOutcome     string
		statusA, status string // a1, b1
	}{
		{"repeat from another agent while pending is ignored",
			[]event.Event{spawnA, spawnB, reqEv(3, "a1", "r", "first"), reqEv(4, "b1", "r", "second")},
			"a1", "first", RequestPending, "", AgentBlocked, AgentRunning},
		{"repeat from the same agent while pending is ignored",
			[]event.Event{spawnA, spawnB, reqEv(3, "a1", "r", "first"), reqEv(4, "a1", "r", "second")},
			"a1", "first", RequestPending, "", AgentBlocked, AgentRunning},
		{"shared id: neither agent stuck after the decision",
			[]event.Event{spawnA, spawnB, reqEv(3, "a1", "r", "first"), reqEv(4, "b1", "r", "second"), decEv(5, "r", "allow")},
			"a1", "first", RequestResolved, "allow", AgentRunning, AgentRunning},
		{"repeat after resolution is a new request",
			[]event.Event{spawnA, spawnB, reqEv(3, "a1", "r", "first"), decEv(4, "r", "allow"), reqEv(5, "a1", "r", "again")},
			"a1", "again", RequestPending, "", AgentBlocked, AgentRunning},
		{"repeat by another agent after resolution is a new request for it",
			[]event.Event{spawnA, spawnB, reqEv(3, "a1", "r", "first"), decEv(4, "r", "allow"), reqEv(5, "b1", "r", "b's")},
			"b1", "b's", RequestPending, "", AgentRunning, AgentBlocked},
		{"first decision wins",
			[]event.Event{spawnA, spawnB, reqEv(3, "a1", "r", "first"), decEv(4, "r", "deny"), decEv(5, "r", "allow")},
			"a1", "first", RequestResolved, "deny", AgentRunning, AgentRunning},
		{"unknown outcome kept as text, never read as allow",
			[]event.Event{spawnA, spawnB, reqEv(3, "a1", "r", "first"), decEv(4, "r", "Allow please")},
			"a1", "first", RequestResolved, "Allow please", AgentRunning, AgentRunning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Fold(tt.events)
			r := s.Requests["r"]
			if r == nil {
				t.Fatal("request r missing")
			}
			if r.AgentID != tt.wantAgent || r.Command != tt.wantCommand || r.Status != tt.wantStatus || r.Outcome != tt.wantOutcome {
				t.Errorf("request = %+v, want agent %s command %q status %s outcome %q", *r, tt.wantAgent, tt.wantCommand, tt.wantStatus, tt.wantOutcome)
			}
			if a := agentOf(t, s, "a1").Status; a != tt.statusA {
				t.Errorf("a1 = %s, want %s", a, tt.statusA)
			}
			if b := agentOf(t, s, "b1").Status; b != tt.status {
				t.Errorf("b1 = %s, want %s", b, tt.status)
			}
			if len(s.Requests) != 1 {
				t.Errorf("requests = %v, want only r", keys(s.Requests))
			}
			checkIndex(t, s)
		})
	}
}

// checkIndex requires the incremental request index to equal one rebuilt from
// Requests.
func checkIndex(t *testing.T, s State) {
	t.Helper()
	want := buildIndex(s.Requests)
	if s.idx == nil || s.idx.pendingTotal != want.pendingTotal || s.idx.resolved != want.resolved || len(s.idx.pending) != len(want.pending) {
		t.Fatalf("index %+v, rebuilt %+v", s.idx, want)
	}
	for k, v := range want.pending {
		if s.idx.pending[k] != v {
			t.Fatalf("index pending[%q] = %d, rebuilt %d", k, s.idx.pending[k], v)
		}
	}
}

func TestAgentAndChangeCaps(t *testing.T) {
	var events []event.Event
	for i := 0; i < MaxAgents+3; i++ {
		events = append(events, ev(i, event.KindAgentSpawn, fmt.Sprintf("ag-%04d", i), ""))
	}
	n := len(events)
	events = append(events,
		ev(n, event.KindToolPre, "ag-9999", `{"summary":"x"}`),              // dropped agent: nothing happens
		ev(n+1, event.KindApprovalRequest, "ag-9998", `{"request_id":"r"}`), // dropped agent: request without agent
		ev(n+2, event.KindToolPre, "ag-0000", `{"summary":"kept"}`),         // existing agent still updates
	)
	s := Fold(events)
	if len(s.Agents) != MaxAgents || s.Dropped.Agents != 5 {
		t.Errorf("agents %d dropped %d, want %d and 5", len(s.Agents), s.Dropped.Agents, MaxAgents)
	}
	if _, ok := s.Agents[fmt.Sprintf("ag-%04d", MaxAgents)]; ok {
		t.Error("agent beyond the cap was added")
	}
	if r := s.Requests["r"]; r == nil || r.AgentID != "" || r.Status != RequestPending {
		t.Errorf("request from a dropped agent = %+v, want pending with no agent", r)
	}
	if a := agentOf(t, s, "ag-0000"); a.Activity != "kept" {
		t.Errorf("existing agent activity %q", a.Activity)
	}
	// The orchestrator is admitted even with the cap full.
	s = Apply(s, ev(n+3, event.KindSessionStart, event.MainAgentID, ""))
	if a := agentOf(t, s, event.MainAgentID); a.Status != AgentRunning || len(s.Agents) != MaxAgents+1 || s.Dropped.Agents != 5 {
		t.Errorf("main beyond the cap: %d agents, dropped %d, main %s", len(s.Agents), s.Dropped.Agents, a.Status)
	}

	events = events[:0]
	for i := 0; i < MaxChanges+2; i++ {
		events = append(events, ev(i, event.KindStageEnter, "", "", change(fmt.Sprintf("c-%04d", i))))
	}
	n = len(events)
	events = append(events,
		ev(n, event.KindAgentSpawn, "a1", "", change("c-0000")),
		ev(n+1, event.KindToolPre, "a1", `{"tool":"Bash"}`, change("c-overflow")), // keeps c-0000
		ev(n+2, event.KindAgentSpawn, "a2", "", change("c-overflow2")),            // Unassigned
		ev(n+3, event.KindMsgBrief, "a2", `{"text":"t"}`, change("c-overflow3")),
		ev(n+4, event.KindApprovalRequest, "a2", `{"request_id":"r"}`, change("c-overflow4")),
	)
	s = Fold(events)
	if len(s.Changes) != MaxChanges || s.Dropped.Changes != 2+4 {
		t.Errorf("changes %d dropped %d, want %d and 6", len(s.Changes), s.Dropped.Changes, MaxChanges)
	}
	if got := agentOf(t, s, "a1").ChangeID; got != "c-0000" {
		t.Errorf("a1 change %q, want c-0000 kept", got)
	}
	if got := agentOf(t, s, "a2").ChangeID; got != "" {
		t.Errorf("a2 change %q, want Unassigned", got)
	}
	if m := s.Messages[0]; m.ChangeID != "" {
		t.Errorf("message change %q, want empty for a dropped change", m.ChangeID)
	}
	if r := s.Requests["r"]; r.ChangeID != "" {
		t.Errorf("request change %q, want empty for a dropped change", r.ChangeID)
	}
}

func TestRequestCaps(t *testing.T) {
	s := New()
	n := 0
	next := func(e event.Event) { s = Apply(s, e); n++ }
	next(ev(n, event.KindAgentSpawn, "a1", ""))
	for i := 0; i < MaxPendingRequests+4; i++ {
		next(reqEv(n, "a1", fmt.Sprintf("p-%04d", i), "c"))
	}
	if s.idx.pendingTotal != MaxPendingRequests || s.Dropped.Requests != 4 || len(s.Requests) != MaxPendingRequests {
		t.Fatalf("pending %d dropped %d requests %d", s.idx.pendingTotal, s.Dropped.Requests, len(s.Requests))
	}
	next(ev(n, event.KindAgentSpawn, "b1", ""))
	next(reqEv(n, "b1", "over", "c"))
	if agentOf(t, s, "b1").Status != AgentRunning || s.Requests["over"] != nil || s.Dropped.Requests != 5 {
		t.Errorf("refused request blocked b1 or was stored")
	}
	for i := 0; i < MaxPendingRequests+4; i++ {
		next(decEv(n, fmt.Sprintf("p-%04d", i), "allow"))
	}
	if agentOf(t, s, "a1").Status != AgentRunning {
		t.Errorf("a1 = %s after every request resolved", agentOf(t, s, "a1").Status)
	}
	checkIndex(t, s)

	// Fill the resolved ring past capacity: the oldest five go, oldest first.
	// Decisions 3 and 4 share a ts (the subtest below pins the tie-break on
	// ids inserted out of order).
	s, n = New(), 0
	total := ResolvedRequestCapacity + 5
	at := func(i int) time.Time { return t0.Add(time.Duration(i) * time.Second) }
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("r-%04d", i)
		s = Apply(s, reqEv(n, "a1", id, "c"))
		n++
		d := decEv(n, id, "allow")
		d.TS = at(i)
		if i == 4 {
			d.TS = at(3)
		}
		s = Apply(s, d)
		n++
	}
	if len(s.Requests) != ResolvedRequestCapacity || s.idx.resolved != ResolvedRequestCapacity {
		t.Fatalf("requests %d resolved %d, want %d", len(s.Requests), s.idx.resolved, ResolvedRequestCapacity)
	}
	for i := 0; i < 5; i++ {
		if s.Requests[fmt.Sprintf("r-%04d", i)] != nil {
			t.Errorf("r-%04d not evicted", i)
		}
	}
	if s.Requests[fmt.Sprintf("r-%04d", 5)] == nil {
		t.Error("r-0005 evicted too early")
	}
	checkIndex(t, s)

	t.Run("null decided_at sorts before every time", func(t *testing.T) {
		// Fill the ring with normal decisions, then resolve two more whose
		// ts encodes as null: one with an out-of-range year (possible only
		// in-process; a log cannot hold it) and one with Go's zero instant,
		// which a log line can spell as 0001-01-01T00:00:00Z.
		s, n := New(), 0
		for i := 0; i < ResolvedRequestCapacity; i++ {
			id := fmt.Sprintf("r-%04d", i)
			s = Apply(s, reqEv(n, "a1", id, "c"))
			s = Apply(s, decEv(n+1, id, "allow"))
			n += 2
		}
		s = Apply(s, reqEv(n, "a1", "z-late", "c"))
		late := decEv(n+1, "z-late", "allow")
		late.TS = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
		s = Apply(s, late)
		if s.Requests["z-late"] != nil || s.Requests["r-0000"] == nil {
			t.Fatalf("out-of-range decision not evicted first: z-late %v, r-0000 %v", s.Requests["z-late"], s.Requests["r-0000"])
		}
		line := fmt.Sprintf(`{"v":0,"id":%q,"ts":"0001-01-01T00:00:00Z","harness":"claude-code","session_id":"sess-1","agent":{"id":"main"},"kind":"approval.decision","payload":{"request_id":"y-zero","outcome":"deny"}}`, ev(n+3, "", "", "").ID)
		zero, err := event.Decode([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		s = Apply(s, reqEv(n+2, "a1", "y-zero", "c"))
		s = Apply(s, zero)
		if s.Requests["y-zero"] != nil || len(s.Requests) != ResolvedRequestCapacity {
			t.Errorf("zero-ts decision not evicted first: %d requests", len(s.Requests))
		}
		// Two nulls: the smaller id goes first.
		s2 := New()
		s2.Requests["n-b"] = &Request{ID: "n-b", Status: RequestResolved}
		s2.Requests["n-a"] = &Request{ID: "n-a", Status: RequestResolved}
		s2.Requests["t"] = &Request{ID: "t", Status: RequestResolved, DecidedAt: Time{t0}}
		s2.idx = buildIndex(s2.Requests)
		s2.evictResolved()
		if s2.Requests["n-a"] != nil || s2.Requests["n-b"] == nil {
			t.Errorf("between nulls the smaller id goes first: left %v", keys(s2.Requests))
		}
	})
	t.Run("tie compares code points, not UTF-16 units", func(t *testing.T) {
		s := New()
		// U+E000 < U+1F600 as code points; as UTF-16 units the emoji
		// (0xD83D…) would sort first.
		s.Requests["\U0001F600"] = &Request{ID: "\U0001F600", Status: RequestResolved, DecidedAt: Time{t0}}
		s.Requests["\uE000"] = &Request{ID: "\uE000", Status: RequestResolved, DecidedAt: Time{t0}}
		s.idx = buildIndex(s.Requests)
		s.evictResolved()
		if s.Requests["\uE000"] != nil || s.Requests["\U0001F600"] == nil {
			t.Errorf("evicted the wrong one: left %q", keys(s.Requests))
		}
	})
	t.Run("tie on decided_at evicts the smaller id", func(t *testing.T) {
		s := New()
		s.Requests["b"] = &Request{ID: "b", Status: RequestResolved, DecidedAt: Time{t0}}
		s.Requests["a"] = &Request{ID: "a", Status: RequestResolved, DecidedAt: Time{t0}}
		s.Requests["c"] = &Request{ID: "c", Status: RequestResolved, DecidedAt: Time{t0.Add(-time.Hour)}}
		s.Requests["p"] = &Request{ID: "p", Status: RequestPending}
		s.Requests["z"] = nil
		s.idx = buildIndex(s.Requests)
		for _, want := range []string{"c", "a", "b"} {
			s.evictResolved()
			if s.Requests[want] != nil {
				t.Fatalf("%s not evicted next", want)
			}
		}
		if s.Requests["p"] == nil {
			t.Error("pending request evicted")
		}
		s.evictResolved() // nothing resolved left: no-op
		if len(s.Requests) != 2 {
			t.Errorf("requests %v", keys(s.Requests))
		}
	})
}

func TestStringLimits(t *testing.T) {
	long := func(c string, n int) string { return strings.Repeat(c, n) }
	cps := utf8.RuneCountInString
	id300 := long("i", 300)
	payload := func(m map[string]string) string { b, _ := json.Marshal(m); return string(b) }
	s := fold(
		ev(1, event.KindSessionStart, id300, payload(map[string]string{"cwd": long("c", 2500), "permission_mode": long("m", 300)}), func(e *event.Event) {
			e.SessionID, e.Harness, e.HarnessVersion = long("s", 300), long("h", 300), long("v", 300)
			e.Agent.Type, e.Agent.Model, e.Agent.ParentID, e.Agent.ParentSource = long("t", 300), long("o", 300), long("p", 300), long("q", 300)
			e.ChangeID = long("x", 300)
		}),
		ev(2, event.KindToolPre, id300+"tail", payload(map[string]string{"summary": long("a", 3000), "call_id": long("k", 300) + "1"})),
		ev(3, event.KindApprovalRequest, id300, payload(map[string]string{"request_id": long("r", 300), "tool": long("T", 2100), "command": long("C", 2500)})),
		ev(4, event.KindApprovalDecision, id300, payload(map[string]string{"request_id": long("r", 300) + "zz", "outcome": long("O", 300), "by": long("B", 300)})),
		ev(5, event.KindMsgRelay, id300, payload(map[string]string{"from": long("f", 300), "to": long("t", 300), "via": long("v", 300), "text": "hi"})),
		ev(6, event.KindSessionEnd, id300, payload(map[string]string{"reason": long("e", 300)})),
	)
	// The agent ids differ only past 256 code points, so both events hit one agent.
	if len(s.Agents) != 1 {
		t.Fatalf("agents %d, want 1 (ids equal after the cut)", len(s.Agents))
	}
	var a *Agent
	for _, v := range s.Agents {
		a = v
	}
	r := s.Requests[long("r", MaxIdentText)]
	if r == nil {
		t.Fatalf("request not keyed by the cut id: %v", keys(s.Requests))
	}
	m := s.Messages[0]
	checks := []struct {
		name string
		got  string
		want int
	}{
		{"session.id", s.Session.ID, MaxIdentText}, {"harness", s.Session.Harness, MaxIdentText},
		{"harness_version", s.Session.HarnessVersion, MaxIdentText}, {"cwd", s.Session.Cwd, MaxMessageText},
		{"permission_mode", s.Session.PermissionMode, MaxIdentText}, {"end_reason", s.Session.EndReason, MaxIdentText},
		{"agent.id", a.ID, MaxIdentText}, {"type", a.Type, MaxIdentText}, {"model", a.Model, MaxIdentText},
		{"parent_id", a.ParentID, MaxIdentText}, {"parent_source", a.ParentSource, MaxIdentText},
		{"agent.change_id", a.ChangeID, MaxIdentText}, {"cursor", s.Cursor, 26},
		{"request.id", r.ID, MaxIdentText}, {"tool", r.Tool, MaxMessageText}, {"command", r.Command, MaxMessageText},
		{"outcome", r.Outcome, MaxIdentText}, {"by", r.By, MaxIdentText},
		{"from", m.From, MaxIdentText}, {"to", m.To, MaxIdentText}, {"via", m.Via, MaxIdentText},
	}
	for _, c := range checks {
		if cps(c.got) != c.want {
			t.Errorf("%s has %d code points, want %d", c.name, cps(c.got), c.want)
		}
	}
	for id := range s.Changes {
		if cps(id) != MaxIdentText {
			t.Errorf("change key has %d code points", cps(id))
		}
	}
	// Activity was set (3,000 → 2,000) and cleared by session.end; check the
	// cut on a fresh fold.
	s2 := fold(ev(1, event.KindToolPre, "a1", payload(map[string]string{"summary": long("é", 3000), "call_id": long("k", 300)})))
	if a := agentOf(t, s2, "a1"); cps(a.Activity) != MaxMessageText || cps(a.ActivityCallID) != MaxIdentText {
		t.Errorf("activity %d, call id %d code points", cps(a.Activity), cps(a.ActivityCallID))
	}
	// A long call id still matches its own end event after the cut.
	s3 := fold(
		ev(1, event.KindToolPre, "a1", payload(map[string]string{"summary": "x", "call_id": long("k", 300) + "A"})),
		ev(2, event.KindToolPost, "a1", payload(map[string]string{"call_id": long("k", 300) + "B"})),
	)
	if a := agentOf(t, s3, "a1"); a.Activity != "" {
		t.Errorf("activity %q, want cleared: call ids equal after the cut", a.Activity)
	}
}

func TestTimeRange(t *testing.T) {
	tests := []struct {
		name string
		ts   time.Time
		want string
	}{
		{"year 0", time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC), `"0000-01-01T00:00:00.000Z"`},
		{"year 9999", time.Date(9999, 12, 31, 23, 59, 59, 999e6, time.UTC), `"9999-12-31T23:59:59.999Z"`},
		{"year -1", time.Date(-1, 1, 1, 0, 0, 0, 0, time.UTC), `null`},
		{"year 10000", time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC), `null`},
		{"year 10000 in UTC only", time.Date(9999, 12, 31, 23, 0, 0, 0, time.FixedZone("m", -2*3600)), `null`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, _ := json.Marshal(Time{tt.ts})
			if string(b) != tt.want {
				t.Errorf("Time = %s, want %s", b, tt.want)
			}
			// Through Apply the stored time is cut the same way.
			a := agentOf(t, fold(ev(1, event.KindAgentSpawn, "a1", "", func(e *event.Event) { e.TS = tt.ts })), "a1")
			b, _ = json.Marshal(a.StartedAt)
			if string(b) != tt.want {
				t.Errorf("started_at = %s, want %s", b, tt.want)
			}
		})
	}
}

func TestNilMapValues(t *testing.T) {
	s := New()
	s.Agents["a1"], s.Changes["c1"], s.Requests["r1"] = nil, nil, nil
	c := s.Clone()
	if len(c.Agents) != 1 || c.Agents["a1"] != nil || c.Changes["c1"] != nil || c.Requests["r1"] != nil {
		t.Fatalf("clone of nil values: %+v", c)
	}
	c = Apply(c, ev(1, event.KindAgentSpawn, "a1", "", change("c1")))
	c = Apply(c, reqEv(2, "a1", "r1", "cmd"))
	c = Apply(c, decEv(3, "r1", "allow"))
	if a := agentOf(t, c, "a1"); a.Status != AgentRunning || a.ChangeID != "c1" || c.Requests["r1"].Status != RequestResolved {
		t.Errorf("nil entries not replaced: agent %+v request %+v", a, c.Requests["r1"])
	}
}

// TestIndexRebuiltAfterDecode: a State decoded from JSON (a /v1/state
// resync, a golden file) has no index; Apply rebuilds it from Requests.
func TestIndexRebuiltAfterDecode(t *testing.T) {
	live := fold(ev(1, event.KindAgentSpawn, "a1", ""), reqEv(2, "a1", "r1", "x"), reqEv(3, "a1", "r2", "y"))
	b, err := json.Marshal(live)
	if err != nil {
		t.Fatal(err)
	}
	var back State
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.idx != nil {
		t.Fatal("index survived JSON")
	}
	next := []event.Event{decEv(4, "r1", "allow")}
	got := Apply(back, next[0])
	want := Apply(live, next[0])
	if encode(t, got) != encode(t, want) || agentOf(t, got, "a1").Status != AgentBlocked {
		t.Errorf("decoded state folds differently:\n got %s\nwant %s", encode(t, got), encode(t, want))
	}
	checkIndex(t, got)
	// Clone copies the index; the copy is independent.
	c := got.Clone()
	_ = Apply(c, decEv(5, "r2", "deny"))
	checkIndex(t, got)
	if agentOf(t, got, "a1").Status != AgentBlocked {
		t.Error("applying to the clone changed the original")
	}
}
