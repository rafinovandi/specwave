package project

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// t0 is the base time of hand-built test events.
var t0 = time.Date(2026, 11, 28, 3, 14, 15, 0, time.UTC)

// ev builds a test event number n (id and ts derive from n) of kind k for
// agent, with a JSON payload ("" for none). Options adjust other fields.
func ev(n int, k event.Kind, agent, payload string, opts ...func(*event.Event)) event.Event {
	e := event.Event{
		ID:        fmt.Sprintf("01JDK3W8Q2M7X4T9B6N5R0%04d", n),
		TS:        t0.Add(time.Duration(n) * time.Millisecond),
		Harness:   "claude-code",
		SessionID: "sess-1",
		Agent:     event.Agent{ID: agent},
		Kind:      k,
	}
	if payload != "" {
		e.Payload = json.RawMessage(payload)
	}
	for _, o := range opts {
		o(&e)
	}
	return e
}

func change(id string) func(*event.Event) { return func(e *event.Event) { e.ChangeID = id } }

func agentType(t string) func(*event.Event) { return func(e *event.Event) { e.Agent.Type = t } }

// fold applies events to a fresh State.
func fold(events ...event.Event) State { return Fold(events) }

// encode returns the JSON form of s.
func encode(t testing.TB, s State) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	return string(b)
}

// agentOf returns the agent id from s or fails the test.
func agentOf(t testing.TB, s State, id string) *Agent {
	t.Helper()
	a, ok := s.Agents[id]
	if !ok {
		t.Fatalf("agent %q not in state; agents: %v", id, keys(s.Agents))
	}
	return a
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
