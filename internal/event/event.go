package event

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
)

// SchemaVersion is the CrewEvent schema version this package reads and
// writes. It changes only for breaking changes (NFR-07).
const SchemaVersion = 0

// MainAgentID is Agent.ID for the orchestrator, the main session itself
// rather than a sub-agent (FR-30).
const MainAgentID = "main"

// Agent.ParentSource values (FR-31).
const (
	ParentExplicit = "explicit" // the harness supplied the parent
	ParentInferred = "inferred" // the correlator inferred it
	ParentUnknown  = "unknown"
)

// Stage.ID values: the OpenSpec stages in workflow order (FR-23, TRD §2).
const (
	StageExplore = "explore"
	StagePropose = "propose"
	StageSpecs   = "specs"
	StageDesign  = "design"
	StageTasks   = "tasks"
	StageApply   = "apply"
	StageVerify  = "verify"
	StageArchive = "archive"
)

// Stage.Status values.
const (
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusDone    = "done"
	StatusBlocked = "blocked"
	StatusFailed  = "failed"
)

// Workflow run status values: the status key of a KindWorkflowRun payload
// (FR-36). launched is the harness's launch report; the projection shows it
// as running.
const (
	WorkflowLaunched = "launched"
	WorkflowRunning  = "running"
	WorkflowDone     = "done"
	WorkflowFailed   = "failed"
	WorkflowUnknown  = "unknown"
)

var (
	workflowStatuses = [...]string{WorkflowLaunched, WorkflowRunning, WorkflowDone, WorkflowFailed, WorkflowUnknown}
	parentSources    = [...]string{ParentExplicit, ParentInferred, ParentUnknown}
	stageIDs         = [...]string{StageExplore, StagePropose, StageSpecs, StageDesign, StageTasks, StageApply, StageVerify, StageArchive}
	stageStatuses    = [...]string{StatusQueued, StatusRunning, StatusDone, StatusBlocked, StatusFailed}
)

// ParentSources returns the allowed Agent.ParentSource values.
func ParentSources() []string { return append([]string(nil), parentSources[:]...) }

// WorkflowStatuses returns the allowed status values of a KindWorkflowRun
// payload.
func WorkflowStatuses() []string { return append([]string(nil), workflowStatuses[:]...) }

// StageIDs returns the allowed Stage.ID values in workflow order.
func StageIDs() []string { return append([]string(nil), stageIDs[:]...) }

// StageStatuses returns the allowed Stage.Status values.
func StageStatuses() []string { return append([]string(nil), stageStatuses[:]...) }

// Event is one CrewEvent: the harness-independent record every component
// after ingest reads and writes (ARCHITECTURE §5). JSON names follow §5.
//
// Use Decode to read a log line; json.Marshal writes one. Both keep Extra.
type Event struct {
	V              int             `json:"v"`
	ID             string          `json:"id"`
	TS             time.Time       `json:"ts"`
	Harness        string          `json:"harness"`
	HarnessVersion string          `json:"harness_version,omitempty"`
	SessionID      string          `json:"session_id"`
	ChangeID       string          `json:"change_id,omitempty"`
	Agent          Agent           `json:"agent"`
	Kind           Kind            `json:"kind"`
	Stage          *Stage          `json:"stage,omitempty"`
	Payload        json.RawMessage `json:"payload,omitempty"`
	RawRef         string          `json:"raw_ref,omitempty"`

	// Extra holds top-level fields this version does not know, keyed by
	// their JSON name, so events from newer writers survive a decode and
	// re-encode unchanged (NFR-07). It is nil when there are none. Keys that
	// name a known field (compared case-insensitively, as encoding/json
	// does) are ignored on encode.
	//
	// After Decode, Payload and each Extra value are held in the form
	// json.Marshal writes (compacted, with <, >, & and U+2028/U+2029 in
	// strings escaped), so decode, encode, decode is field-for-field equal
	// whatever whitespace the writer used.
	Extra map[string]json.RawMessage `json:"-"`
}

// Agent identifies who an event is about. ID is MainAgentID for the
// orchestrator.
type Agent struct {
	ID           string `json:"id"`
	Type         string `json:"type,omitempty"`
	ParentID     string `json:"parent_id,omitempty"`
	ParentSource string `json:"parent_source,omitempty"`
	Model        string `json:"model,omitempty"`
}

// Stage is the OpenSpec stage an event refers to.
type Stage struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// ErrUnsupportedVersion is matched (errors.Is) by the error Decode returns for
// an event whose v is not SchemaVersion.
var ErrUnsupportedVersion = errors.New("event: unsupported schema version")

// UnsupportedVersionError reports the version found in an event that this
// reader cannot interpret.
type UnsupportedVersionError struct {
	V int
}

func (e *UnsupportedVersionError) Error() string {
	return fmt.Sprintf("event: unsupported schema version v=%d (this reader supports v=%d)", e.V, SchemaVersion)
}

// Is makes errors.Is(err, ErrUnsupportedVersion) true.
func (e *UnsupportedVersionError) Is(target error) bool { return target == ErrUnsupportedVersion }

// wire is Event without its methods, for the default encoder and decoder.
type wire Event

// MarshalJSON implements json.Marshaler. Extra fields follow the known ones,
// sorted by key so output is deterministic. Payload and Extra values are
// written compacted and HTML-escaped whatever encoder calls this. Extra keys
// that case-fold to a known field are skipped (Validate rejects them).
func (e Event) MarshalJSON() ([]byte, error) {
	w := wire(e)
	w.Extra = nil
	out, err := json.Marshal(w)
	if err != nil {
		return nil, fmt.Errorf("event: encode: %w", err)
	}
	if len(e.Extra) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(e.Extra))
	for k := range e.Extra {
		if !isKnownField(k) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return out, nil
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	buf.Grow(len(out) + 32*len(keys))
	buf.Write(out[:len(out)-1]) // drop the closing brace
	for _, k := range keys {
		raw := e.Extra[k]
		if !json.Valid(raw) {
			return nil, fmt.Errorf("event: encode extra field %q: invalid JSON", k)
		}
		// Same form as Decode holds and json.Marshal writes: compacted and
		// HTML-escaped, so a direct MarshalJSON call or an encoder with
		// SetEscapeHTML(false) still cannot emit a raw "</script>".
		val, err := canonical(raw, false)
		if err != nil {
			return nil, fmt.Errorf("event: encode extra field %q: %w", k, err)
		}
		name, _ := json.Marshal(k) // a string always encodes, HTML-escaped
		buf.WriteByte(',')
		buf.Write(name)
		buf.WriteByte(':')
		buf.Write(val)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}
