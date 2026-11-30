package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/hub"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/store"
)

// The two seams serve wires: the hub is the pipeline's Publisher, and the
// pipeline is the live-state source of /v1/state.
var (
	_ pipeline.Publisher = (*hub.Hub)(nil)
	_ LiveStates         = (*pipeline.Pipeline)(nil)
)

// fixtureSessionID is the session of the 2.1.332 recordings used below.
const fixtureSessionID = "00000000-0000-4000-8000-000000000001"

// newServeEnv composes the handler as serve does (cmd/specwave/serve.go):
// the hub is the pipeline's Publisher, and the store and the pipeline back
// the read routes. It serves on a real loopback socket.
func newServeEnv(t *testing.T) (*liveEnv, *Ingest) {
	t.Helper()
	return newServeEnvAt(t, t.TempDir())
}

// newServeEnvAt is newServeEnv with the store at dir, which a test may
// prepare first (an earlier run's sessions, or a refused session entry).
func newServeEnvAt(t *testing.T, dir string) (*liveEnv, *Ingest) {
	t.Helper()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	return newServeEnvWith(t, st, nil)
}

// newServeEnvWith is newServeEnv with a store the test opened, which may be
// one store.Open reported unusable (serve keeps such a store and runs in
// memory, cmd/specwave startIngest); opts, when set, edits the handler's
// Options (a logger).
func newServeEnvWith(t *testing.T, st *store.Store, opts func(*Options)) (*liveEnv, *Ingest) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	events := hub.New(hub.Options{})
	in, err := NewIngest(IngestOptions{Config: config.Default(), HashKey: testKey, Store: st, Publisher: events})
	if err != nil {
		t.Fatal(err)
	}
	o := Options{
		Port: port, Token: goodToken, Ingest: in,
		Hub: events, Store: st, Live: in.Pipeline(),
	}
	if opts != nil {
		opts(&o)
	}
	srv := &http.Server{
		Handler:           NewHandler(o),
		ReadHeaderTimeout: 5 * time.Second,
	}
	srv.RegisterOnShutdown(events.Close)
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = srv.Serve(ln)
	}()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			t.Errorf("shutdown with open streams: %v", err)
		}
		<-served
		if err := in.Close(ctx); err != nil {
			t.Errorf("Ingest.Close: %v", err)
		}
	})
	env := &liveEnv{t: t, url: "http://127.0.0.1:" + strconv.Itoa(port), port: port, hub: events, store: st}
	return env, in
}

// postHook sends a recorded payload as Claude Code's HTTP hook does and
// checks the observational answer.
func (env *liveEnv) postHook(name string) {
	env.t.Helper()
	res, err := http.Post(env.url+HookPathPrefix+"claude-code", "application/json", bytes.NewReader(fixture(env.t, name)))
	if err != nil {
		env.t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || string(b) != "{}" {
		env.t.Fatalf("%s: %d %q", name, res.StatusCode, b)
	}
}

// nextCrew returns the next crew message, decoded, within timeout.
func (c *sseClient) nextCrew(timeout time.Duration) (sseMsg, event.Event) {
	c.t.Helper()
	m, ok := c.next(timeout)
	if !ok || m.event != "crew" {
		c.t.Fatalf("got %+v (open %v), want a crew message", m, ok)
	}
	e, err := event.Decode([]byte(m.data))
	if err != nil || e.ID != m.id {
		c.t.Fatalf("crew data %s: %+v, %v", m.data, e, err)
	}
	return m, e
}

// Spec: Live event stream (G3, NFR-01), end to end through the hook route
// and the ingest pipeline: a posted hook reaches a connected SSE client as
// a crew message within 1 s, after it is in the log and projected.
// Spec: State snapshot: /v1/state serves the pipeline's projection, whose
// cursor is that event. Spec: Resume from Last-Event-ID (FR-83): a
// reconnect with the snapshot cursor of an earlier event gets the rest
// from the log, then live events, each once.
func TestHookToStream_G3(t *testing.T) {
	env, in := newServeEnv(t)

	env.postHook("session-start.json")
	waitFor(t, "session.start published", func() bool { return env.hub.Current() == fixtureSessionID })

	// Without Last-Event-ID the stream sends the session from its start.
	c := env.stream("/v1/stream", auth())
	if c.res.StatusCode != http.StatusOK {
		t.Fatalf("stream status %d", c.res.StatusCode)
	}
	_, start := c.nextCrew(5 * time.Second)
	if start.Kind != event.KindSessionStart || start.SessionID != fixtureSessionID {
		t.Fatalf("first frame %s %s, want session.start of %s", start.Kind, start.SessionID, fixtureSessionID)
	}

	began := time.Now()
	env.postHook("pre-tool-use-bash-subagent.json")
	_, pre := c.nextCrew(time.Second)
	took := time.Since(began)
	if pre.Kind != event.KindToolPre {
		t.Fatalf("live frame kind %s, want tool.pre", pre.Kind)
	}
	if took > time.Second {
		t.Errorf("hook reached the SSE client after %v, want < 1 s (G3)", took)
	}
	t.Logf("hook POST to SSE frame: %v", took)

	// The frame is published after the append: the log already holds it.
	if ok, err := env.store.Has(fixtureSessionID, pre.ID); err != nil || !ok {
		t.Fatalf("Has(%s) = %v, %v; want the published event in the log", pre.ID, ok, err)
	}
	// And after the projection: the snapshot's cursor is that event.
	var snap struct {
		Cursor   string          `json:"cursor"`
		Settings json.RawMessage `json:"settings"`
	}
	if code := env.getJSON("/v1/state", &snap); code != http.StatusOK || snap.Cursor != pre.ID {
		t.Fatalf("/v1/state: %d cursor %q, want %q", code, snap.Cursor, pre.ID)
	}
	if _, live := in.Pipeline().State(context.Background(), fixtureSessionID); !live {
		t.Error("the session is not live in the pipeline; /v1/state folded the log instead")
	}

	// Resume from the session.start: the tool.pre comes from the log, the
	// post from the hub, each once.
	r := env.stream("/v1/stream", lastID(start.ID))
	_, replayed := r.nextCrew(5 * time.Second)
	if replayed.ID != pre.ID {
		t.Fatalf("resume replayed %s, want %s", replayed.ID, pre.ID)
	}
	env.postHook("post-tool-use-bash-subagent.json")
	_, post := r.nextCrew(time.Second)
	if post.Kind != event.KindToolPost {
		t.Fatalf("live after resume: %s, want tool.post", post.Kind)
	}
	if _, again := c.nextCrew(time.Second); again.ID != post.ID {
		t.Fatalf("first client got %s, want %s", again.ID, post.ID)
	}
	if n := env.hub.Viewers(); n != 2 {
		t.Errorf("viewers = %d, want 2", n)
	}
}
