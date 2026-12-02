package project

import (
	"encoding/json"

	"github.com/santekno/specwave/internal/event"
)

// MaxTaskCount is the largest completedTasks or totalTasks value the
// projection accepts; a number above it (or fractional, negative, or not a
// number) is ignored.
const MaxTaskCount = 1_000_000

// OpenSpecStatus is the session's OpenSpec availability and version notice,
// from the status object of a session-level change.sync (FR-25, FR-26). All
// four fields read "" until the first reconciliation. The words are stable
// codes (state: available or unavailable; reason: cli_missing,
// no_openspec_root, timeout, ...; notice: version_above_tested, ...), shown
// as text and never interpreted by the projector.
type OpenSpecStatus struct {
	State   string `json:"state"`
	Reason  string `json:"reason"`
	Version string `json:"version"`
	Notice  string `json:"notice"`
}

// applyChangeSync folds an OpenSpec reconciliation (FR-22, FR-23, FR-24).
// The OpenSpec poller (internal/enrich/openspec) writes two shapes:
//
//   - payload.openspec (any event, normally one with no change_id): an
//     object with state, reason, version and notice. It replaces
//     State.OpenSpec whole (an absent or non-string member reads as ""). A
//     value that is not an object is ignored.
//   - payload.completedTasks and totalTasks (a JSON number
//     that is an integer in 0..MaxTaskCount, else the member is ignored),
//     payload.stages (an object of stage id to status; only the eight stage
//     ids and the five statuses count, anything else is ignored) and
//     payload.archived (a JSON boolean), and payload.status (a JSON string, the
//     CLI's word for the change, cut to 256 code points; null or a non-string
//     leaves it). They update the change in State; an
//     absent or invalid member leaves its field as it was. A change that is
//     not in State (the change cap refused it) changes nothing.
//
// A stage reported queued does not lower a stage that is running: queued
// means the CLI only knows the artifact is not done, and nothing about
// activity, so it must not cancel what an agent signal showed. Every other
// status replaces the stage, so the CLI's done and blocked win over inference
// (FR-22). archived true also sets stage archive to done. The payload's
// artifact graph is kept in the log only. See applyStage for the inferred
// side of the precedence.
func applyChangeSync(s *State, e event.Event, p payload, _ *Agent) {
	if raw, ok := p["openspec"]; ok {
		if st, ok := readOpenSpecStatus(raw); ok {
			s.OpenSpec = st
		}
	}
	c := s.Changes[e.ChangeID]
	if c == nil {
		return
	}
	if v, ok := p.taskCount("completedTasks"); ok {
		c.CompletedTasks = v
	}
	if v, ok := p.taskCount("totalTasks"); ok {
		c.TotalTasks = v
	}
	if raw, ok := p["status"]; ok && isJSONString(raw) {
		c.Status = p.ident("status")
	}
	if c.Stages == nil {
		c.Stages = map[string]StageStatus{}
	}
	if raw, ok := p["stages"]; ok {
		var stages payload
		if json.Unmarshal(raw, &stages) == nil {
			for _, id := range event.StageIDs() {
				if st := StageStatus(stages.str(id)); knownStatus(st) {
					setStage(c, id, st)
				}
			}
		}
	}
	if v, ok := p.boolean("archived"); ok {
		c.Archived = v
		if v {
			setStage(c, event.StageArchive, event.StatusDone)
		}
	}
}

// isJSONString reports whether raw is a JSON string (not null, a number, an
// object, or an array); only then does a status member replace the change's.
func isJSONString(raw json.RawMessage) bool {
	var s *string
	return json.Unmarshal(raw, &s) == nil && s != nil
}

// setStage applies the stage rule above.
func setStage(c *Change, id string, st StageStatus) {
	if st == event.StatusQueued && c.Stages[id] == event.StatusRunning {
		return
	}
	c.Stages[id] = st
}

// applyStage folds stage.enter and stage.exit, which the stage detector
// derives from skill invocations and openspec commands (priority 2 and 3,
// ARCHITECTURE §7.1). They are inferred: the CLI (change.sync) wins.
//
//   - The event needs a change_id that is in State and a stage with a known id
//     and status; otherwise nothing changes.
//   - An inferred status replaces the stage's current one only while that is
//     unset, queued or running. done, blocked and failed are never replaced by
//     inference; only a later change.sync does. This needs no record of who set
//     a status, so a State decoded from /v1/state folds the same as the live
//     one (a reducer resynchronised from it stays in step).
//   - queued never lowers running (setStage).
//   - source (skill, bash) is not read: every stage.* event is inferred.
func applyStage(s *State, e event.Event, _ payload, _ *Agent) {
	c := s.Changes[e.ChangeID]
	if c == nil || e.Stage == nil || !knownStageID(e.Stage.ID) || !knownStatus(StageStatus(e.Stage.Status)) {
		return
	}
	if c.Stages == nil {
		c.Stages = map[string]StageStatus{}
	}
	switch c.Stages[e.Stage.ID] {
	case "", event.StatusQueued, event.StatusRunning:
		setStage(c, e.Stage.ID, StageStatus(e.Stage.Status))
	}
}

func knownStageID(id string) bool {
	for _, k := range event.StageIDs() {
		if id == k {
			return true
		}
	}
	return false
}

func knownStatus(st StageStatus) bool {
	for _, k := range event.StageStatuses() {
		if string(st) == k {
			return true
		}
	}
	return false
}

// readOpenSpecStatus reads the status object. A member that is not a JSON
// object (null, a string, a number, an array) is not a status: ok is false
// and State.OpenSpec is left as it was.
func readOpenSpecStatus(raw json.RawMessage) (OpenSpecStatus, bool) {
	var o payload
	if json.Unmarshal(raw, &o) != nil || o == nil {
		return OpenSpecStatus{}, false
	}
	return OpenSpecStatus{
		State:   o.ident("state"),
		Reason:  o.ident("reason"),
		Version: o.ident("version"),
		Notice:  o.ident("notice"),
	}, true
}

// taskCount returns member key when it is a JSON number holding an integer in
// 0..MaxTaskCount. null is not a number: json.Unmarshal of null into a plain
// float64 is a no-op with no error, so the value is read through a pointer,
// which null leaves nil.
func (p payload) taskCount(key string) (int, bool) {
	raw, ok := p[key]
	if !ok {
		return 0, false
	}
	var f *float64
	if json.Unmarshal(raw, &f) != nil || f == nil || *f < 0 || *f > MaxTaskCount {
		return 0, false
	}
	n := int(*f)
	if float64(n) != *f { // fractional
		return 0, false
	}
	return n, true
}

// boolean returns member key when it is a JSON true or false. null is not a
// boolean (see taskCount).
func (p payload) boolean(key string) (bool, bool) {
	raw, ok := p[key]
	if !ok {
		return false, false
	}
	var b *bool
	if json.Unmarshal(raw, &b) != nil || b == nil {
		return false, false
	}
	return *b, true
}
