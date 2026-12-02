package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/hub"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/store"
)

// LiveStates is the pipeline's view of the sessions it is projecting.
// *pipeline.Pipeline implements it (serve passes Ingest.Pipeline()), so
// /v1/state serves the in-memory projection instead of folding the log
// again.
type LiveStates interface {
	// State returns a Clone of sessionID's projection, taken on that
	// session's pipeline goroutine between two Apply calls so it is never
	// read mid-apply, and true; or false when the session is not live in
	// this process. It must return promptly when ctx is done.
	State(ctx context.Context, sessionID string) (project.State, bool)
}

// sessionStore is the part of *store.Store the read routes use.
type sessionStore interface {
	List() ([]store.Meta, error)
	Has(sessionID, id string) (bool, error)
	ReadAfterFunc(sessionID, afterID string, fn func(event.Event) error) error
	// Degraded reports that the store failed to open, write, or fsync
	// (ARCHITECTURE §9, §15); it has already logged the first cause.
	Degraded() bool
}

// Stream defaults (ARCHITECTURE §8 GET /v1/stream).
const (
	pingInterval = 15 * time.Second
	// streamWriteTimeout bounds one frame write. A client that cannot take
	// a frame within it is disconnected, so its handler never hangs on a
	// full socket after the hub has evicted it.
	streamWriteTimeout = 10 * time.Second
	// maxReplay is the most events a resume replays; a client further
	// behind is sent a resync instead (design.md).
	maxReplay = 10_000
)

// liveAPI serves GET /v1/state, /v1/stream and /v1/sessions.
type liveAPI struct {
	hub    *hub.Hub
	store  sessionStore // nil: nothing recorded
	live   LiveStates   // nil: fold from the store
	logger *slog.Logger
	// settings is the read-only configuration block of /v1/state.
	settings Settings

	ping         time.Duration
	writeTimeout time.Duration
	maxReplay    int
	// tick returns a ticker channel and its stop function; tests replace it.
	tick func(time.Duration) (<-chan time.Time, func())
}

func newLiveAPI(opts Options, logger *slog.Logger) *liveAPI {
	l := &liveAPI{
		hub:          opts.Hub,
		live:         opts.Live,
		logger:       logger,
		settings:     settingsFrom(opts.Config),
		ping:         pingInterval,
		writeTimeout: streamWriteTimeout,
		maxReplay:    maxReplay,
		tick: func(d time.Duration) (<-chan time.Time, func()) {
			t := time.NewTicker(d)
			return t.C, t.Stop
		},
	}
	if l.hub == nil {
		l.hub = hub.New(hub.Options{})
	}
	if opts.Store != nil {
		l.store = opts.Store
	}
	// Seed the hub with the newest recorded session (ARCHITECTURE §8):
	// NewHandler runs once at serve start, before any hook is accepted, so
	// after a restart an older session's first event cannot become current
	// ahead of a newer recorded one. A hub that already has a current
	// session keeps it.
	l.hub.Seed(l.newestRecorded())
	return l
}

// register adds the session-data routes with the access ARCHITECTURE §8
// lists: state, stream, sessions, and the export (export.go).
func (l *liveAPI) register(s *server) {
	s.handle("GET /v1/state", TokenRequired, http.HandlerFunc(l.state))
	s.handle(streamPattern, TokenOrQuery, http.HandlerFunc(l.stream))
	s.handle("GET /v1/sessions", TokenRequired, http.HandlerFunc(l.sessions))
	s.handle(ExportPattern, TokenRequired, http.HandlerFunc(l.export))
}

// currentSession is the hub's current session, else the newest recorded
// one (store.List order), else "".
func (l *liveAPI) currentSession() string {
	if c := l.hub.Current(); c != "" {
		return c
	}
	return l.newestRecorded()
}

// newestRecorded is the first session of store.List (newest first by first
// event time), or "" with no store, no session, or a failed listing. A
// failed listing of a degraded store is not logged again: the store logged
// its first cause, and this runs on every /v1/state and /v1/stream request
// until a session becomes current.
func (l *liveAPI) newestRecorded() string {
	if l.store == nil {
		return ""
	}
	list, err := l.store.List()
	if err != nil {
		if !l.store.Degraded() {
			l.logger.Warn("list sessions", "err", err)
		}
		return ""
	}
	if len(list) == 0 {
		return ""
	}
	return list[0].SessionID
}

// sessionParam returns ?session= and whether it was given with a value.
func sessionParam(r *http.Request) (string, bool) {
	id := r.URL.Query().Get("session")
	return id, id != ""
}

// state serves GET /v1/state: the current session's projection, or with
// ?session=<id> that session's, 404 when unknown (FR-83, TRD §7.2). With
// no session recorded at all it serves the empty projection. Every 200
// carries the settings block (ui.language).
func (l *liveAPI) state(w http.ResponseWriter, r *http.Request) {
	id, explicit := sessionParam(r)
	if explicit && !event.ValidIdent(id) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !explicit {
		id = l.currentSession()
	}
	if id == "" {
		l.writeState(w, project.New())
		return
	}
	if l.live != nil {
		if st, ok := l.live.State(r.Context(), id); ok {
			l.writeState(w, st)
			return
		}
	}
	st, err := l.fold(r.Context(), id)
	switch {
	case notRecorded(err), errors.Is(err, errNoStore):
		if explicit {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		l.writeState(w, project.New())
	case err != nil:
		if r.Context().Err() == nil {
			l.logger.Warn("fold session for /v1/state", "session", id, "err", err)
		}
		writeError(w, http.StatusInternalServerError, "internal error")
	default:
		l.writeState(w, st)
	}
}

var errNoStore = errors.New("api: no store")

// notRecorded reports whether err from a store read means the store holds
// no session by that id, so the routes answer as for an unknown id (TRD
// §7.2: 404; on /v1/stream resync unknown_id, or live without
// Last-Event-ID): no directory (ErrNotFound), a name the store refuses
// (ErrInvalidSessionID), or a variant of a recorded id differing only in
// letter case (ErrCaseConflict), which is another id, not a store failure.
func notRecorded(err error) bool {
	return errors.Is(err, store.ErrNotFound) ||
		errors.Is(err, store.ErrInvalidSessionID) ||
		errors.Is(err, store.ErrCaseConflict)
}

// StateResponse is the body of GET /v1/state: the projection of ARCHITECTURE
// §6, field for field, plus the read-only settings block. The projection
// fields are what the golden files in testdata/sessions describe; settings
// is not part of the fold.
type StateResponse struct {
	project.State
	Settings Settings `json:"settings"`
}

// Settings is the part of the resolved configuration (TRD §7.3) the
// dashboard needs.
type Settings struct {
	UI          UISettings          `json:"ui"`
	Interaction InteractionSettings `json:"interaction"`
}

// InteractionSettings holds the interaction.* values the dashboard needs to
// decide what to offer before the person types: whether the notes and pause
// routes are on (add-steer-composer-ui).
type InteractionSettings struct {
	// Steer is interaction.steer. When false the notes and pause routes
	// answer 403, and the dashboard disables the composer.
	Steer bool `json:"steer"`
}

// UISettings holds the ui.* values the dashboard applies.
type UISettings struct {
	// Language is ui.language when it names a language ("en" or "id"), or
	// "" for auto, so the dashboard falls back to the browser's choice.
	Language string `json:"language"`
}

// settingsFrom picks the dashboard settings from the resolved config.
func settingsFrom(cfg config.Config) Settings {
	var s Settings
	switch cfg.UI.Language {
	case "en", "id":
		s.UI.Language = cfg.UI.Language
	}
	s.Interaction.Steer = cfg.Interaction.Steer
	return s
}

// writeState writes st with the settings block.
func (l *liveAPI) writeState(w http.ResponseWriter, st project.State) {
	writeJSON(w, http.StatusOK, StateResponse{State: st, Settings: l.settings})
}

// fold projects sessionID's log from the start: the same fold as live
// ingest and replay (ADR-003).
func (l *liveAPI) fold(ctx context.Context, sessionID string) (project.State, error) {
	if l.store == nil {
		return project.State{}, errNoStore
	}
	st := project.New()
	err := l.store.ReadAfterFunc(sessionID, "", func(e event.Event) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		st = project.Apply(st, e)
		return nil
	})
	return st, err
}

// SessionInfo is one entry of GET /v1/sessions.
type SessionInfo struct {
	ID             string       `json:"id"`
	Harness        string       `json:"harness"`
	HarnessVersion string       `json:"harness_version"`
	StartedAt      project.Time `json:"started_at"`    // ts of the first event; null when unknown
	LastEventAt    project.Time `json:"last_event_at"` // ts of the last event; null when unknown
	Events         int          `json:"events"`
	ChangeIDs      []string     `json:"change_ids"` // first-seen order; never null
	Current        bool         `json:"current"`    // the session /v1/state serves without ?session=
}

// SessionList is the body of GET /v1/sessions.
type SessionList struct {
	Sessions []SessionInfo `json:"sessions"` // newest first; never null
}

// sessions serves GET /v1/sessions from the store's meta.json cache. A
// degraded store that cannot list its sessions (one unusable since open)
// has no recorded session to show: the answer is the empty list, as with no
// store, not a 500 on every call (ARCHITECTURE §15). Sessions held only in
// memory are not recorded and are never listed.
func (l *liveAPI) sessions(w http.ResponseWriter, _ *http.Request) {
	out := SessionList{Sessions: []SessionInfo{}}
	if l.store == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	list, err := l.store.List()
	if err != nil && l.store.Degraded() {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if err != nil {
		l.logger.Warn("list sessions for /v1/sessions", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	current := l.hub.Current()
	if current == "" && len(list) > 0 {
		current = list[0].SessionID
	}
	for _, m := range list {
		changes := m.ChangeIDs
		if changes == nil {
			changes = []string{}
		}
		out.Sessions = append(out.Sessions, SessionInfo{
			ID:             m.SessionID,
			Harness:        m.Harness,
			HarnessVersion: m.HarnessVersion,
			StartedAt:      project.Time{Time: m.FirstTS},
			LastEventAt:    project.Time{Time: m.LastTS},
			Events:         m.Events,
			ChangeIDs:      changes,
			Current:        m.SessionID == current,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// writeJSON writes v with the headers every session-data read carries.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write(body) // a failed write means the client went away
}

// writeError writes {"error": msg}. msg is a fixed string, never input.
func writeError(w http.ResponseWriter, status int, msg string) {
	body, _ := json.Marshal(map[string]string{"error": msg})
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
