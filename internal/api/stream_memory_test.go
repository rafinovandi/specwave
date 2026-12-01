package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/store"
)

// cursorLive is a pipeline holding one session in memory at cursor. before,
// when set, runs inside State, after the stream subscribed and before the
// snapshot is returned (a publish racing the snapshot).
type cursorLive struct {
	session, cursor string
	before          func()
}

func (c *cursorLive) State(_ context.Context, id string) (project.State, bool) {
	if id != c.session {
		return project.State{}, false
	}
	if c.before != nil {
		c.before()
		c.before = nil
	}
	st := project.New()
	st.Session.ID = c.session
	st.Cursor = c.cursor
	return st, true
}

// hasFails (stream_test.go) stands for a session entry the store refuses or
// an unusable store: the id lookup fails.
//
// Spec: Resume from Last-Event-ID, scenario "Session held only in memory",
// and Resync instead of an unsafe replay, scenario "Unknown id" (FR-83;
// user decision 2026-12-01, stage 5 finding Q3). A Last-Event-ID the log
// does not hold but that is the pipeline's cursor of the session goes live
// without a replay; any other id not in the log still gets resync
// unknown_id.
func TestMemoryOnlySessionResume_FR83(t *testing.T) {
	logged := ev("s1", event.KindSessionStart, "")
	behind := event.NewID()   // an older in-memory cursor: sorts before unlogged
	unlogged := event.NewID() // applied by the pipeline, never appended
	ahead := event.NewID()    // sorts after the cursor

	tests := []struct {
		name    string
		opt     liveOpt
		live    *cursorLive // nil: no pipeline
		lastID  string
		want    string // "live", "resync", or "closed" (no message)
		pending bool   // lastID's own publish lands after the subscribe
	}{
		{name: "degraded store, at the cursor", live: &cursorLive{session: "s1", cursor: unlogged}, lastID: unlogged, want: "live"},
		{name: "at the cursor, own publish pending", live: &cursorLive{session: "s1", cursor: unlogged}, lastID: unlogged, want: "live", pending: true},
		{name: "no store, at the cursor", opt: liveOpt{noStore: true}, live: &cursorLive{session: "s1", cursor: unlogged}, lastID: unlogged, want: "live"},
		{name: "refused session entry, at the cursor", opt: liveOpt{wrap: func(s sessionStore) sessionStore { return hasFails{s} }}, live: &cursorLive{session: "s1", cursor: unlogged}, lastID: unlogged, want: "live"},
		{name: "behind the in-memory cursor", live: &cursorLive{session: "s1", cursor: unlogged}, lastID: behind, want: "resync"},
		{name: "ahead of the in-memory cursor", live: &cursorLive{session: "s1", cursor: unlogged}, lastID: ahead, want: "resync"},
		{name: "no store, behind the cursor", opt: liveOpt{noStore: true}, live: &cursorLive{session: "s1", cursor: unlogged}, lastID: behind, want: "resync"},
		{name: "session not in the pipeline", live: &cursorLive{session: "s2", cursor: unlogged}, lastID: unlogged, want: "resync"},
		{name: "no pipeline", lastID: unlogged, want: "resync"},
		{name: "refused session entry, behind the cursor", opt: liveOpt{wrap: func(s sessionStore) sessionStore { return hasFails{s} }}, live: &cursorLive{session: "s1", cursor: unlogged}, lastID: behind, want: "resync"},
		{name: "failed lookup, session not in the pipeline", opt: liveOpt{wrap: func(s sessionStore) sessionStore { return hasFails{s} }}, live: &cursorLive{session: "s2", cursor: unlogged}, lastID: unlogged, want: "closed"},
		// No Last-Event-ID and the log cannot be read (stage 5 round 2,
		// G1): a session the pipeline holds starts live, since closing
		// brings the client back the same way; one it does not hold ends
		// for a retry.
		{name: "no Last-Event-ID, failed count, session held", opt: liveOpt{wrap: func(s sessionStore) sessionStore { return countFails{s} }}, live: &cursorLive{session: "s1", cursor: unlogged}, want: "live"},
		{name: "no Last-Event-ID, failed count, session not in the pipeline", opt: liveOpt{wrap: func(s sessionStore) sessionStore { return countFails{s} }}, live: &cursorLive{session: "s2", cursor: unlogged}, want: "closed"},
		{name: "no Last-Event-ID, failed count, no pipeline", opt: liveOpt{wrap: func(s sessionStore) sessionStore { return countFails{s} }}, want: "closed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opt := tt.opt
			if tt.live != nil {
				opt.opts = func(o *Options) { o.Live = tt.live }
			}
			env := newLiveEnv(t, opt)
			if env.store != nil {
				env.emit(logged)
			} else {
				env.hub.Publish(logged, nil)
			}
			var snapshot chan struct{} // closed once the stream took the pipeline snapshot
			if tt.pending {
				pend := ev("s1", event.KindToolPre, "")
				pend.ID = tt.lastID
				snapshot = make(chan struct{})
				tt.live.before = func() { env.hub.Publish(pend, nil); close(snapshot) }
			}

			header := auth() // no Last-Event-ID header at all
			if tt.lastID != "" {
				header = lastID(tt.lastID)
			}
			c := env.stream("/v1/stream?session=s1", header)
			switch tt.want {
			case "live":
				waitFor(t, "viewer", func() bool { return env.hub.Viewers() == 1 })
				if snapshot != nil {
					// lastID's late publish reaches the buffer before next, in
					// log order as the pipeline publishes (stage 3: without
					// this wait a missing skip entry could go unnoticed).
					select {
					case <-snapshot:
					case <-time.After(5 * time.Second):
						t.Fatal("the stream never asked the pipeline for its snapshot")
					}
				}
				next := ev("s1", event.KindToolPost, "")
				env.hub.Publish(next, nil) // in memory only, as a degraded pipeline does
				if got := c.crewIDs(1); got[0] != next.ID {
					t.Fatalf("first frame %q, want the next live event %q (no replay, no repeat)", got[0], next.ID)
				}
			case "resync":
				m, ok := c.next(5 * time.Second)
				if !ok || m.event != "resync" || m.data != `{"reason":"unknown_id"}` || m.id != "" {
					t.Fatalf("first message %+v (open %v), want resync unknown_id", m, ok)
				}
				if !c.ended(5 * time.Second) {
					t.Error("stream not closed after resync")
				}
			case "closed":
				if m, ok := c.next(5 * time.Second); ok {
					t.Errorf("a failed store read sent %+v, want the stream closed", m)
				}
			}
		})
	}
}

// Spec: Resume from Last-Event-ID, scenario "Session held only in memory",
// end to end on the serve composition. The store refuses the session's
// entry (a regular file where its directory belongs), so the pipeline runs
// the session in memory: /v1/state serves a cursor the log does not hold,
// a stream resumed from it goes live and gets the next hooks once each, in
// order, and a stale cursor still gets resync unknown_id.
//
// Ordering (stage 3, 2026-12-01; the test failed 3 times in 200 runs
// before): a hook is answered once queued, so the test waits for the
// pipeline to hold the session before reading /v1/state (until then the
// route folds the refused entry, a store failure, 500). The stream decides
// between live and resync after it subscribes, so a hook ingested in
// between moves the cursor and rightly gets a resync; the scenario's
// "before another event is ingested" is enforced with a marker frame
// published straight into the hub, which moves no cursor and which the
// stream writes only after it has gone live.
func TestMemoryOnlySessionResumeEndToEnd_FR83(t *testing.T) {
	env, in := newServeEnvWith(t, refusedEntryStore(t), nil)

	cursor := func() string {
		var snap struct {
			Cursor string `json:"cursor"`
		}
		if code := env.getJSON("/v1/state?session="+fixtureSessionID, &snap); code != http.StatusOK {
			t.Fatalf("/v1/state: %d", code)
		}
		return snap.Cursor
	}

	env.postHook("session-start.json")
	waitHeld(t, in)
	c1 := cursor()
	if ok, _ := env.store.Has(fixtureSessionID, c1); ok {
		t.Fatalf("cursor %s is in the log; the session should run in memory only", c1)
	}

	s := env.stream("/v1/stream?session="+fixtureSessionID, lastID(c1))
	waitFor(t, "viewer", func() bool { return env.hub.Viewers() == 1 })
	mark := ev(fixtureSessionID, event.KindNote, "")
	env.hub.Publish(mark, nil)
	if m, first := s.nextCrew(5 * time.Second); first.ID != mark.ID {
		t.Fatalf("first message %+v, want the marker %s: no resync, no replay, no repeat of %s", m, mark.ID, c1)
	}
	env.postHook("pre-tool-use-bash-subagent.json")
	_, pre := s.nextCrew(5 * time.Second)
	if pre.ID == c1 || pre.Kind != event.KindToolPre {
		t.Fatalf("frame after the marker %s %s, want the tool.pre after %s (no replay, no repeat)", pre.Kind, pre.ID, c1)
	}
	env.postHook("post-tool-use-bash-subagent.json")
	_, post := s.nextCrew(5 * time.Second)
	if post.Kind != event.KindToolPost || post.ID <= pre.ID {
		t.Fatalf("frame after the tool.pre %s %s, want the tool.post: each event once, in order", post.Kind, post.ID)
	}

	// The cursor moved: an old one is not the client's current state.
	waitFor(t, "tool.post projected", func() bool { return cursor() == post.ID })
	stale := env.stream("/v1/stream?session="+fixtureSessionID, lastID(c1))
	m, ok := stale.next(5 * time.Second)
	if !ok || m.event != "resync" || m.data != `{"reason":"unknown_id"}` {
		t.Fatalf("stale cursor: %+v (open %v), want resync unknown_id", m, ok)
	}
	if !stale.ended(5 * time.Second) {
		t.Error("stale stream not closed after resync")
	}
}

// unusableStore opens a store whose sessions directory is a regular file:
// store.Open reports it unusable and degraded, and serve keeps it and runs
// every session in memory (cmd/specwave startIngest).
func unusableStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sessions"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err == nil || st == nil || !st.Degraded() {
		t.Fatalf("store.Open = %v, %v; want a degraded store and an error", st, err)
	}
	return st
}

// refusedEntryStore opens a store with a regular file where the fixture
// session's directory belongs: the store refuses that session's entry, so
// the pipeline runs it in memory only.
func refusedEntryStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	sessions := filepath.Join(dir, "sessions")
	if err := os.Mkdir(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessions, fixtureSessionID), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// waitHeld waits until the pipeline holds the fixture session with a
// cursor (a hook is answered once queued, before it is projected).
func waitHeld(t *testing.T, in *Ingest) {
	t.Helper()
	waitFor(t, "session.start projected", func() bool {
		st, live := in.Pipeline().State(context.Background(), fixtureSessionID)
		return live && st.Cursor != ""
	})
}

// expectLive publishes a marker note straight into the hub once the stream
// has subscribed and expects it as the first message: a stream that sent a
// resync, replayed a frame, or closed fails. The marker moves no pipeline
// cursor, and the stream writes it only after it has gone live.
func expectLive(t *testing.T, env *liveEnv, c *sseClient, what string) {
	t.Helper()
	waitFor(t, "viewer", func() bool { return env.hub.Viewers() >= 1 })
	mark := ev(fixtureSessionID, event.KindNote, "")
	env.hub.Publish(mark, nil)
	m, ok := c.next(5 * time.Second)
	if !ok || m.event != "crew" || m.id != mark.ID {
		t.Fatalf("%s: first message %+v (open %v), want the live marker %s", what, m, ok, mark.ID)
	}
}

// Spec: Resume of a session held only in memory, scenario "Session held
// only in memory" (FR-83, user decision 2026-12-01), end to end on the serve
// composition for the cause the refused-entry test above does not reach:
// the whole store unusable at open (stage 5 round 2, G2; adopted from the
// gate probe TestGate5UnusableStoreResumeAtCursor_FR83).
func TestMemoryOnlySessionUnusableStoreEndToEnd_FR83(t *testing.T) {
	env, in := newServeEnvWith(t, unusableStore(t), nil)
	env.postHook("session-start.json")
	waitHeld(t, in)
	var snap struct {
		Cursor string `json:"cursor"`
	}
	if code := env.getJSON("/v1/state", &snap); code != http.StatusOK || snap.Cursor == "" {
		t.Fatalf("/v1/state: %d cursor %q", code, snap.Cursor)
	}

	s := env.stream("/v1/stream?session="+fixtureSessionID, lastID(snap.Cursor))
	expectLive(t, env, s, "resume at the pipeline cursor")
	env.postHook("pre-tool-use-bash-subagent.json")
	_, pre := s.nextCrew(5 * time.Second)
	if pre.Kind != event.KindToolPre || pre.ID == snap.Cursor {
		t.Fatalf("after going live got %s %s, want the next hook's tool.pre once", pre.Kind, pre.ID)
	}
	env.postHook("post-tool-use-bash-subagent.json")
	_, post := s.nextCrew(5 * time.Second)
	if post.Kind != event.KindToolPost || post.ID <= pre.ID {
		t.Fatalf("after the tool.pre got %s %s, want the tool.post, in order", post.Kind, post.ID)
	}
}

// design.md risk "Degraded store": a client without Last-Event-ID on a
// session held only in memory starts live; nothing is logged to replay.
// Before the stage 5 round 2 fix (G1) the stream's count read failed and
// the stream closed without a message, and a client reconnecting the same
// way never went live. Both memory-only causes, pinned and following the
// current session.
func TestMemoryOnlySessionNoLastEventIDEndToEnd_FR83(t *testing.T) {
	for name, open := range map[string]func(*testing.T) *store.Store{
		"refused session entry":  refusedEntryStore,
		"store unusable at open": unusableStore,
	} {
		t.Run(name, func(t *testing.T) {
			env, in := newServeEnvWith(t, open(t), nil)
			env.postHook("session-start.json")
			waitHeld(t, in)
			for _, path := range []string{"/v1/stream?session=" + fixtureSessionID, "/v1/stream"} {
				c := env.stream(path, auth())
				expectLive(t, env, c, path+" without Last-Event-ID")
				c.close()
				waitFor(t, "no viewers", func() bool { return env.hub.Viewers() == 0 })
			}
		})
	}
}

// syncBuffer is a bytes.Buffer safe for a logger and a reading test.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// ARCHITECTURE §15, degraded store (stage 5 round 2, G3): a store unusable
// since open has no recorded session to list, so /v1/sessions answers the
// empty list, not a 500 on every call; the session held only in memory is
// not recorded and is not listed. The failed listing behind the current
// session rule is not logged on every request either: the store logged its
// first cause.
func TestDegradedStoreSessionsAndLog(t *testing.T) {
	var logs syncBuffer
	env, in := newServeEnvWith(t, unusableStore(t), func(o *Options) {
		o.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	})
	for range 3 {
		res := env.get("/v1/sessions", auth())
		body := new(bytes.Buffer)
		if _, err := body.ReadFrom(res.Body); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusOK || strings.TrimSpace(body.String()) != `{"sessions":[]}` {
			t.Fatalf("/v1/sessions = %d %s, want 200 with no session", res.StatusCode, body)
		}
		if code := env.getJSON("/v1/state", nil); code != http.StatusOK {
			t.Fatalf("/v1/state = %d, want 200 (empty projection)", code)
		}
	}
	env.postHook("session-start.json")
	waitHeld(t, in)
	var list SessionList
	if code := env.getJSON("/v1/sessions", &list); code != http.StatusOK || len(list.Sessions) != 0 {
		t.Fatalf("/v1/sessions with a session held in memory = %d %+v, want 200 and none listed", code, list)
	}
	if got := strings.Count(logs.String(), "list sessions"); got != 0 {
		t.Errorf("%d log lines for the failed listing of a degraded store, want 0:\n%s", got, logs.String())
	}
}
