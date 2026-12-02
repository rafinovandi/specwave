package project

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// FR-22: a CLI stage status replaces what was there, so a stage an agent
// signal showed running is done once the CLI says its artifact is done.
func TestChangeSyncReplacesInferredStage_FR22(t *testing.T) {
	s := fold(ev(1, event.KindSessionStart, "main", `{}`, change("add-auth")))
	s.Changes["add-auth"].Stages["design"] = event.StatusRunning // as an agent signal would set it
	s = Apply(s, ev(2, event.KindChangeSync, "main", `{"stages":{"design":"done","tasks":"blocked"}}`, change("add-auth")))
	got := s.Changes["add-auth"].Stages
	if got["design"] != event.StatusDone || got["tasks"] != event.StatusBlocked {
		t.Errorf("stages = %v", got)
	}
}

// A queued report never lowers a running stage; done, blocked and failed do.
func TestChangeSyncQueuedKeepsRunning(t *testing.T) {
	for _, tt := range []struct{ report, want string }{
		{"queued", "running"}, {"done", "done"}, {"blocked", "blocked"}, {"failed", "failed"}, {"running", "running"},
	} {
		s := fold(ev(1, event.KindChangeSync, "main", `{"stages":{"apply":"running"}}`, change("c")))
		s = Apply(s, ev(2, event.KindChangeSync, "main", fmt.Sprintf(`{"stages":{"apply":%q}}`, tt.report), change("c")))
		if got := s.Changes["c"].Stages["apply"]; string(got) != tt.want {
			t.Errorf("running then %s = %s, want %s", tt.report, got, tt.want)
		}
	}
	// queued does replace done: the artifact was removed.
	s := fold(ev(1, event.KindChangeSync, "main", `{"stages":{"design":"done"}}`, change("c")),
		ev(2, event.KindChangeSync, "main", `{"stages":{"design":"queued"}}`, change("c")))
	if s.Changes["c"].Stages["design"] != event.StatusQueued {
		t.Errorf("done then queued = %s", s.Changes["c"].Stages["design"])
	}
}

// FR-24: archived marks the change and its archive stage.
func TestChangeSyncArchived_FR24(t *testing.T) {
	s := fold(ev(1, event.KindChangeSync, "main", `{"completedTasks":8,"totalTasks":8,"archived":true}`, change("add-auth")))
	c := s.Changes["add-auth"]
	if !c.Archived || c.Stages["archive"] != event.StatusDone || c.CompletedTasks != 8 || c.TotalTasks != 8 {
		t.Errorf("change = %+v", c)
	}
}

// FR-25, FR-26: the session status replaces whole; a non-object is ignored.
func TestChangeSyncOpenSpecStatus_FR25(t *testing.T) {
	s := fold(ev(1, event.KindChangeSync, "main", `{"openspec":{"state":"unavailable","reason":"cli_missing"}}`))
	want := OpenSpecStatus{State: "unavailable", Reason: "cli_missing"}
	if s.OpenSpec != want {
		t.Fatalf("openspec = %+v", s.OpenSpec)
	}
	if len(s.Changes) != 0 {
		t.Errorf("a session-level sync created changes: %v", keys(s.Changes))
	}
	s = Apply(s, ev(2, event.KindChangeSync, "main", `{"openspec":"x"}`))
	s = Apply(s, ev(3, event.KindChangeSync, "main", `{"openspec":null}`))
	if s.OpenSpec != want {
		t.Errorf("a non-object replaced the status: %+v", s.OpenSpec)
	}
	s = Apply(s, ev(4, event.KindChangeSync, "main", `{"openspec":{"state":"available","version":"3.0.0","notice":"version_above_tested"}}`))
	if s.OpenSpec != (OpenSpecStatus{State: "available", Version: "3.0.0", Notice: "version_above_tested"}) {
		t.Errorf("replace whole: %+v", s.OpenSpec)
	}
}

// A change the cap refused takes no change members, and nothing panics.
func TestChangeSyncBeyondChangeCap(t *testing.T) {
	var evs []event.Event
	for i := 0; i <= MaxChanges; i++ {
		evs = append(evs, ev(i, event.KindChangeSync, "main", `{"completedTasks":1}`, change(fmt.Sprintf("c-%04d", i))))
	}
	s := fold(evs...)
	if len(s.Changes) != MaxChanges || s.Dropped.Changes != 1 {
		t.Errorf("changes = %d, dropped = %d", len(s.Changes), s.Dropped.Changes)
	}
}

// A hand-built change with nil stages does not panic.
func TestChangeSyncNilStages(t *testing.T) {
	s := New()
	s.Changes["c"] = &Change{ID: "c"}
	s = Apply(s, ev(1, event.KindChangeSync, "main", `{"stages":{"propose":"done"}}`, change("c")))
	if s.Changes["c"].Stages["propose"] != event.StatusDone {
		t.Errorf("stages = %v", s.Changes["c"].Stages)
	}
}

// Clone keeps the status and does not share change state with the original.
func TestChangeSyncCloneIsolated(t *testing.T) {
	s := fold(ev(1, event.KindChangeSync, "main", `{"openspec":{"state":"available"},"stages":{"apply":"running"}}`, change("c")))
	snap := s.Clone()
	s = Apply(s, ev(2, event.KindChangeSync, "main", `{"openspec":{"state":"unavailable"},"stages":{"apply":"done"}}`, change("c")))
	if snap.OpenSpec.State != "available" || snap.Changes["c"].Stages["apply"] != event.StatusRunning {
		t.Errorf("snapshot changed: %+v %v", snap.OpenSpec, snap.Changes["c"].Stages)
	}
}

// FR-22: inference never replaces what the CLI settled, and the CLI replaces
// inference.
func TestStageEventsInferredCLIWins_FR22(t *testing.T) {
	stage := func(n int, k event.Kind, id, status string) event.Event {
		return ev(n, k, "main", `{"source":"skill"}`, change("add-auth"), func(e *event.Event) { e.Stage = &event.Stage{ID: id, Status: status} })
	}
	s := fold(
		stage(1, event.KindStageEnter, "design", "running"),
		stage(2, event.KindStageEnter, "propose", "running"),
		ev(3, event.KindChangeSync, "main", `{"stages":{"propose":"done","design":"done","tasks":"blocked","specs":"queued"}}`, change("add-auth")),
		stage(4, event.KindStageEnter, "propose", "running"), // late skill signal
		stage(5, event.KindStageEnter, "tasks", "running"),
		stage(6, event.KindStageEnter, "specs", "running"),
		stage(7, event.KindStageExit, "archive", "done"),
	)
	got := s.Changes["add-auth"].Stages
	want := map[string]StageStatus{"propose": "done", "design": "done", "tasks": "blocked", "specs": "running", "archive": "done"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("stages[%s] = %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
}

// A state decoded from JSON folds stage events like the live one: no hidden
// record of who set a status.
func TestStageEventsSurviveJSONRoundTrip(t *testing.T) {
	live := fold(ev(1, event.KindChangeSync, "main", `{"stages":{"propose":"done"}}`, change("c")))
	var decoded State
	if err := json.Unmarshal([]byte(encode(t, live)), &decoded); err != nil {
		t.Fatal(err)
	}
	e := ev(2, event.KindStageEnter, "main", `{}`, change("c"), func(e *event.Event) { e.Stage = &event.Stage{ID: "propose", Status: "running"} })
	if a, b := encode(t, Apply(live, e)), encode(t, Apply(decoded, e)); a != b {
		t.Errorf("live and decoded diverge:\n%s\n%s", a, b)
	}
}

func TestStageEventsIgnoredWhenInvalid(t *testing.T) {
	for name, mod := range map[string]func(*event.Event){
		"no stage":       func(e *event.Event) { e.Stage = nil },
		"unknown id":     func(e *event.Event) { e.Stage = &event.Stage{ID: "bogus", Status: "running"} },
		"unknown status": func(e *event.Event) { e.Stage = &event.Stage{ID: "apply", Status: "paused"} },
		"no change":      func(e *event.Event) { e.ChangeID = "" },
	} {
		e := ev(1, event.KindStageEnter, "main", `{}`, change("c"), func(e *event.Event) { e.Stage = &event.Stage{ID: "apply", Status: "running"} }, mod)
		s := Apply(New(), e)
		if c := s.Changes["c"]; c != nil && len(c.Stages) != 0 {
			t.Errorf("%s: stages = %v", name, c.Stages)
		}
	}
}

// FR-23, NFR-07: null is not a number or a boolean, so a null member leaves
// the field as it was (json.Unmarshal of null into a float64 or bool is a
// no-op with no error, so the helpers must check it first).
func TestChangeSyncNullMembersIgnored_FR23(t *testing.T) {
	s := fold(ev(1, event.KindChangeSync, "main", `{"completedTasks":3,"totalTasks":8,"archived":true}`, change("c")),
		ev(2, event.KindChangeSync, "main", `{"completedTasks":null,"totalTasks":null,"archived":null}`, change("c")))
	c := s.Changes["c"]
	if c.CompletedTasks != 3 || c.TotalTasks != 8 || !c.Archived || c.Stages["archive"] != event.StatusDone {
		t.Errorf("null members changed the change: %+v", c)
	}
}

// FR-33: change.sync is the poller's result, not agent activity, so it
// creates no agent and never moves an agent to a change.
func TestChangeSyncLeavesAgentAlone_FR33(t *testing.T) {
	s := fold(ev(1, event.KindSessionStart, "main", `{}`),
		ev(2, event.KindChangeSync, "main", `{"completedTasks":1}`, change("add-search")),
		ev(3, event.KindChangeSync, "main", `{"completedTasks":2}`, change("add-billing")))
	if got := s.Agents["main"].ChangeID; got != "" {
		t.Errorf("main.change_id = %q, want Unassigned", got)
	}
	if len(s.Changes) != 2 || s.Changes["add-billing"].CompletedTasks != 2 {
		t.Errorf("changes = %+v", s.Changes)
	}
	// With no other event, a change.sync creates no agent either.
	s = fold(ev(1, event.KindChangeSync, "main", `{}`, change("c")))
	if len(s.Agents) != 0 {
		t.Errorf("agents = %v, want none", s.Agents)
	}
	// A stage event is an agent signal: it still associates the agent.
	s = Apply(s, ev(2, event.KindStageEnter, "main", `{}`, change("c")))
	if s.Agents["main"].ChangeID != "c" {
		t.Errorf("stage.enter did not associate main: %+v", s.Agents["main"])
	}
}

// FR-74: the CLI's status word is kept on the change as text, replaced only by
// another string; a missing, null, or non-string member leaves it, an older
// log (no status at all) reads "", and a 300-character word is cut to 256.
func TestChangeSyncStatus_FR74(t *testing.T) {
	s := fold(ev(1, event.KindChangeSync, "main", `{"completedTasks":3,"totalTasks":8}`, change("c")))
	if got := s.Changes["c"].Status; got != "" {
		t.Fatalf("a log with no status reads %q, want empty", got)
	}
	s = Apply(s, ev(2, event.KindChangeSync, "main", `{"status":"in-progress"}`, change("c")))
	for _, ignored := range []string{`{}`, `{"status":null}`, `{"status":7}`, `{"status":["complete"]}`, `{"status":{"a":1}}`, `{"status":true}`} {
		s = Apply(s, ev(3, event.KindChangeSync, "main", ignored, change("c")))
		if got := s.Changes["c"].Status; got != "in-progress" {
			t.Fatalf("%s changed status to %q", ignored, got)
		}
	}
	s = Apply(s, ev(4, event.KindChangeSync, "main", `{"status":"complete"}`, change("c")))
	if got := s.Changes["c"].Status; got != "complete" {
		t.Errorf("status = %q, want complete", got)
	}
	s = Apply(s, ev(5, event.KindChangeSync, "main", `{"status":""}`, change("c")))
	if got := s.Changes["c"].Status; got != "" {
		t.Errorf("an empty string sets status to %q", got)
	}
	long := make([]rune, 300)
	for i := range long {
		long[i] = 'é'
	}
	s = Apply(s, ev(6, event.KindChangeSync, "main", fmt.Sprintf(`{"status":%q}`, string(long)), change("c")))
	if got := []rune(s.Changes["c"].Status); len(got) != MaxIdentText {
		t.Errorf("status has %d code points, want %d", len(got), MaxIdentText)
	}
	// The session-level sync (no change) and stage events never touch it.
	s = Apply(s, ev(7, event.KindChangeSync, "main", `{"status":"x","openspec":{"state":"available"}}`))
	if len(s.Changes) != 1 {
		t.Errorf("a session-level sync created changes: %v", keys(s.Changes))
	}
}

// The status survives Clone and the JSON round trip of /v1/state.
func TestChangeStatusCloneAndJSON_FR74(t *testing.T) {
	s := fold(ev(1, event.KindChangeSync, "main", `{"status":"no-tasks"}`, change("c")))
	cl := s.Clone()
	s.Changes["c"].Status = "changed"
	if cl.Changes["c"].Status != "no-tasks" {
		t.Errorf("clone shares the change: %q", cl.Changes["c"].Status)
	}
	b, err := json.Marshal(cl)
	if err != nil {
		t.Fatal(err)
	}
	var back State
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Changes["c"].Status != "no-tasks" {
		t.Errorf("round trip = %q", back.Changes["c"].Status)
	}
}
