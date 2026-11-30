package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// stagePayload is the part of a derived stage event the test reads.
type stagePayloadT struct {
	Source    string `json:"source"`
	Signal    string `json:"signal"`
	TriggerID string `json:"trigger_id"`
}

// add-stage-detection tasks 6.3 on the real binary: recorded hooks POSTed to
// a running server (scratch store, free port) leave stage.enter and
// stage.exit events in events.jsonl, right after the event that caused each,
// and a skill the user installed under a name the built-in table lacks is
// found by discovery at session.start.
func TestBinaryStageDetectionEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME-based skill discovery")
	}
	dir := t.TempDir()
	home := t.TempDir()
	skill := filepath.Join(home, ".agents", "skills", "openspec-brainstorm-explore")
	if err := os.MkdirAll(skill, 0o700); err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(t.TempDir(), "logs")
	cleanupRecorded(t, dir)
	port := freePort(t)
	env := append(os.Environ(), ev("STORE_DIR="+logs), "HOME="+home, "USERPROFILE="+home)
	if r := runBinEnv(t, dir, env, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port)); r.code != 0 {
		t.Fatalf("serve: exit %d stderr %q", r.code, r.stderr)
	}
	defer runBin(t, dir, "stop")

	fx := loadHookFixtures(t)
	edit := func(name string, change func(m map[string]any)) []byte {
		var m map[string]any
		if err := json.Unmarshal(fx[name], &m); err != nil {
			t.Fatal(err)
		}
		m["session_id"] = fixtureSession
		change(m)
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	bash := func(name, call, cmd string) []byte {
		return edit(name, func(m map[string]any) {
			m["tool_use_id"] = call
			m["tool_input"] = map[string]any{"command": cmd}
		})
	}
	expansion := func(skill, args string) []byte {
		return edit("user-prompt-expansion.json", func(m map[string]any) {
			m["command_name"], m["command_args"] = skill, args
		})
	}
	send := func(b []byte) {
		t.Helper()
		if code, body := postHook(t, port, b); code != 200 || body != "{}" {
			t.Fatalf("hook answered %d %q, want 200 {}", code, body)
		}
	}
	send(edit("session-start.json", func(m map[string]any) { m["cwd"] = dir }))
	// Discovery runs in its own goroutine; the discovered name must be
	// known before the hook that needs it, as in a real session where the
	// first prompt comes seconds after the start.
	waitFor(t, 5*time.Second, "session.start in the log", func() bool { return len(readLog(t, logs, fixtureSession)) >= 1 })
	time.Sleep(500 * time.Millisecond)
	send(expansion("openspec-brainstorm-explore", ""))
	send(expansion("openspec-apply-change", "add-auth"))
	send(bash("pre-tool-use-bash-subagent.json", "toolu_v", "openspec validate add-auth --strict"))
	send(bash("pre-tool-use-bash-subagent.json", "toolu_a", "npx openspec archive add-auth"))
	send(bash("post-tool-use-bash-subagent.json", "toolu_a", "npx openspec archive add-auth"))
	send(bash("post-tool-use-bash-subagent.json", "toolu_e", "echo hello"))

	stages := func() (all, stagesOnly []event.Event) {
		all = readLog(t, logs, fixtureSession)
		for _, e := range all {
			if e.Kind == event.KindStageEnter || e.Kind == event.KindStageExit {
				stagesOnly = append(stagesOnly, e)
			}
		}
		return all, stagesOnly
	}
	waitFor(t, 5*time.Second, "five stage events in the log", func() bool { _, s := stages(); return len(s) >= 5 })
	all, got := stages()
	type want struct {
		kind  event.Kind
		stage string
		src   string
	}
	wants := []want{
		{event.KindStageEnter, "explore", "skill"}, {event.KindStageEnter, "apply", "skill"},
		{event.KindStageEnter, "verify", "bash"}, {event.KindStageEnter, "archive", "bash"},
		{event.KindStageExit, "archive", "bash"},
	}
	if len(got) != len(wants) {
		t.Fatalf("%d stage events, want %d: %+v", len(got), len(wants), got)
	}
	byID := map[string]int{}
	for i, e := range all {
		byID[e.ID] = i
		if i > 0 && e.ID <= all[i-1].ID {
			t.Errorf("log ids not increasing at %d", i)
		}
	}
	for i, w := range wants {
		e := got[i]
		var p stagePayloadT
		_ = json.Unmarshal(e.Payload, &p)
		if e.Kind != w.kind || e.Stage == nil || e.Stage.ID != w.stage || p.Source != w.src {
			t.Errorf("stage event %d: %s %+v source %q, want %s %s %s", i, e.Kind, e.Stage, p.Source, w.kind, w.stage, w.src)
		}
		// Each stage event follows the event named by trigger_id directly.
		pos := byID[e.ID]
		if pos == 0 || all[pos-1].ID != p.TriggerID {
			t.Errorf("stage event %d trigger_id %q, the event before it is %q", i, p.TriggerID, all[pos-1].ID)
		}
	}
}

// TestBinaryDiscoveryConfinedToProject: the cwd of a session.start hook is
// payload data that needs no token. A skill installed under the served
// project directory is found; one under an unrelated directory the payload
// names is not (the server never lists it).
func TestBinaryDiscoveryConfinedToProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME-based skill discovery")
	}
	dir := t.TempDir()
	outside := t.TempDir()
	home := t.TempDir()
	for _, p := range []string{
		filepath.Join(dir, ".agents", "skills", "openspec-inproj-explore"),
		filepath.Join(outside, ".agents", "skills", "openspec-outside-explore"),
	} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	logs := filepath.Join(t.TempDir(), "logs")
	cleanupRecorded(t, dir)
	port := freePort(t)
	env := append(os.Environ(), ev("STORE_DIR="+logs), "HOME="+home, "USERPROFILE="+home)
	if r := runBinEnv(t, dir, env, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port)); r.code != 0 {
		t.Fatalf("serve: exit %d stderr %q", r.code, r.stderr)
	}
	defer runBin(t, dir, "stop")

	fx := loadHookFixtures(t)
	send := func(sid, name string, change func(m map[string]any)) {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(fx[name], &m); err != nil {
			t.Fatal(err)
		}
		m["session_id"] = sid
		change(m)
		b, _ := json.Marshal(m)
		if code, body := postHook(t, port, b); code != 200 || body != "{}" {
			t.Fatalf("hook answered %d %q, want 200 {}", code, body)
		}
	}
	const outSession = "sess-outside"
	send(outSession, "session-start.json", func(m map[string]any) { m["cwd"] = outside })
	// The server knows its project directory with symlinks resolved when it
	// is started without PWD, as here; a cwd spelled through a symlink would
	// not match and would fall back to the built-in table.
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	send(fixtureSession, "session-start.json", func(m map[string]any) { m["cwd"] = resolved })
	waitFor(t, 5*time.Second, "both session.start events in the logs", func() bool {
		return len(readLog(t, logs, outSession)) >= 1 && len(readLog(t, logs, fixtureSession)) >= 1
	})
	time.Sleep(500 * time.Millisecond)
	send(outSession, "user-prompt-expansion.json", func(m map[string]any) {
		m["command_name"], m["command_args"] = "openspec-outside-explore", ""
	})
	send(fixtureSession, "user-prompt-expansion.json", func(m map[string]any) {
		m["command_name"], m["command_args"] = "openspec-inproj-explore", ""
	})
	waitFor(t, 5*time.Second, "events after the prompts", func() bool {
		return len(readLog(t, logs, outSession)) >= 3 && len(readLog(t, logs, fixtureSession)) >= 3
	})
	count := func(sid string, kind event.Kind, sub string) (n int) {
		for _, e := range readLog(t, logs, sid) {
			if e.Kind == kind && strings.Contains(string(e.Payload), sub) {
				n++
			}
		}
		return n
	}
	if n := count(fixtureSession, event.KindStageEnter, "skill"); n != 1 {
		t.Errorf("the skill under the project directory gave %d stage.enter, want 1", n)
	}
	if n := count(outSession, event.KindStageEnter, "skill"); n != 0 {
		t.Errorf("a skill under a payload cwd outside the project gave %d stage.enter, want 0 (never listed)", n)
	}
	if n := count(outSession, event.KindNote, "unmapped_skill"); n != 1 {
		t.Errorf("outside skill: %d unmapped_skill notes, want 1", n)
	}
}
