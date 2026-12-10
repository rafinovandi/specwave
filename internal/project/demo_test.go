package project

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

// Spec (demo-session): Demo content is complete (FR-73, add-demo-session
// task 2.3). Folded, the bundled demo log holds at least three sub-agents
// with a parent, at least one relay message, one decided approval request,
// and a change whose archive stage is done. From the requirement text it also
// holds at least three sub-agents running at once, stage transitions from
// explore to archive, brief and report messages, and context usage for every
// agent, the orchestrator included.
func TestDemoSessionContent(t *testing.T) {
	events := readEvents(t, filepath.Join(sessionsDir, "demo"+eventsSuffix))
	st := Fold(events)

	var withParent []*Agent
	for _, a := range st.Agents {
		if a.ID != event.MainAgentID && a.ParentID != "" {
			withParent = append(withParent, a)
		}
	}
	if len(withParent) < 3 {
		t.Errorf("%d sub-agents with a parent, want at least 3", len(withParent))
	}

	// Spawned in parallel: some instant at which three sub-agents had started
	// and none of them had stopped.
	if n := maxConcurrentSubAgents(events); n < 3 {
		t.Errorf("at most %d sub-agents ran at once, want at least 3", n)
	}

	kinds := map[string]int{}
	for _, m := range st.Messages {
		kinds[m.Kind]++
	}
	for _, k := range []string{string(event.KindMsgBrief), string(event.KindMsgReport), string(event.KindMsgRelay)} {
		if kinds[k] == 0 {
			t.Errorf("no %s message (messages by kind: %v)", k, kinds)
		}
	}

	decided := 0
	for _, r := range st.Requests {
		if r.Status == "resolved" && r.Outcome == "allow" && r.By == "user" {
			decided++
		}
	}
	if decided != 1 || len(st.Requests) != 1 {
		t.Errorf("%d requests, %d allowed by the user; want exactly one request, decided by the user", len(st.Requests), decided)
	}

	archived := false
	for _, c := range st.Changes {
		if c.Stages[event.StageArchive] == "done" && c.Archived {
			archived = true
		}
	}
	if !archived {
		t.Error("no change whose archive stage is done")
	}

	entered := map[string]bool{}
	for _, e := range events {
		if e.Kind == event.KindStageEnter && e.Stage != nil {
			entered[e.Stage.ID] = true
		}
	}
	for _, s := range event.StageIDs() {
		if !entered[s] {
			t.Errorf("no stage.enter for %s: the demo goes from explore to archive", s)
		}
	}

	for id, a := range st.Agents {
		if a.PeakContext <= 0 || a.ContextWindow <= 0 {
			t.Errorf("agent %s has no context usage (peak %d of %d)", id, a.PeakContext, a.ContextWindow)
		}
	}
}

// Spec (demo-session): Demo agents have models (FR-73, FR-30,
// show-agent-models task 4.3). Folded, every agent of the bundled demo has a
// model, the orchestrator's names the Opus family, and at least one
// sub-agent's names another family.
func TestDemoAgentsHaveModels(t *testing.T) {
	st := Fold(readEvents(t, filepath.Join(sessionsDir, "demo"+eventsSuffix)))
	other := false
	for id, a := range st.Agents {
		fam := modelFamily(a.Model)
		switch {
		case a.Model == "":
			t.Errorf("agent %s has no model", id)
		case id == event.MainAgentID && fam != "opus":
			t.Errorf("orchestrator model %q, want the Opus family", a.Model)
		case id != event.MainAgentID && fam != "" && fam != "opus":
			other = true
		}
	}
	if !other {
		t.Error("no sub-agent of another model family than Opus")
	}
}

// modelFamily is the family word of a model id, as the card's label reads
// it (web/src/components/model-label.ts): the first token, splitting the
// lower-cased id on every character that is not a-z or 0-9, that is opus,
// sonnet, haiku, or fable; "" for none.
func modelFamily(id string) string {
	for _, tok := range strings.FieldsFunc(strings.ToLower(id), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		switch tok {
		case "opus", "sonnet", "haiku", "fable":
			return tok
		}
	}
	return ""
}

// maxConcurrentSubAgents is the largest number of sub-agents between their
// agent.spawn and agent.stop at the same point of the log.
func maxConcurrentSubAgents(events []event.Event) int {
	running := map[string]bool{}
	most := 0
	for _, e := range events {
		if e.Agent.ID == "" || e.Agent.ID == event.MainAgentID {
			continue
		}
		switch e.Kind {
		case event.KindAgentSpawn:
			running[e.Agent.ID] = true
		case event.KindAgentStop:
			delete(running, e.Agent.ID)
		}
		most = max(most, len(running))
	}
	return most
}
