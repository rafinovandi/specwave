package project

import (
	"github.com/santekno/specwave/internal/event"
)

// Group is one run group (FR-32): the sub-agents that share a parent, an
// agent type and a change. Claude Code starts every run of a role as a new
// agent id, so the dashboard draws a group as one card with the run count,
// showing its latest run and each member's status, and lists the runs in its
// detail panel.
//
// A sub-agent belongs to a group when it has a parent_id and a type; the
// orchestrator (event.MainAgentID) never does. Its group follows its current
// parent_id, type and change_id, so a corrected parent link or a later change
// assignment moves it to another group.
type Group struct {
	// ID is the id of the group's first member (Agents[0]); it changes when
	// that member leaves the group.
	ID       string   `json:"id"`
	ParentID string   `json:"parent_id"`
	Type     string   `json:"type"`
	ChangeID string   `json:"change_id"` // "" is Unassigned (FR-33)
	Agents   []string `json:"agents"`    // member agent ids, in order of joining
	Runs     int      `json:"runs"`      // sum of the members' runs
	// Latest is the member with the latest started_at (null first), ties
	// going to the member later in Agents: the run the card shows.
	Latest string `json:"latest"`
}

// groupable reports whether ag belongs in a run group.
func groupable(ag *Agent) bool {
	return ag.ID != event.MainAgentID && ag.ParentID != "" && ag.Type != ""
}

// sameKey reports whether g's key is ag's current key.
func (g *Group) sameKey(ag *Agent) bool {
	return g.ParentID == ag.ParentID && g.Type == ag.Type && g.ChangeID == ag.ChangeID
}

// applyGroups is the run-grouping step, run after the kind's rule for the
// event's agent. An agent whose key is unchanged stays where it is (an
// agent.spawn recounts its group); otherwise it leaves its group and joins
// the group of its new key, created with the agent's id when there is none.
func applyGroups(s *State, ag *Agent, spawn bool) {
	g := s.Groups[ag.Group]
	if g != nil && !g.has(ag.ID) {
		g = nil // a decoded state whose reference is stale
	}
	if g != nil && groupable(ag) && g.sameKey(ag) {
		if spawn {
			s.respawned(g, ag)
		}
		return
	}
	if g != nil {
		s.leave(g, ag)
	}
	ag.Group = ""
	if !groupable(ag) {
		return
	}
	h := s.findGroup(ag)
	if h == nil {
		h = &Group{ID: ag.ID, ParentID: ag.ParentID, Type: ag.Type, ChangeID: ag.ChangeID, Agents: []string{}}
		s.Groups[h.ID] = h
	}
	h.Agents = append(h.Agents, ag.ID)
	ag.Group = h.ID
	s.recount(h)
}

// has reports whether id is a member of g.
func (g *Group) has(id string) bool {
	for _, m := range g.Agents {
		if m == id {
			return true
		}
	}
	return false
}

// leave removes ag from g. An empty group is deleted; a group whose first
// member left takes the next member's id, and its members follow.
func (s *State) leave(g *Group, ag *Agent) {
	kept := make([]string, 0, len(g.Agents))
	for _, m := range g.Agents {
		if m != ag.ID {
			kept = append(kept, m)
		}
	}
	g.Agents = kept
	if len(kept) == 0 {
		delete(s.Groups, g.ID)
		return
	}
	if g.ID != kept[0] {
		delete(s.Groups, g.ID)
		g.ID = kept[0]
		s.Groups[g.ID] = g
		for _, m := range kept {
			if a := s.Agents[m]; a != nil {
				a.Group = g.ID
			}
		}
	}
	s.recount(g)
}

// findGroup returns the group whose key is ag's, or nil. Only a hand-built
// or corrupt state can hold two groups with one key; the smaller id wins.
func (s *State) findGroup(ag *Agent) *Group {
	var found *Group
	key := ""
	for id, g := range s.Groups {
		if g != nil && g.sameKey(ag) && (found == nil || id < key) {
			found, key = g, id
		}
	}
	return found
}

// respawned updates g after its member ag started one more run. A start
// later than the current latest member's makes ag the latest in O(1), the
// usual case since ts does not go backwards; anything else (ag already the
// latest, an equal or earlier time) recounts. On a group that Apply built
// (or decoded from one) the result is what recount gives.
func (s *State) respawned(g *Group, ag *Agent) {
	if cur := s.Agents[g.Latest]; cur != nil && cur != ag && ag.StartedAt.After(cur.StartedAt.Time) {
		g.Runs++
		g.Latest = ag.ID
		return
	}
	s.recount(g)
}

// recount sets g's runs and latest from its members.
func (s *State) recount(g *Group) {
	g.Runs, g.Latest = 0, ""
	var latest *Agent
	for _, m := range g.Agents {
		a := s.Agents[m]
		if a == nil {
			continue
		}
		g.Runs += a.Runs
		if latest == nil || !a.StartedAt.Before(latest.StartedAt.Time) {
			latest = a
		}
	}
	if latest != nil {
		g.Latest = latest.ID
	}
}
