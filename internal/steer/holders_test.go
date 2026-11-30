package steer

import (
	"fmt"
	"slices"
	"testing"

	"github.com/santekno/specwave/internal/event"
)

func ev(kind event.Kind, session, agent string) event.Event {
	return event.Event{Kind: kind, SessionID: session, Agent: event.Agent{ID: agent}}
}

func findAll(t *testing.T, h *Holders, agent string, skip ...string) []string {
	t.Helper()
	ids, overflow := h.Find(agent, func(sid string) bool { return slices.Contains(skip, sid) })
	if overflow {
		t.Fatalf("Find(%s) overflowed", agent)
	}
	slices.Sort(ids)
	return ids
}

// SEC-11 (stage 5 loop round 2): what Holders records from the events a
// projection folds.
func TestHoldersObserve(t *testing.T) {
	tests := []struct {
		name   string
		events []event.Event
		agent  string
		skip   []string
		want   []string
	}{
		{"session.start records main", []event.Event{ev(event.KindSessionStart, "s1", "main")}, "main", nil, []string{"s1"}},
		{"a tool hook records its agent", []event.Event{ev(event.KindToolPre, "s1", "a1")}, "a1", nil, []string{"s1"}},
		{"other agent not held", []event.Event{ev(event.KindToolPre, "s1", "a1")}, "main", nil, nil},
		{"agent.stop forgets the agent", []event.Event{ev(event.KindAgentSpawn, "s1", "a1"), ev(event.KindAgentStop, "s1", "a1")}, "a1", nil, nil},
		{"agent.spawn after a stop records it again", []event.Event{ev(event.KindAgentSpawn, "s1", "a1"), ev(event.KindAgentStop, "s1", "a1"), ev(event.KindAgentSpawn, "s1", "a1")}, "a1", nil, []string{"s1"}},
		{"session.end forgets the session", []event.Event{ev(event.KindSessionStart, "s1", "main"), ev(event.KindToolPre, "s1", "a1"), ev(event.KindSessionEnd, "s1", "main")}, "a1", nil, nil},
		{"a session.end alone records nothing", []event.Event{ev(event.KindSessionEnd, "s1", "main")}, "main", nil, nil},
		{"steer.expired after session.end does not reopen", []event.Event{ev(event.KindSessionStart, "s1", "main"), ev(event.KindSessionEnd, "s1", "main"), ev(event.KindSteerExpired, "s1", "main")}, "main", nil, nil},
		{"usage.tokens and notes record nothing", []event.Event{ev(event.KindUsageTokens, "s1", "main"), ev(event.KindNote, "s1", "main"), ev("agent.teleport", "s1", "main")}, "main", nil, nil},
		{"change.sync after session.end does not reopen", []event.Event{ev(event.KindSessionStart, "s1", "main"), ev(event.KindSessionEnd, "s1", "main"), ev(event.KindChangeSync, "s1", "main")}, "main", nil, nil},
		{"approval.decision after session.end does not reopen", []event.Event{ev(event.KindSessionStart, "s1", "main"), ev(event.KindToolPre, "s1", "a1"), ev(event.KindSessionEnd, "s1", "main"), ev(event.KindApprovalDecision, "s1", "a1")}, "a1", nil, nil},
		{"change.sync records main of an open session", []event.Event{ev(event.KindToolPre, "s1", "a1"), ev(event.KindChangeSync, "s1", "main")}, "main", nil, []string{"s1"}},
		{"usage.tokens records an agent of an open session", []event.Event{ev(event.KindSessionStart, "s1", "main"), ev(event.KindUsageTokens, "s1", "a1")}, "a1", nil, []string{"s1"}},
		{"a note for an open session records nothing", []event.Event{ev(event.KindSessionStart, "s1", "main"), ev(event.KindNote, "s1", "a1")}, "a1", nil, nil},
		{"invalid ids record nothing", []event.Event{ev(event.KindToolPre, "../x", "main"), ev(event.KindToolPre, "s1", "")}, "main", nil, nil},
		{"skip leaves sessions out", []event.Event{ev(event.KindSessionStart, "s1", "main"), ev(event.KindSessionStart, "s2", "main")}, "main", []string{"s1"}, []string{"s2"}},
		{"two sessions", []event.Event{ev(event.KindSessionStart, "s1", "main"), ev(event.KindToolPost, "s2", "main")}, "main", nil, []string{"s1", "s2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHolders()
			for _, e := range tt.events {
				h.Observe(e)
			}
			if got := findAll(t, h, tt.agent, tt.skip...); !slices.Equal(got, tt.want) {
				t.Errorf("Find(%s) = %v, want %v", tt.agent, got, tt.want)
			}
		})
	}
}

// SEC-11: Reset replaces a reopened session's record with the live agents
// of its recovered projection, and forgets an ended session.
func TestHoldersReset(t *testing.T) {
	h := NewHolders()
	h.Observe(ev(event.KindToolPre, "s1", "old"))
	h.Reset("s1", false, []string{"main", "a1"})
	if got := findAll(t, h, "old"); got != nil {
		t.Errorf("Reset kept %v for an agent the projection does not show live", got)
	}
	if got := findAll(t, h, "a1"); !slices.Equal(got, []string{"s1"}) {
		t.Errorf("a1 holders %v", got)
	}
	h.Reset("s1", true, []string{"main"})
	if got := findAll(t, h, "main"); got != nil || h.Len() != 0 {
		t.Errorf("an ended session is still held: %v, Len %d", got, h.Len())
	}
}

// SEC-11: Find stops at two holders: two are enough to refuse the note.
func TestHoldersFindStopsAtTwo(t *testing.T) {
	h := NewHolders()
	for i := range 5 {
		h.Observe(ev(event.KindSessionStart, fmt.Sprintf("s%d", i), "main"))
	}
	if ids, _ := h.Find("main", nil); len(ids) != 2 {
		t.Fatalf("Find = %v, want two ids", ids)
	}
}

// SEC-11: a session with more than MaxHolderAgents ids, or one past
// MaxHolderIDs in all, holds every id; past MaxOpenSessions the record
// overflows for good and Find reports it (fail closed).
func TestHoldersBounds(t *testing.T) {
	h := NewHolders()
	for i := range MaxHolderAgents + 1 {
		h.Observe(ev(event.KindToolPre, "big", fmt.Sprintf("a%d", i)))
	}
	if got := findAll(t, h, "never-seen"); !slices.Equal(got, []string{"big"}) {
		t.Fatalf("a session over the agent bound holds %v of an unseen id, want [big]", got)
	}
	if h.ids != 0 {
		t.Fatalf("ids = %d after the session went to any", h.ids)
	}
	h.Observe(ev(event.KindAgentStop, "big", "a1"))
	if got := findAll(t, h, "a1"); !slices.Equal(got, []string{"big"}) {
		t.Errorf("a stop removed an id from a session that holds every id: %v", got)
	}

	h = NewHolders()
	for i := range MaxHolderIDs / MaxHolderAgents {
		for j := range MaxHolderAgents {
			h.Observe(ev(event.KindToolPre, fmt.Sprintf("s%d", i), fmt.Sprintf("a%d", j)))
		}
	}
	if h.ids != MaxHolderIDs {
		t.Fatalf("ids = %d, want %d", h.ids, MaxHolderIDs)
	}
	h.Observe(ev(event.KindToolPre, "one-more", "x"))
	if got := findAll(t, h, "unrelated"); !slices.Equal(got, []string{"one-more"}) {
		t.Errorf("past the id bound the new session holds %v, want [one-more]", got)
	}

	h = NewHolders()
	for i := range MaxOpenSessions {
		h.Observe(ev(event.KindSessionStart, fmt.Sprintf("s%d", i), "main"))
	}
	if _, overflow := h.Find("main", nil); overflow {
		t.Fatal("overflow at the bound")
	}
	h.Observe(ev(event.KindSessionStart, "one-too-many", "main"))
	for i := range MaxOpenSessions {
		h.Observe(ev(event.KindSessionEnd, fmt.Sprintf("s%d", i), "main"))
	}
	if ids, overflow := h.Find("anything", nil); !overflow || ids != nil {
		t.Fatalf("Find after an overflow = %v, %v; want nil, true for good", ids, overflow)
	}
	if h.Len() != 0 {
		t.Errorf("Len = %d after every recorded session ended", h.Len())
	}
}

// SEC-11, user decision 2026-12-01 (session selector): MayHold answers for
// one recorded session, and only for the agents it may hold.
func TestHoldersMayHold(t *testing.T) {
	h := NewHolders()
	h.Observe(ev(event.KindSessionStart, "s1", "main"))
	h.Observe(ev(event.KindToolPre, "s1", "a1"))
	h.Observe(ev(event.KindSessionStart, "s2", "main"))
	h.Observe(ev(event.KindSessionEnd, "s2", "main"))
	tests := []struct {
		session, agent string
		want           bool
	}{
		{"s1", "main", true},
		{"s1", "a1", true},
		{"s1", "a2", false},
		{"s2", "main", false}, // ended
		{"s3", "main", false}, // never seen
	}
	for _, tt := range tests {
		if got := h.MayHold(tt.session, tt.agent); got != tt.want {
			t.Errorf("MayHold(%s, %s) = %v, want %v", tt.session, tt.agent, got, tt.want)
		}
	}
	// A session over MaxHolderAgents holds every id.
	for i := 0; i <= MaxHolderAgents; i++ {
		h.Observe(ev(event.KindToolPre, "s4", fmt.Sprintf("a%d", i)))
	}
	if !h.MayHold("s4", "anyone") {
		t.Error("MayHold on a session past MaxHolderAgents = false, want true")
	}
	// After an overflow, a session recorded before still answers; one that
	// could not be recorded does not.
	for i := 0; i <= MaxOpenSessions; i++ {
		h.Observe(ev(event.KindSessionStart, fmt.Sprintf("x%d", i), "main"))
	}
	if _, overflow := h.Find("main", nil); !overflow {
		t.Fatal("record did not overflow")
	}
	if !h.MayHold("s1", "a1") {
		t.Error("MayHold(s1, a1) after the overflow = false, want true")
	}
	if h.MayHold("late", "main") {
		t.Error("MayHold for a session never recorded = true, want false")
	}
}
