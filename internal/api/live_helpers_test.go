package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/hub"
	"github.com/santekno/specwave/internal/store"
)

// liveEnv is a running guarded server with the live routes, a real store,
// and a hub, plus a stand-in for the ingest pipeline (emit).
type liveEnv struct {
	t     *testing.T
	url   string
	port  int
	hub   *hub.Hub
	store *store.Store
	api   *liveAPI

	mu       sync.Mutex
	sessions map[string]*store.Session
}

type liveOpt struct {
	noStore  bool
	storeDir string // "" means a fresh directory; else an earlier run's store
	hubBuf   int
	opts     func(*Options)
	api      func(*liveAPI)
	wrap     func(sessionStore) sessionStore
}

func newLiveEnv(t *testing.T, o liveOpt) *liveEnv {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	env := &liveEnv{t: t, port: ln.Addr().(*net.TCPAddr).Port, sessions: map[string]*store.Session{}}
	env.url = "http://127.0.0.1:" + strconv.Itoa(env.port)
	env.hub = hub.New(hub.Options{Buffer: o.hubBuf})
	opts := Options{Port: env.port, Token: goodToken, Hub: env.hub}
	if !o.noStore {
		dir := o.storeDir
		if dir == "" {
			dir = filepath.Join(t.TempDir(), "store")
		}
		st, err := store.Open(store.Options{Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		env.store = st
		opts.Store = st
		t.Cleanup(func() { _ = st.Close() })
	}
	if o.opts != nil {
		o.opts(&opts)
	}
	s := newServer(opts)
	env.api = newLiveAPI(opts, s.logger)
	if o.api != nil {
		o.api(env.api)
	}
	if o.wrap != nil && env.api.store != nil {
		env.api.store = o.wrap(env.api.store)
	}
	env.api.register(s)
	srv := &httptest.Server{Listener: ln, Config: &http.Server{Handler: s, ReadHeaderTimeout: 5 * time.Second}}
	srv.Start()
	t.Cleanup(func() {
		env.hub.Close() // ends open streams, as serve's shutdown does
		srv.Close()
	})
	return env
}

// emit is the pipeline order: append to the log, then publish.
func (env *liveEnv) emit(e event.Event) {
	env.t.Helper()
	env.mu.Lock()
	sess := env.sessions[e.SessionID]
	if sess == nil {
		var err error
		sess, _, err = env.store.OpenSessionFunc(e.SessionID, func(event.Event) error { return nil })
		if err != nil {
			env.mu.Unlock()
			env.t.Fatalf("open session %s: %v", e.SessionID, err)
		}
		env.sessions[e.SessionID] = sess
	}
	env.mu.Unlock()
	if err := sess.Append(e); err != nil {
		env.t.Errorf("append: %v", err)
		return
	}
	env.hub.Publish(e, nil)
}

// closeSession closes a session's log, as at session end or shutdown.
func (env *liveEnv) closeSession(id string) {
	env.t.Helper()
	env.mu.Lock()
	defer env.mu.Unlock()
	if s := env.sessions[id]; s != nil {
		if err := s.Close(); err != nil {
			env.t.Fatal(err)
		}
		delete(env.sessions, id)
	}
}

func (env *liveEnv) events(id string) int {
	env.t.Helper()
	evs, err := env.store.ReadAfter(id, "")
	if err != nil && err != store.ErrNotFound {
		env.t.Fatal(err)
	}
	return len(evs)
}

func ev(session string, kind event.Kind, change string) event.Event {
	return event.Event{
		V: event.SchemaVersion, ID: event.NewID(), TS: time.Now().UTC().Truncate(time.Millisecond),
		Harness: "claude-code", SessionID: session, ChangeID: change,
		Agent: event.Agent{ID: event.MainAgentID}, Kind: kind,
		Payload: json.RawMessage(`{"tool":"Bash","summary":"go test"}`),
	}
}

func (env *liveEnv) get(path string, header map[string]string) *http.Response {
	env.t.Helper()
	req, err := http.NewRequest(http.MethodGet, env.url+path, nil)
	if err != nil {
		env.t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		env.t.Fatal(err)
	}
	env.t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func auth() map[string]string { return map[string]string{"Authorization": "Bearer " + goodToken} }

func (env *liveEnv) getJSON(path string, v any) int {
	env.t.Helper()
	res := env.get(path, auth())
	body, err := io.ReadAll(res.Body)
	if err != nil {
		env.t.Fatal(err)
	}
	if res.StatusCode == http.StatusOK && v != nil {
		if err := json.Unmarshal(body, v); err != nil {
			env.t.Fatalf("decode %s: %v: %s", path, err, body)
		}
	}
	return res.StatusCode
}

// sseMsg is one parsed SSE message or comment.
type sseMsg struct {
	id, event, data, comment string
}

// sseClient reads messages from a /v1/stream response.
type sseClient struct {
	t      *testing.T
	res    *http.Response
	cancel context.CancelFunc
	msgs   chan sseMsg
}

func (env *liveEnv) stream(path string, header map[string]string) *sseClient {
	env.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.url+path, nil)
	if err != nil {
		env.t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		env.t.Fatal(err)
	}
	c := &sseClient{t: env.t, res: res, cancel: cancel, msgs: make(chan sseMsg, 100_000)}
	env.t.Cleanup(c.close)
	if res.StatusCode != http.StatusOK {
		close(c.msgs)
		return c
	}
	go func() {
		defer close(c.msgs)
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		var m sseMsg
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if m != (sseMsg{}) {
					c.msgs <- m
				}
				m = sseMsg{}
			case strings.HasPrefix(line, ":"):
				c.msgs <- sseMsg{comment: strings.TrimSpace(line[1:])}
			case strings.HasPrefix(line, "id: "):
				m.id = line[4:]
			case strings.HasPrefix(line, "event: "):
				m.event = line[7:]
			case strings.HasPrefix(line, "data: "):
				m.data = line[6:]
			}
		}
	}()
	return c
}

func (c *sseClient) close() {
	c.cancel()
	_ = c.res.Body.Close()
}

// next returns the next message that is not a comment.
func (c *sseClient) next(timeout time.Duration) (sseMsg, bool) {
	c.t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				return sseMsg{}, false
			}
			if m.comment != "" {
				continue
			}
			return m, true
		case <-deadline:
			c.t.Fatalf("no SSE message within %v", timeout)
		}
	}
}

// crewIDs reads n crew messages and returns their ids.
func (c *sseClient) crewIDs(n int) []string {
	c.t.Helper()
	var out []string
	for len(out) < n {
		m, ok := c.next(10 * time.Second)
		if !ok {
			c.t.Fatalf("stream ended after %d of %d crew messages", len(out), n)
		}
		if m.event != "crew" {
			c.t.Fatalf("got %q message %+v, want crew", m.event, m)
		}
		out = append(out, m.id)
	}
	return out
}

// ended reports whether the stream closes within timeout, skipping any
// remaining messages.
func (c *sseClient) ended(timeout time.Duration) bool {
	deadline := time.After(timeout)
	for {
		select {
		case _, ok := <-c.msgs:
			if !ok {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

// waitFor polls cond for up to 5 s.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
