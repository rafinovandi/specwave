package project

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// parent sets the event's parent link.
func parent(id, source string) func(*event.Event) {
	return func(e *event.Event) { e.Agent.ParentID, e.Agent.ParentSource = id, source }
}

// at sets the event's ts to t0 + ms milliseconds.
func at(ms int) func(*event.Event) {
	return func(e *event.Event) { e.TS = t0.Add(time.Duration(ms) * time.Millisecond) }
}

// spawn is an agent.spawn of agent with type typ under parent p.
func spawn(n int, agent, typ, p string, opts ...func(*event.Event)) event.Event {
	return ev(n, event.KindAgentSpawn, agent, "", append([]func(*event.Event){agentType(typ), parent(p, "inferred")}, opts...)...)
}

// checkGroups fails unless s's run groups agree with its agents (FR-32): each
// group is keyed by its id, which is its first member; every member is an
// agent whose current key is the group's and whose group field names it;
// runs is the members' sum and latest the member with the latest
// started_at (ties to the later member); every groupable agent is in
// exactly one group and no other agent is in any; no two groups share a key.
func checkGroups(t *testing.T, s State) {
	t.Helper()
	type key struct{ p, typ, c string }
	seen := map[key]string{}
	member := map[string]string{}
	for id, g := range s.Groups {
		if g == nil || g.ID != id || len(g.Agents) == 0 || g.Agents[0] != id {
			t.Errorf("FR-32: group %q: %+v; want id = key = first member", id, g)
			continue
		}
		k := key{g.ParentID, g.Type, g.ChangeID}
		if other, dup := seen[k]; dup {
			t.Errorf("FR-32: groups %s and %s share key %v", id, other, k)
		}
		seen[k] = id
		runs := 0
		var latest *Agent
		for _, m := range g.Agents {
			a := s.Agents[m]
			if a == nil {
				t.Errorf("FR-32: group %s lists unknown agent %q", id, m)
				continue
			}
			if prev, dup := member[m]; dup {
				t.Errorf("FR-32: agent %s in groups %s and %s", m, prev, id)
			}
			member[m] = id
			if a.Group != id || !groupable(a) || !g.sameKey(a) {
				t.Errorf("FR-32: member %s (group %q, key %s/%s/%s) does not fit group %s (%s/%s/%s)",
					m, a.Group, a.ParentID, a.Type, a.ChangeID, id, g.ParentID, g.Type, g.ChangeID)
			}
			runs += a.Runs
			if latest == nil || !a.StartedAt.Before(latest.StartedAt.Time) {
				latest = a
			}
		}
		if g.Runs != runs {
			t.Errorf("FR-32: group %s runs %d, members sum to %d", id, g.Runs, runs)
		}
		if latest != nil && g.Latest != latest.ID {
			t.Errorf("FR-32: group %s latest %q, want %q", id, g.Latest, latest.ID)
		}
	}
	for id, a := range s.Agents {
		if groupable(a) != (member[id] != "") {
			t.Errorf("FR-32: agent %s (main %v, parent %q, type %q) in group %q", id, id == event.MainAgentID, a.ParentID, a.Type, member[id])
		}
		if a.Group != member[id] {
			t.Errorf("FR-32: agent %s names group %q, is in %q", id, a.Group, member[id])
		}
	}
}

// FR-32: run groups by (parent, type, change): sequential runs, resume,
// moves on a corrected link or a later change, re-keying, ungroupable agents,
// latest ties, and unknown kinds and notes (NFR-07) that never regroup.
func TestRunGroups(t *testing.T) {
	type want struct {
		agents []string
		runs   int
		latest string
	}
	tests := []struct {
		name   string
		events []event.Event
		groups map[string]want // by group id
		member map[string]string
	}{
		{"three sequential runs are one group (spec: Three runs)",
			[]event.Event{
				spawn(1, "r1", "reviewer", "main", change("add-auth")), ev(2, event.KindAgentStop, "r1", ""),
				spawn(3, "r2", "reviewer", "main", change("add-auth")), ev(4, event.KindAgentStop, "r2", ""),
				spawn(5, "r3", "reviewer", "main", change("add-auth")), ev(6, event.KindAgentStop, "r3", ""),
			},
			map[string]want{"r1": {[]string{"r1", "r2", "r3"}, 3, "r3"}},
			map[string]string{"r1": "r1", "r2": "r1", "r3": "r1"}},
		{"resume under the same id counts both runs",
			[]event.Event{spawn(1, "w1", "worker", "main"), ev(2, event.KindAgentStop, "w1", ""), spawn(3, "w1", "worker", "main")},
			map[string]want{"w1": {[]string{"w1"}, 2, "w1"}}, nil},
		{"another change, another parent, another type: separate groups",
			[]event.Event{
				spawn(1, "a", "reviewer", "main", change("add-auth")),
				spawn(2, "b", "reviewer", "main", change("add-billing")),
				spawn(3, "c", "reviewer", "lead", change("add-auth")),
				spawn(4, "d", "tester", "main", change("add-auth")),
				spawn(5, "e", "reviewer", "main"),
			},
			map[string]want{"a": {[]string{"a"}, 1, "a"}, "b": {[]string{"b"}, 1, "b"}, "c": {[]string{"c"}, 1, "c"}, "d": {[]string{"d"}, 1, "d"}, "e": {[]string{"e"}, 1, "e"}},
			nil},
		{"corrected link moves the first member; the group takes the next id",
			[]event.Event{
				spawn(1, "w1", "worker", "main"), spawn(2, "w2", "worker", "main"), spawn(3, "w3", "worker", "main"),
				ev(4, event.KindMsgReport, "w1", `{"from":"w1","to":"lead"}`, parent("lead", "explicit")),
			},
			map[string]want{"w2": {[]string{"w2", "w3"}, 2, "w3"}, "w1": {[]string{"w1"}, 1, "w1"}},
			map[string]string{"w1": "w1", "w2": "w2", "w3": "w2"}},
		{"a moved agent joins the existing group of its new key",
			[]event.Event{
				spawn(1, "x", "worker", "lead"), spawn(2, "y", "worker", "main"),
				ev(3, event.KindMsgReport, "y", "", parent("lead", "explicit")),
			},
			map[string]want{"x": {[]string{"x", "y"}, 2, "y"}}, nil},
		{"last member leaves: the group is gone and its id starts the new key's group",
			[]event.Event{spawn(1, "t1", "tester", "main"), ev(2, event.KindToolPre, "t1", `{"tool":"Bash"}`, change("add-auth"))},
			map[string]want{"t1": {[]string{"t1"}, 1, "t1"}}, nil},
		{"no type, no parent, or main: no group",
			[]event.Event{
				ev(1, event.KindAgentSpawn, "u1", "", parent("main", "unknown")),
				ev(2, event.KindAgentSpawn, "n1", "", agentType("helper")),
				ev(3, event.KindSessionStart, event.MainAgentID, "", agentType("orchestrator"), parent("lead", "explicit")),
			},
			map[string]want{}, map[string]string{"u1": "", "n1": "", "main": ""}},
		{"a type named later puts the agent in a group",
			[]event.Event{ev(1, event.KindAgentSpawn, "u1", "", parent("main", "unknown")), ev(2, event.KindToolPre, "u1", "", agentType("general-purpose"))},
			map[string]want{"u1": {[]string{"u1"}, 1, "u1"}}, nil},
		{"latest: equal started_at goes to the later member",
			[]event.Event{spawn(1, "p", "worker", "main", at(10)), spawn(2, "q", "worker", "main", at(10))},
			map[string]want{"p": {[]string{"p", "q"}, 2, "q"}}, nil},
		{"latest: a respawn with an earlier ts does not take it",
			[]event.Event{spawn(1, "p", "worker", "main", at(10)), spawn(2, "q", "worker", "main", at(20)), spawn(3, "p", "worker", "main", at(5))},
			map[string]want{"p": {[]string{"p", "q"}, 3, "q"}}, nil},
		{"latest: a respawn moves it back to an earlier member",
			[]event.Event{spawn(1, "p", "worker", "main"), spawn(2, "q", "worker", "main"), spawn(3, "p", "worker", "main")},
			map[string]want{"p": {[]string{"p", "q"}, 3, "p"}}, nil},
		{"unknown kinds and notes never regroup (NFR-07)",
			[]event.Event{
				spawn(1, "w1", "worker", "main"),
				ev(2, "agent.retarget", "w1", "", parent("lead", "explicit")),
				ev(3, event.KindNote, "w1", `{"type":"turn_end"}`, parent("lead", "explicit"), change("add-auth")),
			},
			map[string]want{"w1": {[]string{"w1"}, 1, "w1"}}, nil},
		{"non-spawn events keep runs and latest",
			[]event.Event{spawn(1, "p", "worker", "main"), spawn(2, "q", "worker", "main"), ev(3, event.KindToolPre, "p", `{"tool":"Bash"}`), ev(4, event.KindAgentStop, "p", "")},
			map[string]want{"p": {[]string{"p", "q"}, 2, "q"}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Fold(tt.events)
			checkGroups(t, s)
			if len(s.Groups) != len(tt.groups) {
				t.Errorf("groups = %v, want %d", keys(s.Groups), len(tt.groups))
			}
			for id, w := range tt.groups {
				g := s.Groups[id]
				if g == nil {
					t.Errorf("group %q missing; groups %v", id, keys(s.Groups))
					continue
				}
				if !reflect.DeepEqual(g.Agents, w.agents) || g.Runs != w.runs || g.Latest != w.latest {
					t.Errorf("group %s = %v runs %d latest %s; want %v runs %d latest %s", id, g.Agents, g.Runs, g.Latest, w.agents, w.runs, w.latest)
				}
			}
			for a, g := range tt.member {
				if got := agentOf(t, s, a).Group; got != g {
					t.Errorf("agent %s group = %q, want %q", a, got, g)
				}
			}
		})
	}
}

// TestRunGroupsCappedAgent (FR-32): an agent the cap refused joins no group.
func TestRunGroupsCappedAgent(t *testing.T) {
	var events []event.Event
	for i := 0; i < MaxAgents+2; i++ {
		events = append(events, spawn(i, fmt.Sprintf("ag-%04d", i), "worker", "main"))
	}
	s := Fold(events)
	checkGroups(t, s)
	g := s.Groups["ag-0000"]
	if len(s.Groups) != 1 || g == nil || len(g.Agents) != MaxAgents || g.Runs != MaxAgents || g.Latest != fmt.Sprintf("ag-%04d", MaxAgents-1) {
		t.Fatalf("groups %v; ag-0000 = %+v", keys(s.Groups), g)
	}
}

// TestRunGroupsAfterDecode (FR-32, FR-83): a State decoded from JSON folds on exactly like
// the live one, and a stale group reference in a hand-built state is read
// as no group.
func TestRunGroupsAfterDecode(t *testing.T) {
	live := fold(spawn(1, "w1", "worker", "main"), spawn(2, "w2", "worker", "main"))
	b, err := json.Marshal(live)
	if err != nil {
		t.Fatal(err)
	}
	var back State
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	next := ev(3, event.KindMsgReport, "w1", "", parent("lead", "explicit"))
	got, want := Apply(back, next), Apply(live, next)
	if encode(t, got) != encode(t, want) {
		t.Errorf("decoded state folds differently:\n got %s\nwant %s", encode(t, got), encode(t, want))
	}
	checkGroups(t, got)

	stale := fold(spawn(1, "w1", "worker", "main"))
	stale.Agents["w1"].Group = "gone"
	stale.Groups = nil
	stale = Apply(stale, ev(2, event.KindToolPre, "w1", ""))
	checkGroups(t, stale)
	if stale.Agents["w1"].Group != "w1" {
		t.Errorf("stale reference: group %q, want w1", stale.Agents["w1"].Group)
	}

	// Two groups with one key (only a hand-built state): the smaller id is
	// joined, every time.
	for i := 0; i < 20; i++ {
		dup := fold(spawn(1, "a", "worker", "main"))
		dup.Groups["z"] = &Group{ID: "z", ParentID: "main", Type: "worker", Agents: []string{}}
		dup = Apply(dup, spawn(2, "b", "worker", "main"))
		if dup.Agents["b"].Group != "a" {
			t.Fatalf("duplicate key: b joined %q, want a", dup.Agents["b"].Group)
		}
	}
}

// TestRunGroupsClone (FR-32): groups in a clone are independent of the original.
func TestRunGroupsClone(t *testing.T) {
	orig := fold(spawn(1, "w1", "worker", "main"), spawn(2, "w2", "worker", "main"))
	want := encode(t, orig)
	snap := orig.Clone()
	next := Apply(orig, spawn(3, "w3", "worker", "main"))
	next = Apply(next, ev(4, event.KindMsgReport, "w1", "", parent("lead", "explicit")))
	if encode(t, snap) != want {
		t.Error("applying to the original changed the clone's groups")
	}
	c := next.Clone()
	before := encode(t, next)
	_ = Apply(c, spawn(5, "w4", "worker", "main"))
	if encode(t, next) != before {
		t.Error("applying to a clone changed the original's groups")
	}
	checkGroups(t, next)
	// Member lists are copied, never shared: an in-place edit of one state's
	// list (a slices.Delete in leave would be one) must not show in a
	// snapshot that another goroutine encodes (/v1/state).
	snap = next.Clone()
	n := 0
	for _, g := range next.Groups {
		for i := range g.Agents {
			g.Agents[i] = "edited"
			n++
		}
	}
	if n == 0 {
		t.Fatal("no group members to edit")
	}
	for id, g := range snap.Groups {
		for _, m := range g.Agents {
			if m == "edited" {
				t.Fatalf("FR-32: clone's group %s shares its member list with the original", id)
			}
		}
	}
}

// BenchmarkRunGroupSpawns (FR-32) is the run-grouping worst case: every event is a
// spawn of a member of one group at the agent cap, so each recounts 512
// members.
func BenchmarkRunGroupSpawns(b *testing.B) {
	const n = 100_000
	events := make([]event.Event, 0, n)
	for i := 0; i < n; i++ {
		events = append(events, spawn(i, fmt.Sprintf("ag-%04d", i%MaxAgents), "worker", "main"))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s := Fold(events)
		if g := s.Groups["ag-0000"]; g == nil || g.Runs != n {
			b.Fatalf("group = %+v", g)
		}
	}
}

// TestRunGroupsRandomWalk (FR-32) applies random spawns, stops, tool calls and link
// changes, with ts sometimes going backwards, and checks the group
// invariants after every event, so the O(1) respawn path and the moves
// always agree with a full recount.
func TestRunGroupsRandomWalk(t *testing.T) {
	r := rand.New(rand.NewPCG(32, 7))
	pick := func(xs ...string) string { return xs[r.IntN(len(xs))] }
	for walk := 0; walk < 50; walk++ {
		s := New()
		for n := 0; n < 300; n++ {
			agent := fmt.Sprintf("a%d", r.IntN(10))
			opts := []func(*event.Event){at(n*10 - r.IntN(40))}
			if r.IntN(3) == 0 {
				opts = append(opts, parent(pick("main", "a1", "a2"), pick("inferred", "explicit")))
			}
			if r.IntN(3) == 0 {
				opts = append(opts, agentType(pick("worker", "reviewer")))
			}
			if r.IntN(4) == 0 {
				opts = append(opts, change(pick("add-auth", "add-billing")))
			}
			k := []event.Kind{event.KindAgentSpawn, event.KindAgentStop, event.KindToolPre, event.KindMsgReport, event.KindNote}[r.IntN(5)]
			s = Apply(s, ev(n, k, agent, "", opts...))
			checkGroups(t, s)
			if t.Failed() {
				t.Fatalf("walk %d, event %d (%s %s)", walk, n, k, agent)
			}
		}
	}
}
