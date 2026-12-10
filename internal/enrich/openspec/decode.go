package openspec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// Limits on what one decode keeps, so a huge or hostile CLI answer cannot
// grow memory. Anything beyond them is ignored.
const (
	maxChanges   = 256 // matches project.MaxChanges
	maxArtifacts = 64
	maxDeps      = 64
	maxCount     = 1_000_000 // largest task count read
)

// ErrShape reports CLI JSON that is valid JSON but not the object the
// decoders know (not an object, or a member of the wrong type that holds the
// change list).
var ErrShape = errors.New("openspec: unexpected JSON shape")

// Problem is one entry of the CLI's own `status` array, which it prints
// instead of (or next to) data when something is wrong, for example
// code "no_openspec_root".
type Problem struct {
	Severity string
	Code     string
	Message  string
}

// ListChange is one entry of `openspec list --json` `changes[]`.
type ListChange struct {
	Name           string
	CompletedTasks int
	TotalTasks     int
	Status         string // the CLI's word: in-progress, no-tasks, ...
	Archived       bool   // `list --archived --json` entries only
}

// ListResult is the decoded `openspec list --json`.
type ListResult struct {
	Changes  []ListChange
	RootPath string // root.path, "" when absent or null
	Problems []Problem
}

// Artifact is one entry of a change's artifact graph.
type Artifact struct {
	ID          string
	Status      string // done, ready, blocked; other words are kept as is
	Requires    []string
	MissingDeps []string
}

// ChangeStatus is one change of `openspec status --all --json`
// (or the whole answer of `status --change <id> --json`).
type ChangeStatus struct {
	Name          string
	Schema        string
	Artifacts     []Artifact
	ApplyRequires []string
	IsComplete    bool
}

// StatusResult is the decoded `openspec status --all --json`.
type StatusResult struct {
	Changes  []ChangeStatus
	RootPath string
	Problems []Problem
}

// The lenient field types ignore a value of the wrong JSON type instead of
// failing the whole decode, so a field that changes type in a future
// OpenSpec release degrades the view (the field reads as zero) and never
// blocks it.

type lenStr string

func (s *lenStr) UnmarshalJSON(b []byte) error {
	var v string
	if json.Unmarshal(b, &v) == nil {
		*s = lenStr(v)
	}
	return nil
}

type lenInt int

func (n *lenInt) UnmarshalJSON(b []byte) error {
	var f float64
	if json.Unmarshal(b, &f) == nil && f >= 0 && f <= maxCount && f == math.Trunc(f) {
		*n = lenInt(f)
	}
	return nil
}

type lenBool bool

func (v *lenBool) UnmarshalJSON(b []byte) error {
	var x bool
	if json.Unmarshal(b, &x) == nil {
		*v = lenBool(x)
	}
	return nil
}

type lenStrs []string

func (l *lenStrs) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	for _, r := range raw {
		if len(*l) == maxDeps {
			break
		}
		var s string
		if json.Unmarshal(r, &s) == nil {
			*l = append(*l, s)
		}
	}
	return nil
}

type wireRoot struct {
	Path lenStr `json:"path"`
}

type wireProblem struct {
	Severity lenStr `json:"severity"`
	Code     lenStr `json:"code"`
	Message  lenStr `json:"message"`
}

type wireListChange struct {
	Name           lenStr  `json:"name"`
	CompletedTasks lenInt  `json:"completedTasks"`
	TotalTasks     lenInt  `json:"totalTasks"`
	Status         lenStr  `json:"status"`
	Archived       lenBool `json:"archived"`
}

type wireArtifact struct {
	ID          lenStr  `json:"id"`
	Status      lenStr  `json:"status"`
	Requires    lenStrs `json:"requires"`
	MissingDeps lenStrs `json:"missingDeps"`
}

type wireChangeStatus struct {
	ChangeName    lenStr            `json:"changeName"`
	SchemaName    lenStr            `json:"schemaName"`
	Artifacts     []json.RawMessage `json:"artifacts"`
	ApplyRequires lenStrs           `json:"applyRequires"`
	IsComplete    lenBool           `json:"isComplete"`
}

// object decodes b as one JSON object into a map of raw members, or reports
// ErrShape. Trailing data after the object is ignored (some CLI versions
// print a notice line after the JSON).
func object(b []byte) (map[string]json.RawMessage, error) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return nil, fmt.Errorf("%w: empty output", ErrShape)
	}
	var m map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("openspec: decode: %w", err)
	}
	if m == nil {
		return nil, fmt.Errorf("%w: not an object", ErrShape)
	}
	return m, nil
}

// elements returns the raw elements of the array member key, at most max.
// An absent or null member is an empty list; a member of another type is
// ErrShape.
func elements(m map[string]json.RawMessage, key string, max int) ([]json.RawMessage, error) {
	raw, ok := m[key]
	if !ok || string(bytes.TrimSpace(raw)) == "null" {
		return nil, nil
	}
	var all []json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("%w: %q is not an array", ErrShape, key)
	}
	if len(all) > max {
		all = all[:max]
	}
	return all, nil
}

// rootPath reads root.path, "" for anything else (root is null outside an
// OpenSpec project).
func rootPath(m map[string]json.RawMessage) string {
	raw, ok := m["root"]
	if !ok {
		return ""
	}
	var r wireRoot
	if json.Unmarshal(raw, &r) != nil {
		return ""
	}
	return string(r.Path)
}

// problems reads the CLI's own `status` array of diagnostics.
func problems(m map[string]json.RawMessage) []Problem {
	els, err := elements(m, "status", 16)
	if err != nil {
		return nil
	}
	var out []Problem
	for _, e := range els {
		var w wireProblem
		if json.Unmarshal(e, &w) != nil {
			continue
		}
		out = append(out, Problem{Severity: string(w.Severity), Code: string(w.Code), Message: string(w.Message)})
	}
	return out
}

// DecodeList decodes `openspec list --json`. Unknown members are ignored and
// missing or mistyped ones read as zero. A change without a name is skipped.
func DecodeList(b []byte) (ListResult, error) {
	m, err := object(b)
	if err != nil {
		return ListResult{}, err
	}
	els, err := elements(m, "changes", maxChanges)
	if err != nil {
		return ListResult{}, err
	}
	res := ListResult{RootPath: rootPath(m), Problems: problems(m)}
	for _, e := range els {
		var w wireListChange
		if json.Unmarshal(e, &w) != nil || w.Name == "" {
			continue
		}
		res.Changes = append(res.Changes, ListChange{
			Name:           string(w.Name),
			CompletedTasks: int(w.CompletedTasks),
			TotalTasks:     int(w.TotalTasks),
			Status:         string(w.Status),
			Archived:       bool(w.Archived),
		})
	}
	return res, nil
}

// DecodeArchived decodes `openspec list --archived --json` and returns the
// names of the entries marked `archived: true` (YYYY-MM-DD-<change-id>), at
// most maxArchiveNames of them, the same bound as the directory read. Other
// entries and members are ignored.
func DecodeArchived(b []byte) ([]string, error) {
	m, err := object(b)
	if err != nil {
		return nil, err
	}
	els, err := elements(m, "changes", maxArchiveNames)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range els {
		var w wireListChange
		if json.Unmarshal(e, &w) != nil || w.Name == "" || !bool(w.Archived) {
			continue
		}
		names = append(names, string(w.Name))
	}
	return names, nil
}

// DecodeStatus decodes `openspec status --all --json` (a `changes` array) or
// `openspec status --change <id> --json` (one change object). Unknown members
// are ignored; a change without a name is skipped.
func DecodeStatus(b []byte) (StatusResult, error) {
	m, err := object(b)
	if err != nil {
		return StatusResult{}, err
	}
	res := StatusResult{RootPath: rootPath(m), Problems: problems(m)}
	var els []json.RawMessage
	if _, ok := m["changes"]; ok {
		if els, err = elements(m, "changes", maxChanges); err != nil {
			return StatusResult{}, err
		}
	} else if _, ok := m["changeName"]; ok {
		els = []json.RawMessage{mustMarshal(m)}
	}
	for _, e := range els {
		var w wireChangeStatus
		if json.Unmarshal(e, &w) != nil || w.ChangeName == "" {
			continue
		}
		cs := ChangeStatus{
			Name:          string(w.ChangeName),
			Schema:        string(w.SchemaName),
			ApplyRequires: []string(w.ApplyRequires),
			IsComplete:    bool(w.IsComplete),
		}
		for i, a := range w.Artifacts {
			if i == maxArtifacts {
				break
			}
			var wa wireArtifact
			if json.Unmarshal(a, &wa) != nil || wa.ID == "" {
				continue
			}
			cs.Artifacts = append(cs.Artifacts, Artifact{
				ID:          string(wa.ID),
				Status:      string(wa.Status),
				Requires:    []string(wa.Requires),
				MissingDeps: []string(wa.MissingDeps),
			})
		}
		res.Changes = append(res.Changes, cs)
	}
	return res, nil
}

func mustMarshal(m map[string]json.RawMessage) json.RawMessage {
	b, _ := json.Marshal(m) // a map of RawMessage that decoded cleanly always encodes
	return b
}
