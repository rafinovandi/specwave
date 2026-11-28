package claudecode

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// Harness is the {harness} path segment of POST /v1/hooks/{harness} for
// Claude Code (ARCHITECTURE §8).
const Harness = "claude-code"

// eventPermissionRequest is the only hook whose response the server holds
// for a human decision (ARCHITECTURE §7.4).
const eventPermissionRequest = "PermissionRequest"

// HookEventName returns the top-level hook_event_name of a hook payload, or
// "" when the payload is not a JSON object or has no such string field. It
// reads top-level keys only and skips every value it does not need, so the
// forwarder never decodes the whole payload (add-hook-forwarder design).
func HookEventName(payload []byte) string {
	dec := json.NewDecoder(bytes.NewReader(payload))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return ""
	}
	name := ""
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		key, ok := tok.(string)
		if !ok {
			return ""
		}
		if key != "hook_event_name" {
			if err := skipValue(dec); err != nil {
				return ""
			}
			continue
		}
		var s string
		if err := dec.Decode(&s); err != nil {
			return "" // not a string: treat the payload as unknown
		}
		name = s // a later duplicate wins, as in JavaScript's JSON.parse
	}
	return name
}

// skipValue consumes one JSON value without building it.
func skipValue(dec *json.Decoder) error {
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		switch tok {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}

// Held reports whether the server may hold its answer to a hook named
// event while a human decides, so the forwarder must wait longer than the
// hold window (FR-60). Only PermissionRequest is held.
func Held(event string) bool { return event == eventPermissionRequest }

// HeldEvent is Held for the event named in payload.
func HeldEvent(payload []byte) bool { return Held(HookEventName(payload)) }

// ResponseAllowed reports whether body, already known to be one JSON
// object, may be printed on the stdout of a command hook for event. Only the
// shapes in the hook contract pass (specwave-hook-contract, ADR-012,
// ADR-013), each byte for byte:
//
//   - every event: {}
//   - PreToolUse, PostToolUse: {"hookSpecificOutput":{"hookEventName":<event>,"additionalContext":<string>}}
//   - PreToolUse: {"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":<string>}}
//   - SubagentStop, Stop: {"decision":"block","reason":<string>}
//   - PermissionRequest: {"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}
//     or the same with {"behavior":"deny"} and an optional "message" string
//
// Anything else is refused: continue, updatedInput, updatedPermissions,
// permissionDecision "allow" or "ask", the legacy decision "approve",
// a decision object outside PermissionRequest, extra keys, or a
// hookEventName that does not match event. Keys are matched exactly and a
// duplicate key's last value wins, which is how JavaScript's JSON.parse
// reads the body.
func ResponseAllowed(event string, body []byte) bool {
	top, ok := object(body)
	if !ok {
		return false
	}
	if len(top) == 0 {
		return true
	}
	switch event {
	case "PreToolUse", "PostToolUse":
		hso, ok := onlyHookSpecific(top, event)
		if !ok {
			return false
		}
		if hasExactly(hso, "hookEventName", "additionalContext") {
			return isString(hso["additionalContext"])
		}
		return event == "PreToolUse" &&
			hasExactly(hso, "hookEventName", "permissionDecision", "permissionDecisionReason") &&
			stringIs(hso["permissionDecision"], "deny") && isString(hso["permissionDecisionReason"])
	case "SubagentStop", "Stop":
		return hasExactly(top, "decision", "reason") && stringIs(top["decision"], "block") && isString(top["reason"])
	case eventPermissionRequest:
		hso, ok := onlyHookSpecific(top, event)
		if !ok || !hasExactly(hso, "hookEventName", "decision") {
			return false
		}
		d, ok := object(hso["decision"])
		if !ok {
			return false
		}
		switch {
		case hasExactly(d, "behavior"):
			return stringIs(d["behavior"], "allow") || stringIs(d["behavior"], "deny")
		case hasExactly(d, "behavior", "message"):
			return stringIs(d["behavior"], "deny") && isString(d["message"])
		}
		return false
	}
	return false
}

// onlyHookSpecific returns the hookSpecificOutput object when it is top's
// only key and its hookEventName is event.
func onlyHookSpecific(top map[string]json.RawMessage, event string) (map[string]json.RawMessage, bool) {
	if !hasExactly(top, "hookSpecificOutput") {
		return nil, false
	}
	hso, ok := object(top["hookSpecificOutput"])
	if !ok || !stringIs(hso["hookEventName"], event) {
		return nil, false
	}
	return hso, true
}

// object decodes raw as a JSON object; null and every other type fail.
func object(raw []byte) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

// hasExactly reports whether m has exactly the given keys.
func hasExactly(m map[string]json.RawMessage, keys ...string) bool {
	if len(m) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	return true
}

func isString(raw json.RawMessage) bool {
	var s string
	return len(raw) > 0 && raw[0] == '"' && json.Unmarshal(raw, &s) == nil
}

func stringIs(raw json.RawMessage, want string) bool {
	var s string
	return isString(raw) && json.Unmarshal(raw, &s) == nil && s == want
}
