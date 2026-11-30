package claudecode

import (
	"encoding/json"
	"errors"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/event"
)

// Permission extracts the permission request of a PermissionRequest
// payload: the session, the requesting agent (agent_id, else the
// orchestrator), the tool (tool_name), the command (tool_input.command, at
// most MaxContent bytes of it), and tool_input. It reports false for any
// other payload, malformed JSON, or an identifier Normalize would refuse,
// so a request is held only when Normalize made an approval.request for it.
//
// The result is for the broker's memory only (ARCHITECTURE §7.4): with
// capture off the logged approval.request holds only hashes, and nothing in
// this result may be logged or published.
func (a *Adapter) Permission(raw []byte) (*adapter.PermissionRequest, bool) {
	f, ok := decodeObject(raw)
	if !ok || f.str("hook_event_name") != eventPermissionRequest {
		return nil, false
	}
	sid := f.str("session_id")
	if !event.ValidIdent(sid) || sid == UnknownSession {
		return nil, false
	}
	agent := event.MainAgentID
	if f.present("agent_id") {
		id := f.str("agent_id")
		if !event.ValidIdent(id) || id == event.MainAgentID {
			return nil, false
		}
		agent = id
	}
	in := f.obj("tool_input")
	cmd, _ := cutEncoded(in.str("command"), MaxContent)
	var input json.RawMessage
	if r := f.raw("tool_input"); len(r) > 0 && len(r) <= MaxContent {
		input = append(json.RawMessage(nil), r...)
	}
	return &adapter.PermissionRequest{
		SessionID: sid,
		AgentID:   agent,
		Tool:      short(f.str("tool_name")),
		Command:   cmd,
		Input:     input,
	}, true
}

// permissionResponse is the PermissionRequest decision body. Field order is
// the contract's: hookSpecificOutput.hookEventName, then decision, an object
// (ARCHITECTURE §7.4, FR-65).
type permissionResponse struct {
	HookSpecificOutput permissionOutput `json:"hookSpecificOutput"`
}

type permissionOutput struct {
	HookEventName string             `json:"hookEventName"`
	Decision      permissionDecision `json:"decision"`
}

type permissionDecision struct {
	Behavior string `json:"behavior"`
	Message  string `json:"message,omitempty"`
}

// ErrNotHuman is returned by Decision for a decision with no By: only a
// human decision from the token-gated API may be rendered (SEC-07).
var ErrNotHuman = errors.New("claudecode: decision without a human")

// ErrOutcome is returned by Decision for an outcome other than allow or
// deny, and for allow with a message.
var ErrOutcome = errors.New("claudecode: outcome is not allow or deny")

// Decision renders a human decision as the PermissionRequest response:
//
//	{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}
//	{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"…"}}}
//
// decision is always an object; a deny with no message has only behavior.
// Nothing else is ever rendered: no updatedInput, no updatedPermissions, no
// continue, no interrupt (SEC-07, FR-6D). A decision with no By, an outcome
// other than allow or deny, or an allow with a message is an error and no
// body, so the caller answers with an empty body and Claude Code shows its
// own prompt.
func (a *Adapter) Decision(d adapter.Decision) ([]byte, error) {
	if d.By == "" {
		return nil, ErrNotHuman
	}
	var pd permissionDecision
	switch d.Outcome {
	case adapter.OutcomeAllow:
		if d.Message != "" {
			return nil, ErrOutcome
		}
		pd.Behavior = string(adapter.OutcomeAllow)
	case adapter.OutcomeDeny:
		pd.Behavior, pd.Message = string(adapter.OutcomeDeny), d.Message
	default:
		return nil, ErrOutcome
	}
	return json.Marshal(permissionResponse{HookSpecificOutput: permissionOutput{
		HookEventName: eventPermissionRequest,
		Decision:      pd,
	}})
}
