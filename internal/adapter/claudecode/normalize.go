package claudecode

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/event"
)

// Claude Code hook event names: the FR-10 set this adapter maps.
const (
	evSessionStart        = "SessionStart"
	evSessionEnd          = "SessionEnd"
	evUserPromptSubmit    = "UserPromptSubmit"
	evUserPromptExpansion = "UserPromptExpansion"
	evPreToolUse          = "PreToolUse"
	evPostToolUse         = "PostToolUse"
	evPostToolUseFailure  = "PostToolUseFailure"
	evSubagentStart       = "SubagentStart"
	evSubagentStop        = "SubagentStop"
	evTaskCreated         = "TaskCreated"
	evTaskCompleted       = "TaskCompleted"
	evStop                = "Stop"
	evNotification        = "Notification"
)

// MinVersion is the oldest supported Claude Code release (TRD §9): 2.1.307
// fixed placeholder token usage in sub-agent transcripts.
const MinVersion = "2.1.307"

// UnknownSession is the session_id of a note made from a payload whose own
// session_id is missing, not a valid identifier, or equal to UnknownSession
// itself, so the note still passes event.Validate and cannot be mixed into
// a real session. Claude Code session ids are UUIDs.
const UnknownSession = "unknown"

// Note payload "type" values. A note's payload always has "type".
const (
	NoteDecodeError       = "decode_error"       // not JSON, or not a JSON object
	NoteUnknownEvent      = "unknown_event"      // hook event outside FR-10 (FR-13)
	NoteInvalidIdentifier = "invalid_identifier" // session_id or agent_id fails event.ValidIdent
	NoteVersionWarning    = "version_warning"    // harness below MinVersion (FR-14)
	NoteUserPrompt        = "user_prompt"        // UserPromptSubmit typed by the user
	NoteTaskNotification  = "task_notification"  // UserPromptSubmit carrying a background agent's result
	NoteSkill             = "skill"              // UserPromptExpansion (slash command or skill)
	NoteTurnEnd           = "turn_end"           // Stop: the agent ended its turn
	NoteNotification      = "notification"       // Notification
)

// maxSummary is the longest tool summary, in characters (design.md).
const maxSummary = 200

// MaxContent caps each content value (input, output, raw, raw_text, and
// every content string) at 64 KiB of its JSON-encoded form, escaping
// included. A payload has at most a handful of content keys, so an event
// line stays far below the store's 2 MiB line cap whatever the hook body
// holds (a 1 MiB body of '<' would otherwise encode to 6 MiB).
const MaxContent = 64 << 10

// maxPath is the longest path (cwd, transcript_path) kept.
const maxPath = 4096

// maxNoteKeys caps the key list kept for an unknown event when capture is
// off.
const maxNoteKeys = 64

// statuses are the status values kept from a background agent's result or
// an Agent tool response when capture is off; any other value is dropped.
// completed, async_launched: recorded on 2.1.332; the rest are the other
// background task states Claude Code reports.
var statuses = map[string]bool{
	"completed": true, "failed": true, "killed": true, "cancelled": true,
	"running": true, "pending": true, "async_launched": true,
}

// MinHashKey is the shortest HashKey the adapter uses, in bytes (256 bits,
// as add-hook-ingest creates). A shorter key counts as no key.
const MinHashKey = 32

// Options configures an Adapter.
type Options struct {
	// CaptureContent mirrors store.capture_content. When false, prompt
	// text, tool input and output, error text, and message bodies leave the
	// adapter only as a keyed hash and byte length (ARCHITECTURE §9). The
	// zero value is false: an Adapter built without config stores no
	// content.
	CaptureContent bool
	// HashKey is the per-store HMAC-SHA-256 key for every content hash and
	// for raw_ref. The adapter does no I/O: the caller creates the key
	// (add-hook-ingest: .specwave/run, 0600) and passes it. With an empty
	// key the adapter fails closed: it writes no *_hash key at all (never
	// an unkeyed SHA-256) and raw_ref carries no digest. A key shorter than
	// MinHashKey is treated as no key.
	HashKey []byte
	// NewID returns event ids. nil means event.NewID. Tests inject a
	// generator with a fixed clock for golden output.
	NewID func() string
}

// Adapter normalizes Claude Code hook payloads. It is stateless apart from
// its options and safe for concurrent use.
type Adapter struct {
	capture bool
	key     []byte
	newID   func() string
}

var _ adapter.Adapter = (*Adapter)(nil)

// New returns a Claude Code adapter. It copies opts.HashKey, and ignores
// one shorter than MinHashKey (fail closed: no hashes).
func New(opts Options) *Adapter {
	id := opts.NewID
	if id == nil {
		id = event.NewID
	}
	var key []byte
	if len(opts.HashKey) >= MinHashKey {
		key = append([]byte(nil), opts.HashKey...)
	}
	return &Adapter{capture: opts.CaptureContent, key: key, newID: id}
}

// Name returns Harness.
func (a *Adapter) Name() string { return Harness }

// Note renders a steering note for the hook behind an event of kind at
// (ARCHITECTURE §7.5, hook contract):
//
//   - tool.pre, tool.post (PreToolUse, PostToolUse):
//     {"hookSpecificOutput":{"hookEventName":<event>,"additionalContext":text}}
//   - agent.stop (SubagentStop): {"decision":"block","reason":text}
//
// Every other kind, tool.fail included (PostToolUseFailure takes no
// additionalContext in the contract), gives false. text is placed as one
// JSON string, verbatim; the result always passes ResponseAllowed.
func (a *Adapter) Note(at event.Kind, text string) ([]byte, bool) {
	var v any
	switch at {
	case event.KindToolPre:
		v = contextResponse{HSO: hookContext{Event: "PreToolUse", Context: text}}
	case event.KindToolPost:
		v = contextResponse{HSO: hookContext{Event: "PostToolUse", Context: text}}
	case event.KindAgentStop:
		v = blockResponse{Decision: "block", Reason: text}
	default:
		return nil, false
	}
	body, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	return body, true
}

// Pause renders the soft-pause refusal for the hook behind e (ARCHITECTURE
// §7.5, FR-6C): for a tool.pre (PreToolUse) only,
// {"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":adapter.PauseReason}}.
// Every other kind gives false, and so does a tool.pre of the
// SubagentHandback tool (pauseExempt). The decision is the constant "deny"
// and the reason the constant adapter.PauseReason; the result always passes
// ResponseAllowed.
func (a *Adapter) Pause(e event.Event) ([]byte, bool) {
	if e.Kind != event.KindToolPre || pauseExempt(e.Payload) {
		return nil, false
	}
	body, err := json.Marshal(denyResponse{HSO: hookDeny{Event: "PreToolUse", Decision: permissionDeny, Reason: adapter.PauseReason}})
	if err != nil {
		return nil, false
	}
	return body, true
}

// toolSubagentHandback is the tool through which a Claude Code sub-agent in
// auto mode (2.1.271+) delivers its report. A PreToolUse deny on it tells
// the sub-agent up to three times to call it again, then ends the sub-agent
// without delivering the report (hooks reference, read 2026-12-01; observed
// on 2.1.333, RESEARCH §5.8). Recorded in
// testdata/hooks/claude-code/2.1.333/pre-tool-use-subagent-handback.json.
const toolSubagentHandback = "SubagentHandback"

// pauseExempt reports whether a tool.pre payload names a tool the soft pause
// never denies: SubagentHandback, so a paused sub-agent still hands back its
// report (user decision 2026-12-01, add-soft-pause). It reads the neutral
// payload key "tool", which the adapter keeps with capture on and off; an
// unreadable payload is not exempt.
func pauseExempt(payload json.RawMessage) bool {
	var p struct {
		Tool string `json:"tool"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return false
	}
	return p.Tool == toolSubagentHandback
}

// permissionDeny is the only permissionDecision Specwave ever sends.
const permissionDeny = "deny"

// denyResponse is the pause shape of the hook contract; it has no other
// fields, so nothing else can be rendered.
type denyResponse struct {
	HSO hookDeny `json:"hookSpecificOutput"`
}

type hookDeny struct {
	Event    string `json:"hookEventName"`
	Decision string `json:"permissionDecision"`
	Reason   string `json:"permissionDecisionReason"`
}

// contextResponse and blockResponse are the two note shapes of the hook
// contract; they have no other fields, so nothing else can be rendered.
type contextResponse struct {
	HSO hookContext `json:"hookSpecificOutput"`
}

type hookContext struct {
	Event   string `json:"hookEventName"`
	Context string `json:"additionalContext"`
}

type blockResponse struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

// TranscriptPath returns the transcript of agentID in a session whose main
// transcript is hint (the session's transcript_path). Claude Code writes a
// sub-agent's transcript to <session transcript without .jsonl>/subagents/
// agent-<id>.jsonl (recorded on 2.1.332 as agent_transcript_path). It
// returns "" when hint is not a clean absolute .jsonl path or the ids are
// not valid identifiers.
//
// The adapter only checks shape. The transcript tailer must still confine
// itself (resolve symlinks, stay under the Claude Code projects directory,
// open read-only) before reading any path from an event.
func (a *Adapter) TranscriptPath(sessionID, agentID, hint string) string {
	if !cleanAbs(hint) || !strings.HasSuffix(hint, ".jsonl") {
		return ""
	}
	if agentID == "" || agentID == event.MainAgentID {
		return hint
	}
	if !event.ValidIdent(agentID) || !event.ValidIdent(sessionID) {
		return ""
	}
	base := strings.TrimSuffix(hint, ".jsonl")
	if filepath.Base(base) != sessionID {
		return ""
	}
	return filepath.Join(base, "subagents", "agent-"+agentID+".jsonl")
}

// Normalize maps one hook payload to CrewEvents. It never returns an error:
// malformed JSON, unknown events, and invalid identifiers each become one
// note (FR-13), and every event it returns passes event.Validate.
//
// Event mapping (FR-10):
//
//	SessionStart        session.start (+ note version_warning below MinVersion)
//	SessionEnd          session.end
//	UserPromptSubmit    note user_prompt, or note task_notification when the
//	                    prompt starts with <task-notification> (a background
//	                    agent's result; see parseTaskNotification); for main
//	                    with the checked transcript_path (see mainTranscript)
//	UserPromptExpansion note skill
//	PreToolUse          tool.pre
//	PostToolUse         tool.post (+ workflow.run for the Workflow tool, see
//	                    workflow.go)
//	PostToolUseFailure  tool.fail
//	SubagentStart       agent.spawn
//	SubagentStop        agent.stop
//	TaskCreated         task.created
//	TaskCompleted       task.completed
//	PermissionRequest   approval.request
//	Stop                note turn_end (for main with the checked
//	                    transcript_path)
//	Notification        note notification
//	anything else       note unknown_event with the raw payload (also
//	                    WorktreeCreate and WorktreeRemove, which the plugin
//	                    never registers, ADR-030)
//
// The tool events, agent.spawn and agent.stop carry the calling agent's cwd:
// worktree labels come from it (FR-75), never from a worktree hook.
//
// Payload keys are harness-neutral (ARCHITECTURE §5): cwd, permission_mode,
// source, reason, transcript_path, transcript_rejected, model, tool,
// call_id, summary, duration_ms, input, output, error, interrupted, prompt,
// prompt_hash, prompt_len, child_type, child_id, background, status,
// request_id, command, task_id, subject, text, exit, resumed,
// background_count, skill, args, expansion, run_id, name, script_path,
// workflow_run_id, workflow_link, workflow_task_ids, category, harness_version,
// min_version, event, field, raw, raw_text, keys, type, and for each content
// key K below also K_hash, K_len, K_truncated.
//
// Content keys are input, output, raw (JSON values) and error, prompt,
// command, subject, text, args, raw_text (strings). Hashes are lower-case
// hex HMAC-SHA-256 under Options.HashKey: of the UTF-8 bytes for strings, of
// the compact form (json.Compact, escapes as sent) for JSON values; K_len
// is the byte length of the same bytes. With no key no *_hash is written.
//
//   - Capture on: a value whose encoded form fits in MaxContent is kept. A
//     longer string is cut to fit, a longer JSON value is dropped, and either
//     gets K_truncated: true plus K_hash and K_len of the whole value. input,
//     output, and raw always carry K_hash and K_len.
//   - Capture off: every content key K becomes K_hash and K_len only; the
//     summary is the tool name; a note for an unknown event keeps only its
//     identifier-shaped top-level key names (others are counted in
//     keys_omitted); a task_notification keeps call_id only when it
//     is a short token and status only from a fixed set; a decode_error
//     keeps raw_hash and raw_len over the raw body bytes and no raw_text.
//
// prompt_hash and prompt_len are written whatever the setting, so
// correlation works with capture off.
//
// Short metadata (agent.type, agent.model, tool, call_id, the unknown event
// name, key names) has control characters removed and is cut to
// event.MaxIdentLen. cwd and transcript paths are kept only when absolute
// and clean (filepath.Clean(p) == p), a transcript only with a .jsonl
// suffix and, for a sub-agent, the <session>/subagents/agent-<id>.jsonl
// shape (or, at SubagentStop, the workflow agent shape
// <session>/subagents/workflows/<runId>/agent-<id>.jsonl); a rejected transcript path is dropped and the payload gets
// transcript_rejected: true, except on the user_prompt, task_notification
// and turn_end notes, which simply leave it out. The tailer must still
// confine its own reads.
func (a *Adapter) Normalize(raw []byte, meta adapter.Meta) ([]event.Event, error) {
	b := a.newBuilder(raw, meta)
	valid := json.Valid(raw) // the one validation pass over the body
	f, ok := fields(nil), false
	if valid {
		f, ok = splitObject(raw)
	}
	if !ok {
		return b.finish(b.decodeError(valid)), nil
	}
	b.event = f.str("hook_event_name")
	b.rawRef = a.rawRef(b.event, raw)

	sid := f.str("session_id")
	if !event.ValidIdent(sid) || sid == UnknownSession {
		return b.finish(b.invalidIdent("session_id", f)), nil
	}
	b.session = sid
	b.agent.Type = short(f.str("agent_type"))
	if f.present("agent_id") {
		id := f.str("agent_id")
		if !event.ValidIdent(id) || id == event.MainAgentID {
			return b.finish(b.invalidIdent("agent_id", f)), nil
		}
		b.agent.ID = id
	}

	var evs []event.Event
	switch b.event {
	case evSessionStart:
		evs = b.sessionStart(f)
	case evSessionEnd:
		p := obj{}
		p.put("cwd", cleanPath(f.str("cwd")))
		p.put("reason", short(f.str("reason")))
		evs = b.one(event.KindSessionEnd, p)
	case evUserPromptSubmit:
		evs = b.userPrompt(f)
	case evUserPromptExpansion:
		evs = b.skill(f)
	case evPreToolUse:
		evs = b.one(event.KindToolPre, b.tool(f, false))
	case evPostToolUse:
		evs = b.one(event.KindToolPost, b.tool(f, true))
		if f.str("tool_name") == workflowTool {
			if p, ok := b.workflowRun(f); ok {
				evs = append(evs, b.make(event.KindWorkflowRun, p))
			}
		}
	case evPostToolUseFailure:
		p := b.tool(f, false)
		p.put("duration_ms", f.int64p("duration_ms"))
		b.text(p, "error", f.str("error"))
		p.put("interrupted", f.boolp("is_interrupt"))
		evs = b.one(event.KindToolFail, p)
	case evSubagentStart, evSubagentStop:
		if b.agent.ID == event.MainAgentID {
			return b.finish(b.invalidIdent("agent_id", f)), nil
		}
		evs = b.subagent(f)
	case evTaskCreated, evTaskCompleted:
		evs = b.task(f)
	case eventPermissionRequest:
		evs = b.permission(f)
	case evStop:
		p := obj{"type": NoteTurnEnd}
		p.put("resumed", f.boolp("stop_hook_active"))
		p.put("background_count", f.count("background_tasks"))
		workflowTaskIDs(p, f)
		b.text(p, "text", f.str("last_assistant_message"))
		b.mainTranscript(p, f)
		evs = b.one(event.KindNote, p)
	case evNotification:
		p := obj{"type": NoteNotification}
		p.put("category", short(f.str("notification_type")))
		b.text(p, "text", f.str("message"))
		evs = b.one(event.KindNote, p)
	default:
		evs = b.unknownEvent(f)
	}
	return b.finish(evs), nil
}

// builder carries what every event made from one payload shares.
type builder struct {
	a       *Adapter
	raw     []byte
	ts      time.Time
	version string
	event   string
	rawRef  string
	session string
	agent   event.Agent
}

func (a *Adapter) newBuilder(raw []byte, meta adapter.Meta) *builder {
	ts := meta.Now
	if ts.IsZero() {
		ts = time.Now()
	}
	version := ""
	if _, ok := parseVersion(meta.HarnessVersion); ok {
		version = strings.Fields(meta.HarnessVersion)[0]
	}
	return &builder{
		a:       a,
		raw:     raw,
		ts:      ts.UTC().Truncate(time.Millisecond),
		version: version,
		rawRef:  a.rawRef("", raw),
		session: UnknownSession,
		agent:   event.Agent{ID: event.MainAgentID},
	}
}

// obj is a payload under construction. Empty values are dropped, so a field
// the harness did not send is absent rather than empty.
type obj map[string]any

func (p obj) put(k string, v any) {
	switch x := v.(type) {
	case string:
		if x == "" {
			return
		}
	case *bool:
		if x == nil {
			return
		}
	case *int64:
		if x == nil {
			return
		}
	case *int:
		if x == nil {
			return
		}
	}
	p[k] = v
}

// digest puts K_hash (when there is a key) and K_len for b.
func (b *builder) digest(p obj, k string, data []byte) {
	if h := b.a.mac(data); h != "" {
		p[k+"_hash"] = h
	}
	p[k+"_len"] = len(data)
}

// text puts a content string: with capture on the value, cut to MaxContent
// encoded bytes (then K_truncated, K_hash, K_len); with capture off only
// K_hash and K_len.
func (b *builder) text(p obj, k, s string) {
	if s == "" {
		return
	}
	if !b.a.capture {
		b.digest(p, k, []byte(s))
		return
	}
	cut, truncated := cutEncoded(s, MaxContent)
	p[k] = cut
	if truncated {
		p[k+"_truncated"] = true
		b.digest(p, k, []byte(s))
	}
}

// json puts a content JSON value: K_hash and K_len always, and with capture
// on the value itself when its encoded form fits in MaxContent, else
// K_truncated.
func (b *builder) json(p obj, k string, raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	c := compact(raw)
	b.digest(p, k, c)
	if !b.a.capture {
		return
	}
	if len(c) > MaxContent || escapedLen(c) > MaxContent {
		p[k+"_truncated"] = true
		return
	}
	p[k] = json.RawMessage(c) // json.Marshal escapes it when the payload is encoded
}

func (b *builder) one(kind event.Kind, p obj) []event.Event {
	return []event.Event{b.make(kind, p)}
}

func (b *builder) make(kind event.Kind, p obj) event.Event {
	return b.makeID(b.a.newID(), kind, p)
}

func (b *builder) makeID(id string, kind event.Kind, p obj) event.Event {
	// Only strings, numbers, booleans, string slices and valid raw JSON go
	// in, so Marshal cannot fail; the fallback keeps the event valid anyway.
	data, err := json.Marshal(p)
	if err != nil {
		data = []byte(`{"type":"encode_error"}`)
	}
	return event.Event{
		V:              event.SchemaVersion,
		ID:             id,
		TS:             b.ts,
		Harness:        Harness,
		HarnessVersion: b.version,
		SessionID:      b.session,
		Agent:          b.agent,
		Kind:           kind,
		Payload:        data,
		RawRef:         b.rawRef,
	}
}

// finish is the last guard: an event that fails event.Validate (none
// should) is replaced by a note naming the failure, attributed to the
// orchestrator, with a valid id and session.
func (b *builder) finish(evs []event.Event) []event.Event {
	for i, e := range evs {
		err := e.Validate()
		if err == nil {
			continue
		}
		data, _ := json.Marshal(obj{"type": "invalid_event", "error": err.Error()})
		e.Kind, e.Payload = event.KindNote, data
		e.Agent = event.Agent{ID: event.MainAgentID}
		if !event.ValidIdent(e.SessionID) {
			e.SessionID = UnknownSession
		}
		if !event.ValidID(e.ID) {
			e.ID = event.NewID()
		}
		evs[i] = e
	}
	return evs
}

func (b *builder) sessionStart(f fields) []event.Event {
	b.agent.Model = short(f.str("model"))
	p := obj{}
	p.put("cwd", cleanPath(f.str("cwd")))
	p.put("permission_mode", short(f.str("permission_mode")))
	p.put("source", short(f.str("source")))
	b.transcript(p, f.str("transcript_path"), transcriptOK(f.str("transcript_path")))
	p.put("model", b.agent.Model)
	evs := []event.Event{b.make(event.KindSessionStart, p)}
	if v, ok := parseVersion(b.version); ok {
		if min, _ := parseVersion(MinVersion); less(v, min) {
			evs = append(evs, b.make(event.KindNote, obj{
				"type":            NoteVersionWarning,
				"harness_version": b.version,
				"min_version":     MinVersion,
			}))
		}
	}
	return evs
}

// transcript puts transcript_path when ok, else transcript_rejected for a
// path the harness sent but that has the wrong shape.
func (b *builder) transcript(p obj, path string, ok bool) {
	switch {
	case path == "":
	case ok:
		p["transcript_path"] = path
	default:
		p["transcript_rejected"] = true
	}
}

// mainTranscript puts the orchestrator's transcript_path on a note made
// from UserPromptSubmit or Stop, so the context meter can start the
// orchestrator's tail when its session.start was missed (FR-50, design D3
// of show-agent-models). Only for main (no agent_id in the payload), and
// only when the path has the session-transcript shape; any other path is
// left out silently, with no transcript_rejected, because such a note is
// not a tail start. The tailer still confines its own reads.
func (b *builder) mainTranscript(p obj, f fields) {
	if b.agent.ID != event.MainAgentID {
		return
	}
	if path := f.str("transcript_path"); transcriptOK(path) {
		p["transcript_path"] = path
	}
}

func (b *builder) userPrompt(f fields) []event.Event {
	prompt := f.str("prompt")
	if tn, ok := parseTaskNotification(prompt); ok {
		p := obj{"type": NoteTaskNotification}
		if event.ValidIdent(tn.taskID) {
			p.put("child_id", tn.taskID)
		}
		if b.a.capture {
			p.put("call_id", short(tn.callID))
			p.put("status", short(tn.status))
			p.put("summary", oneLine(tn.summary))
		} else {
			if token(tn.callID) {
				p.put("call_id", tn.callID)
			}
			if statuses[tn.status] {
				p.put("status", tn.status)
			}
		}
		b.text(p, "text", tn.result)
		b.mainTranscript(p, f)
		return b.one(event.KindNote, p)
	}
	p := obj{"type": NoteUserPrompt}
	b.prompt(p, prompt)
	b.mainTranscript(p, f)
	return b.one(event.KindNote, p)
}

func (b *builder) skill(f fields) []event.Event {
	p := obj{"type": NoteSkill}
	p.put("skill", short(f.str("command_name")))
	p.put("expansion", short(f.str("expansion_type")))
	p.put("source", short(f.str("command_source")))
	b.text(p, "args", f.str("command_args"))
	b.prompt(p, f.str("prompt"))
	return b.one(event.KindNote, p)
}

// prompt puts prompt text under capture rules plus prompt_hash and
// prompt_len, which are kept whatever the capture setting.
func (b *builder) prompt(p obj, s string) {
	if s == "" {
		return
	}
	if b.a.capture {
		cut, truncated := cutEncoded(s, MaxContent)
		p["prompt"] = cut
		if truncated {
			p["prompt_truncated"] = true
		}
	}
	b.digest(p, "prompt", []byte(s))
}

// isAgentTool reports whether a tool spawns a sub-agent (ARCHITECTURE §7.2).
func isAgentTool(name string) bool { return name == "Agent" || name == "Task" }

// tool builds the shared tool.pre / tool.post / tool.fail payload.
func (b *builder) tool(f fields, post bool) obj {
	name := short(f.str("tool_name"))
	in := f.obj("tool_input")
	p := obj{}
	p.put("tool", name)
	p.put("call_id", short(f.str("tool_use_id")))
	// The calling agent's working directory, which the projector turns into
	// a worktree label when it is not the session root (FR-75, ADR-030).
	p.put("cwd", cleanPath(f.str("cwd")))
	p.put("summary", b.summary(name, in))
	b.json(p, "input", f.raw("tool_input"))
	// The target path of a file-writing tool, as the neutral content key
	// file: text with capture on, file_hash and file_len with capture off,
	// absent when the input names no path (FR-30, ADR-077).
	if k, ok := fileTools[name]; ok {
		b.text(p, "file", in.str(k))
	}
	if isAgentTool(name) {
		if ct := in.str("subagent_type"); event.ValidIdent(ct) {
			p.put("child_type", ct)
		}
		p.put("background", in.boolp("run_in_background"))
		b.prompt(p, in.str("prompt"))
	}
	if post {
		p.put("duration_ms", f.int64p("duration_ms"))
		b.json(p, "output", f.raw("tool_response"))
		if isAgentTool(name) {
			out := f.obj("tool_response")
			if id := out.str("agentId"); event.ValidIdent(id) {
				p.put("child_id", id)
			}
			p.put("status", b.status(out.str("status")))
		}
	}
	return p
}

// status keeps a known status, and with capture on any short status.
func (b *builder) status(s string) string {
	if statuses[s] {
		return s
	}
	if b.a.capture {
		return short(s)
	}
	return ""
}

// summary is a short neutral description of a tool call for agent activity:
// the first line of the first string among the usual argument keys, else
// the tool name. With capture off it is the tool name only.
func (b *builder) summary(tool string, in fields) string {
	if !b.a.capture {
		return oneLine(tool)
	}
	keys := summaryKeys
	if isAgentTool(tool) {
		keys = agentSummaryKeys
	}
	for _, k := range keys {
		if s := oneLine(in.str(k)); s != "" {
			return s
		}
	}
	return oneLine(tool)
}

// fileTools maps each file-writing tool to the tool_input key that names its
// target file. Edit and Write file_path are in the hooks reference and the
// Agent SDK tool input types; NotebookEdit notebook_path is in the Agent SDK
// types (RESEARCH §5.1, checked 2026-12-10). MultiEdit is no longer in the
// tools reference or the SDK types; it is kept for older sessions that still
// send it, with the file_path its Edit sibling uses.
var fileTools = map[string]string{
	"Edit":         "file_path",
	"Write":        "file_path",
	"MultiEdit":    "file_path",
	"NotebookEdit": "notebook_path",
}

// summaryKeys are tool_input keys tried in order for a summary. command
// (Bash), query (ToolSearch), description and subagent_type (Agent) are
// recorded on 2.1.332; file_path, notebook_path, url, pattern and path come
// from the hooks reference only (not yet in a fixture).
var (
	summaryKeys      = []string{"command", "file_path", "notebook_path", "url", "pattern", "path", "query", "description"}
	agentSummaryKeys = []string{"description", "subagent_type"}
)

func (b *builder) subagent(f fields) []event.Event {
	if b.event == evSubagentStart {
		p := obj{}
		// cwd is the sub-agent's own working directory: the worktree for an
		// isolation "worktree" agent (fixture 2.1.334, FR-75).
		p.put("cwd", cleanPath(f.str("cwd")))
		if hint := f.str("transcript_path"); hint != "" {
			if path := b.a.TranscriptPath(b.session, b.agent.ID, hint); path != "" {
				p["transcript_path"] = path
			} else {
				p["transcript_rejected"] = true
			}
		}
		return b.one(event.KindAgentSpawn, p)
	}
	p := obj{"exit": "done"}
	p.put("cwd", cleanPath(f.str("cwd")))
	path := f.str("agent_transcript_path")
	runID, workflow := workflowTranscript(path, b.session, b.agent.ID)
	b.transcript(p, path, workflow || subagentTranscriptOK(path, b.session, b.agent.ID))
	if workflow {
		// The harness names the agent's workflow run in its transcript
		// path: an explicit link (FR-37).
		p[keyWorkflowRunID] = runID
		p[keyWorkflowLink] = event.ParentExplicit
	}
	p.put("resumed", f.boolp("stop_hook_active"))
	p.put("background_count", f.count("background_tasks"))
	workflowTaskIDs(p, f)
	b.text(p, "text", f.str("last_assistant_message"))
	return b.one(event.KindAgentStop, p)
}

func (b *builder) task(f fields) []event.Event {
	kind := event.KindTaskCreated
	if b.event == evTaskCompleted {
		kind = event.KindTaskCompleted
	}
	p := obj{}
	p.put("task_id", short(f.str("task_id")))
	b.text(p, "subject", f.str("task_subject"))
	b.text(p, "text", f.str("task_description"))
	return b.one(kind, p)
}

// permission maps PermissionRequest. Claude Code sends no tool_use_id here
// (hooks reference, recorded on 2.1.332), so request_id is the event's own
// id, which the broker uses as the request id.
func (b *builder) permission(f fields) []event.Event {
	name := short(f.str("tool_name"))
	in := f.obj("tool_input")
	id := b.a.newID()
	p := obj{"request_id": id}
	p.put("tool", name)
	p.put("summary", b.summary(name, in))
	b.text(p, "command", in.str("command"))
	b.json(p, "input", f.raw("tool_input"))
	return []event.Event{b.makeID(id, event.KindApprovalRequest, p)}
}

// unknownEvent is FR-13: an event outside FR-10 becomes a note with the raw
// payload (with capture off, its hash, length, and identifier-shaped
// top-level keys).
func (b *builder) unknownEvent(f fields) []event.Event {
	p := obj{"type": NoteUnknownEvent}
	p.put("event", short(b.event))
	b.rawPayload(p, f)
	return b.one(event.KindNote, p)
}

// invalidIdent is a note for a payload whose session_id or agent_id cannot
// be used as an identifier. It is attributed to the orchestrator.
func (b *builder) invalidIdent(field string, f fields) []event.Event {
	b.agent = event.Agent{ID: event.MainAgentID}
	p := obj{"type": NoteInvalidIdentifier, "field": field}
	p.put("event", short(b.event))
	b.rawPayload(p, f)
	return b.one(event.KindNote, p)
}

func (b *builder) rawPayload(p obj, f fields) {
	b.json(p, "raw", b.raw)
	if b.a.capture {
		return
	}
	// Only identifier-shaped key names are kept (a key name can carry
	// content too); the rest are counted.
	keys := make([]string, 0, len(f))
	for k := range f {
		if event.ValidIdent(k) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) > maxNoteKeys {
		keys = keys[:maxNoteKeys]
	}
	p["keys"] = keys
	if n := len(f) - len(keys); n > 0 {
		p["keys_omitted"] = n
	}
}

// decodeError is a note for a body that is not a JSON object. raw_hash and
// raw_len cover the raw body bytes; raw_text (capture on only) is the body
// as text, cut to MaxContent encoded bytes.
func (b *builder) decodeError(valid bool) []event.Event {
	reason := "invalid JSON"
	if valid {
		reason = "not a JSON object"
	}
	p := obj{"type": NoteDecodeError, "error": reason}
	b.digest(p, "raw", b.raw)
	if b.a.capture && len(b.raw) > 0 {
		// Every byte encodes to at least one byte, so a MaxContent-byte
		// prefix holds all the text that can fit.
		head := b.raw
		if len(head) > MaxContent {
			head = head[:MaxContent]
		}
		cut, truncated := cutEncoded(strings.ToValidUTF8(string(head), "\uFFFD"), MaxContent)
		p["raw_text"] = cut
		if truncated || len(head) < len(b.raw) {
			p["raw_truncated"] = true
		}
	}
	return b.one(event.KindNote, p)
}

// mac is the lower-case hex HMAC-SHA-256 of data under the adapter's key,
// or "" without a key (fail closed: never an unkeyed hash).
func (a *Adapter) mac(data []byte) string {
	if len(a.key) == 0 {
		return ""
	}
	m := hmac.New(sha256.New, a.key)
	m.Write(data)
	return hex.EncodeToString(m.Sum(nil))
}

// rawRef is hook:<event>#<first 16 hex digits of the body's HMAC>, or
// hook:<event> without a key.
func (a *Adapter) rawRef(name string, raw []byte) string {
	if !validEventName(name) {
		name = "unknown"
	}
	ref := "hook:" + name
	if h := a.mac(raw); h != "" {
		ref += "#" + h[:16]
	}
	return ref
}

// validEventName reports whether s looks like a hook event name (ASCII
// letters and digits, at most 64), so it can go into raw_ref.
func validEventName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// escapedLen is the length of compact JSON c once json.Marshal has
// HTML-escaped it (<, >, & become \u003c etc., U+2028/U+2029 become
// \u2028/\u2029), which is how it is stored in a payload.
func escapedLen(c []byte) int {
	n := len(c)
	for i := 0; i < len(c); i++ {
		switch c[i] {
		case '<', '>', '&':
			n += 5
		case 0xE2:
			if i+2 < len(c) && c[i+1] == 0x80 && (c[i+2] == 0xA8 || c[i+2] == 0xA9) {
				n += 3
			}
		}
	}
	return n
}

// encodedLen is an upper bound on the bytes r takes inside a JSON string
// written by json.Marshal.
func encodedLen(r rune, size int) int {
	switch {
	case r == utf8.RuneError && size == 1:
		return 6 // invalid byte, written as \uFFFD
	case r < 0x20, r == '<', r == '>', r == '&', r == '\u2028', r == '\u2029':
		return 6
	case r == '"', r == '\\':
		return 2
	}
	return size
}

// cutEncoded returns the longest prefix of s, on a rune boundary, whose JSON
// encoding (without quotes) is at most max bytes, and whether it cut.
func cutEncoded(s string, max int) (string, bool) {
	n := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		n += encodedLen(r, size)
		if n > max {
			return s[:i], true
		}
		i += size
	}
	return s, false
}

// cleanAbs reports whether p is an absolute, clean path of printable
// characters and at most maxPath bytes.
func cleanAbs(p string) bool {
	return p != "" && len(p) <= maxPath && filepath.IsAbs(p) && filepath.Clean(p) == p && printable(p) == p && utf8.ValidString(p)
}

// cleanPath returns p when cleanAbs, else "".
func cleanPath(p string) string {
	if cleanAbs(p) {
		return p
	}
	return ""
}

// transcriptOK reports whether p can be a session transcript path.
func transcriptOK(p string) bool { return cleanAbs(p) && strings.HasSuffix(p, ".jsonl") }

// subagentTranscriptOK reports whether p has the recorded sub-agent shape
// .../<session>/subagents/agent-<id>.jsonl.
func subagentTranscriptOK(p, session, agentID string) bool {
	if !transcriptOK(p) {
		return false
	}
	dir := filepath.Dir(p)
	return filepath.Base(p) == "agent-"+agentID+".jsonl" &&
		filepath.Base(dir) == "subagents" &&
		filepath.Base(filepath.Dir(dir)) == session
}

// token reports whether s is a short id: event.ValidIdent's alphabet and
// length.
func token(s string) bool { return event.ValidIdent(s) }

// short is metadata cleaned for display: control characters removed, at
// most event.MaxIdentLen characters. It stops reading at the limit.
func short(s string) string { return printableN(s, event.MaxIdentLen) }

// oneLine returns the first line of s that is not empty once trimmed and
// cleaned, with control characters removed and at most maxSummary
// characters. It reads only as far as it needs to.
func oneLine(s string) string {
	for s != "" {
		line, rest, _ := strings.Cut(s, "\n")
		if out := printableN(strings.TrimSpace(line), maxSummary); out != "" {
			return out
		}
		s = rest
	}
	return ""
}

// printableN returns the first n printable characters of s (see
// printable); an invalid byte becomes U+FFFD.
func printableN(s string, n int) string {
	var b strings.Builder
	count := 0
	for i := 0; i < len(s) && count < n; {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if !isPrintable(r) {
			continue
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

// printable drops control characters so a harness string cannot inject a
// line into a log or terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !isPrintable(r) {
			return -1
		}
		return r
	}, s)
}

// isPrintable is false for C0 and C1 controls, DEL, and the U+2028/U+2029
// line and paragraph separators.
func isPrintable(r rune) bool {
	return !(r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029)
}
