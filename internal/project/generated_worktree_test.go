package project

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// Worktree goldens (add-worktree-labels, FR-75): the worktree rules of
// testdata/sessions/README.md, for the Go projector and the TypeScript
// reducer alike.
func init() {
	generated["worktree-six"] = worktreeSixEvents
	generated["worktree-rules"] = worktreeRulesEvents
}

const wtRoot = "/work/demo"

// wtAgentIDs are six sub-agent ids shaped like Claude Code's (17 hex).
var wtAgentIDs = []string{
	"a1c0d2e3f4051a2b3", "a2c0d2e3f4051a2b3", "a3c0d2e3f4051a2b3",
	"a4c0d2e3f4051a2b3", "a5c0d2e3f4051a2b3", "a6c0d2e3f4051a2b3",
}

// wtPathOf is where Claude Code puts the worktree of an isolation
// "worktree" sub-agent (recorded on 2.1.334).
func wtPathOf(id string) string { return wtRoot + "/.claude/worktrees/agent-" + id }

func wtTool(call, summary, cwd string) obj {
	return obj{"tool": "Bash", "call_id": call, "summary": summary, "cwd": cwd}
}

// worktreeSixEvents: six parallel sub-agents in six worktrees, the shape of
// a Claude Code session with isolation "worktree" agents: every label comes
// from cwd (no worktree hook is registered, ADR-030), so no agent has a
// branch. The orchestrator stays in the session root and gets no label.
func worktreeSixEvents() []event.Event {
	b := newLog('K', 19, "8e3f0c51-4d2b-4a6c-9c7e-b30000000d01")
	b.add(event.KindSessionStart, mainAgent, "", obj{"cwd": wtRoot, "permission_mode": "default"})
	for i, id := range wtAgentIDs {
		b.add(event.KindToolPre, mainAgent, "add-auth", obj{"tool": "Agent", "call_id": fmt.Sprintf("m%d", i), "summary": fmt.Sprintf("task %d", i+1), "cwd": wtRoot})
		b.add(event.KindAgentSpawn, sub(id, "backend-engineer"), "add-auth", obj{"cwd": wtPathOf(id)})
	}
	for i, id := range wtAgentIDs {
		b.add(event.KindToolPre, sub(id, "backend-engineer"), "add-auth", wtTool(fmt.Sprintf("c%d", i), "go test ./...", wtPathOf(id)))
	}
	for i, id := range wtAgentIDs[:3] {
		b.add(event.KindToolPost, sub(id, "backend-engineer"), "add-auth", wtTool(fmt.Sprintf("c%d", i), "go test ./...", wtPathOf(id)))
		b.add(event.KindAgentStop, sub(id, "backend-engineer"), "add-auth", obj{"exit": "done", "cwd": wtPathOf(id)})
	}
	b.add(event.KindToolPre, mainAgent, "add-auth", wtTool("m9", "git status", wtRoot))
	return b.out
}

// worktreeRulesEvents: every attribution rule, one agent per case.
func worktreeRulesEvents() []event.Event {
	b := newLog('M', 20, "8e3f0c51-4d2b-4a6c-9c7e-b30000000d02")
	r1, r2, r3 := sub("r1", "backend-engineer"), sub("r2", "frontend-engineer"), sub("r3", "qa-engineer")
	r4, r5, r6 := sub("r4", "docs-keeper"), sub("r5", "security-reviewer"), sub("r6", "release-engineer")
	// Before session.start the root is unknown: cwd changes nothing.
	b.add(event.KindToolPre, r1, "", wtTool("p0", "ls", "/work/demo/.worktrees/early"))
	b.add(event.KindSessionStart, mainAgent, "", obj{"cwd": wtRoot, "permission_mode": "default"})
	// r1: a .worktrees/<name> directory; a subdirectory of it keeps the
	// same worktree; a plain subdirectory of the root clears it; the root
	// keeps it clear.
	b.add(event.KindToolPre, r1, "", wtTool("p1", "ls", "/work/demo/.worktrees/task-1"))
	b.add(event.KindToolPost, r1, "", wtTool("p1", "ls", "/work/demo/.worktrees/task-1/web/src"))
	b.add(event.KindToolPre, r1, "", wtTool("p2", "pnpm test", "/work/demo/web"))
	b.add(event.KindToolPre, r1, "", wtTool("p3", "ls", wtRoot))
	// r2: outside the root (a sibling whose name starts with the root's)
	// is the worktree itself.
	b.add(event.KindToolPre, r2, "", wtTool("p4", "ls", "/work/demo-wt/task-2"))
	// r3: an explicit worktree with a branch (markup kept as text) wins over
	// a later cwd, and a later create replaces it.
	b.add(event.KindWorktreeCreate, r3, "", obj{"path": "/work/demo/.claude/worktrees/task-3", "branch": "feature/<b>x</b>"})
	b.add(event.KindToolPre, r3, "", wtTool("p5", "ls", wtRoot))
	b.add(event.KindToolPre, r3, "", wtTool("p6", "ls", "/elsewhere/task-3"))
	b.add(event.KindWorktreeCreate, r3, "", obj{"path": "/work/demo/.claude/worktrees/task-3b", "branch": "change/add-auth-3"})
	// r4: removed by another agent, by path; the same cwd later keeps it
	// removed, a new one replaces it.
	b.add(event.KindAgentSpawn, r4, "", obj{"cwd": "/work/demo/.claude/worktrees/task-4"})
	b.add(event.KindWorktreeRemove, mainAgent, "", obj{"path": "/work/demo/.claude/worktrees/task-4"})
	b.add(event.KindAgentStop, r4, "", obj{"exit": "done", "cwd": "/work/demo/.claude/worktrees/task-4"})
	// r5: explicit without a branch, removed with no path (its own); a
	// worktree.create with no path changes nothing.
	b.add(event.KindWorktreeCreate, r5, "", obj{"path": "/work/demo/.claude/worktrees/task-5"})
	b.add(event.KindWorktreeCreate, r5, "", obj{"branch": "ignored"})
	b.add(event.KindWorktreeRemove, r5, "", nil)
	// r6: removed, then moved to a new worktree: not removed any more; a
	// removal of a path nobody has changes nothing; .claude/worktrees with
	// no name below it is no worktree.
	b.add(event.KindToolPre, r6, "", wtTool("p7", "ls", "/work/demo/.claude/worktrees/task-6"))
	b.add(event.KindWorktreeRemove, mainAgent, "", obj{"path": "/work/demo/.claude/worktrees/task-6"})
	b.add(event.KindToolPre, r6, "", wtTool("p8", "ls", "/work/demo/.claude/worktrees/task-6b"))
	b.add(event.KindWorktreeRemove, mainAgent, "", obj{"path": "/work/demo/.claude/worktrees/nobody"})
	b.add(event.KindToolFail, r6, "", obj{"tool": "Bash", "call_id": "p8", "cwd": "/work/demo/.claude/worktrees"})
	// main stays at the root: no label.
	b.add(event.KindToolPre, mainAgent, "", wtTool("p9", "git status", wtRoot))
	// r3 again, last in the log so the final state shows it (FR-75 "or else
	// from the agent's cwd"): the replacing explicit worktree also wins over
	// a cwd outside the root and over one below .worktrees/.
	b.add(event.KindToolPre, r3, "", wtTool("p10", "ls", "/elsewhere/task-3c"))
	b.add(event.KindToolPost, r3, "", wtTool("p10", "ls", "/work/demo/.worktrees/task-3d"))
	// Root drift: a compaction or resume session.start reports the directory
	// the session is in now (after a cd, a subdirectory), yet the root stays
	// the first start's cwd. d1 in the root, d2 in a plain subdirectory: no
	// label; d3 in a subdirectory of a worktree: that worktree.
	d1, d2, d3 := sub("d1", "api-designer"), sub("d2", "data-engineer"), sub("d3", "perf-engineer")
	b.add(event.KindSessionStart, mainAgent, "", obj{"cwd": "/work/demo/web", "source": "compact"})
	b.add(event.KindAgentSpawn, d1, "", obj{"cwd": wtRoot})
	b.add(event.KindAgentSpawn, d2, "", obj{"cwd": "/work/demo/internal"})
	b.add(event.KindAgentSpawn, d3, "", obj{"cwd": "/work/demo/.claude/worktrees/task-d3/web"})
	// main enters a worktree, the session compacts there (session.start
	// with the worktree as cwd), main keeps working in it (still labelled),
	// then leaves it (no label), and d1 and d2 stay unlabelled.
	b.add(event.KindToolPost, mainAgent, "", wtTool("q1", "EnterWorktree", wtMainWorktree))
	b.add(event.KindSessionStart, mainAgent, "", obj{"cwd": wtMainWorktree, "source": "compact"})
	b.add(event.KindToolPre, mainAgent, "", wtTool(wtMainInWorktreeCall, "go test ./...", wtMainWorktree+"/internal"))
	b.add(event.KindToolPost, mainAgent, "", wtTool("q3", "ExitWorktree", wtRoot))
	b.add(event.KindToolPre, d1, "", wtTool("q4", "ls", wtRoot))
	b.add(event.KindToolPre, d2, "", wtTool("q5", "ls", "/work/demo/web"))
	return b.out
}

// The worktree main enters in worktree-rules, and the call it makes there
// after the compaction.
const (
	wtMainWorktree       = "/work/demo/.claude/worktrees/rec-wt"
	wtMainInWorktreeCall = "q2"
)

// TestWorktreeGoldens checks the worktree goldens against FR-75 directly,
// besides the exact match of TestGoldenSessions.
func TestWorktreeGoldens(t *testing.T) {
	type want struct {
		worktree, branch, source string
		removed                  bool
	}
	six := Fold(worktreeSixEvents())
	for _, id := range wtAgentIDs {
		ag := six.Agents[id]
		if ag == nil || ag.Worktree != wtPathOf(id) || ag.Branch != "" || ag.WorktreeSource != WorktreeInferred || ag.WorktreeRemoved {
			t.Errorf("six: agent %s = %+v", id, ag)
		}
	}
	if m := six.Agents[event.MainAgentID]; m.Worktree != "" || m.WorktreeSource != "" {
		t.Errorf("six: main has a worktree: %+v", m)
	}
	rules := Fold(worktreeRulesEvents())
	for id, w := range map[string]want{
		"r1":   {},
		"r2":   {"/work/demo-wt/task-2", "", WorktreeInferred, false},
		"r3":   {"/work/demo/.claude/worktrees/task-3b", "change/add-auth-3", WorktreeExplicit, false},
		"r4":   {"/work/demo/.claude/worktrees/task-4", "", WorktreeInferred, true},
		"r5":   {"/work/demo/.claude/worktrees/task-5", "", WorktreeExplicit, true},
		"r6":   {},
		"d1":   {},
		"d2":   {},
		"d3":   {"/work/demo/.claude/worktrees/task-d3", "", WorktreeInferred, false},
		"main": {},
	} {
		ag := rules.Agents[id]
		got := want{ag.Worktree, ag.Branch, ag.WorktreeSource, ag.WorktreeRemoved}
		if got != w {
			t.Errorf("rules: agent %s = %+v, want %+v", id, got, w)
		}
	}
	if rules.Session.Root != wtRoot || rules.Session.Cwd != wtMainWorktree {
		t.Errorf("rules: session root %q cwd %q, want root %q cwd %q", rules.Session.Root, rules.Session.Cwd, wtRoot, wtMainWorktree)
	}
	// Inside its worktree after the compaction, main is still labelled.
	evs := worktreeRulesEvents()
	s, found := New(), false
	for _, e := range evs {
		s = Apply(s, e)
		var p struct {
			CallID string `json:"call_id"`
		}
		if e.Kind != event.KindToolPre || json.Unmarshal(e.Payload, &p) != nil || p.CallID != wtMainInWorktreeCall {
			continue
		}
		found = true
		m := s.Agents[event.MainAgentID]
		if m.Worktree != wtMainWorktree || m.WorktreeSource != WorktreeInferred {
			t.Errorf("rules: main in its worktree after compaction: worktree %q source %q", m.Worktree, m.WorktreeSource)
		}
	}
	if !found {
		t.Fatal("rules: no main call in its worktree")
	}
}

// TestWorktreeOf covers the path rule, POSIX and Windows separators.
func TestWorktreeOf(t *testing.T) {
	for _, c := range []struct{ root, cwd, want string }{
		{"/repo", "/repo", ""},
		{"/repo", "/repo/web", ""},
		{"/repo", "/repo/.worktrees/task-3", "/repo/.worktrees/task-3"},
		{"/repo", "/repo/.worktrees/task-3/web/src", "/repo/.worktrees/task-3"},
		{"/repo", "/repo/.worktrees", ""},
		{"/repo", "/repo/.claude/worktrees/agent-1", "/repo/.claude/worktrees/agent-1"},
		{"/repo", "/repo/.claude/worktrees", ""},
		{"/repo", "/repo/.claude/x/worktrees/a", ""},
		{"/repo", "/repo/a/.worktrees/b", "/repo/a/.worktrees/b"},
		{"/repo", "/repo-2", "/repo-2"},
		{"/repo", "/rep", "/rep"},
		{"/repo", "/other/wt", "/other/wt"},
		{"/", "/x/.worktrees/y", "/x/.worktrees/y"},
		{"/", "/x", ""},
		{"/Repo", "/repo/.worktrees/a", "/repo/.worktrees/a"}, // case-sensitive: outside
		{`C:\repo`, `C:\repo\.claude\worktrees\add-auth-task-3`, `C:\repo\.claude\worktrees\add-auth-task-3`},
		{`C:\repo`, `C:\repo\web`, ""},
		{`C:\repo`, `D:\wt\task`, `D:\wt\task`},
		{`C:\`, `C:\.worktrees\a\b`, `C:\.worktrees\a`},
	} {
		if got := worktreeOf(c.root, c.cwd); got != c.want {
			t.Errorf("worktreeOf(%q, %q) = %q, want %q", c.root, c.cwd, got, c.want)
		}
	}
}
