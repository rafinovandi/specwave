package api

// Stage 3 cases for change add-state-stream-api (specwave-qa-engineer):
// requirement text and design decisions no earlier test failed without.
// Each test names the requirement and the TRD ids it checks.

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/store"
)

// recordClosed writes events for session straight to the store and closes
// it, as an earlier server run leaves a session: nothing reaches this
// server's hub. Event i has timestamp ts + i seconds.
func (env *liveEnv) recordClosed(session string, ts time.Time, kinds ...event.Kind) []string {
	env.t.Helper()
	sess, _, err := env.store.OpenSessionFunc(session, func(event.Event) error { return nil })
	if err != nil {
		env.t.Fatal(err)
	}
	var ids []string
	for i, k := range kinds {
		e := ev(session, k, "")
		e.TS = ts.Add(time.Duration(i) * time.Second)
		if err := sess.Append(e); err != nil {
			env.t.Fatal(err)
		}
		ids = append(ids, e.ID)
	}
	if err := sess.Close(); err != nil {
		env.t.Fatal(err)
	}
	return ids
}

// Spec: State snapshot ("else the newest recorded session"), Session
// listing ("newest first ... whether the session is current") and Live
// event stream ("It SHALL follow the current session"), after a restart:
// the hub has seen no event, so the current session is the newest recorded
// one by start time (store.List order), and a stream that follows the
// current session claims it in the hub (FR-83, TRD §7.2).
func TestCurrentFallsBackToNewestRecorded_FR83(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	t0 := time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC)
	// The newer session sorts last by name, so only start-time order picks it.
	newer := env.recordClosed("s-z-newer", t0.Add(time.Hour), event.KindSessionStart, event.KindToolPre, event.KindToolPost)
	env.recordClosed("s-a-older", t0, event.KindSessionStart, event.KindToolPre)

	var doc stateDoc
	if code := env.getJSON("/v1/state", &doc); code != 200 || doc.Session.ID != "s-z-newer" || doc.Cursor != newer[2] {
		t.Fatalf("/v1/state = %d session %q cursor %q; want s-z-newer at %s", code, doc.Session.ID, doc.Cursor, newer[2])
	}

	var list SessionList
	if code := env.getJSON("/v1/sessions", &list); code != 200 || len(list.Sessions) != 2 {
		t.Fatalf("/v1/sessions = %d %+v", code, list.Sessions)
	}
	first, second := list.Sessions[0], list.Sessions[1]
	if first.ID != "s-z-newer" || second.ID != "s-a-older" {
		t.Fatalf("order %q, %q; want newest first", first.ID, second.ID)
	}
	if !first.Current || second.Current {
		t.Errorf("current flags %v, %v; want the newest only", first.Current, second.Current)
	}
	if !first.StartedAt.Equal(t0.Add(time.Hour)) || !second.StartedAt.Equal(t0) || first.Events != 3 || second.Events != 2 {
		t.Errorf("entries %+v, %+v", first, second)
	}
	if c := env.hub.Current(); c != "" {
		t.Fatalf("a read made %q current in the hub", c)
	}

	// A stream without ?session= follows the newest recorded session: it
	// gets that session from its first event and claims it in the hub.
	c := env.stream("/v1/stream", auth())
	if got := c.crewIDs(3); strings.Join(got, ",") != strings.Join(newer, ",") {
		t.Fatalf("stream replayed %q, want %q", got, newer)
	}
	if cur := env.hub.Current(); cur != "s-z-newer" {
		t.Fatalf("hub current %q after the stream subscribed, want s-z-newer", cur)
	}
	// An event of the older session (not a session.start) changes nothing
	// for that client or for /v1/state.
	env.emit(ev("s-a-older", event.KindToolPre, ""))
	select {
	case m := <-c.msgs:
		if m.comment == "" {
			t.Fatalf("follower of s-z-newer got %+v", m)
		}
	case <-time.After(100 * time.Millisecond):
	}
	if code := env.getJSON("/v1/state", &doc); code != 200 || doc.Session.ID != "s-z-newer" {
		t.Errorf("/v1/state after an older session's event = %q, want s-z-newer", doc.Session.ID)
	}
}

// overlapStore emits events through the stand-in pipeline while the stream
// handler reads the log without Last-Event-ID: on the first event of the
// count pass (after Subscribe; they land in the log the replay reads and in
// the live buffer), and on the first event of the replay pass (live buffer
// only: the replay reads a fixed extent).
type overlapStore struct {
	sessionStore
	env     *liveEnv
	passes  atomic.Int32
	mu      sync.Mutex
	emitted []string
}

func (o *overlapStore) emit(n int) {
	for range n {
		e := ev("s1", event.KindToolPost, "")
		o.mu.Lock()
		o.emitted = append(o.emitted, e.ID)
		o.mu.Unlock()
		o.env.emit(e)
	}
}

func (o *overlapStore) ReadAfterFunc(session, after string, fn func(event.Event) error) error {
	pass := o.passes.Add(1)
	fired := false
	return o.sessionStore.ReadAfterFunc(session, after, func(e event.Event) error {
		if !fired {
			fired = true
			switch pass {
			case 1:
				o.emit(3) // count pass: in the replay and in the buffer
			case 2:
				o.emit(2) // replay pass: in the buffer only
			}
		}
		return fn(e)
	})
}

// Spec: Resume from Last-Event-ID, scenario "Empty snapshot cursor": a
// client that opens the stream without Last-Event-ID receives every event of
// the session from the first one, in order, followed by live events, each
// exactly once, also when events are ingested while the log is read
// (FR-83; the prefix dedupe of the gap-free resume decision on the
// empty-cursor path).
func TestStreamEmptyCursorIngestDuringReplay_FR83(t *testing.T) {
	var ov *overlapStore
	env := newLiveEnv(t, liveOpt{wrap: func(s sessionStore) sessionStore {
		ov = &overlapStore{sessionStore: s}
		return ov
	}})
	ov.env = env
	start := ev("s1", event.KindSessionStart, "")
	env.emit(start)

	c := env.stream("/v1/stream", auth())
	got := c.crewIDs(1 + 3 + 2)
	ov.mu.Lock()
	want := append([]string{start.ID}, ov.emitted...)
	ov.mu.Unlock()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("received\n %q\nwant\n %q", got, want)
	}
	live := ev("s1", event.KindToolPre, "")
	env.emit(live)
	if next := c.crewIDs(1); next[0] != live.ID {
		t.Fatalf("live event %q, want %q", next[0], live.ID)
	}
	select {
	case m := <-c.msgs:
		if m.comment == "" {
			t.Fatalf("duplicate or extra message %+v", m)
		}
	case <-time.After(100 * time.Millisecond):
	}
}

// Spec: Slow clients do not stall the pipeline (NFR-02, NFR-05): "a client
// whose buffer is full SHALL be disconnected". A tab that stops reading
// leaves its handler blocked on a full socket; the server ends that stream
// either way, so a stuck tab holds no goroutine or socket:
//   - by eviction: the 256-frame hub buffer overflows first, the hub evicts
//     the client, and the per-write deadline (design: 10 s,
//     http.ResponseController) then ends the handler blocked in Write;
//   - by write deadline: on a slow host the handler's blocked Write reaches
//     its deadline before the hub buffer has overflowed, and the handler
//     ends without an eviction.
//
// Both endings satisfy NFR-05, and the check logs which one it saw
// (harden-ci-timing-flakes, release-artifacts "Stalled stream check accepts
// either server-side ending"). It fails when neither happens within 30 s,
// when the handler still runs writeTimeout + 15 s after an eviction, or when
// the connection stays open after the handler ended. The eviction itself
// keeps its deterministic check, TestSlowClientEvicted_NFR05 in
// internal/hub (the stalled client is closed with Evicted, Stats().Evicted
// is 1); TestStreamStalledClient_NFR05 (stream_test.go) accepts either
// ending too and checks that the other client gets every event.
func TestStreamStalledClientConnectionEnds_NFR05(t *testing.T) {
	stalledStreamEnds(t, time.Second, 0)
}

// TestStreamStalledClientWriteDeadlineEnds_NFR05 takes the write-deadline
// ending on every host (release-artifacts "Write deadline first on a slow
// runner"), so that path is checked without a slow runner: a 50 ms write
// deadline and a 4,096-frame hub buffer, which the publish loop cannot fill
// before the deadline. The handler ends without an eviction, as it does on
// a slow runner with the 1 s deadline, and the connection still reaches its
// end.
func TestStreamStalledClientWriteDeadlineEnds_NFR05(t *testing.T) {
	if stalledStreamEnds(t, 50*time.Millisecond, 1<<12) {
		t.Fatal("the hub evicted the stalled client first; want its write deadline to end the stream")
	}
}

// stalledStreamEnds opens a stream whose client never reads, with the given
// handler write timeout and hub buffer (0: the default 256 frames), and
// publishes 16 KiB frames until the server ends it. It reports whether the
// hub evicted the client first (else the write deadline ended the handler)
// and fails t as TestStreamStalledClientConnectionEnds_NFR05 describes.
func stalledStreamEnds(t *testing.T, writeTimeout time.Duration, hubBuf int) (byEviction bool) {
	var ended atomic.Int32
	env := newLiveEnv(t, liveOpt{hubBuf: hubBuf, api: func(l *liveAPI) {
		l.writeTimeout = writeTimeout
		// No pings; the stop func runs when a stream handler returns.
		l.tick = func(time.Duration) (<-chan time.Time, func()) {
			return nil, func() { ended.Add(1) }
		}
	}})
	env.emit(ev("s1", event.KindSessionStart, ""))
	conn := env.stallingClient()
	waitFor(t, "viewer", func() bool { return env.hub.Viewers() == 1 })

	// 16 KiB frames, paced so the handler keeps up until the socket is full;
	// it then blocks in Write and either its hub buffer (256 frames unless
	// hubBuf says otherwise) overflows or the write deadline ends it,
	// whichever comes first.
	big := json.RawMessage(`{"text":"` + strings.Repeat("x", 16<<10) + `"}`)
	started := time.Now()
	giveUp := started.Add(30 * time.Second)
	for env.hub.Stats().Evicted == 0 && ended.Load() == 0 {
		if time.Now().After(giveUp) {
			t.Fatalf("stalled stream neither evicted nor ended by its write deadline within %v", time.Since(started))
		}
		e := ev("s1", event.KindToolPost, "")
		e.Payload = big
		env.hub.Publish(e, nil) // live frames only: the log is not needed here
		time.Sleep(200 * time.Microsecond)
	}
	if env.hub.Stats().Evicted > 0 {
		byEviction = true
		evicted := time.Now()
		t.Logf("ended by eviction, %v after the first frame", evicted.Sub(started))
		// Nobody reads the socket: only the write deadline can end the handler.
		for ended.Load() == 0 {
			if time.Since(evicted) > writeTimeout+15*time.Second {
				t.Fatalf("handler of the stalled client still running %v after eviction (write timeout %v)", time.Since(evicted), writeTimeout)
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Logf("stalled handler ended %v after eviction", time.Since(evicted))
	} else {
		t.Logf("ended without eviction (write deadline or handler return), %v after the first frame", time.Since(started))
	}

	// The server closed the connection: reading drains what the kernel
	// buffered, then ends instead of waiting for more.
	if err := conn.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var ne net.Error
	if _, err := io.Copy(io.Discard, conn); errors.As(err, &ne) && ne.Timeout() {
		t.Fatalf("connection still open after the handler ended: %v", err)
	}
	return byEviction
}

// recordEarlierRun writes sessions to a store directory as an earlier
// server run leaves them, before this run's handler exists. Each entry is
// a session id, the time of its first event, and its kinds.
type earlierSession struct {
	id    string
	start time.Time
	kinds []event.Kind
}

func recordEarlierRun(t *testing.T, sessions ...earlierSession) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "store")
	st, err := store.Open(store.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sessions {
		sess, _, err := st.OpenSessionFunc(s.id, func(event.Event) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		for i, k := range s.kinds {
			e := ev(s.id, k, "")
			e.TS = s.start.Add(time.Duration(i) * time.Second)
			if err := sess.Append(e); err != nil {
				t.Fatal(err)
			}
		}
		if err := sess.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Spec: State snapshot ("the latest session.start event received, else the
// newest recorded session"), ARCHITECTURE §8 (store.List order). After a
// restart, with no viewer connected and no session.start yet, the first
// event to arrive comes from an older recorded session. The newest
// recorded session stays current for /v1/state, /v1/sessions and a stream
// that follows the current session, whichever arrives first (stage 3
// finding F1, probe TestProbeRestartFirstEventOfOlderSession).
func TestRestartFirstEventOfOlderSession_FR83(t *testing.T) {
	t0 := time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC)
	for _, streamFirst := range []bool{false, true} {
		name := "hook first"
		if streamFirst {
			name = "stream first"
		}
		t.Run(name, func(t *testing.T) {
			// The newer session sorts last by name, so only start-time order picks it.
			dir := recordEarlierRun(t,
				earlierSession{"s-z-newer", t0.Add(time.Hour), []event.Kind{event.KindSessionStart, event.KindToolPre}},
				earlierSession{"s-a-older", t0, []event.Kind{event.KindSessionStart, event.KindToolPre}},
			)
			env := newLiveEnv(t, liveOpt{storeDir: dir})
			if c := env.hub.Current(); c != "s-z-newer" {
				t.Fatalf("hub current at start = %q, want the newest recorded s-z-newer", c)
			}
			var c *sseClient
			if streamFirst {
				c = env.stream("/v1/stream", auth())
				if got := c.crewIDs(2); len(got) != 2 {
					t.Fatalf("replay %q", got)
				}
			}
			env.emit(ev("s-a-older", event.KindToolPre, ""))
			if !streamFirst {
				c = env.stream("/v1/stream", auth())
				if got := c.crewIDs(2); len(got) != 2 {
					t.Fatalf("replay %q", got)
				}
			}
			if cur := env.hub.Current(); cur != "s-z-newer" {
				t.Errorf("hub current after an older session's event = %q, want s-z-newer", cur)
			}
			var doc stateDoc
			if code := env.getJSON("/v1/state", &doc); code != 200 || doc.Session.ID != "s-z-newer" {
				t.Errorf("/v1/state = %d current %q; want the newest recorded session s-z-newer", code, doc.Session.ID)
			}
			var list SessionList
			if code := env.getJSON("/v1/sessions", &list); code != 200 || len(list.Sessions) != 2 {
				t.Fatalf("/v1/sessions = %d %+v", code, list.Sessions)
			}
			for _, s := range list.Sessions {
				if s.Current != (s.ID == "s-z-newer") {
					t.Errorf("/v1/sessions %s current=%v; want only s-z-newer current", s.ID, s.Current)
				}
			}
			// The follower of s-z-newer gets no frame from s-a-older and is
			// not closed. A session.start of the older session still
			// switches, as for any session.
			select {
			case m := <-c.msgs:
				if m.comment == "" {
					t.Fatalf("follower of s-z-newer got %+v", m)
				}
			case <-time.After(100 * time.Millisecond):
			}
			env.emit(ev("s-a-older", event.KindSessionStart, ""))
			if cur := env.hub.Current(); cur != "s-a-older" {
				t.Errorf("hub current after the older session's session.start = %q, want s-a-older", cur)
			}
		})
	}
}

// With nothing recorded, the first session published becomes current (no
// seed): a hub stays empty at start and adopts the first event's session.
func TestStartWithNothingRecordedSeedsNothing(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	if c := env.hub.Current(); c != "" {
		t.Fatalf("hub current at start with an empty store = %q", c)
	}
	env.emit(ev("s1", event.KindToolPre, ""))
	if c := env.hub.Current(); c != "s1" {
		t.Fatalf("hub current after the first event = %q, want s1", c)
	}
}

// Spec: Resume from Last-Event-ID ("with no event missing or repeated",
// FR-83). The pipeline appends e2; before its publish runs, a client reads
// e2 from the log, drops, and reconnects with Last-Event-ID e2. The
// pending publish of e2 lands in the new client's buffer and must not be
// sent again (stage 3 finding F2, probe
// TestProbeReconnectWithInFlightEvent).
func TestReconnectWithInFlightEvent_FR83(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	e1 := ev("s1", event.KindSessionStart, "")
	env.emit(e1)
	e2 := ev("s1", event.KindToolPre, "")
	env.mu.Lock()
	sess := env.sessions["s1"]
	env.mu.Unlock()
	if err := sess.Append(e2); err != nil { // appended, publish pending
		t.Fatal(err)
	}
	c1 := env.stream("/v1/stream", auth())
	got := c1.crewIDs(2)
	if got[1] != e2.ID {
		t.Fatalf("first stream sent %q, want e1, e2", got)
	}
	c1.close()
	waitFor(t, "disconnect", func() bool { return env.hub.Viewers() == 0 })
	c2 := env.stream("/v1/stream", lastID(e2.ID))
	waitFor(t, "viewer", func() bool { return env.hub.Viewers() == 1 })
	env.hub.Publish(e2, nil) // the pending publish of e2 runs
	e3 := ev("s1", event.KindToolPost, "")
	env.emit(e3)
	if next := c2.crewIDs(1); next[0] != e3.ID {
		t.Errorf("after Last-Event-ID %s the stream sent %s (want %s): e2 repeated", e2.ID, next[0], e3.ID)
	}
}
