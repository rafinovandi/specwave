package stage

import (
	"sort"
	"sync"
)

// Request asks the OpenSpec reconciler (add-openspec-reconciler) to run a
// reconciliation for one session without waiting for the poll interval
// (ARCHITECTURE §7.1 cadence, FR-22). It is an in-process signal, not an
// event, so the log is not filled with requests.
type Request struct {
	SessionID string
	// ChangeIDs are the changes the signals named, sorted. Empty means the
	// signals named none: reconcile every change. The ids come from
	// unauthenticated hook payloads: the detector keeps only kebab-case
	// ids that the redactor would not mask, but the reconciler must
	// validate each one again and pass it to `openspec` as its own argument
	// after --change, never through a shell.
	ChangeIDs []string
}

// Bounds on what one burst remembers; past them a request widens to all
// changes, which is always correct.
const (
	maxRequestSessions = 512
	maxRequestChanges  = 64
)

// Requests coalesces reconcile requests. Any number of Add calls between two
// Take calls produce one Request per session, so a burst of signals costs the
// reconciler one run. The zero value is not usable; use newRequests.
type Requests struct {
	mu      sync.Mutex
	pending map[string]*pendingRequest
	ready   chan struct{}
}

type pendingRequest struct {
	all bool
	ids map[string]struct{}
}

func newRequests() *Requests {
	return &Requests{pending: map[string]*pendingRequest{}, ready: make(chan struct{}, 1)}
}

// Ready receives one value whenever requests are pending. A reader that is
// busy sees at most one value queued: it must call Take after each receive.
func (r *Requests) Ready() <-chan struct{} { return r.ready }

// Add records a request for a session. An empty change id widens the request
// to every change. It never blocks.
func (r *Requests) Add(sessionID, changeID string) {
	r.mu.Lock()
	p := r.pending[sessionID]
	if p == nil {
		if len(r.pending) >= maxRequestSessions {
			r.mu.Unlock()
			return // the reconciler's own poll covers a session we cannot hold
		}
		p = &pendingRequest{ids: map[string]struct{}{}}
		r.pending[sessionID] = p
	}
	switch {
	case changeID == "" || p.all:
		p.all = true
		p.ids = map[string]struct{}{}
	case len(p.ids) >= maxRequestChanges:
		p.all = true
		p.ids = map[string]struct{}{}
	default:
		p.ids[changeID] = struct{}{}
	}
	r.mu.Unlock()
	select {
	case r.ready <- struct{}{}:
	default:
	}
}

// Take returns the pending requests, one per session ordered by session id,
// and clears them.
func (r *Requests) Take() []Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pending) == 0 {
		return nil
	}
	out := make([]Request, 0, len(r.pending))
	for sid, p := range r.pending {
		req := Request{SessionID: sid}
		if !p.all {
			for id := range p.ids {
				req.ChangeIDs = append(req.ChangeIDs, id)
			}
			sort.Strings(req.ChangeIDs)
		}
		out = append(out, req)
	}
	r.pending = map[string]*pendingRequest{}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionID < out[j].SessionID })
	return out
}
