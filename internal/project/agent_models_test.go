package project

import (
	"encoding/json"
	"testing"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

// cutCodePoints cuts s to at most n Unicode code points. It is written
// apart from the projector's own limit, so the oracle below does not share
// the code it checks.
func cutCodePoints(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

// TestGoldenAgentModelIsLatestNamed_FR30 checks every committed expected
// state against the state-projection requirement "Agent model follows the
// latest event that names one" (show-agent-models; FR-30, FR-72, NFR-07)
// directly, without the projector: each agent's model is the agent.model,
// cut to MaxIdentText code points, of the latest event for that agent of a
// v0 kind other than note and change.sync that has a non-empty one, and ""
// when none has. A note or an unknown kind moves only the cursor (NFR-07),
// and change.sync sets no agent field (FR-33), so a model on either is
// never applied. The sessions recorded before models were reported keep
// their committed states (TestGoldenSessions), so this also holds there.
func TestGoldenAgentModelIsLatestNamed_FR30(t *testing.T) {
	named := 0
	for _, gs := range loadSessions(t) {
		t.Run(gs.name, func(t *testing.T) {
			s := readGoldenState(t, gs.name)
			latest := map[string]string{}
			for _, e := range gs.events {
				if !event.Known(e.Kind) || e.Kind == event.KindNote || e.Kind == event.KindChangeSync {
					continue
				}
				id := cutCodePoints(e.Agent.ID, MaxIdentText)
				if id == "" || e.Agent.Model == "" {
					continue
				}
				latest[id] = cutCodePoints(e.Agent.Model, MaxIdentText)
			}
			for id, a := range s.Agents {
				if a.Model != latest[id] {
					t.Errorf("FR-30: agent %s has model %q, want %q (the latest event naming one)", id, a.Model, latest[id])
				}
				if a.Model != "" {
					named++
				}
			}
		})
	}
	// The oracle must have something to check: the demo, agent-models, and
	// the hand-written sessions name models.
	if named < 10 {
		t.Errorf("only %d agents with a model across the golden set, want at least 10", named)
	}
}

// TestAgentModelsGolden_FR30 pins the hand-written golden session
// agent-models (show-agent-models design D7) to the spec scenarios it
// stands for, so an edit that drops one of its cases, or a state rewritten
// with -update from a wrong projector, fails here (FR-30, FR-32, FR-50,
// FR-72, NFR-07):
//
//   - "Model switch": main is Opus at session.start and on its first
//     reading, then Sonnet on a reading whose peak did not change (D2).
//   - "Reading without a model": a1's unavailable reading names no model,
//     and a1 keeps Sonnet through it, its agent.stop, and its respawn.
//   - "Log written before models were reported": a2's only reading has
//     numbers and no agent.model, so its model stays "".
//   - a3 shares a1's run group and keeps its own model (Haiku).
//   - a model on an unknown kind and on change.sync is never applied.
func TestAgentModelsGolden_FR30(t *testing.T) {
	const (
		opus   = "claude-opus-4-5-20251101"
		sonnet = "claude-sonnet-4-5-20250929"
		haiku  = "claude-haiku-4-5-20251001"
	)
	var gs goldenSession
	for _, g := range loadSessions(t) {
		if g.name == "agent-models" {
			gs = g
		}
	}
	if gs.events == nil {
		t.Fatal("testdata/sessions/agent-models.events.jsonl is missing")
	}

	// The log holds each case.
	type reading struct {
		model       string
		peak        json.Number
		unavailable bool
	}
	var readings = map[string][]reading{}
	var ignoredModels, spawnsWithModel, a1Spawns int
	for _, e := range gs.events {
		switch e.Kind {
		case event.KindUsageTokens:
			var p struct {
				Peak        json.Number `json:"peak_context_tokens"`
				Unavailable bool        `json:"unavailable"`
			}
			if err := json.Unmarshal(e.Payload, &p); err != nil {
				t.Fatalf("usage.tokens %s: %v", e.ID, err)
			}
			readings[e.Agent.ID] = append(readings[e.Agent.ID], reading{e.Agent.Model, p.Peak, p.Unavailable})
		case event.KindAgentSpawn:
			if e.Agent.Model != "" {
				spawnsWithModel++
			}
			if e.Agent.ID == "a1" {
				a1Spawns++
			}
		case event.KindChangeSync:
			if e.Agent.Model != "" {
				ignoredModels++
			}
		default:
			if !event.Known(e.Kind) && e.Agent.Model != "" {
				ignoredModels++
			}
		}
	}
	main := readings[event.MainAgentID]
	if len(main) != 2 || main[0].model != opus || main[1].model != sonnet || main[0].peak != main[1].peak {
		t.Errorf("main readings %+v, want Opus then Sonnet with the same peak (a model switch is a reading, D2)", main)
	}
	if a1 := readings["a1"]; len(a1) != 2 || a1[0].model != sonnet || !a1[1].unavailable || a1[1].model != "" {
		t.Errorf("a1 readings %+v, want Sonnet then an unavailable reading with no model", a1)
	}
	if a2 := readings["a2"]; len(a2) != 1 || a2[0].model != "" || a2[0].peak == "" || a2[0].unavailable {
		t.Errorf("a2 readings %+v, want one reading with numbers and no model (the old shape)", a2)
	}
	if a3 := readings["a3"]; len(a3) != 1 || a3[0].model != haiku {
		t.Errorf("a3 readings %+v, want one Haiku reading", a3)
	}
	if spawnsWithModel != 0 || a1Spawns != 2 {
		t.Errorf("%d spawns name a model and a1 has %d spawns; want 0 and 2 (a respawn with no model)", spawnsWithModel, a1Spawns)
	}
	if ignoredModels != 2 {
		t.Errorf("%d models on an unknown kind or change.sync, want 2", ignoredModels)
	}

	// The committed state holds the models the scenarios require.
	s := readGoldenState(t, "agent-models")
	want := map[string]string{event.MainAgentID: sonnet, "a1": sonnet, "a2": "", "a3": haiku}
	if len(s.Agents) != len(want) {
		t.Errorf("%d agents, want %d", len(s.Agents), len(want))
	}
	for id, m := range want {
		a, ok := s.Agents[id]
		if !ok {
			t.Errorf("agent %s missing", id)
			continue
		}
		if a.Model != m {
			t.Errorf("FR-30: agent %s model %q, want %q", id, a.Model, m)
		}
	}
	if a1 := s.Agents["a1"]; a1.Runs != 2 || a1.Status != AgentRunning || a1.PeakContext != 0 || a1.ContextWindow != 0 {
		t.Errorf("a1: runs %d, status %s, meter %d/%d; want 2, running, hidden 0/0 (FR-52)", a1.Runs, a1.Status, a1.PeakContext, a1.ContextWindow)
	}
	if a2 := s.Agents["a2"]; a2.PeakContext == 0 {
		t.Errorf("a2: the old-shape reading set no peak")
	}
	g, ok := s.Groups["a1"]
	if !ok || len(g.Agents) != 2 || g.Agents[0] != "a1" || g.Agents[1] != "a3" || g.Runs != 3 {
		t.Errorf("FR-32: group a1 %+v, want a1 and a3 with 3 runs", g)
	}
	if s.Agents["a3"].Group != "a1" || s.Agents["a1"].Model == s.Agents["a3"].Model {
		t.Errorf("a3 shares a1's group and keeps its own model: group %q, models %q and %q",
			s.Agents["a3"].Group, s.Agents["a1"].Model, s.Agents["a3"].Model)
	}
}
