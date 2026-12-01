package project

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

func wf(n int, payload string) event.Event { return ev(n, event.KindWorkflowRun, "main", payload) }

// TestWorkflowRunStatus is the workflow.run status machine (FR-36, design
// "run status machine").
func TestWorkflowRunStatus(t *testing.T) {
	launch := wf(1, `{"run_id":"wf_1","task_id":"w1","name":"review-changes","summary":"Review","status":"launched"}`)
	tests := []struct {
		name    string
		events  []event.Event
		status  string
		ended   int // ms after t0 of ended_at, -1 for null
		missing bool
	}{
		{"launched shows running", []event.Event{launch}, WorkflowRunning, -1, false},
		{"done sets ended_at", []event.Event{launch, wf(5, `{"run_id":"wf_1","status":"done"}`)}, WorkflowDone, 5, false},
		{"failed sets ended_at", []event.Event{launch, wf(6, `{"run_id":"wf_1","status":"failed","error":"boom"}`)}, WorkflowFailed, 6, false},
		{"failed at launch", []event.Event{wf(2, `{"run_id":"wf_1","status":"failed","error":"check failed"}`)}, WorkflowFailed, 2, false},
		{"unknown keeps ended_at null", []event.Event{launch, wf(3, `{"run_id":"wf_1","status":"unknown"}`)}, WorkflowUnknown, -1, false},
		{"unknown then failed", []event.Event{launch, wf(3, `{"run_id":"wf_1","status":"unknown"}`), wf(4, `{"run_id":"wf_1","status":"failed"}`)}, WorkflowFailed, 4, false},
		{"session end without signal: unknown", []event.Event{launch, ev(9, event.KindSessionEnd, "main", `{}`)}, WorkflowUnknown, -1, false},
		{"session end keeps done", []event.Event{launch, wf(5, `{"run_id":"wf_1","status":"done"}`), ev(9, event.KindSessionEnd, "main", `{}`)}, WorkflowDone, 5, false},
		{"bad status ignored", []event.Event{launch, wf(5, `{"run_id":"wf_1","status":"completed"}`)}, WorkflowRunning, -1, false},
		{"no run id ignored", []event.Event{wf(5, `{"status":"done"}`)}, "", 0, true},
		{"bad status creates nothing", []event.Event{wf(5, `{"run_id":"wf_1","status":"x"}`)}, "", 0, true},
		{"not an object", []event.Event{wf(5, `[1]`)}, "", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Fold(tt.events)
			w := s.Workflows["wf_1"]
			if tt.missing {
				if len(s.Workflows) != 0 {
					t.Fatalf("runs %v, want none", s.Workflows)
				}
				return
			}
			if w == nil {
				t.Fatal("run not projected")
			}
			if w.Status != tt.status {
				t.Errorf("status %q, want %q", w.Status, tt.status)
			}
			if tt.ended < 0 && !w.EndedAt.IsZero() {
				t.Errorf("ended_at %v, want null", w.EndedAt)
			}
			if tt.ended >= 0 && !w.EndedAt.Equal(t0.Add(time.Duration(tt.ended)*time.Millisecond)) {
				t.Errorf("ended_at %v, want t0+%dms", w.EndedAt, tt.ended)
			}
		})
	}
	s := Fold([]event.Event{launch})
	want := WorkflowRun{RunID: "wf_1", TaskID: "w1", Name: "review-changes", Summary: "Review", Status: WorkflowRunning,
		AgentID: "main", Members: []string{}, StartedAt: Time{launch.TS}}
	if got := *s.Workflows["wf_1"]; !reflect.DeepEqual(got, want) {
		t.Errorf("run %+v\nwant %+v", got, want)
	}
	// A relaunch report clears ended_at and keeps fields not resent.
	s = Fold([]event.Event{launch, wf(5, `{"run_id":"wf_1","status":"done"}`), wf(7, `{"run_id":"wf_1","status":"running"}`)})
	if w := s.Workflows["wf_1"]; w.Status != WorkflowRunning || !w.EndedAt.IsZero() || w.Name != "review-changes" {
		t.Errorf("rerun %+v", w)
	}
}

// TestWorkflowLinks: agents join a run only through workflow_run_id on
// agent.spawn or agent.stop naming a run in State (FR-37).
func TestWorkflowLinks(t *testing.T) {
	launch1 := wf(1, `{"run_id":"wf_1","status":"launched"}`)
	launch2 := wf(2, `{"run_id":"wf_2","status":"launched"}`)
	spawn := func(n int, agent, payload string) event.Event {
		return ev(n, event.KindAgentSpawn, agent, payload, agentType("workflow-subagent"))
	}
	stop := func(n int, agent, payload string) event.Event {
		return ev(n, event.KindAgentStop, agent, payload, agentType("workflow-subagent"))
	}
	tests := []struct {
		name    string
		events  []event.Event
		agent   [2]string           // a1's (workflow_run, workflow_link)
		members map[string][]string // per run
	}{
		{"inferred at spawn", []event.Event{launch1, spawn(3, "a1", `{"workflow_run_id":"wf_1","workflow_link":"inferred"}`)},
			[2]string{"wf_1", "inferred"}, map[string][]string{"wf_1": {"a1"}}},
		{"explicit at stop upgrades", []event.Event{launch1, spawn(3, "a1", `{"workflow_run_id":"wf_1","workflow_link":"inferred"}`),
			stop(4, "a1", `{"workflow_run_id":"wf_1","workflow_link":"explicit"}`)},
			[2]string{"wf_1", "explicit"}, map[string][]string{"wf_1": {"a1"}}},
		{"explicit moves a wrong inference", []event.Event{launch1, launch2, spawn(3, "a1", `{"workflow_run_id":"wf_1","workflow_link":"inferred"}`),
			stop(4, "a1", `{"workflow_run_id":"wf_2","workflow_link":"explicit"}`)},
			[2]string{"wf_2", "explicit"}, map[string][]string{"wf_1": {}, "wf_2": {"a1"}}},
		{"inferred never replaces explicit", []event.Event{launch1, launch2, stop(3, "a1", `{"workflow_run_id":"wf_1","workflow_link":"explicit"}`),
			spawn(4, "a1", `{"workflow_run_id":"wf_2","workflow_link":"inferred"}`)},
			[2]string{"wf_1", "explicit"}, map[string][]string{"wf_1": {"a1"}, "wf_2": {}}},
		{"unknown run: no link", []event.Event{launch1, spawn(3, "a1", `{"workflow_run_id":"wf_9","workflow_link":"explicit"}`)},
			[2]string{"", ""}, map[string][]string{"wf_1": {}}},
		{"bad link source: no link", []event.Event{launch1, spawn(3, "a1", `{"workflow_run_id":"wf_1","workflow_link":"guess"}`)},
			[2]string{"", ""}, map[string][]string{"wf_1": {}}},
		{"no workflow keys", []event.Event{launch1, spawn(3, "a1", `{}`)},
			[2]string{"", ""}, map[string][]string{"wf_1": {}}},
		{"link before launch: none", []event.Event{spawn(1, "a1", `{"workflow_run_id":"wf_1","workflow_link":"explicit"}`), launch1},
			[2]string{"", ""}, map[string][]string{"wf_1": {}}},
		{"repeat keeps one member", []event.Event{launch1, spawn(3, "a1", `{"workflow_run_id":"wf_1","workflow_link":"inferred"}`),
			spawn(4, "a1", `{"workflow_run_id":"wf_1","workflow_link":"inferred"}`), stop(5, "a1", `{"workflow_run_id":"wf_1","workflow_link":"explicit"}`)},
			[2]string{"wf_1", "explicit"}, map[string][]string{"wf_1": {"a1"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Fold(tt.events)
			a := s.Agents["a1"]
			if a == nil {
				t.Fatal("a1 not projected")
			}
			if got := [2]string{a.WorkflowRun, a.WorkflowLink}; got != tt.agent {
				t.Errorf("a1 link %v, want %v", got, tt.agent)
			}
			for id, want := range tt.members {
				if got := s.Workflows[id].Members; !reflect.DeepEqual(got, want) {
					t.Errorf("%s members %v, want %v", id, got, want)
				}
			}
		})
	}
}

func TestWorkflowCap(t *testing.T) {
	var evs []event.Event
	for i := 0; i < MaxWorkflows+3; i++ {
		evs = append(evs, wf(i+1, fmt.Sprintf(`{"run_id":"wf_%d","status":"launched"}`, i)))
	}
	evs = append(evs, wf(MaxWorkflows+10, `{"run_id":"wf_0","status":"done"}`))
	s := Fold(evs)
	if len(s.Workflows) != MaxWorkflows || s.Dropped.Workflows != 3 {
		t.Errorf("%d runs, %d dropped; want %d, 3", len(s.Workflows), s.Dropped.Workflows, MaxWorkflows)
	}
	if s.Workflows["wf_0"].Status != WorkflowDone {
		t.Error("an existing run must still update at the cap")
	}
}

func TestWorkflowClone(t *testing.T) {
	s := Fold([]event.Event{
		wf(1, `{"run_id":"wf_1","status":"launched"}`),
		ev(2, event.KindAgentSpawn, "a1", `{"workflow_run_id":"wf_1","workflow_link":"inferred"}`),
	})
	c := s.Clone()
	c.Workflows["wf_1"].Members[0] = "zz"
	c.Workflows["wf_1"].Status = WorkflowDone
	if s.Workflows["wf_1"].Members[0] != "a1" || s.Workflows["wf_1"].Status != WorkflowRunning {
		t.Error("Clone shares workflow runs")
	}
	var zero State
	zero = Apply(zero, wf(1, `{"run_id":"wf_1","status":"launched"}`))
	if zero.Workflows["wf_1"] == nil {
		t.Error("zero State cannot take a run")
	}
}
