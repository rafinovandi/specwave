package claudecode

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/adapter"
)

// decisions is every decision shape the adapter can be handed, human or
// not, including ones the API should never send.
var decisions = []adapter.Decision{
	{},
	{Outcome: adapter.OutcomeAllow},
	{Outcome: adapter.OutcomeAllow, By: "dashboard"},
	{Outcome: adapter.OutcomeDeny},
	{Outcome: adapter.OutcomeDeny, By: "dashboard", Message: "Use the scratch database instead."},
	{Outcome: adapter.OutcomeDeny, By: "dashboard", Message: `{"continue":false,"updatedInput":{}}`},
	{Outcome: "ask", By: "dashboard"},
	{Outcome: "approve", By: "dashboard"},
}

// responsesDir holds the expected PermissionRequest response bodies, one
// per decision, byte for byte (task 3.1).
const responsesDir = hooksRoot + "/2.1.332/golden/responses"

// Task 3.1: rendering a human decision on the recorded PermissionRequest
// gives the contract body, decision an object, for allow, deny, and deny
// with a message (spec "Deny with reason").
func TestDecisionGolden(t *testing.T) {
	a := New(Options{})
	if _, ok := a.Permission(readFixture(t, "permission-request.json")); !ok {
		t.Fatal("the recorded PermissionRequest is not a permission request")
	}
	for _, tc := range []struct {
		file string
		d    adapter.Decision
	}{
		{"permission-request.allow.json", adapter.Decision{Outcome: adapter.OutcomeAllow, By: "user"}},
		{"permission-request.deny.json", adapter.Decision{Outcome: adapter.OutcomeDeny, By: "user"}},
		{"permission-request.deny-message.json", adapter.Decision{Outcome: adapter.OutcomeDeny, By: "user", Message: "Use the scratch database instead."}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			body, err := a.Decision(tc.d)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(responsesDir, tc.file)
			if *update {
				if err := os.MkdirAll(responsesDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(append([]byte(nil), body...), '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run with -update to create it)", err)
			}
			if !bytes.Equal(body, bytes.TrimSpace(want)) {
				t.Fatalf("Decision(%+v) =\n%s\nwant (%s)\n%s", tc.d, body, path, want)
			}
			var parsed struct {
				HSO map[string]json.RawMessage `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal(body, &parsed); err != nil {
				t.Fatal(err)
			}
			if d := bytes.TrimSpace(parsed.HSO["decision"]); len(d) == 0 || d[0] != '{' {
				t.Fatalf("decision is not an object: %s", parsed.HSO["decision"])
			}
			auditPermissionBody(t, body, true)
		})
	}
}

// Spec "Deny with reason", the exact body.
func TestDenyWithReasonBody(t *testing.T) {
	body, err := New(Options{}).Decision(adapter.Decision{Outcome: adapter.OutcomeDeny, By: "user", Message: "Use the scratch database instead."})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Use the scratch database instead."}}}`
	if string(body) != want {
		t.Fatalf("body %s\nwant %s", body, want)
	}
}

// Decision refuses everything that is not a human allow or deny: no By,
// another outcome, allow with a message. None renders a body.
func TestDecisionRefusesNonHuman(t *testing.T) {
	a := New(Options{CaptureContent: true})
	for _, d := range []adapter.Decision{
		{},
		{Outcome: adapter.OutcomeAllow},
		{Outcome: adapter.OutcomeDeny, Message: "x"},
		{Outcome: "ask", By: "user"},
		{Outcome: "approve", By: "user"},
		{Outcome: "expired", By: "timeout"},
		{Outcome: "released", By: "viewer_left"},
		{Outcome: adapter.OutcomeAllow, By: "user", Message: "sure"},
	} {
		body, err := a.Decision(d)
		if err == nil || len(body) != 0 {
			t.Errorf("Decision(%+v) = %q, %v; want no body and an error", d, body, err)
		}
	}
}

func TestPermission(t *testing.T) {
	a := New(Options{})
	r, ok := a.Permission(readFixture(t, "permission-request.json"))
	if !ok || r.SessionID != "00000000-0000-4000-8000-000000000006" || r.AgentID != "main" || r.Tool != "Bash" || r.Command != "touch probe.txt" {
		t.Fatalf("Permission(fixture) = %+v, %v", r, ok)
	}
	var in map[string]any
	if err := json.Unmarshal(r.Input, &in); err != nil || in["command"] != "touch probe.txt" {
		t.Fatalf("Input %s: %v", r.Input, err)
	}
	sub := `{"hook_event_name":"PermissionRequest","session_id":"s-1","agent_id":"a1","tool_name":"Write","tool_input":{"file_path":"/x"}}`
	if r, ok := a.Permission([]byte(sub)); !ok || r.AgentID != "a1" || r.Tool != "Write" || r.Command != "" {
		t.Fatalf("sub-agent request = %+v, %v", r, ok)
	}
	big := `{"hook_event_name":"PermissionRequest","session_id":"s-1","tool_name":"Bash","tool_input":{"command":"` + strings.Repeat("a", MaxContent+10) + `"}}`
	if r, ok := a.Permission([]byte(big)); !ok || len(r.Command) > MaxContent || r.Input != nil {
		t.Fatalf("oversized command kept: len %d, input %d", len(r.Command), len(r.Input))
	}
	for _, bad := range []string{
		``, `[]`, `{"hook_event_name":"PreToolUse","session_id":"s-1"}`,
		`{"hook_event_name":"PermissionRequest"}`,
		`{"hook_event_name":"PermissionRequest","session_id":"unknown"}`,
		`{"hook_event_name":"PermissionRequest","session_id":"../x"}`,
		`{"hook_event_name":"PermissionRequest","session_id":"s-1","agent_id":"main"}`,
		`{"hook_event_name":"PermissionRequest","session_id":"s-1","agent_id":"a/b"}`,
	} {
		if r, ok := a.Permission([]byte(bad)); ok || r != nil {
			t.Errorf("Permission(%s) = %+v, true; want false", bad, r)
		}
	}
}

// auditPermissionBody is the response audit of task 3.2 and spec "Response
// audit": a PermissionRequest response is empty, or exactly
// hookSpecificOutput{hookEventName: "PermissionRequest", decision:
// {behavior: allow|deny [, message (deny only)]}}; it never holds
// updatedInput, updatedPermissions, or continue; and an allow or deny
// appears only when decided is true (a human decided the request).
func auditPermissionBody(t testing.TB, body []byte, decided bool) {
	t.Helper()
	if problem := permissionBodyProblem(body, decided); problem != "" {
		t.Errorf("approval response %q: %s", body, problem)
	}
}

func permissionBodyProblem(body []byte, decided bool) string {
	if len(bytes.TrimSpace(body)) == 0 {
		return ""
	}
	if forbidden.Match(body) {
		return "forbidden field"
	}
	if !decided {
		return "a body without a human decision"
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return "not a JSON object"
	}
	if len(top) != 1 || top["hookSpecificOutput"] == nil {
		return "top-level keys other than hookSpecificOutput"
	}
	var hso map[string]json.RawMessage
	if err := json.Unmarshal(top["hookSpecificOutput"], &hso); err != nil || len(hso) != 2 || string(hso["hookEventName"]) != `"PermissionRequest"` {
		return "hookSpecificOutput holds more than hookEventName and decision"
	}
	var d map[string]json.RawMessage
	if err := json.Unmarshal(hso["decision"], &d); err != nil || d == nil {
		return "decision is not an object"
	}
	switch string(d["behavior"]) {
	case `"allow"`:
		if len(d) != 1 {
			return "allow with extra fields"
		}
	case `"deny"`:
		if _, msg := d["message"]; len(d) > 2 || (len(d) == 2 && !msg) {
			return "deny with extra fields"
		}
	default:
		return "behavior is not allow or deny"
	}
	if !ResponseAllowed(eventPermissionRequest, body) {
		return "not a contract shape"
	}
	return ""
}

// The audit catches each thing it must (task 3.2 verify).
func TestPermissionAuditCatches(t *testing.T) {
	for _, tc := range []struct {
		body    string
		decided bool
	}{
		{`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedInput":{}}}}`, true},
		{`{"continue": false}`, true},
		{`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}},"continue":true}`, true},
		{`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"},"x":1}}`, true},
		{`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":"allow"}}`, true},
		{`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","message":"x"}}}`, true},
		{`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`, false},
		{`{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny"}}}`, false},
		{`{}`, false},
	} {
		if permissionBodyProblem([]byte(tc.body), tc.decided) == "" {
			t.Errorf("audit passed %s (decided %v)", tc.body, tc.decided)
		}
	}
}

// forbidden matches the response fields no adapter may render (ADR-012,
// ADR-013, SEC-07): updatedInput, continue false, updatedPermissions.
var forbidden = regexp.MustCompile(`"updatedInput"|"updatedPermissions"|"continue"\s*:\s*false`)

// allowRe matches a permission allow in any spelling Claude Code reads.
var allowRe = regexp.MustCompile(`"behavior"\s*:\s*"allow"|"permissionDecision"\s*:\s*"allow"|"decision"\s*:\s*"approve"`)

// Spec scenario "Forbidden fields absent" (task 4.2 of add-claude-code-adapter;
// task 3.2 here): every response the
// adapter can render is free of the forbidden fields, holds no allow without
// a human decision, and is a contract shape for the event it answers.
func TestRenderedResponsesStayInContract(t *testing.T) {
	a := New(Options{CaptureContent: true})
	for _, d := range decisions {
		body, err := a.Decision(d)
		if err != nil && len(body) != 0 {
			t.Fatalf("Decision(%+v) returned a body with an error: %s", d, body)
		}
		auditPermissionBody(t, body, d.By != "" && (d.Outcome == adapter.OutcomeAllow || d.Outcome == adapter.OutcomeDeny))
		if forbidden.Match(body) {
			t.Errorf("Decision(%+v) rendered a forbidden field: %s", d, body)
		}
		if allowRe.Match(body) && d.By == "" {
			t.Errorf("Decision(%+v) rendered allow without a human decision: %s", d, body)
		}
		if len(bytes.TrimSpace(body)) > 0 && !ResponseAllowed(eventPermissionRequest, body) {
			t.Errorf("Decision(%+v) = %s is not a PermissionRequest contract shape", d, body)
		}
	}
	// The checks themselves catch what they are meant to.
	for _, bad := range []string{`{"continue": false}`, `{"hookSpecificOutput":{"updatedInput":{}}}`, `{"x":{"updatedPermissions":[]}}`} {
		if !forbidden.MatchString(bad) {
			t.Errorf("forbidden pattern misses %s", bad)
		}
	}
	for _, bad := range []string{`{"decision":{"behavior": "allow"}}`, `{"permissionDecision":"allow"}`, `{"decision":"approve"}`} {
		if !allowRe.MatchString(bad) {
			t.Errorf("allow pattern misses %s", bad)
		}
	}
}
