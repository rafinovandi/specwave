package claudecode

import (
	"bytes"
	"encoding/json"
	"strconv"

	"github.com/santekno/specwave/internal/adapter"
)

// Harness is the {harness} path segment of POST /v1/hooks/{harness} for
// Claude Code (ARCHITECTURE §8).
const Harness = "claude-code"

// eventPermissionRequest is the only hook whose response the server holds
// for a human decision (ARCHITECTURE §7.4).
const eventPermissionRequest = "PermissionRequest"

// hookEventNameKey is the top-level key HookEventName looks for, with quotes.
const hookEventNameKey = `"hook_event_name"`

// HookEventName returns the top-level hook_event_name of a hook payload, or
// "" when the payload is not a JSON object or has no such string field. The
// handler and the forwarder call it on every hook, so it is one linear byte
// scan that validates each value it skips without decoding it (about 1-3 ms
// for a 1 MiB body; the json.Decoder token walk it replaced took up to about
// 120 ms, add-hook-ingest loop round 2).
//
// Its results are those of that token walk, kept as the test oracle
// (hookEventNameTokens; TestHookEventNameMatchesOracle, FuzzHookEventName):
// a later duplicate wins, as in JavaScript's JSON.parse, and a null value
// resets it to ""; a value that is neither a string nor null, a syntax error
// before the object closes, a number outside float64 range, and a missing or
// trailing comma all give "". The scan ends at the first '}' or ']' (or the
// end of input) where a member could start; bytes after it are not read. It
// cannot stop at the first match, because a later duplicate or a later
// syntax error changes the result.
func HookEventName(payload []byte) string {
	d := payload
	i := skipWS(d, 0)
	if i >= len(d) || d[i] != '{' {
		return ""
	}
	i++
	name := ""
	for first := true; ; first = false {
		i = skipWS(d, i)
		if i >= len(d) || d[i] == '}' || d[i] == ']' {
			return name
		}
		if !first {
			if d[i] != ',' {
				return ""
			}
			i = skipWS(d, i+1)
		}
		if i >= len(d) || d[i] != '"' {
			return ""
		}
		end := checkedStringEnd(d, i)
		if end < 0 {
			return ""
		}
		isName := keyIs(d[i:end], hookEventNameKey)
		i = skipWS(d, end)
		if i >= len(d) || d[i] != ':' {
			return ""
		}
		i = skipWS(d, i+1)
		if !isName {
			if i = checkedValueEnd(d, i); i < 0 {
				return ""
			}
			continue
		}
		switch {
		case i < len(d) && d[i] == '"':
			end := checkedStringEnd(d, i)
			if end < 0 {
				return ""
			}
			s, ok := jsonString(d[i:end])
			if !ok {
				return ""
			}
			name, i = s, end
		case bytes.HasPrefix(d[i:], []byte("null")):
			name, i = "", i+4 // decoding null into a string leaves it ""
		default:
			return "" // not a string: treat the payload as unknown
		}
	}
}

// keyIs reports whether the JSON string literal lit (quotes included)
// decodes to want (also quoted). Only a key with an escape is decoded.
func keyIs(lit []byte, want string) bool {
	if bytes.IndexByte(lit, '\\') < 0 {
		return string(lit) == want
	}
	s, ok := jsonString(lit)
	return ok && `"`+s+`"` == want
}

// checkedStringEnd returns the index just past the JSON string starting at
// d[i] ('"'), or -1 when it is unterminated or invalid (a control character,
// or an escape other than \" \\ \/ \b \f \n \r \t \uXXXX). Invalid UTF-8 is
// allowed, as encoding/json allows it.
func checkedStringEnd(d []byte, i int) int {
	for j := i + 1; j < len(d); j++ {
		switch c := d[j]; {
		case c == '"':
			return j + 1
		case c < 0x20:
			return -1
		case c == '\\':
			if j+1 >= len(d) {
				return -1
			}
			switch d[j+1] {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				j++
			case 'u':
				if hex4(d[j:]) < 0 {
					return -1
				}
				j += 5
			default:
				return -1
			}
		}
	}
	return -1
}

// checkedValueEnd returns the index just past the JSON value starting at
// d[i], or -1 when it is incomplete or invalid. It keeps its own stack, so
// nesting depth costs memory, not recursion.
func checkedValueEnd(d []byte, i int) int {
	var stack []byte // '{' or '[' per open container
	for {
		// A value starts at i.
		i = skipWS(d, i)
		if i >= len(d) {
			return -1
		}
		switch c := d[i]; c {
		case '{', '[':
			closer := byte('}')
			if c == '[' {
				closer = ']'
			}
			j := skipWS(d, i+1)
			if j < len(d) && d[j] == closer {
				i = j + 1 // an empty container is a whole value
				break
			}
			i = j
			stack = append(stack, c)
			if c == '{' {
				if i = memberValue(d, i); i < 0 {
					return -1
				}
			}
			continue
		case '"':
			i = checkedStringEnd(d, i)
		case 't':
			i = literalEnd(d, i, "true")
		case 'f':
			i = literalEnd(d, i, "false")
		case 'n':
			i = literalEnd(d, i, "null")
		default:
			i = checkedNumberEnd(d, i)
		}
		if i < 0 {
			return -1
		}
		if i = closeValues(d, i, &stack); i < 0 || len(stack) == 0 {
			return i
		}
	}
}

// closeValues runs after a value that ended at i: it closes containers until
// one takes another value, and returns where that value starts. With the
// stack empty it returns i itself: the outer value is complete.
func closeValues(d []byte, i int, stack *[]byte) int {
	for len(*stack) > 0 {
		i = skipWS(d, i)
		if i >= len(d) {
			return -1
		}
		top := (*stack)[len(*stack)-1]
		switch {
		case d[i] == ',':
			i = skipWS(d, i+1)
			if top == '{' {
				return memberValue(d, i)
			}
			return i
		case top == '{' && d[i] == '}', top == '[' && d[i] == ']':
			*stack = (*stack)[:len(*stack)-1]
			i++
		default:
			return -1
		}
	}
	return i
}

// memberValue reads an object key and its colon at d[i] and returns where
// the member's value starts, or -1.
func memberValue(d []byte, i int) int {
	if i >= len(d) || d[i] != '"' {
		return -1
	}
	if i = checkedStringEnd(d, i); i < 0 {
		return -1
	}
	i = skipWS(d, i)
	if i >= len(d) || d[i] != ':' {
		return -1
	}
	return i + 1
}

// literalEnd returns the index just past lit at d[i], or -1.
func literalEnd(d []byte, i int, lit string) int {
	if !bytes.HasPrefix(d[i:], []byte(lit)) {
		return -1
	}
	return i + len(lit)
}

// checkedNumberEnd returns the index just past the JSON number at d[i], or
// -1 when there is none or it lies outside float64 range (the token walk
// decoded every number into a float64 and failed there).
// strconv.ParseFloat runs only for a number that might be that large.
func checkedNumberEnd(d []byte, i int) int {
	start := i
	if i < len(d) && d[i] == '-' {
		i++
	}
	intDigits := 0
	switch {
	case i < len(d) && d[i] == '0':
		i++
	case i < len(d) && d[i] >= '1' && d[i] <= '9':
		for i < len(d) && d[i] >= '0' && d[i] <= '9' {
			i++
			intDigits++
		}
	default:
		return -1
	}
	if i >= len(d) || (d[i] != '.' && d[i] != 'e' && d[i] != 'E') {
		if intDigits > 308 { // a plain integer is checked only when that long
			if _, err := strconv.ParseFloat(string(d[start:i]), 64); err != nil {
				return -1
			}
		}
		return i
	}
	if d[i] == '.' {
		i++
		j := i
		for i < len(d) && d[i] >= '0' && d[i] <= '9' {
			i++
		}
		if i == j {
			return -1
		}
	}
	exp := 0
	if i < len(d) && (d[i] == 'e' || d[i] == 'E') {
		i++
		neg := false
		if i < len(d) && (d[i] == '+' || d[i] == '-') {
			neg = d[i] == '-'
			i++
		}
		j := i
		for i < len(d) && d[i] >= '0' && d[i] <= '9' {
			if exp < 1<<20 {
				exp = exp*10 + int(d[i]-'0')
			}
			i++
		}
		if i == j {
			return -1
		}
		if neg {
			exp = -exp
		}
	}
	// |value| < 10^(intDigits+exp), so up to 10^308 it cannot overflow.
	if intDigits+exp > 308 {
		if _, err := strconv.ParseFloat(string(d[start:i]), 64); err != nil {
			return -1
		}
	}
	return i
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
//   - PreToolUse: {"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":adapter.PauseReason}}
//     (the soft pause; the fixed reason only, add-soft-pause)
//   - SubagentStop, Stop: {"decision":"block","reason":<string>}
//   - PermissionRequest: {"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}
//     or the same with {"behavior":"deny"} and an optional "message" string
//
// Anything else is refused: continue, updatedInput, updatedPermissions,
// permissionDecision "allow" or "ask", a deny with any other reason, the
// legacy decision "approve",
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
			stringIs(hso["permissionDecision"], permissionDeny) && stringIs(hso["permissionDecisionReason"], adapter.PauseReason)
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
