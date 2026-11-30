package stage

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

const testSession = "sess-1"

var baseTime = time.Date(2026, 11, 30, 3, 14, 15, 0, time.UTC)

// nilReadDir stands in for the file system: nothing is installed.
func nilReadDir(string) ([]fs.DirEntry, error) { return nil, fs.ErrNotExist }

func newTestDetector(t *testing.T) *Detector {
	t.Helper()
	d := New(Options{ReadDir: nilReadDir, Home: "/home/test"})
	t.Cleanup(d.Wait)
	return d
}

// ev builds a pipeline event of one kind with a JSON payload.
func ev(kind event.Kind, payload map[string]any) event.Event {
	e := event.Event{
		V: event.SchemaVersion, ID: event.NewID(), TS: baseTime,
		Harness: "claude-code", HarnessVersion: "2.1.332",
		SessionID: testSession, Agent: event.Agent{ID: event.MainAgentID}, Kind: kind,
	}
	if payload != nil {
		e.Payload, _ = json.Marshal(payload)
	}
	return e
}

func skillNote(skill, args string) event.Event {
	p := map[string]any{"type": "skill", "skill": skill, "expansion": "slash_command", "source": "plugin"}
	if args != "" {
		p["args"] = args
	}
	return ev(event.KindNote, p)
}

func bashPre(callID, command string) event.Event {
	return ev(event.KindToolPre, map[string]any{
		"tool": "Bash", "call_id": callID, "summary": command,
		"input": map[string]any{"command": command},
	})
}

func bashPost(callID, command string) event.Event {
	return ev(event.KindToolPost, map[string]any{
		"tool": "Bash", "call_id": callID, "summary": command,
		"input":  map[string]any{"command": command},
		"output": map[string]any{"stdout": "ok", "interrupted": false},
	})
}

func bashFail(callID, command string) event.Event {
	return ev(event.KindToolFail, map[string]any{
		"tool": "Bash", "call_id": callID, "input": map[string]any{"command": command}, "error": "exit 1",
	})
}

// sig is the comparable part of a derived event.
type sig struct {
	Kind   event.Kind
	Stage  string
	Status string
	Change string
	Source string
	Signal string
}

func sigs(t *testing.T, evs []event.Event) []sig {
	t.Helper()
	out := []sig{}
	for _, e := range evs {
		s := sig{Kind: e.Kind, Change: e.ChangeID}
		if e.Stage != nil {
			s.Stage, s.Status = e.Stage.ID, e.Stage.Status
		}
		var p map[string]string
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatalf("payload %s: %v", e.Payload, err)
		}
		s.Source, s.Signal = p["source"], p["signal"]
		out = append(out, s)
	}
	return out
}

func enterSkill(stage, change, signal string) sig {
	return sig{event.KindStageEnter, stage, "running", change, SourceSkill, signal}
}

func enterBash(stage, change, signal string) sig {
	return sig{event.KindStageEnter, stage, "running", change, SourceBash, signal}
}

// TestSkillStageEntry: spec "Stage entry from skill invocation" and
// "Skill names discovered at session start", one case per stage skill.
func TestSkillStageEntry(t *testing.T) {
	tests := []struct {
		skill, args string
		want        []sig
	}{
		{"openspec-apply-change", "add-auth", []sig{enterSkill("apply", "add-auth", "openspec-apply-change")}},
		{"openspec-apply-change", "auth", []sig{enterSkill("apply", "auth", "openspec-apply-change")}},
		{"openspec-explore", "", []sig{enterSkill("explore", "", "openspec-explore")}},
		{"openspec-explore", "add-auth", []sig{enterSkill("explore", "add-auth", "openspec-explore")}},
		{"openspec-propose", "add-auth", []sig{enterSkill("propose", "add-auth", "openspec-propose")}},
		{"openspec-propose", "add dark mode to the dashboard", []sig{enterSkill("propose", "", "openspec-propose")}},
		{"openspec-new-change", "add-auth", []sig{enterSkill("propose", "add-auth", "openspec-new-change")}},
		{"openspec-ff-change", "add-auth", []sig{enterSkill("propose", "add-auth", "openspec-ff-change")}},
		{"openspec-verify-change", "add-auth", []sig{enterSkill("verify", "add-auth", "openspec-verify-change")}},
		{"openspec-archive-change", "add-auth", []sig{enterSkill("archive", "add-auth", "openspec-archive-change")}},
		{"openspec-bulk-archive-change", "", []sig{enterSkill("archive", "", "openspec-bulk-archive-change")}},
		{"opsx:apply", "add-auth", []sig{enterSkill("apply", "add-auth", "opsx:apply")}},
		{"my-plugin:openspec-verify-change", "add-auth", []sig{enterSkill("verify", "add-auth", "openspec-verify-change")}},
		{"openspec-continue-change", "add-auth", nil},
		{"openspec-sync-specs", "add-auth", nil},
		{"openspec-update-change", "", nil},
		{"openspec-onboard", "", nil},
		{"openspec", "", nil},
		{"golang-patterns", "add-auth", nil},
		{"rec:probe", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.skill+"/"+tt.args, func(t *testing.T) {
			d := newTestDetector(t) // no skills installed: the built-in table is used
			got := sigs(t, d.Observe(skillNote(tt.skill, tt.args)))
			if len(tt.want) == 0 {
				tt.want = []sig{}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// TestSkillChangeAttribution: spec "Change attribution".
func TestSkillChangeAttribution(t *testing.T) {
	tests := []struct {
		name, skill, args, want string
	}{
		{"hyphenated id", "openspec-explore", "add-auth", "add-auth"},
		{"id then text", "openspec-explore", "add-auth how should login work", "add-auth"},
		{"free text only", "openspec-explore", "how should we cache sessions", ""},
		{"single word explore", "openspec-explore", "caching", ""},
		{"single word apply", "openspec-apply-change", "auth", "auth"},
		{"word then text apply", "openspec-apply-change", "auth please", ""},
		{"quoted", "openspec-apply-change", `"add-auth"`, "add-auth"},
		{"upper case", "openspec-apply-change", "Add-Auth", ""},
		{"path-like", "openspec-apply-change", "../../etc", ""},
		{"flag-like", "openspec-apply-change", "--help", ""},
		{"over long", "openspec-apply-change", strings.Repeat("a-", 100), ""},
		{"empty", "openspec-apply-change", "", ""},
		{"spaces", "openspec-apply-change", "   ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newTestDetector(t)
			out := d.Observe(skillNote(tt.skill, tt.args))
			if len(out) != 1 || out[0].ChangeID != tt.want {
				t.Fatalf("got %+v, want one event with change %q", sigs(t, out), tt.want)
			}
		})
	}
}

// TestKnownChangeAttributesPlainName: a change the CLI reported can be a
// single plain word.
func TestKnownChangeAttributesPlainName(t *testing.T) {
	d := newTestDetector(t)
	if out := d.Observe(skillNote("openspec-explore", "auth")); out[0].ChangeID != "" {
		t.Fatalf("unknown plain word attributed: %q", out[0].ChangeID)
	}
	d.Observe(ev(event.KindChangeSync, nil)) // no change id: ignored
	sync := ev(event.KindChangeSync, map[string]any{"status": "ok"})
	sync.ChangeID = "auth"
	d.Observe(sync)
	d2 := d.Observe(skillNote("openspec-verify-change", "auth how"))
	if len(d2) != 1 || d2[0].ChangeID != "auth" {
		t.Fatalf("known change not attributed: %+v", sigs(t, d2))
	}
}

// TestDerivedEventShape: every derived event is valid, attributed to the
// trigger's agent and time, and carries no command or argument text.
func TestDerivedEventShape(t *testing.T) {
	d := newTestDetector(t)
	trig := bashPre("toolu_1", "openspec validate add-auth --strict")
	trig.Agent = event.Agent{ID: "a66ac15846127ede3", Type: "spike-a"}
	trig.TS = baseTime.Add(1500 * time.Millisecond)
	out := d.Observe(trig)
	if len(out) != 1 {
		t.Fatalf("got %d events", len(out))
	}
	e := out[0]
	if err := e.Validate(); err != nil {
		t.Fatal(err)
	}
	if e.Agent != trig.Agent || !e.TS.Equal(trig.TS) || e.SessionID != trig.SessionID ||
		e.Harness != trig.Harness || e.HarnessVersion != trig.HarnessVersion {
		t.Errorf("not attributed to the trigger: %+v", e)
	}
	if e.ID <= trig.ID {
		t.Errorf("id %s does not sort after trigger %s", e.ID, trig.ID)
	}
	var p map[string]string
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"source": "bash", "signal": "openspec validate", "trigger_id": trig.ID}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("payload %v, want %v", p, want)
	}
	if strings.Contains(string(e.Payload), "strict") || strings.Contains(string(e.Payload), "add-auth") {
		t.Errorf("payload leaks command text: %s", e.Payload)
	}
}

// TestBashStageEntry: spec "Stage progress from openspec commands".
func TestBashStageEntry(t *testing.T) {
	tests := []struct {
		name, cmd string
		want      []sig
	}{
		{"validate", "openspec validate add-auth", []sig{enterBash("verify", "add-auth", "openspec validate")}},
		{"pipeline", "cd repo && openspec validate add-auth --strict", []sig{enterBash("verify", "add-auth", "openspec validate")}},
		{"new change", "openspec new change add-auth", []sig{enterBash("propose", "add-auth", "openspec new")}},
		{"instructions specs", "openspec instructions specs --change add-auth --json", []sig{enterBash("specs", "add-auth", "openspec instructions")}},
		{"instructions apply", "pnpm openspec instructions apply --change add-auth", []sig{enterBash("apply", "add-auth", "openspec instructions")}},
		{"two", "openspec validate add-auth && openspec archive add-auth", []sig{
			enterBash("verify", "add-auth", "openspec validate"),
			enterBash("archive", "add-auth", "openspec archive"),
		}},
		{"status only", "openspec status --change add-auth --json", nil},
		{"list only", "openspec list --json", nil},
		{"not openspec", "go test ./...", nil},
		{"mention only", `echo "openspec archive add-auth"`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newTestDetector(t)
			got := sigs(t, d.Observe(bashPre("c1", tt.cmd)))
			if len(tt.want) == 0 {
				tt.want = []sig{}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// TestBashCommandSources: the command comes from the tool input, a neutral
// command key, or (input dropped for size) the first-line summary.
func TestBashCommandSources(t *testing.T) {
	const cmd = "openspec validate add-auth"
	want := []sig{enterBash("verify", "add-auth", "openspec validate")}
	tests := map[string]map[string]any{
		"input":   {"tool": "Bash", "call_id": "c", "input": map[string]any{"command": cmd}},
		"command": {"tool": "Bash", "call_id": "c", "command": cmd},
		"summary": {"tool": "Bash", "call_id": "c", "summary": cmd, "input_hash": "ab", "input_len": 99999},
	}
	for name, p := range tests {
		t.Run(name, func(t *testing.T) {
			d := newTestDetector(t)
			if got := sigs(t, d.Observe(ev(event.KindToolPre, p))); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// TestCaptureOff records how detection degrades with store.capture_content
// false: the adapter keeps no command (summary is the tool name, input only
// hashed), so Bash signals cannot be detected and no request is made, while
// skill signals still work because the skill name is short metadata; only
// the change attribution from the skill arguments is lost (args_hash only).
func TestCaptureOff(t *testing.T) {
	d := newTestDetector(t)
	pre := ev(event.KindToolPre, map[string]any{
		"tool": "Bash", "call_id": "c1", "summary": "Bash", "input_hash": "ab12", "input_len": 40,
	})
	if out := d.Observe(pre); len(out) != 0 {
		t.Errorf("Bash signal from hashes: %+v", sigs(t, out))
	}
	if reqs := d.Requests().Take(); len(reqs) != 0 {
		t.Errorf("reconcile request without a signal: %+v", reqs)
	}
	note := ev(event.KindNote, map[string]any{
		"type": "skill", "skill": "openspec-apply-change", "expansion": "slash_command",
		"args_hash": "cd34", "args_len": 8, "prompt_hash": "ef56", "prompt_len": 30,
	})
	got := sigs(t, d.Observe(note))
	if want := []sig{enterSkill("apply", "", "openspec-apply-change")}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v want %+v", got, want)
	}
	if reqs := d.Requests().Take(); len(reqs) != 1 {
		t.Errorf("skill signal made %d requests, want 1", len(reqs))
	}
}

// TestSkillToolPre: a model-invoked skill arrives as a Skill tool call.
func TestSkillToolPre(t *testing.T) {
	d := newTestDetector(t)
	pre := ev(event.KindToolPre, map[string]any{
		"tool": "Skill", "call_id": "s1", "summary": "Skill",
		"input": map[string]any{"skill": "openspec-verify-change", "args": "add-auth"},
	})
	got := sigs(t, d.Observe(pre))
	if want := []sig{enterSkill("verify", "add-auth", "openspec-verify-change")}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v want %+v", got, want)
	}
	post := ev(event.KindToolPost, map[string]any{"tool": "Skill", "call_id": "s1", "input": map[string]any{"skill": "openspec-verify-change"}})
	if out := d.Observe(post); len(out) != 0 {
		t.Errorf("tool.post of a Skill call signalled again: %+v", sigs(t, out))
	}
}

// TestArchiveExit: spec "Archive command": enter on the call, exit on the
// successful post only.
func TestArchiveExit(t *testing.T) {
	const cmd = "openspec archive add-auth"
	enter := enterBash("archive", "add-auth", "openspec archive")
	exit := sig{event.KindStageExit, "archive", "done", "add-auth", SourceBash, "openspec archive"}

	t.Run("pre then post", func(t *testing.T) {
		d := newTestDetector(t)
		if got := sigs(t, d.Observe(bashPre("c1", cmd))); !reflect.DeepEqual(got, []sig{enter}) {
			t.Errorf("pre: %+v", got)
		}
		if got := sigs(t, d.Observe(bashPost("c1", cmd))); !reflect.DeepEqual(got, []sig{exit}) {
			t.Errorf("post: %+v", got)
		}
	})
	t.Run("post only", func(t *testing.T) {
		d := newTestDetector(t)
		if got := sigs(t, d.Observe(bashPost("c1", cmd))); !reflect.DeepEqual(got, []sig{enter, exit}) {
			t.Errorf("post: %+v", got)
		}
	})
	t.Run("post with no command left", func(t *testing.T) {
		d := newTestDetector(t)
		d.Observe(bashPre("c1", cmd))
		post := ev(event.KindToolPost, map[string]any{"tool": "Bash", "call_id": "c1", "summary": "Bash"})
		if got := sigs(t, d.Observe(post)); !reflect.DeepEqual(got, []sig{exit}) {
			t.Errorf("post: %+v", got)
		}
	})
	t.Run("failure", func(t *testing.T) {
		d := newTestDetector(t)
		d.Observe(bashPre("c1", cmd))
		if got := d.Observe(bashFail("c1", cmd)); len(got) != 0 {
			t.Errorf("fail: %+v", sigs(t, got))
		}
	})
	t.Run("interrupted", func(t *testing.T) {
		d := newTestDetector(t)
		d.Observe(bashPre("c1", cmd))
		post := ev(event.KindToolPost, map[string]any{
			"tool": "Bash", "call_id": "c1", "input": map[string]any{"command": cmd},
			"output": map[string]any{"interrupted": true},
		})
		if got := d.Observe(post); len(got) != 0 {
			t.Errorf("interrupted post: %+v", sigs(t, got))
		}
	})
	t.Run("interrupted key", func(t *testing.T) {
		d := newTestDetector(t)
		d.Observe(bashPre("c1", cmd))
		post := ev(event.KindToolPost, map[string]any{"tool": "Bash", "call_id": "c1", "interrupted": true})
		if got := d.Observe(post); len(got) != 0 {
			t.Errorf("interrupted post: %+v", sigs(t, got))
		}
	})
	t.Run("no call id", func(t *testing.T) {
		d := newTestDetector(t)
		pre := ev(event.KindToolPre, map[string]any{"tool": "Bash", "input": map[string]any{"command": cmd}})
		post := ev(event.KindToolPost, map[string]any{"tool": "Bash", "input": map[string]any{"command": cmd}})
		if got := sigs(t, d.Observe(pre)); !reflect.DeepEqual(got, []sig{enter}) {
			t.Errorf("pre: %+v", got)
		}
		if got := sigs(t, d.Observe(post)); !reflect.DeepEqual(got, []sig{exit}) { // enter is a repeat
			t.Errorf("post: %+v", got)
		}
	})
	t.Run("capture off", func(t *testing.T) {
		d := newTestDetector(t)
		pre := ev(event.KindToolPre, map[string]any{"tool": "Bash", "call_id": "c1", "summary": "Bash", "input_hash": "ab"})
		post := ev(event.KindToolPost, map[string]any{"tool": "Bash", "call_id": "c1", "summary": "Bash", "input_hash": "ab", "output_hash": "cd"})
		if got := append(d.Observe(pre), d.Observe(post)...); len(got) != 0 {
			t.Errorf("signals without a command: %+v", sigs(t, got))
		}
	})
	t.Run("exit allows a later enter", func(t *testing.T) {
		d := newTestDetector(t)
		d.Observe(bashPost("c1", cmd))
		if got := sigs(t, d.Observe(bashPre("c2", cmd))); !reflect.DeepEqual(got, []sig{enter}) {
			t.Errorf("second archive: %+v", got)
		}
	})
}

// TestRepeatedSignalRecordedOnce: a skill and the commands it runs describe
// one transition.
func TestRepeatedSignalRecordedOnce(t *testing.T) {
	d := newTestDetector(t)
	n := 0
	for _, e := range []event.Event{
		skillNote("openspec-apply-change", "add-auth"),
		bashPre("c1", "openspec instructions apply --change add-auth --json"),
		bashPost("c1", "openspec instructions apply --change add-auth --json"),
		bashPre("c2", "openspec status --change add-auth --json"),
	} {
		n += len(d.Observe(e))
	}
	if n != 1 {
		t.Errorf("got %d stage events, want 1", n)
	}
	// A different stage, then the first again, is two more transitions.
	for _, e := range []event.Event{
		bashPre("c3", "openspec validate add-auth"),
		bashPre("c4", "openspec instructions apply --change add-auth"),
	} {
		n += len(d.Observe(e))
	}
	if n != 3 {
		t.Errorf("got %d stage events, want 3", n)
	}
}

// TestUnmappedSkillNote: an unknown openspec-* skill is noted once, never
// mapped to a guessed stage (design risk "skill names change again").
func TestUnmappedSkillNote(t *testing.T) {
	d := newTestDetector(t)
	first := d.Observe(skillNote("openspec-brand-new", "add-auth"))
	if len(first) != 1 || first[0].Kind != event.KindNote || first[0].Stage != nil {
		t.Fatalf("got %+v", first)
	}
	var p map[string]string
	_ = json.Unmarshal(first[0].Payload, &p)
	if p["type"] != NoteUnmappedSkill || p["skill"] != "openspec-brand-new" {
		t.Errorf("note payload %v", p)
	}
	if err := first[0].Validate(); err != nil {
		t.Error(err)
	}
	if again := d.Observe(skillNote("openspec-brand-new", "")); len(again) != 0 {
		t.Errorf("noted twice: %+v", again)
	}
	if reqs := d.Requests().Take(); len(reqs) != 1 {
		t.Errorf("unmapped skill made %d requests, want 1", len(reqs))
	}
}

// TestDiscoveryAtSessionStart: spec "Installed skills found" and "No skills
// found".
func TestDiscoveryAtSessionStart(t *testing.T) {
	reads := map[string]bool{}
	var mu sync.Mutex
	readDir := func(dir string) ([]fs.DirEntry, error) {
		mu.Lock()
		reads[dir] = true
		mu.Unlock()
		if dir == "/work/proj/.agents/skills" {
			return entries(fs.ModeDir, "openspec-propose", "openspec-apply-change", "openspec-x-explore", "unrelated"), nil
		}
		return nil, fs.ErrNotExist
	}
	d := New(Options{ReadDir: readDir, Home: "/home/u", ProjectDirs: []string{"/work"}})
	start := ev(event.KindSessionStart, map[string]any{"cwd": "/work/proj", "source": "startup"})
	if out := d.Observe(start); len(out) != 0 {
		t.Fatalf("session.start produced %v", out)
	}
	d.Wait()
	for _, want := range []string{"/work/proj/.agents/skills", "/work/proj/.claude/skills", "/home/u/.agents/skills", "/home/u/.claude/skills"} {
		if !reads[want] {
			t.Errorf("%s not read (%v)", want, reads)
		}
	}
	// A discovered name outside the fallback table now maps by suffix.
	got := sigs(t, d.Observe(skillNote("openspec-x-explore", "add-auth")))
	if want := []sig{enterSkill("explore", "add-auth", "openspec-x-explore")}; !reflect.DeepEqual(got, want) {
		t.Errorf("discovered name: got %+v", got)
	}
	// The installed skills of the spec scenario map to propose and apply.
	if got := sigs(t, d.Observe(skillNote("openspec-propose", "other-change"))); len(got) != 1 || got[0].Stage != "propose" {
		t.Errorf("propose: %+v", got)
	}
	if got := sigs(t, d.Observe(skillNote("openspec-apply-change", "add-auth"))); len(got) != 1 || got[0].Stage != "apply" {
		t.Errorf("apply: %+v", got)
	}
}

func TestNoSkillsFoundUsesFallback(t *testing.T) {
	d := newTestDetector(t)
	d.Observe(ev(event.KindSessionStart, map[string]any{"cwd": "/work/proj"}))
	d.Wait()
	if got := sigs(t, d.Observe(skillNote("openspec-apply-change", "add-auth"))); len(got) != 1 || got[0].Stage != "apply" {
		t.Errorf("fallback not used: %+v", got)
	}
	// An undiscovered, unknown name is not mapped.
	if got := d.Observe(skillNote("openspec-x-explore", "add-auth")); len(got) != 1 || got[0].Kind != event.KindNote {
		t.Errorf("unknown name: %+v", sigs(t, got))
	}
}

// TestSlowDiscoveryDoesNotBlock: spec "Slow skill directory": Observe
// returns at once while ReadDir hangs, the fallback table is used, and the
// discovered table takes over when the read finishes.
func TestSlowDiscoveryDoesNotBlock(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{}, 8)
	readDir := func(dir string) ([]fs.DirEntry, error) {
		entered <- struct{}{}
		<-release
		if strings.HasSuffix(dir, ".agents/skills") && strings.HasPrefix(dir, "/work") {
			return entries(fs.ModeDir, "openspec-x-explore"), nil
		}
		return nil, fs.ErrNotExist
	}
	d := New(Options{ReadDir: readDir, Home: "/home/u", ProjectDirs: []string{"/work"}})
	done := make(chan []event.Event)
	go func() {
		d.Observe(ev(event.KindSessionStart, map[string]any{"cwd": "/work/proj"}))
		done <- d.Observe(skillNote("openspec-apply-change", "add-auth"))
	}()
	select {
	case out := <-done:
		if got := sigs(t, out); len(got) != 1 || got[0].Stage != "apply" {
			t.Errorf("fallback during discovery: %+v", got)
		}
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("Observe blocked on skill discovery")
	}
	<-entered // discovery is running and blocked
	close(release)
	d.Wait()
	if got := sigs(t, d.Observe(skillNote("openspec-x-explore", "add-auth"))); len(got) != 1 || got[0].Stage != "explore" {
		t.Errorf("discovered table not applied: %+v", got)
	}
}

// TestDiscoveryIsBounded: with every discovery slot held, a further session
// start skips discovery instead of starting another goroutine.
func TestDiscoveryIsBounded(t *testing.T) {
	release := make(chan struct{})
	var started sync.WaitGroup
	started.Add(maxDiscoveries)
	var once [maxDiscoveries]sync.Once
	var n int
	var mu sync.Mutex
	readDir := func(string) ([]fs.DirEntry, error) {
		mu.Lock()
		i := n
		n++
		mu.Unlock()
		if i < maxDiscoveries {
			once[i].Do(started.Done)
		}
		<-release
		return nil, fs.ErrNotExist
	}
	d := New(Options{ReadDir: readDir, Home: "/home/u", ProjectDirs: []string{"/work"}})
	for i := 0; i < maxDiscoveries; i++ {
		e := ev(event.KindSessionStart, map[string]any{"cwd": fmt.Sprintf("/work/p%d", i)})
		e.SessionID = fmt.Sprintf("s%d", i)
		d.Observe(e)
	}
	started.Wait()
	extra := ev(event.KindSessionStart, map[string]any{"cwd": "/work/extra"})
	extra.SessionID = "extra"
	d.Observe(extra) // must not block or start a fifth goroutine
	close(release)
	d.Wait()
	mu.Lock()
	defer mu.Unlock()
	if n != maxDiscoveries*4 { // four roots per session; the extra session read nothing
		t.Errorf("%d directory reads, want %d", n, maxDiscoveries*4)
	}
}

// TestRequestsCoalesced: spec "Reconciliation requested after a signal" and
// task 4.4: one request per burst.
func TestRequestsCoalesced(t *testing.T) {
	d := newTestDetector(t)
	for _, e := range []event.Event{
		skillNote("openspec-apply-change", "add-auth"),
		bashPre("c1", "openspec validate add-auth"),
		bashPre("c2", "openspec status --change add-auth"),
		bashPre("c3", "openspec list --json"),
	} {
		d.Observe(e)
	}
	select {
	case <-d.Requests().Ready():
	default:
		t.Fatal("no ready signal after a signal")
	}
	reqs := d.Requests().Take()
	if len(reqs) != 1 || reqs[0].SessionID != testSession {
		t.Fatalf("got %+v, want one request for the session", reqs)
	}
	if len(reqs[0].ChangeIDs) != 0 { // `openspec list` named no change, so reconcile all
		t.Errorf("ChangeIDs = %v, want all", reqs[0].ChangeIDs)
	}
	if again := d.Requests().Take(); len(again) != 0 {
		t.Errorf("requests not cleared: %+v", again)
	}
	// A new burst after Take is a new request, scoped to its changes.
	d.Observe(bashPre("c4", "openspec validate add-auth"))
	d.Observe(bashPre("c5", "openspec archive other"))
	reqs = d.Requests().Take()
	if len(reqs) != 1 || !reflect.DeepEqual(reqs[0].ChangeIDs, []string{"add-auth", "other"}) {
		t.Errorf("second burst: %+v", reqs)
	}
}

func TestRequestsAcrossSessions(t *testing.T) {
	d := newTestDetector(t)
	a, b := bashPre("c1", "openspec validate x1"), bashPre("c2", "openspec validate x2")
	a.SessionID, b.SessionID = "sess-b", "sess-a"
	d.Observe(a)
	d.Observe(b)
	reqs := d.Requests().Take()
	if len(reqs) != 2 || reqs[0].SessionID != "sess-a" || reqs[1].SessionID != "sess-b" {
		t.Errorf("got %+v", reqs)
	}
}

// TestRequestsBounds covers the widening and drop rules.
func TestRequestsBounds(t *testing.T) {
	r := newRequests()
	for i := 0; i < maxRequestChanges+5; i++ {
		r.Add("s", fmt.Sprintf("c%d", i))
	}
	got := r.Take()
	if len(got) != 1 || len(got[0].ChangeIDs) != 0 {
		t.Errorf("too many changes should widen to all: %+v", got)
	}
	for i := 0; i < maxRequestSessions+5; i++ {
		r.Add(fmt.Sprintf("s%d", i), "")
	}
	if got := r.Take(); len(got) != maxRequestSessions {
		t.Errorf("held %d sessions, want %d", len(got), maxRequestSessions)
	}
	r.Add("s", "a")
	r.Add("s", "")
	r.Add("s", "b")
	if got := r.Take(); len(got) != 1 || len(got[0].ChangeIDs) != 0 {
		t.Errorf("an all request must stay all: %+v", got)
	}
}

// TestRequestsDoNotBlock: a reader that never takes cannot block signals.
func TestRequestsDoNotBlock(t *testing.T) {
	r := newRequests()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 10000; i++ {
			r.Add("s", "c")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Add blocked")
	}
}

func TestSessionLifecycle(t *testing.T) {
	d := newTestDetector(t)
	d.Observe(skillNote("openspec-apply-change", "add-auth"))
	d.Observe(ev(event.KindSessionEnd, map[string]any{"reason": "other"}))
	d.mu.Lock()
	n := len(d.sessions)
	d.mu.Unlock()
	if n != 0 {
		t.Errorf("%d sessions after session.end", n)
	}
	// State is gone, so the same stage records again.
	if got := d.Observe(skillNote("openspec-apply-change", "add-auth")); len(got) != 1 {
		t.Errorf("got %d events after restart", len(got))
	}
}

func TestSessionCap(t *testing.T) {
	d := newTestDetector(t)
	for i := 0; i < maxSessions+10; i++ {
		e := skillNote("openspec-apply-change", "add-auth")
		e.SessionID = fmt.Sprintf("s%d", i)
		d.Observe(e)
	}
	d.mu.Lock()
	n := len(d.sessions)
	_, oldest := d.sessions["s0"]
	_, newest := d.sessions[fmt.Sprintf("s%d", maxSessions+9)]
	d.mu.Unlock()
	if n != maxSessions || oldest || !newest {
		t.Errorf("sessions=%d oldestKept=%v newestKept=%v", n, oldest, newest)
	}
}

func TestSeenCallsBounded(t *testing.T) {
	d := newTestDetector(t)
	for i := 0; i < maxSeenCalls+20; i++ {
		d.Observe(bashPre(fmt.Sprintf("c%d", i), "ls"))
	}
	d.mu.Lock()
	s := d.sessions[testSession]
	n, o := len(s.seenCalls), len(s.seenOrder)
	d.mu.Unlock()
	if n != maxSeenCalls || o != maxSeenCalls {
		t.Errorf("seen=%d order=%d, want %d", n, o, maxSeenCalls)
	}
}

// TestObserveIgnoresAndSurvives: unrelated kinds, bad payloads, and invalid
// triggers never panic and never produce an invalid event.
func TestObserveIgnoresAndSurvives(t *testing.T) {
	d := newTestDetector(t)
	for _, k := range event.Kinds() {
		switch k {
		case event.KindNote, event.KindToolPre, event.KindToolPost, event.KindToolFail:
			continue
		}
		if k == event.KindSessionStart || k == event.KindSessionEnd || k == event.KindChangeSync {
			continue
		}
		if out := d.Observe(ev(k, map[string]any{"tool": "Bash", "command": "openspec archive x"})); len(out) != 0 {
			t.Errorf("kind %s produced events", k)
		}
	}
	bad := []event.Event{
		{Kind: event.KindNote, SessionID: testSession}, // no payload
		{Kind: event.KindNote, SessionID: testSession, Payload: json.RawMessage(`[1,2]`)},
		{Kind: event.KindNote, SessionID: testSession, Payload: json.RawMessage(`{"type":"skill","skill":42,"args":{}}`)},
		{Kind: event.KindToolPre, SessionID: testSession, Payload: json.RawMessage(`{"tool":"Bash","input":"not an object"}`)},
		{Kind: event.KindToolPre, SessionID: testSession, Payload: json.RawMessage(`{"tool":"Bash","input":{"command":7}}`)},
		{Kind: event.KindToolPost, SessionID: testSession, Payload: json.RawMessage(`{"tool":"Bash","output":"x","command":"openspec validate x"}`)},
		{Kind: event.KindToolPre, Payload: json.RawMessage(`{"tool":"Bash","command":"openspec validate x"}`)}, // no session
		{Kind: event.KindNote, SessionID: testSession, Payload: json.RawMessage(`{bad json`)},
	}
	for i, e := range bad {
		out := d.Observe(e)
		for _, o := range out {
			if err := o.Validate(); err != nil {
				t.Errorf("case %d: invalid derived event: %v", i, err)
			}
		}
	}
}

func TestInvalidTriggerAgentDropsEvent(t *testing.T) {
	d := newTestDetector(t)
	e := skillNote("openspec-apply-change", "add-auth")
	e.Agent.ID = "bad id!" // the adapter never lets this through; Validate guards the log anyway
	if out := d.Observe(e); len(out) != 0 {
		t.Errorf("derived event kept an invalid agent: %+v", out)
	}
}

// TestDerivedIDsAreOrdered: ids come from Options.NewID in call order.
func TestDerivedIDsAreOrdered(t *testing.T) {
	gen := event.NewGenerator(nil, nil)
	d := New(Options{NewID: gen.New, ReadDir: nilReadDir, Home: "/h"})
	out := d.Observe(bashPost("c1", "openspec archive add-auth"))
	if len(out) != 2 || out[0].ID >= out[1].ID {
		t.Fatalf("ids %v", []string{out[0].ID, out[1].ID})
	}
}

func TestParallelObserve(t *testing.T) {
	d := newTestDetector(t)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sid := fmt.Sprintf("p%d", g)
			for i := 0; i < 50; i++ {
				e := bashPre(fmt.Sprintf("c%d", i), "openspec validate add-auth")
				e.SessionID = sid
				d.Observe(e)
				s := ev(event.KindSessionStart, map[string]any{"cwd": "/work"})
				s.SessionID = sid
				d.Observe(s)
				d.Requests().Take()
			}
		}()
	}
	wg.Wait()
}

// TestDiscoveryIgnoresOutsideCwd: the cwd of a session.start payload needs no
// token, so a cwd outside the project and home directories (or a UNC path)
// must never be listed (SEC-04, ARCHITECTURE §8); only the home roots are.
func TestDiscoveryIgnoresOutsideCwd(t *testing.T) {
	for _, cwd := range []string{"/net/attacker.example", "/etc", "/", "/work2/x", `\\attacker.example\share`, "//attacker.example/share", "/work/../etc"} {
		var mu sync.Mutex
		var reads []string
		d := New(Options{ReadDir: func(dir string) ([]fs.DirEntry, error) {
			mu.Lock()
			reads = append(reads, dir)
			mu.Unlock()
			return nil, fs.ErrNotExist
		}, Home: "/home/u", ProjectDirs: []string{"/work"}})
		d.Observe(ev(event.KindSessionStart, map[string]any{"cwd": cwd}))
		d.Wait()
		want := []string{"/home/u/.agents/skills", "/home/u/.claude/skills"}
		if !reflect.DeepEqual(reads, want) {
			t.Errorf("cwd %q: read %v, want only %v", cwd, reads, want)
		}
	}
	// With no project directory configured, no payload cwd is searched.
	var reads []string
	d := New(Options{ReadDir: func(dir string) ([]fs.DirEntry, error) {
		reads = append(reads, dir)
		return nil, fs.ErrNotExist
	}, Home: "/home/u"})
	d.Observe(ev(event.KindSessionStart, map[string]any{"cwd": "/work/proj"}))
	d.Wait()
	if len(reads) != 2 {
		t.Errorf("no ProjectDirs: read %v, want the two home roots", reads)
	}
}

// TestUnmappedSkillNoteBounded: the name in an unmapped_skill note comes from
// the model's Skill call. It is kept only when it is a short identifier, and
// as written, not lower-cased (the redactor's AWS key rule is upper case
// only, SEC-06).
func TestUnmappedSkillNoteBounded(t *testing.T) {
	d := newTestDetector(t)
	long := "openspec-" + strings.Repeat("a", 5000)
	if got := d.Observe(skillNote(long, "")); len(got) != 0 {
		t.Errorf("a %d-byte name was noted: %d events", len(long), len(got))
	}
	if got := d.Observe(skillNote("openspec-bad name", "")); len(got) != 0 {
		t.Errorf("a name with a space was noted")
	}
	if got := d.Observe(skillNote("plugin:openspec-"+strings.Repeat("b", 200), "")); len(got) != 0 {
		t.Errorf("a name over 128 bytes was noted")
	}
	// Refused names are not remembered, so they do not use the 64-name budget.
	d.mu.Lock()
	n := len(d.sessions[testSession].noted)
	d.mu.Unlock()
	if n != 0 {
		t.Errorf("%d refused names remembered", n)
	}
	got := d.Observe(skillNote("openspec-KEY-"+awsExampleKey, ""))
	if len(got) != 1 {
		t.Fatalf("got %d events", len(got))
	}
	var p map[string]string
	_ = json.Unmarshal(got[0].Payload, &p)
	if p["skill"] != "openspec-KEY-"+awsExampleKey {
		t.Errorf("skill stored as %q, want the name as written", p["skill"])
	}
	if again := d.Observe(skillNote("openspec-key-"+strings.ToLower(awsExampleKey), "")); len(again) != 0 {
		t.Errorf("case variant noted twice")
	}
}

// awsExampleKey has the shape of an AWS access key id (AKIA and 16 upper-case
// letters and digits), built at run time for the same reason as the probes.
var awsExampleKey = "AK" + "IA" + strings.ToUpper("iosfodnn7example")

// secretLike stands in for the redactor's test (internal/api passes the real
// one): the two probe shapes of the stage 5 security review.
func secretLike(s string) bool {
	return strings.HasPrefix(s, "dapi") || strings.HasPrefix(s, "xoxb-")
}

// The probes are built at run time so no source line holds a
// secret-shaped literal (repository rule for redaction tests).
var (
	probeDatabricks = "dapi" + strings.Repeat("0123456789abcdef", 2)
	probeSlack      = strings.Join([]string{"xoxb", "1234567890", "1234567890", strings.Repeat("abcdefgh", 2)}, "-")
)

// TestSecretChangeIDDropped: the envelope change_id is never masked, so a
// change id that the redactor would mask is treated as no change: not in a
// derived event, not requested, not learned (SEC-06, stage 5 round 2).
func TestSecretChangeIDDropped(t *testing.T) {
	newD := func(t *testing.T) *Detector {
		d := New(Options{ReadDir: nilReadDir, Home: "/home/test", Secret: secretLike})
		t.Cleanup(d.Wait)
		return d
	}
	assertClean := func(t *testing.T, d *Detector, out []event.Event, wantEvents int) {
		t.Helper()
		if len(out) != wantEvents {
			t.Fatalf("got %+v, want %d events", sigs(t, out), wantEvents)
		}
		for _, e := range out {
			raw, _ := json.Marshal(e)
			if e.ChangeID != "" || strings.Contains(string(raw), "dapi0123") || strings.Contains(string(raw), "xoxb-") {
				t.Errorf("derived event carries the secret id: %s", raw)
			}
		}
		for _, r := range d.Requests().Take() {
			if len(r.ChangeIDs) != 0 {
				t.Errorf("request %+v names a change, want a widened request", r)
			}
		}
	}
	t.Run("bash validate", func(t *testing.T) {
		d := newD(t)
		assertClean(t, d, d.Observe(bashPre("c1", "openspec validate "+probeDatabricks)), 1)
	})
	t.Run("bash archive", func(t *testing.T) {
		d := newD(t)
		pre := d.Observe(bashPre("c2", "openspec archive "+probeDatabricks))
		post := d.Observe(bashPost("c2", "openspec archive "+probeDatabricks))
		assertClean(t, d, append(pre, post...), 2)
	})
	t.Run("skill explore with free text", func(t *testing.T) {
		d := newD(t)
		assertClean(t, d, d.Observe(skillNote("openspec-explore", probeSlack+" why does this fail")), 1)
	})
	t.Run("skill tool pre", func(t *testing.T) {
		d := newD(t)
		out := d.Observe(ev(event.KindToolPre, map[string]any{
			"tool": "Skill", "call_id": "s1",
			"input": map[string]any{"skill": "openspec-apply-change", "args": probeDatabricks},
		}))
		assertClean(t, d, out, 1)
	})
	t.Run("not learned", func(t *testing.T) {
		d := newD(t)
		d.Observe(bashPre("c3", "openspec status --change "+probeDatabricks))
		out := d.Observe(skillNote("openspec-explore", probeDatabricks))
		assertClean(t, d, out, 1)
	})
	t.Run("ordinary id still attributed", func(t *testing.T) {
		d := newD(t)
		out := d.Observe(skillNote("openspec-explore", "add-auth why does this fail"))
		if len(out) != 1 || out[0].ChangeID != "add-auth" {
			t.Fatalf("got %+v, want change add-auth", sigs(t, out))
		}
	})
	t.Run("panicking predicate counts as flagged", func(t *testing.T) {
		d := New(Options{ReadDir: nilReadDir, Home: "/home/test", Secret: func(string) bool { panic("boom") }})
		t.Cleanup(d.Wait)
		out := d.Observe(skillNote("openspec-explore", "add-auth"))
		if len(out) != 1 || out[0].ChangeID != "" {
			t.Fatalf("got %+v, want one event with no change", sigs(t, out))
		}
	})
	t.Run("SetSecret", func(t *testing.T) {
		d := New(Options{ReadDir: nilReadDir, Home: "/home/test"})
		t.Cleanup(d.Wait)
		d.SetSecret(secretLike)
		assertClean(t, d, d.Observe(bashPre("c4", "openspec validate "+probeDatabricks)), 1)
	})
}
