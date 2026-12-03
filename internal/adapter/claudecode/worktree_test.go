package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/event"
)

// Worktree labels (add-worktree-labels, FR-75, ADR-030): a sub-agent run with
// isolation "worktree" reports its worktree as cwd on every hook it fires
// (recorded on 2.1.334), and the adapter passes that cwd on, with capture on
// and off, as the neutral payload key cwd. No hook carries a branch.

const (
	wtRoot = "/workspace/project"
	wtPath = "/workspace/project/.claude/worktrees/agent-ad0c1dc064091e2ad"
)

// TestWorktreeCwdOnRecordedFixtures: each recorded 2.1.334 payload maps to
// one event whose payload cwd is the recorded cwd (the worktree for the
// sub-agent's events, the root for the orchestrator's), and no payload has
// a branch key. Spec scenario "Attribution from cwd" (adapter half).
func TestWorktreeCwdOnRecordedFixtures(t *testing.T) {
	cases := []struct {
		file  string
		kind  event.Kind
		agent string
		cwd   string
	}{
		{"session-start-worktree-root.json", event.KindSessionStart, event.MainAgentID, wtRoot},
		{"pre-tool-use-bash-main-root.json", event.KindToolPre, event.MainAgentID, wtRoot},
		{"pre-tool-use-agent-isolation-worktree.json", event.KindToolPre, event.MainAgentID, wtRoot},
		{"subagent-start-worktree.json", event.KindAgentSpawn, "ad0c1dc064091e2ad", wtPath},
		{"pre-tool-use-bash-worktree.json", event.KindToolPre, "ad0c1dc064091e2ad", wtPath},
		{"post-tool-use-bash-worktree.json", event.KindToolPost, "ad0c1dc064091e2ad", wtPath},
		{"subagent-stop-worktree.json", event.KindAgentStop, "ad0c1dc064091e2ad", wtPath},
		{"post-tool-use-agent-isolation-worktree.json", event.KindToolPost, event.MainAgentID, wtRoot},
	}
	m := adapter.Meta{Now: fixedNow, HarnessVersion: "2.1.334"}
	for _, c := range cases {
		raw, err := os.ReadFile(filepath.Join(hooksRoot, "2.1.334", c.file))
		if err != nil {
			t.Fatal(err)
		}
		for _, capture := range []bool{true, false} {
			evs := mustNormalize(t, newTest(capture), raw, m)
			var got *event.Event
			for i := range evs {
				if evs[i].Kind == c.kind {
					got = &evs[i]
				}
			}
			if got == nil {
				t.Fatalf("%s: no %s in %d events", c.file, c.kind, len(evs))
			}
			agent := got.Agent.ID
			if agent == "" {
				agent = event.MainAgentID
			}
			if agent != c.agent {
				t.Errorf("%s: agent %q, want %q", c.file, agent, c.agent)
			}
			p := payloadOf(t, *got)
			if p["cwd"] != c.cwd {
				t.Errorf("%s capture=%v: cwd %v, want %q", c.file, capture, p["cwd"], c.cwd)
			}
			if _, ok := p["branch"]; ok {
				t.Errorf("%s: payload has a branch: %v", c.file, p)
			}
		}
	}
}

// TestWorktreeCwdRejected: a cwd that is not an absolute, clean path is left
// out of the tool, spawn, and stop payloads, as for session.start.
func TestWorktreeCwdRejected(t *testing.T) {
	m := adapter.Meta{Now: fixedNow, HarnessVersion: "2.1.334"}
	for _, file := range []string{"pre-tool-use-bash-worktree.json", "subagent-start-worktree.json", "subagent-stop-worktree.json"} {
		raw, err := os.ReadFile(filepath.Join(hooksRoot, "2.1.334", file))
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"relative/dir", wtPath + "/../x", wtPath + "/", "", "/w/\x1b[31m"} {
			evs := mustNormalize(t, newTest(true), withFields(t, raw, map[string]any{"cwd": bad}), m)
			if p := payloadOf(t, evs[0]); p["cwd"] != nil {
				t.Errorf("%s cwd %q kept: %v", file, bad, p["cwd"])
			}
		}
	}
}

// TestWorktreeHooksStayUnknown: the plugin never registers WorktreeCreate or
// WorktreeRemove (ADR-030); a payload that does arrive stays an
// unknown_event note with the raw input (FR-13), never a worktree event, with
// capture on and off (user decision 2026-12-02). The payloads are the ones
// recorded on 2.1.334 through a throwaway WorktreeCreate/WorktreeRemove hook:
// WorktreeCreate has only name (no path, no branch, no agent_id, even for a
// sub-agent's worktree) and WorktreeRemove only worktree_path.
func TestWorktreeHooksStayUnknown(t *testing.T) {
	for _, c := range []struct{ file, hook string }{
		{"worktree-create-subagent.json", "WorktreeCreate"},
		{"worktree-create-enter-worktree.json", "WorktreeCreate"},
		{"worktree-remove-exit-worktree.json", "WorktreeRemove"},
	} {
		raw, err := os.ReadFile(filepath.Join(hooksRoot, "2.1.334", c.file))
		if err != nil {
			t.Fatal(err)
		}
		for _, capture := range []bool{true, false} {
			evs := mustNormalize(t, newTest(capture), raw, adapter.Meta{Now: fixedNow, HarnessVersion: "2.1.334"})
			if len(evs) != 1 || evs[0].Kind != event.KindNote {
				t.Fatalf("%s: got %d events, first %s", c.file, len(evs), evs[0].Kind)
			}
			if evs[0].Agent.ID != event.MainAgentID {
				t.Errorf("%s: agent %q, want main (no agent_id in the payload)", c.file, evs[0].Agent.ID)
			}
			p := payloadOf(t, evs[0])
			if p["type"] != NoteUnknownEvent || p["event"] != c.hook {
				t.Errorf("%s capture=%v: payload %v", c.file, capture, p)
			}
			if _, ok := p["raw"]; capture && !ok {
				t.Errorf("%s: raw payload not kept with capture on: %v", c.file, p)
			}
			if out := encode(t, evs); strings.Contains(out, string(event.KindWorktreeCreate)) || strings.Contains(out, string(event.KindWorktreeRemove)) {
				t.Errorf("%s: worktree kind emitted: %s", c.file, out)
			}
		}
	}
}

// TestWorktreeCwdEnterExit: the orchestrator's own EnterWorktree and
// ExitWorktree calls (recorded on 2.1.334) move its cwd into the worktree
// and back to the root; the adapter passes each on as payload cwd.
func TestWorktreeCwdEnterExit(t *testing.T) {
	m := adapter.Meta{Now: fixedNow, HarnessVersion: "2.1.334"}
	for _, c := range []struct{ file, cwd string }{
		{"post-tool-use-enter-worktree.json", wtRoot + "/.claude/worktrees/rec-wt"},
		{"post-tool-use-exit-worktree.json", wtRoot},
	} {
		raw, err := os.ReadFile(filepath.Join(hooksRoot, "2.1.334", c.file))
		if err != nil {
			t.Fatal(err)
		}
		evs := mustNormalize(t, newTest(false), raw, m)
		if len(evs) != 1 || evs[0].Kind != event.KindToolPost || evs[0].Agent.ID != event.MainAgentID {
			t.Fatalf("%s: got %d events, first %s/%s", c.file, len(evs), evs[0].Kind, evs[0].Agent.ID)
		}
		if p := payloadOf(t, evs[0]); p["cwd"] != c.cwd {
			t.Errorf("%s: cwd %v, want %q", c.file, p["cwd"], c.cwd)
		}
	}
}
