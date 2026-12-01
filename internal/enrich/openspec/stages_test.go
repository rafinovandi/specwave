package openspec

import (
	"reflect"
	"testing"
)

func arts(spec ...string) []Artifact {
	var out []Artifact
	for i := 0; i+1 < len(spec); i += 2 {
		out = append(out, Artifact{ID: spec[i], Status: spec[i+1]})
	}
	return out
}

// FR-23: stage status from the artifact graph.
func TestStages_FR23(t *testing.T) {
	blockedTasks := arts("proposal", "done", "specs", "done", "design", "done", "tasks", "blocked")
	blockedTasks[3].MissingDeps = []string{"design"}
	tests := []struct {
		name      string
		c         ChangeStatus
		done, tot int
		counts    bool
		archived  bool
		want      map[string]string
	}{
		{"apply in progress, planning done",
			ChangeStatus{Artifacts: arts("proposal", "done", "specs", "done", "design", "done", "tasks", "done")}, 3, 8, true, false,
			map[string]string{"propose": "done", "specs": "done", "design": "done", "tasks": "done", "apply": "running"}},
		{"all tasks complete",
			ChangeStatus{Artifacts: arts("proposal", "done", "specs", "done", "design", "done", "tasks", "done")}, 8, 8, true, false,
			map[string]string{"propose": "done", "specs": "done", "design": "done", "tasks": "done", "apply": "done"}},
		{"tasks not started",
			ChangeStatus{Artifacts: arts("proposal", "done", "specs", "done", "design", "done", "tasks", "done")}, 0, 8, true, false,
			map[string]string{"propose": "done", "specs": "done", "design": "done", "tasks": "done", "apply": "queued"}},
		{"blocked artifact via missing deps",
			ChangeStatus{Artifacts: blockedTasks}, 0, 0, true, false,
			map[string]string{"propose": "done", "specs": "done", "design": "done", "tasks": "blocked", "apply": "queued"}},
		// Spec "Blocked artifact": missing dependencies alone make the stage
		// blocked, whatever status word comes with them (here one the CLI
		// does not print today).
		{"missing deps without the blocked word",
			ChangeStatus{Artifacts: []Artifact{{ID: "proposal", Status: "done"}, {ID: "tasks", Status: "pending", MissingDeps: []string{"design"}}}}, 0, 0, true, false,
			map[string]string{"propose": "done", "tasks": "blocked", "apply": "queued"}},
		{"ready artifacts are queued, blocked status word",
			ChangeStatus{Artifacts: arts("proposal", "done", "specs", "ready", "design", "ready", "tasks", "blocked")}, 0, 0, true, false,
			map[string]string{"propose": "done", "specs": "queued", "design": "queued", "tasks": "blocked", "apply": "queued"}},
		{"archived",
			ChangeStatus{Artifacts: arts("proposal", "done")}, 2, 2, true, true,
			map[string]string{"propose": "done", "apply": "done", "archive": "done"}},
		{"no counts: apply left out",
			ChangeStatus{Artifacts: arts("proposal", "done")}, 0, 0, false, false,
			map[string]string{"propose": "done"}},
		{"unknown artifacts and status words are left out",
			ChangeStatus{Artifacts: arts("proposal", "done", "spec-extra", "done", "design", "weird")}, 0, 5, true, false,
			map[string]string{"propose": "done", "apply": "queued"}},
		{"nothing known",
			ChangeStatus{}, 0, 0, true, false,
			map[string]string{"apply": "queued"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Stages(tt.c, tt.done, tt.tot, tt.counts, tt.archived)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Stages = %v, want %v", got, tt.want)
			}
		})
	}
}

// The recorded graphs map to the stages the scenarios describe.
func TestStagesFromFixtures(t *testing.T) {
	for _, v := range versions(t) {
		s, _ := DecodeStatus(fixture(t, v, "status-all.json"))
		l, _ := DecodeList(fixture(t, v, "list.json"))
		cnt := map[string]ListChange{}
		for _, c := range l.Changes {
			cnt[c.Name] = c
		}
		want := map[string]map[string]string{
			"add-auth":    {"propose": "done", "specs": "done", "design": "done", "tasks": "done", "apply": "running"},
			"add-billing": {"propose": "done", "specs": "queued", "design": "queued", "tasks": "blocked", "apply": "queued"},
			"add-search":  {"propose": "done", "specs": "done", "design": "queued", "tasks": "blocked", "apply": "queued"},
		}
		for _, c := range s.Changes {
			n := cnt[c.Name]
			got := Stages(c, n.CompletedTasks, n.TotalTasks, true, false)
			if !reflect.DeepEqual(got, want[c.Name]) {
				t.Errorf("%s %s: %v, want %v", v, c.Name, got, want[c.Name])
			}
		}
	}
}
