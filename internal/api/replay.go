package api

import (
	"net/http"
	"sort"

	"github.com/santekno/specwave/internal/hub"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/web"
)

// ReplayMessage is the error text of every mutating request in replay mode.
const ReplayMessage = "read-only replay"

// replayAPI is the replay-mode surface: the dashboard, the recording as one
// finished event stream, its folded state, and 409 for every request that
// would change something. It has no hub, store, pipeline, or broker, so
// nothing a client sends can reach a session, an approval, or an agent.
type replayAPI struct {
	rec      *Recording
	settings Settings
}

// replayMutations are the mutating routes of the TRD §7.2 table. Replay mode
// answers each with 409 (user decision 2026-12-01, ADR-058), including the
// notes and pause routes that later changes register in live mode only.
var replayMutations = []string{
	"POST " + DecisionPattern,
	"POST /v1/agents/{id}/notes",
	"DELETE /v1/agents/{id}/notes/{note_id}",
	"PUT /v1/agents/{id}/pause",
	"DELETE /v1/agents/{id}/pause",
}

// newReplayHandler builds the replay-mode handler for opts.Replay. The
// guard, the token check, and the request log are the live server's
// (ARCHITECTURE §8); only the routes differ.
func newReplayHandler(opts Options) http.Handler {
	s := newServer(opts)
	r := &replayAPI{rec: opts.Replay, settings: settingsFrom(opts.Config)}

	s.handle("GET /healthz", Public, healthz(Options{Version: opts.Version, PID: opts.PID})) // a copy: the closure must not keep the recording reachable
	s.handle("/", Public, web.Handler())
	s.handle("GET /v1/state", TokenRequired, http.HandlerFunc(r.serveState))
	s.handle(streamPattern, TokenOrQuery, http.HandlerFunc(r.stream))
	s.handle("GET /v1/sessions", TokenRequired, http.HandlerFunc(r.sessions))
	// The hook endpoint always answers 2xx (NFR-05): an agent whose hooks
	// point at a replay server is not disturbed, and nothing is recorded.
	// The live handler with no ingest and no broker does exactly that: {}
	// for every event, an empty body for a PermissionRequest (SEC-07).
	s.handle("POST "+HookPathPrefix+"{harness}", Public, hookHandler{})
	for _, p := range replayMutations {
		s.handle(p, TokenRequired, http.HandlerFunc(readOnly))
	}
	return s
}

// readOnly answers a request to a mutating route with 409 and the read-only
// message. The body is never read.
func readOnly(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusConflict, ReplayMessage)
}

// serveState serves GET /v1/state: the fold of the whole recording, the same
// projection the live server computes from the same log.
func (r *replayAPI) serveState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, StateResponse{State: r.rec.state.Clone(), Settings: r.settings})
}

// stream serves GET /v1/stream in replay mode: every event of the recording
// as a crew message from the first, then the end of the stream. The events
// are read from the file per request, not held in memory. There is no
// resume limit and no resync; Last-Event-ID is ignored, so a reconnect gets
// the whole recording again (user decision 2026-12-01, ADR-058).
func (r *replayAPI) stream(w http.ResponseWriter, req *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	out := sseWriter{w: w, rc: http.NewResponseController(w), timeout: streamWriteTimeout}
	// Each request reads the file again and encodes each line as it sends
	// it: the server holds an offset index, never the recording (NFR-02).
	_ = r.rec.eachFrame(func(f hub.Frame) bool {
		return req.Context().Err() == nil && out.write(f.Data) == nil
	})
}

// sessions serves GET /v1/sessions: the one recorded session, or none when
// the recording held no sendable event.
func (r *replayAPI) sessions(w http.ResponseWriter, _ *http.Request) {
	out := SessionList{Sessions: []SessionInfo{}}
	if rec := r.rec; rec.Len() > 0 {
		changes := make([]*project.Change, 0, len(rec.state.Changes))
		for _, c := range rec.state.Changes {
			changes = append(changes, c)
		}
		sort.Slice(changes, func(i, j int) bool { return changes[i].Order < changes[j].Order })
		ids := make([]string, 0, len(changes))
		for _, c := range changes {
			ids = append(ids, c.ID)
		}
		out.Sessions = append(out.Sessions, SessionInfo{
			ID:             rec.sessionID,
			Harness:        rec.harness,
			HarnessVersion: rec.harnessVersion,
			StartedAt:      project.Time{Time: rec.firstTS},
			LastEventAt:    project.Time{Time: rec.last},
			Events:         rec.Len(),
			ChangeIDs:      ids,
			Current:        true,
		})
	}
	writeJSON(w, http.StatusOK, out)
}
