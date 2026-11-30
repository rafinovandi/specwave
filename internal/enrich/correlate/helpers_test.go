package correlate

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

var t0 = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

// rig feeds hand-built events, shaped like the Claude Code adapter's output
// (testdata/hooks/claude-code/2.1.332/golden), through one Correlator.
type rig struct {
	t   *testing.T
	c   *Correlator
	gen *event.Generator
	now time.Time
	all []event.Event // every event out of Enrich, in order
}

type counter struct{ n byte }

func (c *counter) Read(p []byte) (int, error) {
	for i := range p {
		c.n++
		p[i] = c.n
	}
	return len(p), nil
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, now: t0}
	r.gen = event.NewGenerator(func() time.Time { return r.now }, &counter{})
	r.c = New(Options{NewID: r.gen.New})
	return r
}

// at moves the clock to t0 + d.
func (r *rig) at(d time.Duration) *rig { r.now = t0.Add(d); return r }

// feed builds an event of kind for agent (id[:type]) with payload p and
// returns what Enrich returned for it.
func (r *rig) feed(kind event.Kind, agent string, p map[string]any) []event.Event {
	r.t.Helper()
	id, typ, _ := strings.Cut(agent, ":")
	data, err := json.Marshal(p)
	if err != nil {
		r.t.Fatal(err)
	}
	e := event.Event{
		V: 0, ID: r.gen.New(), TS: r.now, Harness: "claude-code",
		SessionID: "s1", Agent: event.Agent{ID: id, Type: typ}, Kind: kind, Payload: data,
	}
	if err := e.Validate(); err != nil {
		r.t.Fatalf("test event invalid: %v", err)
	}
	out := r.c.Enrich(e)
	if len(out) == 0 || out[0].ID != e.ID {
		r.t.Fatalf("Enrich did not return the input first: %v", kinds(out))
	}
	for _, o := range out {
		if err := o.Validate(); err != nil {
			r.t.Fatalf("Enrich returned an invalid event %s: %v", o.Kind, err)
		}
	}
	r.all = append(r.all, out...)
	return out
}

func (r *rig) pre(agent, call, childType, prompt string) []event.Event {
	p := map[string]any{"tool": "Agent", "call_id": call, "summary": "spawn"}
	if childType != "" {
		p["child_type"] = childType
	}
	if prompt != "" {
		p["prompt"] = prompt
		p["prompt_hash"] = hashOf(prompt)
		p["prompt_len"] = len(prompt)
	}
	return r.feed(event.KindToolPre, agent, p)
}

func (r *rig) bgPre(agent, call, childType, prompt string) []event.Event {
	p := map[string]any{"tool": "Agent", "call_id": call, "child_type": childType, "background": true,
		"prompt": prompt, "prompt_hash": hashOf(prompt), "prompt_len": len(prompt)}
	return r.feed(event.KindToolPre, agent, p)
}

func (r *rig) spawn(agent string) []event.Event {
	return r.feed(event.KindAgentSpawn, agent, map[string]any{})
}

func (r *rig) stop(agent, text string) []event.Event {
	p := map[string]any{"exit": "done"}
	if text != "" {
		p["text"] = text
	}
	return r.feed(event.KindAgentStop, agent, p)
}

func (r *rig) post(agent, call, child, status string) []event.Event {
	p := map[string]any{"tool": "Agent", "call_id": call, "status": status}
	if child != "" {
		p["child_id"] = child
	}
	return r.feed(event.KindToolPost, agent, p)
}

func (r *rig) notify(call, child, status, text string) []event.Event {
	p := map[string]any{"type": "task_notification", "call_id": call, "child_id": child, "status": status}
	if text != "" {
		p["text"] = text
	}
	return r.feed(event.KindNote, "main", p)
}

func hashOf(s string) string { return fmt.Sprintf("%064x", len(s)*7919+int(s[0])) }

func kinds(evs []event.Event) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = string(e.Kind)
	}
	return out
}

// derived returns the events after the input.
func derived(evs []event.Event) []event.Event { return evs[1:] }

type msg struct {
	Kind, From, To, Via, Text, CallID string
}

func msgOf(t *testing.T, e event.Event) msg {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		t.Fatal(err)
	}
	s := func(k string) string { v, _ := p[k].(string); return v }
	return msg{Kind: string(e.Kind), From: s("from"), To: s("to"), Via: s("via"), Text: s("text"), CallID: s("call_id")}
}

func payloadOf(t *testing.T, e event.Event) map[string]any {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// messages returns every msg.* event the rig has seen.
func (r *rig) messages() []msg {
	var out []msg
	for _, e := range r.all {
		if strings.HasPrefix(string(e.Kind), "msg.") {
			out = append(out, msgOf(r.t, e))
		}
	}
	return out
}

// tree folds parent links the way the projection's common step does: the
// latest non-empty parent_id and parent_source of each agent win.
func tree(evs []event.Event) map[string][2]string {
	out := map[string][2]string{}
	for _, e := range evs {
		if e.Agent.ID == "" || !event.Known(e.Kind) || e.Kind == event.KindNote {
			continue
		}
		cur := out[e.Agent.ID]
		if e.Agent.ParentID != "" {
			cur[0] = e.Agent.ParentID
		}
		if e.Agent.ParentSource != "" {
			cur[1] = e.Agent.ParentSource
		}
		out[e.Agent.ID] = cur
	}
	return out
}

func wantParent(t *testing.T, evs []event.Event, agent, parent, source string) {
	t.Helper()
	got := tree(evs)[agent]
	if got != [2]string{parent, source} {
		t.Errorf("%s: parent %q (%s), want %q (%s)", agent, got[0], got[1], parent, source)
	}
}
