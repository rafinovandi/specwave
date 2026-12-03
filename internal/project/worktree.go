package project

import "github.com/santekno/specwave/internal/event"

// Worktree attribution (FR-75, add-worktree-labels). An agent's worktree
// comes from a worktree event naming its agent, or else from the cwd its
// own events report:
//
//   - worktree.create sets the event's agent's worktree to payload path and
//     its branch to payload branch ("" when absent), source explicit.
//   - worktree.remove marks every agent whose worktree is payload path (or,
//     with no path, the event's agent's worktree) as removed; the path and
//     branch stay, so the card can show the word "removed" (FR-85).
//   - agent.spawn, agent.stop, tool.pre, tool.post and tool.fail with a
//     payload cwd, once session.start has given the session root
//     (Session.Root: the first non-empty session.start cwd, which a later
//     resume or compaction session.start never moves), set an agent whose worktree is not explicit: a cwd
//     outside the root is the worktree; a cwd inside the root is one only
//     below a .worktrees/<name> or .claude/worktrees/<name> directory (where
//     Claude Code puts the worktrees it creates), and the worktree is that
//     <name> directory; the root itself and any other directory inside it
//     clear an inferred worktree. A new inferred worktree has no branch
//     (no Claude Code hook reports one) and is not removed.
//
// The rule runs on strings only: '/' and '\' both separate path elements,
// comparison is exact (case-sensitive), and nothing is read from disk or
// git, so the TypeScript reducer computes the same result.

// Worktree sources (Agent.WorktreeSource).
const (
	WorktreeExplicit = "explicit" // a worktree.create event named the agent
	WorktreeInferred = "inferred" // the agent's cwd
)

func applyWorktreeCreate(_ *State, _ event.Event, p payload, ag *Agent) {
	path := p.text("path")
	if ag == nil || path == "" {
		return
	}
	ag.Worktree = path
	ag.Branch = p.ident("branch")
	ag.WorktreeSource = WorktreeExplicit
	ag.WorktreeRemoved = false
}

func applyWorktreeRemove(s *State, _ event.Event, p payload, ag *Agent) {
	path := p.text("path")
	if path == "" && ag != nil {
		path = ag.Worktree
	}
	if path == "" {
		return
	}
	for _, a := range s.Agents {
		if a.Worktree == path {
			a.WorktreeRemoved = true
		}
	}
}

// attributeCwd applies the cwd rule above to ag.
func attributeCwd(s *State, p payload, ag *Agent) {
	if ag == nil || ag.WorktreeSource == WorktreeExplicit {
		return
	}
	cwd, root := p.text("cwd"), s.Session.Root
	if cwd == "" || root == "" {
		return
	}
	wt := worktreeOf(root, cwd)
	switch {
	case wt == "":
		if ag.WorktreeSource == WorktreeInferred {
			ag.Worktree, ag.Branch, ag.WorktreeSource, ag.WorktreeRemoved = "", "", "", false
		}
	case wt != ag.Worktree:
		ag.Worktree, ag.Branch, ag.WorktreeSource, ag.WorktreeRemoved = wt, "", WorktreeInferred, false
	}
}

func isPathSep(c byte) bool { return c == '/' || c == '\\' }

// worktreeOf returns the worktree a cwd lies in, given the session root, or
// "" for none (see the rule above).
func worktreeOf(root, cwd string) string {
	if cwd == root {
		return ""
	}
	start := len(root)
	switch {
	case len(cwd) <= len(root) || cwd[:len(root)] != root:
		return cwd // outside the root
	case isPathSep(root[len(root)-1]):
	case isPathSep(cwd[len(root)]):
		start++
	default:
		return cwd // a sibling such as /repo-2 for /repo
	}
	// Path elements below the root, each as its end offset in cwd.
	var names []string
	var ends []int
	for i := start; i <= len(cwd); i++ {
		if i == len(cwd) || isPathSep(cwd[i]) {
			if i > start {
				names = append(names, cwd[start:i])
				ends = append(ends, i)
			}
			start = i + 1
		}
	}
	for i, n := range names {
		if n == ".worktrees" && i+1 < len(names) {
			return cwd[:ends[i+1]]
		}
		if n == ".claude" && i+2 < len(names) && names[i+1] == "worktrees" {
			return cwd[:ends[i+2]]
		}
	}
	return ""
}
