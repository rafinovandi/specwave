package api

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/enrich/stage"
	"github.com/santekno/specwave/internal/event"
)

// recorded loads a recorded Claude Code hook payload (testdata/hooks) and
// lets the caller change fields, so the payload keeps the real shape.
func recorded(t *testing.T, name string, edit func(m map[string]any)) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "hooks", "claude-code", "2.1.332", name))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	edit(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// pipe is the part of the pipeline this seam covers: adapter, then the
// stage detector, in the order add-hook-ingest runs them.
type pipe struct {
	t   *testing.T
	ad  *claudecode.Adapter
	det *stage.Detector
}

func newPipe(t *testing.T, capture bool) *pipe {
	t.Helper()
	// Both sides draw ids from one generator, as the pipeline does, so a
	// derived event sorts after the event that caused it.
	gen := event.NewGenerator(nil, nil)
	det := stage.New(stage.Options{
		NewID:   gen.New,
		ReadDir: func(string) ([]fs.DirEntry, error) { return nil, os.ErrNotExist },
		Home:    "/home/u",
	})
	t.Cleanup(det.Wait)
	return &pipe{t: t, det: det, ad: claudecode.New(claudecode.Options{CaptureContent: capture, NewID: gen.New})}
}

// feed normalizes one hook body and observes the events, returning only
// what the detector derived.
func (p *pipe) feed(raw []byte) []event.Event {
	p.t.Helper()
	evs, err := p.ad.Normalize(raw, adapter.Meta{Now: time.Date(2026, 11, 30, 3, 14, 15, 0, time.UTC), HarnessVersion: "2.1.332"})
	if err != nil {
		p.t.Fatal(err)
	}
	var derived []event.Event
	for _, e := range evs {
		derived = append(derived, p.det.Observe(e)...)
	}
	return derived
}

func bashBody(t *testing.T, file, call, command string) []byte {
	return recorded(t, file, func(m map[string]any) {
		m["tool_use_id"] = call
		m["tool_input"] = map[string]any{"command": command}
	})
}

// TestStageDetectionSeam runs recorded hook payloads through the Claude Code
// adapter and the stage detector (tasks 6.3 without a running server).
func TestStageDetectionSeam(t *testing.T) {
	expansion := func(skill, args string) []byte {
		return recorded(t, "user-prompt-expansion.json", func(m map[string]any) {
			m["command_name"], m["command_args"] = skill, args
			m["prompt"] = "/" + skill + " " + args
		})
	}

	t.Run("capture on", func(t *testing.T) {
		p := newPipe(t, true)
		got := p.feed(expansion("openspec-apply-change", "add-auth"))
		if len(got) != 1 || got[0].Kind != event.KindStageEnter || got[0].Stage.ID != "apply" || got[0].ChangeID != "add-auth" {
			t.Fatalf("UserPromptExpansion: %+v", got)
		}
		got = p.feed(bashBody(t, "pre-tool-use-bash-subagent.json", "toolu_a", "cd repo && openspec validate add-auth --strict"))
		if len(got) != 1 || got[0].Stage.ID != "verify" || got[0].ChangeID != "add-auth" || got[0].Agent.ID != "a66ac15846127ede3" {
			t.Fatalf("PreToolUse: %+v", got)
		}
		if got := p.feed(bashBody(t, "pre-tool-use-bash-subagent.json", "toolu_b", "openspec archive add-auth")); len(got) != 1 || got[0].Stage.ID != "archive" {
			t.Fatalf("archive PreToolUse: %+v", got)
		}
		got = p.feed(bashBody(t, "post-tool-use-bash-subagent.json", "toolu_b", "openspec archive add-auth"))
		if len(got) != 1 || got[0].Kind != event.KindStageExit || got[0].Stage.Status != "done" {
			t.Fatalf("archive PostToolUse: %+v", got)
		}
		if got := p.feed(bashBody(t, "post-tool-use-bash-subagent.json", "toolu_c", "echo alpha-1")); len(got) != 0 {
			t.Fatalf("plain command: %+v", got)
		}
		if got := p.feed(expansion("rec:probe", "")); len(got) != 0 {
			t.Fatalf("foreign skill: %+v", got)
		}
		// The recorded payloads come from two sessions: one request each.
		if reqs := p.det.Requests().Take(); len(reqs) != 2 {
			t.Fatalf("requests: %+v", reqs)
		}
	})

	t.Run("capture off", func(t *testing.T) {
		p := newPipe(t, false)
		// The skill name survives capture off; its arguments do not.
		got := p.feed(expansion("openspec-apply-change", "add-auth"))
		if len(got) != 1 || got[0].Stage.ID != "apply" || got[0].ChangeID != "" {
			t.Fatalf("UserPromptExpansion: %+v", got)
		}
		// The command does not: Bash signals degrade to the reconciler's poll.
		if got := p.feed(bashBody(t, "pre-tool-use-bash-subagent.json", "toolu_a", "openspec validate add-auth")); len(got) != 0 {
			t.Fatalf("PreToolUse with capture off produced %+v", got)
		}
		if got := p.feed(bashBody(t, "post-tool-use-bash-subagent.json", "toolu_a", "openspec archive add-auth")); len(got) != 0 {
			t.Fatalf("PostToolUse with capture off produced %+v", got)
		}
	})
}
