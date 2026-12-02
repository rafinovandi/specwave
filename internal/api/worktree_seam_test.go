package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
)

const fixtures334 = "../../testdata/hooks/claude-code/2.1.334"

// TestHookWorktreeSeam (add-worktree-labels, FR-75, FR-13, ADR-030; user
// decision 2026-12-02): the payloads recorded on 2.1.334 around an
// orchestrator's EnterWorktree and ExitWorktree, posted through the real
// handler and pipeline. Each answer is 200 with {} (spec "Observational
// response"); the WorktreeCreate and WorktreeRemove payloads are logged as
// unknown_event notes, never worktree events; and the projection of the log
// labels the orchestrator with the worktree its cwd reported while it was in
// it, then clears the label when its cwd is the session root again.
func TestHookWorktreeSeam(t *testing.T) {
	it := newIngestT(t, nil)
	seq := []string{
		"session-start-enter-worktree.json",
		"worktree-create-enter-worktree.json",
		"post-tool-use-enter-worktree.json",
		"worktree-remove-exit-worktree.json",
		"post-tool-use-exit-worktree.json",
	}
	for _, name := range seq {
		b, err := os.ReadFile(filepath.Join(fixtures334, name))
		if err != nil {
			t.Fatal(err)
		}
		assertHookBody(t, it.post("/v1/hooks/claude-code", b, nil), "{}")
	}
	evs := it.logs(t)["00000000-0000-4000-8000-000000000015"]
	if got := noteTypes(t, evs); len(got) != 2 || got[0] != "unknown_event" || got[1] != "unknown_event" {
		t.Errorf("notes %v, want two unknown_event", got)
	}
	const wt = "/workspace/project/.claude/worktrees/rec-wt"
	var inWorktree bool
	for i, e := range evs {
		if e.Kind == event.KindWorktreeCreate || e.Kind == event.KindWorktreeRemove {
			t.Errorf("event %d is %s: a worktree hook must stay a note", i, e.Kind)
		}
		if e.Kind != event.KindToolPost {
			continue
		}
		s := project.Fold(evs[:i+1])
		main := s.Agents[event.MainAgentID]
		if main == nil {
			t.Fatalf("no main agent after event %d", i)
		}
		if !inWorktree {
			// After EnterWorktree: the orchestrator works in the worktree.
			if main.Worktree != wt || main.WorktreeSource != project.WorktreeInferred || main.Branch != "" {
				t.Errorf("after EnterWorktree: worktree %q source %q branch %q", main.Worktree, main.WorktreeSource, main.Branch)
			}
			inWorktree = true
			continue
		}
		// After ExitWorktree: back at the session root, no label.
		if main.Worktree != "" || main.WorktreeSource != "" {
			t.Errorf("after ExitWorktree: worktree %q source %q", main.Worktree, main.WorktreeSource)
		}
	}
	if !inWorktree {
		t.Error("no tool.post in the log")
	}
}
