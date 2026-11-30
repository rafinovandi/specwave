package correlate

// Oracle for the correlation goldens (add-parent-correlation, stage 3; FR-31,
// FR-40, FR-41, R2). TestCorrelationFanOut (internal/api) checks only each
// agent's final parent against the generator's own record, and
// TestFanOutReplay only that the correlator gives its log back. The
// parent_source values, the derived messages, and the R2 counts in
// testdata/correlate/<name>.tree.json would otherwise be snapshots. These
// tests derive them again from what the harness itself put in each log,
// never from the correlator: a spawn call is its tool.pre (caller, child
// type, prompt), and the harness names the agent a call started in the
// call's tool.post child_id (foreground, or a background async_launched) or
// in its task_notification note. A log regenerated with -update-correlation
// from a wrong correlator therefore fails here, as TestGoldenStateInvariants
// does for the projector's goldens.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/santekno/specwave/internal/event"
)

// oBody is one content value of a payload: the text and its keyed hash,
// length and truncation flag, each when present.
type oBody struct {
	Text, Hash string
	Len        int64
	HasLen     bool
	Trunc      bool
}

type oPayload map[string]json.RawMessage

func oPayloadOf(t *testing.T, e event.Event) oPayload {
	t.Helper()
	p := oPayload{}
	if len(e.Payload) == 0 {
		return p
	}
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		t.Fatalf("event %s payload: %v", e.ID, err)
	}
	return p
}

func (p oPayload) str(k string) string {
	var s string
	if raw, ok := p[k]; ok {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

func (p oPayload) body(k string) oBody {
	b := oBody{Text: p.str(k), Hash: p.str(k + "_hash"), Trunc: string(p[k+"_truncated"]) == "true"}
	if raw, ok := p[k+"_len"]; ok {
		b.HasLen = json.Unmarshal(raw, &b.Len) == nil
	}
	return b
}

func (b oBody) empty() bool { return b == oBody{} }

// oCall is one spawn call as the harness logged it.
type oCall struct {
	id, caller, childType string
	prompt                oBody
	pre                   int // log index of its tool.pre
	ts                    time.Time
	child                 string // the agent the harness named for it, "" if none
	results               []int  // tool.post (not async_launched) and task_notification indexes
	launch                int    // async_launched tool.post index, or -1
	fail                  int    // tool.fail index, or -1
}

type oLog struct {
	name      string
	ev        []event.Event
	derived   []bool
	at        map[string]int    // event id → index
	from      map[int][]int     // trigger index → derived event indexes
	calls     map[string]*oCall // by call_id
	callIDs   []string          // in tool.pre order
	namedBy   map[string]string // agent → the call whose harness result named it
	spawns    map[string][]int  // agent → agent.spawn indexes
	stops     map[string][]int  // agent → agent.stop indexes
	want      treeFile
	agentList []string // sub-agents with an agent.spawn, sorted
}

func isSpawnToolPayload(p oPayload) bool {
	tool := p.str("tool")
	return tool == "Agent" || tool == "Task" || p.str("child_type") != ""
}

func isReportKind(k event.Kind) bool {
	return k == event.KindMsgReport || k == event.KindMsgError
}

// loadOracleLogs reads every correlation golden named by a tree file.
func loadOracleLogs(t *testing.T) []*oLog {
	t.Helper()
	trees, err := filepath.Glob(filepath.Join(correlateDir, "*.tree.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(trees) < 7 {
		t.Fatalf("found %d trees in %s, want 7", len(trees), correlateDir)
	}
	var out []*oLog
	for _, tp := range trees {
		name := strings.TrimSuffix(filepath.Base(tp), ".tree.json")
		l := &oLog{
			name: name, at: map[string]int{}, from: map[int][]int{}, calls: map[string]*oCall{},
			namedBy: map[string]string{}, spawns: map[string][]int{}, stops: map[string][]int{},
		}
		raw, err := os.ReadFile(tp)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &l.want); err != nil {
			t.Fatalf("%s: %v", tp, err)
		}
		l.ev = readLog(t, filepath.Join(sessionsDir, name+".events.jsonl"))
		l.derived = make([]bool, len(l.ev))
		for i, e := range l.ev {
			l.at[e.ID] = i
			if strings.HasPrefix(e.RawRef, DerivedRefPrefix) {
				l.derived[i] = true
				j, ok := l.at[strings.TrimPrefix(e.RawRef, DerivedRefPrefix)]
				if !ok || l.derived[j] {
					t.Fatalf("%s: event %d (%s) derived from %q, not an earlier harness event", name, i, e.Kind, e.RawRef)
				}
				l.from[j] = append(l.from[j], i)
				continue
			}
			p := oPayloadOf(t, e)
			switch e.Kind {
			case event.KindToolPre:
				if id := p.str("call_id"); id != "" && isSpawnToolPayload(p) {
					if l.calls[id] != nil {
						t.Fatalf("%s: spawn call %s made twice", name, id)
					}
					l.calls[id] = &oCall{id: id, caller: e.Agent.ID, childType: p.str("child_type"),
						prompt: p.body("prompt"), pre: i, ts: e.TS, launch: -1, fail: -1}
					l.callIDs = append(l.callIDs, id)
				}
			case event.KindToolPost:
				if c := l.calls[p.str("call_id")]; c != nil && isSpawnToolPayload(p) {
					l.link(t, c, p.str("child_id"))
					if p.str("status") == statusAsyncLaunched {
						c.launch = i
					} else {
						c.results = append(c.results, i)
					}
				}
			case event.KindToolFail:
				if c := l.calls[p.str("call_id")]; c != nil && isSpawnToolPayload(p) {
					c.fail = i
				}
			case event.KindNote:
				if p.str("type") == "task_notification" {
					c := l.calls[p.str("call_id")]
					if c == nil {
						t.Fatalf("%s: task notification for unknown call %q", name, p.str("call_id"))
					}
					l.link(t, c, p.str("child_id"))
					c.results = append(c.results, i)
				}
			case event.KindAgentSpawn:
				l.spawns[e.Agent.ID] = append(l.spawns[e.Agent.ID], i)
			case event.KindAgentStop:
				l.stops[e.Agent.ID] = append(l.stops[e.Agent.ID], i)
			}
		}
		for a := range l.spawns {
			l.agentList = append(l.agentList, a)
		}
		sort.Strings(l.agentList)
		out = append(out, l)
	}
	return out
}

// link records the harness's own call → agent link.
func (l *oLog) link(t *testing.T, c *oCall, child string) {
	t.Helper()
	if child == "" {
		return
	}
	if c.child != "" && c.child != child {
		t.Fatalf("%s: call %s names agents %s and %s", l.name, c.id, c.child, child)
	}
	if prev := l.namedBy[child]; prev != "" && prev != c.id {
		t.Fatalf("%s: agent %s named by calls %s and %s", l.name, child, prev, c.id)
	}
	c.child = child
	l.namedBy[child] = c.id
}

// truth is the parent the harness ids give agent: the caller of the call
// whose result named it, or "" when no result named it.
func (l *oLog) truth(agent string) string {
	if c := l.calls[l.namedBy[agent]]; c != nil {
		return c.caller
	}
	return ""
}

// lastStop is the content of agent's last agent.stop before index i.
func (l *oLog) lastStop(t *testing.T, agent string, i int) oBody {
	var b oBody
	for _, s := range l.stops[agent] {
		if s < i {
			b = oPayloadOf(t, l.ev[s]).body("text")
		}
	}
	return b
}

// TestFR31GoldenLinksFollowHarnessIDs: in every correlation golden each
// sub-agent's final link (the projection's latest non-empty parent_id and
// parent_source) is the caller of the spawn call whose result named it,
// with parent_source "explicit" (FR-31, "Link provenance"); an agent no
// result named is never "explicit", and "unknown" only under main. The
// committed tree file must give the same links.
func TestFR31GoldenLinksFollowHarnessIDs(t *testing.T) {
	for _, l := range loadOracleLogs(t) {
		t.Run(l.name, func(t *testing.T) {
			links := tree(l.ev)
			if got := links[event.MainAgentID]; got != [2]string{} {
				t.Errorf("FR-31: main has a parent link %v", got)
			}
			if len(l.want.Agents) != len(l.agentList) {
				t.Errorf("FR-31: tree file lists %d agents, the log starts %d", len(l.want.Agents), len(l.agentList))
			}
			for _, a := range l.agentList {
				got := links[a]
				if p := l.truth(a); p != "" {
					if got != [2]string{p, event.ParentExplicit} {
						t.Errorf("FR-31: %s ends linked to %s (%s); its spawn call %s was made by %s, so want %s (explicit)",
							a, got[0], got[1], l.namedBy[a], p, p)
					}
				} else {
					switch {
					case got[0] == "" || got[1] == "":
						t.Errorf("FR-31: %s has no parent link (%v)", a, got)
					case got[1] == event.ParentExplicit:
						t.Errorf("FR-31: %s is explicit, but no harness id names it", a)
					case got[1] == event.ParentUnknown && got[0] != event.MainAgentID:
						t.Errorf("FR-31: %s is unknown under %s, want main", a, got[0])
					}
				}
				if w, ok := l.want.Agents[a]; !ok || got != [2]string{w.Parent, w.Source} {
					t.Errorf("FR-31: tree file has %s as %+v, the log gives %v", a, w, got)
				}
			}
		})
	}
}

// TestFR31GoldenSpawnCallsEndOnce: every spawn call in the goldens ends in
// one way. A harness result names its agent (one agent per call, one call
// per agent: "each spawn call is matched exactly once"), the call fails
// (tool.fail), or no agent takes it and the first event more than 60 s
// after the call records it in one spawn_unmatched note from the caller
// ("Stale intent expiry", FR-31, R2). A call with a result or a failure is
// never reported unmatched.
func TestFR31GoldenSpawnCallsEndOnce(t *testing.T) {
	for _, l := range loadOracleLogs(t) {
		t.Run(l.name, func(t *testing.T) {
			notes := map[string][]int{}
			briefed := map[string]bool{}
			for i, e := range l.ev {
				if !l.derived[i] {
					continue
				}
				p := oPayloadOf(t, e)
				switch {
				case e.Kind == event.KindNote:
					if p.str("type") != NoteSpawnUnmatched {
						t.Errorf("R2: derived note of type %q", p.str("type"))
					}
					notes[p.str("call_id")] = append(notes[p.str("call_id")], i)
				case isBriefKind(e.Kind):
					briefed[p.str("call_id")] = true
				}
			}
			for id := range notes {
				if l.calls[id] == nil {
					t.Errorf("R2: spawn_unmatched note for unknown call %q", id)
				}
			}
			for _, id := range l.callIDs {
				c := l.calls[id]
				n := notes[id]
				if c.child != "" || c.fail >= 0 {
					if len(n) != 0 {
						t.Errorf("R2: call %s has a result or failed, but is reported unmatched", id)
					}
					if c.child != "" && c.fail >= 0 {
						t.Errorf("FR-31: call %s both names agent %s and fails", id, c.child)
					}
					continue
				}
				if briefed[id] {
					continue // taken by type order and never returned: not unmatched
				}
				first := -1
				for j := c.pre + 1; j < len(l.ev); j++ {
					if !l.derived[j] && l.ev[j].TS.Sub(c.ts) > IntentTTL {
						first = j
						break
					}
				}
				if first < 0 {
					if len(n) != 0 {
						t.Errorf("R2: call %s reported unmatched before 60 s passed", id)
					}
					continue
				}
				if len(n) != 1 {
					t.Errorf("FR-31: call %s never taken: %d spawn_unmatched notes, want 1", id, len(n))
					continue
				}
				note := l.ev[n[0]]
				if trig := l.at[strings.TrimPrefix(note.RawRef, DerivedRefPrefix)]; trig != first {
					t.Errorf("FR-31: call %s expired at event %d, want the first event more than 60 s later (%d)", id, trig, first)
				}
				if p := oPayloadOf(t, note); note.Agent.ID != c.caller || p.str("child_type") != c.childType {
					t.Errorf("FR-31: spawn_unmatched note %s on %s, want the caller %s and child_type %q", note.Payload, note.Agent.ID, c.caller, c.childType)
				}
			}
		})
	}
}

// TestFR40GoldenMessages checks every derived message in the correlation
// goldens against the harness events it came from (FR-40):
//
//   - derived events directly follow the event that caused them (raw_ref
//     event:<id>) and carry its ts, session, and harness;
//   - a foreground result derives exactly one msg.report (msg.error for a
//     failed status) from the agent it names to the caller, with the call's
//     call_id and the agent's last agent.stop text, which is the tool
//     result's text; its envelope is that agent, linked explicitly to the
//     caller;
//   - a background call's immediate result (async_launched) derives no
//     report; its task_notification derives exactly one, with the
//     notification's text ("Background report");
//   - a failed spawn call derives exactly one msg.error to the caller with
//     the error ("Spawn failure");
//   - a brief-class message is about its recipient and carries its call's
//     caller and prompt; only a resume may name no call;
//   - every agent linked at its first agent.spawn (inferred or explicit:
//     on these 2.1.332 shapes a link there always comes from a matched
//     spawn call) gets one brief-class message from that start, an agent
//     linked "unknown" none, and a brief precedes its first report ("Brief
//     then report"). An adapter-supplied parent with no call (OTel, v0.2)
//     would need this rule refined.
func TestFR40GoldenMessages(t *testing.T) {
	for _, l := range loadOracleLogs(t) {
		t.Run(l.name, func(t *testing.T) {
			for j, ds := range l.from {
				for n, i := range ds {
					d, e := l.ev[i], l.ev[j]
					if i != j+1+n {
						t.Errorf("FR-40: derived event %d (%s) does not directly follow its trigger %d", i, d.Kind, j)
					}
					if !d.TS.Equal(e.TS) || d.SessionID != e.SessionID || d.Harness != e.Harness || d.HarnessVersion != e.HarnessVersion {
						t.Errorf("FR-40: derived event %d envelope differs from its trigger %d", i, j)
					}
				}
			}
			reportsOf := func(j int) []int {
				var out []int
				for _, i := range l.from[j] {
					if isReportKind(l.ev[i].Kind) {
						out = append(out, i)
					}
				}
				return out
			}
			for _, id := range l.callIDs {
				c := l.calls[id]
				for _, r := range c.results {
					rs := reportsOf(r)
					if len(rs) != 1 {
						t.Errorf("FR-40: result %d of call %s derives %d report messages, want 1", r, id, len(rs))
						continue
					}
					e, m := l.ev[r], l.ev[rs[0]]
					p, mp := oPayloadOf(t, e), oPayloadOf(t, m)
					want := event.KindMsgReport
					if errorStatuses[p.str("status")] {
						want = event.KindMsgError
					}
					var body oBody
					if e.Kind == event.KindNote {
						body = p.body("text")
					} else {
						body = l.lastStop(t, c.child, r)
						if body.Text != "" {
							enc, _ := json.Marshal(body.Text)
							if !bytes.Contains(p["output"], enc) {
								t.Errorf("FR-40: report of call %s (%q) is not the tool result's text", id, body.Text)
							}
						}
					}
					if m.Kind != want || mp.str("from") != c.child || mp.str("to") != c.caller || mp.str("call_id") != id {
						t.Errorf("FR-40: result of call %s gave %s %s, want %s from %s to %s", id, m.Kind, m.Payload, want, c.child, c.caller)
					}
					if got := mp.body("text"); got != body {
						t.Errorf("FR-40: report of call %s carries %+v, want %+v", id, got, body)
					}
					if m.Agent.ID != c.child || m.Agent.ParentID != c.caller || m.Agent.ParentSource != event.ParentExplicit {
						t.Errorf("FR-40: report of call %s has envelope agent %+v, want %s linked explicitly to %s", id, m.Agent, c.child, c.caller)
					}
				}
				if c.launch >= 0 && len(reportsOf(c.launch)) != 0 {
					t.Errorf("FR-40: background call %s reported on its immediate async_launched result", id)
				}
				if c.fail >= 0 {
					rs := reportsOf(c.fail)
					if len(rs) != 1 || l.ev[rs[0]].Kind != event.KindMsgError {
						t.Errorf("FR-40: failed call %s derives %d messages, want one msg.error", id, len(rs))
						continue
					}
					m := l.ev[rs[0]]
					mp := oPayloadOf(t, m)
					if mp.str("to") != c.caller || mp.str("call_id") != id || mp.body("text") != oPayloadOf(t, l.ev[c.fail]).body("error") {
						t.Errorf("FR-40: msg.error %s for failed call %s, want to %s with its error", m.Payload, id, c.caller)
					}
					if from := mp.str("from"); (from == "" && m.Agent.ID != c.caller) || (from != "" && m.Agent.ID != from) {
						t.Errorf("FR-40: msg.error for call %s from %q on agent %s", id, from, m.Agent.ID)
					}
				}
			}
			firstBrief, firstReport := map[string]int{}, map[string]int{}
			for i, m := range l.ev {
				if !l.derived[i] {
					continue
				}
				mp := oPayloadOf(t, m)
				if isReportKind(m.Kind) {
					if from := mp.str("from"); from != "" {
						if _, ok := firstReport[from]; !ok {
							firstReport[from] = i
						}
					}
					continue
				}
				if !isBriefKind(m.Kind) {
					continue
				}
				to, from, id := mp.str("to"), mp.str("from"), mp.str("call_id")
				if _, ok := firstBrief[to]; !ok {
					firstBrief[to] = i
				}
				if to != m.Agent.ID || from == "" {
					t.Errorf("FR-40: %s from %q to %q on agent %s", m.Kind, from, to, m.Agent.ID)
				}
				if id == "" {
					if m.Kind != event.KindMsgResume || !mp.body("text").empty() {
						t.Errorf("FR-40: %s with no call: %s", m.Kind, m.Payload)
					}
					continue
				}
				c := l.calls[id]
				if c == nil {
					t.Errorf("FR-40: %s names unknown call %s", m.Kind, id)
					continue
				}
				if from != c.caller || mp.body("text") != c.prompt {
					t.Errorf("FR-40: %s of call %s is from %s with %+v, want from %s with the call's prompt %+v", m.Kind, id, from, mp.body("text"), c.caller, c.prompt)
				}
				trig := l.ev[l.at[strings.TrimPrefix(m.RawRef, DerivedRefPrefix)]]
				tp := oPayloadOf(t, trig)
				spawnOfTo := trig.Kind == event.KindAgentSpawn && trig.Agent.ID == to
				linkOfTo := trig.Kind != event.KindAgentSpawn && tp.str("child_id") == to && tp.str("call_id") == id
				if !spawnOfTo && !linkOfTo {
					t.Errorf("FR-40: %s to %s comes from %s, not from its start or a result naming it", m.Kind, to, trig.Kind)
				}
			}
			for _, a := range l.agentList {
				s0 := l.spawns[a][0]
				n := 0
				for _, i := range l.from[s0] {
					if isBriefKind(l.ev[i].Kind) && l.ev[i].Agent.ID == a {
						n++
					}
				}
				if unknown := l.ev[s0].Agent.ParentSource == event.ParentUnknown; (unknown && n != 0) || (!unknown && n != 1) {
					t.Errorf("FR-40: %s's first start (parent_source %s) derives %d briefs", a, l.ev[s0].Agent.ParentSource, n)
				}
				if r, ok := firstReport[a]; ok {
					if b, ok := firstBrief[a]; !ok || b > r {
						t.Errorf("FR-40: %s reports at event %d before any brief to it", a, r)
					}
				}
			}
			if l.name == "fanout-6" {
				// "Six-way parallel fan-out": each spawn call is matched
				// exactly once: one brief and one report per call and per
				// agent.
				perCall, perAgent := map[string][2]int{}, map[string][2]int{}
				for i, m := range l.ev {
					if !l.derived[i] {
						continue
					}
					mp := oPayloadOf(t, m)
					k := 0
					if isReportKind(m.Kind) {
						k = 1
					} else if !isBriefKind(m.Kind) {
						continue
					}
					pc, pa := perCall[mp.str("call_id")], perAgent[m.Agent.ID]
					pc[k]++
					pa[k]++
					perCall[mp.str("call_id")], perAgent[m.Agent.ID] = pc, pa
				}
				if len(perCall) != 6 || len(perAgent) != 6 {
					t.Errorf("FR-31: six-way fan-out messages name %d calls and %d agents, want 6 and 6", len(perCall), len(perAgent))
				}
				for k, v := range perCall {
					if v != [2]int{1, 1} {
						t.Errorf("FR-31: call %s has %d briefs and %d reports, want 1 and 1", k, v[0], v[1])
					}
				}
				for k, v := range perAgent {
					if v != [2]int{1, 1} {
						t.Errorf("FR-31: agent %s has %d briefs and %d reports, want 1 and 1", k, v[0], v[1])
					}
				}
			}
		})
	}
}

// sharesRun80 is the oracle's own overlap check: some run of
// RelayMinOverlap code points of report also appears in brief.
func sharesRun80(brief, report string) bool {
	r := []rune(report)
	for i := 0; i+RelayMinOverlap <= len(r); i++ {
		if strings.Contains(brief, string(r[i:i+RelayMinOverlap])) {
			return true
		}
	}
	return false
}

// TestFR41GoldenClassification recomputes the kind of every brief-class
// message in the correlation goldens from the spec, in ARCHITECTURE §7.2's
// order (FR-41):
//
//   - msg.relay via A: from main, at most 30 s after a msg.report from
//     another agent A to main (by the spawn call's time), sharing a run of
//     at least 80 code points with it (captured text only);
//   - msg.resume: caused by a start of an agent that was started and
//     stopped before;
//   - msg.followup: an earlier run of the recipient's run group (parent,
//     type, change at the time) has reported;
//   - msg.brief otherwise.
//
// Every resumed start derives exactly one such message.
func TestFR41GoldenClassification(t *testing.T) {
	counts := map[event.Kind]int{}
	for _, l := range loadOracleLogs(t) {
		t.Run(l.name, func(t *testing.T) {
			type key struct{ parent, typ, change string }
			type rep struct {
				from, text string
				ts         time.Time
			}
			reported := map[key]bool{}
			var toMain []rep
			for i, m := range l.ev {
				if !l.derived[i] {
					continue
				}
				mp := oPayloadOf(t, m)
				k := key{m.Agent.ParentID, m.Agent.Type, m.ChangeID}
				if m.Kind == event.KindMsgReport {
					reported[k] = true
					if mp.str("to") == event.MainAgentID && mp.str("from") != "" && mp.str("text") != "" {
						toMain = append(toMain, rep{mp.str("from"), mp.str("text"), m.TS})
					}
					continue
				}
				if !isBriefKind(m.Kind) {
					continue
				}
				to, via := mp.str("to"), ""
				if c := l.calls[mp.str("call_id")]; c != nil && mp.str("from") == event.MainAgentID && c.prompt.Text != "" &&
					utf8.RuneCountInString(c.prompt.Text) >= RelayMinOverlap {
					for n := len(toMain) - 1; n >= 0; n-- {
						r := toMain[n]
						if r.from == to || r.ts.After(c.ts) || c.ts.Sub(r.ts) > RelayWindow {
							continue
						}
						if sharesRun80(c.prompt.Text, r.text) {
							via = r.from
							break
						}
					}
				}
				resumed := false
				trig := l.at[strings.TrimPrefix(m.RawRef, DerivedRefPrefix)]
				if l.ev[trig].Kind == event.KindAgentSpawn && l.ev[trig].Agent.ID == to {
					prev := -1
					for _, s := range l.spawns[to] {
						if s < trig {
							prev = s
						}
					}
					for _, s := range l.stops[to] {
						if prev >= 0 && s > prev && s < trig {
							resumed = true
						}
					}
				}
				want := event.KindMsgBrief
				switch {
				case via != "":
					want = event.KindMsgRelay
				case resumed:
					want = event.KindMsgResume
				case reported[k]:
					want = event.KindMsgFollowup
				}
				if m.Kind != want || mp.str("via") != via {
					t.Errorf("FR-41: message %d to %s is %s via %q, want %s via %q", i, to, m.Kind, mp.str("via"), want, via)
				}
				counts[m.Kind]++
			}
			for a, ss := range l.spawns {
				for n, s := range ss[1:] {
					stopped := false
					for _, x := range l.stops[a] {
						if x > ss[n] && x < s {
							stopped = true
						}
					}
					briefs := 0
					for _, i := range l.from[s] {
						if isBriefKind(l.ev[i].Kind) {
							briefs++
						}
					}
					if (stopped && briefs != 1) || (!stopped && briefs != 0) {
						t.Errorf("FR-41: start %d of %s (stopped before: %v) derives %d briefs", s, a, stopped, briefs)
					}
				}
			}
		})
	}
	// The goldens hold every class at least once.
	for _, k := range []event.Kind{event.KindMsgBrief, event.KindMsgRelay, event.KindMsgFollowup, event.KindMsgResume} {
		if counts[k] == 0 {
			t.Errorf("FR-41: no %s in the correlation goldens", k)
		}
	}
}

// TestR2GoldenSpawnCounts recomputes the R2 measures each tree file records
// from its log: spawn_links (sub-agents started), spawn_links_correct (first
// agent.spawn already linked to the parent the harness ids give, main for an
// agent no result names), and spawn_briefs_correct (the brief its first
// agent.spawn derives names the call whose result named the agent).
func TestR2GoldenSpawnCounts(t *testing.T) {
	var links, right, briefs int
	for _, l := range loadOracleLogs(t) {
		t.Run(l.name, func(t *testing.T) {
			var n, r, b int
			for _, a := range l.agentList {
				n++
				s0 := l.spawns[a][0]
				want := l.truth(a)
				if want == "" {
					want = event.MainAgentID
				}
				if l.ev[s0].Agent.ParentID == want {
					r++
				}
				for _, i := range l.from[s0] {
					if id := l.namedBy[a]; id != "" && isBriefKind(l.ev[i].Kind) && oPayloadOf(t, l.ev[i]).str("call_id") == id {
						b++
					}
				}
			}
			if n != l.want.SpawnLinks || r != l.want.SpawnLinksCorrect || b != l.want.SpawnBriefsCorrect {
				t.Errorf("R2: log gives %d/%d links right and %d briefs paired at agent.spawn; tree file says %d/%d and %d",
					r, n, b, l.want.SpawnLinksCorrect, l.want.SpawnLinks, l.want.SpawnBriefsCorrect)
			}
			links, right, briefs = links+n, right+r, briefs+b
		})
	}
	t.Logf("R2 over the correlation goldens: %d/%d parents right and %d/%d briefs paired at agent.spawn", right, links, briefs, links)
}
