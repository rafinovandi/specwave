package openspec

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Defaults (TRD §7.3 `openspec.poll_seconds`, ARCHITECTURE §7.1).
const (
	DefaultPollInterval = 5 * time.Second
	// DefaultActiveWindow is how long after the last session activity the
	// timer keeps polling.
	DefaultActiveWindow = 60 * time.Second
	// vanishGrace is how many cycles a change that left the CLI's list is
	// still searched for in the archive directory before it is forgotten.
	vanishGrace = 3
)

// Availability states and reasons carried in the session's OpenSpec status
// (FR-25, FR-26). Reasons are stable words, not messages.
const (
	StateAvailable   = "available"
	StateUnavailable = "unavailable"

	ReasonCLIMissing = "cli_missing"
	ReasonNoRoot     = "no_openspec_root"
	ReasonNoCwd      = "no_cwd"
	ReasonTimeout    = "timeout"
	ReasonExit       = "exit_error"
	ReasonBadJSON    = "bad_json"
	ReasonTooLarge   = "output_too_large"
	ReasonInternal   = "internal_error"
)

// Status is the session-level OpenSpec status: whether the CLI could be read
// and the version notice. It travels in a change.sync event with no change_id
// (payload key "openspec").
type Status struct {
	State   string `json:"state"`
	Reason  string `json:"reason,omitempty"`
	Version string `json:"version,omitempty"`
	Notice  string `json:"notice,omitempty"`
}

// Sink receives every event the poller produces. It is the seam to the
// session pipeline (enrich, append, project, publish). Events are complete
// and valid (id, ts, session, harness, agent main); the pipeline may
// re-stamp the id. A Sink must not block: hand the event to a bounded queue
// and drop when it is full, as the hook handler does. It is called from the
// poller's goroutine only. It returns false when it dropped the event (a
// full queue): the poller then forgets that it sent it and sends the change
// again on its next cycle, so a drop is never permanent while the CLI view
// stays the same.
type Sink func(event.Event) bool

// Ticker is the part of time.Ticker the poller uses.
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

// Clock lets tests drive time.
type Clock interface {
	Now() time.Time
	NewTicker(d time.Duration) Ticker
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) NewTicker(d time.Duration) Ticker {
	return realTicker{time.NewTicker(d)}
}

type realTicker struct{ *time.Ticker }

func (t realTicker) C() <-chan time.Time { return t.Ticker.C }

// Options configures a Poller. Only SessionID, Harness, Cwd and Sink are
// required; every other field has a default.
type Options struct {
	SessionID string
	Harness   string
	// Cwd is the session's working directory: the CLI runs there, and it is
	// the archive root when the CLI reports none. It must be absolute.
	Cwd  string
	Sink Sink

	// PollInterval is openspec.poll_seconds (default 5 s).
	PollInterval time.Duration
	// ActiveWindow is how long the timer keeps polling after the last
	// NoteActivity (default 60 s).
	ActiveWindow time.Duration
	// Timeout bounds each CLI invocation (default 3 s).
	Timeout time.Duration

	// Secret reports whether a change name from the CLI looks like a secret
	// (the redactor's test). Such a name is skipped like an invalid one; nil
	// means no check. A panic counts as true.
	Secret func(string) bool

	Runner   Runner        // default ExecRunner{}
	Clock    Clock         // default the real clock
	ListDirs DirLister     // default lists archive directory names
	NewID    func() string // default event.NewID
	Logger   *slog.Logger  // default discards
}

// Poller reconciles one session's OpenSpec changes with the CLI. Create it
// with New, Start it when the session starts and Stop it when the session
// or the server ends. All methods are safe for concurrent use.
type Poller struct {
	o Options

	req     chan struct{} // coalesced reconcile requests
	last    atomic.Int64  // clock time of the last activity, unix nanos
	running atomic.Bool   // a cycle is in progress

	lifeMu sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}

	mu          sync.Mutex // guards what follows
	st          Status
	announced   bool // st has been emitted at least once
	versionDone bool
	version     string
	notice      string
	views       map[string]view // last emitted view per change
	missing     map[string]int  // cycles a change has been absent from the CLI
	badNames    map[string]bool // invalid change names already reported
	outbox      []outEvent      // events built under mu, sent after it is released
	listing     atomic.Bool     // an archive listing is still running
}

// outEvent is an event waiting for flush. undo runs, under p.mu, when the
// Sink reports the event dropped: it puts back the state the event would
// have recorded, so the next cycle builds the event again.
type outEvent struct {
	e    event.Event
	undo func()
}

// view is the last change.sync payload emitted for a change, kept to diff
// the next one and to build the archived event.
type view struct {
	p   syncPayload
	raw string // canonical JSON of p, the diff key
}

// New returns a Poller that is not running. It panics only on a programming
// error (no Sink).
func New(o Options) *Poller {
	if o.Sink == nil {
		panic("openspec: Options.Sink is required")
	}
	if o.PollInterval <= 0 {
		o.PollInterval = DefaultPollInterval
	}
	if o.ActiveWindow <= 0 {
		o.ActiveWindow = DefaultActiveWindow
	}
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	if o.Runner == nil {
		o.Runner = ExecRunner{}
	}
	if o.Clock == nil {
		o.Clock = realClock{}
	}
	if o.ListDirs == nil {
		o.ListDirs = listDirNames
	}
	if o.NewID == nil {
		o.NewID = event.NewID
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Poller{
		o:        o,
		req:      make(chan struct{}, 1),
		views:    map[string]view{},
		missing:  map[string]int{},
		badNames: map[string]bool{},
	}
}

// Start begins polling: one cycle at once, then one per PollInterval while
// the session is active. It returns immediately. A second Start is a no-op.
func (p *Poller) Start() {
	p.lifeMu.Lock()
	defer p.lifeMu.Unlock()
	if p.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.done = make(chan struct{})
	p.NoteActivity()
	p.RequestReconcile()
	go p.loop(ctx, p.done)
}

// Stop ends polling, kills a CLI run in flight, and waits for the poller's
// goroutine. It is safe to call twice or before Start.
func (p *Poller) Stop() {
	p.lifeMu.Lock()
	cancel, done := p.cancel, p.done
	p.cancel, p.done = nil, nil
	p.lifeMu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	<-done
}

// NoteActivity records that the session did something now. The pipeline
// calls it for every event of the session; while the last call is within
// ActiveWindow the timer keeps polling, and afterwards it stays quiet until
// the next call or reconcile request.
func (p *Poller) NoteActivity() { p.last.Store(p.o.Clock.Now().UnixNano()) }

// RequestReconcile asks for a reconciliation now, whatever the idle state.
// It never blocks; requests made while one is pending, or while a cycle runs,
// coalesce into one more cycle after it. Stage detection calls it after every
// skill or `openspec` command signal (add-stage-detection).
func (p *Poller) RequestReconcile() {
	select {
	case p.req <- struct{}{}:
	default:
	}
}

// Trigger is the seam stage detection reaches through. internal/api adapts
// the detector's request (stage.Request{SessionID, ChangeIDs}) to this call
// on the session's poller: it requests one reconciliation now, like
// RequestReconcile. changeIDs names the changes the signal was about; it is
// advisory only, because `openspec status --all --json` always reads every
// change, so the cycle is the same for any list (empty means all).
func (p *Poller) Trigger(changeIDs []string) { p.RequestReconcile() }

// Status returns the current session-level OpenSpec status.
func (p *Poller) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st
}

func (p *Poller) active() bool {
	age := p.o.Clock.Now().Sub(time.Unix(0, p.last.Load()))
	return age <= p.o.ActiveWindow
}

func (p *Poller) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	tick := p.o.Clock.NewTicker(p.o.PollInterval)
	defer tick.Stop()
	drain := func() {
		select {
		case <-tick.C():
		default:
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.req:
			p.RunOnce(ctx)
			drain()
		case <-tick.C():
			if p.active() {
				p.RunOnce(ctx)
				drain()
			}
		}
	}
}

// RunOnce runs one reconciliation cycle unless one is already running, and
// reports whether it ran. It never panics and never returns an error: every
// failure becomes the poller's Status.
func (p *Poller) RunOnce(ctx context.Context) (ran bool) {
	if !p.running.CompareAndSwap(false, true) {
		return false
	}
	defer p.running.Store(false)
	defer p.flush()
	defer func() {
		if r := recover(); r != nil {
			p.o.Logger.Debug("openspec cycle panic", "panic", r)
			p.setStatus(Status{State: StateUnavailable, Reason: ReasonInternal})
		}
	}()
	p.cycle(ctx)
	return true
}

// flush hands the events a cycle built to the Sink. It runs without p.mu, so
// a Sink may call back into the poller (Status, NoteActivity) without
// deadlocking.
func (p *Poller) flush() {
	p.mu.Lock()
	out := p.outbox
	p.outbox = nil
	p.mu.Unlock()
	for _, o := range out {
		if !p.deliver(o.e) && o.undo != nil {
			p.mu.Lock()
			o.undo()
			p.mu.Unlock()
		}
	}
}

// deliver calls the Sink, containing a panic: a faulty Sink must not take the
// server down. It reports whether the Sink accepted the event; a panic counts
// as accepted (a bug is not retried every cycle).
func (p *Poller) deliver(e event.Event) (accepted bool) {
	defer func() {
		if r := recover(); r != nil {
			p.o.Logger.Debug("openspec sink panic", "panic", r)
			accepted = true
		}
	}()
	return p.o.Sink(e)
}

func (p *Poller) cycle(ctx context.Context) {
	if p.o.Cwd == "" || !isAbs(p.o.Cwd) {
		p.setStatus(Status{State: StateUnavailable, Reason: ReasonNoCwd})
		return
	}
	if !p.checkVersion(ctx) {
		return
	}
	statusOut, err := p.run(ctx, "status", "--all", "--json")
	if err != nil {
		p.fail(ctx, err, statusOut)
		return
	}
	listOut, err := p.run(ctx, "list", "--json")
	if err != nil {
		p.fail(ctx, err, listOut)
		return
	}
	sres, err := DecodeStatus(statusOut)
	if err != nil {
		p.o.Logger.Debug("openspec status decode", "err", err)
		p.setStatus(p.unavailable(ReasonBadJSON))
		return
	}
	lres, err := DecodeList(listOut)
	if err != nil {
		p.o.Logger.Debug("openspec list decode", "err", err)
		p.setStatus(p.unavailable(ReasonBadJSON))
		return
	}
	p.mu.Lock()
	p.setStatusLocked(Status{State: StateAvailable, Version: p.version, Notice: p.notice})
	gone, root, outside := p.syncLocked(sres, lres)
	p.mu.Unlock()
	if len(gone) == 0 {
		return
	}
	// The archive listing runs without p.mu: a slow or hung directory (or
	// CLI) must not block Status or Stop.
	archived, ok := p.listArchive(ctx, root, outside)
	if !ok {
		return
	}
	p.mu.Lock()
	p.resolveGoneLocked(gone, archived)
	p.mu.Unlock()
}

// checkVersion runs `openspec --version` until it has answered once. It
// returns false when the cycle must stop because the binary is missing.
func (p *Poller) checkVersion(ctx context.Context) bool {
	p.mu.Lock()
	done := p.versionDone
	p.mu.Unlock()
	if done {
		return true
	}
	out, err := p.run(ctx, "--version")
	if errors.Is(err, ErrNotFound) {
		p.setStatus(p.unavailable(ReasonCLIMissing))
		return false
	}
	if ctx.Err() != nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.versionDone = true
	if err != nil {
		// The version is metadata. A CLI that cannot say it may still
		// answer the JSON commands; try them and show the notice.
		p.version, p.notice = "", NoticeUnparseable
		return true
	}
	p.version, p.notice = ParseVersion(string(out))
	return true
}

// run runs one CLI invocation under the per-invocation timeout.
func (p *Poller) run(ctx context.Context, args ...string) ([]byte, error) {
	rctx, cancel := context.WithTimeout(ctx, p.o.Timeout)
	defer cancel()
	return p.o.Runner.Run(rctx, p.o.Cwd, args...)
}

// fail turns a failed invocation into the poller's status. A cancelled
// parent context (Stop) records nothing.
func (p *Poller) fail(ctx context.Context, err error, out []byte) {
	if ctx.Err() != nil {
		return
	}
	reason := ReasonExit
	var ee *ExitError
	switch {
	case errors.Is(err, ErrNotFound):
		reason = ReasonCLIMissing
	case errors.Is(err, ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		reason = ReasonTimeout
	case errors.Is(err, ErrOutputTooLarge):
		reason = ReasonTooLarge
	case errors.As(err, &ee):
		if hasProblem(out, "no_openspec_root") {
			reason = ReasonNoRoot
		}
	}
	p.o.Logger.Debug("openspec cycle failed", "reason", reason)
	p.setStatus(p.unavailable(reason))
}

// hasProblem reports whether the CLI's own diagnostics (status[].code) in
// out name code.
func hasProblem(out []byte, code string) bool {
	m, err := object(out)
	if err != nil {
		return false
	}
	for _, pr := range problems(m) {
		if pr.Code == code {
			return true
		}
	}
	return false
}

func (p *Poller) unavailable(reason string) Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return Status{State: StateUnavailable, Reason: reason, Version: p.version, Notice: p.notice}
}

func (p *Poller) setStatus(s Status) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.setStatusLocked(s)
}

// setStatusLocked records s and emits it when it differs from the last
// emitted status (diff before emit), or on the first call.
func (p *Poller) setStatusLocked(s Status) {
	if p.announced && s == p.st {
		return
	}
	p.st, p.announced = s, true
	type payload struct {
		Source   string `json:"source"`
		OpenSpec Status `json:"openspec"`
	}
	b, err := json.Marshal(payload{Source: "cli", OpenSpec: s})
	if err != nil {
		return
	}
	// A dropped status is announced again by the next cycle.
	p.sendLocked(event.KindChangeSync, "", b, func() { p.announced = false })
}

// artifactPayload is one artifact of the graph in a change.sync payload.
// Names follow the CLI's own (requires, missingDeps).
type artifactPayload struct {
	ID          string   `json:"id"`
	Status      string   `json:"status"`
	Requires    []string `json:"requires,omitempty"`
	MissingDeps []string `json:"missingDeps,omitempty"`
}

// syncPayload is the payload of a per-change change.sync event.
type syncPayload struct {
	Source         string            `json:"source"`
	Schema         string            `json:"schema,omitempty"`
	CompletedTasks *int              `json:"completedTasks,omitempty"`
	TotalTasks     *int              `json:"totalTasks,omitempty"`
	Status         string            `json:"status,omitempty"` // the word `openspec list --json` gives the change
	Artifacts      []artifactPayload `json:"artifacts,omitempty"`
	Stages         map[string]string `json:"stages"`
	Archived       bool              `json:"archived"`
}

// syncLocked diffs the CLI's view against the last emitted one and emits a
// change.sync for each change that differs. It returns the changes that left
// the CLI's list (sorted) and the root to look for them under; the caller
// lists the archive for them outside the lock. outside is true when that root
// is not the session directory or an ancestor (a registered store): the
// caller then asks the CLI for the archived names instead of reading a
// directory.
func (p *Poller) syncLocked(sres StatusResult, lres ListResult) (gone []string, root string, outside bool) {
	statuses := map[string]ChangeStatus{}
	for _, c := range sres.Changes {
		statuses[c.Name] = c
	}
	counts := map[string]ListChange{}
	for _, c := range lres.Changes {
		counts[c.Name] = c
	}
	names := make([]string, 0, len(statuses)+len(counts))
	for n := range statuses {
		names = append(names, n)
	}
	for n := range counts {
		if _, dup := statuses[n]; !dup {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if len(names) > maxChanges {
		names = names[:maxChanges]
	}

	present := map[string]bool{}
	for _, n := range names {
		if !event.ValidIdent(n) || p.secret(n) {
			p.reportBadNameLocked(n)
			continue
		}
		present[n] = true
		delete(p.missing, n)
		st, hasStatus := statuses[n]
		ct, hasCounts := counts[n]
		pl := syncPayload{Source: "cli", Archived: false}
		if hasStatus {
			pl.Schema = st.Schema
			for _, a := range st.Artifacts {
				pl.Artifacts = append(pl.Artifacts, artifactPayload{ID: a.ID, Status: a.Status, Requires: a.Requires, MissingDeps: a.MissingDeps})
			}
		}
		if hasCounts {
			c, t := ct.CompletedTasks, ct.TotalTasks
			pl.CompletedTasks, pl.TotalTasks = &c, &t
			pl.Status = ct.Status
		}
		pl.Stages = Stages(st, ct.CompletedTasks, ct.TotalTasks, hasCounts, false)
		p.emitIfChangedLocked(n, pl)
	}

	// Changes the CLI no longer lists: archived when their folder is under
	// changes/archive/ (FR-24), otherwise forgotten after a short grace.
	for n := range p.views {
		if !present[n] {
			gone = append(gone, n)
		}
	}
	if len(gone) == 0 {
		return nil, "", false
	}
	sort.Strings(gone)
	root, outside = safeRoot(firstNonEmpty(lres.RootPath, sres.RootPath), p.o.Cwd)
	return gone, root, outside
}

// secret reports whether name looks like a secret; a failing check counts as
// one.
func (p *Poller) secret(name string) (secret bool) {
	if p.o.Secret == nil {
		return false
	}
	defer func() {
		if recover() != nil {
			secret = true
		}
	}()
	return p.o.Secret(name)
}

// resolveGoneLocked emits the archived change.sync for each change found in
// the archive and forgets the others after a short grace.
func (p *Poller) resolveGoneLocked(gone []string, archived map[string]bool) {
	for _, n := range gone {
		if archived[n] {
			pl := p.views[n].p
			pl.Archived = true
			pl.Stages = copyStages(pl.Stages)
			pl.Stages[event.StageArchive] = event.StatusDone
			p.emitIfChangedLocked(n, pl)
			delete(p.views, n)
			delete(p.missing, n)
			continue
		}
		p.missing[n]++
		if p.missing[n] >= vanishGrace {
			delete(p.views, n)
			delete(p.missing, n)
		}
	}
}

// listArchive lists the archived change ids: the names of the archive
// directory under root, or, when outside is true (the CLI's root is not the
// session directory or an ancestor, so a registered store), the names of
// `openspec list --archived --json`, never a directory outside the session
// (FR-24, ADR-082). It gives up when ctx ends or after the CLI timeout (a
// hung network mount or CLI), leaving the listing goroutine to finish on its
// own; a new listing does not start while that one is still running. ok is
// false when the cycle must not count the changes as missing (cancelled,
// timed out, or a listing still running). A listing that fails otherwise
// (a CLI without `--archived`, bad JSON, oversized output) returns an empty
// set with ok true and never changes the poller's status.
func (p *Poller) listArchive(ctx context.Context, root string, outside bool) (archived map[string]bool, ok bool) {
	if !p.listing.CompareAndSwap(false, true) {
		return nil, false
	}
	type result struct {
		names []string
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		var res result
		func() {
			defer func() {
				if r := recover(); r != nil {
					res = result{err: errors.New("archive listing panicked")}
				}
			}()
			if outside {
				res.names, res.err = p.archivedFromCLI(ctx)
			} else {
				res.names, res.err = p.o.ListDirs(archiveDir(root))
			}
		}()
		// Clear the flag before handing the result over: a receiver that
		// returns and starts the next cycle must find the listing finished,
		// or that cycle would not count a vanished change (ch is buffered).
		p.listing.Store(false)
		ch <- res
	}()
	t := time.NewTimer(p.o.Timeout)
	defer t.Stop()
	select {
	case res := <-ch:
		if res.err != nil {
			p.o.Logger.Debug("openspec archive listing failed", "err", res.err)
			if errors.Is(res.err, ErrTimeout) || errors.Is(res.err, context.DeadlineExceeded) {
				return nil, false
			}
			return nil, true
		}
		return ArchivedIDs(res.names), true
	case <-ctx.Done():
		return nil, false
	case <-t.C:
		p.o.Logger.Debug("openspec archive listing timed out")
		return nil, false
	}
}

// archivedFromCLI runs `openspec list --archived --json` under the same
// runner limits as every other command (cwd, timeout, output cap,
// environment) and returns the names marked archived. A CLI that does not
// know the flag exits non-zero: that is an error here, which the caller reads
// as an empty set.
func (p *Poller) archivedFromCLI(ctx context.Context) ([]string, error) {
	out, err := p.run(ctx, "list", "--archived", "--json")
	if err != nil {
		return nil, err
	}
	return DecodeArchived(out)
}

// reportBadNameLocked emits one note per change name that is not a valid
// identifier (it names paths and CLI arguments elsewhere), then ignores it.
func (p *Poller) reportBadNameLocked(name string) {
	if p.badNames[name] || len(p.badNames) >= maxChanges {
		return
	}
	p.badNames[name] = true
	b, _ := json.Marshal(map[string]any{"type": "invalid_identifier", "field": "change_id", "source": "openspec", "len": len(name)})
	p.sendLocked(event.KindNote, "", b, func() { delete(p.badNames, name) })
}

func (p *Poller) emitIfChangedLocked(name string, pl syncPayload) {
	b, err := json.Marshal(pl)
	if err != nil {
		return
	}
	old, had := p.views[name]
	if had && old.raw == string(b) {
		return
	}
	p.views[name] = view{p: pl, raw: string(b)}
	// A dropped change.sync puts the previous view back (or none), so the
	// next cycle sees a difference and sends it again. This also holds for
	// the archived event, whose caller forgets the view right after.
	p.sendLocked(event.KindChangeSync, name, b, func() {
		if had {
			p.views[name] = old
		} else {
			delete(p.views, name)
		}
	})
}

// sendLocked builds one valid event and queues it for flush; undo (may be
// nil) runs if the Sink drops it. An event that fails validation is dropped
// (a bug, never a crash).
func (p *Poller) sendLocked(kind event.Kind, changeID string, payload json.RawMessage, undo func()) {
	e := event.Event{
		V:         event.SchemaVersion,
		ID:        p.o.NewID(),
		TS:        p.o.Clock.Now().UTC().Truncate(time.Millisecond),
		Harness:   p.o.Harness,
		SessionID: p.o.SessionID,
		ChangeID:  changeID,
		Agent:     event.Agent{ID: event.MainAgentID},
		Kind:      kind,
		Payload:   payload,
	}
	if err := e.Validate(); err != nil {
		p.o.Logger.Debug("openspec event dropped", "err", err)
		return
	}
	p.outbox = append(p.outbox, outEvent{e: e, undo: undo})
}

func copyStages(m map[string]string) map[string]string {
	out := make(map[string]string, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
