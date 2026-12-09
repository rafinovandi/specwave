package project

import (
	"github.com/santekno/specwave/internal/event"
)

// handler applies one kind's rules to s. Handlers run after the common step
// (session, agent, and change bookkeeping) and may assume s is normalized.
// ag is the event's agent, nil when the event names none.
type handler func(s *State, e event.Event, p payload, ag *Agent)

// handlers is the kind → handler table. A kind without an entry gets only the
// common step. Later changes add their kinds here (design: dispatch table).
var handlers = map[event.Kind]handler{
	event.KindSessionStart:     applySessionStart,
	event.KindSessionEnd:       applySessionEnd,
	event.KindAgentSpawn:       applyAgentSpawn,
	event.KindAgentStop:        applyAgentStop,
	event.KindToolPre:          applyToolPre,
	event.KindToolPost:         applyToolEnd,
	event.KindToolFail:         applyToolEnd,
	event.KindApprovalRequest:  applyApprovalRequest,
	event.KindApprovalDecision: applyApprovalDecision,
	event.KindMsgBrief:         applyMessage,
	event.KindMsgReport:        applyMessage,
	event.KindMsgRelay:         applyMessage,
	event.KindMsgFollowup:      applyMessage,
	event.KindMsgResume:        applyMessage,
	event.KindMsgError:         applyMessage,
	event.KindUsageTokens:      applyUsageTokens,
	event.KindChangeSync:       applyChangeSync,
	event.KindStageEnter:       applyStage,
	event.KindStageExit:        applyStage,
	event.KindSteerQueued:      applySteerQueued,
	event.KindSteerDelivered:   applySteerDelivered,
	event.KindSteerExpired:     applySteerClosed,
	event.KindSteerWithdrawn:   applySteerClosed,
	event.KindAgentPause:       applyAgentPause,
	event.KindAgentResume:      applyAgentResume,
	event.KindWorkflowRun:      applyWorkflowRun,
	event.KindWorktreeCreate:   applyWorktreeCreate,
	event.KindWorktreeRemove:   applyWorktreeRemove,
}

// Apply folds one event into s and returns the result. It is pure: the result
// depends only on s and e (no clock, no I/O, no randomness), and it never
// fails.
//
// Apply may modify the maps and slices reachable from s, so the caller owns s
// and must not use the old value afterwards; Clone it first to keep a
// snapshot. A zero State is valid input.
//
// An event whose kind is not a v0 kind is folded as a note (NFR-07). A note
// carries no projected state, so for both only Cursor changes. Every other
// event runs the common step, its kind's rule, and then the run-grouping
// step for its agent (applyGroups, FR-32).
func Apply(s State, e event.Event) State {
	s.normalize()
	e = limitEvent(e)
	s.Cursor = e.ID
	if !event.Known(e.Kind) || e.Kind == event.KindNote {
		return s
	}
	ag := applyCommon(&s, e)
	if h, ok := handlers[e.Kind]; ok {
		h(&s, e, readPayload(e.Payload), ag)
	}
	if ag != nil {
		applyGroups(&s, ag, e.Kind == event.KindAgentSpawn)
	}
	return s
}

// Fold applies events in order to an empty State.
func Fold(events []event.Event) State {
	s := New()
	for _, e := range events {
		s = Apply(s, e)
	}
	return s
}

// limitEvent returns e with its identifier strings cut to MaxIdentText code
// points and its time in projected form (stamp), so every rule, map key and
// comparison sees what State will hold.
func limitEvent(e event.Event) event.Event {
	for _, f := range []*string{
		&e.ID, &e.Harness, &e.HarnessVersion, &e.SessionID, &e.ChangeID,
		&e.Agent.ID, &e.Agent.Type, &e.Agent.ParentID, &e.Agent.ParentSource, &e.Agent.Model,
	} {
		*f = limit(*f, MaxIdentText)
	}
	e.TS = stamp(e.TS)
	return e
}

// applyCommon records what every known, non-note event says about the
// session, its agent, and its change, and returns the agent (nil when
// agent.id is empty or the agent cap refused it).
//
//   - Session id and harness are taken from the first event that has them;
//     harness_version follows the latest event that has one.
//   - A change_id creates the change when absent (order = number of changes
//     before it), unless MaxChanges is reached (Dropped.Changes + 1).
//   - An agent is created on first sight with status queued and started_at =
//     ts, unless MaxAgents is reached (Dropped.Agents + 1). The orchestrator
//     (event.MainAgentID) is always admitted, so State holds at most
//     MaxAgents sub-agents plus main. type, model,
//     parent_id and parent_source follow the latest event that sets them;
//     change_id too, when that change is in State (FR-33).
//   - change.sync is the OpenSpec poller's result, not agent activity: it
//     takes only the session and change parts above. It creates no agent and
//     sets no agent field, so the orchestrator is not moved to the change
//     synced last (FR-33).
func applyCommon(s *State, e event.Event) *Agent {
	if s.Session.ID == "" {
		s.Session.ID = e.SessionID
	}
	if s.Session.Harness == "" {
		s.Session.Harness = e.Harness
	}
	if e.HarnessVersion != "" {
		s.Session.HarnessVersion = e.HarnessVersion
	}
	if e.ChangeID != "" && s.Changes[e.ChangeID] == nil {
		if len(s.Changes) >= MaxChanges {
			s.Dropped.Changes++
		} else {
			s.Changes[e.ChangeID] = &Change{
				ID:     e.ChangeID,
				Order:  len(s.Changes),
				Stages: map[string]StageStatus{},
			}
		}
	}
	if e.Agent.ID == "" || e.Kind == event.KindChangeSync {
		return nil
	}
	ag := s.Agents[e.Agent.ID]
	if ag == nil {
		if len(s.Agents) >= MaxAgents && e.Agent.ID != event.MainAgentID {
			s.Dropped.Agents++
			return nil
		}
		ag = &Agent{
			ID:        e.Agent.ID,
			Status:    AgentQueued,
			Notes:     []Note{},
			Files:     []string{},
			StartedAt: Time{e.TS},
		}
		s.Agents[e.Agent.ID] = ag
	}
	setIf(&ag.Type, e.Agent.Type)
	setIf(&ag.Model, e.Agent.Model)
	setIf(&ag.ParentID, e.Agent.ParentID)
	setIf(&ag.ParentSource, e.Agent.ParentSource)
	setIf(&ag.ChangeID, s.changeRef(e.ChangeID))
	return ag
}

// changeRef returns id when that change is in State, and "" otherwise (an
// empty id, or one the change cap refused), so no field points at a missing
// change.
func (s *State) changeRef(id string) string {
	if s.Changes[id] == nil {
		return ""
	}
	return id
}

// setIf sets *dst to v when v is not empty.
func setIf(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}
