package adapter

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Adapter converts one harness's native hook payloads into CrewEvents
// (ARCHITECTURE §13). Implementations live in subpackages; nothing outside
// internal/adapter/ sees a harness field name.
type Adapter interface {
	// Name is the {harness} path segment of POST /v1/hooks/{harness} and
	// the Event.Harness value.
	Name() string
	// Normalize returns the events for one payload. It may return several
	// (for example a session start and a version warning). Unknown events,
	// unknown fields, and malformed input become note events, never an
	// error (FR-13); every returned event passes event.Validate.
	Normalize(raw []byte, meta Meta) ([]event.Event, error)
	// Permission extracts a permission request, if the payload is one.
	Permission(raw []byte) (*PermissionRequest, bool)
	// Decision renders a human decision in the harness's response format.
	// An empty body means "no decision": the harness shows its own prompt.
	Decision(d Decision) ([]byte, error)
	// Note renders a steering note (ARCHITECTURE §7.5) in the response to
	// the hook that produced an event of kind at: tool.pre and tool.post
	// carry it as context beside the tool result, agent.stop as a request
	// to keep working. text is the delivered string, already in its fixed
	// envelope; the adapter places it and never edits it. It returns false
	// for any other kind. No rendering may grant a permission, change tool
	// input, or stop the agent (FR-6D, SEC-12, ADR-013).
	Note(at event.Kind, text string) ([]byte, bool)
	// Pause renders the soft-pause refusal (ARCHITECTURE §7.5, FR-6C) in
	// the response to the hook that produced e: only a tool.pre, as a
	// denial of that tool call whose reason is PauseReason, fixed. It
	// returns false for any other kind, and for a tool.pre the harness
	// exempts from the pause (Claude Code: the SubagentHandback tool, which
	// carries a sub-agent's report; user decision 2026-12-01), which then
	// passes with no body. It takes no text, so a pause can carry nothing
	// but PauseReason, and it can only deny: never allow, never change tool
	// input, never stop the agent (FR-6D, SEC-12, ADR-013).
	Pause(e event.Event) ([]byte, bool)
	// TranscriptPath returns the transcript for an agent, if the harness
	// has one. hint is the session transcript path from session.start.
	TranscriptPath(sessionID, agentID, hint string) string
}

// PauseReason is the fixed reason of every soft-pause refusal (FR-6C,
// ARCHITECTURE §7.5). It is the same in every UI language, so transcripts
// can be searched for it.
const PauseReason = "Paused from Specwave. Wait for the user to resume."

// Meta is what the caller knows about a payload beyond its bytes.
type Meta struct {
	// Now is the ingest time. Adapters truncate it to whole milliseconds
	// (ARCHITECTURE §5 ts). The zero value means time.Now().
	Now time.Time
	// HarnessVersion is the harness version when the caller learned it
	// outside the payload (Claude Code puts none in its hook input), or "".
	HarnessVersion string
}

// PermissionRequest is a harness permission request in neutral terms, as
// Adapter.Permission extracts it for the approval broker (internal/approval,
// ARCHITECTURE §7.4). It is held in memory only: Command and Input are
// content and are never logged or published from here.
type PermissionRequest struct {
	SessionID string
	AgentID   string
	Tool      string
	Command   string
	Input     json.RawMessage
}

// Outcome is a human decision on a permission request.
type Outcome string

// The outcomes a dashboard user can choose.
const (
	OutcomeAllow Outcome = "allow"
	OutcomeDeny  Outcome = "deny"
)

// Decision is a decision handed over from the token-gated API (SEC-07). By
// names who decided; an empty By is not a human decision, and no adapter
// may render allow or deny for it. Message is the deny reason (FR-65).
type Decision struct {
	Outcome Outcome
	Message string
	By      string
}

// Registry resolves adapters by name. Build it once at start; it is safe for
// concurrent reads.
type Registry struct {
	byName map[string]Adapter
}

// NewRegistry returns a registry of the given adapters. A nil adapter, a
// name that is not a valid identifier, or a duplicate name is an error.
func NewRegistry(adapters ...Adapter) (*Registry, error) {
	r := &Registry{byName: make(map[string]Adapter, len(adapters))}
	for _, a := range adapters {
		if a == nil {
			return nil, fmt.Errorf("adapter: nil adapter")
		}
		name := a.Name()
		if !event.ValidIdent(name) {
			return nil, fmt.Errorf("adapter: invalid name %q", name)
		}
		if _, dup := r.byName[name]; dup {
			return nil, fmt.Errorf("adapter: duplicate name %q", name)
		}
		r.byName[name] = a
	}
	return r, nil
}

// Lookup returns the adapter registered under name.
func (r *Registry) Lookup(name string) (Adapter, bool) {
	if r == nil {
		return nil, false
	}
	a, ok := r.byName[name]
	return a, ok
}

// Names returns the registered names, sorted.
func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	out := make([]string, 0, len(r.byName))
	for n := range r.byName {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
