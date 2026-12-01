package event

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(e *Event)
		fields []string // failing fields, in order; nil means valid
	}{
		{name: "valid, every field set", mutate: func(*Event) {}},
		{name: "valid, required fields only", mutate: func(e *Event) {
			*e = Event{ID: e.ID, TS: e.TS, Harness: e.Harness, SessionID: e.SessionID, Agent: Agent{ID: MainAgentID}, Kind: KindSessionStart}
		}},
		{name: "valid, parent_source explicit", mutate: func(e *Event) { e.Agent.ParentSource = ParentExplicit }},
		{name: "valid, parent_source unknown", mutate: func(e *Event) { e.Agent.ParentSource = ParentUnknown }},
		{name: "valid, no parent_source", mutate: func(e *Event) { e.Agent.ParentSource = "" }},
		{name: "valid, note kind with extra fields", mutate: func(e *Event) {
			e.Kind = KindNote
			e.Extra = map[string]json.RawMessage{"x_future": json.RawMessage(`1`)}
		}},
		{name: "valid, null payload", mutate: func(e *Event) { e.Payload = json.RawMessage(`null`) }},

		{name: "version", mutate: func(e *Event) { e.V = 1 }, fields: []string{"v"}},
		{name: "missing id", mutate: func(e *Event) { e.ID = "" }, fields: []string{"id"}},
		{name: "malformed id", mutate: func(e *Event) { e.ID = "evt-1" }, fields: []string{"id"}},
		{name: "missing ts", mutate: func(e *Event) { e.TS = time.Time{} }, fields: []string{"ts"}},
		{name: "missing harness", mutate: func(e *Event) { e.Harness = "" }, fields: []string{"harness"}},
		{name: "missing session_id", mutate: func(e *Event) { e.SessionID = "" }, fields: []string{"session_id"}},
		{name: "missing agent.id", mutate: func(e *Event) { e.Agent.ID = "" }, fields: []string{"agent.id"}},
		{name: "invalid parent_source", mutate: func(e *Event) { e.Agent.ParentSource = "guessed" }, fields: []string{"agent.parent_source"}},
		{name: "missing kind", mutate: func(e *Event) { e.Kind = "" }, fields: []string{"kind"}},
		{name: "unknown kind", mutate: func(e *Event) { e.Kind = "agent.teleport" }, fields: []string{"kind"}},
		{name: "unknown stage", mutate: func(e *Event) { e.Stage.ID = "deploy" }, fields: []string{"stage.id"}},
		{name: "empty stage id", mutate: func(e *Event) { e.Stage.ID = "" }, fields: []string{"stage.id"}},
		{name: "unknown stage status", mutate: func(e *Event) { e.Stage.Status = "paused" }, fields: []string{"stage.status"}},
		{name: "missing stage status", mutate: func(e *Event) { e.Stage.Status = "" }, fields: []string{"stage.status"}},
		{name: "invalid payload", mutate: func(e *Event) { e.Payload = json.RawMessage(`{nope`) }, fields: []string{"payload"}},
		{name: "every failure listed", mutate: func(e *Event) {
			*e = Event{V: 3, ID: "x", Agent: Agent{ParentSource: "guessed"}, Kind: "k", Stage: &Stage{ID: "deploy", Status: "paused"}, Payload: json.RawMessage(`{`)}
		}, fields: []string{"v", "id", "ts", "harness", "session_id", "agent.id", "agent.parent_source", "kind", "stage.id", "stage.status", "payload"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := sampleEvent()
			tt.mutate(&e)
			err := e.Validate()
			if tt.fields == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("Validate() = %v, want *ValidationError", err)
			}
			var got []string
			for _, f := range ve.Fields {
				got = append(got, f.Field)
				if f.Reason == "" {
					t.Errorf("field %s has no reason", f.Field)
				}
			}
			if !reflect.DeepEqual(got, tt.fields) {
				t.Errorf("failing fields = %v, want %v", got, tt.fields)
			}
			for _, f := range tt.fields {
				if !ve.Has(f) {
					t.Errorf("Has(%q) = false", f)
				}
				if !strings.Contains(err.Error(), f+":") {
					t.Errorf("message %q does not name %s", err.Error(), f)
				}
			}
			if ve.Has("raw_ref") {
				t.Error("Has(raw_ref) = true")
			}
		})
	}
}

func TestValidationMessages(t *testing.T) {
	e := sampleEvent()
	e.SessionID = ""
	e.Agent.ParentSource = "guessed"
	e.Kind = "agent.teleport"
	err := e.Validate()
	want := `event: invalid: session_id: required; ` +
		`agent.parent_source: "guessed" is not one of explicit, inferred, unknown; ` +
		`kind: "agent.teleport" is not a v0 kind; send it as "note"`
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}

// TestValidateIdentifiers (loop round 2, item 1): harness, session_id,
// change_id, agent.id and agent.parent_id must be safe identifiers.
func TestValidateIdentifiers(t *testing.T) {
	long := strings.Repeat("a", MaxIdentLen)
	bad := []struct {
		name, v string
	}{
		{"path traversal", "../../etc"},
		{"embedded dot-dot", "a..b"},
		{"trailing dot-dot", "a.."},
		{"leading dash flag", "-rf"},
		{"leading dot", ".hidden"},
		{"leading underscore", "_x"},
		{"129 characters", long + "a"},
		{"slash", "a/b"},
		{"backslash", `a\b`},
		{"space", "a b"},
		{"newline", "a\nb"},
		{"nul", "a\x00b"},
		{"non-ASCII letter", "café"},
		{"colon", "c:x"},
	}
	good := []string{"main", "a", "0", long, "claude-code", "2.1.332", "a.b.c", "add-auth", "a_b-c.d",
		"5f0c2a9e-1b7d-4c3e-9a10-2d4e6f8a0b1c", "a1cf72e0", "A9"}

	fields := []struct {
		name     string
		required bool
		set      func(e *Event, v string)
	}{
		{"harness", true, func(e *Event, v string) { e.Harness = v }},
		{"session_id", true, func(e *Event, v string) { e.SessionID = v }},
		{"change_id", false, func(e *Event, v string) { e.ChangeID = v }},
		{"agent.id", true, func(e *Event, v string) { e.Agent.ID = v }},
		{"agent.parent_id", false, func(e *Event, v string) { e.Agent.ParentID = v }},
	}
	for _, f := range fields {
		t.Run(f.name, func(t *testing.T) {
			for _, b := range bad {
				e := sampleEvent()
				f.set(&e, b.v)
				var ve *ValidationError
				if err := e.Validate(); !errors.As(err, &ve) || len(ve.Fields) != 1 || !ve.Has(f.name) {
					t.Errorf("%s %q: Validate() = %v, want only %s", b.name, b.v, err, f.name)
				} else if strings.Contains(err.Error(), b.v) && b.v != "" {
					t.Errorf("%s: message echoes the value: %v", b.name, err)
				}
			}
			for _, v := range good {
				e := sampleEvent()
				f.set(&e, v)
				if err := e.Validate(); err != nil {
					t.Errorf("%q: Validate() = %v, want nil", v, err)
				}
			}
			e := sampleEvent()
			f.set(&e, "")
			err := e.Validate()
			if f.required && (err == nil || !strings.Contains(err.Error(), f.name+": required")) {
				t.Errorf("empty: Validate() = %v, want %s required", err, f.name)
			}
			if !f.required && err != nil {
				t.Errorf("empty optional: Validate() = %v, want nil", err)
			}
		})
	}
}

func TestValidIdent(t *testing.T) {
	if !ValidIdent(MainAgentID) {
		t.Error("MainAgentID must be a valid identifier")
	}
	for _, s := range []string{"", "..", ".", "-", "a..", strings.Repeat("x", MaxIdentLen+1)} {
		if ValidIdent(s) {
			t.Errorf("ValidIdent(%q) = true", s)
		}
	}
}

// TestValidateExtra (loop round 2, item 4).
func TestValidateExtra(t *testing.T) {
	kelvin := string(rune(0x212A)) // Kelvin sign, folds to "k"
	longS := string(rune(0x017F))  // long s, folds to "s"
	tests := []struct {
		name   string
		extra  map[string]json.RawMessage
		fields []string
	}{
		{"valid values", map[string]json.RawMessage{"x_a": json.RawMessage(`{"b":[1]}`), "x_b": json.RawMessage(`null`)}, nil},
		{"invalid value", map[string]json.RawMessage{"x_bad": json.RawMessage(`{nope`)}, []string{"x_bad"}},
		{"empty value", map[string]json.RawMessage{"x_empty": nil}, []string{"x_empty"}},
		{"exact known name", map[string]json.RawMessage{"kind": json.RawMessage(`"note"`)}, []string{"kind"}},
		{"upper-case known name", map[string]json.RawMessage{"Session_ID": json.RawMessage(`"s"`)}, []string{"Session_ID"}},
		{"kelvin sign", map[string]json.RawMessage{kelvin + "ind": json.RawMessage(`"note"`)}, []string{kelvin + "ind"}},
		{"long s", map[string]json.RawMessage{longS + "tage": json.RawMessage(`{}`)}, []string{longS + "tage"}},
		{"sorted, all listed", map[string]json.RawMessage{
			"z_bad": json.RawMessage(`[`), "V": json.RawMessage(`0`), "m_ok": json.RawMessage(`1`),
		}, []string{"V", "z_bad"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := sampleEvent()
			e.Extra = tt.extra
			err := e.Validate()
			if tt.fields == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("Validate() = %v, want *ValidationError", err)
			}
			var got, want []string
			for _, f := range ve.Fields {
				got = append(got, f.Field)
			}
			for _, k := range tt.fields { // tt.fields lists Extra keys
				want = append(want, "extra["+strconv.Quote(k)+"]")
				if ve.Has(k) {
					t.Errorf("Has(%q) = true; an Extra key must not read as a known field", k)
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("failing fields = %q, want %q", got, want)
			}
		})
	}
}

// TestValidateExtraKeyCannotInjectLogLines (loop round 3, item 2).
func TestValidateExtraKeyCannotInjectLogLines(t *testing.T) {
	e := sampleEvent()
	e.Extra = map[string]json.RawMessage{"x\nINJECT": json.RawMessage(`{`)}
	err := e.Validate()
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 1 {
		t.Fatalf("Validate() = %v", err)
	}
	if want := `extra["x\nINJECT"]`; ve.Fields[0].Field != want {
		t.Errorf("Field = %q, want %q", ve.Fields[0].Field, want)
	}
	if strings.ContainsAny(err.Error(), "\n\r") {
		t.Errorf("message spans lines: %q", err.Error())
	}
}

// TestValidateWorkflowRun checks the workflow.run payload rule (FR-36,
// ADR-059): run_id keys the projection's run map, so it must be a safe
// identifier, and status must be one of WorkflowStatuses.
func TestValidateWorkflowRun(t *testing.T) {
	base := Event{
		V: SchemaVersion, ID: "01JDK3W8Q2M7X4T9B6N5R0C10Y", TS: time.Date(2026, 11, 28, 3, 14, 15, 0, time.UTC),
		Harness: "claude-code", SessionID: "s1", Agent: Agent{ID: MainAgentID}, Kind: KindWorkflowRun,
	}
	tests := []struct {
		name    string
		payload string
		fields  []string // failing fields, nil for valid
	}{
		{"launched", `{"run_id":"wf_db8d1c8f-5be","status":"launched","name":"review"}`, nil},
		{"every status", `{"run_id":"wf_1","status":"unknown"}`, nil},
		{"missing payload", ``, []string{"payload"}},
		{"array", `[1]`, []string{"payload"}},
		{"null", `null`, []string{"payload.run_id", "payload.status"}},
		{"no run id", `{"status":"done"}`, []string{"payload.run_id"}},
		{"run id unsafe", `{"run_id":"../x","status":"done"}`, []string{"payload.run_id"}},
		{"run id not a string", `{"run_id":7,"status":"done"}`, []string{"payload"}},
		{"bad status", `{"run_id":"wf_1","status":"completed"}`, []string{"payload.status"}},
		{"no status", `{"run_id":"wf_1"}`, []string{"payload.status"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := base
			if tt.payload != "" {
				e.Payload = json.RawMessage(tt.payload)
			}
			err := e.Validate()
			if tt.fields == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("Validate() = %v, want *ValidationError", err)
			}
			var got []string
			for _, f := range ve.Fields {
				got = append(got, f.Field)
			}
			if !reflect.DeepEqual(got, tt.fields) {
				t.Errorf("failing fields %v, want %v", got, tt.fields)
			}
		})
	}
	for _, s := range WorkflowStatuses() {
		e := base
		e.Payload = json.RawMessage(`{"run_id":"wf_1","status":"` + s + `"}`)
		if err := e.Validate(); err != nil {
			t.Errorf("status %q: %v", s, err)
		}
	}
}
