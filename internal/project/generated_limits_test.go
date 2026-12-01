package project

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Generated sessions for the request rules, the caps, the string limits, and
// the TypeScript parity hazards (testdata/sessions/README.md). They register
// with the generated table in generated_test.go, so TestGeneratedSessionsUpToDate
// and -update cover them.
func init() {
	generated["request-id-reuse"] = requestReuseEvents
	generated["parity-hazards"] = parityHazardEvents
	generated["field-limits"] = fieldLimitEvents
	generated["cap-agents"] = capAgentEvents
	generated["cap-changes"] = capChangeEvents
	generated["cap-requests"] = capRequestEvents
}

// logBuilder appends events with ids goldenID(letter, n) and ts base + n·step.
type logBuilder struct {
	letter  byte
	base    time.Time
	session string
	out     []event.Event
}

func newLog(letter byte, hour int, session string) *logBuilder {
	return &logBuilder{letter: letter, base: time.Date(2026, 11, 29, hour, 0, 0, 0, time.UTC), session: session}
}

// add appends one event. payload is raw JSON when it is a string, otherwise
// it is marshalled. The returned pointer may adjust the event.
func (b *logBuilder) add(k event.Kind, ag event.Agent, change string, payload any) *event.Event {
	n := len(b.out)
	e := event.Event{
		ID:        goldenID(b.letter, n),
		TS:        b.base.Add(time.Duration(n) * 10 * time.Millisecond),
		Harness:   "claude-code",
		SessionID: b.session,
		ChangeID:  change,
		Agent:     ag,
		Kind:      k,
	}
	if n == 0 {
		e.HarnessVersion = "2.1.332"
	}
	switch p := payload.(type) {
	case nil:
	case string:
		e.Payload = json.RawMessage(p)
	default:
		raw, err := json.Marshal(p)
		if err != nil {
			panic(err)
		}
		e.Payload = raw
	}
	b.out = append(b.out, e)
	return &b.out[len(b.out)-1]
}

type obj = map[string]any

var (
	mainAgent = event.Agent{ID: "main", Model: "claude-opus"}
	startCwd  = obj{"cwd": "/work/demo", "permission_mode": "default"}
)

func sub(id, typ string) event.Agent {
	return event.Agent{ID: id, Type: typ, ParentID: "main", ParentSource: event.ParentInferred, Model: "claude-sonnet"}
}

func req(id, tool, command string) obj {
	return obj{"request_id": id, "tool": tool, "command": command}
}

// withSummary adds the payload summary a request carries when its tool has no command.
func withSummary(o obj, summary string) obj {
	o["summary"] = summary
	return o
}

func decision(id, outcome string) obj {
	return obj{"request_id": id, "outcome": outcome, "by": "user", "duration_ms": 500}
}

// requestReuseEvents: request ids reused while pending (ignored, first wins,
// the command shown never changes), reused after resolution (a new request,
// also by another agent), a second decision (ignored), an outcome the
// projector does not know (kept as text, not read as allow).
func requestReuseEvents() []event.Event {
	b := newLog('A', 13, "1c4e7a20-5b3d-4f6a-9e82-b10000000a01")
	a1, b1 := event.Agent{ID: "a1"}, event.Agent{ID: "b1"}
	b.add(event.KindSessionStart, mainAgent, "", startCwd)
	b.add(event.KindAgentSpawn, sub("a1", "backend-engineer"), "add-auth", obj{"transcript_path": "/t/agent-a1.jsonl"})
	b.add(event.KindAgentSpawn, sub("b1", "frontend-engineer"), "", obj{"transcript_path": "/t/agent-b1.jsonl"})
	// Shared id req-z, kept to the end: repeats while pending (another agent,
	// then the same agent) are ignored, so a1's tool and command stay on
	// screen and neither agent is left blocked; the second decision is
	// ignored, so the outcome stays allow.
	b.add(event.KindApprovalRequest, a1, "add-auth", withSummary(req("req-z", "Bash", "git push"), "Bash: git push"))
	b.add(event.KindApprovalRequest, b1, "", withSummary(req("req-z", "Bash", "git push --force"), "Bash: git push --force"))
	b.add(event.KindApprovalRequest, a1, "add-auth", withSummary(req("req-z", "Write", "changed"), "Write: changed"))
	b.add(event.KindApprovalDecision, a1, "add-auth", decision("req-z", "allow"))
	b.add(event.KindApprovalDecision, a1, "add-auth", decision("req-z", "deny"))
	// req-x: reused after resolution by another agent is a new request for b1.
	b.add(event.KindApprovalRequest, a1, "add-auth", req("req-x", "Bash", "rm -rf build"))
	b.add(event.KindApprovalDecision, a1, "add-auth", decision("req-x", "allow"))
	b.add(event.KindApprovalRequest, b1, "", withSummary(req("req-x", "Bash", "pnpm install"), "Bash: pnpm install"))
	b.add(event.KindApprovalDecision, b1, "", decision("req-x", "Allow please")) // unknown outcome
	// Reused after resolution by the same agent.
	b.add(event.KindApprovalRequest, a1, "add-auth", req("req-y", "Bash", "go test ./..."))
	b.add(event.KindApprovalDecision, a1, "add-auth", decision("req-y", "expired"))
	b.add(event.KindApprovalRequest, a1, "add-auth", req("req-y", "Bash", "go test -race ./..."))
	b.add(event.KindApprovalDecision, a1, "add-auth", decision("req-y", "released"))
	return b.out
}

// parityHazardEvents: strings JSON.parse keeps as lone UTF-16 surrogates
// (encoding/json reads them as U+FFFD), and ids that name Object.prototype
// members (__proto__, constructor, hasOwnProperty, toString, valueOf).
func parityHazardEvents() []event.Event {
	b := newLog('B', 14, "2d5f8b31-6c4e-4a7b-8f93-c20000000b02")
	ctor, hop := event.Agent{ID: "constructor"}, event.Agent{ID: "hasOwnProperty"}
	b.add(event.KindSessionStart, mainAgent, "", startCwd)
	b.add(event.KindAgentSpawn, sub("constructor", "valueOf"), "toString", obj{"transcript_path": "/t/agent-constructor.jsonl"})
	b.add(event.KindAgentSpawn, sub("hasOwnProperty", "__proto__"), "constructor", obj{"transcript_path": "/t/agent-hop.jsonl"})
	b.add(event.KindToolPre, ctor, "toString", `{"tool":"Bash","summary":"Bash: echo \ud800 lone high","call_id":"__proto__"}`)
	b.add(event.KindApprovalRequest, hop, "constructor", `{"request_id":"__proto__","tool":"Bash","command":"rm \udc00 lone low","summary":"Bash: rm \udc00 lone low"}`)
	// A "__proto__" payload key is an own property after JSON.parse; copying
	// the payload with spread or Object.assign would make it the prototype.
	b.add(event.KindToolPre, hop, "constructor", `{"__proto__":{"summary":"polluted"},"tool":"Read","call_id":"constructor"}`)
	b.add(event.KindMsgBrief, ctor, "toString", `{"from":"main","to":"constructor","text":"lone \ud800 high, lone \udc00 low, pair 🙂, reversed \ude42\ud83d"}`)
	b.add(event.KindMsgRelay, hop, "constructor", `{"from":"__proto__","to":"hasOwnProperty","via":"valueOf","text":"relay"}`)
	// 1,999 code points, a lone surrogate, then more: cut after the U+FFFD.
	b.add(event.KindMsgReport, ctor, "toString", `{"from":"constructor","to":"main","text":"`+strings.Repeat("a", 1999)+`\ud800bbb"}`)
	b.add(event.KindApprovalDecision, hop, "constructor", decision("__proto__", "allow"))
	b.add(event.KindApprovalRequest, ctor, "toString", req("hasOwnProperty", "Bash", "make"))
	return b.out
}

// fieldLimitEvents: every projected string over its limit, content at
// MaxMessageText code points and identifiers at MaxIdentText (envelope ids
// themselves pass event.Validate, so only unvalidated fields are long here;
// unit tests cover long ids).
func fieldLimitEvents() []event.Event {
	b := newLog('C', 15, "3e609c42-7d5f-4b8c-9fa4-d30000000c03")
	long := strings.Repeat
	start := b.add(event.KindSessionStart, event.Agent{ID: "main", Model: long("o", 300)}, "",
		obj{"cwd": "/" + long("c", 2499), "permission_mode": long("m", 300)})
	start.HarnessVersion = long("v", 300)
	b.add(event.KindAgentSpawn, event.Agent{ID: "a1", Type: long("t", 300), ParentID: "main", ParentSource: event.ParentInferred}, "add-auth", nil)
	b.add(event.KindToolPre, event.Agent{ID: "a1"}, "add-auth", obj{"tool": "Bash", "summary": long("é", 3000), "call_id": long("k", 300)})
	b.add(event.KindApprovalRequest, event.Agent{ID: "a1"}, "add-auth", withSummary(req(long("r", 300), long("T", 2100), long("C", 2500)), long("S", 2500)))
	// Matches the request after both ids are cut to 256.
	b.add(event.KindApprovalDecision, event.Agent{ID: "a1"}, "add-auth",
		obj{"request_id": long("r", 300) + "zz", "outcome": long("O", 300), "by": long("B", 300)})
	b.add(event.KindMsgRelay, event.Agent{ID: "a1"}, "add-auth",
		obj{"from": long("f", 300), "to": long("g", 300), "via": long("h", 300), "text": long("x", 2500)})
	// b1: call ids that differ only past 256 code points match, so the
	// activity is cleared.
	b.add(event.KindAgentSpawn, event.Agent{ID: "b1", ParentID: "main", ParentSource: event.ParentInferred}, "", nil)
	b.add(event.KindToolPre, event.Agent{ID: "b1"}, "", obj{"tool": "Bash", "summary": "x", "call_id": long("q", 300) + "A"})
	b.add(event.KindToolPost, event.Agent{ID: "b1"}, "", obj{"tool": "Bash", "call_id": long("q", 300) + "B"})
	b.add(event.KindSessionEnd, event.Agent{ID: "main"}, "", obj{"reason": long("e", 300)})
	return b.out
}

// capAgentEvents: MaxAgents + 3 sub-agent spawns before the orchestrator is
// seen (the forwarder's session.start can arrive late), so the cap is full
// when main arrives: main is still admitted (MaxAgents + 1 agents). Then
// events for agents beyond the cap.
func capAgentEvents() []event.Event {
	b := newLog('D', 16, "4f71ad53-8e60-4c9d-8fb5-e40000000d04")
	for i := 1; i <= MaxAgents+3; i++ {
		b.add(event.KindAgentSpawn, sub(fmt.Sprintf("ag-%04d", i), "worker"), "", nil)
	}
	b.add(event.KindSessionStart, mainAgent, "", startCwd)
	b.add(event.KindToolPre, event.Agent{ID: "main"}, "", obj{"tool": "Bash", "summary": "main runs"})
	b.add(event.KindToolPre, event.Agent{ID: "ag-0515"}, "", obj{"tool": "Bash", "summary": "dropped"})
	b.add(event.KindApprovalRequest, event.Agent{ID: "ag-0600"}, "", req("r-orphan", "Bash", "make"))
	b.add(event.KindToolPre, event.Agent{ID: "ag-0001"}, "", obj{"tool": "Bash", "summary": "kept"})
	return b.out
}

// capChangeEvents: MaxChanges + 2 changes, then events naming changes beyond
// the cap: an assigned agent keeps its change, a new one is Unassigned, and
// messages and requests get no change.
func capChangeEvents() []event.Event {
	b := newLog('E', 17, "50820e64-9f71-4dae-8fc6-f50000000e05")
	b.add(event.KindSessionStart, mainAgent, "", startCwd)
	for i := 1; i <= MaxChanges+2; i++ {
		b.add(event.KindStageEnter, event.Agent{ID: "main"}, fmt.Sprintf("c-%04d", i), obj{"source": "skill"}).Stage =
			&event.Stage{ID: event.StagePropose, Status: event.StatusRunning}
	}
	b.add(event.KindAgentSpawn, sub("a1", "backend-engineer"), "c-0001", nil)
	b.add(event.KindToolPre, event.Agent{ID: "a1"}, "c-0999", obj{"tool": "Bash", "summary": "Bash: make"})
	b.add(event.KindAgentSpawn, sub("a2", "frontend-engineer"), "c-0998", nil)
	b.add(event.KindMsgBrief, event.Agent{ID: "a2"}, "c-0997", obj{"from": "main", "to": "a2", "text": "go"})
	b.add(event.KindApprovalRequest, event.Agent{ID: "a2"}, "c-0996", req("r-1", "Bash", "make"))
	return b.out
}

// Indexes of the decisions that share a ts at the eviction boundary in
// capRequestEvents.
const (
	capTieFirst  = 55 // p-0201
	capTieSecond = 56 // p-0200, smaller id: evicted, p-0201 kept
)

// capRequestEvents: MaxPendingRequests + 2 pending on a1 (2 refused), one
// more from b1 (refused, b1 not blocked); every one resolved in reverse id
// order, then 800 request/decision pairs, so 1,056 resolved and the 56 oldest
// (decided_at, then id) removed; decisions 55 and 56 share a ts so the id
// breaks the tie. A last request leaves a1 blocked.
func capRequestEvents() []event.Event {
	b := newLog('F', 18, "61931f75-a082-4ebf-8fd7-060000000f06")
	a1, b1 := event.Agent{ID: "a1"}, event.Agent{ID: "b1"}
	b.add(event.KindSessionStart, mainAgent, "", startCwd)
	b.add(event.KindAgentSpawn, sub("a1", "backend-engineer"), "", nil)
	b.add(event.KindAgentSpawn, sub("b1", "frontend-engineer"), "", nil)
	for i := 1; i <= MaxPendingRequests+2; i++ {
		b.add(event.KindApprovalRequest, a1, "", req(fmt.Sprintf("p-%04d", i), "Bash", "make"))
	}
	b.add(event.KindApprovalRequest, b1, "", req("b-over", "Bash", "make"))
	d := 0
	for i := MaxPendingRequests; i >= 1; i-- {
		e := b.add(event.KindApprovalDecision, a1, "", decision(fmt.Sprintf("p-%04d", i), "allow"))
		if d == capTieSecond {
			e.TS = b.out[len(b.out)-2].TS
		}
		d++
	}
	for i := 1; i <= 800; i++ {
		ag := a1
		if i%2 == 0 {
			ag = b1
		}
		id := fmt.Sprintf("q-%04d", i)
		b.add(event.KindApprovalRequest, ag, "", req(id, "Bash", "make"))
		b.add(event.KindApprovalDecision, ag, "", decision(id, "deny"))
	}
	b.add(event.KindApprovalRequest, a1, "", req("last", "Bash", "git push"))
	return b.out
}

// TestLimitGoldens checks the committed states of the sessions above against
// the rules directly (not through Fold), so an -update from a wrong
// projector cannot pass review unnoticed.
func TestLimitGoldens(t *testing.T) {
	t.Run("request-id-reuse", func(t *testing.T) {
		s := readGoldenState(t, "request-id-reuse")
		z, x, y := s.Requests["req-z"], s.Requests["req-x"], s.Requests["req-y"]
		if z == nil || z.AgentID != "a1" || z.Tool != "Bash" || z.Command != "git push" || z.Outcome != "allow" {
			t.Errorf("req-z = %+v: want a1's first request, first decision", z)
		}
		if x == nil || x.AgentID != "b1" || x.Command != "pnpm install" || x.Outcome != "Allow please" {
			t.Errorf("req-x = %+v: want b1's request after resolution, outcome kept as text", x)
		}
		if y == nil || y.Command != "go test -race ./..." || y.Outcome != "released" {
			t.Errorf("req-y = %+v: want the same agent's second request", y)
		}
		for id, a := range s.Agents {
			if a.Status != AgentRunning {
				t.Errorf("agent %s is %s, want running (no one stuck blocked)", id, a.Status)
			}
		}
	})
	t.Run("parity-hazards", func(t *testing.T) {
		s := readGoldenState(t, "parity-hazards")
		for _, id := range []string{"constructor", "hasOwnProperty"} {
			if s.Agents[id] == nil {
				t.Errorf("agent %q missing", id)
			}
		}
		if s.Requests["__proto__"] == nil || s.Changes["constructor"] == nil || s.Changes["toString"] == nil {
			t.Errorf("prototype-named keys missing: requests %v changes %v", keys(s.Requests), keys(s.Changes))
		}
		if a := s.Agents["hasOwnProperty"]; a == nil || a.Activity != "Read" {
			t.Errorf("activity read through a __proto__ payload key: %+v", a)
		}
		if a := s.Agents["constructor"]; a == nil || a.Activity != "Bash: echo � lone high" {
			t.Errorf("lone surrogate not read as U+FFFD: %+v", a)
		}
		if r := s.Requests["__proto__"]; r == nil || r.Command != "rm � lone low" {
			t.Errorf("command = %+v", r)
		}
		if m := s.Messages[2]; !m.Truncated || !strings.HasSuffix(m.Text, "a�") || len([]rune(m.Text)) != MaxMessageText {
			t.Errorf("cut after U+FFFD: %d code points, truncated %v, tail %q", len([]rune(m.Text)), m.Truncated, m.Text[len(m.Text)-4:])
		}
	})
	t.Run("field-limits", func(t *testing.T) {
		s := readGoldenState(t, "field-limits")
		n := func(v string) int { return len([]rune(v)) }
		a1, b1, main := s.Agents["a1"], s.Agents["b1"], s.Agents["main"]
		got := []int{n(s.Session.HarnessVersion), n(s.Session.Cwd), n(s.Session.PermissionMode), n(s.Session.EndReason),
			n(main.Model), n(a1.Type), n(a1.Activity), n(a1.ActivityCallID)}
		want := []int{MaxIdentText, MaxMessageText, MaxIdentText, MaxIdentText, MaxIdentText, MaxIdentText, MaxMessageText, MaxIdentText}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("session/agent lengths %v, want %v", got, want)
		}
		if len(s.Requests) != 1 {
			t.Fatalf("requests %v", keys(s.Requests))
		}
		for id, r := range s.Requests {
			got := []int{n(id), n(r.Tool), n(r.Command), n(r.Outcome), n(r.By)}
			if fmt.Sprint(got) != fmt.Sprint([]int{MaxIdentText, MaxMessageText, MaxMessageText, MaxIdentText, MaxIdentText}) || r.Status != RequestResolved {
				t.Errorf("request lengths %v status %s", got, r.Status)
			}
		}
		m := s.Messages[0]
		if n(m.From) != MaxIdentText || n(m.To) != MaxIdentText || n(m.Via) != MaxIdentText || n(m.Text) != MaxMessageText || !m.Truncated {
			t.Errorf("message lengths %d %d %d %d", n(m.From), n(m.To), n(m.Via), n(m.Text))
		}
		if b1.Activity != "" {
			t.Errorf("b1 activity %q: call ids equal after the cut must match", b1.Activity)
		}
	})
	t.Run("caps", func(t *testing.T) {
		ag := readGoldenState(t, "cap-agents")
		if len(ag.Agents) != MaxAgents+1 || ag.Dropped != (Dropped{Agents: 5}) || ag.Agents["ag-0512"] == nil || ag.Agents["ag-0513"] != nil || ag.Requests["r-orphan"].AgentID != "" {
			t.Errorf("cap-agents: %d agents, dropped %+v", len(ag.Agents), ag.Dropped)
		}
		if m := ag.Agents[event.MainAgentID]; m == nil || m.Status != AgentRunning || m.Activity != "main runs" {
			t.Errorf("cap-agents: main not admitted beyond the cap: %+v", m)
		}
		ch := readGoldenState(t, "cap-changes")
		if len(ch.Changes) != MaxChanges || ch.Dropped != (Dropped{Changes: 6}) || ch.Agents["a1"].ChangeID != "c-0001" || ch.Agents["a2"].ChangeID != "" {
			t.Errorf("cap-changes: %d changes, dropped %+v", len(ch.Changes), ch.Dropped)
		}
		rq := readGoldenState(t, "cap-requests")
		resolved, pending := 0, 0
		for _, r := range rq.Requests {
			if r.Status == RequestPending {
				pending++
			} else {
				resolved++
			}
		}
		if resolved != ResolvedRequestCapacity || pending != 1 || rq.Dropped != (Dropped{Requests: 3}) {
			t.Errorf("cap-requests: %d resolved, %d pending, dropped %+v", resolved, pending, rq.Dropped)
		}
		// Decisions capTieFirst (p-0201) and capTieSecond (p-0200) share a
		// ts at the eviction boundary: the smaller id was evicted.
		if rq.Requests["p-0200"] != nil || rq.Requests["p-0201"] == nil || rq.Requests["p-0202"] != nil || rq.Requests["p-0199"] == nil {
			t.Errorf("cap-requests: eviction boundary wrong around p-0200/p-0201 (decisions %d, %d)", capTieFirst, capTieSecond)
		}
		if rq.Agents["a1"].Status != AgentBlocked || rq.Agents["b1"].Status != AgentRunning {
			t.Errorf("cap-requests: a1 %s, b1 %s", rq.Agents["a1"].Status, rq.Agents["b1"].Status)
		}
	})
}
