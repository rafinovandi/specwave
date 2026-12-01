package event

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// MaxIdentLen is the longest harness, session_id, change_id, agent.id or
// agent.parent_id Validate accepts.
const MaxIdentLen = 128

// identRule describes the identifier format, for messages.
const identRule = `must match [A-Za-z0-9][A-Za-z0-9._-]{0,127} and not contain ".."`

// ValidIdent reports whether s is a safe identifier: 1 to MaxIdentLen ASCII
// letters, digits, '.', '_' or '-', starting with a letter or digit, with no
// "..". Identifiers name paths (sessions/<session_id>/) and are passed as
// arguments (openspec --change <change_id>), so this rules out path
// traversal and a leading "-" read as a flag. MainAgentID is valid.
//
// Identifiers are case-sensitive ("Abc" and "abc" differ), but the default
// macOS and Windows file systems are case-insensitive, so two session ids
// that differ only in case would share a directory there. The store must
// compare session directory names case-insensitively (follow-up for
// add-event-store).
func ValidIdent(s string) bool {
	if len(s) == 0 || len(s) > MaxIdentLen || !isAlnum(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case isAlnum(c), c == '_', c == '-':
		case c == '.':
			if s[i-1] == '.' {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
}

// FieldError is one failing field. Field uses the JSON path, for example
// "session_id" or "agent.parent_source".
type FieldError struct {
	Field  string
	Reason string
}

func (f FieldError) String() string { return f.Field + ": " + f.Reason }

// ValidationError lists every field that failed, in schema order.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = f.String()
	}
	return "event: invalid: " + strings.Join(parts, "; ")
}

// Has reports whether field is among the failures.
func (e *ValidationError) Has(field string) bool {
	for _, f := range e.Fields {
		if f.Field == field {
			return true
		}
	}
	return false
}

// Validate checks an event before it enters the pipeline. It returns nil or a
// *ValidationError naming every failing field:
//
//   - v is SchemaVersion;
//   - id is a canonical ULID; ts is set;
//   - harness, session_id, agent.id and kind are non-empty;
//   - harness, session_id, agent.id, and agent.parent_id and change_id when
//     set, are safe identifiers (ValidIdent);
//   - kind is a v0 kind (anything else must be sent as KindNote, FR-13);
//   - agent.parent_source, when set, is explicit, inferred or unknown;
//   - stage, when present, has a known id and status;
//   - payload, when present, and every Extra value are valid JSON;
//   - a workflow.run payload is an object with a safe run_id and a status
//     from WorkflowStatuses (FR-36);
//   - no Extra key case-folds (strings.EqualFold, Unicode simple folding as
//     in encoding/json) to a known field name, since a reader would merge it
//     into that field.
//
// Failures in Extra are named extra[<key quoted with strconv.Quote>], for
// example extra["x_bad"], so a key holding a newline cannot forge a log line
// and a key spelled like a known field is not mistaken for it.
//
// Readers replaying a log do not call Validate (see the package comment).
func (e Event) Validate() error {
	var errs []FieldError
	add := func(field, format string, args ...any) {
		errs = append(errs, FieldError{Field: field, Reason: fmt.Sprintf(format, args...)})
	}

	if e.V != SchemaVersion {
		add("v", "is %d, want %d", e.V, SchemaVersion)
	}
	switch {
	case e.ID == "":
		add("id", "required")
	case !ValidID(e.ID):
		add("id", "%q is not a ULID", e.ID)
	}
	if e.TS.IsZero() {
		add("ts", "required")
	}
	ident := func(field, v string, required bool) {
		switch {
		case v == "":
			if required {
				add(field, "required")
			}
		case !ValidIdent(v):
			add(field, identRule)
		}
	}
	ident("harness", e.Harness, true)
	ident("session_id", e.SessionID, true)
	ident("change_id", e.ChangeID, false)
	ident("agent.id", e.Agent.ID, true)
	ident("agent.parent_id", e.Agent.ParentID, false)
	if e.Agent.ParentSource != "" && !oneOf(e.Agent.ParentSource, parentSources[:]) {
		add("agent.parent_source", "%q is not one of %s", e.Agent.ParentSource, strings.Join(parentSources[:], ", "))
	}
	switch {
	case e.Kind == "":
		add("kind", "required")
	case !Known(e.Kind):
		add("kind", "%q is not a v0 kind; send it as %q", e.Kind, KindNote)
	}
	if e.Stage != nil {
		if !oneOf(e.Stage.ID, stageIDs[:]) {
			add("stage.id", "%q is not one of %s", e.Stage.ID, strings.Join(stageIDs[:], ", "))
		}
		if !oneOf(e.Stage.Status, stageStatuses[:]) {
			add("stage.status", "%q is not one of %s", e.Stage.Status, strings.Join(stageStatuses[:], ", "))
		}
	}
	if len(e.Payload) > 0 && !json.Valid(e.Payload) {
		add("payload", "not valid JSON")
	} else if e.Kind == KindWorkflowRun {
		validateWorkflowRun(e.Payload, add)
	}
	if len(e.Extra) > 0 {
		keys := make([]string, 0, len(e.Extra))
		for k := range e.Extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			field := "extra[" + strconv.Quote(k) + "]"
			if isKnownField(k) {
				add(field, "case-folds to a known field; set the field itself")
			} else if !json.Valid(e.Extra[k]) {
				add(field, "not valid JSON")
			}
		}
	}

	if errs == nil {
		return nil
	}
	return &ValidationError{Fields: errs}
}

// validateWorkflowRun checks a KindWorkflowRun payload (FR-36): a JSON
// object whose run_id is a safe identifier (it keys the projection's run
// map) and whose status is one of WorkflowStatuses. Other keys are not
// checked; readers treat them as optional.
func validateWorkflowRun(payload json.RawMessage, add func(field, format string, args ...any)) {
	var p struct {
		RunID  *string `json:"run_id"`
		Status *string `json:"status"`
	}
	if len(payload) == 0 || json.Unmarshal(payload, &p) != nil {
		add("payload", "a %s payload must be a JSON object with run_id and status", KindWorkflowRun)
		return
	}
	switch {
	case p.RunID == nil:
		add("payload.run_id", "required")
	case !ValidIdent(*p.RunID):
		add("payload.run_id", identRule)
	}
	switch {
	case p.Status == nil:
		add("payload.status", "required")
	case !oneOf(*p.Status, workflowStatuses[:]):
		add("payload.status", "%q is not one of %s", *p.Status, strings.Join(workflowStatuses[:], ", "))
	}
}

func oneOf(s string, set []string) bool {
	for _, v := range set {
		if s == v {
			return true
		}
	}
	return false
}
