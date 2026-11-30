package stage

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/santekno/specwave/internal/event"
)

// Sources of an inferred stage event (payload "source"). Reconciliation
// output is the third source, "cli", written by add-openspec-reconciler as
// change.sync; the projector ranks cli above these two.
const (
	SourceSkill = "skill"
	SourceBash  = "bash"
)

// NoteUnmappedSkill is the note payload type recorded once per session and
// skill name for an `openspec-*` skill the detector cannot map to a stage.
const NoteUnmappedSkill = "unmapped_skill"

// Bounds that keep a long or hostile session from growing the detector.
const (
	maxSessions     = 512
	maxSeenCalls    = 512
	maxPendingCalls = 64
	maxNamedSkills  = 64
	maxKnownChanges = 256
	maxLastStages   = 256
	maxInvocations  = 16
	maxDiscoveries  = 4
)

// Options configures a Detector. The zero value is usable.
type Options struct {
	// NewID returns event ids. nil means event.NewID. The pipeline passes
	// the generator that assigns ids to ingested events, so a derived event
	// sorts after the event that caused it.
	NewID func() string
	// ReadDir lists a directory for skill discovery. nil means os.ReadDir.
	// Discovery calls nothing else, so it cannot open a SKILL.md.
	ReadDir ReadDirFunc
	// Home is the user's home directory, whose .agents/skills and
	// .claude/skills are searched. "" means os.UserHomeDir; if that fails
	// only the project's skill directories are searched.
	Home string
	// ProjectDirs are the spellings of the directory the server serves (its
	// working directory, and the same path with symlinks resolved). A
	// session's cwd is searched for skills only when it is one of them,
	// inside one, or inside Home: the cwd arrives in a hook payload that
	// needs no token, so it must not choose which directories the server
	// opens. Empty means no project directory: only the home roots are
	// searched. Resolve symlinks before calling: the detector does no file
	// system call but listing skill directories.
	ProjectDirs []string
	// Secret reports whether a string is one the secret redactor would mask
	// (internal/api passes the redactor's own test). The change id of a
	// derived event comes from skill arguments or command text and the
	// redactor never masks envelope fields, so an id for which Secret is
	// true is treated as no change at all: it is not learned, entered,
	// requested, or written to the log (SEC-06). nil means nothing is
	// secret; Detector.SetSecret sets it after New.
	Secret func(string) bool
}

// Detector turns skill invocations and `openspec` Bash commands into
// stage.enter and stage.exit events (priorities 2 and 3, ARCHITECTURE §7.1)
// and asks the reconciler to confirm them. It reads only events, never raw
// hook payloads, and imports nothing but internal/event (ARCHITECTURE §4).
//
// Observe is the pipeline hook: call it, in the session's pipeline
// goroutine, with each event after it has its id and before it is appended,
// and append the events it returns right after that event. It does no I/O
// and does not block; skill discovery runs in its own goroutine. A Detector
// is safe for concurrent use.
type Detector struct {
	newID   func() string
	readDir ReadDirFunc
	home    string
	project []string
	reqs    *Requests
	secret  func(string) bool // guarded by mu

	sem chan struct{}
	wg  sync.WaitGroup

	mu       sync.Mutex
	sessions map[string]*session
	tick     uint64
}

// New returns a Detector.
func New(opts Options) *Detector {
	d := &Detector{
		newID:    opts.NewID,
		readDir:  opts.ReadDir,
		home:     opts.Home,
		project:  opts.ProjectDirs,
		secret:   opts.Secret,
		reqs:     newRequests(),
		sem:      make(chan struct{}, maxDiscoveries),
		sessions: map[string]*session{},
	}
	if d.newID == nil {
		d.newID = event.NewID
	}
	if d.readDir == nil {
		d.readDir = osReadDir
	}
	if d.home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			d.home = h
		}
	}
	return d
}

// SetSecret replaces Options.Secret. internal/api calls it with the
// redactor's test when it takes a detector, so a detector built without one
// still cannot write a secret as a change id. Safe for concurrent use.
func (d *Detector) SetSecret(f func(string) bool) {
	d.mu.Lock()
	d.secret = f
	d.mu.Unlock()
}

// cleanChange returns "" for a change id that Secret flags, else the id. A
// panicking predicate counts as a flag. The caller holds d.mu.
func (d *Detector) cleanChange(id string) (out string) {
	if id == "" || d.secret == nil {
		return id
	}
	defer func() {
		if recover() != nil {
			out = ""
		}
	}()
	if d.secret(id) {
		return ""
	}
	return id
}

// Requests returns the coalesced reconcile requests. The wiring reads it in
// a goroutine: on each Ready, Take the requests and hand them to the
// OpenSpec reconciler.
func (d *Detector) Requests() *Requests { return d.reqs }

// Wait blocks until every discovery started so far has finished. It is for
// tests and shutdown.
func (d *Detector) Wait() { d.wg.Wait() }

// session is the detector's memory of one session.
type session struct {
	table atomic.Pointer[table]
	used  uint64

	seenCalls map[string]struct{}
	seenOrder []string
	pending   map[string][]string // call_id -> change ids of in-flight archives
	noted     map[string]struct{} // unmapped skills already noted
	known     map[string]struct{} // change ids named by the CLI or a command
	lastStage map[string]string   // change id -> stage of the last signal
}

func newSession() *session {
	s := &session{
		seenCalls: map[string]struct{}{},
		pending:   map[string][]string{},
		noted:     map[string]struct{}{},
		known:     map[string]struct{}{},
		lastStage: map[string]string{},
	}
	t := fallbackTable
	s.table.Store(&t)
	return s
}

// session returns the state for id, creating it and evicting the least
// recently used one when the detector is full. d.mu must be held.
func (d *Detector) session(id string) *session {
	d.tick++
	if s, ok := d.sessions[id]; ok {
		s.used = d.tick
		return s
	}
	if len(d.sessions) >= maxSessions {
		oldest, oldestUsed := "", uint64(0)
		for k, s := range d.sessions {
			if oldest == "" || s.used < oldestUsed {
				oldest, oldestUsed = k, s.used
			}
		}
		delete(d.sessions, oldest)
	}
	s := newSession()
	s.used = d.tick
	d.sessions[id] = s
	return s
}

// view is the part of an event payload the detector reads. Keys are the
// harness-neutral ones of ARCHITECTURE §5; a member of the wrong type is
// left zero.
type view struct {
	Type        string          `json:"type"`
	Skill       string          `json:"skill"`
	Args        string          `json:"args"`
	Tool        string          `json:"tool"`
	CallID      string          `json:"call_id"`
	Command     string          `json:"command"`
	Summary     string          `json:"summary"`
	Cwd         string          `json:"cwd"`
	Interrupted bool            `json:"interrupted"`
	Input       json.RawMessage `json:"input"`
	Output      json.RawMessage `json:"output"`
}

// toolInput is the tool's own input object, as the adapter keeps it with
// capture on.
type toolInput struct {
	Command string `json:"command"`
	Skill   string `json:"skill"`
	Args    string `json:"args"`
}

func decode(ev event.Event) (v view) {
	if len(ev.Payload) > 0 {
		_ = json.Unmarshal(ev.Payload, &v) // a wrong-typed member stays zero
	}
	return v
}

func (v view) input() (in toolInput) {
	if len(v.Input) > 0 {
		_ = json.Unmarshal(v.Input, &in)
	}
	return in
}

// command returns the shell command of a Bash tool event: the tool input's
// command (capture on), else a neutral `command` key, else the summary,
// which is the command's first line. With capture off the payload holds
// only hashes and lengths and the summary is the tool name, so no command is
// available and no Bash signal can be detected (the reconciler's poll
// covers it).
func (v view) command() string {
	if c := v.input().Command; c != "" {
		return c
	}
	if v.Command != "" {
		return v.Command
	}
	return v.Summary
}

// succeeded reports whether a tool.post is a finished call: Claude Code
// sends a failing Bash call as tool.fail, so a tool.post counts unless the
// call was interrupted.
func (v view) succeeded() bool {
	if v.Interrupted {
		return false
	}
	if len(v.Output) > 0 {
		var o struct {
			Interrupted bool `json:"interrupted"`
		}
		_ = json.Unmarshal(v.Output, &o)
		return !o.Interrupted
	}
	return true
}

// Observe feeds one pipeline event to the detector and returns the events it
// derives, to be appended after ev in order. It never panics out: a failure
// returns nothing.
func (d *Detector) Observe(ev event.Event) (out []event.Event) {
	defer func() {
		if recover() != nil {
			out = nil
		}
	}()
	return validOnly(d.observe(ev))
}

// validOnly drops a derived event that fails event.Validate (none should,
// but a bad trigger such as an invalid agent id must not reach the log).
func validOnly(evs []event.Event) []event.Event {
	kept := evs[:0]
	for _, e := range evs {
		if e.Validate() == nil {
			kept = append(kept, e)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

func (d *Detector) observe(ev event.Event) []event.Event {
	if ev.SessionID == "" {
		return nil
	}
	switch ev.Kind {
	case event.KindSessionStart:
		d.mu.Lock()
		s := d.session(ev.SessionID)
		d.mu.Unlock()
		d.discover(s, decode(ev).Cwd)
		return nil
	case event.KindSessionEnd:
		d.mu.Lock()
		delete(d.sessions, ev.SessionID)
		d.mu.Unlock()
		return nil
	case event.KindChangeSync:
		if ev.ChangeID != "" {
			d.mu.Lock()
			d.session(ev.SessionID).learn(ev.ChangeID)
			d.mu.Unlock()
		}
		return nil
	case event.KindNote, event.KindToolPre, event.KindToolPost, event.KindToolFail:
	default:
		return nil
	}
	v := decode(ev)
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.session(ev.SessionID)
	switch ev.Kind {
	case event.KindNote:
		if v.Type == "skill" {
			return d.skill(s, ev, v.Skill, v.Args)
		}
	case event.KindToolPre:
		switch v.Tool {
		case "Skill":
			in := v.input()
			return d.skill(s, ev, in.Skill, in.Args)
		case "Bash":
			return d.bash(s, ev, v)
		}
	case event.KindToolPost:
		if v.Tool == "Bash" {
			return d.bash(s, ev, v)
		}
	case event.KindToolFail:
		if v.Tool == "Bash" && v.CallID != "" {
			delete(s.pending, v.CallID)
		}
	}
	return nil
}

// discover starts skill discovery for a session in its own goroutine. Until
// it finishes the fallback table is used; a read that hangs holds only its
// goroutine (at most maxDiscoveries run, further starts are skipped).
func (d *Detector) discover(s *session, cwd string) {
	roots := skillRoots(cwd, d.home, d.project...)
	if len(roots) == 0 {
		return
	}
	select {
	case d.sem <- struct{}{}:
	default:
		return
	}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		defer func() { <-d.sem }()
		defer func() { _ = recover() }()
		names := discoverNames(d.readDir, roots)
		t := buildTable(names)
		s.table.Store(&t)
	}()
}

func (s *session) learn(change string) {
	if len(s.known) < maxKnownChanges {
		s.known[change] = struct{}{}
	}
}

// skillChange attributes a skill's arguments to a change. Arguments are free
// text for most skills, so a token counts only when it looks like a change
// id and is either hyphenated (add-auth), already known from the CLI, or the
// sole argument of a skill that acts on one change (apply, verify, archive).
func (s *session) skillChange(args, stage string) string {
	fields := strings.Fields(args)
	if len(fields) == 0 {
		return ""
	}
	tok := strings.Trim(fields[0], "\"'`")
	if !validChange(tok) {
		return ""
	}
	if _, ok := s.known[tok]; ok || strings.Contains(tok, "-") {
		return tok
	}
	if len(fields) == 1 && (stage == event.StageApply || stage == event.StageVerify || stage == event.StageArchive) {
		return tok
	}
	return ""
}

// skill handles a skill invocation (priority 2).
func (d *Detector) skill(s *session, ev event.Event, name, args string) []event.Event {
	if name == "" {
		return nil
	}
	t := *s.table.Load()
	e, ours := t.lookup(name)
	if !ours {
		return nil
	}
	norm := normalizeSkill(name)
	shown := trimSkill(name)
	change := d.cleanChange(s.skillChange(args, e.stage))
	var out []event.Event
	switch {
	case !e.mapped:
		// The name comes from the model's Skill call: note it only when it is
		// a short identifier, and as written (lower-casing would hide an
		// upper-case secret from the redactor).
		if _, done := s.noted[norm]; !done && len(s.noted) < maxNamedSkills && event.ValidIdent(shown) {
			s.noted[norm] = struct{}{}
			out = append(out, d.note(ev, NoteUnmappedSkill, shown))
		}
	case e.stage != "":
		out = d.enter(s, ev, out, e.stage, change, SourceSkill, norm)
	}
	d.reqs.Add(ev.SessionID, change)
	return out
}

// bash handles a Bash tool event (priority 3).
func (d *Detector) bash(s *session, ev event.Event, v view) []event.Event {
	pre := ev.Kind == event.KindToolPre
	seen := false
	if v.CallID != "" {
		_, seen = s.seenCalls[v.CallID]
		if pre {
			s.markSeen(v.CallID)
		}
	}
	invs := parseCommand(v.command())
	if len(invs) > maxInvocations {
		invs = invs[:maxInvocations]
	}
	for i := range invs {
		invs[i].change = d.cleanChange(invs[i].change)
	}
	var out []event.Event
	if pre || !seen {
		for _, inv := range invs {
			if inv.change != "" {
				s.learn(inv.change)
			}
			if inv.stage != "" {
				out = d.enter(s, ev, out, inv.stage, inv.change, SourceBash, "openspec "+inv.sub)
			}
			d.reqs.Add(ev.SessionID, inv.change)
		}
	}
	var archives []string
	for _, inv := range invs {
		if inv.exitOnSuccess {
			archives = append(archives, inv.change)
		}
	}
	if pre {
		if v.CallID != "" && len(archives) > 0 && len(s.pending) < maxPendingCalls {
			s.pending[v.CallID] = archives
		}
		return out
	}
	if p, ok := s.pending[v.CallID]; ok && v.CallID != "" {
		archives = p
		delete(s.pending, v.CallID)
	}
	if v.succeeded() {
		for _, change := range archives {
			out = append(out, d.stageEvent(ev, event.KindStageExit, event.StageArchive, event.StatusDone, change, SourceBash, "openspec archive"))
			delete(s.lastStage, change)
			d.reqs.Add(ev.SessionID, change)
		}
	}
	return out
}

func (s *session) markSeen(callID string) {
	if _, ok := s.seenCalls[callID]; ok {
		return
	}
	if len(s.seenOrder) >= maxSeenCalls {
		delete(s.seenCalls, s.seenOrder[0])
		s.seenOrder = s.seenOrder[1:]
	}
	s.seenCalls[callID] = struct{}{}
	s.seenOrder = append(s.seenOrder, callID)
}

// enter appends a stage.enter for (change, stage) unless the last signal for
// that change was the same stage: a skill and the commands it runs describe
// one transition, recorded once.
func (d *Detector) enter(s *session, ev event.Event, out []event.Event, stage, change, source, signal string) []event.Event {
	if last, ok := s.lastStage[change]; ok && last == stage {
		return out
	}
	if len(s.lastStage) >= maxLastStages {
		s.lastStage = map[string]string{}
	}
	s.lastStage[change] = stage
	return append(out, d.stageEvent(ev, event.KindStageEnter, stage, event.StatusRunning, change, source, signal))
}

// stageEvent builds a derived stage event, attributed to the agent that
// caused it and stamped with its time. The payload names how it was
// inferred (source, signal) and the event that triggered it; it carries no
// command text, arguments, or prompt.
func (d *Detector) stageEvent(trigger event.Event, kind event.Kind, stage, status, change, source, signal string) event.Event {
	p, _ := json.Marshal(map[string]string{"source": source, "signal": signal, "trigger_id": trigger.ID})
	return d.derive(trigger, kind, p, change, &event.Stage{ID: stage, Status: status})
}

func (d *Detector) note(trigger event.Event, typ, skill string) event.Event {
	p, _ := json.Marshal(map[string]string{"type": typ, "skill": skill, "trigger_id": trigger.ID})
	return d.derive(trigger, event.KindNote, p, "", nil)
}

func (d *Detector) derive(trigger event.Event, kind event.Kind, payload []byte, change string, st *event.Stage) event.Event {
	return event.Event{
		V:              event.SchemaVersion,
		ID:             d.newID(),
		TS:             trigger.TS,
		Harness:        trigger.Harness,
		HarnessVersion: trigger.HarnessVersion,
		SessionID:      trigger.SessionID,
		ChangeID:       change,
		Agent:          trigger.Agent,
		Kind:           kind,
		Stage:          st,
		Payload:        payload,
	}
}
