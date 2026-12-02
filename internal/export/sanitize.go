package export

import (
	"bytes"
	"encoding/json"
	"sort"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/redact"
)

// shape is what a kept payload member must look like; anything else is
// dropped, so a listed key cannot carry an object of content.
type shape int

const (
	scalar     shape = iota // a JSON string, number, or boolean
	stringList              // an array of strings (workflow_task_ids)
	stringMap               // an object of string values (change.sync stages)
	openspec                // the change.sync openspec status: four strings
)

// fields is the metadata allowlist of one kind: payload key → shape.
type fields map[string]shape

// common are kept on every kind: the counters secret redaction writes
// (internal/redact), which say how many spans were masked and never what.
var common = fields{
	event.PayloadRedacted:        scalar,
	event.PayloadRedactionFailed: scalar,
}

var (
	toolFields = fields{
		"tool": scalar, "call_id": scalar, "duration_ms": scalar, "interrupted": scalar,
		"status": scalar, "child_type": scalar, "child_id": scalar, "background": scalar,
	}
	msgFields   = fields{"from": scalar, "to": scalar, "via": scalar, "call_id": scalar}
	steerFields = fields{"note_id": scalar, "via": scalar, "reason": scalar}
	stageFields = fields{"source": scalar, "skill": scalar, "trigger_id": scalar}
	taskFields  = fields{"task_id": scalar}
	pathFields  = fields{"path": scalar, "branch": scalar}
	pauseFields = fields{"reason": scalar}
)

// allow is the per-kind metadata allowlist of a redacted export (FR-71):
// tool names, paths, stages, timings, statuses, and token counts. Content
// keys (event.ContentKeys), summaries cut from content, and their hashes
// and lengths are never listed. Every kind of event.Kinds() has an entry
// (TestEveryKindHasAllowlist); an unknown kind keeps no payload.
var allow = map[event.Kind]fields{
	event.KindSessionStart: {"cwd": scalar, "permission_mode": scalar, "source": scalar, "model": scalar},
	event.KindSessionEnd:   {"cwd": scalar, "reason": scalar},
	event.KindStageEnter:   stageFields,
	event.KindStageExit:    stageFields,
	event.KindChangeSync: {
		"source": scalar, "schema": scalar, "completedTasks": scalar, "totalTasks": scalar,
		"archived": scalar, "stages": stringMap, "openspec": openspec,
	},
	event.KindAgentSpawn: {"background": scalar, "workflow_run_id": scalar, "workflow_link": scalar},
	event.KindAgentStop: {
		"exit": scalar, "status": scalar, "resumed": scalar, "background_count": scalar, "duration_ms": scalar,
		"workflow_run_id": scalar, "workflow_link": scalar, "workflow_task_ids": stringList,
	},
	event.KindMsgBrief:    msgFields,
	event.KindMsgReport:   msgFields,
	event.KindMsgRelay:    msgFields,
	event.KindMsgFollowup: msgFields,
	event.KindMsgResume:   msgFields,
	event.KindMsgError:    msgFields,
	event.KindToolPre:     toolFields,
	event.KindToolPost:    toolFields,
	event.KindToolFail:    toolFields,
	event.KindWorkflowRun: {
		"run_id": scalar, "status": scalar, "task_id": scalar, "call_id": scalar, "name": scalar, "script_path": scalar,
	},
	event.KindTaskCreated:      taskFields,
	event.KindTaskCompleted:    taskFields,
	event.KindApprovalRequest:  {"request_id": scalar, "tool": scalar, "call_id": scalar},
	event.KindApprovalDecision: {"request_id": scalar, "outcome": scalar, "by": scalar, "duration_ms": scalar},
	event.KindSteerQueued:      steerFields,
	event.KindSteerDelivered:   steerFields,
	event.KindSteerExpired:     steerFields,
	event.KindSteerWithdrawn:   steerFields,
	event.KindAgentPause:       pauseFields,
	event.KindAgentResume:      pauseFields,
	event.KindWorktreeCreate:   pathFields,
	event.KindWorktreeRemove:   pathFields,
	event.KindUsageTokens:      {"context_tokens": scalar, "peak_context_tokens": scalar, "window": scalar, "unavailable": scalar, "reason": scalar},
	event.KindNote:             {}, // only a known type, below
}

// noteTypes are the note types a redacted export names (ARCHITECTURE §5).
// A note of any other type keeps no payload at all.
var noteTypes = map[string]bool{
	"user_prompt": true, "task_notification": true, "skill": true, "turn_end": true, "notification": true,
	"version_warning": true, "unmapped_skill": true, "unknown_event": true, "invalid_identifier": true,
	"decode_error": true, "invalid_event": true, "queue_full": true, "pipeline_error": true,
	"hook_oversize": true, "unknown_harness": true, "response_rejected": true, "spawn_unmatched": true,
}

// openspecMembers are the members of the change.sync openspec status the
// projector reads (ARCHITECTURE §6).
var openspecMembers = []string{"state", "reason", "version", "notice"}

// masker re-runs secret masking on every exported event. It has no hash
// key: an export never carries one, and on a masking failure the content
// keys are reduced to their lengths (fail closed, SEC-06).
var masker = redact.New(redact.Options{})

// Event returns e as it goes into an export. With includeContent false it
// keeps the envelope and only the allowlisted payload members of e's kind
// (FR-71); with includeContent true it keeps e whole. Either way the result
// is masked by internal/redact, so a log written before secret masking
// still exports no known secret pattern (SEC-06).
func Event(e event.Event, includeContent bool) event.Event {
	out := e
	if !includeContent {
		out = event.Event{
			V: e.V, ID: e.ID, TS: e.TS, Harness: e.Harness, HarnessVersion: e.HarnessVersion,
			SessionID: e.SessionID, ChangeID: e.ChangeID, Agent: e.Agent, Kind: e.Kind,
			Payload: metadata(e.Kind, e.Payload),
		}
		if e.Stage != nil {
			st := *e.Stage
			out.Stage = &st
		}
	}
	out, _ = masker.Event(out)
	return out
}

// metadata returns the allowlisted members of payload for kind, or nil
// when none is kept.
func metadata(kind event.Kind, payload json.RawMessage) json.RawMessage {
	list, known := allow[kind]
	if !known || len(payload) == 0 {
		return nil
	}
	var members map[string]json.RawMessage // last duplicate wins, as in the projector
	if err := json.Unmarshal(payload, &members); err != nil || members == nil {
		return nil
	}
	kept := map[string]json.RawMessage{}
	if kind == event.KindNote {
		var typ string
		if raw, ok := members["type"]; ok && json.Unmarshal(raw, &typ) == nil && noteTypes[typ] {
			kept["type"] = raw
		}
	}
	for k, v := range members {
		s, ok := list[k]
		if !ok {
			s, ok = common[k]
		}
		if !ok {
			continue
		}
		if c, ok := keep(s, v); ok {
			kept[k] = c
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return encodeObject(kept)
}

// keep returns v when it has shape s (rebuilt for the object shapes, so
// only the expected members survive), or false.
func keep(s shape, v json.RawMessage) (json.RawMessage, bool) {
	switch s {
	case scalar:
		return v, isScalar(v)
	case stringList:
		var list []string
		if json.Unmarshal(v, &list) != nil || list == nil {
			return nil, false
		}
		b, err := json.Marshal(list)
		return b, err == nil
	case stringMap:
		var m map[string]json.RawMessage
		if json.Unmarshal(v, &m) != nil || m == nil {
			return nil, false
		}
		out := map[string]json.RawMessage{}
		for k, val := range m {
			var str string
			if json.Unmarshal(val, &str) == nil {
				out[k] = val
			}
		}
		return encodeObject(out), true
	case openspec:
		var m map[string]json.RawMessage
		if json.Unmarshal(v, &m) != nil || m == nil {
			return nil, false
		}
		out := map[string]json.RawMessage{}
		for _, k := range openspecMembers {
			var str string
			if val, ok := m[k]; ok && json.Unmarshal(val, &str) == nil {
				out[k] = val
			}
		}
		return encodeObject(out), true
	}
	return nil, false
}

// isScalar reports whether v is a JSON string, number, or boolean.
func isScalar(v json.RawMessage) bool {
	t := bytes.TrimSpace(v)
	if len(t) == 0 || !json.Valid(t) {
		return false
	}
	switch c := t[0]; {
	case c == '"', c == 't', c == 'f', c == '-', c >= '0' && c <= '9':
		return true
	}
	return false
}

// encodeObject writes m with sorted keys, compacted and HTML-escaped (the
// form event payloads are held in), so output is deterministic.
func encodeObject(m map[string]json.RawMessage) json.RawMessage {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		name, _ := json.Marshal(k)
		buf.Write(name)
		buf.WriteByte(':')
		val, err := json.Marshal(m[k]) // RawMessage: compacted and HTML-escaped
		if err != nil {
			val = []byte("null")
		}
		buf.Write(val)
	}
	buf.WriteByte('}')
	return buf.Bytes()
}
