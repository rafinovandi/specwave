package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/event"
)

const pauseWant = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Paused from Specwave. Wait for the user to resume."}}`

// toolPre is a tool.pre event for tool, as the adapter writes its payload.
func toolPre(tool string) event.Event {
	b, _ := json.Marshal(map[string]string{"tool": tool, "call_id": "toolu_x", "summary": tool})
	return event.Event{Kind: event.KindToolPre, Payload: b}
}

// Soft-pause refusal (add-soft-pause, FR-6C, FR-6D, SEC-12, ADR-013): only
// for PreToolUse, exactly the hook-contract deny shape with the fixed
// reason, nothing else; refused by the output guard on every other event.
func TestPauseRendersOnlyTheDeny(t *testing.T) {
	a := New(Options{})
	body, ok := a.Pause(toolPre("Bash"))
	if !ok {
		t.Fatal("Pause(tool.pre) refused")
	}
	if string(body) != pauseWant {
		t.Errorf("Pause = %s\nwant    %s", body, pauseWant)
	}
	var v map[string]map[string]string
	if err := json.Unmarshal(body, &v); err != nil || len(v) != 1 || len(v["hookSpecificOutput"]) != 3 ||
		v["hookSpecificOutput"]["permissionDecisionReason"] != adapter.PauseReason {
		t.Errorf("Pause body %s: %v", body, err)
	}
	if !ResponseAllowed("PreToolUse", body) {
		t.Error("the pause body fails the output guard for PreToolUse")
	}
	if forbidden.Match(body) || allowRe.Match(body) {
		t.Errorf("Pause = %s renders a forbidden field", body)
	}
	for _, ev := range []string{"PostToolUse", "PostToolUseFailure", "SubagentStop", "Stop", "PermissionRequest", "SessionStart", ""} {
		if ResponseAllowed(ev, body) {
			t.Errorf("pause body accepted for %q", ev)
		}
	}
	for _, k := range []event.Kind{event.KindToolPost, event.KindToolFail, event.KindAgentStop, event.KindApprovalRequest, event.KindSessionStart, event.KindNote, ""} {
		e := toolPre("Bash")
		e.Kind = k
		if body, ok := a.Pause(e); ok || body != nil {
			t.Errorf("Pause(%q) = %s, %v; want nothing", k, body, ok)
		}
	}
}

// A pause never denies SubagentHandback (user decision 2026-12-01): a
// paused sub-agent in auto mode still hands back its report, because a
// repeated deny ends it without delivering one (hooks reference; observed
// on 2.1.333). The match is exact on the tool name; anything else, and a
// payload the adapter cannot read, is denied.
func TestPauseExemptsSubagentHandback(t *testing.T) {
	a := New(Options{})
	if body, ok := a.Pause(toolPre("SubagentHandback")); ok || body != nil {
		t.Errorf("Pause(SubagentHandback) = %s, %v; want no body", body, ok)
	}
	for _, tool := range []string{"subagenthandback", "SubagentHandback ", " SubagentHandback", "SubagentHandbackX", "Agent", "SendMessage", "Bash", ""} {
		if body, ok := a.Pause(toolPre(tool)); !ok || string(body) != pauseWant {
			t.Errorf("Pause(%q) = %s, %v; want the deny", tool, body, ok)
		}
	}
	for _, p := range []string{``, `not json`, `[]`, `{"tool":1}`, `{"summary":"SubagentHandback"}`} {
		e := event.Event{Kind: event.KindToolPre, Payload: json.RawMessage(p)}
		if body, ok := a.Pause(e); !ok || string(body) != pauseWant {
			t.Errorf("Pause(payload %q) = %s, %v; want the deny", p, body, ok)
		}
	}
	// A SubagentHandback PostToolUse never renders either.
	post := toolPre("SubagentHandback")
	post.Kind = event.KindToolPost
	if body, ok := a.Pause(post); ok || body != nil {
		t.Errorf("Pause(tool.post SubagentHandback) = %s, %v", body, ok)
	}
}

// The exemption on the recorded payloads, normalized with capture on and
// off: the 2.1.333 SubagentHandback PreToolUse passes, the recorded
// sub-agent Bash and Agent PreToolUse are denied.
func TestPauseOnRecordedFixtures(t *testing.T) {
	cases := []struct {
		file   string
		denied bool
	}{
		{"2.1.333/pre-tool-use-subagent-handback.json", false},
		{"2.1.332/pre-tool-use-bash-subagent.json", true},
		{"2.1.332/pre-tool-use-agent.json", true},
		{"2.1.332/workflow-pre-tool-use-bash-agent.json", true},
	}
	for _, c := range cases {
		raw, err := os.ReadFile(filepath.Join(hooksRoot, c.file))
		if err != nil {
			t.Fatal(err)
		}
		version, _, _ := strings.Cut(c.file, "/")
		for _, capture := range []bool{true, false} {
			evs := mustNormalize(t, newTest(capture), raw, adapter.Meta{Now: fixedNow, HarnessVersion: version})
			if len(evs) != 1 || evs[0].Kind != event.KindToolPre {
				t.Fatalf("%s: want one tool.pre, got %d events", c.file, len(evs))
			}
			body, ok := New(Options{}).Pause(evs[0])
			if c.denied && (!ok || string(body) != pauseWant) {
				t.Errorf("%s capture=%v: Pause = %s, %v; want the deny", c.file, capture, body, ok)
			}
			if !c.denied && (ok || body != nil) {
				t.Errorf("%s capture=%v: Pause = %s, %v; want no body", c.file, capture, body, ok)
			}
		}
	}
}
