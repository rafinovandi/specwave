package api

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/hub"
)

func lastID(id string) map[string]string {
	h := auth()
	h["Last-Event-ID"] = id
	return h
}

// Spec: Live event stream (G3, NFR-01). A connected client receives a
// crew message with the event's id within 1 s.
func TestStreamLiveEvent_G3(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	env.emit(ev("s1", event.KindSessionStart, ""))
	c := env.stream("/v1/stream", auth())
	if c.res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", c.res.StatusCode)
	}
	for k, want := range map[string]string{
		"Content-Type": "text/event-stream", "Cache-Control": "no-store",
		"X-Accel-Buffering": "no", "X-Content-Type-Options": "nosniff",
	} {
		if got := c.res.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	for k := range c.res.Header {
		if strings.HasPrefix(k, "Access-Control-") {
			t.Errorf("CORS header %s", k)
		}
	}
	waitFor(t, "viewer", func() bool { return env.hub.Viewers() == 1 })
	// No Last-Event-ID: the session is sent from its first event.
	if m, ok := c.next(5 * time.Second); !ok || m.event != "crew" {
		t.Fatalf("replayed start: %+v", m)
	}

	e := ev("s1", event.KindToolPre, "add-x")
	start := time.Now()
	env.emit(e)
	m, ok := c.next(time.Second)
	took := time.Since(start)
	if !ok || m.id != e.ID || m.event != "crew" {
		t.Fatalf("got %+v, want crew %s", m, e.ID)
	}
	if took > time.Second {
		t.Errorf("event reached the client after %v, want < 1 s (G3)", took)
	}
	t.Logf("publish to client: %v", took)
	got, err := event.Decode([]byte(m.data))
	if err != nil || got.ID != e.ID || got.Kind != event.KindToolPre || got.ChangeID != "add-x" {
		t.Fatalf("data %s decodes to %+v, %v", m.data, got, err)
	}
}

// Spec: Resume from Last-Event-ID (FR-83). A client that saw event 10
// reconnects after 11–15 were ingested and gets 11–15, then live events,
// each exactly once.
func TestStreamResumeAfterGap_FR83(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	var all []string
	emit := func(k event.Kind) {
		e := ev("s1", k, "")
		all = append(all, e.ID)
		env.emit(e)
	}
	emit(event.KindSessionStart)
	c := env.stream("/v1/stream", auth())
	waitFor(t, "viewer", func() bool { return env.hub.Viewers() == 1 })
	for range 9 {
		emit(event.KindToolPre)
	}
	got := c.crewIDs(10) // 1 replayed (no Last-Event-ID), 2..10 live
	if strings.Join(got, ",") != strings.Join(all[:10], ",") {
		t.Fatalf("first connection got %q", got)
	}
	c.close()
	waitFor(t, "disconnect", func() bool { return env.hub.Viewers() == 0 })

	for range 5 {
		emit(event.KindToolPost) // 11..15 while disconnected
	}
	c2 := env.stream("/v1/stream", lastID(all[9]))
	replayed := c2.crewIDs(5)
	if strings.Join(replayed, ",") != strings.Join(all[10:15], ",") {
		t.Fatalf("replay = %q, want %q", replayed, all[10:15])
	}
	emit(event.KindToolPre) // 16, live
	if live := c2.crewIDs(1); live[0] != all[15] {
		t.Fatalf("live = %q, want %q", live[0], all[15])
	}
	select {
	case m := <-c2.msgs:
		if m.comment == "" {
			t.Fatalf("extra message %+v", m)
		}
	case <-time.After(100 * time.Millisecond):
	}
}

// Resume from a closed (on-disk) session log, and from its last event.
func TestStreamResumeClosedSession(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	var ids []string
	for range 4 {
		e := ev("old", event.KindToolPre, "")
		ids = append(ids, e.ID)
		env.emit(e)
	}
	env.closeSession("old")
	c := env.stream("/v1/stream?session=old", lastID(ids[1]))
	if got := c.crewIDs(2); strings.Join(got, ",") != strings.Join(ids[2:], ",") {
		t.Fatalf("replay = %q", got)
	}
	c2 := env.stream("/v1/stream?session=old", lastID(ids[3]))
	waitFor(t, "two viewers", func() bool { return env.hub.Viewers() == 2 })
	select {
	case m := <-c2.msgs:
		t.Fatalf("resume from the last event sent %+v", m)
	case <-time.After(50 * time.Millisecond):
	}
}

// dupStore emits events through the pipeline while the stream handler is
// between subscribing and reading the log, and again during the replay:
// the first lands in both the replay and the live buffer, the second only
// in the live buffer.
type dupStore struct {
	sessionStore
	env     *liveEnv
	once    sync.Once
	reads   int
	mu      sync.Mutex
	emitted []string
}

func (d *dupStore) emit(n int) {
	for range n {
		e := ev("s1", event.KindToolPost, "")
		d.mu.Lock()
		d.emitted = append(d.emitted, e.ID)
		d.mu.Unlock()
		d.env.emit(e)
	}
}

func (d *dupStore) Has(session, id string) (bool, error) {
	d.emit(3) // after Subscribe, before the replay reads: in log and buffer
	return d.sessionStore.Has(session, id)
}

func (d *dupStore) ReadAfterFunc(session, after string, fn func(event.Event) error) error {
	d.mu.Lock()
	d.reads++
	second := d.reads == 2
	d.mu.Unlock()
	return d.sessionStore.ReadAfterFunc(session, after, func(e event.Event) error {
		if second {
			d.once.Do(func() { d.emit(4) }) // during the replay: buffer only
		}
		return fn(e)
	})
}

// Spec: Resume from Last-Event-ID, events ingested during the replay are
// delivered exactly once, in log order (gap-free resume decision).
func TestStreamResumeIngestDuringReplay_FR83(t *testing.T) {
	var ds *dupStore
	env := newLiveEnv(t, liveOpt{wrap: func(s sessionStore) sessionStore {
		ds = &dupStore{sessionStore: s}
		return ds
	}})
	ds.env = env
	var before []string
	for range 6 {
		e := ev("s1", event.KindToolPre, "")
		before = append(before, e.ID)
		env.emit(e)
	}
	c := env.stream("/v1/stream", lastID(before[2]))
	got := c.crewIDs(3 + 3 + 4)
	want := append(append([]string{}, before[3:]...), ds.emitted...)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("received\n %q\nwant\n %q", got, want)
	}
	env.emit(ev("s1", event.KindToolPre, ""))
	c.crewIDs(1)
	select {
	case m := <-c.msgs:
		if m.comment == "" {
			t.Fatalf("duplicate or extra message %+v", m)
		}
	case <-time.After(100 * time.Millisecond):
	}
}

// Resync instead of a wrong replay: unknown id, too far behind, no store,
// and the followed session changing.
func TestStreamResync(t *testing.T) {
	env := newLiveEnv(t, liveOpt{api: func(l *liveAPI) { l.maxReplay = 5 }})
	var ids []string
	for range 10 {
		e := ev("s1", event.KindToolPre, "")
		ids = append(ids, e.ID)
		env.emit(e)
	}
	tests := []struct {
		name   string
		path   string
		last   string
		reason string
	}{
		{"unknown id", "/v1/stream", event.NewID(), hub.ResyncUnknownID},
		{"malformed id", "/v1/stream", "not-an-id", hub.ResyncUnknownID},
		{"another session's id", "/v1/stream?session=s1", "01JDK3W8Q2M7X4T9B6N5S00000", hub.ResyncUnknownID},
		{"unknown session", "/v1/stream?session=never", ids[0], hub.ResyncUnknownID},
		{"more than the limit behind", "/v1/stream", ids[3], hub.ResyncBehind},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := env.stream(tt.path, lastID(tt.last))
			m, ok := c.next(5 * time.Second)
			if !ok || m.event != "resync" || m.id != "" {
				t.Fatalf("got %+v, want a resync without id", m)
			}
			var data struct{ Reason string }
			if err := json.Unmarshal([]byte(m.data), &data); err != nil || data.Reason != tt.reason {
				t.Fatalf("data %s, want reason %s", m.data, tt.reason)
			}
			if !c.ended(5 * time.Second) {
				t.Fatal("stream not closed after resync")
			}
		})
	}
	t.Run("exactly the limit replays", func(t *testing.T) {
		c := env.stream("/v1/stream", lastID(ids[4]))
		if got := c.crewIDs(5); strings.Join(got, ",") != strings.Join(ids[5:], ",") {
			t.Fatalf("replay %q", got)
		}
		c.close()
		waitFor(t, "no viewers", func() bool { return env.hub.Viewers() == 0 })
	})
	t.Run("followed session changes", func(t *testing.T) {
		env := newLiveEnv(t, liveOpt{})
		first := ev("s1", event.KindSessionStart, "")
		env.emit(first)
		follow := env.stream("/v1/stream", auth())
		named := env.stream("/v1/stream?session=s1", auth())
		for _, c := range []*sseClient{follow, named} {
			if got := c.crewIDs(1); got[0] != first.ID { // replayed from the start
				t.Fatalf("replayed %q", got)
			}
		}
		env.emit(ev("s2", event.KindSessionStart, ""))
		m, ok := follow.next(5 * time.Second)
		if !ok || m.event != "resync" || !strings.Contains(m.data, hub.ResyncSession) {
			t.Fatalf("follower got %+v", m)
		}
		if !follow.ended(5 * time.Second) {
			t.Fatal("follower stream not closed")
		}
		e := ev("s1", event.KindToolPre, "")
		env.emit(e)
		if got := named.crewIDs(1); got[0] != e.ID {
			t.Fatalf("named stream got %q", got)
		}
	})
}

func TestStreamResyncWithoutStore(t *testing.T) {
	env := newLiveEnv(t, liveOpt{noStore: true})
	c := env.stream("/v1/stream", lastID(event.NewID()))
	m, ok := c.next(5 * time.Second)
	if !ok || m.event != "resync" || !strings.Contains(m.data, hub.ResyncUnknownID) {
		t.Fatalf("got %+v", m)
	}
}

// Spec: Keep-alive (FR-83), with a fake ticker.
func TestStreamPing(t *testing.T) {
	ticks := make(chan time.Time)
	intervals := make(chan time.Duration, 1)
	stopped := make(chan struct{})
	env := newLiveEnv(t, liveOpt{api: func(l *liveAPI) {
		l.tick = func(d time.Duration) (<-chan time.Time, func()) {
			intervals <- d
			return ticks, func() { close(stopped) }
		}
	}})
	c := env.stream("/v1/stream", auth())
	if interval := <-intervals; interval != 15*time.Second {
		t.Errorf("ping interval %v, want 15 s", interval)
	}
	for range 2 {
		ticks <- time.Now()
		select {
		case m := <-c.msgs:
			if m.comment != "ping" {
				t.Fatalf("got %+v, want : ping", m)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no ping")
		}
	}
	c.close()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("ticker not stopped after disconnect")
	}
}

// stallingClient opens /v1/stream on a raw connection and never reads.
func (env *liveEnv) stallingClient() net.Conn {
	env.t.Helper()
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(env.port))
	if err != nil {
		env.t.Fatal(err)
	}
	env.t.Cleanup(func() { _ = conn.Close() })
	req := "GET /v1/stream HTTP/1.1\r\nHost: 127.0.0.1:" + strconv.Itoa(env.port) +
		"\r\nAuthorization: Bearer " + goodToken + "\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		env.t.Fatal(err)
	}
	return conn
}

// Spec: Slow clients do not stall the pipeline (NFR-02, NFR-05). One
// client stops reading while 1,000 events are ingested: it is
// disconnected, the other client receives all of them, and no publish
// waits on it.
func TestStreamStalledClient_NFR05(t *testing.T) {
	const writeTimeout = 2 * time.Second
	env := newLiveEnv(t, liveOpt{api: func(l *liveAPI) { l.writeTimeout = writeTimeout }})
	start := ev("s1", event.KindSessionStart, "")
	env.emit(start)
	env.stallingClient()
	reader := env.stream("/v1/stream", auth())
	waitFor(t, "two viewers", func() bool { return env.hub.Viewers() == 2 })

	// 16 KiB payloads fill the stalled socket's buffers quickly, so its
	// handler blocks and its 256-frame hub buffer overflows.
	big := json.RawMessage(`{"text":"` + strings.Repeat("x", 16<<10) + `"}`)
	const n, batch = 1000, 50
	var read atomic.Int64
	done := make(chan []string, 1)
	go func() {
		var got []string
		for m := range reader.msgs {
			if m.event == "crew" && m.id != start.ID { // skip the replayed start
				read.Add(1)
				if got = append(got, m.id); len(got) == n {
					break
				}
			}
		}
		done <- got
	}()
	var want []string
	took := make([]time.Duration, 0, n)
	for i := range n {
		e := ev("s1", event.KindToolPost, "")
		e.Payload = big
		want = append(want, e.ID)
		if err := env.sessions["s1"].Append(e); err != nil {
			t.Fatal(err)
		}
		t0 := time.Now()
		env.hub.Publish(e, nil)
		took = append(took, time.Since(t0))
		// Pace the reading client like a live tab: it never falls a whole
		// buffer behind. The stalled client never reads at all.
		if (i+1)%batch == 0 {
			deadline := time.Now().Add(10 * time.Second)
			for read.Load() < int64(i+1) && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
		}
	}
	select {
	case got := <-done:
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("reading client got %d of %d events", len(got), n)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("reading client did not get every event")
	}
	// The stalled client is gone: evicted by the hub, or ended by its write
	// deadline, whichever comes first.
	waitFor(t, "stalled client disconnected", func() bool { return env.hub.Viewers() == 1 })
	p99, worst := percentile(took, 0.99), percentile(took, 1)
	t.Logf("publish p99 %v, slowest %v, evicted %d", p99, worst, env.hub.Stats().Evicted)
	// A Publish that waited on the stalled client would last until that
	// client's write timed out. Without -race the hook budget holds at p99
	// (the maximum is only logged: a GC pause can land on any one call).
	if worst >= writeTimeout {
		t.Errorf("slowest publish %v: it waited for the stalled client", worst)
	}
	if !raceEnabled && p99 > 20*time.Millisecond {
		t.Errorf("publish p99 %v, want < 20 ms (NFR-01)", p99)
	}
}

// percentile returns the q-quantile of d (q = 1: the maximum).
func percentile(d []time.Duration, q float64) time.Duration {
	s := append([]time.Duration(nil), d...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	i := int(q*float64(len(s))+0.5) - 1
	return s[max(0, min(i, len(s)-1))]
}

// Spec: Viewer count. Two clients connect, one disconnects: the count is 1.
func TestStreamViewerCount(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	a := env.stream("/v1/stream", auth())
	_ = env.stream("/v1/stream?token="+goodToken, nil)
	waitFor(t, "two viewers", func() bool { return env.hub.Viewers() == 2 })
	a.close()
	waitFor(t, "one viewer", func() bool { return env.hub.Viewers() == 1 })
}

func TestStreamRefusals(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	res := env.get("/v1/stream?session=..%2Fx", auth())
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("invalid session = %d, want 404", res.StatusCode)
	}
	c := env.stream("/v1/stream", auth())
	waitFor(t, "viewer", func() bool { return env.hub.Viewers() == 1 })
	env.hub.Close() // serve's shutdown
	if !c.ended(5 * time.Second) {
		t.Fatal("stream not closed by hub Close")
	}
	res = env.get("/v1/stream", auth())
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusServiceUnavailable || string(body) != `{"error":"unavailable"}` {
		t.Errorf("after Close = %d %s, want 503", res.StatusCode, body)
	}
}

// Spec: Authentication (SEC-02, FR-64). Without a valid token every live
// route answers 401, sends no event, subscribes no viewer, and no event is
// recorded (the auth-guard follow-up: a live store behind the routes).
func TestLiveRoutesRequireToken_SEC02(t *testing.T) {
	env := newLiveEnv(t, liveOpt{})
	env.emit(ev("s1", event.KindSessionStart, ""))
	before := env.events("s1")
	tests := []struct {
		name   string
		path   string
		header map[string]string
		want   int
	}{
		{"state without token", "/v1/state", nil, 401},
		{"state with wrong token", "/v1/state", map[string]string{"Authorization": "Bearer nope"}, 401},
		{"state with query token", "/v1/state?token=" + goodToken, nil, 401},
		{"sessions without token", "/v1/sessions", nil, 401},
		{"sessions with query token", "/v1/sessions?token=" + goodToken, nil, 401},
		{"stream without token", "/v1/stream", nil, 401},
		{"stream with wrong query token", "/v1/stream?token=nope", nil, 401},
		{"stream with Last-Event-ID but no token", "/v1/stream", map[string]string{"Last-Event-ID": event.NewID()}, 401},
		{"stream with query token", "/v1/stream?token=" + goodToken, nil, 200},
		{"state with header", "/v1/state", auth(), 200},
		{"sessions with header", "/v1/sessions", auth(), 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.want == 200 && strings.HasPrefix(tt.path, "/v1/stream") {
				c := env.stream(tt.path, tt.header)
				if c.res.StatusCode != 200 {
					t.Fatalf("status %d", c.res.StatusCode)
				}
				c.close()
				return
			}
			res := env.get(tt.path, tt.header)
			body, _ := io.ReadAll(res.Body)
			if res.StatusCode != tt.want {
				t.Fatalf("status %d, want %d", res.StatusCode, tt.want)
			}
			if tt.want != 401 {
				return
			}
			if string(body) != `{"error":"unauthorized"}` || res.Header.Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("401 body %s, WWW-Authenticate %q", body, res.Header.Get("WWW-Authenticate"))
			}
			if ct := res.Header.Get("Content-Type"); ct == "text/event-stream" {
				t.Error("401 is an event stream")
			}
		})
	}
	waitFor(t, "no viewers", func() bool { return env.hub.Viewers() == 0 })
	if after := env.events("s1"); after != before {
		t.Errorf("events recorded: %d before, %d after", before, after)
	}
}

// hasFails fails the resume lookup; countFails fails the replay count.
type hasFails struct{ sessionStore }

func (hasFails) Has(string, string) (bool, error) { return false, errDisk }

type countFails struct{ sessionStore }

func (countFails) Has(string, string) (bool, error) { return true, nil }
func (countFails) ReadAfterFunc(string, string, func(event.Event) error) error {
	return errDisk
}

// A store failure during resume ends the stream without sending anything
// (the browser reconnects and tries again); it never replays a guess.
func TestStreamResumeStoreErrors(t *testing.T) {
	for name, wrap := range map[string]func(sessionStore) sessionStore{
		"lookup": func(s sessionStore) sessionStore { return hasFails{s} },
		"count":  func(s sessionStore) sessionStore { return countFails{s} },
	} {
		t.Run(name, func(t *testing.T) {
			env := newLiveEnv(t, liveOpt{wrap: wrap})
			env.emit(ev("s1", event.KindSessionStart, ""))
			c := env.stream("/v1/stream?session=s1", lastID(event.NewID()))
			select {
			case m, ok := <-c.msgs:
				if ok {
					t.Fatalf("sent %+v", m)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("stream not ended")
			}
		})
	}
}

// Contract with add-ui-live-state: a client whose snapshot had an empty
// cursor opens the stream without Last-Event-ID. Events published between
// the snapshot and the stream are not lost: the stream sends the session
// from its first event, then live, each once; past the replay limit it
// sends resync instead.
func TestStreamEmptyCursorReplaysFromStart_FR83(t *testing.T) {
	env := newLiveEnv(t, liveOpt{api: func(l *liveAPI) { l.maxReplay = 5 }})
	var doc stateDoc
	env.getJSON("/v1/state", &doc)
	if doc.Cursor != "" {
		t.Fatalf("snapshot cursor %q, want empty", doc.Cursor)
	}
	var ids []string
	for _, k := range []event.Kind{event.KindSessionStart, event.KindToolPre, event.KindToolPost} {
		e := ev("s1", k, "") // between the snapshot and the stream
		ids = append(ids, e.ID)
		env.emit(e)
	}
	for _, h := range []map[string]string{auth(), lastID("")} {
		c := env.stream("/v1/stream", h)
		if got := c.crewIDs(3); strings.Join(got, ",") != strings.Join(ids, ",") {
			t.Fatalf("replay from start = %q, want %q", got, ids)
		}
		c.close()
	}
	waitFor(t, "no viewers", func() bool { return env.hub.Viewers() == 0 })
	for range 3 {
		env.emit(ev("s1", event.KindToolPre, "")) // 6 events: past the limit
	}
	c := env.stream("/v1/stream", auth())
	m, ok := c.next(5 * time.Second)
	if !ok || m.event != "resync" || !strings.Contains(m.data, hub.ResyncBehind) {
		t.Fatalf("got %+v, want resync behind", m)
	}
	// A named session with no log yet starts live.
	c2 := env.stream("/v1/stream?session=later", auth())
	waitFor(t, "viewer", func() bool { return env.hub.Viewers() >= 1 })
	e := ev("later", event.KindToolPre, "")
	env.emit(e)
	if got := c2.crewIDs(1); got[0] != e.ID {
		t.Fatalf("named empty session got %q", got)
	}
}
