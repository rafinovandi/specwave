package claudecode

import (
	"bytes"
	"regexp"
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

// Spec scenario "Stubbed decision": until add-approval-broker, every
// decision renders an empty body and no error.
func TestDecisionStub(t *testing.T) {
	a := New(Options{CaptureContent: true})
	for _, d := range decisions {
		body, err := a.Decision(d)
		if err != nil || len(body) != 0 {
			t.Errorf("Decision(%+v) = %q, %v; want empty, nil", d, body, err)
		}
	}
	if r, ok := a.Permission(readFixture(t, "permission-request.json")); r != nil || ok {
		t.Errorf("Permission stub = %+v, %v; want nil, false", r, ok)
	}
}

// forbidden matches the response fields no adapter may render (ADR-012,
// ADR-013, SEC-07): updatedInput, continue false, updatedPermissions.
var forbidden = regexp.MustCompile(`"updatedInput"|"updatedPermissions"|"continue"\s*:\s*false`)

// allowRe matches a permission allow in any spelling Claude Code reads.
var allowRe = regexp.MustCompile(`"behavior"\s*:\s*"allow"|"permissionDecision"\s*:\s*"allow"|"decision"\s*:\s*"approve"`)

// Spec scenario "Forbidden fields absent" (task 4.2): every response the
// adapter can render is free of the forbidden fields, holds no allow without
// a human decision, and is a contract shape for the event it answers.
func TestRenderedResponsesStayInContract(t *testing.T) {
	a := New(Options{CaptureContent: true})
	for _, d := range decisions {
		body, err := a.Decision(d)
		if err != nil {
			t.Fatal(err)
		}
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
