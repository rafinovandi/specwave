package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/hub"
)

// errTooFar stops the replay count once it passes maxReplay.
var errTooFar = errors.New("api: replay limit passed")

// sseWriter writes SSE bytes with a per-write deadline and a flush.
type sseWriter struct {
	w       http.ResponseWriter
	rc      *http.ResponseController
	timeout time.Duration
}

// write sends b and flushes it. A write that cannot finish within the
// timeout fails, and the stream ends.
func (s sseWriter) write(b []byte) error {
	// Recorders and some test writers have no deadline support; the hub's
	// eviction still bounds what a slow client costs the pipeline.
	if err := s.rc.SetWriteDeadline(time.Now().Add(s.timeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	if _, err := s.w.Write(b); err != nil {
		return err
	}
	return s.rc.Flush()
}

// stream serves GET /v1/stream (ARCHITECTURE §8, package hub doc):
//
//  1. Subscribe to the hub first, so live frames buffer while the log is
//     read and nothing ingested in between is lost.
//  2. Replay from the log (store.ReadAfterFunc), in order: the events after
//     Last-Event-ID, or without it the session from its first event (the
//     client's snapshot was empty). An id the log does not hold gets a
//     resync message, unless it is the pipeline's cursor of a session held
//     only in memory: that client is current and goes live without a
//     replay. A failed lookup ends the stream for a retry, or gets the
//     resync when the pipeline holds the session. More than maxReplay
//     events to send also gets a resync.
//  3. Send live frames, dropping the buffered ones the replay already sent
//     and the Last-Event-ID event itself, whose publish may still have been
//     pending at the subscribe. The pipeline publishes in log order, so
//     those come first; the skip set is kept until a frame's id sorts after
//     the last replayed one, because a frame published without being logged
//     (a failed append) can sit between two replayed ones. Such a frame is
//     sent; only ids the client already has are dropped.
//  4. Send ": ping" every 15 s. Stop when the client goes away, a write
//     times out, or the hub evicts or closes the client.
func (l *liveAPI) stream(w http.ResponseWriter, r *http.Request) {
	id, explicit := sessionParam(r)
	if explicit && !event.ValidIdent(id) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var (
		c   *hub.Client
		err error
	)
	if explicit {
		c, err = l.hub.Subscribe(id)
	} else {
		c, err = l.hub.SubscribeCurrent(l.currentSession())
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	defer c.Close()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	out := sseWriter{w: w, rc: http.NewResponseController(w), timeout: l.writeTimeout}
	if err := out.rc.Flush(); err != nil {
		return
	}

	ctx := r.Context()
	seen, last, ok := l.replay(ctx, out, c.Session(), strings.TrimSpace(r.Header.Get("Last-Event-ID")))
	if !ok {
		return
	}

	ticks, stop := l.tick(l.ping)
	defer stop()
	for {
		select {
		case f, open := <-c.Frames():
			if !open {
				if c.Reason() == hub.SessionChanged {
					_ = out.write(hub.Resync(hub.ResyncSession))
				}
				return
			}
			if seen != nil {
				if _, dup := seen[f.ID]; dup {
					continue
				}
				if f.ID > last {
					seen = nil // past the overlap: the rest is newer than the replay
				}
			}
			if out.write(f.Data) != nil {
				return
			}
		case <-ticks:
			if out.write(hub.Ping) != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// liveCursor returns the cursor of session's projection in the pipeline and
// true, or false when there is no session, no pipeline, or the pipeline
// does not hold it.
func (l *liveAPI) liveCursor(ctx context.Context, session string) (string, bool) {
	if session == "" || l.live == nil {
		return "", false
	}
	st, ok := l.live.State(ctx, session)
	if !ok {
		return "", false
	}
	return st.Cursor, true
}

// replay sends the events of session after lastID and returns the ids the
// client now holds (those it sent, and lastID), for the live loop to skip,
// with the greatest of them, which ends the skipping. Without lastID (a
// client with an empty snapshot, cursor "", or no state at all) it sends the
// session from its first event, so nothing published between the snapshot
// and the stream is lost. ok is false when the stream must end: a resync was
// sent, a write failed, or the read failed.
func (l *liveAPI) replay(ctx context.Context, out sseWriter, session, lastID string) (seen map[string]struct{}, last string, ok bool) {
	if lastID == "" && (session == "" || l.store == nil) {
		return nil, "", true // nothing recorded to send: live from here
	}
	if lastID != "" {
		known, err := false, error(nil)
		if session != "" && l.store != nil {
			known, err = l.store.Has(session, lastID)
			if notRecorded(err) {
				known, err = false, nil
			}
		}
		if err != nil {
			l.logger.Warn("resume lookup for /v1/stream", "session", session, "err", err)
		}
		if !known {
			cursor, live := l.liveCursor(ctx, session)
			if live && cursor == lastID {
				// A session held only in memory (degraded store, a session
				// entry the store refused, or no store): the client is at
				// the pipeline's cursor, so nothing is missing. The
				// subscribe came before this snapshot, so every later event
				// is in the buffer; lastID itself may be too, and is
				// skipped (user decision 2026-12-01).
				return map[string]struct{}{lastID: {}}, lastID, true
			}
			if err != nil && !live {
				return nil, "", false // the log may be readable on the next try
			}
			// Not in the log, or the log cannot be read while the pipeline
			// holds the session: the client refetches its snapshot, which
			// the pipeline serves without the log.
			_ = out.write(hub.Resync(hub.ResyncUnknownID))
			return nil, "", false
		}
	}

	// Count first, so a client too far behind gets the resync before any
	// replayed frame rather than after thousands of them.
	n := 0
	err := l.store.ReadAfterFunc(session, lastID, func(event.Event) error {
		if n++; n > l.maxReplay {
			return errTooFar
		}
		return ctx.Err()
	})
	switch {
	case errors.Is(err, errTooFar):
		_ = out.write(hub.Resync(hub.ResyncBehind))
		return nil, "", false
	case notRecorded(err) && lastID == "":
		return nil, "", true // the session has no log yet: live from here
	case err != nil && lastID == "" && ctx.Err() == nil:
		if _, live := l.liveCursor(ctx, session); live {
			// The log cannot be read while the pipeline holds the session:
			// a session held only in memory (a session entry the store
			// refused, or a store unusable since open). Nothing is logged
			// to send, so the client starts live; closing would bring it
			// back the same way, again without Last-Event-ID, and it would
			// never go live (stage 5 round 2, G1; design.md degraded store).
			return nil, "", true
		}
		l.logger.Warn("resume count for /v1/stream", "session", session, "err", err)
		return nil, "", false // the log may be readable on the next try
	case err != nil:
		if ctx.Err() == nil {
			l.logger.Warn("resume count for /v1/stream", "session", session, "err", err)
		}
		return nil, "", false
	}

	seen = make(map[string]struct{}, n+1)
	last = lastID
	if lastID != "" {
		// The client holds lastID. Its publish may still be pending (the
		// pipeline appends, then publishes), so it can reach the buffer
		// after the replay: skip it there too (FR-83, no event repeated).
		seen[lastID] = struct{}{}
	}
	var werr error
	err = l.store.ReadAfterFunc(session, lastID, func(e event.Event) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := hub.Encode(e)
		if err != nil {
			return nil // never published either: hub.Publish refuses it the same way
		}
		if werr = out.write(f.Data); werr != nil {
			return werr
		}
		seen[f.ID] = struct{}{}
		if f.ID > last {
			last = f.ID // canonical ULIDs: string order is id order
		}
		return nil
	})
	if werr != nil || ctx.Err() != nil {
		return nil, "", false
	}
	if err != nil {
		l.logger.Warn("resume replay for /v1/stream", "session", session, "err", err)
		return nil, "", false
	}
	return seen, last, true
}
