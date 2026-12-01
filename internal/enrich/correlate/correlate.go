package correlate

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Timing and size limits (ARCHITECTURE §7.2). Every limit bounds memory: the
// correlator keeps only what it needs to link agents and classify messages.
const (
	// IntentTTL is how long a spawn call waits for its sub-agent. An older
	// unmatched call is dropped with a NoteSpawnUnmatched note (FR-31, R2).
	IntentTTL = 60 * time.Second
	// RelayWindow is how soon after a report to the orchestrator a brief
	// must be sent to count as a relay (FR-41).
	RelayWindow = 30 * time.Second
	// RelayMinOverlap is the shortest common run, in Unicode code points,
	// between a brief and a report that makes the brief a relay (FR-41).
	RelayMinOverlap = 80

	// MaxIntents caps pending spawn calls; beyond it the oldest is dropped
	// as unmatched.
	MaxIntents = 1024
	// MaxCalls caps spawn calls remembered for their report (a background
	// agent may report more than once).
	MaxCalls = 4096
	// MaxAgents caps the agents whose links are remembered.
	MaxAgents = 8192
	// MaxGroups caps the run groups remembered for follow-up detection.
	MaxGroups = 4096
	// MaxReports caps the recent reports kept for relay detection.
	MaxReports = 64
)

// NoteSpawnUnmatched is the note type for a spawn call that no sub-agent
// matched within IntentTTL (or that MaxIntents pushed out). Its payload has
// type, call_id and child_type, each when known.
const NoteSpawnUnmatched = "spawn_unmatched"

// DerivedRefPrefix starts the raw_ref of every event the correlator emits:
// "event:<id of the event that caused it>". Derived events have no harness
// record of their own.
const DerivedRefPrefix = "event:"

// Tool-call statuses (the neutral status key, ARCHITECTURE §5).
const (
	statusAsyncLaunched = "async_launched"
)

// errorStatuses are the statuses of a finished spawn call or task
// notification that make its message a msg.error instead of a msg.report.
var errorStatuses = map[string]bool{"failed": true, "killed": true, "cancelled": true}

// DefaultSpawnTools are the tool names whose tool.pre starts a sub-agent,
// used when Options.SpawnTools is empty. A tool.pre whose payload names a
// child_type is a spawn call whatever its tool.
func DefaultSpawnTools() []string { return []string{"Agent", "Task"} }

// Options configures a Correlator.
type Options struct {
	// NewID returns ids for derived events. nil means event.NewID. The
	// pipeline passes the generator it assigns ingest ids from, so derived
	// ids sort after the event that caused them.
	NewID func() string
	// SpawnTools overrides DefaultSpawnTools.
	SpawnTools []string
}

// Correlator infers sub-agent parents and derives inter-agent messages for
// one session. It is not safe for concurrent use: the session's pipeline
// goroutine owns it (ARCHITECTURE §6), so it needs no locks.
type Correlator struct {
	newID   func() string
	spawn   map[string]bool
	marks   [][]byte // byte patterns one of which a spawn call's payload holds
	intents []*call  // pending spawn calls, oldest first
	calls   *fifo[string, *call]
	agents  *fifo[string, *agentRec]
	groups  *fifo[groupKey, bool] // run group → a run of it has reported
	runs    *fifo[string, *wfRun] // workflow runs by run id (workflow.go)
	reports []report              // recent reports to the orchestrator, oldest first
	texts   textBudget            // texts held for messages not yet emitted

	out []event.Event // events derived from the current input
}

// call is one spawn tool call: a pending intent until a sub-agent is linked
// to it, then remembered for its report.
type call struct {
	id        string // call_id, "" when the harness sent none
	parent    string // the agent that made the call
	childType string
	changeID  string
	brief     content
	ts        time.Time
	child     string // linked agent id
	pending   bool   // still in Correlator.intents
	briefed   bool   // a brief-class message was emitted for it
	reported  bool   // a msg.report or msg.error was emitted for it
}

// agentRec is what the correlator knows about one sub-agent.
type agentRec struct {
	parent   string
	source   string
	typ      string
	changeID string
	group    groupKey
	call     *call // the spawn call linked to it
	spawned  bool
	stopped  bool
	stop     content // text of its last agent.stop, until a report from it
}

// groupKey is the run-grouping key (FR-32): parent, agent type, change.
type groupKey struct{ parent, typ, change string }

type report struct {
	from, text string
	ts         time.Time
}

// New returns a Correlator for one session.
func New(opts Options) *Correlator {
	id := opts.NewID
	if id == nil {
		id = event.NewID
	}
	tools := opts.SpawnTools
	if len(tools) == 0 {
		tools = DefaultSpawnTools()
	}
	spawn := make(map[string]bool, len(tools))
	marks := [][]byte{[]byte(`"child_type":`)}
	for _, t := range tools {
		spawn[t] = true
		if name, err := json.Marshal(t); err == nil {
			marks = append(marks, append([]byte(`"tool":`), name...))
		}
	}
	return &Correlator{
		newID:  id,
		spawn:  spawn,
		marks:  marks,
		calls:  newFIFO[string, *call](MaxCalls),
		agents: newFIFO[string, *agentRec](MaxAgents),
		groups: newFIFO[groupKey, bool](MaxGroups),
		runs:   newFIFO[string, *wfRun](MaxWorkflowRuns),
		texts:  textBudget{max: MaxHeldText},
	}
}

// Enrich takes one event of the session, in log order, and returns the
// events to append in its place: first e itself (an agent.spawn gains
// agent.parent_id and agent.parent_source), then any derived events (msg.*,
// and note events of type NoteSpawnUnmatched), each with a fresh id from
// Options.NewID, e's ts, session, and harness, and raw_ref
// DerivedRefPrefix + e.id. It never fails and does no I/O; time comes only
// from event ts, so replaying the same input gives the same output.
func (c *Correlator) Enrich(e event.Event) []event.Event {
	c.out = c.out[:0]
	expired := c.expire(e.TS)
	c.track(e)
	switch e.Kind {
	case event.KindToolPre:
		c.toolPre(e)
	case event.KindAgentSpawn:
		e = c.agentSpawn(e)
	case event.KindAgentStop:
		c.agentStop(e)
	case event.KindToolPost:
		c.toolPost(e)
	case event.KindToolFail:
		c.toolFail(e)
	case event.KindNote:
		c.note(e)
		c.workflowNote(e)
	case event.KindWorkflowRun:
		c.workflowRun(e)
	}
	res := make([]event.Event, 0, 1+len(c.out)+len(expired))
	res = append(res, e)
	res = append(res, c.out...)
	for _, cl := range expired {
		if n, ok := c.unmatchedNote(e, cl); ok {
			res = append(res, n)
		}
	}
	c.out = c.out[:0]
	return res
}

// expire drops pending calls older than IntentTTL at time now.
func (c *Correlator) expire(now time.Time) []*call {
	var dropped []*call
	kept := c.intents[:0]
	for _, cl := range c.intents {
		if now.Sub(cl.ts) > IntentTTL {
			c.dropIntent(cl)
			dropped = append(dropped, cl)
			continue
		}
		kept = append(kept, cl)
	}
	clear(c.intents[len(kept):])
	c.intents = kept
	return dropped
}

// track keeps the latest change of every known sub-agent, so derived
// messages carry the child's own change.
func (c *Correlator) track(e event.Event) {
	if e.ChangeID == "" {
		return
	}
	if rec, ok := c.agents.get(e.Agent.ID); ok {
		rec.changeID = e.ChangeID
	}
}

func (c *Correlator) isSpawnCall(p payload) bool {
	return c.spawn[p.str("tool")] || p.ident("child_type") != ""
}

// spawnPayload decodes a tool event's payload when it may be a spawn call,
// else returns nil. Payloads are held in compact json.Marshal form
// (ARCHITECTURE §5), so a spawn call's payload holds one of c.marks
// byte for byte; most tool events skip the decode.
func (c *Correlator) spawnPayload(raw json.RawMessage) payload {
	for _, m := range c.marks {
		if bytes.Contains(raw, m) {
			if p := readPayload(raw); c.isSpawnCall(p) {
				return p
			}
			return nil
		}
	}
	return nil
}

// toolPre records a spawn intent: who called, the child type, the brief.
func (c *Correlator) toolPre(e event.Event) {
	p := c.spawnPayload(e.Payload)
	if p == nil || e.Agent.ID == "" {
		return
	}
	cl := &call{
		id:        p.str("call_id"),
		parent:    e.Agent.ID,
		childType: p.ident("child_type"),
		changeID:  e.ChangeID,
		brief:     p.content("prompt"),
		ts:        e.TS,
		pending:   true,
	}
	if cl.id != "" {
		if old, ok := c.calls.get(cl.id); ok && old.pending {
			// A repeated call id replaces the older intent, which nothing
			// can reach any more.
			c.unpend(old)
			c.texts.release(&old.brief)
		}
		c.calls.put(cl.id, cl)
	}
	c.texts.hold(&cl.brief)
	if len(c.intents) >= MaxIntents {
		oldest := c.intents[0]
		c.dropIntent(oldest)
		c.intents[0] = nil
		c.intents = c.intents[1:]
		if n, ok := c.unmatchedNote(e, oldest); ok {
			c.out = append(c.out, n)
		}
	}
	c.intents = append(c.intents, cl)
}

// agentSpawn links the new sub-agent to a parent and emits its brief.
func (c *Correlator) agentSpawn(e event.Event) event.Event {
	id := e.Agent.ID
	if id == "" || id == event.MainAgentID {
		return e
	}
	p := readPayload(e.Payload)
	rec, known := c.agents.get(id)
	if known && rec.spawned {
		return c.respawn(e, p, rec)
	}
	if !known {
		rec = &agentRec{}
		c.agents.put(id, rec)
	}
	rec.spawned = true
	setIf(&rec.typ, e.Agent.Type)
	setIf(&rec.changeID, e.ChangeID)

	var cl *call
	switch {
	case e.Agent.ParentID != "":
		// The harness named the parent (ParentSource explicit): no
		// inference, only the parent's own call is paired for its brief.
		rec.parent, rec.source = e.Agent.ParentID, e.Agent.ParentSource
		if rec.source == "" {
			rec.source = event.ParentExplicit
		}
		cl, _ = c.match(rec.typ, p, rec.parent)
	case rec.parent != "":
		// Linked before its start by the spawn call's result (a background
		// call can return before SubagentStart arrives).
		cl = rec.call
	default:
		var source string
		cl, source = c.match(rec.typ, p, "")
		if cl == nil {
			rec.parent, rec.source = event.MainAgentID, event.ParentUnknown
			// No spawn call explains the agent: it may belong to the one
			// workflow run in flight (workflow.go).
			e = c.workflowLink(e)
		} else {
			rec.parent, rec.source = cl.parent, source
		}
	}
	if cl != nil {
		c.unpend(cl)
		cl.child = id
		rec.call = cl
	}
	rec.group = groupKey{parent: rec.parent, typ: rec.typ, change: rec.changeID}
	e.Agent.ParentID, e.Agent.ParentSource = rec.parent, rec.source
	if cl != nil && !cl.briefed {
		c.brief(e, id, rec, cl, false)
	}
	return e
}

// respawn handles a start of an agent id already started: a resume after
// a stop (msg.resume), or a repeated start, which changes nothing. Only an
// explicit call id or a prompt hash may pair a resume with a spawn call;
// type order never does, so a resume cannot take a new agent's call.
func (c *Correlator) respawn(e event.Event, p payload, rec *agentRec) event.Event {
	if e.Agent.ParentID == "" {
		e.Agent.ParentID, e.Agent.ParentSource = rec.parent, rec.source
	}
	if !rec.stopped {
		return e
	}
	rec.stopped = false
	cl := c.matchExact(p)
	if cl != nil {
		c.unpend(cl)
		cl.child = e.Agent.ID
		rec.call = cl
	}
	c.brief(e, e.Agent.ID, rec, cl, true)
	return e
}

// match picks the pending call for a new sub-agent of type typ, in order of
// preference (ARCHITECTURE §7.2):
//
//  1. the call whose call_id equals the spawn's call_id: explicit;
//  2. the oldest call whose prompt hash equals the spawn's prompt_hash and
//     whose type is typ or unset: inferred;
//  3. the oldest call of type typ: inferred;
//  4. the oldest call with no type: inferred.
//
// With parent set, only that agent's calls are candidates. nil means no
// match.
func (c *Correlator) match(typ string, p payload, parent string) (*call, string) {
	if cl := c.matchCallID(p.str("call_id"), parent); cl != nil {
		return cl, event.ParentExplicit
	}
	if h := p.str("prompt_hash"); h != "" {
		for _, cl := range c.intents {
			if cl.brief.hash == h && (cl.childType == typ || cl.childType == "") && (parent == "" || cl.parent == parent) {
				return cl, event.ParentInferred
			}
		}
	}
	for _, want := range []string{typ, ""} {
		for _, cl := range c.intents {
			if cl.childType == want && (parent == "" || cl.parent == parent) {
				return cl, event.ParentInferred
			}
		}
	}
	return nil, ""
}

// matchExact applies only rules 1 and 2 of match.
func (c *Correlator) matchExact(p payload) *call {
	if cl := c.matchCallID(p.str("call_id"), ""); cl != nil {
		return cl
	}
	if h := p.str("prompt_hash"); h != "" {
		for _, cl := range c.intents {
			if cl.brief.hash == h {
				return cl
			}
		}
	}
	return nil
}

func (c *Correlator) matchCallID(id, parent string) *call {
	if id == "" {
		return nil
	}
	for _, cl := range c.intents {
		if cl.id == id && (parent == "" || cl.parent == parent) {
			return cl
		}
	}
	return nil
}

// unpend removes cl from the pending intents.
func (c *Correlator) unpend(cl *call) {
	if !cl.pending {
		return
	}
	cl.pending = false
	for i, x := range c.intents {
		if x == cl {
			n := copy(c.intents[i:], c.intents[i+1:])
			c.intents[i+n] = nil
			c.intents = c.intents[:i+n]
			return
		}
	}
}

// dropIntent marks a pending call given up (expired or pushed out by
// MaxIntents); the caller removes it from intents. A call with no call id
// can no longer be reached, so its brief is dropped; one with an id may
// still get its result through Correlator.calls.
func (c *Correlator) dropIntent(cl *call) {
	cl.pending = false
	if cl.id == "" {
		c.texts.release(&cl.brief)
	}
}

// settle drops the brief of cl once both its brief and its report are
// emitted: nothing reads it after that.
func (c *Correlator) settle(cl *call) {
	if cl.briefed && cl.reported {
		c.texts.release(&cl.brief)
	}
}

// repend puts cl back among the pending intents in ts order (oldest first),
// unless they are full.
func (c *Correlator) repend(cl *call) {
	if cl.pending || len(c.intents) >= MaxIntents {
		return
	}
	cl.pending = true
	i := len(c.intents)
	for i > 0 && c.intents[i-1].ts.After(cl.ts) {
		i--
	}
	c.intents = append(c.intents, nil)
	copy(c.intents[i+1:], c.intents[i:])
	c.intents[i] = cl
}

// brief emits the message that carries a spawn call's prompt to its child,
// classified (FR-41): msg.relay when the orchestrator passes on ≥ 80 code
// points of a report it received within RelayWindow from another agent;
// else msg.resume when the child was started before under this id; else
// msg.followup when an earlier run of the same group (parent, type,
// change) has reported; else msg.brief. cl may be nil for a resume with no
// paired call: the message then has no text.
func (c *Correlator) brief(trigger event.Event, child string, rec *agentRec, cl *call, resumed bool) {
	kind, via := event.KindMsgBrief, ""
	from := rec.parent
	var body content
	callID := ""
	if cl != nil {
		from, body, callID = cl.parent, cl.brief, cl.id
		cl.briefed = true
		if from == event.MainAgentID {
			via = c.relaySource(cl, child)
		}
	}
	reported, _ := c.groups.get(rec.group)
	switch {
	case via != "":
		kind = event.KindMsgRelay
	case resumed:
		kind = event.KindMsgResume
	case reported:
		kind = event.KindMsgFollowup
	}
	m := map[string]any{}
	putStr(m, "from", from)
	putStr(m, "to", child)
	putStr(m, "via", via)
	putStr(m, "call_id", callID)
	body.put(m)
	c.emit(trigger, kind, c.agentOf(child, rec), rec.changeID, m)
	if cl != nil {
		c.settle(cl)
	}
}

// relaySource returns the agent whose recent report to the orchestrator the
// brief of cl quotes, or "". The newest qualifying report wins.
func (c *Correlator) relaySource(cl *call, child string) string {
	if len([]rune(cl.brief.text)) < RelayMinOverlap {
		return ""
	}
	for i := len(c.reports) - 1; i >= 0; i-- {
		r := c.reports[i]
		if r.from == child || r.ts.After(cl.ts) || cl.ts.Sub(r.ts) > RelayWindow {
			continue
		}
		if sharesRun(cl.brief.text, r.text, RelayMinOverlap) {
			return r.from
		}
	}
	return ""
}

// agentStop remembers that the agent stopped and its last text, which is
// its report when the spawn call returns.
func (c *Correlator) agentStop(e event.Event) {
	id := e.Agent.ID
	if id == "" || id == event.MainAgentID {
		return
	}
	rec, ok := c.agents.get(id)
	if !ok {
		rec = &agentRec{}
		c.agents.put(id, rec)
		setIf(&rec.typ, e.Agent.Type)
		setIf(&rec.changeID, e.ChangeID)
	}
	rec.stopped = true
	c.texts.release(&rec.stop)
	rec.stop = readPayload(e.Payload).content("text")
	c.texts.hold(&rec.stop)
}

// callFor returns the remembered spawn call id, or a call made from the end
// event itself when its tool.pre was not seen.
func (c *Correlator) callFor(e event.Event, p payload) *call {
	id := p.str("call_id")
	if id != "" {
		if cl, ok := c.calls.get(id); ok {
			return cl
		}
	}
	cl := &call{
		id:        id,
		parent:    e.Agent.ID,
		childType: p.ident("child_type"),
		changeID:  e.ChangeID,
		brief:     p.content("prompt"),
		ts:        e.TS,
	}
	c.texts.hold(&cl.brief)
	if id != "" {
		c.calls.put(id, cl)
	}
	return cl
}

// toolPost handles the spawn call's result. Its child_id is the harness's
// own link from call to agent, so the link becomes explicit. A background
// call returns at once (status async_launched): no report yet, it comes as
// a task_notification note. Any other result is the child's report
// (msg.report, or msg.error for a failed status).
func (c *Correlator) toolPost(e event.Event) {
	p := c.spawnPayload(e.Payload)
	if p == nil || e.Agent.ID == "" {
		return
	}
	cl := c.callFor(e, p)
	if child := p.ident("child_id"); child != "" {
		c.link(e, cl, child)
	}
	status := p.str("status")
	if status == statusAsyncLaunched {
		return
	}
	c.unpend(cl)
	kind := event.KindMsgReport
	if errorStatuses[status] {
		kind = event.KindMsgError
	}
	var body content
	if rec, ok := c.agents.get(cl.child); ok && cl.child != "" && rec.stopped {
		body = rec.stop
	}
	c.reportMsg(e, cl, cl.child, kind, body)
	c.calls.del(cl.id)
	if p.ident("child_id") != "" {
		c.endRun(cl.child)
	}
}

// toolFail handles a failed spawn call: msg.error from the child, if one is
// known, to the caller, carrying the error.
func (c *Correlator) toolFail(e event.Event) {
	p := c.spawnPayload(e.Payload)
	if p == nil || e.Agent.ID == "" {
		return
	}
	cl := c.callFor(e, p)
	c.unpend(cl)
	c.reportMsg(e, cl, cl.child, event.KindMsgError, p.content("error"))
	c.calls.del(cl.id)
}

// note handles the task_notification note: a background agent's result,
// never user input (ARCHITECTURE §5). Its call_id and child_id are the
// harness's own ids, so they link explicitly; the text is the report.
func (c *Correlator) note(e event.Event) {
	p := readPayload(e.Payload)
	if p.str("type") != "task_notification" {
		return
	}
	child := p.ident("child_id")
	id := p.str("call_id")
	var cl *call
	if id != "" {
		cl, _ = c.calls.get(id)
	}
	if cl == nil && child != "" {
		if rec, ok := c.agents.get(child); ok && rec.call != nil {
			cl = rec.call
		}
	}
	if cl == nil {
		parent := e.Agent.ID
		if rec, ok := c.agents.get(child); ok && child != "" && rec.parent != "" {
			parent = rec.parent
		}
		cl = &call{id: id, parent: parent, ts: e.TS}
	} else if child != "" {
		c.link(e, cl, child)
	}
	if child == "" {
		child = cl.child
	}
	kind := event.KindMsgReport
	if errorStatuses[p.str("status")] {
		kind = event.KindMsgError
	}
	c.reportMsg(e, cl, child, kind, p.content("text"))
	if p.ident("child_id") != "" {
		c.endRun(child)
	}
}

// link records that the harness tied call cl to agent child: the agent's
// parent becomes the caller, explicitly. If the child has already started
// and no brief was sent for cl, the brief is sent now.
//
// When the child had been paired with another call prev (type order picked
// the wrong one of two same-type calls), prev is unpaired. If no agent had
// taken cl, prev's own agent has not been matched yet, so prev goes back to
// the pending intents, to be briefed when that agent starts.
func (c *Correlator) link(trigger event.Event, cl *call, child string) {
	untaken := cl.pending && !cl.briefed
	c.unpend(cl)
	rec, ok := c.agents.get(child)
	if !ok {
		rec = &agentRec{}
		c.agents.put(child, rec)
	}
	if prev := rec.call; prev != nil && prev != cl && prev.child == child {
		prev.child = ""
		// A call already reported has ended: no agent can start for it,
		// so it never goes back among the pending intents.
		if untaken && !prev.reported {
			prev.briefed = false
			c.repend(prev)
		}
	}
	rec.call = cl
	rec.parent, rec.source = cl.parent, event.ParentExplicit
	setIf(&rec.typ, cl.childType)
	rec.group = groupKey{parent: rec.parent, typ: rec.typ, change: rec.changeID}
	cl.child = child
	if rec.spawned && !cl.briefed {
		c.brief(trigger, child, rec, cl, false)
	}
}

// reportMsg emits msg.report or msg.error from child (when known) to the
// caller of cl and records the report for follow-up and relay detection.
func (c *Correlator) reportMsg(trigger event.Event, cl *call, child string, kind event.Kind, body content) {
	m := map[string]any{}
	putStr(m, "from", child)
	putStr(m, "to", cl.parent)
	putStr(m, "call_id", cl.id)
	body.put(m)
	var ag event.Agent
	change := cl.changeID
	if rec, ok := c.agents.get(child); ok && child != "" {
		ag = c.agentOf(child, rec)
		change = rec.changeID
		if kind == event.KindMsgReport {
			c.groups.put(rec.group, true)
		}
	} else {
		ag = event.Agent{ID: cl.parent}
	}
	c.emit(trigger, kind, ag, change, m)
	if kind == event.KindMsgReport && cl.parent == event.MainAgentID && child != "" && body.text != "" {
		c.addReport(report{from: child, text: body.text, ts: trigger.TS})
	}
	cl.reported = true
	c.settle(cl)
}

// endRun drops the last stop text of child once the harness named it as
// the agent of a call that has now reported: the text was that report, or
// the notification's text replaced it, and nothing reads it again. A child
// paired only by inference keeps its text (within the budget), since the
// call that really started it may still report.
func (c *Correlator) endRun(child string) {
	if rec, ok := c.agents.get(child); ok && child != "" {
		c.texts.release(&rec.stop)
		rec.stop = content{}
	}
}

// addReport keeps a report for relay detection, dropping reports no pending
// or future brief can still quote.
func (c *Correlator) addReport(r report) {
	horizon := r.ts.Add(-(RelayWindow + IntentTTL))
	kept := c.reports[:0]
	for _, x := range c.reports {
		if !x.ts.Before(horizon) {
			kept = append(kept, x)
		}
	}
	clear(c.reports[len(kept):])
	c.reports = append(kept, r)
	if len(c.reports) > MaxReports {
		c.reports = append(c.reports[:0], c.reports[len(c.reports)-MaxReports:]...)
	}
}

// agentOf is the envelope agent of a message about child: the child, with
// its type and current parent link, so the projection's common step keeps
// the link (ARCHITECTURE §6).
func (c *Correlator) agentOf(child string, rec *agentRec) event.Agent {
	return event.Agent{ID: child, Type: rec.typ, ParentID: rec.parent, ParentSource: rec.source}
}

// unmatchedNote is the note for a spawn call dropped without a sub-agent.
func (c *Correlator) unmatchedNote(trigger event.Event, cl *call) (event.Event, bool) {
	m := map[string]any{"type": NoteSpawnUnmatched}
	putStr(m, "call_id", cl.id)
	putStr(m, "child_type", cl.childType)
	return c.derive(trigger, event.KindNote, event.Agent{ID: cl.parent}, cl.changeID, m)
}

func (c *Correlator) emit(trigger event.Event, kind event.Kind, ag event.Agent, change string, m map[string]any) {
	if d, ok := c.derive(trigger, kind, ag, change, m); ok {
		c.out = append(c.out, d)
	}
}

// derive builds one derived event. It is dropped (false) if it would not
// pass event.Validate, which only a corrupt input can cause.
func (c *Correlator) derive(trigger event.Event, kind event.Kind, ag event.Agent, change string, m map[string]any) (event.Event, bool) {
	data, err := json.Marshal(m)
	if err != nil {
		return event.Event{}, false
	}
	d := event.Event{
		V:              event.SchemaVersion,
		ID:             c.newID(),
		TS:             trigger.TS,
		Harness:        trigger.Harness,
		HarnessVersion: trigger.HarnessVersion,
		SessionID:      trigger.SessionID,
		ChangeID:       change,
		Agent:          ag,
		Kind:           kind,
		Payload:        data,
		RawRef:         DerivedRefPrefix + trigger.ID,
	}
	if d.Validate() != nil {
		return event.Event{}, false
	}
	return d, true
}

func setIf(dst *string, v string) {
	if v != "" {
		*dst = v
	}
}
